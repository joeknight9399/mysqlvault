package domain

import "time"

type TLSMode string

const (
	TLSDisabled   TLSMode = "false"
	TLSPreferred  TLSMode = "true"
	TLSSkipVerify TLSMode = "skip-verify"
	TLSCustom     TLSMode = "custom"
)

type BackupFormat string

const (
	FormatSQL    BackupFormat = "sql"
	FormatSQLGz  BackupFormat = "sql.gz"
	FormatMVault BackupFormat = "mvault"
)

type Connection struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Host             string    `json:"host"`
	Port             int       `json:"port"`
	Username         string    `json:"username"`
	TLSMode          TLSMode   `json:"tls_mode"`
	CACertPath       string    `json:"ca_cert_path,omitempty"`
	ClientCertPath   string    `json:"client_cert_path,omitempty"`
	ClientKeyPath    string    `json:"client_key_path,omitempty"`
	DefaultDB        string    `json:"default_db,omitempty"`
	LastMySQLVersion string    `json:"last_mysql_version,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type CompatWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type CompatReport struct {
	RawVersion      string          `json:"raw_version"`
	MajorMinor      string          `json:"major_minor"`
	Supported       bool            `json:"supported"`
	SQLMode         string          `json:"sql_mode"`
	ServerCharset   string          `json:"server_charset"`
	Warnings        []CompatWarning `json:"warnings"`
}

type DatabaseInfo struct {
	Name             string   `json:"name"`
	TableCount       int      `json:"table_count"`
	EstimatedBytes   int64    `json:"estimated_bytes"`
	StorageEngines   []string `json:"storage_engines"`
	HasNonInnoDB     bool     `json:"has_non_innodb"`
}