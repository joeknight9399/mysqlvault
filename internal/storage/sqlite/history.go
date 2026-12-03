package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

type BackupHistoryRepository struct {
	db *sql.DB
}

func NewBackupHistoryRepository(db *sql.DB) *BackupHistoryRepository {
	return &BackupHistoryRepository{db: db}
}

func (r *BackupHistoryRepository) Create(ctx context.Context, rec *domain.BackupRecord) error {
	if rec.ID == "" {
		rec.ID = uuid.NewString()
	}
	if rec.StartedAt.IsZero() {
		rec.StartedAt = time.Now().UTC()
	}
	dbsJSON, err := json.Marshal(rec.Databases)
	if err != nil {
		return err
	}

	const query = `
		INSERT INTO backup_history (
			id, connection_id, connection_name, databases_json, format,
			file_path, encrypted, status, started_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	enc := 0
	if rec.Encrypted {
		enc = 1
	}

	_, err = r.db.ExecContext(ctx, query,
		rec.ID, nullStr(rec.ConnectionID), rec.ConnectionName, string(dbsJSON),
		string(rec.Format), rec.FilePath, enc, string(rec.Status),
		rec.StartedAt.Format(time.RFC3339),
	)
	return err
}

func (r *BackupHistoryRepository) MarkSuccess(ctx context.Context, id string, summary *domain.ExportSummary) error {
	now := time.Now().UTC()
	const query = `
		UPDATE backup_history
		SET status = 'success',
		    file_path = ?,
		    file_size_bytes = ?,
		    uncompressed_size_bytes = ?,
		    uncompressed_sha256 = ?,
		    payload_sha256 = ?,
		    finished_at = ?,
		    duration_ms = ?
		WHERE id = ?`

	_, err := r.db.ExecContext(ctx, query,
		summary.FilePath, summary.FileSizeBytes, summary.UncompressedSizeBytes,
		summary.UncompressedSHA256, summary.PayloadSHA256,
		now.Format(time.RFC3339), summary.Duration.Milliseconds(), id,
	)
	return err
}

func (r *BackupHistoryRepository) MarkFailure(ctx context.Context, id string, status domain.BackupStatus, errMsg string) error {
	now := time.Now().UTC()
	const query = `
		UPDATE backup_history
		SET status = ?, error_message = ?, finished_at = ?
		WHERE id = ?`

	_, err := r.db.ExecContext(ctx, query, string(status), errMsg, now.Format(time.RFC3339), id)
	return err
}

func (r *BackupHistoryRepository) UpdateVerificationByPath(ctx context.Context, filePath, verificationStatus string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.db.ExecContext(ctx,
		`UPDATE backup_history SET verified_at = ?, verification_status = ? WHERE file_path = ?`,
		now, verificationStatus, filePath,
	)
	return err
}

func (r *BackupHistoryRepository) GetByID(ctx context.Context, id string) (*domain.BackupRecord, error) {
	const query = `
		SELECT id, connection_id, connection_name, databases_json, format,
		       file_path, file_size_bytes, uncompressed_size_bytes,
		       uncompressed_sha256, payload_sha256, encrypted, status,
		       error_message, started_at, finished_at, duration_ms,
		       verified_at, verification_status
		FROM backup_history
		WHERE id = ?`

	rec, err := scanBackupRecord(r.db.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return rec, err
}

func (r *BackupHistoryRepository) List(ctx context.Context, limit int) ([]domain.BackupRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	const query = `
		SELECT id, connection_id, connection_name, databases_json, format,
		       file_path, file_size_bytes, uncompressed_size_bytes,
		       uncompressed_sha256, payload_sha256, encrypted, status,
		       error_message, started_at, finished_at, duration_ms,
		       verified_at, verification_status
		FROM backup_history
		ORDER BY started_at DESC
		LIMIT ?`

	rows, err := r.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("list backup history: %w", err)
	}
	defer rows.Close()

	var out []domain.BackupRecord
	for rows.Next() {
		rec, err := scanBackupRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rec)
	}
	return out, rows.Err()
}

func scanBackupRecord(s rowScanner) (*domain.BackupRecord, error) {
	var rec domain.BackupRecord
	var connID, uncompSHA, payloadSHA, errMsg, finishedStr, verifiedStr, verifyStatus sql.NullString
	var dbsJSON, formatStr, statusStr, startedStr string
	var encInt int
	var durMs sql.NullInt64

	err := s.Scan(
		&rec.ID, &connID, &rec.ConnectionName, &dbsJSON, &formatStr,
		&rec.FilePath, &rec.FileSizeBytes, &rec.UncompressedSizeBytes,
		&uncompSHA, &payloadSHA, &encInt, &statusStr,
		&errMsg, &startedStr, &finishedStr, &durMs,
		&verifiedStr, &verifyStatus,
	)
	if err != nil {
		return nil, err
	}

	_ = json.Unmarshal([]byte(dbsJSON), &rec.Databases)
	rec.ConnectionID = connID.String
	rec.Format = domain.BackupFormat(formatStr)
	rec.UncompressedSHA256 = uncompSHA.String
	rec.PayloadSHA256 = payloadSHA.String
	rec.Encrypted = encInt == 1
	rec.Status = domain.BackupStatus(statusStr)
	rec.ErrorMessage = errMsg.String
	rec.StartedAt, _ = time.Parse(time.RFC3339, startedStr)
	if finishedStr.Valid {
		t, _ := time.Parse(time.RFC3339, finishedStr.String)
		rec.FinishedAt = &t
	}
	rec.DurationMs = durMs.Int64
	if verifiedStr.Valid {
		t, _ := time.Parse(time.RFC3339, verifiedStr.String)
		rec.VerifiedAt = &t
	}
	rec.VerificationStatus = verifyStatus.String
	return &rec, nil
}