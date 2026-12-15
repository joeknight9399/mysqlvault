import type {
  BackupRecord,
  ColumnInfo,
  CompatReport,
  Connection,
  DatabaseInfo,
  ExportRequest,
  JobCompletionEvent,
  JobProgressPayload,
  QueryHistoryEntry,
  QueryRequest,
  QueryResult,
  RestorePreflightReport,
  RestoreRequest,
  Schedule,
  TableBrowseRequest,
  TableBrowseResult,
  TableInfo,
  TableMutationRequest,
  TableMutationResult,
  VerifyReport,
} from '../types';

declare global {
  interface Window {
    go?: {
      gui?: {
        DesktopBridge: {
          GetDefaultBackupDir(): Promise<string>;
          SelectBackupDirectory(): Promise<string>;
          SelectBackupFile(): Promise<string>;
          SaveQueryExportFile(defaultFilename: string, content: string): Promise<string>;
          ListConnections(): Promise<Connection[]>;
          AddConnection(conn: Partial<Connection>, password: string, skipTest: boolean): Promise<CompatReport>;
          TestConnection(name: string): Promise<CompatReport>;
          RemoveConnection(name: string): Promise<void>;
          ListDatabases(connName: string): Promise<DatabaseInfo[]>;
          ListTables(connName: string, dbName: string): Promise<TableInfo[]>;
          DescribeTable(connName: string, dbName: string, tableName: string): Promise<ColumnInfo[]>;
          BrowseTable(connName: string, req: TableBrowseRequest): Promise<TableBrowseResult>;
          ApplyTableMutations(connName: string, req: TableMutationRequest): Promise<TableMutationResult>;
          ExecuteQuery(connName: string, req: QueryRequest): Promise<QueryResult>;
          ListQueryHistory(connName: string, savedOnly: boolean, limit: number): Promise<QueryHistoryEntry[]>;
          ToggleSaveQuery(id: string, saved: boolean, title: string): Promise<void>;
          DeleteQueryHistory(id: string): Promise<void>;
          ClearQueryHistory(connName: string): Promise<void>;
          StartBackup(connName: string, req: ExportRequest): Promise<string>;
          CancelJob(jobID: string): Promise<boolean>;
          PreflightRestore(connName: string, req: RestoreRequest): Promise<RestorePreflightReport>;
          StartRestore(connName: string, req: RestoreRequest): Promise<string>;
          VerifyBackup(connName: string, req: { file_path: string; Passphrase?: string; test_restore: boolean }): Promise<VerifyReport>;
          ListHistory(limit: number): Promise<BackupRecord[]>;
          ListSchedules(): Promise<Schedule[]>;
          CreateSchedule(sc: Partial<Schedule>, passphrase: string): Promise<void>;
          SetScheduleEnabled(name: string, enabled: boolean): Promise<void>;
          RunScheduleNow(name: string): Promise<void>;
          DeleteSchedule(name: string): Promise<void>;
        };
      };
    };
    runtime?: {
      EventsOn(eventName: string, callback: (data: any) => void): () => void;
    };
  }
}

function bridge() {
  const b = window.go?.gui?.DesktopBridge;
  if (!b) {
    throw new Error('Wails DesktopBridge unavailable. Launch via mysqlvault-desktop.');
  }
  return b;
}

export const vaultAPI = {
  getDefaultBackupDir: () => bridge().GetDefaultBackupDir(),
  selectBackupDirectory: () => bridge().SelectBackupDirectory(),
  selectBackupFile: () => bridge().SelectBackupFile(),
  saveQueryExportFile: (defaultFilename: string, content: string) =>
    bridge().SaveQueryExportFile(defaultFilename, content),
  listConnections: () => bridge().ListConnections(),
  addConnection: (conn: Partial<Connection>, password: string, skipTest = false) =>
    bridge().AddConnection(conn, password, skipTest),
  testConnection: (name: string) => bridge().TestConnection(name),
  removeConnection: (name: string) => bridge().RemoveConnection(name),
  listDatabases: (connName: string) => bridge().ListDatabases(connName),
  listTables: (connName: string, dbName: string) => bridge().ListTables(connName, dbName),
  describeTable: (connName: string, dbName: string, tableName: string) =>
    bridge().DescribeTable(connName, dbName, tableName),
  browseTable: (connName: string, req: TableBrowseRequest) => bridge().BrowseTable(connName, req),
  applyTableMutations: (connName: string, req: TableMutationRequest) =>
    bridge().ApplyTableMutations(connName, req),
  executeQuery: (connName: string, req: QueryRequest) => bridge().ExecuteQuery(connName, req),
  listQueryHistory: (connName = '', savedOnly = false, limit = 100) =>
    bridge().ListQueryHistory(connName, savedOnly, limit),
  toggleSaveQuery: (id: string, saved: boolean, title = '') =>
    bridge().ToggleSaveQuery(id, saved, title),
  deleteQueryHistory: (id: string) => bridge().DeleteQueryHistory(id),
  clearQueryHistory: (connName = '') => bridge().ClearQueryHistory(connName),
  startBackup: (connName: string, req: ExportRequest) => bridge().StartBackup(connName, req),
  cancelJob: (jobID: string) => bridge().CancelJob(jobID),
  preflightRestore: (connName: string, req: RestoreRequest) => bridge().PreflightRestore(connName, req),
  startRestore: (connName: string, req: RestoreRequest) => bridge().StartRestore(connName, req),
  verifyBackup: (connName: string, req: { file_path: string; Passphrase?: string; test_restore: boolean }) =>
    bridge().VerifyBackup(connName, req),
  listHistory: (limit = 100) => bridge().ListHistory(limit),
  listSchedules: () => bridge().ListSchedules(),
  createSchedule: (sc: Partial<Schedule>, passphrase: string) => bridge().CreateSchedule(sc, passphrase),
  setScheduleEnabled: (name: string, enabled: boolean) => bridge().SetScheduleEnabled(name, enabled),
  runScheduleNow: (name: string) => bridge().RunScheduleNow(name),
  deleteSchedule: (name: string) => bridge().DeleteSchedule(name),

  onJobProgress: (cb: (ev: JobProgressPayload) => void) =>
    window.runtime ? window.runtime.EventsOn('job:progress', cb) : () => {},
  onJobCompleted: (cb: (ev: JobCompletionEvent) => void) =>
    window.runtime ? window.runtime.EventsOn('job:completed', cb) : () => {},
};