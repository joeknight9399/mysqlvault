package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
)

func (s *VaultService) queryHistoryRepo() *sqlite.QueryHistoryRepository {
	if s.queryHistory != nil {
		return s.queryHistory
	}
	if s.stateDB == nil {
		return nil
	}
	s.queryHistory = sqlite.NewQueryHistoryRepository(s.stateDB)
	return s.queryHistory
}

func (s *VaultService) ListTables(ctx context.Context, connName, dbName string) ([]domain.TableInfo, error) {
	_, db, err := s.getPooledDB(ctx, connName, dbName)
	if err != nil {
		return nil, err
	}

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
	_, db, err := s.getPooledDB(ctx, connName, dbName)
	if err != nil {
		return nil, err
	}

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
	totalStart := time.Now()

	cleanSQL := strings.TrimSpace(req.SQL)
	if cleanSQL == "" {
		return nil, fmt.Errorf("%w: SQL query is empty", domain.ErrSQLSyntaxExecution)
	}

	statements := splitSQLStatements(cleanSQL)
	if len(statements) == 0 {
		return nil, fmt.Errorf("%w: SQL query contains only comments", domain.ErrSQLSyntaxExecution)
	}

	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = 500
	}
	if maxRows > 5000 {
		maxRows = 5000
	}

	queryCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	initialDB := strings.TrimSpace(req.Database)
	connProfile, db, err := s.getPooledDB(queryCtx, connName, initialDB)
	if err != nil {
		return nil, err
	}

	// Pin a pooled connection for multi-statement scripts; do NOT close db so the TCP/TLS socket stays warm.
	conn, err := db.Conn(queryCtx)
	if err != nil {
		s.evictConnectionPools(connProfile.ID)
		return nil, fmt.Errorf("%w: %v", domain.ErrConnectionFailed, err)
	}
	defer conn.Close()

	activeDB := initialDB
	switchedSchema := false
	var stmtResults []domain.StatementResult

	recordOutcome := func(status string, rowsCount, durMs int64, errMsg string) {
		if repo := s.queryHistoryRepo(); repo != nil {
			_ = repo.Record(context.Background(), &domain.QueryHistoryEntry{
				ConnectionName: connName,
				Database:       activeDB,
				SQL:            cleanSQL,
				Status:         status,
				RowsCount:      rowsCount,
				DurationMs:     durMs,
				ErrorMessage:   errMsg,
			})
		}
	}

	for idx, stmt := range statements {
		stmtStart := time.Now()

		// Handle inline USE <schema> statements and sync activeDB back to the UI.
		if targetDB, isUse := parseUseDatabase(stmt); isUse {
			escapedDB := "`" + strings.ReplaceAll(targetDB, "`", "``") + "`"
			if _, err := conn.ExecContext(queryCtx, "USE "+escapedDB); err != nil {
				msg := fmt.Sprintf("statement #%d failed: %v", idx+1, err)
				recordOutcome("error", 0, time.Since(totalStart).Milliseconds(), msg)
				return nil, fmt.Errorf("%w: %s", domain.ErrSQLSyntaxExecution, msg)
			}
			activeDB = targetDB
			switchedSchema = true
			stmtResults = append(stmtResults, domain.StatementResult{
				Index:        len(stmtResults) + 1,
				Statement:    stmt,
				Kind:         "exec",
				RowsAffected: 0,
				DurationMs:   time.Since(stmtStart).Milliseconds(),
			})
			continue
		}

		// Pure write/DDL/control commands use ExecContext so RowsAffected and LastInsertId are captured.
		if isExecOnlyStatement(stmt) {
			execRes, err := conn.ExecContext(queryCtx, stmt)
			if err != nil {
				msg := fmt.Sprintf("statement #%d failed: %v", idx+1, err)
				recordOutcome("error", 0, time.Since(totalStart).Milliseconds(), msg)
				return nil, fmt.Errorf("%w: %s", domain.ErrSQLSyntaxExecution, msg)
			}
			affected, _ := execRes.RowsAffected()
			lastID, _ := execRes.LastInsertId()

			stmtResults = append(stmtResults, domain.StatementResult{
				Index:        len(stmtResults) + 1,
				Statement:    stmt,
				Kind:         "exec",
				RowsAffected: affected,
				LastInsertID: lastID,
				DurationMs:   time.Since(stmtStart).Milliseconds(),
			})
			continue
		}

		// Everything else (SELECT, SHOW, DESCRIBE, EXPLAIN, WITH, CALL, TABLE, VALUES, etc.)
		// runs through QueryContext, which handles single result sets, multi-result procedures,
		// and zero-result statements alike.
		execStmt := applyServerRowLimit(stmt, maxRows)
		rows, err := conn.QueryContext(queryCtx, execStmt)
		if err != nil {
			msg := fmt.Sprintf("statement #%d failed: %v", idx+1, err)
			recordOutcome("error", 0, time.Since(totalStart).Milliseconds(), msg)
			return nil, fmt.Errorf("%w: %s", domain.ErrSQLSyntaxExecution, msg)
		}

		subIdx := 0
		for {
			cols, err := rows.Columns()
			if err != nil {
				_ = rows.Close()
				msg := fmt.Sprintf("statement #%d failed: %v", idx+1, err)
				recordOutcome("error", 0, time.Since(totalStart).Milliseconds(), msg)
				return nil, fmt.Errorf("%w: %s", domain.ErrSQLSyntaxExecution, msg)
			}

			if len(cols) > 0 {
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
						_ = rows.Close()
						return nil, err
					}
					formatted := make([]any, len(cols))
					for i, v := range rawVals {
						formatted[i] = formatQueryCell(v)
					}
					resultRows = append(resultRows, formatted)
				}

				stmtResults = append(stmtResults, domain.StatementResult{
					Index:        len(stmtResults) + 1,
					Statement:    stmt,
					Kind:         "rows",
					Columns:      cols,
					ColumnTypes:  typeNames,
					Rows:         resultRows,
					RowsReturned: len(resultRows),
					Truncated:    truncated,
					DurationMs:   time.Since(stmtStart).Milliseconds(),
				})
				subIdx++
			}

			if !rows.NextResultSet() {
				break
			}
		}

		if err := rows.Err(); err != nil {
			_ = rows.Close()
			msg := fmt.Sprintf("statement #%d failed: %v", idx+1, err)
			recordOutcome("error", 0, time.Since(totalStart).Milliseconds(), msg)
			return nil, fmt.Errorf("%w: %s", domain.ErrSQLSyntaxExecution, msg)
		}
		_ = rows.Close()

		if subIdx == 0 {
			stmtResults = append(stmtResults, domain.StatementResult{
				Index:        len(stmtResults) + 1,
				Statement:    stmt,
				Kind:         "exec",
				RowsAffected: 0,
				DurationMs:   time.Since(stmtStart).Milliseconds(),
			})
		}
	}

	// Restore the pool connection's original schema if the user ran an inline USE <db> statement.
	if switchedSchema && initialDB != "" && initialDB != activeDB {
		escapedInit := "`" + strings.ReplaceAll(initialDB, "`", "``") + "`"
		_, _ = conn.ExecContext(queryCtx, "USE "+escapedInit)
	}

	totalDur := time.Since(totalStart).Milliseconds()

	primary := stmtResults[len(stmtResults)-1]
	var totalRowsCount int64
	for i := len(stmtResults) - 1; i >= 0; i-- {
		if stmtResults[i].Kind == "rows" {
			primary = stmtResults[i]
			break
		}
	}
	for _, sr := range stmtResults {
		if sr.Kind == "rows" {
			totalRowsCount += int64(sr.RowsReturned)
		} else {
			totalRowsCount += sr.RowsAffected
		}
	}

	recordOutcome("success", totalRowsCount, totalDur, "")

	return &domain.QueryResult{
		Kind:            primary.Kind,
		Columns:         primary.Columns,
		ColumnTypes:     primary.ColumnTypes,
		Rows:            primary.Rows,
		RowsReturned:    primary.RowsReturned,
		Truncated:       primary.Truncated,
		RowsAffected:    primary.RowsAffected,
		LastInsertID:    primary.LastInsertID,
		DurationMs:      totalDur,
		ExecutedSQL:     cleanSQL,
		ActiveDatabase:  activeDB,
		TotalStatements: len(stmtResults),
		Statements:      stmtResults,
	}, nil
}

