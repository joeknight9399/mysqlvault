package backup_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/core/backup"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

func TestFormatSQLValue(t *testing.T) {
	tests := []struct {
		name   string
		raw    sql.RawBytes
		dbType string
		want   string
	}{
		{"null", nil, "VARCHAR", "NULL"},
		{"integer", sql.RawBytes("42"), "INT", "42"},
		{"decimal", sql.RawBytes("19.95"), "DECIMAL", "19.95"},
		{"blob_hex", sql.RawBytes{0xDE, 0xAD, 0xBE, 0xEF}, "LONGBLOB", "0xdeadbeef"},
		{"empty_blob", sql.RawBytes{}, "VARBINARY", "''"},
		{"escaped_string", sql.RawBytes("O'Reilly\nLine2\\Slash\x00"), "TEXT", `'O\'Reilly\nLine2\\Slash\0'`},
		{"utf8_emoji", sql.RawBytes("MySQLVault 🚀"), "VARCHAR", `'MySQLVault 🚀'`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := backup.FormatSQLValue(tc.raw, tc.dbType)
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestInsertBatcherSplitsByMaxPacket(t *testing.T) {
	var out bytes.Buffer
	batcher := backup.NewInsertBatcher(&out, "users", 55)

	_ = batcher.AddRow([]string{"1", "'alice'"})
	_ = batcher.AddRow([]string{"2", "'bob'"})
	_ = batcher.AddRow([]string{"3", "'charlie'"})
	if err := batcher.Flush(); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected multiple batched INSERT statements, got:\n%s", out.String())
	}
}

type stubDriver struct {
	payload string
	failErr error
}

func (s *stubDriver) Name() string { return "stub" }
func (s *stubDriver) CheckCompatibility(context.Context, *sql.DB) (*domain.CompatReport, error) {
	return &domain.CompatReport{Supported: true}, nil
}
func (s *stubDriver) Export(_ context.Context, _ *sql.DB, req domain.ExportRequest, out io.Writer, _ chan<- domain.ProgressEvent) (*domain.ExportSummary, error) {
	_, _ = io.WriteString(out, s.payload)
	if s.failErr != nil {
		return nil, s.failErr
	}
	return &domain.ExportSummary{Format: req.Format, Databases: req.Databases, TablesExported: 1, RowsExported: 2}, nil
}

func TestRunExportToFileGzipAndAtomicCleanup(t *testing.T) {
	outDir := t.TempDir()
	sqlBody := "CREATE TABLE `t` (`id` INT);\nINSERT INTO `t` VALUES (1),(2);\n"

	summary, err := backup.RunExportToFile(context.Background(), &stubDriver{payload: sqlBody}, nil, domain.ExportRequest{
		Databases: []string{"app_db"},
		Format:    domain.FormatSQLGz,
		OutputDir: outDir,
		FileName:  "app_db.sql.gz",
	}, nil)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}

	wantUncomp := sha256.Sum256([]byte(sqlBody))
	if summary.UncompressedSHA256 != hex.EncodeToString(wantUncomp[:]) {
		t.Fatalf("uncompressed sha256 mismatch: got %s", summary.UncompressedSHA256)
	}

	rawGz, err := os.ReadFile(summary.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(rawGz))
	if err != nil {
		t.Fatal(err)
	}
	decompressed, _ := io.ReadAll(zr)
	_ = zr.Close()
	if string(decompressed) != sqlBody {
		t.Fatalf("decompressed content mismatch")
	}

	// Simulate mid-backup failure and verify no .tmp or final file remains.
	_, err = backup.RunExportToFile(context.Background(), &stubDriver{
		payload: "PARTIAL SQL",
		failErr: errors.New("network dropped"),
	}, nil, domain.ExportRequest{
		Databases: []string{"app_db"},
		Format:    domain.FormatSQL,
		OutputDir: outDir,
		FileName:  "failed.sql",
	}, nil)
	if err == nil {
		t.Fatal("expected error on simulated failure")
	}

	entries, _ := os.ReadDir(outDir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" || e.Name() == "failed.sql" {
			t.Fatalf("found leftover partial file: %s", e.Name())
		}
	}
}