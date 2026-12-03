package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

var ErrNotFound = errors.New("record not found")

type ConnectionRepository struct {
	db *sql.DB
}

func NewConnectionRepository(db *sql.DB) *ConnectionRepository {
	return &ConnectionRepository{db: db}
}

func (r *ConnectionRepository) Create(ctx context.Context, conn *domain.Connection) error {
	if conn.ID == "" {
		conn.ID = uuid.NewString()
	}
	if conn.Port <= 0 {
		conn.Port = 3306
	}
	if conn.TLSMode == "" {
		conn.TLSMode = domain.TLSDisabled
	}

	now := time.Now().UTC()
	conn.CreatedAt = now
	conn.UpdatedAt = now

	const query = `
		INSERT INTO connections (
			id, name, host, port, username, tls_mode,
			ca_cert_path, client_cert_path, client_key_path,
			default_db, last_mysql_version, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	_, err := r.db.ExecContext(ctx, query,
		conn.ID, conn.Name, conn.Host, conn.Port, conn.Username, string(conn.TLSMode),
		nullStr(conn.CACertPath), nullStr(conn.ClientCertPath), nullStr(conn.ClientKeyPath),
		nullStr(conn.DefaultDB), nullStr(conn.LastMySQLVersion),
		conn.CreatedAt.Format(time.RFC3339), conn.UpdatedAt.Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("insert connection %q: %w", conn.Name, err)
	}
	return nil
}

func (r *ConnectionRepository) GetByName(ctx context.Context, name string) (*domain.Connection, error) {
	const query = `
		SELECT id, name, host, port, username, tls_mode,
		       ca_cert_path, client_cert_path, client_key_path,
		       default_db, last_mysql_version, created_at, updated_at
		FROM connections WHERE name = ?`

	return r.scanOne(r.db.QueryRowContext(ctx, query, name))
}

func (r *ConnectionRepository) GetByID(ctx context.Context, id string) (*domain.Connection, error) {
	const query = `
		SELECT id, name, host, port, username, tls_mode,
		       ca_cert_path, client_cert_path, client_key_path,
		       default_db, last_mysql_version, created_at, updated_at
		FROM connections WHERE id = ?`

	return r.scanOne(r.db.QueryRowContext(ctx, query, id))
}

func (r *ConnectionRepository) List(ctx context.Context) ([]domain.Connection, error) {
	const query = `
		SELECT id, name, host, port, username, tls_mode,
		       ca_cert_path, client_cert_path, client_key_path,
		       default_db, last_mysql_version, created_at, updated_at
		FROM connections ORDER BY name ASC`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	defer rows.Close()

	var list []domain.Connection
	for rows.Next() {
		conn, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *conn)
	}
	return list, rows.Err()
}

func (r *ConnectionRepository) UpdateVersion(ctx context.Context, id, version string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := r.db.ExecContext(ctx,
		"UPDATE connections SET last_mysql_version = ?, updated_at = ? WHERE id = ?",
		nullStr(version), now, id,
	)
	if err != nil {
		return fmt.Errorf("update connection version: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *ConnectionRepository) DeleteByName(ctx context.Context, name string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM connections WHERE name = ?", name)
	if err != nil {
		return fmt.Errorf("delete connection %q: %w", name, err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (r *ConnectionRepository) scanOne(row *sql.Row) (*domain.Connection, error) {
	conn, err := scanRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return conn, err
}

func scanRow(s rowScanner) (*domain.Connection, error) {
	var c domain.Connection
	var tlsMode, createdStr, updatedStr string
	var caCert, clientCert, clientKey, defaultDB, lastVer sql.NullString

	err := s.Scan(
		&c.ID, &c.Name, &c.Host, &c.Port, &c.Username, &tlsMode,
		&caCert, &clientCert, &clientKey,
		&defaultDB, &lastVer, &createdStr, &updatedStr,
	)
	if err != nil {
		return nil, err
	}

	c.TLSMode = domain.TLSMode(tlsMode)
	c.CACertPath = caCert.String
	c.ClientCertPath = clientCert.String
	c.ClientKeyPath = clientKey.String
	c.DefaultDB = defaultDB.String
	c.LastMySQLVersion = lastVer.String
	c.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
	c.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	return &c, nil
}

func nullStr(v string) sql.NullString {
	if v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: v, Valid: true}
}