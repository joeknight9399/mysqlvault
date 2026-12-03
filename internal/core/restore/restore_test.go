package restore_test

import (
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/restore"
)

func TestStreamStatementsEdgeCases(t *testing.T) {
	dump := `
-- Leading comment with semicolon;
/*!40101 SET NAMES utf8mb4 */;
CREATE DATABASE IF NOT EXISTS ` + "`shop_db`" + `;
USE ` + "`shop_db`" + `;
INSERT INTO ` + "`notes`" + ` VALUES (1, 'semi;colon inside quote', "double;quote;ok", 'escaped \'quote\'; still inside');
DELIMITER ;;
CREATE TRIGGER ` + "`trg_audit`" + ` AFTER INSERT ON ` + "`notes`" + `
FOR EACH ROW
BEGIN
  INSERT INTO audit_log VALUES (NEW.id, 'inserted; ok');
END;;
DELIMITER ;
INSERT INTO ` + "`notes`" + ` VALUES (2, 'back to normal delimiter 🚀');
`

	var stmts []string
	err := restore.StreamStatements(context.Background(), strings.NewReader(dump), func(stmt string) error {
		stmts = append(stmts, stmt)
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}

	if len(stmts) != 6 {
		t.Fatalf("expected 6 SQL statements, got %d:\n%#v", len(stmts), stmts)
	}
	if !strings.HasPrefix(stmts[0], "/*!40101 SET NAMES utf8mb4 */") {
		t.Fatalf("expected executable comment preserved, got %q", stmts[0])
	}
	if !strings.Contains(stmts[4], "CREATE TRIGGER") || !strings.Contains(stmts[4], "END") {
		t.Fatalf("expected intact trigger body, got %q", stmts[4])
	}
}

func TestRewriteDatabaseDirective(t *testing.T) {
	gotCreate := restore.RewriteDatabaseDirective("CREATE DATABASE IF NOT EXISTS `prod_db` DEFAULT CHARACTER SET utf8mb4", "staging_db")
	if gotCreate != "CREATE DATABASE IF NOT EXISTS `staging_db`" {
		t.Fatalf("unexpected CREATE rewrite: %q", gotCreate)
	}

	gotUse := restore.RewriteDatabaseDirective("USE `prod_db`", "staging_db")
	if gotUse != "USE `staging_db`" {
		t.Fatalf("unexpected USE rewrite: %q", gotUse)
	}

	untouched := restore.RewriteDatabaseDirective("CREATE TABLE `prod_db` (`id` INT)", "staging_db")
	if untouched != "CREATE TABLE `prod_db` (`id` INT)" {
		t.Fatalf("table named prod_db should not be rewritten: %q", untouched)
	}
}

func TestPreflightRestoreDetectsDatabasesAndCorruptGzip(t *testing.T) {
	dir := t.TempDir()
	gzPath := filepath.Join(dir, "sample.sql.gz")

	f, err := os.Create(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(f)
	_, _ = zw.Write([]byte("CREATE DATABASE IF NOT EXISTS `analytics_db`;\nUSE `analytics_db`;\nCREATE TABLE `events` (`id` INT);\n"))
	_ = zw.Close()
	_ = f.Close()

	report, err := restore.PreflightRestore(context.Background(), nil, domain.RestoreRequest{
		FilePath: gzPath,
	})
	if err != nil {
		t.Fatalf("preflight failed: %v", err)
	}
	if !report.HeaderValid || report.DetectedFormat != domain.FormatSQLGz {
		t.Fatalf("unexpected report header: %+v", report)
	}
	if len(report.DetectedDatabases) != 1 || report.DetectedDatabases[0] != "analytics_db" {
		t.Fatalf("expected [analytics_db], got %v", report.DetectedDatabases)
	}

	// Corrupt gzip file should return ErrInvalidArchiveFormat.
	badPath := filepath.Join(dir, "corrupt.sql.gz")
	_ = os.WriteFile(badPath, []byte("not-a-valid-gzip-stream"), 0o640)

	_, err = restore.PreflightRestore(context.Background(), nil, domain.RestoreRequest{
		FilePath: badPath,
	})
	if !errors.Is(err, domain.ErrInvalidArchiveFormat) {
		t.Fatalf("expected ErrInvalidArchiveFormat, got %v", err)
	}
}