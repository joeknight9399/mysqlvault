package domain

import "time"

type RestoreRequest struct {
	FilePath       string   `json:"file_path"`
	TargetDB       string   `json:"target_db,omitempty"`
	IncludeTables  []string `json:"include_tables,omitempty"`
	ExcludeTables  []string `json:"exclude_tables,omitempty"`
	ForceOverwrite bool     `json:"force_overwrite"`
	ExpectedSHA256 string   `json:"expected_sha256,omitempty"`
	Passphrase     string   `json:"-"`
}

type RestorePreflightReport struct {
	FilePath          string          `json:"file_path"`
	DetectedFormat    BackupFormat    `json:"detected_format"`
	FileSizeBytes     int64           `json:"file_size_bytes"`
	HeaderValid       bool            `json:"header_valid"`
	Encrypted         bool            `json:"encrypted"`
	DetectedDatabases []string        `json:"detected_databases"`
	DetectedTables    []string        `json:"detected_tables,omitempty"`
	ExistingDatabases []string        `json:"existing_databases,omitempty"`
	RequiresForce     bool            `json:"requires_force"`
	Warnings          []CompatWarning `json:"warnings,omitempty"`
}

type RestoreSummary struct {
	FilePath           string          `json:"file_path"`
	Format             BackupFormat    `json:"format"`
	RestoredDatabases  []string        `json:"restored_databases"`
	StatementsExecuted int64           `json:"statements_executed"`
	BytesRead          int64           `json:"bytes_read"`
	Duration           time.Duration   `json:"duration"`
	Warnings           []CompatWarning `json:"warnings,omitempty"`
}
