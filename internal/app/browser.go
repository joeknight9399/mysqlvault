package app

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

type preparedStatement struct {
	SQL        string
	Args       []any
	PreviewSQL string
}

func quoteIdent(ident string) string {
	return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
}

func (s *VaultService) BrowseTable(ctx context.Context, connName string, req domain.TableBrowseRequest) (*domain.TableBrowseResult, error) {
	dbName := strings.TrimSpace(req.Database)
	tableName := strings.TrimSpace(req.Table)
	if dbName == "" || tableName == "" {
		return nil, fmt.Errorf("%w: database and table are required", domain.ErrSQLSyntaxExecution)
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := req.Offset
	if offset < 0 {
		offset = 0
	}

	cols, err := s.DescribeTable(ctx, connName, dbName, tableName)
	if err != nil {
		return nil, err
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("%w: table %s.%s not found or has no visible columns", domain.ErrSQLSyntaxExecution, dbName, tableName)
	}

	colSet := make(map[string]domain.ColumnInfo, len(cols))
	var primaryKeys []string
	for _, c := range cols {
		colSet[strings.ToLower(c.Name)] = c
		if strings.EqualFold(c.Key, "PRI") {
			primaryKeys = append(primaryKeys, c.Name)
		}
	}

	var whereClause string
	var whereArgs []any
	if filterColRaw := strings.TrimSpace(req.FilterColumn); filterColRaw != "" {
		colInfo, ok := colSet[strings.ToLower(filterColRaw)]
		if !ok {
			return nil, fmt.Errorf("%w: unknown filter column %q", domain.ErrSQLSyntaxExecution, filterColRaw)
		}
		op := strings.ToUpper(strings.TrimSpace(req.FilterOp))
		if op == "" {
			op = "="
		}
		qCol := quoteIdent(colInfo.Name)
		switch op {
		case "=", "!=", "<>", ">", "<", ">=", "<=", "LIKE":
			whereClause = fmt.Sprintf(" WHERE %s %s ?", qCol, op)
			whereArgs = append(whereArgs, req.FilterValue)
		case "IS NULL", "IS NOT NULL":
			whereClause = fmt.Sprintf(" WHERE %s %s", qCol, op)
		default:
			return nil, fmt.Errorf("%w: unsupported filter operator %q", domain.ErrSQLSyntaxExecution, req.FilterOp)
		}
	}

	var orderClause string
	if sortColRaw := strings.TrimSpace(req.SortColumn); sortColRaw != "" {
		colInfo, ok := colSet[strings.ToLower(sortColRaw)]
		if !ok {
			return nil, fmt.Errorf("%w: unknown sort column %q", domain.ErrSQLSyntaxExecution, sortColRaw)
		}
		dir := "ASC"
		if strings.EqualFold(strings.TrimSpace(req.SortDir), "DESC") {
			dir = "DESC"
		}
		orderClause = fmt.Sprintf(" ORDER BY %s %s", quoteIdent(colInfo.Name), dir)
	}

	queryCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	_, db, err := s.openConnectionByName(queryCtx, connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	qualifiedTable := quoteIdent(dbName) + "." + quoteIdent(tableName)
	start := time.Now()

	var totalRows int64
	countSQL := "SELECT COUNT(*) FROM " + qualifiedTable + whereClause
	if err := db.QueryRowContext(queryCtx, countSQL, whereArgs...).Scan(&totalRows); err != nil {
		return nil, fmt.Errorf("%w: count rows: %v", domain.ErrSQLSyntaxExecution, err)
	}

	selectSQL := fmt.Sprintf("SELECT * FROM %s%s%s LIMIT %d OFFSET %d", qualifiedTable, whereClause, orderClause, limit, offset)
	rows, err := db.QueryContext(queryCtx, selectSQL, whereArgs...)
	if err != nil {
		return nil, fmt.Errorf("%w: browse rows: %v", domain.ErrSQLSyntaxExecution, err)
	}
	defer rows.Close()

	resultCols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	resultRows := make([][]any, 0)
	for rows.Next() {
		rawVals := make([]any, len(resultCols))
		scanArgs := make([]any, len(resultCols))
		for i := range rawVals {
			scanArgs[i] = &rawVals[i]
		}
		if err := rows.Scan(scanArgs...); err != nil {
			return nil, err
		}
		formatted := make([]any, len(resultCols))
		for i, v := range rawVals {
			formatted[i] = formatQueryCell(v)
		}
		resultRows = append(resultRows, formatted)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var createDDL string
	var ddlTarget, ddlText string
	if err := db.QueryRowContext(queryCtx, "SHOW CREATE TABLE "+qualifiedTable).Scan(&ddlTarget, &ddlText); err == nil {
		createDDL = ddlText
	}

	return &domain.TableBrowseResult{
		Database:    dbName,
		Table:       tableName,
		Columns:     cols,
		PrimaryKeys: primaryKeys,
		Rows:        resultRows,
		TotalRows:   totalRows,
		Limit:       limit,
		Offset:      offset,
		DurationMs:  time.Since(start).Milliseconds(),
		ExecutedSQL: selectSQL,
		CreateDDL:   createDDL,
	}, nil
}

func (s *VaultService) ApplyTableMutations(ctx context.Context, connName string, req domain.TableMutationRequest) (*domain.TableMutationResult, error) {
	dbName := strings.TrimSpace(req.Database)
	tableName := strings.TrimSpace(req.Table)
	if dbName == "" || tableName == "" {
		return nil, fmt.Errorf("%w: database and table are required", domain.ErrSQLSyntaxExecution)
	}
	if len(req.Mutations) == 0 {
		return &domain.TableMutationResult{}, nil
	}

	cols, err := s.DescribeTable(ctx, connName, dbName, tableName)
	if err != nil {
		return nil, err
	}
	plan, err := BuildMutationPlan(dbName, tableName, cols, req.Mutations)
	if err != nil {
		return nil, err
	}

	execCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	_, db, err := s.openConnectionByName(execCtx, connName)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	tx, err := db.BeginTx(execCtx, &sql.TxOptions{})
	if err != nil {
		return nil, fmt.Errorf("%w: start transaction: %v", domain.ErrSQLSyntaxExecution, err)
	}
	defer func() { _ = tx.Rollback() }()

	start := time.Now()
	var totalAffected int64
	previews := make([]string, 0, len(plan))

	for idx, stmt := range plan {
		res, err := tx.ExecContext(execCtx, stmt.SQL, stmt.Args...)
		if err != nil {
			return nil, fmt.Errorf("%w: change #%d failed (transaction rolled back): %v", domain.ErrSQLSyntaxExecution, idx+1, err)
		}
		aff, _ := res.RowsAffected()
		totalAffected += aff
		previews = append(previews, stmt.PreviewSQL)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("%w: commit transaction: %v", domain.ErrSQLSyntaxExecution, err)
	}

	return &domain.TableMutationResult{
		RowsAffected:       totalAffected,
		StatementsExecuted: len(plan),
		DurationMs:         time.Since(start).Milliseconds(),
		ExecutedSQL:        previews,
	}, nil
}

// BuildMutationPlan validates all column references against table metadata and builds parameterized SQL statements.
func BuildMutationPlan(dbName, tableName string, cols []domain.ColumnInfo, mutations []domain.RowMutation) ([]preparedStatement, error) {
	colLookup := make(map[string]string, len(cols))
	for _, c := range cols {
		colLookup[strings.ToLower(c.Name)] = c.Name
	}

	qualifiedTable := quoteIdent(dbName) + "." + quoteIdent(tableName)
	plan := make([]preparedStatement, 0, len(mutations))

	for i, m := range mutations {
		kind := strings.ToLower(strings.TrimSpace(m.Kind))
		switch kind {
		case "insert":
			if len(m.Values) == 0 {
				return nil, fmt.Errorf("%w: mutation #%d (insert) has no values", domain.ErrSQLSyntaxExecution, i+1)
			}
			keys := sortedMapKeys(m.Values)
			var colIdents, placeholders, previewVals []string
			var args []any
			for _, k := range keys {
				canon, ok := colLookup[strings.ToLower(k)]
				if !ok {
					return nil, fmt.Errorf("%w: unknown column %q in insert", domain.ErrSQLSyntaxExecution, k)
				}
				val := m.Values[k]
				colIdents = append(colIdents, quoteIdent(canon))
				if val == nil {
					placeholders = append(placeholders, "NULL")
					previewVals = append(previewVals, "NULL")
				} else {
					placeholders = append(placeholders, "?")
					args = append(args, val)
					previewVals = append(previewVals, formatPreviewLiteral(val))
				}
			}
			sqlText := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", qualifiedTable, strings.Join(colIdents, ", "), strings.Join(placeholders, ", "))
			preview := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);", qualifiedTable, strings.Join(colIdents, ", "), strings.Join(previewVals, ", "))
			plan = append(plan, preparedStatement{SQL: sqlText, Args: args, PreviewSQL: preview})

		case "update":
			if len(m.Where) == 0 {
				return nil, fmt.Errorf("%w: mutation #%d (update) requires primary key WHERE predicate", domain.ErrSQLSyntaxExecution, i+1)
			}
			if len(m.Values) == 0 {
				return nil, fmt.Errorf("%w: mutation #%d (update) has no modified columns", domain.ErrSQLSyntaxExecution, i+1)
			}
			setKeys := sortedMapKeys(m.Values)
			var setParts, previewSetParts []string
			var args []any
			for _, k := range setKeys {
				canon, ok := colLookup[strings.ToLower(k)]
				if !ok {
					return nil, fmt.Errorf("%w: unknown column %q in update", domain.ErrSQLSyntaxExecution, k)
				}
				val := m.Values[k]
				if val == nil {
					setParts = append(setParts, quoteIdent(canon)+" = NULL")
					previewSetParts = append(previewSetParts, quoteIdent(canon)+" = NULL")
				} else {
					setParts = append(setParts, quoteIdent(canon)+" = ?")
					args = append(args, val)
					previewSetParts = append(previewSetParts, quoteIdent(canon)+" = "+formatPreviewLiteral(val))
				}
			}
			whereSQL, wherePreview, whereArgs, err := buildWhereClause(colLookup, m.Where)
			if err != nil {
				return nil, err
			}
			args = append(args, whereArgs...)
			sqlText := fmt.Sprintf("UPDATE %s SET %s WHERE %s LIMIT 1", qualifiedTable, strings.Join(setParts, ", "), whereSQL)
			preview := fmt.Sprintf("UPDATE %s SET %s WHERE %s LIMIT 1;", qualifiedTable, strings.Join(previewSetParts, ", "), wherePreview)
			plan = append(plan, preparedStatement{SQL: sqlText, Args: args, PreviewSQL: preview})

		case "delete":
			if len(m.Where) == 0 {
				return nil, fmt.Errorf("%w: mutation #%d (delete) requires primary key WHERE predicate", domain.ErrSQLSyntaxExecution, i+1)
			}
			whereSQL, wherePreview, whereArgs, err := buildWhereClause(colLookup, m.Where)
			if err != nil {
				return nil, err
			}
			sqlText := fmt.Sprintf("DELETE FROM %s WHERE %s LIMIT 1", qualifiedTable, whereSQL)
			preview := fmt.Sprintf("DELETE FROM %s WHERE %s LIMIT 1;", qualifiedTable, wherePreview)
			plan = append(plan, preparedStatement{SQL: sqlText, Args: whereArgs, PreviewSQL: preview})

		default:
			return nil, fmt.Errorf("%w: unsupported mutation kind %q", domain.ErrSQLSyntaxExecution, m.Kind)
		}
	}

	return plan, nil
}

func buildWhereClause(colLookup map[string]string, where map[string]any) (string, string, []any, error) {
	keys := sortedMapKeys(where)
	var parts, previewParts []string
	var args []any
	for _, k := range keys {
		canon, ok := colLookup[strings.ToLower(k)]
		if !ok {
			return "", "", nil, fmt.Errorf("%w: unknown WHERE column %q", domain.ErrSQLSyntaxExecution, k)
		}
		val := where[k]
		if val == nil {
			parts = append(parts, quoteIdent(canon)+" IS NULL")
			previewParts = append(previewParts, quoteIdent(canon)+" IS NULL")
		} else {
			parts = append(parts, quoteIdent(canon)+" = ?")
			args = append(args, val)
			previewParts = append(previewParts, quoteIdent(canon)+" = "+formatPreviewLiteral(val))
		}
	}
	return strings.Join(parts, " AND "), strings.Join(previewParts, " AND "), args, nil
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func formatPreviewLiteral(v any) string {
	switch val := v.(type) {
	case nil:
		return "NULL"
	case bool:
		if val {
			return "TRUE"
		}
		return "FALSE"
	case int, int64, float64:
		return fmt.Sprint(val)
	default:
		escaped := strings.ReplaceAll(fmt.Sprint(val), "'", "''")
		return "'" + escaped + "'"
	}
}
