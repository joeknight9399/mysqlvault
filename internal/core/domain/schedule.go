package domain

import "time"

type Schedule struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	ConnectionID   string       `json:"connection_id"`
	ConnectionName string       `json:"connection_name"`
	Databases      []string     `json:"databases"`
	CronExpr       string       `json:"cron_expr"`
	Format         BackupFormat `json:"format"`
	OutputDir      string       `json:"output_dir,omitempty"`
	Encrypted      bool         `json:"encrypted"`
	KeepLast       int          `json:"keep_last"`
	MaxAgeDays     int          `json:"max_age_days"`
	Enabled        bool         `json:"enabled"`
	LastRunAt      *time.Time   `json:"last_run_at,omitempty"`
	NextRunAt      *time.Time   `json:"next_run_at,omitempty"`
	LastStatus     string       `json:"last_status,omitempty"`
	LastError      string       `json:"last_error,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
}