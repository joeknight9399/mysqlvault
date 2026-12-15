package backup

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strings"

	"github.com/mysqlvault/mysqlvault/internal/core/compat"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

type BackupDriver interface {
	Name() string
	CheckCompatibility(ctx context.Context, db *sql.DB) (*domain.CompatReport, error)
	Export(ctx context.Context, db *sql.DB, req domain.ExportRequest, out io.Writer, progress chan<- domain.ProgressEvent) (*domain.ExportSummary, error)
}

type NativeGoDriver struct{}

func NewNativeGoDriver() *NativeGoDriver {
	return &NativeGoDriver{}
}

func (d *NativeGoDriver) Name() string {
	return "native-go-streaming"
}

func (d *NativeGoDriver) CheckCompatibility(ctx context.Context, db *sql.DB) (*domain.CompatReport, error) {
	return compat.InspectServer(ctx, db)
}

func (d *NativeGoDriver) Export(
	ctx context.Context,
	db *sql.DB,
	req domain.ExportRequest,
	out io.Writer,
	progress chan<- domain.ProgressEvent,
) (*domain.ExportSummary, error) {
	if len(req.Databases) == 0 {
		return nil, fmt.Errorf("at least one database must be specified for export")
	}

	masker, err := domain.NewMasker(req.MaskRules, req.MaskSalt)
	if err != nil {
		return nil, err
	}

	maxPacket := req.MaxPacketBytes
	if maxPacket <= 0 {
		maxPacket = DefaultMaxPacketBytes
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire dedicated export connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ"); err != nil {
		return nil, fmt.Errorf("set repeatable read isolation: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "SET SESSION sql_mode = 'NO_AUTO_VALUE_ON_ZERO'"); err != nil {
		return nil, fmt.Errorf("set export session sql_mode: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "START TRANSACTION WITH CONSISTENT SNAPSHOT"); err != nil {
		return nil, fmt.Errorf("start consistent snapshot: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
	}()

	filter := domain.NewTableFilter(req.IncludeTables, req.ExcludeTables)

	// Count total tables across target databases for accurate progress percentage.
	totalTables := 0
	dbTables := make(map[string][]string, len(req.Databases))
	for _, dbName := range req.Databases {
		tables, err := listBaseTables(ctx, conn, dbName)
		if err != nil {
			return nil, err
		}
		var filtered []string
		for _, t := range tables {
			if filter.Allows(dbName, t) {
				filtered = append(filtered, t)
			}
		}
		dbTables[dbName] = filtered
		totalTables += len(filtered)
	}

	headerLines := []string{
		"-- MySQLVault Streaming SQL Dump",
		"SET NAMES utf8mb4;",
		"SET FOREIGN_KEY_CHECKS = 0;",
		"SET UNIQUE_CHECKS = 0;",
		"SET SQL_MODE = 'NO_AUTO_VALUE_ON_ZERO';",
	}
	if masker != nil {
		headerLines = append(headerLines, fmt.Sprintf("-- PII Data Masking Enabled (%d rule(s))", len(req.MaskRules)))
	}
	if _, err := io.WriteString(out, strings.Join(headerLines, "\n")+"\n\n"); err != nil {
		return nil, err
	}

	summary := &domain.ExportSummary{
		Format:    req.Format,
		Databases: req.Databases,
	}

	tablesDone := 0
	for _, dbName := range req.Databases {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := exportSingleDatabase(
			ctx, conn, dbName, dbTables[dbName], filter, masker,
			maxPacket, out, progress, summary, &tablesDone, totalTables,
		); err != nil {
			return nil, err
		}
	}

	footer := "\nSET UNIQUE_CHECKS = 1;\nSET FOREIGN_KEY_CHECKS = 1;\n-- MySQLVault Dump Completed\n"
	if _, err := io.WriteString(out, footer); err != nil {
		return nil, err
	}

	emitProgress(progress, domain.ProgressEvent{
		Phase:         "completed",
		TablesDone:    tablesDone,
		TablesTotal:   totalTables,
		RowsProcessed: summary.RowsExported,
		Percent:       100,
	})

	return summary, nil
}

func exportSingleDatabase(
	ctx context.Context,
	conn *sql.Conn,
	dbName string,
	tables []string,
	filter domain.TableFilter,
	masker *domain.Masker,
	maxPacket int,
	out io.Writer,
	progress chan<- domain.ProgressEvent,
	summary *domain.ExportSummary,
	tablesDone *int,
	totalTables int,
) error {
	var createDBStmt string
	var discarded string
	if err := conn.QueryRowContext(ctx, "SHOW CREATE DATABASE "+QuoteIdent(dbName)).Scan(&discarded, &createDBStmt); err != nil {
		return fmt.Errorf("show create database %q: %w", dbName, err)
	}
	createDBStmt = strings.Replace(createDBStmt, "CREATE DATABASE ", "CREATE DATABASE IF NOT EXISTS ", 1)

	if _, err := fmt.Fprintf(out, "--\n-- Database: %s\n--\n%s;\nUSE %s;\n\n",
		QuoteIdent(dbName), createDBStmt, QuoteIdent(dbName)); err != nil {
		return err
	}

	if _, err := conn.ExecContext(ctx, "USE "+QuoteIdent(dbName)); err != nil {
		return fmt.Errorf("switch to database %q: %w", dbName, err)
	}

	// 1. Export base tables (DDL + streaming DML rows with optional PII masking)
	for _, tbl := range tables {
		if err := ctx.Err(); err != nil {
			return err
		}
		emitProgress(progress, domain.ProgressEvent{
			Phase:           "tables",
			CurrentDatabase: dbName,
			CurrentObject:   tbl,
			TablesDone:      *tablesDone,
			TablesTotal:     totalTables,
			RowsProcessed:   summary.RowsExported,
			Percent:         calcPercent(*tablesDone, totalTables),
		})

		rowsWritten, maskedCols, err := exportTable(ctx, conn, dbName, tbl, masker, maxPacket, out)
		if err != nil {
			return err
		}
		summary.TablesExported++
		summary.RowsExported += rowsWritten
		summary.MaskedColumns += maskedCols
		*tablesDone++
	}

	// Skip views, routines, triggers, and events during partial table-only exports.
	if filter.HasExplicitIncludes() {
		return nil
	}

	// 2. Two-pass Views (placeholder tables first to break circular view dependencies, then actual views)
	views, err := listViews(ctx, conn, dbName)
	if err != nil {
		return err
	}
	if len(views) > 0 {
		if err := exportViewsTwoPass(ctx, conn, views, out); err != nil {
			return err
		}
	}

	// 3. Routines (Procedures & Functions)
	if err := exportRoutines(ctx, conn, dbName, out); err != nil {
		return err
	}

	// 4. Triggers (exported AFTER table data so bulk INSERTs do not fire triggers prematurely)
	if err := exportTriggers(ctx, conn, dbName, out); err != nil {
		return err
	}

	// 5. Scheduled Events
	if err := exportEvents(ctx, conn, dbName, out); err != nil {
		return err
	}

	return nil
}

func exportTable(
	ctx context.Context,
	conn *sql.Conn,
	dbName, tableName string,
	masker *domain.Masker,
	maxPacket int,
	out io.Writer,
) (int64, int, error) {
	var discardedName, createDDL string
	if err := conn.QueryRowContext(ctx, "SHOW CREATE TABLE "+QuoteIdent(tableName)).Scan(&discardedName, &createDDL); err != nil {
		return 0, 0, fmt.Errorf("show create table %q: %w", tableName, err)
	}

	if _, err := fmt.Fprintf(out, "-- Table structure for %s\nDROP TABLE IF EXISTS %s;\n%s;\n\n",
		QuoteIdent(tableName), QuoteIdent(tableName), createDDL); err != nil {
		return 0, 0, err
	}

	insertCols, err := listInsertableColumns(ctx, conn, dbName, tableName)
	if err != nil {
		return 0, 0, fmt.Errorf("inspect columns for %q: %w", tableName, err)
	}
	if len(insertCols) == 0 {
		return 0, 0, nil
	}

	colMaskers := make([]*domain.CompiledMaskRule, len(insertCols))
	maskedColCount := 0
	for i, c := range insertCols {
		if rule := masker.ForColumn(dbName, tableName, c); rule != nil {
			colMaskers[i] = rule
			maskedColCount++
		}
	}

	quotedCols := make([]string, len(insertCols))
	for i, c := range insertCols {
		quotedCols[i] = QuoteIdent(c)
	}

	query := fmt.Sprintf("SELECT %s FROM %s", strings.Join(quotedCols, ", "), QuoteIdent(tableName))
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return 0, 0, fmt.Errorf("select rows from %q: %w", tableName, err)
	}
	defer rows.Close()

	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return 0, 0, err
	}

	numCols := len(colTypes)
	rawVals := make([]sql.RawBytes, numCols)
	scanArgs := make([]any, numCols)
	for i := range rawVals {
		scanArgs[i] = &rawVals[i]
	}

	batcher := NewInsertBatcherWithColumns(out, tableName, insertCols, maxPacket)
	formatted := make([]string, numCols)

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		if err := rows.Scan(scanArgs...); err != nil {
			return 0, 0, fmt.Errorf("scan row in %q: %w", tableName, err)
		}
		for i := range rawVals {
			formatted[i] = FormatMaskedSQLValue(rawVals[i], colTypes[i].DatabaseTypeName(), colMaskers[i])
		}
		if err := batcher.AddRow(formatted); err != nil {
			return 0, 0, err
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	if err := batcher.Flush(); err != nil {
		return 0, 0, err
	}

	if batcher.totalRows > 0 {
		if _, err := io.WriteString(out, "\n"); err != nil {
			return 0, 0, err
		}
	}
	return batcher.totalRows, maskedColCount, nil
}

func listInsertableColumns(ctx context.Context, conn *sql.Conn, dbName, tableName string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT COLUMN_NAME
		FROM INFORMATION_SCHEMA.COLUMNS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		  AND EXTRA NOT LIKE '%GENERATED%'
		ORDER BY ORDINAL_POSITION ASC`, dbName, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cols []string
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return nil, err
		}
		cols = append(cols, col)
	}
	return cols, rows.Err()
}

func listBaseTables(ctx context.Context, conn *sql.Conn, dbName string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE'
		ORDER BY TABLE_NAME ASC`, dbName)
	if err != nil {
		return nil, fmt.Errorf("list base tables in %q: %w", dbName, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func listViews(ctx context.Context, conn *sql.Conn, dbName string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT TABLE_NAME FROM INFORMATION_SCHEMA.VIEWS
		WHERE TABLE_SCHEMA = ?
		ORDER BY TABLE_NAME ASC`, dbName)
	if err != nil {
		return nil, fmt.Errorf("list views in %q: %w", dbName, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func exportViewsTwoPass(ctx context.Context, conn *sql.Conn, views []string, out io.Writer) error {
	// Pass 1: temporary stub tables so mutually dependent views succeed
	for _, v := range views {
		cols, err := listViewColumns(ctx, conn, v)
		if err != nil {
			return err
		}
		if len(cols) == 0 {
			cols = []string{"_placeholder"}
		}
		colDefs := make([]string, len(cols))
		for i, c := range cols {
			colDefs[i] = QuoteIdent(c) + " TINYINT"
		}
		if _, err := fmt.Fprintf(out, "DROP TABLE IF EXISTS %s;\nDROP VIEW IF EXISTS %s;\nCREATE TABLE %s (%s);\n",
			QuoteIdent(v), QuoteIdent(v), QuoteIdent(v), strings.Join(colDefs, ", ")); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		return err
	}

	// Pass 2: drop stub table and create actual view
	for _, v := range views {
		var viewName, createDDL, charSet, collation string
		if err := conn.QueryRowContext(ctx, "SHOW CREATE VIEW "+QuoteIdent(v)).Scan(&viewName, &createDDL, &charSet, &collation); err != nil {
			return fmt.Errorf("show create view %q: %w", v, err)
		}
		if _, err := fmt.Fprintf(out, "DROP TABLE IF EXISTS %s;\n%s;\n\n", QuoteIdent(v), createDDL); err != nil {
			return err
		}
	}
	return nil
}

func listViewColumns(ctx context.Context, conn *sql.Conn, viewName string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SHOW COLUMNS FROM "+QuoteIdent(viewName))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cols []string
	for rows.Next() {
		var field, typ, nullStr, key string
		var def, extra sql.NullString
		if err := rows.Scan(&field, &typ, &nullStr, &key, &def, &extra); err != nil {
			return nil, err
		}
		cols = append(cols, field)
	}
	return cols, rows.Err()
}

func exportRoutines(ctx context.Context, conn *sql.Conn, dbName string, out io.Writer) error {
	rows, err := conn.QueryContext(ctx, `
		SELECT ROUTINE_NAME, ROUTINE_TYPE FROM INFORMATION_SCHEMA.ROUTINES
		WHERE ROUTINE_SCHEMA = ?
		ORDER BY ROUTINE_TYPE, ROUTINE_NAME`, dbName)
	if err != nil {
		return fmt.Errorf("list routines in %q: %w", dbName, err)
	}
	type routineMeta struct{ name, kind string }
	var routines []routineMeta
	for rows.Next() {
		var r routineMeta
		if err := rows.Scan(&r.name, &r.kind); err != nil {
			_ = rows.Close()
			return err
		}
		routines = append(routines, r)
	}
	_ = rows.Close()

	for _, r := range routines {
		var name, sqlMode, createDDL, cs, coll, dbColl string
		query := fmt.Sprintf("SHOW CREATE %s %s", r.kind, QuoteIdent(r.name))
		if err := conn.QueryRowContext(ctx, query).Scan(&name, &sqlMode, &createDDL, &cs, &coll, &dbColl); err != nil {
			return fmt.Errorf("show create %s %q: %w", r.kind, r.name, err)
		}
		if _, err := fmt.Fprintf(out, "DROP %s IF EXISTS %s;\nDELIMITER ;;\n%s ;;\nDELIMITER ;\n\n",
			r.kind, QuoteIdent(r.name), createDDL); err != nil {
			return err
		}
	}
	return nil
}

func exportTriggers(ctx context.Context, conn *sql.Conn, dbName string, out io.Writer) error {
	rows, err := conn.QueryContext(ctx, `
		SELECT TRIGGER_NAME FROM INFORMATION_SCHEMA.TRIGGERS
		WHERE TRIGGER_SCHEMA = ?
		ORDER BY TRIGGER_NAME`, dbName)
	if err != nil {
		return fmt.Errorf("list triggers in %q: %w", dbName, err)
	}
	var triggers []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return err
		}
		triggers = append(triggers, name)
	}
	_ = rows.Close()

	for _, trig := range triggers {
		var name, sqlMode, createDDL, cs, coll, dbColl string
		var created sql.NullString
		if err := conn.QueryRowContext(ctx, "SHOW CREATE TRIGGER "+QuoteIdent(trig)).Scan(
			&name, &sqlMode, &createDDL, &cs, &coll, &dbColl, &created,
		); err != nil {
			return fmt.Errorf("show create trigger %q: %w", trig, err)
		}
		if _, err := fmt.Fprintf(out, "DROP TRIGGER IF EXISTS %s;\nDELIMITER ;;\n%s ;;\nDELIMITER ;\n\n",
			QuoteIdent(trig), createDDL); err != nil {
			return err
		}
	}
	return nil
}

func exportEvents(ctx context.Context, conn *sql.Conn, dbName string, out io.Writer) error {
	rows, err := conn.QueryContext(ctx, `
		SELECT EVENT_NAME FROM INFORMATION_SCHEMA.EVENTS
		WHERE EVENT_SCHEMA = ?
		ORDER BY EVENT_NAME`, dbName)
	if err != nil {
		return fmt.Errorf("list events in %q: %w", dbName, err)
	}
	var events []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return err
		}
		events = append(events, name)
	}
	_ = rows.Close()

	for _, ev := range events {
		var name, sqlMode, tz, createDDL, cs, coll, dbColl string
		if err := conn.QueryRowContext(ctx, "SHOW CREATE EVENT "+QuoteIdent(ev)).Scan(
			&name, &sqlMode, &tz, &createDDL, &cs, &coll, &dbColl,
		); err != nil {
			return fmt.Errorf("show create event %q: %w", ev, err)
		}
		if _, err := fmt.Fprintf(out, "DROP EVENT IF EXISTS %s;\nDELIMITER ;;\n%s ;;\nDELIMITER ;\n\n",
			QuoteIdent(ev), createDDL); err != nil {
			return err
		}
	}
	return nil
}

func emitProgress(ch chan<- domain.ProgressEvent, ev domain.ProgressEvent) {
	if ch == nil {
		return
	}
	select {
	case ch <- ev:
	default:
	}
}

func calcPercent(done, total int) float64 {
	if total <= 0 {
		return 0
	}
	pct := (float64(done) / float64(total)) * 100
	if pct > 99 {
		return 99
	}
	return pct
}
