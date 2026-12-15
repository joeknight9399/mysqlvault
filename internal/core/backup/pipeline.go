package backup

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/mvault"
	"github.com/mysqlvault/mysqlvault/internal/storage/fs"
)

type countingWriter struct {
	w     io.Writer
	count int64
}

func (cw *countingWriter) Write(p []byte) (int, error) {
	n, err := cw.w.Write(p)
	cw.count += int64(n)
	return n, err
}

func RunExportToFile(
	ctx context.Context,
	driver BackupDriver,
	db *sql.DB,
	req domain.ExportRequest,
	progress chan<- domain.ProgressEvent,
) (*domain.ExportSummary, error) {
	start := time.Now()

	if req.Format == "" {
		req.Format = domain.FormatMVault
	}
	if req.Format != domain.FormatMVault && req.Format != domain.FormatSQL && req.Format != domain.FormatSQLGz {
		return nil, fmt.Errorf("%w: unsupported archive format %q", domain.ErrInvalidArchiveFormat, req.Format)
	}

	outDir := req.OutputDir
	if outDir == "" {
		var err error
		outDir, err = fs.DefaultBackupDir()
		if err != nil {
			return nil, err
		}
	}
	if err := fs.VerifyDestinationWritable(outDir); err != nil {
		return nil, err
	}

	finalName := req.FileName
	if finalName == "" {
		prefix := "multi_db"
		if len(req.Databases) == 1 {
			prefix = sanitizeFilePart(req.Databases[0])
		}
		if len(req.IncludeTables) == 1 {
			prefix += "_" + sanitizeFilePart(req.IncludeTables[0])
		}
		finalName = fmt.Sprintf("%s_%s.%s", prefix, time.Now().UTC().Format("20060102_150405"), req.Format)
	}

	finalPath := filepath.Join(outDir, finalName)
	tmpPath := finalPath + ".tmp"

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrDestinationUnavailable, err)
	}

	committed := false
	defer func() {
		if !committed {
			_ = f.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	bufFile := bufio.NewWriterSize(f, 256*1024)

	if req.Format == domain.FormatMVault {
		manifest, err := buildMVaultManifest(ctx, db, req)
		if err != nil {
			return nil, err
		}

		mvWriter, err := mvault.NewStreamWriter(bufFile, mvault.WriterOptions{
			Manifest:   manifest,
			Compress:   !req.DisableCompress,
			Passphrase: req.Passphrase,
		})
		if err != nil {
			return nil, err
		}

		summary, err := driver.Export(ctx, db, req, mvWriter, progress)
		if err != nil {
			return nil, err
		}

		writeRes, err := mvWriter.Close()
		if err != nil {
			return nil, err
		}
		if err := bufFile.Flush(); err != nil {
			return nil, fmt.Errorf("flush backup buffer: %w", err)
		}
		if err := f.Sync(); err != nil {
			return nil, fmt.Errorf("sync backup file: %w", err)
		}
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("close backup file: %w", err)
		}
		if err := os.Rename(tmpPath, finalPath); err != nil {
			return nil, fmt.Errorf("atomic commit rename: %w", err)
		}
		committed = true

		summary.FilePath = finalPath
		summary.FileSizeBytes = writeRes.TotalArchiveBytes
		summary.UncompressedSizeBytes = writeRes.UncompressedBytes
		summary.UncompressedSHA256 = writeRes.UncompressedSHA256
		summary.PayloadSHA256 = writeRes.PayloadSHA256
		summary.Encrypted = writeRes.Encrypted
		summary.Duration = time.Since(start)
		return summary, nil
	}

	// Plain .sql or .sql.gz pipeline
	payloadHash := sha256.New()
	payloadCounter := &countingWriter{w: io.MultiWriter(bufFile, payloadHash)}

	var compressWriter io.Writer = payloadCounter
	var gzWriter *gzip.Writer
	if req.Format == domain.FormatSQLGz {
		gzWriter = gzip.NewWriter(payloadCounter)
		compressWriter = gzWriter
	}

	uncompressedHash := sha256.New()
	uncompressedCounter := &countingWriter{w: io.MultiWriter(compressWriter, uncompressedHash)}

	summary, err := driver.Export(ctx, db, req, uncompressedCounter, progress)
	if err != nil {
		return nil, err
	}

	if gzWriter != nil {
		if err := gzWriter.Close(); err != nil {
			return nil, fmt.Errorf("finalize gzip stream: %w", err)
		}
	}
	if err := bufFile.Flush(); err != nil {
		return nil, fmt.Errorf("flush backup buffer: %w", err)
	}
	if err := f.Sync(); err != nil {
		return nil, fmt.Errorf("sync backup file: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("close backup file: %w", err)
	}

	if err := os.Rename(tmpPath, finalPath); err != nil {
		return nil, fmt.Errorf("atomic commit rename: %w", err)
	}
	committed = true

	summary.FilePath = finalPath
	summary.FileSizeBytes = payloadCounter.count
	summary.UncompressedSizeBytes = uncompressedCounter.count
	summary.UncompressedSHA256 = hex.EncodeToString(uncompressedHash.Sum(nil))
	summary.PayloadSHA256 = hex.EncodeToString(payloadHash.Sum(nil))
	summary.Duration = time.Since(start)

	return summary, nil
}

func buildMVaultManifest(ctx context.Context, db *sql.DB, req domain.ExportRequest) (mvault.Manifest, error) {
	var version, charset, sqlMode string
	_ = db.QueryRowContext(ctx, "SELECT VERSION(), @@character_set_server, @@sql_mode").Scan(&version, &charset, &sqlMode)

	filter := domain.NewTableFilter(req.IncludeTables, req.ExcludeTables)
	var dbManifests []mvault.DatabaseManifest

	for _, dbName := range req.Databases {
		rows, err := db.QueryContext(ctx, `
			SELECT TABLE_NAME FROM INFORMATION_SCHEMA.TABLES
			WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE'
			ORDER BY TABLE_NAME ASC`, dbName)
		if err != nil {
			return mvault.Manifest{}, fmt.Errorf("inspect manifest tables for %q: %w", dbName, err)
		}
		var tables []string
		for rows.Next() {
			var t string
			if err := rows.Scan(&t); err != nil {
				_ = rows.Close()
				return mvault.Manifest{}, err
			}
			if filter.Allows(dbName, t) {
				tables = append(tables, t)
			}
		}
		_ = rows.Close()

		var routinesCount, triggersCount int
		if !filter.HasExplicitIncludes() {
			_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM INFORMATION_SCHEMA.ROUTINES WHERE ROUTINE_SCHEMA = ?", dbName).Scan(&routinesCount)
			_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM INFORMATION_SCHEMA.TRIGGERS WHERE TRIGGER_SCHEMA = ?", dbName).Scan(&triggersCount)
		}

		dbManifests = append(dbManifests, mvault.DatabaseManifest{
			Name:          dbName,
			Tables:        tables,
			RoutinesCount: routinesCount,
			TriggersCount: triggersCount,
		})
	}

	return mvault.Manifest{
		SourceServer: mvault.ServerManifest{
			Version: version,
			Charset: charset,
			SQLMode: sqlMode,
		},
		Databases: dbManifests,
	}, nil
}

func sanitizeFilePart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "backup"
	}
	return b.String()
}
