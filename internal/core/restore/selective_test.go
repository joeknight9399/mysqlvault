package restore_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/restore"
)

func TestTableFilterMatching(t *testing.T) {
	inc := domain.NewTableFilter([]string{"Orders", "shop_db.Users"}, []string{"orders"})
	if inc.Allows("shop_db", "orders") {
		t.Fatal("exclude should take precedence over include")
	}
	if !inc.Allows("shop_db", "users") {
		t.Fatal("expected shop_db.users to be allowed")
	}
	if inc.Allows("other_db", "users") {
		t.Fatal("expected other_db.users to be denied by schema-qualified include")
	}
	if inc.Allows("shop_db", "audit_logs") {
		t.Fatal("expected unlisted table audit_logs to be denied")
	}

	excOnly := domain.NewTableFilter(nil, []string{"audit_logs", "sessions"})
	if excOnly.Allows("shop_db", "AUDIT_LOGS") {
		t.Fatal("expected case-insensitive exclude")
	}
	if !excOnly.Allows("shop_db", "payments") {
		t.Fatal("expected non-excluded table to be allowed")
	}
}

func TestPreflightDetectsTablesInSQLDump(t *testing.T) {
	dir := t.TempDir()
	sqlPath := filepath.Join(dir, "multi_table.sql")
	content := `
CREATE DATABASE IF NOT EXISTS ` + "`billing_db`" + `;
USE ` + "`billing_db`" + `;
DROP TABLE IF EXISTS ` + "`invoices`" + `;
CREATE TABLE ` + "`invoices`" + ` (` + "`id`" + ` INT PRIMARY KEY);
INSERT INTO ` + "`invoices`" + ` VALUES (1);
DROP TABLE IF EXISTS ` + "`payments`" + `;
CREATE TABLE ` + "`payments`" + ` (` + "`id`" + ` INT PRIMARY KEY);
INSERT INTO ` + "`payments`" + ` VALUES (10);
`
	if err := os.WriteFile(sqlPath, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}

	report, err := restore.PreflightRestore(context.Background(), nil, domain.RestoreRequest{
		FilePath: sqlPath,
	})
	if err != nil {
		t.Fatalf("preflight failed: %v", err)
	}
	if len(report.DetectedTables) != 2 || report.DetectedTables[0] != "invoices" || report.DetectedTables[1] != "payments" {
		t.Fatalf("expected [invoices payments], got %v", report.DetectedTables)
	}
}
