package domain

type TableBrowseRequest struct {
	Database     string `json:"database"`
	Table        string `json:"table"`
	Limit        int    `json:"limit,omitempty"`
	Offset       int    `json:"offset,omitempty"`
	SortColumn   string `json:"sort_column,omitempty"`
	SortDir      string `json:"sort_dir,omitempty"`
	FilterColumn string `json:"filter_column,omitempty"`
	FilterOp     string `json:"filter_op,omitempty"`
	FilterValue  string `json:"filter_value,omitempty"`
}

type TableBrowseResult struct {
	Database    string       `json:"database"`
	Table       string       `json:"table"`
	Columns     []ColumnInfo `json:"columns"`
	PrimaryKeys []string     `json:"primary_keys"`
	Rows        [][]any      `json:"rows"`
	TotalRows   int64        `json:"total_rows"`
	Limit       int          `json:"limit"`
	Offset      int          `json:"offset"`
	DurationMs  int64        `json:"duration_ms"`
	ExecutedSQL string       `json:"executed_sql"`
	CreateDDL   string       `json:"create_ddl,omitempty"`
}

type RowMutation struct {
	Kind   string         `json:"kind"` // "update", "insert", "delete"
	Where  map[string]any `json:"where,omitempty"`
	Values map[string]any `json:"values,omitempty"`
}

type TableMutationRequest struct {
	Database  string        `json:"database"`
	Table     string        `json:"table"`
	Mutations []RowMutation `json:"mutations"`
}

type TableMutationResult struct {
	RowsAffected       int64    `json:"rows_affected"`
	StatementsExecuted int      `json:"statements_executed"`
	DurationMs         int64    `json:"duration_ms"`
	ExecutedSQL        []string `json:"executed_sql"`
}
