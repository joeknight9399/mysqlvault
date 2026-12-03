package backup

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strings"
	"time"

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
	return "NativeGo v1.0"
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
		return nil, fmt.Errorf("at least one database must be specified")
	}

	report, err := d.CheckCompatibility(ctx, db)
	if err != nil {
		return nil, err
	}

	// Pin a single MySQL session so REPEATABLE READ + CONSISTENT SNAPSHOT holds across all queries.
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: acquire session connection: %v", domain.ErrConnectionFailed, err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ"); err != nil {
		return nil, fmt.Errorf("set isolation level: %w", err)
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

	warnings := append([]domain.CompatWarning{}, report.Warnings...)
	totalTables, engineWarnings, err := preflightObjects(ctx, conn, req.Databases)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, engineWarnings...)

	summary := &domain.ExportSummary{
		Format:    req.Format,
		Databases: req.Databases,
		Warnings:  warnings,
	}

	if err := writeSessionPreamble(out, report.RawVersion); err != nil {
		return nil, err
	}

	tablesDone := 0
	for _, dbName := range req.Databases {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if err := exportSingleDatabase(ctx, conn, dbName, req.MaxPacketBytes, out, &tablesDone, totalTables, &summary.RowsExported, progress); err != nil {
			return nil, err
		}
	}

	summary.TablesExported = tablesDone

	if err := writeSessionFooter(out); err != nil {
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

func preflightObjects(ctx context.Context, conn *sql.Conn, databases []string) (int, []domain.CompatWarning, error) {
	totalTables := 0
	var warnings []domain.CompatWarning

	for _, dbName := range databases {
		rows, err := conn.QueryContext(ctx, `
			SELECT TABLE_NAME, COALESCE(ENGINE, '')
			FROM INFORMATION_SCHEMA.TABLES
			WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE'`, dbName)
		if err != nil {
			return 0, nil, fmt.Errorf("preflight inspect %s: %w", dbName, err)
		}

		var nonInno []string
		for rows.Next() {
			var tbl, eng string
			if err := rows.Scan(&tbl, &eng); err != nil {
				_ = rows.Close()
				return 0, nil, err
			}
			totalTables++
			if eng != "" && !strings.EqualFold(eng, "InnoDB") {
				nonInno = append(nonInno, fmt.Sprintf("%s (%s)", tbl, eng))
			}
		}
		if err := rows.Close(); err != nil {
			return 0, nil, err
		}
		if err := rows.Err(); err != nil {
			return 0, nil, err
		}

		if len(nonInno) > 0 {
			warnings = append(warnings, domain.CompatWarning{
				Code:    "NON_TRANSACTIONAL_ENGINE",
				Message: fmt.Sprintf("Database %q has non-InnoDB tables (%s); snapshot isolation does not lock them.", dbName, strings.Join(nonInno, ", ")),
			})
		}
	}

	return totalTables, warnings, nil
}

func exportSingleDatabase(
	ctx context.Context,
	conn *sql.Conn,
	dbName string,
	maxPacket int,
	out io.Writer,
	tablesDone *int,
	tablesTotal int,
	rowsExported *int64,
	progress chan<- domain.ProgressEvent,
) error {
	var charset, collation string
	err := conn.QueryRowContext(ctx, `
		SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME
		FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME = ?`, dbName).Scan(&charset, &collation)
	if err != nil {
		return fmt.Errorf("inspect database %q charset: %w", dbName, err)
	}

	if _, err := conn.ExecContext(ctx, "USE "+QuoteIdent(dbName)); err != nil {
		return fmt.Errorf("use database %q: %w", dbName, err)
	}

	_, err = fmt.Fprintf(out,
		"\n--\n-- Database: %s\n--\n\nCREATE DATABASE IF NOT EXISTS %s DEFAULT CHARACTER SET %s COLLATE %s;\nUSE %s;\n\n",
		QuoteIdent(dbName), QuoteIdent(dbName), charset, collation, QuoteIdent(dbName),
	)
	if err != nil {
		return err
	}

	// 1. Base Tables (DDL + Streaming Rows)
	baseTables, err := listTablesByType(ctx, conn, dbName, "BASE TABLE")
	if err != nil {
		return err
	}
	for _, tbl := range baseTables {
		if err := ctx.Err(); err != nil {
			return err
		}
		emitProgress(progress, domain.ProgressEvent{
			Phase:           "exporting_table",
			CurrentDatabase: dbName,
			CurrentObject:   tbl,
			TablesDone:      *tablesDone,
			TablesTotal:     tablesTotal,
			RowsProcessed:   *rowsExported,
			Percent:         calcPercent(*tablesDone, tablesTotal),
		})

		rowsWritten, err := exportTable(ctx, conn, dbName, tbl, maxPacket, out)
		if err != nil {
			return err
		}
		*tablesDone++
		*rowsExported += rowsWritten
	}

	// 2. Views (Two-Pass: Stand-in Tables first, then actual CREATE VIEW)
	views, err := listTablesByType(ctx, conn, dbName, "VIEW")
	if err != nil {
		return err
	}
	for _, view := range views {
		if err := writeViewStandIn(ctx, conn, dbName, view, out); err != nil {
			return err
		}
	}
	for _, view := range views {
		if err := writeViewDefinition(ctx, conn, view, out); err != nil {
			return err
		}
	}

	// 3. Stored Procedures & Functions
	if err := exportRoutines(ctx, conn, dbName, out); err != nil {
		return err
	}

	// 4. Triggers (Emitted after table data to avoid duplicate trigger execution during restore)
	if err := exportTriggers(ctx, conn, dbName, out); err != nil {
		return err
	}

	// 5. Scheduled Events
	return exportEvents(ctx, conn, dbName, out)
}

func listTablesByType(ctx context.Context, conn *sql.Conn, dbName, tableType string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = ?
		ORDER BY TABLE_NAME ASC`, dbName, tableType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func exportTable(ctx context.Context, conn *sql.Conn, dbName, tableName string, maxPacket int, out io.Writer) (int64, error) {
	var discardedName, createDDL string
	if err := conn.QueryRowContext(ctx, "SHOW CREATE TABLE "+QuoteIdent(tableName)).Scan(&discardedName, &createDDL); err != nil {
		return 0, fmt.Errorf("show create table %q: %w", tableName, err)
	}

	if _, err := fmt.Fprintf(out, "-- Table structure for %s\nDROP TABLE IF EXISTS %s;\n%s;\n\n",
		QuoteIdent(tableName), QuoteIdent(tableName), createDDL); err != nil {
		return 0, err
	}

	insertCols, err := listInsertableColumns(ctx, conn, dbName, tableName)
	if err != nil {
		return 0, fmt.Errorf("inspect columns for %q: %w", tableName, err)
	}
	if len(insertCols) == 0 {
		return 0, nil
	}

	quotedCols := make([]string, len(insertCols))
	for i, c := range insertCols {
		quotedCols[i] = QuoteIdent(c)
	}

	query := fmt.Sprintf("SELECT %s FROM %s", strings.Join(quotedCols, ", "), QuoteIdent(tableName))
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return 0, fmt.Errorf("select rows from %q: %w", tableName, err)
	}
	defer rows.Close()

	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return 0, err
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
			return 0, err
		}
		if err := rows.Scan(scanArgs...); err != nil {
			return 0, fmt.Errorf("scan row in %q: %w", tableName, err)
		}
		for i := range rawVals {
			formatted[i] = FormatSQLValue(rawVals[i], colTypes[i].DatabaseTypeName())
		}
		if err := batcher.AddRow(formatted); err != nil {
			return 0, err
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := batcher.Flush(); err != nil {
		return 0, err
	}

	if batcher.totalRows > 0 {
		if _, err := io.WriteString(out, "\n"); err != nil {
			return 0, err
		}
	}
	return batcher.totalRows, nil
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

func writeViewStandIn(ctx context.Context, conn *sql.Conn, dbName, viewName string, out io.Writer) error {
	rows, err := conn.QueryContext(ctx, `
		SELECT COLUMN_NAME FROM INFORMATION_SCHEMA.COLUMNS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION ASC`, dbName, viewName)
	if err != nil {
		return err
	}
	defer rows.Close()

	var cols []string
	idx := 0
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return err
		}
		colDef := QuoteIdent(col) + " TINYINT NOT NULL"
		if idx == 0 {
			colDef += " PRIMARY KEY"
		}
		cols = append(cols, colDef)
		idx++
	}
	if err := rows.Err(); err != nil || len(cols) == 0 {
		return err
	}

	_, err = fmt.Fprintf(out, "-- Temporary view placeholder for %s\nDROP VIEW IF EXISTS %s;\nDROP TABLE IF EXISTS %s;\nCREATE TABLE %s (\n  %s\n);\n\n",
		QuoteIdent(viewName), QuoteIdent(viewName), QuoteIdent(viewName), QuoteIdent(viewName), strings.Join(cols, ",\n  "))
	return err
}

func writeViewDefinition(ctx context.Context, conn *sql.Conn, viewName string, out io.Writer) error {
	ddl, err := fetchNamedCreateColumn(ctx, conn, "SHOW CREATE VIEW "+QuoteIdent(viewName), "Create View")
	if err != nil {
		return fmt.Errorf("show create view %q: %w", viewName, err)
	}
	if ddl == "" {
		return nil
	}
	_, err = fmt.Fprintf(out, "-- Final view structure for %s\nDROP TABLE IF EXISTS %s;\n%s;\n\n",
		QuoteIdent(viewName), QuoteIdent(viewName), ddl)
	return err
}

func exportRoutines(ctx context.Context, conn *sql.Conn, dbName string, out io.Writer) error {
	rows, err := conn.QueryContext(ctx, `
		SELECT ROUTINE_NAME, ROUTINE_TYPE FROM INFORMATION_SCHEMA.ROUTINES
		WHERE ROUTINE_SCHEMA = ? ORDER BY ROUTINE_TYPE, ROUTINE_NAME ASC`, dbName)
	if err != nil {
		return err
	}
	type routineItem struct{ name, rtype string }
	var items []routineItem
	for rows.Next() {
		var it routineItem
		if err := rows.Scan(&it.name, &it.rtype); err != nil {
			_ = rows.Close()
			return err
		}
		items = append(items, it)
	}
	_ = rows.Close()

	if len(items) == 0 {
		return nil
	}

	if _, err := io.WriteString(out, "DELIMITER ;;\n"); err != nil {
		return err
	}
	for _, it := range items {
		colKey := "Create Procedure"
		if strings.EqualFold(it.rtype, "FUNCTION") {
			colKey = "Create Function"
		}
		ddl, err := fetchNamedCreateColumn(ctx, conn, fmt.Sprintf("SHOW CREATE %s %s", it.rtype, QuoteIdent(it.name)), colKey)
		if err != nil {
			return err
		}
		if ddl != "" {
			if _, err := fmt.Fprintf(out, "DROP %s IF EXISTS %s;;\n%s;;\n\n", it.rtype, QuoteIdent(it.name), ddl); err != nil {
				return err
			}
		}
	}
	_, err = io.WriteString(out, "DELIMITER ;\n\n")
	return err
}

func exportTriggers(ctx context.Context, conn *sql.Conn, dbName string, out io.Writer) error {
	rows, err := conn.QueryContext(ctx, `
		SELECT TRIGGER_NAME FROM INFORMATION_SCHEMA.TRIGGERS
		WHERE TRIGGER_SCHEMA = ? ORDER BY TRIGGER_NAME ASC`, dbName)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close()
			return err
		}
		names = append(names, n)
	}
	_ = rows.Close()

	if len(names) == 0 {
		return nil
	}

	if _, err := io.WriteString(out, "DELIMITER ;;\n"); err != nil {
		return err
	}
	for _, name := range names {
		ddl, err := fetchNamedCreateColumn(ctx, conn, "SHOW CREATE TRIGGER "+QuoteIdent(name), "SQL Original Statement")
		if err != nil {
			return err
		}
		if ddl != "" {
			if _, err := fmt.Fprintf(out, "DROP TRIGGER IF EXISTS %s;;\n%s;;\n\n", QuoteIdent(name), ddl); err != nil {
				return err
			}
		}
	}
	_, err = io.WriteString(out, "DELIMITER ;\n\n")
	return err
}

func exportEvents(ctx context.Context, conn *sql.Conn, dbName string, out io.Writer) error {
	rows, err := conn.QueryContext(ctx, `
		SELECT EVENT_NAME FROM INFORMATION_SCHEMA.EVENTS
		WHERE EVENT_SCHEMA = ? ORDER BY EVENT_NAME ASC`, dbName)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close()
			return err
		}
		names = append(names, n)
	}
	_ = rows.Close()

	if len(names) == 0 {
		return nil
	}

	if _, err := io.WriteString(out, "DELIMITER ;;\n"); err != nil {
		return err
	}
	for _, name := range names {
		ddl, err := fetchNamedCreateColumn(ctx, conn, "SHOW CREATE EVENT "+QuoteIdent(name), "Create Event")
		if err != nil {
			return err
		}
		if ddl != "" {
			if _, err := fmt.Fprintf(out, "DROP EVENT IF EXISTS %s;;\n%s;;\n\n", QuoteIdent(name), ddl); err != nil {
				return err
			}
		}
	}
	_, err = io.WriteString(out, "DELIMITER ;\n\n")
	return err
}

func fetchNamedCreateColumn(ctx context.Context, conn *sql.Conn, query, targetCol string) (string, error) {
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return "", err
	}
	targetIdx := -1
	for i, c := range cols {
		if strings.EqualFold(c, targetCol) {
			targetIdx = i
			break
		}
	}
	if targetIdx == -1 || !rows.Next() {
		return "", rows.Err()
	}

	vals := make([]sql.RawBytes, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return "", err
	}
	if vals[targetIdx] == nil {
		return "", nil
	}
	return string(vals[targetIdx]), nil
}

func writeSessionPreamble(out io.Writer, serverVersion string) error {
	_, err := fmt.Fprintf(out, `-- MySQLVault SQL Dump (Engine: NativeGo v1.0)
-- Server version: %s
-- Generated UTC: %s

/*!40101 SET @OLD_CHARACTER_SET_CLIENT=@@CHARACTER_SET_CLIENT */;
/*!40101 SET @OLD_CHARACTER_SET_RESULTS=@@CHARACTER_SET_RESULTS */;
/*!40101 SET @OLD_COLLATION_CONNECTION=@@COLLATION_CONNECTION */;
/*!50503 SET NAMES utf8mb4 */;
/*!40014 SET @OLD_UNIQUE_CHECKS=@@UNIQUE_CHECKS, UNIQUE_CHECKS=0 */;
/*!40014 SET @OLD_FOREIGN_KEY_CHECKS=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */;
/*!40101 SET @OLD_SQL_MODE=@@SQL_MODE, SQL_MODE='NO_AUTO_VALUE_ON_ZERO' */;
`, serverVersion, time.Now().UTC().Format(time.RFC3339))
	return err
}

func writeSessionFooter(out io.Writer) error {
	_, err := io.WriteString(out, `
/*!40101 SET SQL_MODE=@OLD_SQL_MODE */;
/*!40014 SET FOREIGN_KEY_CHECKS=@OLD_FOREIGN_KEY_CHECKS */;
/*!40014 SET UNIQUE_CHECKS=@OLD_UNIQUE_CHECKS */;
/*!40101 SET CHARACTER_SET_CLIENT=@OLD_CHARACTER_SET_CLIENT */;
/*!40101 SET CHARACTER_SET_RESULTS=@OLD_CHARACTER_SET_RESULTS */;
/*!40101 SET COLLATION_CONNECTION=@OLD_COLLATION_CONNECTION */;
`)
	return err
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
	return (float64(done) / float64(total)) * 100
}