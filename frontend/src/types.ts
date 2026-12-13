export type BackupFormat = 'mvault' | 'sql.gz' | 'sql';
export type TLSMode = 'false' | 'true' | 'skip-verify' | 'custom';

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
}

export interface ExportRequest {
  databases: string[];
  format: BackupFormat;
  output_dir: string;
  file_name?: string;
  Passphrase?: string;
}

export interface RestoreRequest {
  file_path: string;
  target_db?: string;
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