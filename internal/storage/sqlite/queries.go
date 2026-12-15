package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

type QueryHistoryRepository struct {
	db *sql.DB
}

func NewQueryHistoryRepository(db *sql.DB) *QueryHistoryRepository {
	r := &QueryHistoryRepository{db: db}
	_ = r.ensureSchema()
	return r
}

func (r *QueryHistoryRepository) ensureSchema() error {
	if r.db == nil {
		return nil
	}
	const ddl = `
	CREATE TABLE IF NOT EXISTS query_history (
		id              TEXT PRIMARY KEY,
		connection_name TEXT NOT NULL,
		database_name   TEXT,
		sql_text        TEXT NOT NULL,
		title           TEXT,
		saved           INTEGER NOT NULL DEFAULT 0,
		status          TEXT NOT NULL DEFAULT 'success',
		rows_count      INTEGER NOT NULL DEFAULT 0,
		duration_ms     INTEGER NOT NULL DEFAULT 0,
		error_message   TEXT,
		executed_at     TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_query_history_exec_at ON query_history(executed_at DESC);
	CREATE INDEX IF NOT EXISTS idx_query_history_saved ON query_history(saved, executed_at DESC);`
	_, err := r.db.Exec(ddl)
	return err
}

func (r *QueryHistoryRepository) Record(ctx context.Context, entry *domain.QueryHistoryEntry) error {
	if r.db == nil {
		return nil
	}
	now := time.Now().UTC()
	if entry.ExecutedAt.IsZero() {
		entry.ExecutedAt = now
	}
	trimmedSQL := strings.TrimSpace(entry.SQL)
	if trimmedSQL == "" {
		return nil
	}
	entry.SQL = trimmedSQL

	// Deduplicate if the exact same un-saved query was the most recent entry on this connection/schema.
	var lastID, lastConn, lastDB, lastSQL, lastStatus string
	var lastSaved int
	err := r.db.QueryRowContext(ctx, `
		SELECT id, connection_name, COALESCE(database_name, ''), sql_text, status, saved
		FROM query_history
		ORDER BY executed_at DESC
		LIMIT 1`).Scan(&lastID, &lastConn, &lastDB, &lastSQL, &lastStatus, &lastSaved)

	if err == nil && lastSaved == 0 &&
		lastConn == entry.ConnectionName &&
		lastDB == entry.Database &&
		lastSQL == entry.SQL &&
		lastStatus == entry.Status {
		_, updErr := r.db.ExecContext(ctx, `
			UPDATE query_history
			SET rows_count = ?, duration_ms = ?, error_message = ?, executed_at = ?
			WHERE id = ?`,
			entry.RowsCount, entry.DurationMs, nullStr(entry.ErrorMessage),
			entry.ExecutedAt.Format(time.RFC3339Nano), lastID,
		)
		return updErr
	}

	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}

	_, err = r.db.ExecContext(ctx, `
		INSERT INTO query_history (
			id, connection_name, database_name, sql_text, title, saved,
			status, rows_count, duration_ms, error_message, executed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.ConnectionName, nullStr(entry.Database), entry.SQL,
		nullStr(entry.Title), boolInt(entry.Saved), entry.Status,
		entry.RowsCount, entry.DurationMs, nullStr(entry.ErrorMessage),
		entry.ExecutedAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("record query history: %w", err)
	}

	// Keep recent un-saved history bounded at 250 items while preserving all saved snippets.
	_, _ = r.db.ExecContext(ctx, `
		DELETE FROM query_history
		WHERE saved = 0 AND id NOT IN (
			SELECT id FROM query_history WHERE saved = 0 ORDER BY executed_at DESC LIMIT 250
		)`)
	return nil
}

func (r *QueryHistoryRepository) List(ctx context.Context, connName string, savedOnly bool, limit int) ([]domain.QueryHistoryEntry, error) {
	if r.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 100
	}

	var query string
	var args []any

	switch {
	case savedOnly && connName != "":
		query = `
			SELECT id, connection_name, COALESCE(database_name, ''), sql_text, COALESCE(title, ''),
			       saved, status, rows_count, duration_ms, COALESCE(error_message, ''), executed_at
			FROM query_history
			WHERE saved = 1 AND connection_name = ?
			ORDER BY executed_at DESC
			LIMIT ?`
		args = []any{connName, limit}
	case savedOnly:
		query = `
			SELECT id, connection_name, COALESCE(database_name, ''), sql_text, COALESCE(title, ''),
			       saved, status, rows_count, duration_ms, COALESCE(error_message, ''), executed_at
			FROM query_history
			WHERE saved = 1
			ORDER BY executed_at DESC
			LIMIT ?`
		args = []any{limit}
	case connName != "":
		query = `
			SELECT id, connection_name, COALESCE(database_name, ''), sql_text, COALESCE(title, ''),
			       saved, status, rows_count, duration_ms, COALESCE(error_message, ''), executed_at
			FROM query_history
			WHERE connection_name = ?
			ORDER BY executed_at DESC
			LIMIT ?`
		args = []any{connName, limit}
	default:
		query = `
			SELECT id, connection_name, COALESCE(database_name, ''), sql_text, COALESCE(title, ''),
			       saved, status, rows_count, duration_ms, COALESCE(error_message, ''), executed_at
			FROM query_history
			ORDER BY executed_at DESC
			LIMIT ?`
		args = []any{limit}
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list query history: %w", err)
	}
	defer rows.Close()

	var entries []domain.QueryHistoryEntry
	for rows.Next() {
		var e domain.QueryHistoryEntry
		var savedInt int
		var execStr string
		if err := rows.Scan(
			&e.ID, &e.ConnectionName, &e.Database, &e.SQL, &e.Title,
			&savedInt, &e.Status, &e.RowsCount, &e.DurationMs, &e.ErrorMessage, &execStr,
		); err != nil {
			return nil, err
		}
		e.Saved = savedInt == 1
		e.ExecutedAt, _ = time.Parse(time.RFC3339Nano, execStr)
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (r *QueryHistoryRepository) ToggleSaved(ctx context.Context, id string, saved bool, title string) error {
	if r.db == nil {
		return nil
	}
	res, err := r.db.ExecContext(ctx,
		`UPDATE query_history SET saved = ?, title = ? WHERE id = ?`,
		boolInt(saved), nullStr(strings.TrimSpace(title)), id,
	)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *QueryHistoryRepository) Delete(ctx context.Context, id string) error {
	if r.db == nil {
		return nil
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM query_history WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 && !errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return nil
}

func (r *QueryHistoryRepository) ClearUnsaved(ctx context.Context, connName string) error {
	if r.db == nil {
		return nil
	}
	if connName != "" {
		_, err := r.db.ExecContext(ctx, `DELETE FROM query_history WHERE saved = 0 AND connection_name = ?`, connName)
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM query_history WHERE saved = 0`)
	return err
}
