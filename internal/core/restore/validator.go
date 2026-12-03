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

const preflightScanLimitBytes = 512 * 1024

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

	var detected []string
	switch format {
	case domain.FormatSQL:
		detected = scanSQLDatabases(ctx, io.LimitReader(f, preflightScanLimitBytes))
	case domain.FormatSQLGz:
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid gzip header: %v", domain.ErrInvalidArchiveFormat, err)
		}
		defer gz.Close()
		detected = scanSQLDatabases(ctx, io.LimitReader(gz, preflightScanLimitBytes))
	case domain.FormatMVault:
		hdr, err := mvault.InspectHeader(f)
		if err != nil {
			return nil, err
		}
		report.Encrypted = hdr.Encrypted
		for _, dbItem := range hdr.Manifest.Databases {
			detected = append(detected, dbItem.Name)
		}
	}

	report.HeaderValid = true
	report.DetectedDatabases = detected

	if req.TargetDB != "" && len(detected) > 1 {
		return nil, fmt.Errorf("target database remapping (--target-db) is only supported for single-database backups (found %d databases)", len(detected))
	}

	targetNames := detected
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

func scanSQLDatabases(ctx context.Context, r io.Reader) []string {
	detectedSet := make(map[string]bool)
	var detected []string
	_ = StreamStatements(ctx, r, func(stmt string) error {
		if dbName, ok := extractDatabaseNameFromDirective(stmt); ok {
			lower := strings.ToLower(dbName)
			if !detectedSet[lower] {
				detectedSet[lower] = true
				detected = append(detected, dbName)
			}
		}
		return nil
	})
	return detected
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