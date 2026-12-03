package mvault_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/mvault"
	"github.com/mysqlvault/mysqlvault/internal/core/verify"
)

func TestMVaultEncryptedRoundTripAndTamperDetection(t *testing.T) {
	sampleSQL := strings.Repeat("INSERT INTO `orders` VALUES (1, 'MySQLVault Encrypted Frame Test 🚀');\n", 500)
	passphrase := "correct-horse-battery-staple"

	var archive bytes.Buffer
	w, err := mvault.NewStreamWriter(&archive, mvault.WriterOptions{
		Manifest: mvault.Manifest{
			SourceServer: mvault.ServerManifest{Version: "8.4.3", Charset: "utf8mb4"},
			Databases:    []mvault.DatabaseManifest{{Name: "commerce_db", Tables: []string{"orders"}}},
		},
		Compress:   true,
		Passphrase: passphrase,
	})
	if err != nil {
		t.Fatalf("new stream writer: %v", err)
	}
	if _, err := io.WriteString(w, sampleSQL); err != nil {
		t.Fatalf("write SQL: %v", err)
	}
	res, err := w.Close()
	if err != nil {
		t.Fatalf("close stream writer: %v", err)
	}
	if !res.Encrypted {
		t.Fatal("expected encrypted result")
	}

	rawArchive := archive.Bytes()

	// 1. Inspect unencrypted JSON manifest without providing passphrase.
	hdr, err := mvault.InspectHeader(bytes.NewReader(rawArchive))
	if err != nil {
		t.Fatalf("inspect header: %v", err)
	}
	if !hdr.Encrypted || !hdr.Compressed || hdr.Manifest.Databases[0].Name != "commerce_db" {
		t.Fatalf("unexpected header metadata: %+v", hdr)
	}

	// 2. Decrypt and verify with correct passphrase.
	r, err := mvault.NewStreamReader(bytes.NewReader(rawArchive), passphrase)
	if err != nil {
		t.Fatalf("new stream reader: %v", err)
	}
	recovered, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read decrypted stream: %v", err)
	}
	if string(recovered) != sampleSQL {
		t.Fatal("decrypted SQL does not match original input")
	}

	// 3. Reject wrong passphrase.
	badReader, err := mvault.NewStreamReader(bytes.NewReader(rawArchive), "wrong-passphrase")
	if err != nil {
		t.Fatalf("init bad reader: %v", err)
	}
	if _, err := io.ReadAll(badReader); !errors.Is(err, domain.ErrDecryptionFailed) {
		t.Fatalf("expected ErrDecryptionFailed for wrong passphrase, got %v", err)
	}

	// 4. Reject tampered payload byte via GCM tag / AAD authentication.
	tampered := append([]byte(nil), rawArchive...)
	tampered[len(tampered)-100] ^= 0xFF
	tamperReader, err := mvault.NewStreamReader(bytes.NewReader(tampered), passphrase)
	if err != nil {
		t.Fatalf("init tamper reader: %v", err)
	}
	if _, err := io.ReadAll(tamperReader); !errors.Is(err, domain.ErrDecryptionFailed) && !errors.Is(err, domain.ErrChecksumMismatch) {
		t.Fatalf("expected decryption or checksum error on tampered frame, got %v", err)
	}

	// 5. Tier-1 offline verification on disk.
	filePath := filepath.Join(t.TempDir(), "commerce_db.mvault")
	if err := os.WriteFile(filePath, rawArchive, 0o640); err != nil {
		t.Fatal(err)
	}
	vReport, err := verify.VerifyTier1(context.Background(), verify.VerifyRequest{
		FilePath:   filePath,
		Passphrase: passphrase,
	})
	if err != nil {
		t.Fatalf("tier-1 verify failed: %v", err)
	}
	if !vReport.Valid || vReport.UncompressedSHA256 != res.UncompressedSHA256 {
		t.Fatalf("unexpected verify report: %+v", vReport)
	}
}