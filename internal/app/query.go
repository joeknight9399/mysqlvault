package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

func (s *VaultService) ListTables(ctx context.Context, connName, dbName string) ([]domain.TableInfo, error) {
	_, db, err := s.openConnectionByName(ctx, connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	const q = `
		SELECT
			TABLE_NAME,
			TABLE_TYPE,
			COALESCE(ENGINE, ''),
			COALESCE(TABLE_ROWS, 0),
			COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0),
			COALESCE(AUTO_INCREMENT, 0)
		FROM INFORMATION_SCHEMA.TABLES
		WHERE TABLE_SCHEMA = ?
		ORDER BY TABLE_TYPE ASC, TABLE_NAME ASC`

	rows, err := db.QueryContext(ctx, q, dbName)
	if err != nil {
		return nil, fmt.Errorf("list tables in %s: %w", dbName, err)
	}
	defer rows.Close()

	var tables []domain.TableInfo
	for rows.Next() {
		var t domain.TableInfo
		if err := rows.Scan(&t.Name, &t.Type, &t.Engine, &t.RowEstimate, &t.DataLength, &t.AutoIncrement); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	return tables, rows.Err()
}

func (s *VaultService) DescribeTable(ctx context.Context, connName, dbName, tableName string) ([]domain.ColumnInfo, error) {
	_, db, err := s.openConnectionByName(ctx, connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	const q = `
		SELECT
			COLUMN_NAME,
			DATA_TYPE,
			COLUMN_TYPE,
			IS_NULLABLE,
			COALESCE(COLUMN_KEY, ''),
			COALESCE(COLUMN_DEFAULT, ''),
			COALESCE(EXTRA, '')
		FROM INFORMATION_SCHEMA.COLUMNS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION ASC`

	rows, err := db.QueryContext(ctx, q, dbName, tableName)
	if err != nil {
		return nil, fmt.Errorf("describe %s.%s: %w", dbName, tableName, err)
	}
	defer rows.Close()

	var cols []domain.ColumnInfo
	for rows.Next() {
		var c domain.ColumnInfo
		var nullableStr string
		if err := rows.Scan(&c.Name, &c.DataType, &c.ColumnType, &nullableStr, &c.Key, &c.DefaultVal, &c.Extra); err != nil {
			return nil, err
		}
		c.Nullable = strings.EqualFold(nullableStr, "YES")
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func (s *VaultService) ExecuteQuery(ctx context.Context, connName string, req domain.QueryRequest) (*domain.QueryResult, error) {
	cleanSQL := strings.TrimSpace(req.SQL)
	if cleanSQL == "" {
		return nil, fmt.Errorf("%w: SQL query is empty", domain.ErrSQLSyntaxExecution)
	}

	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = 500
	}
	if maxRows > 5000 {
		maxRows = 5000
	}

	queryCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	_, db, err := s.openConnectionByName(queryCtx, connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	// Pin a dedicated connection so USE <database> applies to the subsequent query.
	conn, err := db.Conn(queryCtx)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrConnectionFailed, err)
	}
	defer conn.Close()

	if dbName := strings.TrimSpace(req.Database); dbName != "" {
		escapedDB := "`" + strings.ReplaceAll(dbName, "`", "``") + "`"
		if _, err := conn.ExecContext(queryCtx, "USE "+escapedDB); err != nil {
			return nil, fmt.Errorf("%w: switch database %s: %v", domain.ErrSQLSyntaxExecution, dbName, err)
		}
	}

	start := time.Now()
	if isReadResultSetQuery(cleanSQL) {
		rows, err := conn.QueryContext(queryCtx, cleanSQL)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrSQLSyntaxExecution, err)
		}
		defer rows.Close()

		cols, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		colTypes, _ := rows.ColumnTypes()
		typeNames := make([]string, len(colTypes))
		for i, ct := range colTypes {
			typeNames[i] = ct.DatabaseTypeName()
		}

		resultRows := make([][]any, 0)
		truncated := false

		for rows.Next() {
			if len(resultRows) >= maxRows {
				truncated = true
				break
			}
			rawVals := make([]any, len(cols))
			scanArgs := make([]any, len(cols))
			for i := range rawVals {
				scanArgs[i] = &rawVals[i]
			}
			if err := rows.Scan(scanArgs...); err != nil {
				return nil, err
			}
			formatted := make([]any, len(cols))
			for i, v := range rawVals {
				formatted[i] = formatQueryCell(v)
			}
			resultRows = append(resultRows, formatted)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrSQLSyntaxExecution, err)
		}

		return &domain.QueryResult{
			Kind:         "rows",
			Columns:      cols,
			ColumnTypes:  typeNames,
			Rows:         resultRows,
			RowsReturned: len(resultRows),
			Truncated:    truncated,
			DurationMs:   time.Since(start).Milliseconds(),
			ExecutedSQL:  cleanSQL,
		}, nil
	}

	execRes, err := conn.ExecContext(queryCtx, cleanSQL)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrSQLSyntaxExecution, err)
	}
	affected, _ := execRes.RowsAffected()
	lastID, _ := execRes.LastInsertId()

	return &domain.QueryResult{
		Kind:         "exec",
		RowsAffected: affected,
		LastInsertID: lastID,
		DurationMs:   time.Since(start).Milliseconds(),
		ExecutedSQL:  cleanSQL,
	}, nil
}

func isReadResultSetQuery(sqlText string) bool {
	s := strings.TrimSpace(sqlText)
	for {
		s = strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(s, "--") || strings.HasPrefix(s, "#"):
			if nl := strings.IndexByte(s, '\n'); nl >= 0 {
				s = s[nl+1:]
			} else {
				return false
			}
		case strings.HasPrefix(s, "/*"):
			if end := strings.Index(s, "*/"); end >= 0 {
				s = s[end+2:]
			} else {
				return false
			}
		default:
			fields := strings.Fields(s)
			if len(fields) == 0 {
				return false
			}
			kw := strings.ToUpper(strings.TrimLeft(fields[0], "("))
			switch kw {
			case "SELECT", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "WITH":
				return true
			default:
				return false
			}
		}
	}
}

func formatQueryCell(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case []byte:
		if len(val) == 0 {
			return ""
		}
		if utf8.Valid(val) && !bytes.ContainsRune(val, 0) {
			return string(val)
		}
		return "0x" + strings.ToUpper(hex.EncodeToString(val))
	case time.Time:
		if val.Nanosecond() == 0 {
			return val.Format("2006-01-02 15:04:05")
		}
		return val.Format("2006-01-02 15:04:05.000000")
	case int64, float64, bool, string:
		return val
	default:
		return fmt.Sprint(val)
	}
}
