import React, { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Database,
  Download,
  FolderOpen,
  HardDrive,
  KeyRound,
  Lock,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  ShieldCheck,
  Table2,
  TableProperties,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';
import { vaultAPI } from './api/vault';
import { ArchiveInspectorPane } from './components/ArchiveInspectorPane';
import { BrandMark } from './components/BrandMark';
import { MaskingRulesEditor } from './components/MaskingRulesEditor';
import { SchedulesView } from './components/SchedulesView';
import { SqlConsoleView } from './components/SqlConsoleView';
import { TableBrowserView } from './components/TableBrowserView';
import { TableSelectorBox } from './components/TableSelectorBox';
import type {
  BackupFormat,
  BackupRecord,
  ColumnInfo,
  CompatReport,
  Connection,
  DatabaseInfo,
  JobProgressPayload,
  MaskRule,
  RestorePreflightReport,
  TLSMode,
  TableInfo,
  VerifyReport,
} from './types';

type WorkbenchView = 'vault' | 'browser' | 'sql' | 'schedules' | 'servers';
type ActiveDrawer = 'backup' | 'restore' | 'verify' | 'add-server' | null;

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / Math.pow(1024, i);
  return `${val >= 100 || i === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`;
}

export default function App() {
  const isMac = useMemo(
    () => typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform),
    []
  );
  const modKey = isMac ? '⌘' : 'Ctrl+';

  const [view, setView] = useState<WorkbenchView>('vault');
  const [drawer, setDrawer] = useState<ActiveDrawer>(null);
  const [notice, setNotice] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);

  // Core data
  const [connections, setConnections] = useState<Connection[]>([]);
  const [activeConn, setActiveConn] = useState<string>('');
  const [expandedServers, setExpandedServers] = useState<Record<string, boolean>>({});
  const [expandedDBs, setExpandedDBs] = useState<Record<string, boolean>>({});
  const [dbCache, setDbCache] = useState<Record<string, DatabaseInfo[]>>({});
  const [tableCache, setTableCache] = useState<Record<string, Record<string, TableInfo[]>>>({});
  const [columnCache, setColumnCache] = useState<
    Record<string, Record<string, Record<string, ColumnInfo[]>>>
  >({});
  const [loadingDBs, setLoadingDBs] = useState<Record<string, boolean>>({});
  const [loadingTables, setLoadingTables] = useState<Record<string, boolean>>({});
  const [history, setHistory] = useState<BackupRecord[]>([]);
  const [defaultDir, setDefaultDir] = useState<string>('');

  // Table Browser & SQL Console external launch triggers
  const [browserTrigger, setBrowserTrigger] = useState<{
    seq: number;
    database: string;
    tableName: string;
  } | null>(null);

  const [sqlTrigger, setSqlTrigger] = useState<{
    seq: number;
    database: string;
    tableName: string;
    sql: string;
    autoRun: boolean;
  } | null>(null);

  // Ledger state
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedRecord, setSelectedRecord] = useState<BackupRecord | null>(null);

  // Live background job tracking
  const [activeJobID, setActiveJobID] = useState<string | null>(null);
  const [jobProgress, setJobProgress] = useState<JobProgressPayload | null>(null);

  // Backup Drawer state
  const [bkDBs, setBkDBs] = useState<string[]>([]);
  const [bkTables, setBkTables] = useState<string[]>([]);
  const [bkMaskRules, setBkMaskRules] = useState<MaskRule[]>([]);
  const [bkDetectingPII, setBkDetectingPII] = useState(false);
  const [bkFormat, setBkFormat] = useState<BackupFormat>('mvault');
  const [bkDir, setBkDir] = useState('');
  const [bkName, setBkName] = useState('');
  const [bkEncrypt, setBkEncrypt] = useState(true);
  const [bkPass, setBkPass] = useState('');

  // Restore Drawer state
  const [rsFile, setRsFile] = useState('');
  const [rsTargetDB, setRsTargetDB] = useState('');
  const [rsTables, setRsTables] = useState<string[]>([]);
  const [rsForce, setRsForce] = useState(false);
  const [rsPass, setRsPass] = useState('');
  const [rsPreflight, setRsPreflight] = useState<RestorePreflightReport | null>(null);

  // Verify Drawer state
  const [vfFile, setVfFile] = useState('');
  const [vfTestRestore, setVfTestRestore] = useState(false);
  const [vfPass, setVfPass] = useState('');
  const [vfRunning, setVfRunning] = useState(false);
  const [vfReport, setVfReport] = useState<VerifyReport | null>(null);

  // Add Server Drawer state
  const [srvName, setSrvName] = useState('');
  const [srvHost, setSrvHost] = useState('127.0.0.1');
  const [srvPort, setSrvPort] = useState(3306);
  const [srvUser, setSrvUser] = useState('');
  const [srvPass, setSrvPass] = useState('');
  const [srvTLS, setSrvTLS] = useState<TLSMode>('false');
  const [srvDefaultDB, setSrvDefaultDB] = useState('');
  const [srvSaving, setSrvSaving] = useState(false);
  const [compatResult, setCompatResult] = useState<CompatReport | null>(null);

  const notify = (type: 'ok' | 'err', text: string) => {
    setNotice({ type, text });
    setTimeout(() => {
      setNotice((prev) => (prev?.text === text ? null : prev));
    }, 5500);
  };

  const loadDatabasesForServer = async (connName: string) => {
    if (!connName) return;
    setLoadingDBs((prev) => ({ ...prev, [connName]: true }));
    try {
      const list = await vaultAPI.listDatabases(connName);
      setDbCache((prev) => ({ ...prev, [connName]: list || [] }));
    } catch (err: any) {
      notify('err', `Schema discovery failed on ${connName}: ${err}`);
    } finally {
      setLoadingDBs((prev) => ({ ...prev, [connName]: false }));
    }
  };

  const loadTablesForDB = async (connName: string, dbName: string): Promise<TableInfo[]> => {
    const key = `${connName}:${dbName}`;
    setLoadingTables((prev) => ({ ...prev, [key]: true }));
    try {
      const tables = await vaultAPI.listTables(connName, dbName);
      const safe = tables || [];
      setTableCache((prev) => ({
        ...prev,
        [connName]: {
          ...(prev[connName] || {}),
          [dbName]: safe,
        },
      }));
      return safe;
    } catch (err: any) {
      notify('err', `Failed loading tables in ${dbName}: ${err}`);
      return [];
    } finally {
      setLoadingTables((prev) => ({ ...prev, [key]: false }));
    }
  };

  const ensureColumnsLoaded = async (
    connName: string,
    dbName: string,
    tableName: string
  ): Promise<ColumnInfo[]> => {
    if (!connName || !dbName || !tableName || tableName === '*') return [];
    const cached = columnCache[connName]?.[dbName]?.[tableName];
    if (cached) return cached;
    try {
      const cols = await vaultAPI.describeTable(connName, dbName, tableName);
      const safe = cols || [];
      setColumnCache((prev) => ({
        ...prev,
        [connName]: {
          ...(prev[connName] || {}),
          [dbName]: {
            ...(prev[connName]?.[dbName] || {}),
            [tableName]: safe,
          },
        },
      }));
      return safe;
    } catch {
      return [];
    }
  };

  const refreshAll = async () => {
    try {
      const [conns, hist, defDir] = await Promise.all([
        vaultAPI.listConnections(),
        vaultAPI.listHistory(100),
        vaultAPI.getDefaultBackupDir(),
      ]);
      const safeConns = conns || [];
      const safeHist = hist || [];
      setConnections(safeConns);
      setHistory(safeHist);
      setDefaultDir(defDir);
      setBkDir((prev) => prev || defDir);

      setSelectedRecord((prev) =>
        prev ? safeHist.find((h) => h.id === prev.id) || safeHist[0] || null : safeHist[0] || null
      );

      if (safeConns.length > 0) {
        const chosen =
          activeConn && safeConns.some((c) => c.name === activeConn)
            ? activeConn
            : safeConns[0].name;
        setActiveConn(chosen);
        setExpandedServers((prev) => ({ ...prev, [chosen]: true }));
        await loadDatabasesForServer(chosen);
      }
    } catch (err: any) {
      notify('err', String(err));
    }
  };

  useEffect(() => {
    refreshAll();
    const offProgress = vaultAPI.onJobProgress((ev) => setJobProgress(ev));
    const offCompleted = vaultAPI.onJobCompleted((ev) => {
      setActiveJobID(null);
      setJobProgress(null);
      notify(ev.status === 'success' ? 'ok' : 'err', ev.message || `Job ${ev.status}`);
      refreshAll();
    });
    return () => {
      offProgress();
      offCompleted();
    };
  }, []);

  // Ensure tables are loaded when Backup Drawer has a single target schema selected
  useEffect(() => {
    if (drawer === 'backup' && bkDBs.length === 1 && activeConn) {
      const targetDB = bkDBs[0];
      if (!tableCache[activeConn]?.[targetDB] && !loadingTables[`${activeConn}:${targetDB}`]) {
        loadTablesForDB(activeConn, targetDB);
      }
    }
  }, [drawer, bkDBs, activeConn]);

  // OS-aware keyboard shortcuts: Ctrl+1..5 (Linux/Windows) or Cmd+1..5 (macOS)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const modifier = isMac ? e.metaKey : e.ctrlKey;
      if (!modifier) return;
      if (e.key === '1') {
        e.preventDefault();
        setView('vault');
      } else if (e.key === '2') {
        e.preventDefault();
        setView('browser');
      } else if (e.key === '3') {
        e.preventDefault();
        setView('sql');
      } else if (e.key === '4') {
        e.preventDefault();
        setView('schedules');
      } else if (e.key === '5') {
        e.preventDefault();
        setView('servers');
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [isMac]);

  const toggleServerNode = async (connName: string) => {
    const next = !expandedServers[connName];
    setExpandedServers((prev) => ({ ...prev, [connName]: next }));
    setActiveConn(connName);
    if (next && !dbCache[connName]) {
      await loadDatabasesForServer(connName);
    }
  };

  const toggleDatabaseNode = async (connName: string, dbName: string) => {
    const key = `${connName}:${dbName}`;
    const next = !expandedDBs[key];
    setExpandedDBs((prev) => ({ ...prev, [key]: next }));
    setActiveConn(connName);
    if (next && !tableCache[connName]?.[dbName]) {
      await loadTablesForDB(connName, dbName);
    }
  };

  const openBackupDrawer = (preselectedDB?: string) => {
    setBkDBs(preselectedDB ? [preselectedDB] : []);
    setBkTables([]);
    setBkMaskRules([]);
    setBkName('');
    setBkPass('');
    setDrawer('backup');
  };

  const handleAutoDetectPII = async () => {
    if (!activeConn || bkDBs.length !== 1) return;
    const dbName = bkDBs[0];
    const allTbls = (tableCache[activeConn]?.[dbName] || []).map((t) => t.name);
    const targetTbls =
      bkTables.length > 0 && !bkTables.includes('__none__') ? bkTables : allTbls;

    setBkDetectingPII(true);
    try {
      const detected: MaskRule[] = [];
      for (const tbl of targetTbls) {
        const cols = await ensureColumnsLoaded(activeConn, dbName, tbl);
        for (const col of cols) {
          const c = col.name.toLowerCase();
          if (c.includes('email')) {
            detected.push({ table: tbl, column: col.name, strategy: 'email' });
          } else if (c.includes('phone') || c.includes('mobile') || c.includes('tel')) {
            detected.push({ table: tbl, column: col.name, strategy: 'phone' });
          } else if (
            c.includes('password') ||
            c.includes('passwd') ||
            c.includes('secret') ||
            c.includes('token') ||
            c.includes('api_key')
          ) {
            detected.push({ table: tbl, column: col.name, strategy: 'null' });
          } else if (
            c.includes('ssn') ||
            c.includes('national_id') ||
            c.includes('passport') ||
            c.includes('credit_card') ||
            c.includes('card_number') ||
            c.includes('iban')
          ) {
            detected.push({
              table: tbl,
              column: col.name,
              strategy: 'partial',
              keep_prefix: 0,
              keep_suffix: 4,
            });
          } else if (
            c === 'first_name' ||
            c === 'last_name' ||
            c === 'full_name' ||
            c === 'name' ||
            c.includes('address') ||
            c.includes('street')
          ) {
            detected.push({ table: tbl, column: col.name, strategy: 'fake' });
          } else if (c.includes('ip_addr') || c === 'ip') {
            detected.push({
              table: tbl,
              column: col.name,
              strategy: 'redact',
              replacement: '0.0.0.0',
            });
          }
        }
      }
      setBkMaskRules(detected);
      if (detected.length === 0) {
        notify('ok', `No common PII column names detected in ${dbName}.`);
      }
    } finally {
      setBkDetectingPII(false);
    }
  };

  const runRestorePreflight = async (filePath: string) => {
    if (!filePath.trim() || !activeConn) return;
    try {
      const pre = await vaultAPI.preflightRestore(activeConn, {
        file_path: filePath.trim(),
        force_overwrite: false,
      });
      setRsPreflight(pre);
      setRsTables([]);
    } catch {
      setRsPreflight(null);
      setRsTables([]);
    }
  };

  const openRestoreDrawer = (filePath?: string) => {
    setRsFile(filePath || '');
    setRsTargetDB('');
    setRsTables([]);
    setRsForce(false);
    setRsPass('');
    setRsPreflight(null);
    setDrawer('restore');
    if (filePath && activeConn) {
      runRestorePreflight(filePath);
    }
  };

  const openVerifyDrawer = (filePath?: string) => {
    setVfFile(filePath || '');
    setVfReport(null);
    setVfPass('');
    setDrawer('verify');
  };

  // Telemetry calculations
  const telemetry = useMemo(() => {
    const successful = history.filter((h) => h.status === 'success');
    const totalStored = successful.reduce((acc, r) => acc + (r.file_size_bytes || 0), 0);
    const totalRaw = successful.reduce((acc, r) => acc + (r.uncompressed_size_bytes || 0), 0);
    const savedPct =
      totalRaw > 0 && totalStored < totalRaw
        ? Math.round((1 - totalStored / totalRaw) * 100)
        : 0;
    return {
      count: successful.length,
      totalStored,
      savedPct,
    };
  }, [history]);

  const filteredHistory = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return history;
    return history.filter(
      (r) =>
        r.connection_name.toLowerCase().includes(q) ||
        r.format.toLowerCase().includes(q) ||
        (r.databases || []).some((d) => d.toLowerCase().includes(q))
    );
  }, [history, searchQuery]);

  const activeServerObj = connections.find((c) => c.name === activeConn);

  const noBackupTablesSelected =
    bkDBs.length === 1 && bkTables.length === 1 && bkTables[0] === '__none__';
  const noRestoreTablesSelected =
    rsTables.length === 1 && rsTables[0] === '__none__';

  const singleBackupDB = bkDBs.length === 1 ? bkDBs[0] : '';
  const singleBackupDBTables = useMemo(
    () => (singleBackupDB ? (tableCache[activeConn]?.[singleBackupDB] || []).map((t) => t.name) : []),
    [singleBackupDB, tableCache, activeConn]
  );

  const renderIntegrityBadge = (rec: BackupRecord) => {
    if (rec.status === 'failed') {
      return (
        <span className="inline-flex items-center gap-1 rounded bg-rose-500/12 px-1.5 py-0.5 text-[10.5px] font-medium text-rose-300">
          Backup Failed
        </span>
      );
    }
    const v = (rec.verification_status || '').toLowerCase();
    if (v.includes('tier2')) {
      return (
        <span className="inline-flex items-center gap-1 rounded bg-emerald-500/12 px-1.5 py-0.5 text-[10.5px] font-medium text-emerald-300">
          <CheckCircle2 className="h-3 w-3" /> Verified · Tier 2
        </span>
      );
    }
    if (v.startsWith('verified')) {
      return (
        <span className="inline-flex items-center gap-1 rounded bg-emerald-500/12 px-1.5 py-0.5 text-[10.5px] font-medium text-emerald-300">
          <CheckCircle2 className="h-3 w-3" /> Verified · Tier 1
        </span>
      );
    }
    if (v.startsWith('failed')) {
      return (
        <span className="inline-flex items-center gap-1 rounded bg-rose-500/12 px-1.5 py-0.5 text-[10.5px] font-medium text-rose-300">
          <AlertTriangle className="h-3 w-3" /> Integrity Failed
        </span>
      );
    }
    return (
      <span className="inline-flex items-center rounded bg-[#181E29] px-1.5 py-0.5 text-[10.5px] text-[#7A8499]">
        Unverified
      </span>
    );
  };

  return (
    <div className="flex h-screen w-screen flex-col overflow-hidden bg-[#0A0D12] text-[#E5E9F0]">
      {/* ZONE 1: UNIFIED TOP WORKBENCH TOOLBAR (42px) */}
      <header className="wb-chrome flex h-[42px] shrink-0 items-center justify-between border-b px-3 select-none">
        <div className="flex items-center gap-3">
          {/* Brand */}
          <div className="flex items-center gap-2 pr-1">
            <BrandMark />
            <span className="text-[13px] font-semibold tracking-tight text-[#F1F5F9]">
              MySQLVault
            </span>
          </div>

          <div className="h-4 w-px bg-[#1E2430]" />

          {/* Active Server Selector Pill */}
          <div className="flex items-center gap-1.5 rounded border border-[#222937] bg-[#11151C] px-2 py-1">
            <span
              className={`h-2 w-2 rounded-full ${
                activeConn ? 'bg-emerald-400' : 'bg-[#4B5568]'
              }`}
            />
            <select
              value={activeConn}
              onChange={(e) => {
                setActiveConn(e.target.value);
                setExpandedServers((prev) => ({ ...prev, [e.target.value]: true }));
                loadDatabasesForServer(e.target.value);
              }}
              className="bg-transparent text-[11.5px] font-medium text-[#E5E9F0] focus:outline-none"
            >
              {connections.length === 0 ? (
                <option value="">No Server Configured</option>
              ) : (
                connections.map((c) => (
                  <option key={c.id} value={c.name} className="bg-[#11151C]">
                    {c.name} ({c.host})
                  </option>
                ))
              )}
            </select>
          </div>

          {/* Primary Workbench Mode Switcher */}
          <nav className="flex items-center rounded border border-[#1E2430] bg-[#090C10] p-0.5 text-[11.5px]">
            {(
              [
                { id: 'vault', label: 'Vault & Backups', icon: HardDrive },
                { id: 'browser', label: 'Data Browser', icon: TableProperties },
                { id: 'sql', label: 'SQL Console', icon: Terminal },
                { id: 'schedules', label: 'Schedules', icon: Clock },
                { id: 'servers', label: 'Servers', icon: Server },
              ] as const
            ).map((tab) => {
              const Icon = tab.icon;
              const active = view === tab.id;
              return (
                <button
                  key={tab.id}
                  onClick={() => setView(tab.id)}
                  className={`flex items-center gap-1.5 rounded px-2.5 py-1 font-medium transition-colors ${
                    active
                      ? 'bg-[#19202D] text-[#F1F5F9]'
                      : 'text-[#7A8499] hover:text-[#CBD5E1]'
                  }`}
                >
                  <Icon className={`h-3.5 w-3.5 ${active ? 'text-emerald-400' : ''}`} />
                  {tab.label}
                </button>
              );
            })}
          </nav>
        </div>

        {/* Right Toolbar Actions & Live Job Meter */}
        <div className="flex items-center gap-2">
          {activeJobID && (
            <div className="flex items-center gap-2 rounded border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1 text-[11px] text-emerald-200">
              <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-400" />
              <span className="font-mono">
                {jobProgress?.current_object || 'Streaming...'} ({Math.round(jobProgress?.percent || 0)}%)
              </span>
              <button
                onClick={() => vaultAPI.cancelJob(activeJobID)}
                className="ml-1 rounded bg-rose-500/20 px-1.5 py-0.5 text-[10px] font-semibold text-rose-200 hover:bg-rose-500/30"
              >
                Cancel
              </button>
            </div>
          )}

          <button
            onClick={refreshAll}
            title="Refresh ledger and schemas"
            className="rounded border border-[#222937] bg-[#11151C] p-1.5 text-[#8B95A7] hover:border-[#303A4E] hover:text-white"
          >
            <RefreshCw className="h-3.5 w-3.5" />
          </button>

          <button
            disabled={!activeConn}
            onClick={() => openBackupDrawer()}
            className="inline-flex items-center gap-1.5 rounded bg-emerald-500 px-2.5 py-1 text-[11.5px] font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
          >
            <Plus className="h-3.5 w-3.5" /> Backup
          </button>
        </div>
      </header>

      {/* Notification Banner */}
      {notice && (
        <div
          className={`flex shrink-0 items-center justify-between border-b px-3.5 py-1.5 text-[11.5px] ${
            notice.type === 'ok'
              ? 'border-emerald-500/25 bg-emerald-500/10 text-emerald-200'
              : 'border-rose-500/30 bg-rose-500/12 text-rose-200'
          }`}
        >
          <span>{notice.text}</span>
          <button onClick={() => setNotice(null)} className="opacity-75 hover:opacity-100">
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* MIDDLE WORKSPACE: EXPLORER + MAIN CANVAS + INSPECTOR */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* ZONE 2: COLLAPSIBLE SERVER, SCHEMA & TABLE EXPLORER (242px) */}
        <aside className="wb-panel flex w-[242px] shrink-0 flex-col border-r select-none">
          <div className="flex h-9 shrink-0 items-center justify-between border-b border-[#1E2430] px-3">
            <span className="text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C]">
              Explorer
            </span>
            <button
              onClick={() => {
                setCompatResult(null);
                setDrawer('add-server');
              }}
              title="Add MySQL server"
              className="rounded p-1 text-[#7A8499] hover:bg-[#19202C] hover:text-emerald-400"
            >
              <Plus className="h-3.5 w-3.5" />
            </button>
          </div>

          <div className="flex-1 space-y-1 overflow-y-auto p-2">
            {connections.length === 0 ? (
              <div className="rounded border border-dashed border-[#222937] p-3 text-center text-[11px] text-[#6E788C]">
                No servers saved.
                <button
                  onClick={() => setDrawer('add-server')}
                  className="mt-2 block w-full rounded bg-[#161B24] py-1 font-medium text-emerald-400 hover:bg-[#1D2430]"
                >
                  + Connect Server
                </button>
              </div>
            ) : (
              connections.map((conn) => {
                const expanded = !!expandedServers[conn.name];
                const dbs = dbCache[conn.name] || [];
                const isSelected = activeConn === conn.name;
                return (
                  <div key={conn.id} className="space-y-0.5">
                    <button
                      onClick={() => toggleServerNode(conn.name)}
                      className={`flex w-full items-center justify-between rounded px-2 py-1.5 text-left text-[12px] ${
                        isSelected
                          ? 'bg-[#171E2B] font-medium text-[#F1F5F9]'
                          : 'text-[#9AA5B8] hover:bg-[#141923] hover:text-[#E5E9F0]'
                      }`}
                    >
                      <span className="flex min-w-0 items-center gap-1.5">
                        {expanded ? (
                          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-[#6E788C]" />
                        ) : (
                          <ChevronRight className="h-3.5 w-3.5 shrink-0 text-[#6E788C]" />
                        )}
                        <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-400" />
                        <span className="truncate">{conn.name}</span>
                      </span>
                      {conn.last_mysql_version && (
                        <span className="ml-1 shrink-0 font-mono text-[10px] text-[#5C6678]">
                          {conn.last_mysql_version.split('-')[0]}
                        </span>
                      )}
                    </button>

                    {expanded && (
                      <div className="ml-3 space-y-0.5 border-l border-[#1E2430] pl-1.5">
                        {loadingDBs[conn.name] ? (
                          <div className="px-2 py-1 text-[11px] text-[#5C6678]">Loading schemas...</div>
                        ) : dbs.length === 0 ? (
                          <div className="px-2 py-1 text-[11px] text-[#5C6678]">No user schemas</div>
                        ) : (
                          dbs.map((db) => {
                            const dbKey = `${conn.name}:${db.name}`;
                            const dbExpanded = !!expandedDBs[dbKey];
                            const tables = tableCache[conn.name]?.[db.name] || [];
                            return (
                              <div key={db.name} className="space-y-0.5">
                                <div className="group flex items-center justify-between rounded px-1.5 py-1 text-[11.5px] text-[#9AA5B8] hover:bg-[#151B26] hover:text-[#E5E9F0]">
                                  <button
                                    onClick={() => toggleDatabaseNode(conn.name, db.name)}
                                    className="flex min-w-0 flex-1 items-center gap-1 text-left"
                                  >
                                    {dbExpanded ? (
                                      <ChevronDown className="h-3 w-3 shrink-0 text-[#5C6678]" />
                                    ) : (
                                      <ChevronRight className="h-3 w-3 shrink-0 text-[#5C6678]" />
                                    )}
                                    <Database className="h-3 w-3 shrink-0 text-sky-400/80" />
                                    <span className="truncate font-mono text-[11px]">{db.name}</span>
                                  </button>
                                  <div className="flex items-center gap-1">
                                    <button
                                      onClick={() => {
                                        setActiveConn(conn.name);
                                        openBackupDrawer(db.name);
                                      }}
                                      title={`Snapshot ${db.name}`}
                                      className="rounded px-1 text-[9.5px] text-emerald-400 opacity-0 hover:bg-emerald-500/15 group-hover:opacity-100"
                                    >
                                      Backup
                                    </button>
                                    <span className="tabular-nums text-[10px] text-[#5C6678]">
                                      {db.table_count}t
                                    </span>
                                  </div>
                                </div>

                                {dbExpanded && (
                                  <div className="ml-3.5 space-y-0.5 border-l border-[#19202D] pl-1.5">
                                    {loadingTables[dbKey] ? (
                                      <div className="px-2 py-0.5 text-[10.5px] text-[#5C6678]">
                                        Loading tables...
                                      </div>
                                    ) : tables.length === 0 ? (
                                      <div className="px-2 py-0.5 text-[10.5px] text-[#5C6678]">
                                        Empty schema
                                      </div>
                                    ) : (
                                      tables.map((tbl) => (
                                        <div
                                          key={tbl.name}
                                          className="group/tbl flex items-center justify-between rounded px-1.5 py-0.5 text-[11px] text-[#8B95A7] hover:bg-[#172030] hover:text-emerald-200"
                                        >
                                          <button
                                            onClick={() => {
                                              setActiveConn(conn.name);
                                              setView('browser');
                                              setBrowserTrigger({
                                                seq: Date.now(),
                                                database: db.name,
                                                tableName: tbl.name,
                                              });
                                            }}
                                            title={`Browse ${tbl.name} (~${tbl.row_estimate} rows)`}
                                            className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
                                          >
                                            <Table2 className="h-2.5 w-2.5 shrink-0 text-[#5C6678]" />
                                            <span className="truncate font-mono text-[10.5px]">
                                              {tbl.name}
                                            </span>
                                          </button>
                                          <button
                                            onClick={() => {
                                              setActiveConn(conn.name);
                                              setView('sql');
                                              setSqlTrigger({
                                                seq: Date.now(),
                                                database: db.name,
                                                tableName: tbl.name,
                                                sql: `SELECT * FROM \`${tbl.name}\` LIMIT 100;\n`,
                                                autoRun: true,
                                              });
                                            }}
                                            title={`Query ${tbl.name} in SQL Console`}
                                            className="rounded px-1 text-[9.5px] text-sky-400 opacity-0 hover:bg-sky-500/15 group-hover/tbl:opacity-100"
                                          >
                                            SQL
                                          </button>
                                        </div>
                                      ))
                                    )}
                                  </div>
                                )}
                              </div>
                            );
                          })
                        )}
                      </div>
                    )}
                  </div>
                );
              })
            )}
          </div>

          {/* Storage Footnote */}
          <div className="border-t border-[#1E2430] px-3 py-2 text-[10.5px] text-[#5C6678]">
            <div className="truncate font-mono" title={defaultDir}>
              {defaultDir || '~/MySQLVault/backups'}
            </div>
          </div>
        </aside>

        {/* ZONE 3: MAIN WORKSPACE */}
        <main className="flex min-w-0 flex-1 overflow-hidden">
          {view === 'vault' && (
            <>
              <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
                {/* Compact Telemetry & Action Strip */}
                <div className="flex h-10 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-3.5 select-none">
                  <div className="flex items-center gap-3 text-[11.5px] tabular-nums">
                    <span className="font-semibold text-[#E5E9F0]">
                      {telemetry.count} {telemetry.count === 1 ? 'Archive' : 'Archives'}
                    </span>
                    <span className="text-[#2A3344]">•</span>
                    <span className="text-[#8B95A7]">
                      Footprint <strong className="font-medium text-[#D8DEE9]">{formatBytes(telemetry.totalStored)}</strong>
                    </span>
                    {telemetry.savedPct > 0 && (
                      <>
                        <span className="text-[#2A3344]">•</span>
                        <span className="text-emerald-400">-{telemetry.savedPct}% Zstd compression</span>
                      </>
                    )}
                  </div>

                  <div className="flex items-center gap-2">
                    <div className="relative">
                      <Search className="pointer-events-none absolute left-2 top-1/2 h-3 w-3 -translate-y-1/2 text-[#5C6678]" />
                      <input
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                        placeholder="Filter ledger..."
                        className="wb-input w-44 rounded py-1 pl-6 pr-2 text-[11px]"
                      />
                    </div>
                    <button
                      onClick={() => openRestoreDrawer()}
                      className="inline-flex items-center gap-1 rounded border border-[#252E3F] bg-[#141923] px-2 py-1 text-[11px] font-medium text-[#CBD5E1] hover:border-[#344056] hover:text-white"
                    >
                      <RotateCcw className="h-3 w-3 text-sky-400" /> Restore
                    </button>
                    <button
                      onClick={() => openVerifyDrawer()}
                      className="inline-flex items-center gap-1 rounded border border-[#252E3F] bg-[#141923] px-2 py-1 text-[11px] font-medium text-[#CBD5E1] hover:border-[#344056] hover:text-white"
                    >
                      <ShieldCheck className="h-3 w-3 text-emerald-400" /> Verify
                    </button>
                  </div>
                </div>

                {/* High-Density Fixed-Height Backup Ledger */}
                <div className="flex-1 overflow-auto">
                  <table className="w-full border-collapse text-left text-[12px]">
                    <thead className="sticky top-0 z-10 border-b border-[#1E2430] bg-[#0F131A] text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C] select-none">
                      <tr>
                        <th className="px-3.5 py-2">Schema</th>
                        <th className="px-3 py-2">Server</th>
                        <th className="px-3 py-2">Container</th>
                        <th className="px-3 py-2">Stored Size</th>
                        <th className="px-3 py-2">Time</th>
                        <th className="px-3 py-2">Integrity</th>
                        <th className="px-3.5 py-2 text-right">Actions</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[#151A23]">
                      {filteredHistory.length === 0 ? (
                        <tr>
                          <td colSpan={7} className="px-4 py-14 text-center text-[#5C6678]">
                            No backup archives found. Click <strong>+ Backup</strong> in the toolbar to create your first snapshot.
                          </td>
                        </tr>
                      ) : (
                        filteredHistory.map((rec) => {
                          const selected = selectedRecord?.id === rec.id;
                          const savedPct =
                            rec.uncompressed_size_bytes > 0 &&
                            rec.file_size_bytes > 0 &&
                            rec.file_size_bytes < rec.uncompressed_size_bytes
                              ? Math.round((1 - rec.file_size_bytes / rec.uncompressed_size_bytes) * 100)
                              : null;

                          return (
                            <tr
                              key={rec.id}
                              onClick={() => setSelectedRecord(rec)}
                              className={`group h-[38px] cursor-pointer transition-colors ${
                                selected ? 'bg-[#172030]' : 'hover:bg-[#121721]'
                              }`}
                            >
                              <td className="px-3.5 py-1.5 font-mono text-[11.5px] font-medium text-[#E5E9F0]">
                                {rec.databases?.join(', ') || '—'}
                              </td>
                              <td className="px-3 py-1.5 text-[#8B95A7]">{rec.connection_name}</td>
                              <td className="px-3 py-1.5">
                                <span className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#11151C] px-1.5 py-0.5 font-mono text-[10.5px] text-[#CBD5E1]">
                                  {rec.format}
                                  {rec.encrypted && <Lock className="h-2.5 w-2.5 text-amber-400" />}
                                </span>
                              </td>
                              <td className="px-3 py-1.5 tabular-nums text-[#CBD5E1]">
                                <span>{formatBytes(rec.file_size_bytes)}</span>
                                {savedPct !== null && (
                                  <span className="ml-1.5 text-[10.5px] text-emerald-400">
                                    -{savedPct}%
                                  </span>
                                )}
                              </td>
                              <td className="px-3 py-1.5 tabular-nums text-[11px] text-[#6E788C]">
                                {rec.duration_ms > 0 ? `${(rec.duration_ms / 1000).toFixed(1)}s` : '<0.1s'}
                              </td>
                              <td className="px-3 py-1.5">{renderIntegrityBadge(rec)}</td>
                              <td
                                className="px-3.5 py-1.5 text-right select-none"
                                onClick={(e) => e.stopPropagation()}
                              >
                                <div className="inline-flex items-center gap-1 opacity-75 group-hover:opacity-100">
                                  <button
                                    disabled={rec.status !== 'success'}
                                    onClick={() => openVerifyDrawer(rec.file_path)}
                                    title="Verify archive"
                                    className="rounded border border-[#252E3F] bg-[#141923] px-1.5 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-emerald-500/50 hover:text-emerald-300 disabled:opacity-30"
                                  >
                                    Verify
                                  </button>
                                  <button
                                    disabled={rec.status !== 'success'}
                                    onClick={() => openRestoreDrawer(rec.file_path)}
                                    title="Restore archive"
                                    className="rounded border border-[#252E3F] bg-[#141923] px-1.5 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-sky-500/50 hover:text-sky-300 disabled:opacity-30"
                                  >
                                    Restore
                                  </button>
                                </div>
                              </td>
                            </tr>
                          );
                        })
                      )}
                    </tbody>
                  </table>
                </div>
              </div>

              {/* Docked Right Inspector */}
              <ArchiveInspectorPane
                record={selectedRecord}
                onClose={() => setSelectedRecord(null)}
                onVerifyRecord={(rec) => openVerifyDrawer(rec.file_path)}
                onRestoreRecord={(rec) => openRestoreDrawer(rec.file_path)}
                formatBytes={formatBytes}
              />
            </>
          )}

          {view === 'browser' && (
            <TableBrowserView
              activeConn={activeConn}
              databases={dbCache[activeConn] || []}
              tablesByDB={tableCache[activeConn] || {}}
              onEnsureTablesLoaded={loadTablesForDB}
              externalTableTrigger={browserTrigger}
              onOpenInSqlConsole={(dbName, tblName) => {
                setView('sql');
                setSqlTrigger({
                  seq: Date.now(),
                  database: dbName,
                  tableName: tblName,
                  sql: `SELECT * FROM \`${tblName}\` LIMIT 100;\n`,
                  autoRun: true,
                });
              }}
              onNotify={notify}
            />
          )}

          {view === 'sql' && (
            <SqlConsoleView
              activeConn={activeConn}
              databases={dbCache[activeConn] || []}
              tablesByDB={tableCache[activeConn] || {}}
              onEnsureTablesLoaded={loadTablesForDB}
              externalQueryTrigger={sqlTrigger}
              modKey={modKey}
            />
          )}

          {view === 'schedules' && (
            <div className="flex-1 overflow-hidden">
              <SchedulesView
                connections={connections}
                defaultDir={defaultDir}
                onNotify={notify}
                onRefreshGlobal={refreshAll}
              />
            </div>
          )}

          {view === 'servers' && (
            <div className="flex flex-1 flex-col overflow-hidden">
              <div className="flex h-10 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-4 select-none">
                <div className="flex items-center gap-2">
                  <span className="font-semibold text-[#F1F5F9]">Saved MySQL Servers</span>
                  <span className="text-[11px] text-[#6E788C]">
                    Credentials encrypted in native OS keyring
                  </span>
                </div>
                <button
                  onClick={() => {
                    setCompatResult(null);
                    setDrawer('add-server');
                  }}
                  className="inline-flex items-center gap-1.5 rounded bg-emerald-500 px-2.5 py-1 text-[11.5px] font-semibold text-[#06130D] hover:bg-emerald-400"
                >
                  <Plus className="h-3.5 w-3.5" /> Add Server
                </button>
              </div>

              <div className="flex-1 overflow-auto">
                <table className="w-full border-collapse text-left text-[12px]">
                  <thead className="border-b border-[#1E2430] bg-[#0F131A] text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C] select-none">
                    <tr>
                      <th className="px-4 py-2">Profile</th>
                      <th className="px-4 py-2">Endpoint</th>
                      <th className="px-4 py-2">User</th>
                      <th className="px-4 py-2">TLS</th>
                      <th className="px-4 py-2">Detected Engine</th>
                      <th className="px-4 py-2 text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[#151A23]">
                    {connections.map((c) => (
                      <tr key={c.id} className="h-[38px] hover:bg-[#121721]">
                        <td className="px-4 py-1.5 font-medium text-[#F1F5F9]">{c.name}</td>
                        <td className="px-4 py-1.5 font-mono text-[11px] text-[#CBD5E1]">
                          {c.host}:{c.port}
                        </td>
                        <td className="px-4 py-1.5 font-mono text-[11px] text-[#8B95A7]">{c.username}</td>
                        <td className="px-4 py-1.5 font-mono text-[11px] text-[#8B95A7]">{c.tls_mode}</td>
                        <td className="px-4 py-1.5 font-mono text-[11px] text-emerald-300">
                          {c.last_mysql_version || '—'}
                        </td>
                        <td className="px-4 py-1.5 text-right select-none">
                          <div className="inline-flex items-center gap-1.5">
                            <button
                              onClick={async () => {
                                try {
                                  const rep = await vaultAPI.testConnection(c.name);
                                  notify('ok', `${c.name}: connected (${rep.raw_version})`);
                                  await refreshAll();
                                } catch (err: any) {
                                  notify('err', String(err));
                                }
                              }}
                              className="rounded border border-[#252E3F] bg-[#141923] px-2 py-0.5 text-[11px] text-[#CBD5E1] hover:border-emerald-500/50 hover:text-emerald-300"
                            >
                              Test
                            </button>
                            <button
                              onClick={async () => {
                                await vaultAPI.removeConnection(c.name);
                                notify('ok', `Removed server "${c.name}".`);
                                await refreshAll();
                              }}
                              className="rounded border border-rose-500/25 bg-rose-500/10 p-1 text-rose-300 hover:bg-rose-500/20"
                            >
                              <Trash2 className="h-3 w-3" />
                            </button>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </main>
      </div>

      {/* ZONE 4: NATIVE BOTTOM STATUS BAR (24px) */}
      <footer className="wb-chrome flex h-6 shrink-0 items-center justify-between border-t px-3 text-[11px] text-[#6E788C] select-none">
        <div className="flex items-center gap-3">
          <span className="flex items-center gap-1.5">
            <span
              className={`h-1.5 w-1.5 rounded-full ${
                activeServerObj ? 'bg-emerald-400' : 'bg-[#4B5568]'
              }`}
            />
            {activeServerObj ? (
              <span>
                <strong className="font-medium text-[#B8C0CE]">{activeServerObj.name}</strong> ·{' '}
                {activeServerObj.last_mysql_version || 'MySQL'} · TLS:{' '}
                <span className="font-mono">{activeServerObj.tls_mode}</span>
              </span>
            ) : (
              'Disconnected'
            )}
          </span>
          <span className="text-[#222937]">|</span>
          <span className="inline-flex items-center gap-1">
            <KeyRound className="h-3 w-3 text-emerald-400/80" /> OS Keyring Active
          </span>
        </div>

        <div className="flex items-center gap-3 font-mono text-[10.5px]">
          <span>{modKey}1 Vault</span>
          <span>{modKey}2 Browser</span>
          <span>{modKey}3 SQL</span>
          <span>{modKey}4 Schedules</span>
          <span>{modKey}5 Servers</span>
        </div>
      </footer>

      {/* SLIDE-OVER OPERATION DRAWERS */}
      {drawer && (
        <div
          className="fixed inset-0 z-50 flex justify-end bg-black/55 backdrop-blur-[1px]"
          onClick={() => setDrawer(null)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="wb-panel flex h-full w-[450px] flex-col border-l shadow-2xl"
          >
            {/* BACKUP DRAWER */}
            {drawer === 'backup' && (
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (!activeConn || bkDBs.length === 0 || noBackupTablesSelected) return;
                  try {
                    const filteredTables =
                      bkDBs.length === 1 ? bkTables.filter((t) => t !== '__none__') : [];
                    const validMaskRules = bkMaskRules
                      .filter((r) => r.column.trim() !== '')
                      .map((r) => ({
                        ...r,
                        table: r.table.trim() || '*',
                        column: r.column.trim(),
                      }));

                    const id = await vaultAPI.startBackup(activeConn, {
                      databases: bkDBs,
                      include_tables: filteredTables.length > 0 ? filteredTables : undefined,
                      mask_rules: validMaskRules.length > 0 ? validMaskRules : undefined,
                      format: bkFormat,
                      output_dir: bkDir || defaultDir,
                      file_name: bkName.trim() || undefined,
                      Passphrase: bkFormat === 'mvault' && bkEncrypt ? bkPass : undefined,
                    });
                    setActiveJobID(id);
                    setDrawer(null);
                  } catch (err: any) {
                    notify('err', String(err));
                  }
                }}
                className="flex h-full flex-col"
              >
                <div className="flex h-10 items-center justify-between border-b border-[#1E2430] px-4 select-none">
                  <span className="font-semibold text-[#F1F5F9]">Create Database Backup</span>
                  <button type="button" onClick={() => setDrawer(null)}>
                    <X className="h-4 w-4 text-[#7A8499]" />
                  </button>
                </div>

                <div className="flex-1 space-y-3.5 overflow-y-auto p-4 text-xs">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Target Server
                    </label>
                    <input
                      disabled
                      value={activeConn}
                      className="wb-input w-full rounded px-2.5 py-1.5 opacity-75"
                    />
                  </div>

                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Select Schemas ({bkDBs.length} selected)
                    </label>
                    <div className="max-h-36 space-y-1 overflow-y-auto rounded border border-[#222937] bg-[#090C10] p-2">
                      {(dbCache[activeConn] || []).map((db) => (
                        <label
                          key={db.name}
                          className="flex cursor-pointer items-center justify-between py-0.5"
                        >
                          <span className="flex items-center gap-2">
                            <input
                              type="checkbox"
                              checked={bkDBs.includes(db.name)}
                              onChange={(e) => {
                                const nextDBs = e.target.checked
                                  ? [...bkDBs, db.name]
                                  : bkDBs.filter((x) => x !== db.name);
                                setBkDBs(nextDBs);
                                setBkTables([]);
                                setBkMaskRules([]);
                              }}
                            />
                            <span className="font-mono text-[11.5px]">{db.name}</span>
                          </span>
                          <span className="tabular-nums text-[10.5px] text-[#5C6678]">
                            {db.table_count} tables · {formatBytes(db.estimated_bytes)}
                          </span>
                        </label>
                      ))}
                    </div>
                  </div>

                  {bkDBs.length === 1 &&
                    (loadingTables[`${activeConn}:${bkDBs[0]}`] &&
                    !tableCache[activeConn]?.[bkDBs[0]] ? (
                      <div className="rounded border border-[#222937] bg-[#0B0E14] px-2.5 py-2 text-[11px] text-[#5C6678]">
                        Loading tables in {bkDBs[0]}...
                      </div>
                    ) : (
                      <TableSelectorBox
                        label="Tables to Back Up"
                        availableTables={singleBackupDBTables}
                        selectedTables={bkTables}
                        onChange={setBkTables}
                      />
                    ))}

                  {bkDBs.length > 0 && (
                    <MaskingRulesEditor
                      rules={bkMaskRules}
                      onChange={setBkMaskRules}
                      availableTables={singleBackupDBTables}
                      columnsByTable={
                        singleBackupDB ? columnCache[activeConn]?.[singleBackupDB] || {} : {}
                      }
                      onEnsureColumnsLoaded={(tbl) => {
                        if (singleBackupDB) {
                          ensureColumnsLoaded(activeConn, singleBackupDB, tbl);
                        }
                      }}
                      onAutoDetectPII={handleAutoDetectPII}
                      autoDetecting={bkDetectingPII}
                    />
                  )}

                  <div className="grid grid-cols-2 gap-2.5">
                    <div>
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                        Container Format
                      </label>
                      <select
                        value={bkFormat}
                        onChange={(e) => setBkFormat(e.target.value as BackupFormat)}
                        className="wb-input w-full rounded px-2.5 py-1.5"
                      >
                        <option value="mvault">.mvault (Zstd + Integrity)</option>
                        <option value="sql.gz">.sql.gz (Gzip SQL)</option>
                        <option value="sql">.sql (Plain SQL)</option>
                      </select>
                    </div>
                    <div>
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                        Custom Filename
                      </label>
                      <input
                        placeholder="Auto-timestamped"
                        value={bkName}
                        onChange={(e) => setBkName(e.target.value)}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono text-[11px]"
                      />
                    </div>
                  </div>

                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Destination Directory
                    </label>
                    <div className="flex gap-1.5">
                      <input
                        value={bkDir}
                        onChange={(e) => setBkDir(e.target.value)}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono text-[11px]"
                      />
                      <button
                        type="button"
                        onClick={async () => {
                          const d = await vaultAPI.selectBackupDirectory();
                          if (d) setBkDir(d);
                        }}
                        className="rounded border border-[#222937] bg-[#161B24] px-2.5 hover:bg-[#1E2430]"
                      >
                        <FolderOpen className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>

                  {bkFormat === 'mvault' && (
                    <div className="space-y-2 rounded border border-[#1E2430] bg-[#090C10] p-3">
                      <label className="flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={bkEncrypt}
                          onChange={(e) => setBkEncrypt(e.target.checked)}
                        />
                        <span>Encrypt with Argon2id + AES-256-GCM</span>
                      </label>
                      {bkEncrypt && (
                        <input
                          required
                          type="password"
                          placeholder="Archive encryption passphrase"
                          value={bkPass}
                          onChange={(e) => setBkPass(e.target.value)}
                          className="wb-input w-full rounded px-2.5 py-1.5"
                        />
                      )}
                    </div>
                  )}
                </div>

                <div className="border-t border-[#1E2430] p-3.5 select-none">
                  <button
                    disabled={bkDBs.length === 0 || noBackupTablesSelected}
                    type="submit"
                    className="flex w-full items-center justify-center gap-1.5 rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
                  >
                    <Download className="h-3.5 w-3.5" /> Start Consistent Snapshot
                  </button>
                </div>
              </form>
            )}

            {/* RESTORE DRAWER */}
            {drawer === 'restore' && (
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (!activeConn || !rsFile || noRestoreTablesSelected) return;
                  try {
                    const filteredTables = rsTables.filter((t) => t !== '__none__');
                    const id = await vaultAPI.startRestore(activeConn, {
                      file_path: rsFile,
                      target_db: rsTargetDB.trim() || undefined,
                      include_tables: filteredTables.length > 0 ? filteredTables : undefined,
                      force_overwrite: rsForce,
                      Passphrase: rsPass || undefined,
                    });
                    setActiveJobID(id);
                    setDrawer(null);
                  } catch (err: any) {
                    notify('err', String(err));
                  }
                }}
                className="flex h-full flex-col"
              >
                <div className="flex h-10 items-center justify-between border-b border-[#1E2430] px-4 select-none">
                  <span className="font-semibold text-[#F1F5F9]">Restore Backup Archive</span>
                  <button type="button" onClick={() => setDrawer(null)}>
                    <X className="h-4 w-4 text-[#7A8499]" />
                  </button>
                </div>

                <div className="flex-1 space-y-3.5 overflow-y-auto p-4 text-xs">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Backup File (.mvault, .sql.gz, .sql)
                    </label>
                    <div className="flex gap-1.5">
                      <input
                        required
                        value={rsFile}
                        onChange={(e) => setRsFile(e.target.value)}
                        onBlur={() => {
                          if (rsFile.trim() && rsPreflight?.file_path !== rsFile.trim()) {
                            runRestorePreflight(rsFile);
                          }
                        }}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono text-[11px]"
                      />
                      <button
                        type="button"
                        onClick={async () => {
                          const f = await vaultAPI.selectBackupFile();
                          if (f) {
                            setRsFile(f);
                            await runRestorePreflight(f);
                          }
                        }}
                        className="rounded border border-[#222937] bg-[#161B24] px-2.5 hover:bg-[#1E2430]"
                      >
                        <FolderOpen className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>

                  {rsPreflight && (
                    <div className="rounded border border-[#1E2430] bg-[#090C10] p-2.5 text-[11px]">
                      <div className="flex justify-between">
                        <span className="text-[#7A8499]">Detected Schemas</span>
                        <span className="font-mono text-sky-300">
                          {rsPreflight.detected_databases?.join(', ') || '—'}
                        </span>
                      </div>
                      {rsPreflight.requires_force && (
                        <p className="mt-1.5 text-amber-300">
                          Target schema already exists. Enable overwrite or remap to a new database name.
                        </p>
                      )}
                    </div>
                  )}

                  {rsPreflight?.detected_tables && rsPreflight.detected_tables.length > 0 && (
                    <TableSelectorBox
                      label="Tables to Restore"
                      availableTables={rsPreflight.detected_tables}
                      selectedTables={rsTables}
                      onChange={setRsTables}
                    />
                  )}

                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Remap to New Target Schema (Optional)
                    </label>
                    <input
                      placeholder="e.g. defaultdb_staging"
                      value={rsTargetDB}
                      onChange={(e) => setRsTargetDB(e.target.value)}
                      className="wb-input w-full rounded px-2.5 py-1.5 font-mono"
                    />
                  </div>

                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Decryption Passphrase (if encrypted)
                    </label>
                    <input
                      type="password"
                      value={rsPass}
                      onChange={(e) => setRsPass(e.target.value)}
                      className="wb-input w-full rounded px-2.5 py-1.5"
                    />
                  </div>

                  <label className="flex items-center gap-2 text-[#CBD5E1]">
                    <input
                      type="checkbox"
                      checked={rsForce}
                      onChange={(e) => setRsForce(e.target.checked)}
                    />
                    <span>Allow overwriting existing database (`--force`)</span>
                  </label>
                </div>

                <div className="border-t border-[#1E2430] p-3.5 select-none">
                  <button
                    disabled={!rsFile || noRestoreTablesSelected}
                    type="submit"
                    className="w-full rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
                  >
                    Execute Streaming Restore
                  </button>
                </div>
              </form>
            )}

            {/* VERIFY DRAWER */}
            {drawer === 'verify' && (
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (!vfFile) return;
                  setVfRunning(true);
                  setVfReport(null);
                  try {
                    const rep = await vaultAPI.verifyBackup(activeConn, {
                      file_path: vfFile,
                      Passphrase: vfPass || undefined,
                      test_restore: vfTestRestore,
                    });
                    setVfReport(rep);
                    await refreshAll();
                  } catch (err: any) {
                    notify('err', String(err));
                  } finally {
                    setVfRunning(false);
                  }
                }}
                className="flex h-full flex-col"
              >
                <div className="flex h-10 items-center justify-between border-b border-[#1E2430] px-4 select-none">
                  <span className="font-semibold text-[#F1F5F9]">Verify Archive Integrity</span>
                  <button type="button" onClick={() => setDrawer(null)}>
                    <X className="h-4 w-4 text-[#7A8499]" />
                  </button>
                </div>

                <div className="flex-1 space-y-3.5 overflow-y-auto p-4 text-xs">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Archive Path
                    </label>
                    <div className="flex gap-1.5">
                      <input
                        required
                        value={vfFile}
                        onChange={(e) => setVfFile(e.target.value)}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono text-[11px]"
                      />
                      <button
                        type="button"
                        onClick={async () => {
                          const f = await vaultAPI.selectBackupFile();
                          if (f) setVfFile(f);
                        }}
                        className="rounded border border-[#222937] bg-[#161B24] px-2.5 hover:bg-[#1E2430]"
                      >
                        <FolderOpen className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>

                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Decryption Passphrase (if encrypted)
                    </label>
                    <input
                      type="password"
                      value={vfPass}
                      onChange={(e) => setVfPass(e.target.value)}
                      className="wb-input w-full rounded px-2.5 py-1.5"
                    />
                  </div>

                  <label className="flex items-start gap-2 rounded border border-[#1E2430] bg-[#090C10] p-2.5">
                    <input
                      type="checkbox"
                      checked={vfTestRestore}
                      onChange={(e) => setVfTestRestore(e.target.checked)}
                      className="mt-0.5"
                    />
                    <span>
                      <strong className="block text-[#E5E9F0]">
                        Tier-2 Live Sandbox Restore (`--test-restore`)
                      </strong>
                      <span className="text-[11px] text-[#7A8499]">
                        Restores into a temporary schema on <strong>{activeConn}</strong> and drops it automatically.
                      </span>
                    </span>
                  </label>

                  {vfReport && (
                    <div className="space-y-1.5 rounded border border-emerald-500/30 bg-emerald-500/10 p-3 text-[11.5px] text-emerald-200">
                      <div className="font-semibold">
                        Verification PASSED ({vfReport.tier})
                      </div>
                      <div>Raw SQL Size: {formatBytes(vfReport.uncompressed_bytes)}</div>
                      {vfReport.restored_tables !== undefined && (
                        <div>Sandbox Tables Restored: {vfReport.restored_tables}</div>
                      )}
                      <div className="break-all font-mono text-[10px] opacity-85">
                        SHA256: {vfReport.uncompressed_sha256}
                      </div>
                    </div>
                  )}
                </div>

                <div className="border-t border-[#1E2430] p-3.5 select-none">
                  <button
                    disabled={vfRunning || !vfFile}
                    type="submit"
                    className="w-full rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
                  >
                    {vfRunning ? 'Verifying...' : 'Run Verification'}
                  </button>
                </div>
              </form>
            )}

            {/* ADD SERVER DRAWER */}
            {drawer === 'add-server' && (
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  setSrvSaving(true);
                  try {
                    const rep = await vaultAPI.addConnection(
                      {
                        name: srvName.trim(),
                        host: srvHost.trim(),
                        port: Number(srvPort),
                        username: srvUser.trim(),
                        tls_mode: srvTLS,
                        default_db: srvDefaultDB.trim() || undefined,
                      },
                      srvPass,
                      false
                    );
                    setCompatResult(rep);
                    notify('ok', `Connected & saved "${srvName.trim()}" (${rep.raw_version})`);
                    setSrvName('');
                    setSrvPass('');
                    await refreshAll();
                  } catch (err: any) {
                    notify('err', String(err));
                  } finally {
                    setSrvSaving(false);
                  }
                }}
                className="flex h-full flex-col"
              >
                <div className="flex h-10 items-center justify-between border-b border-[#1E2430] px-4 select-none">
                  <span className="font-semibold text-[#F1F5F9]">Add MySQL Server</span>
                  <button type="button" onClick={() => setDrawer(null)}>
                    <X className="h-4 w-4 text-[#7A8499]" />
                  </button>
                </div>

                <div className="flex-1 space-y-3 overflow-y-auto p-4 text-xs">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                      Profile Name
                    </label>
                    <input
                      required
                      placeholder="prod-primary"
                      value={srvName}
                      onChange={(e) => setSrvName(e.target.value)}
                      className="wb-input w-full rounded px-2.5 py-1.5"
                    />
                  </div>

                  <div className="grid grid-cols-3 gap-2">
                    <div className="col-span-2">
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Host</label>
                      <input
                        required
                        value={srvHost}
                        onChange={(e) => setSrvHost(e.target.value)}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono"
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Port</label>
                      <input
                        type="number"
                        required
                        value={srvPort}
                        onChange={(e) => setSrvPort(Number(e.target.value))}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono tabular-nums"
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Username</label>
                      <input
                        required
                        value={srvUser}
                        onChange={(e) => setSrvUser(e.target.value)}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono"
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Password</label>
                      <input
                        type="password"
                        value={srvPass}
                        onChange={(e) => setSrvPass(e.target.value)}
                        className="wb-input w-full rounded px-2.5 py-1.5"
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">TLS Mode</label>
                      <select
                        value={srvTLS}
                        onChange={(e) => setSrvTLS(e.target.value as TLSMode)}
                        className="wb-input w-full rounded px-2.5 py-1.5"
                      >
                        <option value="false">Disabled (false)</option>
                        <option value="true">Verify CA (true)</option>
                        <option value="skip-verify">Skip Verify</option>
                      </select>
                    </div>
                    <div>
                      <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                        Default Schema
                      </label>
                      <input
                        placeholder="Optional"
                        value={srvDefaultDB}
                        onChange={(e) => setSrvDefaultDB(e.target.value)}
                        className="wb-input w-full rounded px-2.5 py-1.5 font-mono"
                      />
                    </div>
                  </div>

                  {compatResult && (
                    <div className="rounded border border-emerald-500/30 bg-emerald-500/10 p-2.5 text-[11px] text-emerald-200">
                      Verified MySQL {compatResult.raw_version} · Charset {compatResult.server_charset}
                    </div>
                  )}
                </div>

                <div className="border-t border-[#1E2430] p-3.5 select-none">
                  <button
                    disabled={srvSaving}
                    type="submit"
                    className="w-full rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
                  >
                    {srvSaving ? 'Testing & Saving...' : 'Test & Save to OS Keyring'}
                  </button>
                </div>
              </form>
            )}
          </div>
        </div>
      )}
    </div>
  );
}