package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/cli"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/mvault"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
)

type memSecretStore struct {
	secrets map[string]string
}

func (m *memSecretStore) SetConnectionPassword(id, pw string) error {
	m.secrets[id] = pw
	return nil
}
func (m *memSecretStore) GetConnectionPassword(id string) (string, error) {
	return m.secrets[id], nil
}
func (m *memSecretStore) DeleteConnectionPassword(id string) error {
	delete(m.secrets, id)
	return nil
}

func TestCLIExitCodes(t *testing.T) {
	if got := cli.MapExitCode(nil); got != cli.ExitSuccess {
		t.Fatalf("got %d, want 0", got)
	}
	if got := cli.MapExitCode(fmt.Errorf("wrap: %w", domain.ErrAuthenticationFailed)); got != cli.ExitConnError {
		t.Fatalf("got %d, want 2", got)
	}
	if got := cli.MapExitCode(fmt.Errorf("wrap: %w", domain.ErrChecksumMismatch)); got != cli.ExitVerifyError {
		t.Fatalf("got %d, want 3", got)
	}
	if got := cli.MapExitCode(context.Canceled); got != cli.ExitCancelled {
		t.Fatalf("got %d, want 4", got)
	}
}

func TestCLIConnectAndVerifyWorkflow(t *testing.T) {
	tmp := t.TempDir()
	db, err := sqlite.Open(filepath.Join(tmp, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	secrets := &memSecretStore{secrets: make(map[string]string)}
	svc := app.NewVaultService(db, secrets, nil)

	var out, errOut bytes.Buffer
	root := cli.NewRootCommand(svc, &out, &errOut)
	root.SetArgs([]string{
		"connect", "add",
		"--name", "staging-db",
		"--host", "10.0.0.5",
		"--user", "backup_ro",
		"--password", "s3cr3t",
		"--skip-test",
		"--json",
	})
	if err := root.Execute(); err != nil {
		t.Fatalf("connect add failed: %v (stderr: %s)", err, errOut.String())
	}

	var addResp map[string]any
	if err := json.Unmarshal(out.Bytes(), &addResp); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, out.String())
	}

	// Write a valid .mvault archive and verify it via CLI.
	archivePath := filepath.Join(tmp, "test.mvault")
	var buf bytes.Buffer
	w, err := mvault.NewStreamWriter(&buf, mvault.WriterOptions{
		Manifest: mvault.Manifest{Databases: []mvault.DatabaseManifest{{Name: "app"}}},
		Compress: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("SELECT 1;\n"))
	_, _ = w.Close()
	_ = os.WriteFile(archivePath, buf.Bytes(), 0o640)

	out.Reset()
	errOut.Reset()
	rootVerify := cli.NewRootCommand(svc, &out, &errOut)
	rootVerify.SetArgs([]string{"verify", archivePath, "--json"})
	if err := rootVerify.Execute(); err != nil {
		t.Fatalf("verify failed: %v", err)
	}
}