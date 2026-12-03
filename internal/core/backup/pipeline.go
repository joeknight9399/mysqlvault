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
	switch req.Format {
	case domain.FormatSQL, domain.FormatSQLGz, domain.FormatMVault:
	default:
		return nil, fmt.Errorf("%w: unsupported format %q", domain.ErrInvalidArchiveFormat, req.Format)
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

	var summary *domain.ExportSummary
	if req.Format == domain.FormatMVault {
		var serverVer, sqlMode, charset string
		if report, err := driver.CheckCompatibility(ctx, db); err == nil && report != nil {
			serverVer = report.RawVersion
			sqlMode = report.SQLMode
			charset = report.ServerCharset
		}

		dbManifests := make([]mvault.DatabaseManifest, len(req.Databases))
		for i, name := range req.Databases {
			dbManifests[i] = mvault.DatabaseManifest{Name: name}
		}

		mvWriter, err := mvault.NewStreamWriter(bufFile, mvault.WriterOptions{
			Manifest: mvault.Manifest{
				SourceServer: mvault.ServerManifest{
					Version: serverVer,
					Charset: charset,
					SQLMode: sqlMode,
				},
				Databases: dbManifests,
			},
			Compress:   !req.DisableCompress,
			Passphrase: req.Passphrase,
		})
		if err != nil {
			return nil, err
		}

		summary, err = driver.Export(ctx, db, req, mvWriter, progress)
		if err != nil {
			return nil, err
		}

		mvRes, err := mvWriter.Close()
		if err != nil {
			return nil, err
		}

		summary.FileSizeBytes = mvRes.TotalArchiveBytes
		summary.UncompressedSizeBytes = mvRes.UncompressedBytes
		summary.UncompressedSHA256 = mvRes.UncompressedSHA256
		summary.PayloadSHA256 = mvRes.PayloadSHA256
		summary.Encrypted = mvRes.Encrypted
	} else {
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

		summary, err = driver.Export(ctx, db, req, uncompressedCounter, progress)
		if err != nil {
			return nil, err
		}

		if gzWriter != nil {
			if err := gzWriter.Close(); err != nil {
				return nil, fmt.Errorf("finalize gzip stream: %w", err)
			}
		}

		summary.FileSizeBytes = payloadCounter.count
		summary.UncompressedSizeBytes = uncompressedCounter.count
		summary.UncompressedSHA256 = hex.EncodeToString(uncompressedHash.Sum(nil))
		summary.PayloadSHA256 = hex.EncodeToString(payloadHash.Sum(nil))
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
	summary.Duration = time.Since(start)
	return summary, nil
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