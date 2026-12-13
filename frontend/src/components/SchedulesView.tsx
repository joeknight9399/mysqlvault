import React, { useEffect, useState } from 'react';
import { Clock, FolderOpen, Lock, Pause, Play, Plus, Trash2, Zap } from 'lucide-react';
import { vaultAPI } from '../api/vault';
import type { BackupFormat, Connection, DatabaseInfo, Schedule } from '../types';

interface Props {
  connections: Connection[];
  defaultDir: string;
  onNotify: (type: 'ok' | 'err', text: string) => void;
  onRefreshGlobal: () => Promise<void>;
}

const CRON_PRESETS = [
  { label: 'Daily 02:00 UTC', value: '0 2 * * *' },
  { label: 'Every 6h', value: '@every 6h' },
  { label: 'Hourly', value: '@hourly' },
  { label: 'Weekly', value: '@weekly' },
];

export function SchedulesView({ connections, defaultDir, onNotify, onRefreshGlobal }: Props) {
  const [schedules, setSchedules] = useState<Schedule[]>([]);
  const [drawerOpen, setDrawerOpen] = useState(false);

  const [name, setName] = useState('');
  const [connName, setConnName] = useState(connections[0]?.name || '');
  const [availDBs, setAvailDBs] = useState<DatabaseInfo[]>([]);
  const [selectedDBs, setSelectedDBs] = useState<string[]>([]);
  const [cronExpr, setCronExpr] = useState('0 2 * * *');
  const [format, setFormat] = useState<BackupFormat>('mvault');
  const [outputDir, setOutputDir] = useState(defaultDir);
  const [keepLast, setKeepLast] = useState(7);
  const [maxAgeDays, setMaxAgeDays] = useState(30);
  const [encrypt, setEncrypt] = useState(false);
  const [passphrase, setPassphrase] = useState('');
  const [saving, setSaving] = useState(false);
  const [runningName, setRunningName] = useState<string | null>(null);

  const loadSchedules = async () => {
    try {
      const list = await vaultAPI.listSchedules();
      setSchedules(list || []);
    } catch (err: any) {
      onNotify('err', String(err));
    }
  };

  useEffect(() => {
    loadSchedules();
  }, []);

  useEffect(() => {
    if (!connName && connections.length > 0) {
      setConnName(connections[0].name);
    }
  }, [connections]);

  useEffect(() => {
    if (!connName || !drawerOpen) return;
    vaultAPI
      .listDatabases(connName)
      .then((list) => {
        setAvailDBs(list || []);
        setSelectedDBs([]);
      })
      .catch(() => setAvailDBs([]));
  }, [connName, drawerOpen]);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || !connName || selectedDBs.length === 0) return;
    setSaving(true);
    try {
      await vaultAPI.createSchedule(
        {
          name: name.trim(),
          connection_name: connName,
          databases: selectedDBs,
          cron_expr: cronExpr.trim(),
          format,
          output_dir: outputDir || defaultDir,
          keep_last: Number(keepLast),
          max_age_days: Number(maxAgeDays),
        },
        encrypt ? passphrase : ''
      );
      onNotify('ok', `Schedule "${name.trim()}" created.`);
      setName('');
      setPassphrase('');
      setDrawerOpen(false);
      await loadSchedules();
    } catch (err: any) {
      onNotify('err', String(err));
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async (sc: Schedule) => {
    try {
      await vaultAPI.setScheduleEnabled(sc.name, !sc.enabled);
      await loadSchedules();
    } catch (err: any) {
      onNotify('err', String(err));
    }
  };

  const handleRunNow = async (sc: Schedule) => {
    setRunningName(sc.name);
    try {
      await vaultAPI.runScheduleNow(sc.name);
      onNotify('ok', `Schedule "${sc.name}" executed and retention policy applied.`);
      await Promise.all([loadSchedules(), onRefreshGlobal()]);
    } catch (err: any) {
      onNotify('err', String(err));
    } finally {
      setRunningName(null);
    }
  };

  return (
    <div className="flex h-full flex-col">
      {/* Sub-header Bar */}
      <div className="flex h-10 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-4 select-none">
        <div className="flex items-center gap-3">
          <span className="font-semibold text-[#F1F5F9]">Automated Schedules</span>
          <span className="text-[11px] text-[#6E788C]">
            Daemon-managed UTC cron jobs & retention pruning
          </span>
        </div>
        <button
          onClick={() => setDrawerOpen(true)}
          className="inline-flex items-center gap-1.5 rounded bg-emerald-500 px-2.5 py-1 text-[11.5px] font-semibold text-[#06130D] hover:bg-emerald-400"
        >
          <Plus className="h-3.5 w-3.5" /> New Schedule
        </button>
      </div>

      {/* Dense Schedule Table */}
      <div className="flex-1 overflow-auto">
        <table className="w-full border-collapse text-left text-[12px]">
          <thead className="sticky top-0 z-10 border-b border-[#1E2430] bg-[#0F131A] text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C] select-none">
            <tr>
              <th className="px-4 py-2">Job Name</th>
              <th className="px-4 py-2">Target & Schemas</th>
              <th className="px-4 py-2">UTC Cron</th>
              <th className="px-4 py-2">Retention</th>
              <th className="px-4 py-2">Next Run</th>
              <th className="px-4 py-2">Last Run</th>
              <th className="px-4 py-2 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#161B24]">
            {schedules.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-[#5C6678]">
                  No recurring backup schedules configured. Click <strong>New Schedule</strong> to automate snapshots.
                </td>
              </tr>
            ) : (
              schedules.map((sc) => (
                <tr key={sc.id} className="h-[38px] hover:bg-[#131822]">
                  <td className="px-4 py-1.5">
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-1.5 w-1.5 rounded-full ${
                          sc.enabled ? 'bg-emerald-400' : 'bg-[#4B5568]'
                        }`}
                      />
                      <span className="font-medium text-[#E5E9F0]">{sc.name}</span>
                      {sc.encrypted && <Lock className="h-3 w-3 text-amber-400" />}
                    </div>
                  </td>
                  <td className="px-4 py-1.5 text-[#9AA5B8]">
                    <span className="text-[#E5E9F0]">{sc.connection_name}</span>
                    <span className="text-[#4B5568]"> / </span>
                    <span className="font-mono text-[11px] text-sky-300">
                      {sc.databases?.join(', ')}
                    </span>
                  </td>
                  <td className="px-4 py-1.5 font-mono text-[11px] text-[#B8C0CE]">{sc.cron_expr}</td>
                  <td className="px-4 py-1.5 tabular-nums text-[#8B95A7]">
                    {sc.keep_last > 0 ? `Keep ${sc.keep_last}` : 'All'} ·{' '}
                    {sc.max_age_days > 0 ? `${sc.max_age_days}d` : '∞'}
                  </td>
                  <td className="px-4 py-1.5 font-mono text-[11px] tabular-nums text-[#8B95A7]">
                    {sc.enabled && sc.next_run_at
                      ? new Date(sc.next_run_at).toISOString().replace('T', ' ').slice(0, 16)
                      : 'Paused'}
                  </td>
                  <td className="px-4 py-1.5">
                    {sc.last_status ? (
                      <span
                        className={`inline-flex rounded px-1.5 py-0.5 text-[10.5px] font-medium ${
                          sc.last_status === 'success'
                            ? 'bg-emerald-500/12 text-emerald-300'
                            : 'bg-rose-500/12 text-rose-300'
                        }`}
                      >
                        {sc.last_status}
                      </span>
                    ) : (
                      <span className="text-[#5C6678]">Pending</span>
                    )}
                  </td>
                  <td className="px-4 py-1.5 text-right select-none">
                    <div className="inline-flex items-center gap-1">
                      <button
                        disabled={runningName === sc.name}
                        onClick={() => handleRunNow(sc)}
                        className="inline-flex items-center gap-1 rounded border border-[#252E3F] bg-[#161B24] px-2 py-0.5 text-[11px] text-[#D8DEE9] hover:border-emerald-500/50 hover:text-emerald-300 disabled:opacity-40"
                      >
                        <Zap className="h-3 w-3" />
                        {runningName === sc.name ? 'Running' : 'Run'}
                      </button>
                      <button
                        onClick={() => handleToggle(sc)}
                        title={sc.enabled ? 'Pause' : 'Resume'}
                        className="rounded border border-[#252E3F] bg-[#161B24] p-1 text-[#8B95A7] hover:text-white"
                      >
                        {sc.enabled ? <Pause className="h-3 w-3" /> : <Play className="h-3 w-3" />}
                      </button>
                      <button
                        onClick={async () => {
                          await vaultAPI.deleteSchedule(sc.name);
                          await loadSchedules();
                        }}
                        title="Delete"
                        className="rounded border border-rose-500/25 bg-rose-500/10 p-1 text-rose-300 hover:bg-rose-500/20"
                      >
                        <Trash2 className="h-3 w-3" />
                      </button>
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {/* Create Schedule Slide-Over Drawer */}
      {drawerOpen && (
        <div
          className="fixed inset-0 z-40 flex justify-end bg-black/55 backdrop-blur-[1px]"
          onClick={() => setDrawerOpen(false)}
        >
          <form
            onSubmit={handleCreate}
            onClick={(e) => e.stopPropagation()}
            className="wb-panel flex h-full w-[430px] flex-col border-l shadow-2xl"
          >
            <div className="flex h-10 items-center justify-between border-b border-[#1E2430] px-4 select-none">
              <div className="flex items-center gap-2">
                <Clock className="h-3.5 w-3.5 text-emerald-400" />
                <span className="font-semibold text-[#F1F5F9]">New Backup Schedule</span>
              </div>
              <button
                type="button"
                onClick={() => setDrawerOpen(false)}
                className="text-xs text-[#7A8499] hover:text-white"
              >
                Close
              </button>
            </div>

            <div className="flex-1 space-y-3.5 overflow-y-auto p-4 text-xs">
              <div>
                <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Schedule Name</label>
                <input
                  required
                  placeholder="nightly-prod"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="wb-input w-full rounded px-2.5 py-1.5"
                />
              </div>

              <div>
                <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Server Profile</label>
                <select
                  value={connName}
                  onChange={(e) => setConnName(e.target.value)}
                  className="wb-input w-full rounded px-2.5 py-1.5"
                >
                  {connections.map((c) => (
                    <option key={c.id} value={c.name}>
                      {c.name} ({c.host}:{c.port})
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">
                  Schemas ({selectedDBs.length} selected)
                </label>
                <div className="max-h-32 space-y-1 overflow-y-auto rounded border border-[#222937] bg-[#090C10] p-2">
                  {availDBs.length === 0 ? (
                    <p className="text-[#5C6678]">No user databases discovered.</p>
                  ) : (
                    availDBs.map((db) => (
                      <label key={db.name} className="flex cursor-pointer items-center justify-between py-0.5">
                        <span className="flex items-center gap-2">
                          <input
                            type="checkbox"
                            checked={selectedDBs.includes(db.name)}
                            onChange={(e) =>
                              setSelectedDBs(
                                e.target.checked
                                  ? [...selectedDBs, db.name]
                                  : selectedDBs.filter((x) => x !== db.name)
                              )
                            }
                          />
                          <span className="font-mono text-[11.5px]">{db.name}</span>
                        </span>
                        <span className="tabular-nums text-[10.5px] text-[#5C6678]">
                          {db.table_count} tables
                        </span>
                      </label>
                    ))
                  )}
                </div>
              </div>

              <div>
                <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">UTC Cron Expression</label>
                <input
                  required
                  value={cronExpr}
                  onChange={(e) => setCronExpr(e.target.value)}
                  className="wb-input w-full rounded px-2.5 py-1.5 font-mono"
                />
                <div className="mt-1.5 flex flex-wrap gap-1 select-none">
                  {CRON_PRESETS.map((p) => (
                    <button
                      type="button"
                      key={p.value}
                      onClick={() => setCronExpr(p.value)}
                      className="rounded border border-[#222937] bg-[#161B24] px-2 py-0.5 text-[10.5px] text-[#8B95A7] hover:border-emerald-500/40 hover:text-white"
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Keep Last N</label>
                  <input
                    type="number"
                    min={0}
                    value={keepLast}
                    onChange={(e) => setKeepLast(Number(e.target.value))}
                    className="wb-input w-full rounded px-2.5 py-1.5 tabular-nums"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Max Age (Days)</label>
                  <input
                    type="number"
                    min={0}
                    value={maxAgeDays}
                    onChange={(e) => setMaxAgeDays(Number(e.target.value))}
                    className="wb-input w-full rounded px-2.5 py-1.5 tabular-nums"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Format</label>
                  <select
                    value={format}
                    onChange={(e) => setFormat(e.target.value as BackupFormat)}
                    className="wb-input w-full rounded px-2.5 py-1.5"
                  >
                    <option value="mvault">.mvault (Zstd + Integrity)</option>
                    <option value="sql.gz">.sql.gz</option>
                    <option value="sql">.sql</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-[11px] font-medium text-[#8B95A7]">Destination</label>
                  <div className="flex gap-1">
                    <input
                      value={outputDir}
                      onChange={(e) => setOutputDir(e.target.value)}
                      className="wb-input w-full rounded px-2 py-1.5 font-mono text-[10.5px]"
                    />
                    <button
                      type="button"
                      onClick={async () => {
                        const d = await vaultAPI.selectBackupDirectory();
                        if (d) setOutputDir(d);
                      }}
                      className="rounded border border-[#222937] bg-[#161B24] px-2 hover:bg-[#1E2430]"
                    >
                      <FolderOpen className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              </div>

              {format === 'mvault' && (
                <div className="space-y-2 rounded border border-[#1E2430] bg-[#090C10] p-2.5">
                  <label className="flex items-center gap-2">
                    <input type="checkbox" checked={encrypt} onChange={(e) => setEncrypt(e.target.checked)} />
                    <span>Encrypt unattended archives (AES-256-GCM)</span>
                  </label>
                  {encrypt && (
                    <input
                      required
                      type="password"
                      placeholder="Encryption passphrase (stored in OS keyring)"
                      value={passphrase}
                      onChange={(e) => setPassphrase(e.target.value)}
                      className="wb-input w-full rounded px-2.5 py-1.5"
                    />
                  )}
                </div>
              )}
            </div>

            <div className="border-t border-[#1E2430] p-3.5 select-none">
              <button
                disabled={saving || selectedDBs.length === 0}
                type="submit"
                className="w-full rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
              >
                {saving ? 'Saving...' : 'Save Schedule'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}