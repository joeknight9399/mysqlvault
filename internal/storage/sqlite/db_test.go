package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
)

func TestConnectionRepositoryCRUD(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "state.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	repo := sqlite.NewConnectionRepository(db)
	ctx := context.Background()

	conn := &domain.Connection{
		Name:      "local-dev",
		Host:      "127.0.0.1",
		Port:      3306,
		Username:  "root",
		TLSMode:   domain.TLSDisabled,
		DefaultDB: "app_db",
	}

	if err := repo.Create(ctx, conn); err != nil {
		t.Fatalf("create connection: %v", err)
	}
	if conn.ID == "" {
		t.Fatal("expected generated UUID for connection ID")
	}

	if err := repo.UpdateVersion(ctx, conn.ID, "8.4.3"); err != nil {
		t.Fatalf("update version: %v", err)
	}

	got, err := repo.GetByName(ctx, "local-dev")
	if err != nil {
		t.Fatalf("get by name: %v", err)
	}
	if got.LastMySQLVersion != "8.4.3" {
		t.Fatalf("expected version 8.4.3, got %q", got.LastMySQLVersion)
	}

	if err := repo.DeleteByName(ctx, "local-dev"); err != nil {
		t.Fatalf("delete by name: %v", err)
	}
}