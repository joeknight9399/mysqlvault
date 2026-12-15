package restore

import (
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/mvault"
)

const preflightScanLimitBytes = 2 * 1024 * 1024 // Scan up to 2 MiB of SQL stream for database & table headers

func DetectBackupFormat(filePath string) (domain.BackupFormat, error) {
	lower := strings.ToLower(filePath)
	switch {
	case strings.HasSuffix(lower, ".sql.gz"):
		return domain.FormatSQLGz, nil
	case strings.HasSuffix(lower, ".sql"):
		return domain.FormatSQL, nil
	case strings.HasSuffix(lower, ".mvault"):
		return domain.FormatMVault, nil
	default:
		return "", fmt.Errorf("%w: unrecognized file extension for %q", domain.ErrInvalidArchiveFormat, filePath)
	}
}

func PreflightRestore(ctx context.Context, db *sql.DB, req domain.RestoreRequest) (*domain.RestorePreflightReport, error) {
	info, err := os.Stat(req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalidArchiveFormat, err)
	}
	if info.IsDir() || info.Size() == 0 {
		return nil, fmt.Errorf("%w: backup file is empty or a directory", domain.ErrInvalidArchiveFormat)
	}

	format, err := DetectBackupFormat(req.FilePath)
	if err != nil {
		return nil, err
	}

	report := &domain.RestorePreflightReport{
		FilePath:       req.FilePath,
		DetectedFormat: format,
		FileSizeBytes:  info.Size(),
	}

	f, err := os.Open(req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("open backup file: %w", err)
	}
	defer f.Close()

	detectedDBSet := make(map[string]bool)
	detectedTableSet := make(map[string]bool)
	var detectedDBs []string
	var detectedTables []string

	addDB := func(dbName string) {
		lower := strings.ToLower(dbName)
		if dbName != "" && !detectedDBSet[lower] {
			detectedDBSet[lower] = true
			detectedDBs = append(detectedDBs, dbName)
		}
	}
	addTable := func(tblName string) {
		lower := strings.ToLower(tblName)
		if tblName != "" && !detectedTableSet[lower] {
			detectedTableSet[lower] = true
			detectedTables = append(detectedTables, tblName)
		}
	}

	switch format {
	case domain.FormatMVault:
		hdr, err := mvault.InspectHeader(f)
		if err != nil {
			return nil, err
		}
		report.HeaderValid = true
		report.Encrypted = hdr.Encrypted
		for _, dbm := range hdr.Manifest.Databases {
			addDB(dbm.Name)
			for _, t := range dbm.Tables {
				addTable(t)
			}
		}

	case domain.FormatSQL, domain.FormatSQLGz:
		var sqlReader io.Reader = f
		if format == domain.FormatSQLGz {
			gz, err := gzip.NewReader(f)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid gzip header: %v", domain.ErrInvalidArchiveFormat, err)
			}
			defer gz.Close()
			sqlReader = gz
		}

		limited := io.LimitReader(sqlReader, preflightScanLimitBytes)
		_ = StreamStatements(ctx, limited, func(stmt string) error {
			if dbName, ok := extractDatabaseNameFromDirective(stmt); ok {
				addDB(dbName)
			}
			if tblName, ok := extractTableNameFromStatement(stmt); ok {
				addTable(tblName)
			}
			return nil
		})
		report.HeaderValid = true
	}

	report.DetectedDatabases = detectedDBs
	report.DetectedTables = detectedTables

	if req.TargetDB != "" && len(detectedDBs) > 1 {
		return nil, fmt.Errorf("target database remapping (--target-db) is only supported for single-database backups (found %d databases)", len(detectedDBs))
	}

	targetNames := detectedDBs
	if req.TargetDB != "" {
		targetNames = []string{req.TargetDB}
	}

	if db != nil && len(targetNames) > 0 {
		existing, err := findExistingDatabases(ctx, db, targetNames)
		if err != nil {
			return nil, err
		}
		if len(existing) > 0 {
			report.ExistingDatabases = existing
			report.RequiresForce = true
			report.Warnings = append(report.Warnings, domain.CompatWarning{
				Code:    "TARGET_DATABASE_EXISTS",
				Message: fmt.Sprintf("Target database(s) already exist and may be overwritten: %s", strings.Join(existing, ", ")),
			})
		}
	}

	return report, nil
}

func findExistingDatabases(ctx context.Context, db *sql.DB, candidates []string) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, fmt.Errorf("query existing databases: %w", err)
	}
	defer rows.Close()

	serverDBs := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		serverDBs[strings.ToLower(name)] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var collisions []string
	for _, c := range candidates {
		if serverDBs[strings.ToLower(c)] {
			collisions = append(collisions, c)
		}
	}
	return collisions, nil
}

