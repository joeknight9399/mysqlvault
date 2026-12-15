package compat

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

var systemDatabases = map[string]bool{
	"information_schema": true,
	"mysql":              true,
	"performance_schema": true,
	"sys":                true,
}

func buildMySQLConfig(conn domain.Connection, password, dbName string) (*mysql.Config, error) {
	cfg := mysql.NewConfig()
	cfg.User = conn.Username
	cfg.Passwd = password
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("%s:%d", conn.Host, conn.Port)
	if dbName != "" {
		cfg.DBName = dbName
	} else {
		cfg.DBName = conn.DefaultDB
	}
	cfg.ParseTime = true
	cfg.Timeout = 10 * time.Second
	cfg.ReadTimeout = 45 * time.Second
	cfg.WriteTimeout = 30 * time.Second
	cfg.Params = map[string]string{"charset": "utf8mb4"}

	tlsName, err := configureTLS(conn)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrConnectionFailed, err)
	}
	if tlsName != "" {
		cfg.TLSConfig = tlsName
	}

	return cfg, nil
}

func OpenMySQL(ctx context.Context, conn domain.Connection, password string) (*sql.DB, error) {
	cfg, err := buildMySQLConfig(conn, password, conn.DefaultDB)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrConnectionFailed, err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1045 {
			return nil, fmt.Errorf("%w: %v", domain.ErrAuthenticationFailed, err)
		}
		return nil, fmt.Errorf("%w: %v", domain.ErrConnectionFailed, err)
	}
	return db, nil
}

// OpenMySQLPool creates a reusable connection pool bound to a specific database without an extra Ping round-trip.
func OpenMySQLPool(conn domain.Connection, password, dbName string) (*sql.DB, error) {
	cfg, err := buildMySQLConfig(conn, password, dbName)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrConnectionFailed, err)
	}

	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

func configureTLS(conn domain.Connection) (string, error) {
	switch conn.TLSMode {
	case "", domain.TLSDisabled:
		return "false", nil
	case domain.TLSPreferred:
		return "true", nil
	case domain.TLSSkipVerify:
		return "skip-verify", nil
	case domain.TLSCustom:
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if conn.CACertPath != "" {
			pemBytes, err := os.ReadFile(conn.CACertPath)
			if err != nil {
				return "", fmt.Errorf("read CA cert: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pemBytes) {
				return "", errors.New("invalid CA certificate PEM")
			}
			tlsCfg.RootCAs = pool
		}
		if conn.ClientCertPath != "" && conn.ClientKeyPath != "" {
			cert, err := tls.LoadX509KeyPair(conn.ClientCertPath, conn.ClientKeyPath)
			if err != nil {
				return "", fmt.Errorf("load client keypair: %w", err)
			}
			tlsCfg.Certificates = []tls.Certificate{cert}
		}
		key := "mvault_" + conn.ID
		if err := mysql.RegisterTLSConfig(key, tlsCfg); err != nil {
			return "", err
		}
		return key, nil
	default:
		return "", fmt.Errorf("unknown tls_mode %q", conn.TLSMode)
	}
}

func InspectServer(ctx context.Context, db *sql.DB) (*domain.CompatReport, error) {
	var rawVersion, sqlMode, charset string
	if err := db.QueryRowContext(ctx, "SELECT VERSION(), @@SESSION.sql_mode, @@character_set_server").
		Scan(&rawVersion, &sqlMode, &charset); err != nil {
		return nil, fmt.Errorf("query server metadata: %w", err)
	}

	majorMinor := extractMajorMinor(rawVersion)
	supported := majorMinor == "5.7" || majorMinor == "8.0" || majorMinor == "8.4"

	report := &domain.CompatReport{
		RawVersion:    rawVersion,
		MajorMinor:    majorMinor,
		Supported:     supported,
		SQLMode:       sqlMode,
		ServerCharset: charset,
	}

	if strings.Contains(strings.ToLower(rawVersion), "mariadb") {
		report.Supported = false
		report.Warnings = append(report.Warnings, domain.CompatWarning{
			Code:    "MARIADB_DETECTED",
			Message: "MariaDB detected; MySQLVault targets MySQL 5.7, 8.0, and 8.4 LTS.",
		})
	} else if !supported {
		report.Warnings = append(report.Warnings, domain.CompatWarning{
			Code:    "UNSUPPORTED_VERSION",
			Message: fmt.Sprintf("MySQL %s is outside tested LTS targets (5.7, 8.0, 8.4).", rawVersion),
		})
	}

	return report, nil
}

func DiscoverDatabases(ctx context.Context, db *sql.DB) ([]domain.DatabaseInfo, error) {
	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if !systemDatabases[strings.ToLower(name)] {
			names = append(names, name)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(names) == 0 {
		return []domain.DatabaseInfo{}, nil
	}

	statsByDB, err := inspectAllDatabasesMetadata(ctx, db)
	if err != nil {
		return nil, err
	}

	results := make([]domain.DatabaseInfo, 0, len(names))
	for _, dbName := range names {
		if info, ok := statsByDB[dbName]; ok {
			results = append(results, info)
		} else {
			results = append(results, domain.DatabaseInfo{Name: dbName})
		}
	}
	return results, nil
}

func inspectAllDatabasesMetadata(ctx context.Context, db *sql.DB) (map[string]domain.DatabaseInfo, error) {
	const query = `
		SELECT
			TABLE_SCHEMA,
			COUNT(*),
			COALESCE(SUM(COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)), 0),
			COALESCE(GROUP_CONCAT(DISTINCT ENGINE), '')
		FROM INFORMATION_SCHEMA.TABLES
		WHERE TABLE_TYPE = 'BASE TABLE'
		GROUP BY TABLE_SCHEMA`

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("inspect database metadata: %w", err)
	}
	defer rows.Close()

	stats := make(map[string]domain.DatabaseInfo)
	for rows.Next() {
		var dbName string
		var count int
		var estBytes int64
		var enginesCSV string
		if err := rows.Scan(&dbName, &count, &estBytes, &enginesCSV); err != nil {
			return nil, err
		}
		if systemDatabases[strings.ToLower(dbName)] {
			continue
		}

		var engines []string
		hasNonInnoDB := false
		if enginesCSV != "" {
			for _, eng := range strings.Split(enginesCSV, ",") {
				eng = strings.TrimSpace(eng)
				if eng == "" {
					continue
				}
				engines = append(engines, eng)
				if !strings.EqualFold(eng, "InnoDB") {
					hasNonInnoDB = true
				}
			}
		}

		stats[dbName] = domain.DatabaseInfo{
			Name:           dbName,
			TableCount:     count,
			EstimatedBytes: estBytes,
			StorageEngines: engines,
			HasNonInnoDB:   hasNonInnoDB,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return stats, nil
}

func extractMajorMinor(raw string) string {
	clean := strings.SplitN(raw, "-", 2)[0]
	parts := strings.Split(clean, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return clean
}
