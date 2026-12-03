package verify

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

	"github.com/google/uuid"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/mvault"
	"github.com/mysqlvault/mysqlvault/internal/core/restore"
)

type VerifyRequest struct {
	FilePath       string `json:"file_path"`
	Passphrase     string `json:"-"`
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
	TestRestore    bool   `json:"test_restore"`
}

type VerifyReport struct {
	FilePath           string              `json:"file_path"`
	Format             domain.BackupFormat `json:"format"`
	Tier               string              `json:"tier"`
	Valid              bool                `json:"valid"`
	Encrypted          bool                `json:"encrypted"`
	UncompressedBytes  int64               `json:"uncompressed_bytes"`
	UncompressedSHA256 string              `json:"uncompressed_sha256"`
	PayloadSHA256      string              `json:"payload_sha256,omitempty"`
	RestoredTables     int                 `json:"restored_tables,omitempty"`
	Duration           time.Duration       `json:"duration"`
}

// VerifyTier1 performs offline structural, cryptographic, and checksum verification without a MySQL connection.
func VerifyTier1(ctx context.Context, req VerifyRequest) (*VerifyReport, error) {
	start := time.Now()
	format, err := restore.DetectBackupFormat(req.FilePath)
	if err != nil {
		return nil, err
	}

	f, err := os.Open(req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrInvalidArchiveFormat, err)
	}
	defer f.Close()

	report := &VerifyReport{
		FilePath: req.FilePath,
		Format:   format,
		Tier:     "tier1_integrity",
	}

	switch format {
	case domain.FormatMVault:
		mvReader, err := mvault.NewStreamReader(f, req.Passphrase)
		if err != nil {
			return nil, err
		}
		report.Encrypted = mvReader.Manifest().Encryption != nil

		if _, err := io.Copy(io.Discard, mvReader); err != nil {
			return nil, err
		}
		footer := mvReader.VerifiedFooter()
		if footer == nil {
			return nil, fmt.Errorf("%w: missing verified footer", domain.ErrInvalidArchiveFormat)
		}

		report.UncompressedBytes = int64(footer.UncompressedBytes)
		report.UncompressedSHA256 = hex.EncodeToString(footer.UncompressedSHA256[:])
		report.PayloadSHA256 = hex.EncodeToString(footer.PayloadSHA256[:])

	case domain.FormatSQL, domain.FormatSQLGz:
		payloadHash := sha256.New()
		tee := io.TeeReader(f, payloadHash)

		var sqlStream io.Reader = tee
		if format == domain.FormatSQLGz {
			gz, err := gzip.NewReader(tee)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid gzip stream: %v", domain.ErrInvalidArchiveFormat, err)
			}
			defer gz.Close()
			sqlStream = gz
		}

		uncompHash := sha256.New()
		n, err := io.Copy(uncompHash, sqlStream)
		if err != nil {
			return nil, fmt.Errorf("%w: stream read error: %v", domain.ErrInvalidArchiveFormat, err)
		}
		// Drain any remaining gzip trailer bytes into payloadHash.
		_, _ = io.Copy(io.Discard, tee)

		report.UncompressedBytes = n
		report.UncompressedSHA256 = hex.EncodeToString(uncompHash.Sum(nil))
		report.PayloadSHA256 = hex.EncodeToString(payloadHash.Sum(nil))
	}

	if req.ExpectedSHA256 != "" {
		want := strings.TrimSpace(req.ExpectedSHA256)
		if !strings.EqualFold(want, report.PayloadSHA256) && !strings.EqualFold(want, report.UncompressedSHA256) {
			return nil, fmt.Errorf("%w: expected digest %s does not match file checksums", domain.ErrChecksumMismatch, want)
		}
	}

	report.Valid = true
	report.Duration = time.Since(start)
	return report, nil
}

// VerifyTier2Sandbox runs Tier 1 verification first, then restores into an isolated temporary database and drops it.
func VerifyTier2Sandbox(ctx context.Context, db *sql.DB, req VerifyRequest, progress chan<- domain.ProgressEvent) (*VerifyReport, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: MySQL connection required for Tier-2 sandbox verification", domain.ErrConnectionFailed)
	}

	start := time.Now()
	tier1, err := VerifyTier1(ctx, req)
	if err != nil {
		return nil, err
	}

	sandboxDB := "_mvault_verify_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	quotedSandbox := "`" + sandboxDB + "`"

	defer func() {
		_, _ = db.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+quotedSandbox)
	}()

	_, err = restore.RestoreFromFile(ctx, db, domain.RestoreRequest{
		FilePath:       req.FilePath,
		TargetDB:       sandboxDB,
		ForceOverwrite: true,
		Passphrase:     req.Passphrase,
	}, progress)
	if err != nil {
		return nil, err
	}

	var tableCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM INFORMATION_SCHEMA.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE'`, sandboxDB).Scan(&tableCount); err != nil {
		return nil, fmt.Errorf("count restored sandbox tables: %w", err)
	}

	tier1.Tier = "tier2_sandbox_restore"
	tier1.RestoredTables = tableCount
	tier1.Duration = time.Since(start)
	return tier1, nil
}