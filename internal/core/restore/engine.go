package restore

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/mvault"
)

type countingReader struct {
	r     io.Reader
	count int64
}

func (cr *countingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	cr.count += int64(n)
	return n, err
}

func RestoreFromFile(
	ctx context.Context,
	db *sql.DB,
	req domain.RestoreRequest,
	progress chan<- domain.ProgressEvent,
) (*domain.RestoreSummary, error) {
	start := time.Now()

	preflight, err := PreflightRestore(ctx, db, req)
	if err != nil {
		return nil, err
	}

	if preflight.RequiresForce && !req.ForceOverwrite {
		return nil, fmt.Errorf("%w: target database(s) already exist (%s); re-run with force overwrite enabled",
			domain.ErrTargetDatabaseExists, strings.Join(preflight.ExistingDatabases, ", "))
	}

	if req.ExpectedSHA256 != "" {
		if err := verifyFileSHA256(req.FilePath, req.ExpectedSHA256); err != nil {
			return nil, err
		}
	}

	tableFilter := domain.NewTableFilter(req.IncludeTables, req.ExcludeTables)

	f, err := os.Open(req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("open backup file: %w", err)
	}
	defer f.Close()

	counter := &countingReader{r: f}
	var sqlStream io.Reader = counter
	var mvReader *mvault.StreamReader

	switch preflight.DetectedFormat {
	case domain.FormatSQLGz:
		gz, err := gzip.NewReader(counter)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrInvalidArchiveFormat, err)
		}
		defer gz.Close()
		sqlStream = gz
	case domain.FormatMVault:
		mvReader, err = mvault.NewStreamReader(counter, req.Passphrase)
		if err != nil {
			return nil, err
		}
		sqlStream = mvReader
	}

	// Pin a single MySQL session so session pragmas (FOREIGN_KEY_CHECKS, SQL_MODE, USE db) persist.
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: acquire session connection: %v", domain.ErrConnectionFailed, err)
	}
	defer conn.Close()

	if req.TargetDB != "" {
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s", quoteIdent(req.TargetDB))); err != nil {
			return nil, fmt.Errorf("%w: create target database %q: %v", domain.ErrSQLSyntaxExecution, req.TargetDB, err)
		}
		if _, err := conn.ExecContext(ctx, "USE "+quoteIdent(req.TargetDB)); err != nil {
			return nil, fmt.Errorf("%w: select target database %q: %v", domain.ErrSQLSyntaxExecution, req.TargetDB, err)
		}
	}

	stmtCh := make(chan string, 16)
	parseErrCh := make(chan error, 1)

	go func() {
		defer close(stmtCh)
		err := StreamStatements(ctx, sqlStream, func(stmt string) error {
			if req.TargetDB != "" {
				stmt = RewriteDatabaseDirective(stmt, req.TargetDB)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case stmtCh <- stmt:
				return nil
			}
		})
		parseErrCh <- err
	}()

	var executed int64
	currentDB := req.TargetDB
	if currentDB == "" && len(preflight.DetectedDatabases) > 0 {
		currentDB = preflight.DetectedDatabases[0]
	}

	for stmt := range stmtCh {
		if dbName, ok := extractDatabaseNameFromDirective(stmt); ok {
			currentDB = dbName
		}

		if tableFilter.IsActive() {
			if tblName, isTableStmt := extractTableNameFromStatement(stmt); isTableStmt {
				if !tableFilter.Allows(currentDB, tblName) {
					continue
				}
			} else if tableFilter.HasExplicitIncludes() && isNonTableSchemaObjectStatement(stmt) {
				continue
			}
		}

		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return nil, fmt.Errorf("%w: statement #%d in database %q failed (%v): %s",
				domain.ErrSQLSyntaxExecution, executed+1, currentDB, err, previewSQL(stmt, 120))
		}
		executed++

		if executed%100 == 0 {
			emitRestoreProgress(progress, domain.ProgressEvent{
				Phase:           "restoring",
				CurrentDatabase: currentDB,
				RowsProcessed:   executed,
				BytesWritten:    counter.count,
				Percent:         calcPercentBytes(counter.count, preflight.FileSizeBytes),
			})
		}
	}

	if parseErr := <-parseErrCh; parseErr != nil {
		return nil, parseErr
	}

	if mvReader != nil && mvReader.VerifiedFooter() == nil {
		return nil, fmt.Errorf("%w: .mvault stream ended without verified integrity footer", domain.ErrInvalidArchiveFormat)
	}

	restoredDBs := preflight.DetectedDatabases
	if req.TargetDB != "" {
		restoredDBs = []string{req.TargetDB}
	}

	emitRestoreProgress(progress, domain.ProgressEvent{
		Phase:           "completed",
		CurrentDatabase: currentDB,
		RowsProcessed:   executed,
		BytesWritten:    counter.count,
		Percent:         100,
	})

	return &domain.RestoreSummary{
		FilePath:           req.FilePath,
		Format:             preflight.DetectedFormat,
		RestoredDatabases:  restoredDBs,
		StatementsExecuted: executed,
		BytesRead:          counter.count,
		Duration:           time.Since(start),
		Warnings:           preflight.Warnings,
	}, nil
}

// RewriteDatabaseDirective remaps CREATE DATABASE and USE statements when --target-db is specified.
func RewriteDatabaseDirective(stmt, targetDB string) string {
	trimmed := strings.TrimSpace(stmt)
	upper := strings.ToUpper(trimmed)

	if strings.HasPrefix(upper, "CREATE DATABASE") || strings.HasPrefix(upper, "CREATE SCHEMA") {
		return fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s", quoteIdent(targetDB))
	}
	if strings.HasPrefix(upper, "USE ") || strings.HasPrefix(upper, "USE\t") || strings.HasPrefix(upper, "USE`") {
		return "USE " + quoteIdent(targetDB)
	}
	return stmt
}

func verifyFileSHA256(filePath, expectedHex string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, strings.TrimSpace(expectedHex)) {
		return fmt.Errorf("%w: expected %s, got %s", domain.ErrChecksumMismatch, expectedHex, actual)
	}
	return nil
}

func quoteIdent(ident string) string {
	return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
}

func previewSQL(stmt string, maxLen int) string {
	clean := strings.Join(strings.Fields(stmt), " ")
	if len(clean) <= maxLen {
		return clean
	}
	return clean[:maxLen] + "..."
}

func emitRestoreProgress(ch chan<- domain.ProgressEvent, ev domain.ProgressEvent) {
	if ch == nil {
		return
	}
	select {
	case ch <- ev:
	default:
	}
}

func calcPercentBytes(read, total int64) float64 {
	if total <= 0 {
		return 0
	}
	pct := (float64(read) / float64(total)) * 100
	if pct > 99.9 {
		return 99.9
	}
	return pct
}
