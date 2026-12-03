//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/compat"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
	"github.com/mysqlvault/mysqlvault/internal/core/verify"
	"github.com/mysqlvault/mysqlvault/internal/storage/sqlite"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

type memSecretStore struct {
	data map[string]string
}

func (m *memSecretStore) SetConnectionPassword(id, pw string) error {
	m.data[id] = pw
	return nil
}
func (m *memSecretStore) GetConnectionPassword(id string) (string, error) {
	return m.data[id], nil
}
func (m *memSecretStore) DeleteConnectionPassword(id string) error {
	delete(m.data, id)
	return nil
}

type mysqlTarget struct {
	label    string
	host     string
	port     int
	user     string
	password string
	cleanup  func()
}

func TestMySQLVaultFullLifecycleMultiVersion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// Optional override: run against a live/local MySQL server without Docker
	// e.g. MYSQLVAULT_TEST_HOST=127.0.0.1 MYSQLVAULT_TEST_PORT=3306 MYSQLVAULT_TEST_USER=root MYSQLVAULT_TEST_PASS=secret
	if liveHost := os.Getenv("MYSQLVAULT_TEST_HOST"); liveHost != "" {
		port, _ := strconv.Atoi(os.Getenv("MYSQLVAULT_TEST_PORT"))
		if port == 0 {
			port = 3306
		}
		user := os.Getenv("MYSQLVAULT_TEST_USER")
		if user == "" {
			user = "root"
		}
		runLifecycleSuite(t, ctx, mysqlTarget{
			label:    "live-server",
			host:     liveHost,
			port:     port,
			user:     user,
			password: os.Getenv("MYSQLVAULT_TEST_PASS"),
			cleanup:  func() {},
		})
		return
	}

	versions := []struct {
		name  string
		image string
	}{
		{name: "MySQL_5.7", image: "mysql:5.7"},
		{name: "MySQL_8.0", image: "mysql:8.0"},
		{name: "MySQL_8.4_LTS", image: "mysql:8.4"},
	}

	for _, v := range versions {
		v := v
		t.Run(v.name, func(t *testing.T) {
			target := startMySQLContainer(t, ctx, v.name, v.image)
			defer target.cleanup()
			runLifecycleSuite(t, ctx, target)
		})
	}
}

func startMySQLContainer(t *testing.T, ctx context.Context, label, image string) mysqlTarget {
	t.Helper()
	const rootPass = "vault_test_root_pw"

	req := testcontainers.ContainerRequest{
		Image:        image,
		ExposedPorts: []string{"3306/tcp"},
		Env: map[string]string{
			"MYSQL_ROOT_PASSWORD": rootPass,
		},
		WaitingFor: wait.ForAll(
			wait.ForListeningPort("3306/tcp"),
			wait.ForLog("ready for connections").WithOccurrence(2).WithStartupTimeout(2*time.Minute),
		),
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	if err != nil {
		t.Fatalf("start %s container: %v", image, err)
	}

	host, err := container.Host(ctx)
	if err != nil {
		_ = container.Terminate(context.Background())
		t.Fatalf("resolve %s host: %v", image, err)
	}
	mappedPort, err := container.MappedPort(ctx, "3306/tcp")
	if err != nil {
		_ = container.Terminate(context.Background())
		t.Fatalf("resolve %s port: %v", image, err)
	}

	portNum, err := strconv.Atoi(mappedPort.Port())
	if err != nil {
		_ = container.Terminate(context.Background())
		t.Fatalf("parse %s port %q: %v", image, mappedPort.Port(), err)
	}

	// Wait until TCP dial + MySQL ping succeeds.
	addr := net.JoinHostPort(host, mappedPort.Port())
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		dsn := fmt.Sprintf("root:%s@tcp(%s)/?timeout=3s", rootPass, addr)
		db, err := sql.Open("mysql", dsn)
		if err == nil {
			err = db.PingContext(ctx)
			_ = db.Close()
			if err == nil {
				break
			}
		}
		time.Sleep(500 * time.Millisecond)
	}

	return mysqlTarget{
		label:    label,
		host:     host,
		port:     portNum,
		user:     "root",
		password: rootPass,
		cleanup: func() {
			_ = container.Terminate(context.Background())
		},
	}
}