func extractDatabaseNameFromDirective(stmt string) (string, bool) {
	trimmed := strings.TrimSpace(stmt)
	upper := strings.ToUpper(trimmed)

	if strings.HasPrefix(upper, "CREATE DATABASE") || strings.HasPrefix(upper, "CREATE SCHEMA") {
		rest := trimmed[len("CREATE DATABASE"):]
		restUpper := strings.ToUpper(strings.TrimSpace(rest))
		rest = strings.TrimSpace(rest)
		if strings.HasPrefix(restUpper, "IF NOT EXISTS") {
			rest = strings.TrimSpace(rest[len("IF NOT EXISTS"):])
		}
		return parseLeadingIdentifier(rest)
	}

	if strings.HasPrefix(upper, "USE ") || strings.HasPrefix(upper, "USE\t") || strings.HasPrefix(upper, "USE`") {
		rest := strings.TrimSpace(trimmed[3:])
		return parseLeadingIdentifier(rest)
	}

	return "", false
}

// extractTableNameFromStatement identifies table-scoped DDL/DML statements for selective restore & preflight inspection.
func extractTableNameFromStatement(stmt string) (string, bool) {
	trimmed := strings.TrimSpace(stmt)
	upper := strings.ToUpper(trimmed)

	prefixes := []struct {
		prefix   string
		optional string
	}{
		{"DROP TABLE", "IF EXISTS"},
		{"CREATE TABLE", "IF NOT EXISTS"},
		{"INSERT INTO", ""},
		{"INSERT IGNORE INTO", ""},
		{"REPLACE INTO", ""},
		{"ALTER TABLE", ""},
		{"TRUNCATE TABLE", ""},
		{"LOCK TABLES", ""},
	}

	for _, p := range prefixes {
		if strings.HasPrefix(upper, p.prefix) {
			nextCharIdx := len(p.prefix)
			if nextCharIdx < len(upper) {
				ch := upper[nextCharIdx]
				if ch != ' ' && ch != '\t' && ch != '\n' && ch != '\r' && ch != '`' {
					continue
				}
			}
			rest := strings.TrimSpace(trimmed[len(p.prefix):])
			if p.optional != "" {
				restUp := strings.ToUpper(rest)
				if strings.HasPrefix(restUp, p.optional) {
					rest = strings.TrimSpace(rest[len(p.optional):])
				}
			}
			return parseLeadingTableIdentifier(rest)
		}
	}
	return "", false
}

func isNonTableSchemaObjectStatement(stmt string) bool {
	trimmed := strings.TrimSpace(stmt)
	upper := strings.ToUpper(trimmed)
	for _, kw := range []string{
		"CREATE VIEW",
		"CREATE OR REPLACE VIEW",
		"CREATE ALGORITHM=",
		"DROP VIEW",
		"CREATE TRIGGER",
		"DROP TRIGGER",
		"CREATE PROCEDURE",
		"DROP PROCEDURE",
		"CREATE FUNCTION",
		"DROP FUNCTION",
		"CREATE EVENT",
		"DROP EVENT",
	} {
		if strings.HasPrefix(upper, kw) {
			return true
		}
	}
	return false
}

func parseLeadingIdentifier(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	if s[0] == '`' {
		end := strings.IndexByte(s[1:], '`')
		if end == -1 {
			return "", false
		}
		return s[1 : 1+end], true
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", false
	}
	return strings.TrimSuffix(fields[0], ";"), true
}

func parseLeadingTableIdentifier(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	// Support optional schema prefix: `db`.`table` or db.table
	first, ok := parseLeadingIdentifier(s)
	if !ok {
		return "", false
	}
	if strings.Contains(first, ".") {
		parts := strings.Split(first, ".")
		last := strings.Trim(parts[len(parts)-1], "`")
		return last, last != ""
	}
	// Advance past first identifier to check for dot qualifier
	var rest string
	if s[0] == '`' {
		end := strings.IndexByte(s[1:], '`')
		rest = strings.TrimSpace(s[end+2:])
	} else {
		rest = strings.TrimSpace(s[len(first):])
	}
	if strings.HasPrefix(rest, ".") {
		return parseLeadingIdentifier(strings.TrimSpace(rest[1:]))
	}
	// Strip trailing parenthesis if e.g. INSERT INTO users(id, name)
	if parenIdx := strings.IndexByte(first, '('); parenIdx > 0 {
		first = first[:parenIdx]
	}
	return first, first != ""
}
