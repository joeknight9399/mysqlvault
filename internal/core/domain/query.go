package domain

type TableInfo struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	Engine        string `json:"engine"`
	RowEstimate   int64  `json:"row_estimate"`
	DataLength    int64  `json:"data_length"`
	AutoIncrement int64  `json:"auto_increment,omitempty"`
}

type ColumnInfo struct {
	Name       string `json:"name"`
	DataType   string `json:"data_type"`
	ColumnType string `json:"column_type"`
	Nullable   bool   `json:"nullable"`
	Key        string `json:"key"`
	DefaultVal string `json:"default_val,omitempty"`
	Extra      string `json:"extra,omitempty"`
}

type QueryRequest struct {
	Database string `json:"database,omitempty"`
	SQL      string `json:"sql"`
	MaxRows  int    `json:"max_rows,omitempty"`
}

type QueryResult struct {
	Kind         string   `json:"kind"` // "rows" or "exec"
	Columns      []string `json:"columns,omitempty"`
	ColumnTypes  []string `json:"column_types,omitempty"`
	Rows         [][]any  `json:"rows,omitempty"`
	RowsReturned int      `json:"rows_returned"`
	Truncated    bool     `json:"truncated"`
	RowsAffected int64    `json:"rows_affected"`
	LastInsertID int64    `json:"last_insert_id,omitempty"`
	DurationMs   int64    `json:"duration_ms"`
	ExecutedSQL  string   `json:"executed_sql"`
}