func runLifecycleSuite(t *testing.T, ctx context.Context, target mysqlTarget) {
	t.Helper()
	workDir := t.TempDir()

	stateDB, err := sqlite.Open(filepath.Join(workDir, "state.db"))
	if err != nil {
		t.Fatalf("open state db: %v", err)
	}
	defer stateDB.Close()

	secrets := &memSecretStore{data: make(map[string]string)}
	svc := app.NewVaultService(stateDB, secrets, nil)

	conn := &domain.Connection{
		Name:     "target-" + target.label,
		Host:     target.host,
		Port:     target.port,
		Username: target.user,
		TLSMode:  domain.TLSDisabled,
	}

	// 1. Connection & Compatibility Inspection
	compatReport, err := svc.AddConnection(ctx, conn, target.password, false)
	if err != nil {
		t.Fatalf("AddConnection failed: %v", err)
	}
	if !compatReport.Supported {
		t.Fatalf("expected supported MySQL version, got %s", compatReport.RawVersion)
	}
	t.Logf("[%s] Connected to MySQL %s", target.label, compatReport.RawVersion)

	// 2. Seed rich relational schema (FKs, BLOBs, UTF-8 emojis, View, Stored Function, Trigger)
	rawDB, err := compat.OpenMySQL(ctx, *conn, target.password)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	defer rawDB.Close()

	const srcDB = "mvault_src_shop"
	const dstDB = "mvault_dst_shop"
	defer func() {
		_, _ = rawDB.ExecContext(context.Background(), "DROP DATABASE IF EXISTS `"+srcDB+"`")
		_, _ = rawDB.ExecContext(context.Background(), "DROP DATABASE IF EXISTS `"+dstDB+"`")
	}()

	binaryBlob := []byte{0x00, 0xFF, 0xDE, 0xAD, 0xBE, 0xEF, 0x13, 0x37}
	seedDatabase(t, ctx, rawDB, srcDB, binaryBlob)

	// 3. Database Discovery
	dbs, err := svc.ListDatabases(ctx, conn.Name)
	if err != nil {
		t.Fatalf("ListDatabases: %v", err)
	}
	foundSrc := false
	for _, d := range dbs {
		if d.Name == srcDB {
			foundSrc = true
			if d.TableCount < 3 {
				t.Fatalf("expected at least 3 base tables in %s, got %d", srcDB, d.TableCount)
			}
		}
	}
	if !foundSrc {
		t.Fatalf("database %s not returned by ListDatabases", srcDB)
	}

	// 4. Encrypted .mvault Streaming Backup
	const passphrase = "integration-test-strong-passphrase"
	rec, summary, err := svc.CreateBackup(ctx, conn.Name, domain.ExportRequest{
		Databases:  []string{srcDB},
		Format:     domain.FormatMVault,
		OutputDir:  workDir,
		Passphrase: passphrase,
	}, nil)
	if err != nil {
		t.Fatalf("CreateBackup (.mvault): %v", err)
	}
	if !rec.Encrypted || summary.RowsExported < 3 {
		t.Fatalf("unexpected backup summary: %+v", summary)
	}

	// 5. Tier-1 Offline Cryptographic Verification
	t1Report, err := svc.VerifyBackup(ctx, "", verify.VerifyRequest{
		FilePath:   summary.FilePath,
		Passphrase: passphrase,
	}, nil)
	if err != nil || !t1Report.Valid {
		t.Fatalf("Tier-1 verification failed: %v (%+v)", err, t1Report)
	}

	// 6. Tier-2 Sandbox Test Restoration Verification
	t2Report, err := svc.VerifyBackup(ctx, conn.Name, verify.VerifyRequest{
		FilePath:    summary.FilePath,
		Passphrase:  passphrase,
		TestRestore: true,
	}, nil)
	if err != nil || !t2Report.Valid || t2Report.RestoredTables != 3 {
		t.Fatalf("Tier-2 sandbox verification failed: %v (%+v)", err, t2Report)
	}

	// 7. Remapped Restore into dstDB (--target-db)
	restoreSummary, err := svc.RestoreBackup(ctx, conn.Name, domain.RestoreRequest{
		FilePath:       summary.FilePath,
		TargetDB:       dstDB,
		ForceOverwrite: true,
		Passphrase:     passphrase,
	}, nil)
	if err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}
	if restoreSummary.StatementsExecuted == 0 {
		t.Fatal("expected executed SQL statements > 0")
	}

	// 8. Verify restored data fidelity, BLOB equality, view, stored function, and trigger non-duplication
	verifyRestoredDatabase(t, ctx, rawDB, dstDB, binaryBlob)
}

