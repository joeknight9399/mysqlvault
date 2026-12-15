export type BackupFormat = 'mvault' | 'sql.gz' | 'sql';
export type TLSMode = 'false' | 'true' | 'skip-verify' | 'custom';
export type MaskStrategy =
  | 'email'
  | 'phone'
  | 'hash'
  | 'partial'
  | 'redact'
  | 'null'
  | 'fake';

export interface Connection {
  id: string;
  name: string;
  host: string;
  port: number;
  username: string;
  tls_mode: TLSMode;
  default_db?: string;
  last_mysql_version?: string;
}

export interface CompatWarning {
  code: string;
  message: string;
}

export interface CompatReport {
  raw_version: string;
  major_minor: string;
  supported: boolean;
  sql_mode: string;
  server_charset: string;
  warnings?: CompatWarning[];
}

export interface DatabaseInfo {
  name: string;
  table_count: number;
  estimated_bytes: number;
  storage_engines: string[];
  has_non_innodb: boolean;
}

export interface TableInfo {
  name: string;
  type: string;
  engine: string;
  row_estimate: number;
  data_length: number;
  auto_increment?: number;
}

export interface ColumnInfo {
  name: string;
  data_type: string;
  column_type: string;
  nullable: boolean;
  key: string;
  default_val?: string;
  extra?: string;
}

export interface QueryRequest {
  database?: string;
  sql: string;
  max_rows?: number;
}

export interface StatementResult {
  index: number;
  statement: string;
  kind: 'rows' | 'exec';
  columns?: string[];
  column_types?: string[];
  rows?: any[][];
  rows_returned: number;
  truncated: boolean;
  rows_affected: number;
  last_insert_id?: number;
  duration_ms: number;
}

export interface QueryResult {
  kind: 'rows' | 'exec';
  columns?: string[];
  column_types?: string[];
  rows?: any[][];
  rows_returned: number;
  truncated: boolean;
  rows_affected: number;
  last_insert_id?: number;
  duration_ms: number;
  executed_sql: string;
  active_database?: string;
  total_statements: number;
  statements?: StatementResult[];
}

export interface QueryHistoryEntry {
  id: string;
  connection_name: string;
  database?: string;
  sql: string;
  title?: string;
  saved: boolean;
  status: 'success' | 'error';
  rows_count: number;
  duration_ms: number;
  error_message?: string;
  executed_at: string;
}

export interface MaskRule {
  table: string;
  column: string;
  strategy: MaskStrategy;
  replacement?: string;
  keep_prefix?: number;
  keep_suffix?: number;
}

export interface ExportRequest {
  databases: string[];
  include_tables?: string[];
  exclude_tables?: string[];
  mask_rules?: MaskRule[];
  format: BackupFormat;
  output_dir: string;
  file_name?: string;
  Passphrase?: string;
}

export interface RestoreRequest {
  file_path: string;
  target_db?: string;
  include_tables?: string[];
  exclude_tables?: string[];
  force_overwrite: boolean;
  expected_sha256?: string;
  Passphrase?: string;
}

export interface RestorePreflightReport {
  file_path: string;
  detected_format: BackupFormat;
  file_size_bytes: number;
  header_valid: boolean;
  encrypted: boolean;
  detected_databases: string[];
  detected_tables?: string[];
  existing_databases?: string[];
  requires_force: boolean;
  warnings?: CompatWarning[];
}

export interface VerifyReport {
  file_path: string;
  format: BackupFormat;
  tier: string;
  valid: boolean;
  encrypted: boolean;
  uncompressed_bytes: number;
  uncompressed_sha256: string;
  payload_sha256?: string;
  restored_tables?: number;
}

export interface BackupRecord {
  id: string;
  connection_name: string;
  databases: string[];
  format: BackupFormat;
  file_path: string;
  file_size_bytes: number;
  uncompressed_size_bytes: number;
  uncompressed_sha256?: string;
  payload_sha256?: string;
  encrypted: boolean;
  status: 'running' | 'success' | 'failed' | 'cancelled';
  error_message?: string;
  started_at: string;
  duration_ms: number;
  verification_status?: string;
}

export interface Schedule {
  id: string;
  name: string;
  connection_id?: string;
  connection_name: string;
  databases: string[];
  cron_expr: string;
  format: BackupFormat;
  output_dir?: string;
  encrypted: boolean;
  keep_last: number;
  max_age_days: number;
  enabled: boolean;
  last_run_at?: string;
  next_run_at?: string;
  last_status?: string;
  last_error?: string;
}

export interface JobProgressPayload {
  job_id: string;
  kind: 'backup' | 'restore';
  phase: string;
  current_database: string;
  current_object: string;
  tables_done: number;
  tables_total: number;
  rows_processed: number;
  bytes_written: number;
  percent: number;
}

export interface JobCompletionEvent {
  job_id: string;
  kind: 'backup' | 'restore';
  status: 'success' | 'failed' | 'cancelled';
  message?: string;
}

export interface TableBrowseRequest {
  database: string;
  table: string;
  limit?: number;
  offset?: number;
  sort_column?: string;
  sort_dir?: 'ASC' | 'DESC';
  filter_column?: string;
  filter_op?: string;
  filter_value?: string;
}

export interface TableBrowseResult {
  database: string;
  table: string;
  columns: ColumnInfo[];
  primary_keys: string[];
  rows: any[][];
  total_rows: number;
  limit: number;
  offset: number;
  duration_ms: number;
  executed_sql: string;
  create_ddl?: string;
}

export interface RowMutation {
  kind: 'update' | 'insert' | 'delete';
  where?: Record<string, any>;
  values?: Record<string, any>;
}

export interface TableMutationRequest {
  database: string;
  table: string;
  mutations: RowMutation[];
}

export interface TableMutationResult {
  rows_affected: number;
  statements_executed: number;
  duration_ms: number;
  executed_sql: string[];
}