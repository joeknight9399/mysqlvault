package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

type ScheduleRepository struct {
	db *sql.DB
}

func NewScheduleRepository(db *sql.DB) *ScheduleRepository {
	r := &ScheduleRepository{db: db}
	_ = r.ensureSchema()
	return r
}

func (r *ScheduleRepository) ensureSchema() error {
	const createDDL = `
	CREATE TABLE IF NOT EXISTS schedules (
		id              TEXT PRIMARY KEY,
		name            TEXT NOT NULL UNIQUE,
		connection_id   TEXT NOT NULL,
		connection_name TEXT NOT NULL,
		databases_json  TEXT NOT NULL,
		cron_expr       TEXT NOT NULL,
		format          TEXT NOT NULL DEFAULT 'mvault',
		output_dir      TEXT,
		encrypted       INTEGER NOT NULL DEFAULT 0,
		keep_last       INTEGER NOT NULL DEFAULT 0,
		max_age_days    INTEGER NOT NULL DEFAULT 0,
		enabled         INTEGER NOT NULL DEFAULT 1,
		last_run_at     TEXT,
		next_run_at     TEXT,
		last_status     TEXT,
		last_error      TEXT,
		created_at      TEXT NOT NULL,
		updated_at      TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_schedules_enabled_next ON schedules(enabled, next_run_at);`

	if _, err := r.db.Exec(createDDL); err != nil {
		return err
	}

	cols, err := r.tableColumns("schedules")
	if err != nil {
		return err
	}

	required := []string{
		"id", "name", "connection_id", "connection_name", "databases_json", "cron_expr",
		"format", "output_dir", "encrypted", "keep_last", "max_age_days", "enabled",
		"last_run_at", "next_run_at", "last_status", "last_error", "created_at", "updated_at",
	}

	needsRecreate := len(cols) != len(required)
	if !needsRecreate {
		for _, req := range required {
			if !cols[req] {
				needsRecreate = true
				break
			}
		}
	}

	if needsRecreate {
		_, _ = r.db.Exec("PRAGMA foreign_keys = OFF;")
		_, err := r.db.Exec("DROP TABLE IF EXISTS schedules;\n" + createDDL)
		_, _ = r.db.Exec("PRAGMA foreign_keys = ON;")
		return err
	}
	return nil
}