func seedDatabase(t *testing.T, ctx context.Context, db *sql.DB, dbName string, blobData []byte) {
	t.Helper()
	stmts := []string{
		fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", dbName),
		fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", dbName),
		fmt.Sprintf("USE `%s`", dbName),
		`CREATE TABLE customers (
			id INT AUTO_INCREMENT PRIMARY KEY,
			full_name VARCHAR(120) NOT NULL,
			notes TEXT,
			avatar LONGBLOB
		) ENGINE=InnoDB`,
		`CREATE TABLE orders (
			id INT AUTO_INCREMENT PRIMARY KEY,
			customer_id INT NOT NULL,
			amount DECIMAL(10,2) NOT NULL,
			CONSTRAINT fk_orders_customer FOREIGN KEY (customer_id) REFERENCES customers(id) ON DELETE CASCADE
		) ENGINE=InnoDB`,
		`CREATE TABLE audit_log (
			id INT AUTO_INCREMENT PRIMARY KEY,
			event_name VARCHAR(64) NOT NULL
		) ENGINE=InnoDB`,
		`CREATE TRIGGER trg_orders_after_insert
		 AFTER INSERT ON orders
		 FOR EACH ROW
		 INSERT INTO audit_log (event_name) VALUES (CONCAT('order:', NEW.id))`,
		`CREATE FUNCTION calc_tax(amount DECIMAL(10,2))
		 RETURNS DECIMAL(10,2)
		 DETERMINISTIC
		 RETURN ROUND(amount * 0.16, 2)`,
		`CREATE VIEW v_customer_totals AS
		 SELECT c.id, c.full_name, COALESCE(SUM(o.amount), 0) AS total_spent
		 FROM customers c LEFT JOIN orders o ON o.customer_id = c.id
		 GROUP BY c.id, c.full_name`,
	}

	for _, s := range stmts {
		if _, err := db.ExecContext(ctx, s); err != nil {
			t.Fatalf("seed DDL failed (%s): %v", s, err)
		}
	}

	if _, err := db.ExecContext(ctx,
		fmt.Sprintf("INSERT INTO `%s`.customers (id, full_name, notes, avatar) VALUES (1, ?, ?, ?)", dbName),
		"Alice O'Reilly 🚀", "Line1\nLine2; semicolon", blobData,
	); err != nil {
		t.Fatalf("insert customer: %v", err)
	}

	// Inserting 1 order fires trg_orders_after_insert once, producing 1 row in audit_log.
	if _, err := db.ExecContext(ctx,
		fmt.Sprintf("INSERT INTO `%s`.orders (id, customer_id, amount) VALUES (10, 1, 250.50)", dbName),
	); err != nil {
		t.Fatalf("insert order: %v", err)
	}
}

func verifyRestoredDatabase(t *testing.T, ctx context.Context, db *sql.DB, dstDB string, expectedBlob []byte) {
	t.Helper()

	var name, notes string
	var gotBlob []byte
	err := db.QueryRowContext(ctx,
		fmt.Sprintf("SELECT full_name, notes, avatar FROM `%s`.customers WHERE id = 1", dstDB),
	).Scan(&name, &notes, &gotBlob)
	if err != nil {
		t.Fatalf("query restored customer: %v", err)
	}
	if name != "Alice O'Reilly 🚀" || notes != "Line1\nLine2; semicolon" {
		t.Fatalf("restored text mismatch: name=%q notes=%q", name, notes)
	}
	if !bytes.Equal(gotBlob, expectedBlob) {
		t.Fatalf("restored LONGBLOB mismatch: got %x, want %x", gotBlob, expectedBlob)
	}

	// Trigger must NOT have re-fired during restore (should be exactly 1 row, not 2).
	var auditCount int
	if err := db.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM `%s`.audit_log", dstDB)).Scan(&auditCount); err != nil {
		t.Fatalf("query audit_log: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("expected exactly 1 audit_log row (no duplicate trigger firing), got %d", auditCount)
	}

	// Verify restored View and Stored Function execute cleanly.
	var totalSpent float64
	if err := db.QueryRowContext(ctx,
		fmt.Sprintf("SELECT total_spent FROM `%s`.v_customer_totals WHERE id = 1", dstDB),
	).Scan(&totalSpent); err != nil {
		t.Fatalf("query restored view: %v", err)
	}
	if totalSpent != 250.50 {
		t.Fatalf("expected view total_spent 250.50, got %v", totalSpent)
	}

	var tax float64
	if err := db.QueryRowContext(ctx,
		fmt.Sprintf("SELECT `%s`.calc_tax(100.00)", dstDB),
	).Scan(&tax); err != nil {
		t.Fatalf("call restored stored function: %v", err)
	}
	if tax != 16.00 {
		t.Fatalf("expected stored function result 16.00, got %v", tax)
	}
}