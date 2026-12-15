package domain

import "time"

type BackupStatus string

const (
	StatusRunning   BackupStatus = "running"
	StatusSuccess   BackupStatus = "success"
	StatusFailed    BackupStatus = "failed"
	StatusCancelled BackupStatus = "cancelled"
)

type ExportRequest struct {
	Databases       []string     `json:"databases"`
	IncludeTables   []string     `json:"include_tables,omitempty"`
	ExcludeTables   []string     `json:"exclude_tables,omitempty"`
	MaskRules       []MaskRule   `json:"mask_rules,omitempty"`
	MaskSalt        string       `json:"-"`
	Format          BackupFormat `json:"format"`
	OutputDir       string       `json:"output_dir"`
	FileName        string       `json:"file_name,omitempty"`
	MaxPacketBytes  int          `json:"max_packet_bytes,omitempty"`
	Passphrase      string       `json:"-"`
	DisableCompress bool         `json:"disable_compress,omitempty"`
}

type ProgressEvent struct {
	Phase           string  `json:"phase"`
	CurrentDatabase string  `json:"current_database"`
	CurrentObject   string  `json:"current_object"`
	TablesDone      int     `json:"tables_done"`
	TablesTotal     int     `json:"tables_total"`
	RowsProcessed   int64   `json:"rows_processed"`
	BytesWritten    int64   `json:"bytes_written"`
	Percent         float64 `json:"percent"`
}

type ExportSummary struct {
	FilePath              string          `json:"file_path"`
	Format                BackupFormat    `json:"format"`
	Databases             []string        `json:"databases"`
	TablesExported        int             `json:"tables_exported"`
	RowsExported          int64           `json:"rows_exported"`
	MaskedColumns         int             `json:"masked_columns,omitempty"`
	FileSizeBytes         int64           `json:"file_size_bytes"`
	UncompressedSizeBytes int64           `json:"uncompressed_size_bytes"`
	UncompressedSHA256    string          `json:"uncompressed_sha256"`
	PayloadSHA256         string          `json:"payload_sha256"`
	Encrypted             bool            `json:"encrypted"`
	Duration              time.Duration   `json:"duration"`
	Warnings              []CompatWarning `json:"warnings,omitempty"`
}

type BackupRecord struct {
	ID                    string       `json:"id"`
	ConnectionID          string       `json:"connection_id,omitempty"`
	ConnectionName        string       `json:"connection_name"`
	Databases             []string     `json:"databases"`
	Format                BackupFormat `json:"format"`
	FilePath              string       `json:"file_path"`
	FileSizeBytes         int64        `json:"file_size_bytes"`
	UncompressedSizeBytes int64        `json:"uncompressed_size_bytes"`
	UncompressedSHA256    string       `json:"uncompressed_sha256,omitempty"`
	PayloadSHA256         string       `json:"payload_sha256,omitempty"`
	Encrypted             bool         `json:"encrypted"`
	Status                BackupStatus `json:"status"`
	ErrorMessage          string       `json:"error_message,omitempty"`
	StartedAt             time.Time    `json:"started_at"`
	FinishedAt            *time.Time   `json:"finished_at,omitempty"`
	DurationMs            int64        `json:"duration_ms"`
	VerifiedAt            *time.Time   `json:"verified_at,omitempty"`
	VerificationStatus    string       `json:"verification_status,omitempty"`
}