func (r *ScheduleRepository) tableColumns(table string) (map[string]bool, error) {
	rows, err := r.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func (r *ScheduleRepository) Create(ctx context.Context, s *domain.Schedule) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if s.Format == "" {
		s.Format = domain.FormatMVault
	}
	now := time.Now().UTC()
	s.CreatedAt = now
	s.UpdatedAt = now

	dbsJSON, err := json.Marshal(s.Databases)
	if err != nil {
		return err
	}

	const query = `
		INSERT INTO schedules (
			id, name, connection_id, connection_name, databases_json, cron_expr,
			format, output_dir, encrypted, keep_last, max_age_days, enabled,
			next_run_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	_, err = r.db.ExecContext(ctx, query,
		s.ID, s.Name, s.ConnectionID, s.ConnectionName, string(dbsJSON), s.CronExpr,
		string(s.Format), nullStr(s.OutputDir), boolInt(s.Encrypted), s.KeepLast, s.MaxAgeDays,
		boolInt(s.Enabled), nullTime(s.NextRunAt),
		s.CreatedAt.Format(time.RFC3339), s.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("insert schedule %q: %w", s.Name, err)
	}
	return nil
}

func (r *ScheduleRepository) GetByName(ctx context.Context, name string) (*domain.Schedule, error) {
	const query = `
		SELECT id, name, connection_id, connection_name, databases_json, cron_expr,
		       format, output_dir, encrypted, keep_last, max_age_days, enabled,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at
		FROM schedules WHERE name = ?`
	s, err := scanSchedule(r.db.QueryRowContext(ctx, query, name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return s, err
}

func (r *ScheduleRepository) List(ctx context.Context) ([]domain.Schedule, error) {
	const query = `
		SELECT id, name, connection_id, connection_name, databases_json, cron_expr,
		       format, output_dir, encrypted, keep_last, max_age_days, enabled,
		       last_run_at, next_run_at, last_status, last_error, created_at, updated_at
		FROM schedules ORDER BY name ASC`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []domain.Schedule
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *s)
	}
	return list, rows.Err()
}

func (r *ScheduleRepository) SetEnabled(ctx context.Context, name string, enabled bool, nextRun *time.Time) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := r.db.ExecContext(ctx,
		`UPDATE schedules SET enabled = ?, next_run_at = ?, updated_at = ? WHERE name = ?`,
		boolInt(enabled), nullTime(nextRun), now, name,
	)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *ScheduleRepository) UpdateRunState(ctx context.Context, id string, lastRun time.Time, nextRun *time.Time, status, errMsg string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.db.ExecContext(ctx, `
		UPDATE schedules
		SET last_run_at = ?, next_run_at = ?, last_status = ?, last_error = ?, updated_at = ?
		WHERE id = ?`,
		lastRun.UTC().Format(time.RFC3339), nullTime(nextRun), status, nullStr(errMsg), now, id,
	)
	return err
}

func (r *ScheduleRepository) DeleteByName(ctx context.Context, name string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM schedules WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *ScheduleRepository) PruneBackups(ctx context.Context, connName string, keepLast, maxAgeDays int, now time.Time) (int, error) {
	if keepLast <= 0 && maxAgeDays <= 0 {
		return 0, nil
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT id, file_path, started_at
		FROM backup_history
		WHERE connection_name = ? AND status = 'success'
		ORDER BY started_at DESC`, connName)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	type candidate struct {
		id        string
		filePath  string
		startedAt time.Time
	}
	var items []candidate
	for rows.Next() {
		var c candidate
		var startedStr string
		if err := rows.Scan(&c.id, &c.filePath, &startedStr); err != nil {
			return 0, err
		}
		c.startedAt, _ = time.Parse(time.RFC3339, startedStr)
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	var cutoff time.Time
	if maxAgeDays > 0 {
		cutoff = now.UTC().AddDate(0, 0, -maxAgeDays)
	}

	pruned := 0
	for i, item := range items {
		if i == 0 {
			continue
		}
		exceedsCount := keepLast > 0 && i >= keepLast
		exceedsAge := maxAgeDays > 0 && !item.startedAt.IsZero() && item.startedAt.Before(cutoff)

		if exceedsCount || exceedsAge {
			if item.filePath != "" {
				if err := os.Remove(item.filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
					continue
				}
			}
			if _, err := r.db.ExecContext(ctx, `DELETE FROM backup_history WHERE id = ?`, item.id); err == nil {
				pruned++
			}
		}
	}
	return pruned, nil
}

func scanSchedule(s rowScanner) (*domain.Schedule, error) {
	var sc domain.Schedule
	var dbsJSON, formatStr, createdStr, updatedStr string
	var outDir, lastRunStr, nextRunStr, lastStatus, lastErr sql.NullString
	var encInt, enabledInt int

	err := s.Scan(
		&sc.ID, &sc.Name, &sc.ConnectionID, &sc.ConnectionName, &dbsJSON, &sc.CronExpr,
		&formatStr, &outDir, &encInt, &sc.KeepLast, &sc.MaxAgeDays, &enabledInt,
		&lastRunStr, &nextRunStr, &lastStatus, &lastErr, &createdStr, &updatedStr,
	)
	if err != nil {
		return nil, err
	}

	_ = json.Unmarshal([]byte(dbsJSON), &sc.Databases)
	sc.Format = domain.BackupFormat(formatStr)
	sc.OutputDir = outDir.String
	sc.Encrypted = encInt == 1
	sc.Enabled = enabledInt == 1
	sc.LastStatus = lastStatus.String
	sc.LastError = lastErr.String
	sc.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	sc.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	if lastRunStr.Valid {
		t, _ := time.Parse(time.RFC3339, lastRunStr.String)
		sc.LastRunAt = &t
	}
	if nextRunStr.Valid {
		t, _ := time.Parse(time.RFC3339, nextRunStr.String)
		sc.NextRunAt = &t
	}
	return &sc, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullTime(t *time.Time) sql.NullString {
	if t == nil || t.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(time.RFC3339), Valid: true}
}