// extractLeadingKeyword returns the first SQL keyword in uppercase, properly handling adjacent
// punctuation (e.g., "select*from", "select(1)", "(SELECT ...)") and leading comments.
func extractLeadingKeyword(sqlText string) string {
	s := stripLeadingSQLComments(sqlText)
	for len(s) > 0 && s[0] == '(' {
		s = stripLeadingSQLComments(s[1:])
	}
	var kw strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
			kw.WriteByte(ch)
		} else {
			break
		}
	}
	return strings.ToUpper(kw.String())
}

func isExecOnlyStatement(sqlText string) bool {
	switch extractLeadingKeyword(sqlText) {
	case "INSERT", "REPLACE", "UPDATE", "DELETE",
		"LOAD", "IMPORT",
		"CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME",
		"GRANT", "REVOKE", "SET",
		"START", "BEGIN", "COMMIT", "ROLLBACK", "SAVEPOINT", "RELEASE",
		"LOCK", "UNLOCK", "XA",
		"FLUSH", "RESET", "PURGE", "KILL", "SHUTDOWN", "RESTART",
		"INSTALL", "UNINSTALL", "CACHE",
		"PREPARE", "EXECUTE", "DEALLOCATE", "DO":
		return true
	default:
		return false
	}
}

// applyServerRowLimit appends LIMIT <maxRows+1> to bare top-level SELECT queries that lack a LIMIT
// clause so MySQL stops on the server instead of streaming tens of thousands of unread rows over WAN.
func applyServerRowLimit(stmt string, maxRows int) string {
	clean := strings.TrimSpace(strings.TrimSuffix(stripLeadingSQLComments(stmt), ";"))
	if clean == "" || strings.HasPrefix(clean, "(") {
		return stmt
	}
	if extractLeadingKeyword(clean) != "SELECT" {
		return stmt
	}

	// Scan top-level SQL words outside quotes, comments, and parentheses.
	depth := 0
	inSingle, inDouble, inBacktick := false, false, false
	inLineComment, inBlockComment := false, false
	var word strings.Builder

	checkWord := func(w string) bool {
		switch strings.ToUpper(w) {
		case "LIMIT", "INTO", "FOR", "LOCK", "UNION", "INTERSECT", "EXCEPT":
			return true
		}
		return false
	}

	for i := 0; i < len(clean); i++ {
		ch := clean[i]

		if inLineComment {
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			if ch == '*' && i+1 < len(clean) && clean[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if inSingle {
			if ch == '\\' && i+1 < len(clean) {
				i++
			} else if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			if ch == '\\' && i+1 < len(clean) {
				i++
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inBacktick {
			if ch == '`' {
				inBacktick = false
			}
			continue
		}

		if ch == '#' {
			if word.Len() > 0 && depth == 0 && checkWord(word.String()) {
				return stmt
			}
			word.Reset()
			inLineComment = true
			continue
		}
		if ch == '-' && i+1 < len(clean) && clean[i+1] == '-' &&
			(i+2 >= len(clean) || clean[i+2] == ' ' || clean[i+2] == '\t' || clean[i+2] == '\r' || clean[i+2] == '\n') {
			if word.Len() > 0 && depth == 0 && checkWord(word.String()) {
				return stmt
			}
			word.Reset()
			inLineComment = true
			i++
			continue
		}
		if ch == '/' && i+1 < len(clean) && clean[i+1] == '*' {
			if word.Len() > 0 && depth == 0 && checkWord(word.String()) {
				return stmt
			}
			word.Reset()
			inBlockComment = true
			i++
			continue
		}

		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '`':
			inBacktick = true
		case '(':
			if word.Len() > 0 && depth == 0 && checkWord(word.String()) {
				return stmt
			}
			word.Reset()
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && (unicode.IsLetter(rune(ch)) || ch == '_') {
				word.WriteByte(ch)
			} else {
				if word.Len() > 0 && depth == 0 && checkWord(word.String()) {
					return stmt
				}
				word.Reset()
			}
		}
	}
	if word.Len() > 0 && depth == 0 && checkWord(word.String()) {
		return stmt
	}

	return fmt.Sprintf("%s\nLIMIT %d", clean, maxRows+1)
}

// --- Query History & Saved Snippets ---

func (s *VaultService) ListQueryHistory(ctx context.Context, connName string, savedOnly bool, limit int) ([]domain.QueryHistoryEntry, error) {
	repo := s.queryHistoryRepo()
	if repo == nil {
		return nil, nil
	}
	return repo.List(ctx, connName, savedOnly, limit)
}

func (s *VaultService) ToggleSaveQuery(ctx context.Context, id string, saved bool, title string) error {
	repo := s.queryHistoryRepo()
	if repo == nil {
		return nil
	}
	return repo.ToggleSaved(ctx, id, saved, title)
}

func (s *VaultService) DeleteQueryHistory(ctx context.Context, id string) error {
	repo := s.queryHistoryRepo()
	if repo == nil {
		return nil
	}
	return repo.Delete(ctx, id)
}

func (s *VaultService) ClearQueryHistory(ctx context.Context, connName string) error {
	repo := s.queryHistoryRepo()
	if repo == nil {
		return nil
	}
	return repo.ClearUnsaved(ctx, connName)
}

func splitSQLStatements(script string) []string {
	var statements []string
	var buf strings.Builder
	delimiter := ";"

	inSingle := false
	inDouble := false
	inBacktick := false
	inLineComment := false
	inBlockComment := false

	n := len(script)
	i := 0

	for i < n {
		ch := script[i]

		if inLineComment {
			buf.WriteByte(ch)
			if ch == '\n' {
				inLineComment = false
			}
			i++
			continue
		}

		if inBlockComment {
			buf.WriteByte(ch)
			if ch == '*' && i+1 < n && script[i+1] == '/' {
				buf.WriteByte('/')
				inBlockComment = false
				i += 2
				continue
			}
			i++
			continue
		}

		if inSingle {
			buf.WriteByte(ch)
			if ch == '\\' && i+1 < n {
				buf.WriteByte(script[i+1])
				i += 2
				continue
			}
			if ch == '\'' {
				if i+1 < n && script[i+1] == '\'' {
					buf.WriteByte('\'')
					i += 2
					continue
				}
				inSingle = false
			}
			i++
			continue
		}

		if inDouble {
			buf.WriteByte(ch)
			if ch == '\\' && i+1 < n {
				buf.WriteByte(script[i+1])
				i += 2
				continue
			}
			if ch == '"' {
				if i+1 < n && script[i+1] == '"' {
					buf.WriteByte('"')
					i += 2
					continue
				}
				inDouble = false
			}
			i++
			continue
		}

		if inBacktick {
			buf.WriteByte(ch)
			if ch == '`' {
				if i+1 < n && script[i+1] == '`' {
					buf.WriteByte('`')
					i += 2
					continue
				}
				inBacktick = false
			}
			i++
			continue
		}

		if strings.TrimSpace(buf.String()) == "" && (i == 0 || script[i-1] == '\n') {
			rest := script[i:]
			if len(rest) >= 10 && strings.EqualFold(rest[:9], "DELIMITER") && (rest[9] == ' ' || rest[9] == '\t') {
				lineEnd := strings.IndexByte(rest, '\n')
				var line string
				if lineEnd >= 0 {
					line = rest[:lineEnd]
					i += lineEnd + 1
				} else {
					line = rest
					i = n
				}
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					delimiter = fields[1]
				}
				continue
			}
		}

		if ch == '#' {
			inLineComment = true
			buf.WriteByte(ch)
			i++
			continue
		}
		if ch == '-' && i+1 < n && script[i+1] == '-' {
			if i+2 >= n || script[i+2] == ' ' || script[i+2] == '\t' || script[i+2] == '\r' || script[i+2] == '\n' {
				inLineComment = true
				buf.WriteString("--")
				i += 2
				continue
			}
		}
		if ch == '/' && i+1 < n && script[i+1] == '*' {
			inBlockComment = true
			buf.WriteString("/*")
			i += 2
			continue
		}

		if ch == '\'' {
			inSingle = true
			buf.WriteByte(ch)
			i++
			continue
		}
		if ch == '"' {
			inDouble = true
			buf.WriteByte(ch)
			i++
			continue
		}
		if ch == '`' {
			inBacktick = true
			buf.WriteByte(ch)
			i++
			continue
		}

		if delimiter != "" && strings.HasPrefix(script[i:], delimiter) {
			stmt := stripLeadingSQLComments(buf.String())
			if stmt != "" {
				statements = append(statements, stmt)
			}
			buf.Reset()
			i += len(delimiter)
			continue
		}

		buf.WriteByte(ch)
		i++
	}

	if tail := stripLeadingSQLComments(buf.String()); tail != "" {
		statements = append(statements, tail)
	}
	return statements
}

func stripLeadingSQLComments(sqlText string) string {
	s := strings.TrimSpace(sqlText)
	for {
		s = strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(s, "--") || strings.HasPrefix(s, "#"):
			if nl := strings.IndexByte(s, '\n'); nl >= 0 {
				s = s[nl+1:]
			} else {
				return ""
			}
		case strings.HasPrefix(s, "/*") && !strings.HasPrefix(s, "/*!"):
			if end := strings.Index(s, "*/"); end >= 0 {
				s = s[end+2:]
			} else {
				return ""
			}
		default:
			return strings.TrimSpace(s)
		}
	}
}

func parseUseDatabase(stmt string) (string, bool) {
	s := stripLeadingSQLComments(stmt)
	if extractLeadingKeyword(s) != "USE" {
		return "", false
	}
	rest := stripLeadingSQLComments(s[3:])
	if rest == "" {
		return "", false
	}

	var db string
	if rest[0] == '`' || rest[0] == '"' || rest[0] == '\'' {
		quote := rest[0]
		end := strings.IndexByte(rest[1:], quote)
		if end < 0 {
			return "", false
		}
		db = rest[1 : 1+end]
		tail := stripLeadingSQLComments(strings.TrimSuffix(rest[2+end:], ";"))
		if tail != "" {
			return "", false
		}
	} else {
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return "", false
		}
		db = strings.TrimSuffix(fields[0], ";")
		if len(fields) > 1 {
			tail := stripLeadingSQLComments(strings.Join(fields[1:], " "))
			if tail != "" && tail != ";" {
				return "", false
			}
		}
	}

	if db == "" {
		return "", false
	}
	return db, true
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
