import React, { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  FolderOpen,
  HardDriveDownload,
  History,
  Lock,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  ShieldCheck,
  Trash2,
  XCircle,
} from 'lucide-react';
import { vaultAPI } from './api/vault';
import { BrandMark } from './components/BrandMark';
import { HistoryInspector } from './components/HistoryInspector';
import { SchedulesView } from './components/SchedulesView';
import type {
  BackupFormat,
  BackupRecord,
  Connection,
  DatabaseInfo,
  JobCompletionEvent,
  JobProgressPayload,
  RestorePreflightReport,
  TLSMode,
  VerifyReport,
} from './types';

type Tab = 'dashboard' | 'connections' | 'backup' | 'restore' | 'verify' | 'schedules';

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  return `${(bytes / Math.pow(1024, i)).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export default function App() {
  const [tab, setTab] = useState<Tab>('dashboard');
  const [connections, setConnections] = useState<Connection[]>([]);
  const [history, setHistory] = useState<BackupRecord[]>([]);
  const [defaultDir, setDefaultDir] = useState<string>('');
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);
  const [activeProgress, setActiveProgress] = useState<JobProgressPayload | null>(null);

  // History filter & inspector drawer
  const [historyQuery, setHistoryQuery] = useState('');
  const [inspectedRecord, setInspectedRecord] = useState<BackupRecord | null>(null);

  // Add Connection Drawer
  const [connDrawerOpen, setConnDrawerOpen] = useState(false);
  const [connForm, setConnForm] = useState({
    name: '',
    host: '127.0.0.1',
    port: 3306,
    username: 'root',
    password: '',
    tls_mode: 'false' as TLSMode,
    default_db: '',
  });
  const [busyConn, setBusyConn] = useState(false);

  // Backup builder state
  const [selectedConn, setSelectedConn] = useState('');
  const [databases, setDatabases] = useState<DatabaseInfo[]>([]);
  const [dbFilter, setDbFilter] = useState('');
  const [selectedDBs, setSelectedDBs] = useState<string[]>([]);
  const [format, setFormat] = useState<BackupFormat>('mvault');
  const [outputDir, setOutputDir] = useState('');
  const [customFileName, setCustomFileName] = useState('');
  const [encrypt, setEncrypt] = useState(false);
  const [passphrase, setPassphrase] = useState('');

  // Restore state
  const [restoreFile, setRestoreFile] = useState('');
  const [restoreConn, setRestoreConn] = useState('');
  const [restoreTargetDB, setRestoreTargetDB] = useState('');
  const [restorePass, setRestorePass] = useState('');
  const [restoreForce, setRestoreForce] = useState(false);
  const [preflight, setPreflight] = useState<RestorePreflightReport | null>(null);

  // Verify state
  const [verifyFile, setVerifyFile] = useState('');
  const [verifyPass, setVerifyPass] = useState('');
  const [verifyTestRestore, setVerifyTestRestore] = useState(false);
  const [verifyConn, setVerifyConn] = useState('');
  const [verifyResult, setVerifyResult] = useState<VerifyReport | null>(null);

  const notify = (type: 'ok' | 'err', text: string) => setBanner({ type, text });

  const refreshAll = async () => {
    try {
      const [conns, hist, defDir] = await Promise.all([
        vaultAPI.listConnections(),
        vaultAPI.listHistory(100),
        vaultAPI.getDefaultBackupDir(),
      ]);
      setConnections(conns || []);
      setHistory(hist || []);
      setDefaultDir(defDir);
      if (!outputDir) setOutputDir(defDir);
      if (conns?.length && !selectedConn) setSelectedConn(conns[0].name);
      if (conns?.length && !restoreConn) setRestoreConn(conns[0].name);
      if (conns?.length && !verifyConn) setVerifyConn(conns[0].name);
    } catch (e: any) {
      notify('err', String(e));
    }
  };

  useEffect(() => {
    refreshAll();
    const offProg = vaultAPI.onJobProgress((ev) => setActiveProgress(ev));
    const offDone = vaultAPI.onJobCompleted((ev: JobCompletionEvent) => {
      setActiveProgress(null);
      notify(ev.status === 'success' ? 'ok' : 'err', `${ev.kind.toUpperCase()} ${ev.status}: ${ev.message || ''}`);
      refreshAll();
    });
    return () => {
      offProg();
      offDone();
    };
  }, []);

  // Keyboard shortcuts Alt+1..6
  useEffect(() => {
    const order: Tab[] = ['dashboard', 'connections', 'backup', 'restore', 'verify', 'schedules'];
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey && e.key >= '1' && e.key <= '6') {
        e.preventDefault();
        setTab(order[Number(e.key) - 1]);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  useEffect(() => {
    if (!selectedConn) return;
    vaultAPI
      .listDatabases(selectedConn)
      .then((list) => {
        setDatabases(list || []);
        setSelectedDBs([]);
      })
      .catch((e) => notify('err', String(e)));
  }, [selectedConn]);

  const handleAddConnection = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusyConn(true);
    setBanner(null);
    try {
      const report = await vaultAPI.addConnection(
        {
          name: connForm.name.trim(),
          host: connForm.host.trim(),
          port: Number(connForm.port),
          username: connForm.username.trim(),
          tls_mode: connForm.tls_mode,
          default_db: connForm.default_db.trim(),
        },
        connForm.password,
        false
      );
      notify('ok', `Connected to ${connForm.name} (MySQL ${report.raw_version}). Password stored in OS keyring.`);
      setConnForm({ ...connForm, name: '', password: '' });
      setConnDrawerOpen(false);
      await refreshAll();
    } catch (err: any) {
      notify('err', String(err));
    } finally {
      setBusyConn(false);
    }
  };

  const handleStartBackup = async () => {
    if (!selectedConn || selectedDBs.length === 0) return;
    setBanner(null);
    try {
      await vaultAPI.startBackup(selectedConn, {
        databases: selectedDBs,
        format,
        output_dir: outputDir || defaultDir,
        file_name: customFileName.trim() || undefined,
        Passphrase: format === 'mvault' && encrypt ? passphrase : '',
      });
    } catch (err: any) {
      notify('err', String(err));
    }
  };

  const loadRestoreFile = async (file: string, targetConnName = restoreConn) => {
    setRestoreFile(file);
    setPreflight(null);
    try {
      const report = await vaultAPI.preflightRestore(targetConnName, {
        file_path: file,
        target_db: restoreTargetDB,
        force_overwrite: restoreForce,
      });
      setPreflight(report);
    } catch (err: any) {
      notify('err', String(err));
    }
  };

  const handlePickRestoreFile = async () => {
    const file = await vaultAPI.selectBackupFile();
    if (file) await loadRestoreFile(file);
  };

  const handleStartRestore = async () => {
    if (!restoreFile || !restoreConn) return;
    setBanner(null);
    try {
      await vaultAPI.startRestore(restoreConn, {
        file_path: restoreFile,
        target_db: restoreTargetDB.trim(),
        force_overwrite: restoreForce,
        Passphrase: restorePass,
      });
    } catch (err: any) {
      notify('err', String(err));
    }
  };

  const handleVerify = async () => {
    if (!verifyFile) return;
    setBanner(null);
    setVerifyResult(null);
    try {
      const res = await vaultAPI.verifyBackup(verifyTestRestore ? verifyConn : '', {
        file_path: verifyFile,
        Passphrase: verifyPass,
        test_restore: verifyTestRestore,
      });
      setVerifyResult(res);
      await refreshAll();
    } catch (err: any) {
      notify('err', String(err));
    }
  };

  const filteredHistory = useMemo(() => {
    const q = historyQuery.trim().toLowerCase();
    if (!q) return history;
    return history.filter(
      (r) =>
        r.connection_name.toLowerCase().includes(q) ||
        r.format.toLowerCase().includes(q) ||
        r.databases?.some((d) => d.toLowerCase().includes(q))
    );
  }, [history, historyQuery]);

  const filteredDBs = useMemo(() => {
    const q = dbFilter.trim().toLowerCase();
    if (!q) return databases;
    return databases.filter((d) => d.name.toLowerCase().includes(q));
  }, [databases, dbFilter]);

  const selectedEstimatedBytes = useMemo(
    () =>
      databases
        .filter((d) => selectedDBs.includes(d.name))
        .reduce((sum, d) => sum + (d.estimated_bytes || 0), 0),
    [databases, selectedDBs]
  );

  const successBackups = history.filter((h) => h.status === 'success');
  const totalArchivedBytes = successBackups.reduce((acc, r) => acc + (r.file_size_bytes || 0), 0);
  const activeConnObj = connections.find((c) => c.name === selectedConn);

  const navItems: { id: Tab; label: string; shortcut: string; icon: React.ComponentType<{ className?: string }> }[] = [
    { id: 'dashboard', label: 'Overview & History', shortcut: '1', icon: History },
    { id: 'connections', label: 'Connections', shortcut: '2', icon: Server },
    { id: 'backup', label: 'Create Backup', shortcut: '3', icon: HardDriveDownload },
    { id: 'restore', label: 'Restore', shortcut: '4', icon: RotateCcw },
    { id: 'verify', label: 'Verify Integrity', shortcut: '5', icon: ShieldCheck },
    { id: 'schedules', label: 'Schedules', shortcut: '6', icon: Clock },
  ];

  return (
    <div className="flex h-screen flex-col overflow-hidden bg-[#0B0C0E] text-[#E6E8EC]">
      <div className="flex min-h-0 flex-1">
        {/* Left Navigation Rail */}
        <aside className="flex w-[224px] shrink-0 flex-col border-r border-[#222630] bg-[#101216] select-none">
          <div className="flex items-center justify-between border-b border-[#222630] px-4 py-3.5">
            <div className="flex items-center gap-2.5">
              <BrandMark />
              <div>
                <div className="flex items-center gap-1.5">
                  <span className="text-[13px] font-semibold tracking-tight text-[#F3F4F6]">MySQLVault</span>
                  <span className="rounded border border-[#262B36] bg-[#161920] px-1.5 py-0.2 font-mono text-[10px] text-[#8A93A5]">
                    v1.0
                  </span>
                </div>
                <p className="text-[11px] text-[#6E7685]">Backup & Recovery</p>
              </div>
            </div>
          </div>

          <nav className="flex-1 space-y-0.5 p-2.5">
            {navItems.map(({ id, label, shortcut, icon: Icon }) => {
              const active = tab === id;
              return (
                <button
                  key={id}
                  onClick={() => setTab(id)}
                  className={`flex w-full items-center justify-between rounded-md px-2.5 py-2 text-xs font-medium transition ${
                    active
                      ? 'bg-[#191D26] text-[#F3F4F6] shadow-[inset_0_1px_0_0_rgba(255,255,255,0.05)]'
                      : 'text-[#8A93A5] hover:bg-[#151820] hover:text-[#D4D8E1]'
                  }`}
                >
                  <span className="flex items-center gap-2.5">
                    <Icon className={`h-3.5 w-3.5 ${active ? 'text-emerald-400' : 'text-[#6E7685]'}`} />
                    {label}
                  </span>
                  <span className="font-mono text-[10px] text-[#535B6B]">⌥{shortcut}</span>
                </button>
              );
            })}
          </nav>

          {/* Active Server Context Footer */}
          <div className="border-t border-[#222630] p-3">
            <div className="rounded-md border border-[#222630] bg-[#14171D] p-2.5">
              <div className="flex items-center justify-between text-[10px] font-medium uppercase tracking-wider text-[#6E7685]">
                <span>Active Target</span>
                <span className="inline-flex items-center gap-1 text-emerald-400">
                  <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
                  {connections.length} saved
                </span>
              </div>
              {connections.length > 0 ? (
                <select
                  value={selectedConn}
                  onChange={(e) => {
                    setSelectedConn(e.target.value);
                    setRestoreConn(e.target.value);
                    setVerifyConn(e.target.value);
                  }}
                  className="mt-1.5 w-full rounded border border-[#262A34] bg-[#0B0C0E] px-2 py-1 text-xs font-medium text-[#E6E8EC] focus:outline-none"
                >
                  {connections.map((c) => (
                    <option key={c.id} value={c.name}>
                      {c.name}
                    </option>
                  ))}
                </select>
              ) : (
                <button
                  onClick={() => {
                    setTab('connections');
                    setConnDrawerOpen(true);
                  }}
                  className="mt-1.5 w-full rounded border border-dashed border-[#2E3442] py-1 text-[11px] text-[#9AA3B5] hover:border-emerald-500/50 hover:text-white"
                >
                  + Add MySQL Server
                </button>
              )}
              {activeConnObj && (
                <p className="mt-1.5 truncate font-mono text-[10px] text-[#6E7685]">
                  {activeConnObj.host}:{activeConnObj.port}
                </p>
              )}
            </div>
          </div>
        </aside>

        {/* Main Workspace */}
        <div className="flex min-w-0 flex-1 flex-col">
          {/* Top Utility Toolbar */}
          <header className="flex h-12 shrink-0 items-center justify-between border-b border-[#222630] bg-[#101216] px-6 select-none">
            <div className="flex items-center gap-2 text-xs text-[#7A8291]">
              <span>MySQLVault</span>
              <span>/</span>
              <span className="font-medium text-[#E6E8EC]">
                {navItems.find((n) => n.id === tab)?.label}
              </span>
            </div>

            <div className="flex items-center gap-2">
              <button
                onClick={() => setTab('backup')}
                className="inline-flex items-center gap-1.5 rounded-md bg-emerald-500 px-2.5 py-1.5 text-xs font-semibold text-[#07130E] hover:bg-emerald-400"
              >
                <HardDriveDownload className="h-3.5 w-3.5" /> New Backup
              </button>
              <button
                onClick={refreshAll}
                title="Refresh state"
                className="inline-flex items-center gap-1.5 rounded-md border border-[#262B36] bg-[#161920] px-2.5 py-1.5 text-xs text-[#B6BDCB] hover:border-[#343B4A] hover:text-white"
              >
                <RefreshCw className="h-3.5 w-3.5" />
              </button>
            </div>
          </header>

          {/* Scrollable Content Canvas */}
          <main className="flex-1 overflow-y-auto p-6">
            {banner && (
              <div
                className={`mb-5 flex items-center justify-between rounded-md border px-3.5 py-2.5 text-xs ${
                  banner.type === 'ok'
                    ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-200'
                    : 'border-rose-500/30 bg-rose-500/10 text-rose-200'
                }`}
              >
                <div className="flex items-center gap-2">
                  {banner.type === 'ok' ? (
                    <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                  ) : (
                    <XCircle className="h-3.5 w-3.5 shrink-0 text-rose-400" />
                  )}
                  <span>{banner.text}</span>
                </div>
                <button
                  onClick={() => setBanner(null)}
                  className="ml-4 text-[11px] opacity-75 hover:opacity-100 select-none"
                >
                  Dismiss
                </button>
              </div>
            )}

            {/* TAB 1: OVERVIEW & HISTORY */}
            {tab === 'dashboard' && (
              <div className="space-y-5">
                {/* Compact Telemetry Strip */}
                <div className="grid grid-cols-4 gap-3 select-none">
                  <div className="surface-panel rounded-lg px-4 py-3">
                    <p className="text-[11px] text-[#7A8291]">Configured Servers</p>
                    <p className="mt-1 text-lg font-semibold tabular-nums text-[#F3F4F6]">{connections.length}</p>
                  </div>
                  <div className="surface-panel rounded-lg px-4 py-3">
                    <p className="text-[11px] text-[#7A8291]">Completed Backups</p>
                    <p className="mt-1 text-lg font-semibold tabular-nums text-emerald-400">{successBackups.length}</p>
                  </div>
                  <div className="surface-panel rounded-lg px-4 py-3">
                    <p className="text-[11px] text-[#7A8291]">Archived Footprint</p>
                    <p className="mt-1 text-lg font-semibold tabular-nums text-[#F3F4F6]">
                      {formatBytes(totalArchivedBytes)}
                    </p>
                  </div>
                  <div className="surface-panel rounded-lg px-4 py-3">
                    <p className="text-[11px] text-[#7A8291]">Default Storage</p>
                    <p className="mt-1.5 truncate font-mono text-[11px] text-[#B6BDCB]" title={defaultDir}>
                      {defaultDir || '~/MySQLVault/backups'}
                    </p>
                  </div>
                </div>

                {/* History Toolbar */}
                <div className="flex items-center justify-between gap-3 select-none">
                  <h2 className="text-[15px] font-semibold text-[#F3F4F6]">Backup Ledger</h2>
                  <div className="relative w-64">
                    <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-[#6E7685]" />
                    <input
                      placeholder="Filter by server, schema, format..."
                      value={historyQuery}
                      onChange={(e) => setHistoryQuery(e.target.value)}
                      className="input-field w-full rounded-md py-1.5 pl-8 pr-3 text-xs"
                    />
                  </div>
                </div>

                {/* History Table */}
                <div className="surface-panel overflow-hidden rounded-lg">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b border-[#222630] bg-[#14171D] text-[11px] font-medium uppercase tracking-wider text-[#7A8291] select-none">
                      <tr>
                        <th className="px-4 py-2.5">Connection</th>
                        <th className="px-4 py-2.5">Databases</th>
                        <th className="px-4 py-2.5">Format</th>
                        <th className="px-4 py-2.5">Archive Size</th>
                        <th className="px-4 py-2.5">Duration</th>
                        <th className="px-4 py-2.5">Status</th>
                        <th className="px-4 py-2.5">Integrity</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[#1C2029]">
                      {filteredHistory.length === 0 ? (
                        <tr>
                          <td colSpan={7} className="px-4 py-10 text-center text-[#6E7685]">
                            No backup records match your filter.
                          </td>
                        </tr>
                      ) : (
                        filteredHistory.map((rec) => (
                          <tr
                            key={rec.id}
                            onClick={() => setInspectedRecord(rec)}
                            className="cursor-pointer transition hover:bg-[#161920]"
                          >
                            <td className="px-4 py-2.5 font-medium text-[#F3F4F6]">{rec.connection_name}</td>
                            <td className="px-4 py-2.5 text-[#C8CDD6]">{rec.databases?.join(', ')}</td>
                            <td className="px-4 py-2.5">
                              <span className="inline-flex items-center gap-1 rounded border border-[#282D3A] bg-[#161920] px-1.5 py-0.5 font-mono text-[11px] text-[#C8CDD6]">
                                {rec.format}
                                {rec.encrypted && <Lock className="h-2.5 w-2.5 text-amber-400" />}
                              </span>
                            </td>
                            <td className="px-4 py-2.5 tabular-nums text-[#C8CDD6]">
                              {formatBytes(rec.file_size_bytes)}
                            </td>
                            <td className="px-4 py-2.5 tabular-nums text-[#8A93A5]">
                              {rec.duration_ms > 0 ? `${(rec.duration_ms / 1000).toFixed(1)}s` : '—'}
                            </td>
                            <td className="px-4 py-2.5">
                              <span
                                className={`inline-flex rounded px-1.5 py-0.5 text-[11px] font-medium ${
                                  rec.status === 'success'
                                    ? 'bg-emerald-500/12 text-emerald-300'
                                    : 'bg-rose-500/12 text-rose-300'
                                }`}
                              >
                                {rec.status}
                              </span>
                            </td>
                            <td className="px-4 py-2.5 text-[#8A93A5]">{rec.verification_status || 'Unverified'}</td>
                          </tr>
                        ))
                      )}
                    </tbody>
                  </table>
                </div>
              </div>
            )}

            {/* TAB 2: CONNECTIONS */}
            {tab === 'connections' && (
              <div className="space-y-4">
                <div className="flex items-center justify-between select-none">
                  <div>
                    <h2 className="text-[15px] font-semibold text-[#F3F4F6]">MySQL Server Connections</h2>
                    <p className="text-xs text-[#7A8291]">
                      Credentials are stored in the native OS keyring; SQLite stores only connection metadata
                    </p>
                  </div>
                  <button
                    onClick={() => setConnDrawerOpen(true)}
                    className="inline-flex items-center gap-1.5 rounded-md bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#07130E] hover:bg-emerald-400"
                  >
                    <Plus className="h-3.5 w-3.5" /> Add Connection
                  </button>
                </div>

                <div className="surface-panel overflow-hidden rounded-lg">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b border-[#222630] bg-[#14171D] text-[11px] font-medium uppercase tracking-wider text-[#7A8291] select-none">
                      <tr>
                        <th className="px-4 py-2.5">Profile</th>
                        <th className="px-4 py-2.5">Endpoint</th>
                        <th className="px-4 py-2.5">User</th>
                        <th className="px-4 py-2.5">TLS Mode</th>
                        <th className="px-4 py-2.5">Detected Server</th>
                        <th className="px-4 py-2.5 text-right">Actions</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[#1C2029]">
                      {connections.length === 0 ? (
                        <tr>
                          <td colSpan={6} className="px-4 py-10 text-center text-[#6E7685]">
                            No connections configured yet. Click <strong>Add Connection</strong> to register a MySQL server.
                          </td>
                        </tr>
                      ) : (
                        connections.map((c) => (
                          <tr key={c.id} className="hover:bg-[#161920]">
                            <td className="px-4 py-3 font-medium text-[#F3F4F6]">{c.name}</td>
                            <td className="px-4 py-3 font-mono text-[11px] tabular-nums text-[#C8CDD6]">
                              {c.host}:{c.port}
                            </td>
                            <td className="px-4 py-3 font-mono text-[11px] text-[#9AA3B5]">{c.username}</td>
                            <td className="px-4 py-3 font-mono text-[11px] text-[#9AA3B5]">{c.tls_mode}</td>
                            <td className="px-4 py-3 font-mono text-[11px] text-emerald-400">
                              {c.last_mysql_version || '—'}
                            </td>
                            <td className="px-4 py-3 text-right select-none">
                              <div className="inline-flex items-center gap-1.5">
                                <button
                                  onClick={async () => {
                                    try {
                                      const r = await vaultAPI.testConnection(c.name);
                                      notify('ok', `${c.name}: Verified MySQL ${r.raw_version}`);
                                      refreshAll();
                                    } catch (err: any) {
                                      notify('err', String(err));
                                    }
                                  }}
                                  className="rounded border border-[#2A303D] bg-[#161920] px-2.5 py-1 text-[11px] text-[#D4D8E1] hover:border-emerald-500/50 hover:text-emerald-300"
                                >
                                  Test
                                </button>
                                <button
                                  onClick={async () => {
                                    await vaultAPI.removeConnection(c.name);
                                    refreshAll();
                                  }}
                                  className="rounded border border-rose-500/25 bg-rose-500/10 p-1 text-rose-300 hover:bg-rose-500/20"
                                >
                                  <Trash2 className="h-3.5 w-3.5" />
                                </button>
                              </div>
                            </td>
                          </tr>
                        ))
                      )}
                    </tbody>
                  </table>
                </div>
              </div>
            )}

            {/* TAB 3: CREATE BACKUP */}
            {tab === 'backup' && (
              <div className="grid max-w-4xl grid-cols-1 gap-5 lg:grid-cols-5">
                {/* Left Column: Database Selector */}
                <div className="surface-panel flex flex-col rounded-lg p-4 lg:col-span-3">
                  <div className="mb-3 flex items-center justify-between select-none">
                    <div>
                      <h3 className="text-sm font-semibold text-[#F3F4F6]">1. Select Schemas</h3>
                      <p className="text-[11px] text-[#7A8291]">
                        {selectedDBs.length} of {databases.length} selected ({formatBytes(selectedEstimatedBytes)} est.)
                      </p>
                    </div>
                    <div className="flex gap-1.5 text-[11px]">
                      <button
                        type="button"
                        onClick={() => setSelectedDBs(databases.map((d) => d.name))}
                        className="rounded border border-[#2A303D] bg-[#161920] px-2 py-1 text-[#C8CDD6] hover:text-white"
                      >
                        All
                      </button>
                      <button
                        type="button"
                        onClick={() => setSelectedDBs([])}
                        className="rounded border border-[#2A303D] bg-[#161920] px-2 py-1 text-[#C8CDD6] hover:text-white"
                      >
                        Clear
                      </button>
                    </div>
                  </div>

                  <div className="mb-2.5 grid grid-cols-2 gap-2">
                    <select
                      value={selectedConn}
                      onChange={(e) => setSelectedConn(e.target.value)}
                      className="input-field rounded-md px-2.5 py-1.5 text-xs"
                    >
                      <option value="">Select server...</option>
                      {connections.map((c) => (
                        <option key={c.id} value={c.name}>
                          {c.name} ({c.host})
                        </option>
                      ))}
                    </select>
                    <input
                      placeholder="Filter schemas..."
                      value={dbFilter}
                      onChange={(e) => setDbFilter(e.target.value)}
                      className="input-field rounded-md px-2.5 py-1.5 text-xs"
                    />
                  </div>

                  <div className="max-h-72 flex-1 divide-y divide-[#1C2029] overflow-y-auto rounded-md border border-[#222630] bg-[#0B0C0E]">
                    {filteredDBs.length === 0 ? (
                      <p className="p-6 text-center text-xs text-[#6E7685]">No user schemas available.</p>
                    ) : (
                      filteredDBs.map((db) => {
                        const checked = selectedDBs.includes(db.name);
                        return (
                          <label
                            key={db.name}
                            className={`flex cursor-pointer items-center justify-between px-3 py-2 text-xs transition ${
                              checked ? 'bg-emerald-500/8' : 'hover:bg-[#14171D]'
                            }`}
                          >
                            <span className="flex items-center gap-2.5">
                              <input
                                type="checkbox"
                                checked={checked}
                                onChange={(e) =>
                                  setSelectedDBs(
                                    e.target.checked
                                      ? [...selectedDBs, db.name]
                                      : selectedDBs.filter((x) => x !== db.name)
                                  )
                                }
                              />
                              <span className="font-medium text-[#E6E8EC]">{db.name}</span>
                            </span>
                            <span className="tabular-nums text-[11px] text-[#7A8291]">
                              {db.table_count} tables • {formatBytes(db.estimated_bytes)}
                            </span>
                          </label>
                        );
                      })
                    )}
                  </div>
                </div>

                {/* Right Column: Format & Output */}
                <div className="surface-panel flex flex-col justify-between rounded-lg p-4 lg:col-span-2">
                  <div className="space-y-3.5 text-xs">
                    <h3 className="text-sm font-semibold text-[#F3F4F6] select-none">2. Archive & Encryption</h3>

                    <div>
                      <label className="mb-1 block font-medium text-[#9AA3B5]">Format</label>
                      <select
                        value={format}
                        onChange={(e) => setFormat(e.target.value as BackupFormat)}
                        className="input-field w-full rounded-md px-2.5 py-2"
                      >
                        <option value="mvault">.mvault (Zstd + Integrity Footer)</option>
                        <option value="sql.gz">.sql.gz (Gzip SQL Stream)</option>
                        <option value="sql">.sql (Plain UTF-8 SQL)</option>
                      </select>
                    </div>

                    <div>
                      <label className="mb-1 block font-medium text-[#9AA3B5]">Destination Folder</label>
                      <div className="flex gap-1.5">
                        <input
                          value={outputDir}
                          onChange={(e) => setOutputDir(e.target.value)}
                          className="input-field w-full rounded-md px-2.5 py-1.5 font-mono text-[11px]"
                        />
                        <button
                          type="button"
                          onClick={async () => {
                            const d = await vaultAPI.selectBackupDirectory();
                            if (d) setOutputDir(d);
                          }}
                          className="rounded-md border border-[#262A34] bg-[#161920] px-2.5 hover:bg-[#1E222B]"
                        >
                          <FolderOpen className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>

                    <div>
                      <label className="mb-1 block font-medium text-[#9AA3B5]">Custom File Name (Optional)</label>
                      <input
                        placeholder="auto-generated timestamp"
                        value={customFileName}
                        onChange={(e) => setCustomFileName(e.target.value)}
                        className="input-field w-full rounded-md px-2.5 py-1.5 font-mono text-[11px]"
                      />
                    </div>

                    {format === 'mvault' && (
                      <div className="space-y-2 rounded-md border border-[#232732] bg-[#0B0C0E] p-3">
                        <label className="flex items-center gap-2 select-none">
                          <input type="checkbox" checked={encrypt} onChange={(e) => setEncrypt(e.target.checked)} />
                          <span className="font-medium text-[#E6E8EC]">AES-256-GCM Encryption</span>
                        </label>
                        {encrypt && (
                          <input
                            type="password"
                            placeholder="Argon2id passphrase"
                            value={passphrase}
                            onChange={(e) => setPassphrase(e.target.value)}
                            className="input-field w-full rounded-md px-2.5 py-1.5"
                          />
                        )}
                      </div>
                    )}
                  </div>

                  <button
                    disabled={!selectedConn || selectedDBs.length === 0 || (format === 'mvault' && encrypt && !passphrase)}
                    onClick={handleStartBackup}
                    className="mt-5 w-full rounded-md bg-emerald-500 px-4 py-2 text-xs font-semibold text-[#07130E] hover:bg-emerald-400 disabled:opacity-40 select-none"
                  >
                    Start Streaming Export
                  </button>
                </div>
              </div>
            )}

            {/* TAB 4: RESTORE */}
            {tab === 'restore' && (
              <div className="surface-panel max-w-2xl space-y-4 rounded-lg p-5 text-xs">
                <div>
                  <h2 className="text-sm font-semibold text-[#F3F4F6]">Restore Archive to MySQL</h2>
                  <p className="text-[#7A8291]">Preflights archive headers and detects target schema collisions before writing</p>
                </div>

                <div className="flex gap-2">
                  <input
                    readOnly
                    placeholder="Select .mvault, .sql.gz, or .sql archive..."
                    value={restoreFile}
                    className="input-field flex-1 rounded-md px-3 py-2 font-mono text-[11px]"
                  />
                  <button
                    onClick={handlePickRestoreFile}
                    className="rounded-md border border-[#2A303D] bg-[#161920] px-3 py-2 font-medium text-[#E6E8EC] hover:border-emerald-500/50 select-none"
                  >
                    Browse...
                  </button>
                </div>

                {preflight && (
                  <div className="space-y-1.5 rounded-md border border-[#262B36] bg-[#0B0C0E] p-3">
                    <div className="flex items-center justify-between">
                      <span className="text-[#8A93A5]">
                        Format: <strong className="font-mono text-[#E6E8EC]">{preflight.detected_format}</strong> • Size:{' '}
                        <strong className="tabular-nums text-[#E6E8EC]">
                          {formatBytes(preflight.file_size_bytes)}
                        </strong>
                      </span>
                      <span className="text-[#8A93A5]">
                        Schemas: <strong className="text-emerald-400">{preflight.detected_databases?.join(', ')}</strong>
                      </span>
                    </div>
                    {preflight.requires_force && (
                      <p className="flex items-center gap-1.5 text-amber-300">
                        <AlertTriangle className="h-3.5 w-3.5 shrink-0" /> Target schema exists on destination; enable
                        overwrite below or specify a new target DB name.
                      </p>
                    )}
                  </div>
                )}

                <div className="grid grid-cols-2 gap-3">
                  <div>
                    <label className="mb-1 block font-medium text-[#9AA3B5]">Destination Server</label>
                    <select
                      value={restoreConn}
                      onChange={(e) => setRestoreConn(e.target.value)}
                      className="input-field w-full rounded-md px-3 py-2"
                    >
                      {connections.map((c) => (
                        <option key={c.id} value={c.name}>
                          {c.name} ({c.host})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="mb-1 block font-medium text-[#9AA3B5]">Target Schema Override (Optional)</label>
                    <input
                      placeholder="Keep original schema name"
                      value={restoreTargetDB}
                      onChange={(e) => setRestoreTargetDB(e.target.value)}
                      className="input-field w-full rounded-md px-3 py-2 font-mono"
                    />
                  </div>
                </div>

                {preflight?.encrypted && (
                  <div>
                    <label className="mb-1 block font-medium text-[#9AA3B5]">Decryption Passphrase</label>
                    <input
                      type="password"
                      placeholder="Enter archive passphrase"
                      value={restorePass}
                      onChange={(e) => setRestorePass(e.target.value)}
                      className="input-field w-full rounded-md px-3 py-2"
                    />
                  </div>
                )}

                <label className="flex items-center gap-2 text-[#C8CDD6] select-none">
                  <input type="checkbox" checked={restoreForce} onChange={(e) => setRestoreForce(e.target.checked)} />
                  <span>Allow overwriting existing database objects</span>
                </label>

                <button
                  disabled={!restoreFile || !restoreConn}
                  onClick={handleStartRestore}
                  className="w-full rounded-md bg-emerald-500 px-4 py-2 text-xs font-semibold text-[#07130E] hover:bg-emerald-400 disabled:opacity-40 select-none"
                >
                  Execute Streaming Restore
                </button>
              </div>
            )}

            {/* TAB 5: VERIFY */}
            {tab === 'verify' && (
              <div className="surface-panel max-w-2xl space-y-4 rounded-lg p-5 text-xs">
                <div>
                  <h2 className="text-sm font-semibold text-[#F3F4F6]">Two-Tier Backup Verification</h2>
                  <p className="text-[#7A8291]">
                    Tier-1 validates AEAD tags & SHA-256 footers offline; Tier-2 executes an isolated sandbox restore
                  </p>
                </div>

                <div className="flex gap-2">
                  <input
                    readOnly
                    placeholder="Select backup archive to verify..."
                    value={verifyFile}
                    className="input-field flex-1 rounded-md px-3 py-2 font-mono text-[11px]"
                  />
                  <button
                    onClick={async () => {
                      const f = await vaultAPI.selectBackupFile();
                      if (f) setVerifyFile(f);
                    }}
                    className="rounded-md border border-[#2A303D] bg-[#161920] px-3 py-2 font-medium text-[#E6E8EC] hover:border-emerald-500/50 select-none"
                  >
                    Browse...
                  </button>
                </div>

                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Passphrase (If Encrypted)</label>
                  <input
                    type="password"
                    placeholder="Leave blank for unencrypted archives"
                    value={verifyPass}
                    onChange={(e) => setVerifyPass(e.target.value)}
                    className="input-field w-full rounded-md px-3 py-2"
                  />
                </div>

                <label className="flex items-center gap-2 text-[#C8CDD6] select-none">
                  <input
                    type="checkbox"
                    checked={verifyTestRestore}
                    onChange={(e) => setVerifyTestRestore(e.target.checked)}
                  />
                  <span>Run Tier-2 Sandbox Test Restore (creates & drops temporary database)</span>
                </label>

                {verifyTestRestore && (
                  <select
                    value={verifyConn}
                    onChange={(e) => setVerifyConn(e.target.value)}
                    className="input-field w-full rounded-md px-3 py-2"
                  >
                    {connections.map((c) => (
                      <option key={c.id} value={c.name}>
                        Sandbox Server: {c.name} ({c.host})
                      </option>
                    ))}
                  </select>
                )}

                <button
                  disabled={!verifyFile}
                  onClick={handleVerify}
                  className="w-full rounded-md bg-emerald-500 px-4 py-2 text-xs font-semibold text-[#07130E] hover:bg-emerald-400 disabled:opacity-40 select-none"
                >
                  Run Integrity Verification
                </button>

                {verifyResult && (
                  <div className="space-y-1.5 rounded-md border border-emerald-500/30 bg-emerald-500/10 p-3.5">
                    <p className="font-semibold text-emerald-300">
                      Verification PASSED ({verifyResult.tier})
                    </p>
                    <p className="tabular-nums text-[#C8CDD6]">
                      Uncompressed Payload: {formatBytes(verifyResult.uncompressed_bytes)}
                    </p>
                    <p className="break-all font-mono text-[11px] text-[#9AA3B5] select-all">
                      SQL SHA-256: {verifyResult.uncompressed_sha256}
                    </p>
                    {verifyResult.restored_tables !== undefined && verifyResult.restored_tables > 0 && (
                      <p className="text-[#C8CDD6]">Sandbox Tables Restored: {verifyResult.restored_tables}</p>
                    )}
                  </div>
                )}
              </div>
            )}

            {/* TAB 6: SCHEDULES */}
            {tab === 'schedules' && (
              <SchedulesView
                connections={connections}
                defaultDir={defaultDir}
                onNotify={notify}
                onRefreshGlobal={refreshAll}
              />
            )}
          </main>
        </div>
      </div>

      {/* Docked Streaming Job Status Bar */}
      {activeProgress && (
        <footer className="border-t border-[#222630] bg-[#111317] px-6 py-2.5 select-none">
          <div className="flex items-center justify-between text-xs">
            <div className="flex items-center gap-3">
              <span className="inline-block h-2 w-2 animate-pulse rounded-full bg-emerald-400" />
              <span className="font-medium text-[#F3F4F6]">
                {activeProgress.kind === 'backup' ? 'Exporting' : 'Restoring'}{' '}
                <span className="font-mono text-emerald-400">
                  {activeProgress.current_database}
                  {activeProgress.current_object ? `.${activeProgress.current_object}` : ''}
                </span>
              </span>
              <span className="tabular-nums text-[#7A8291]">
                Tables {activeProgress.tables_done}/{activeProgress.tables_total} • Rows{' '}
                {activeProgress.rows_processed.toLocaleString()}
              </span>
            </div>
            <div className="flex items-center gap-4">
              <div className="h-1.5 w-48 overflow-hidden rounded-full bg-[#1E222B]">
                <div
                  className="h-full bg-emerald-400 transition-all duration-150"
                  style={{ width: `${Math.min(100, Math.round(activeProgress.percent))}%` }}
                />
              </div>
              <span className="w-9 text-right font-mono text-[11px] tabular-nums text-[#C8CDD6]">
                {Math.round(activeProgress.percent)}%
              </span>
              <button
                onClick={() => vaultAPI.cancelJob(activeProgress.job_id)}
                className="rounded border border-rose-500/35 bg-rose-500/15 px-2.5 py-0.5 text-[11px] font-medium text-rose-200 hover:bg-rose-500/25"
              >
                Cancel
              </button>
            </div>
          </div>
        </footer>
      )}

      {/* Slide-Over Archive Detail Inspector */}
      <HistoryInspector
        record={inspectedRecord}
        onClose={() => setInspectedRecord(null)}
        formatBytes={formatBytes}
        onRestoreRecord={async (rec) => {
          setInspectedRecord(null);
          setRestoreConn(rec.connection_name);
          setTab('restore');
          await loadRestoreFile(rec.file_path, rec.connection_name);
        }}
        onVerifyRecord={(rec) => {
          setInspectedRecord(null);
          setVerifyFile(rec.file_path);
          setVerifyConn(rec.connection_name);
          setTab('verify');
        }}
      />

      {/* Slide-Over Add Connection Drawer */}
      {connDrawerOpen && (
        <div
          className="fixed inset-0 z-40 flex justify-end bg-black/60 backdrop-blur-[1px]"
          onClick={() => setConnDrawerOpen(false)}
        >
          <form
            onSubmit={handleAddConnection}
            onClick={(e) => e.stopPropagation()}
            className="flex h-full w-[420px] flex-col border-l border-[#222630] bg-[#111317] shadow-2xl"
          >
            <div className="flex items-center justify-between border-b border-[#222630] px-5 py-3.5 select-none">
              <h3 className="text-sm font-semibold text-[#F3F4F6]">Register MySQL Connection</h3>
              <button
                type="button"
                onClick={() => setConnDrawerOpen(false)}
                className="text-xs text-[#8A93A5] hover:text-white"
              >
                Close
              </button>
            </div>

            <div className="flex-1 space-y-3.5 overflow-y-auto p-5 text-xs">
              <div>
                <label className="mb-1 block font-medium text-[#9AA3B5]">Connection Profile Name</label>
                <input
                  required
                  placeholder="aiven-prod-mysql"
                  value={connForm.name}
                  onChange={(e) => setConnForm({ ...connForm, name: e.target.value })}
                  className="input-field w-full rounded-md px-3 py-2"
                />
              </div>

              <div className="grid grid-cols-3 gap-2.5">
                <div className="col-span-2">
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Host</label>
                  <input
                    required
                    value={connForm.host}
                    onChange={(e) => setConnForm({ ...connForm, host: e.target.value })}
                    className="input-field w-full rounded-md px-3 py-2 font-mono"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Port</label>
                  <input
                    required
                    type="number"
                    value={connForm.port}
                    onChange={(e) => setConnForm({ ...connForm, port: Number(e.target.value) })}
                    className="input-field w-full rounded-md px-3 py-2 font-mono tabular-nums"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Username</label>
                  <input
                    required
                    value={connForm.username}
                    onChange={(e) => setConnForm({ ...connForm, username: e.target.value })}
                    className="input-field w-full rounded-md px-3 py-2 font-mono"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Password</label>
                  <input
                    type="password"
                    placeholder="OS Keyring"
                    value={connForm.password}
                    onChange={(e) => setConnForm({ ...connForm, password: e.target.value })}
                    className="input-field w-full rounded-md px-3 py-2"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">TLS Mode</label>
                  <select
                    value={connForm.tls_mode}
                    onChange={(e) => setConnForm({ ...connForm, tls_mode: e.target.value as TLSMode })}
                    className="input-field w-full rounded-md px-3 py-2"
                  >
                    <option value="false">Disabled</option>
                    <option value="true">Preferred / Verify</option>
                    <option value="skip-verify">Skip Verify</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Default Schema</label>
                  <input
                    placeholder="Optional"
                    value={connForm.default_db}
                    onChange={(e) => setConnForm({ ...connForm, default_db: e.target.value })}
                    className="input-field w-full rounded-md px-3 py-2 font-mono"
                  />
                </div>
              </div>
            </div>

            <div className="border-t border-[#222630] p-4 select-none">
              <button
                disabled={busyConn}
                type="submit"
                className="w-full rounded-md bg-emerald-500 px-4 py-2 text-xs font-semibold text-[#07130E] hover:bg-emerald-400 disabled:opacity-50"
              >
                {busyConn ? 'Verifying Connection...' : 'Test & Save Connection'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}