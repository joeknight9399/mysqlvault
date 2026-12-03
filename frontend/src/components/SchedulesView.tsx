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
  { label: 'Every 6 Hours', value: '@every 6h' },
  { label: 'Hourly', value: '@hourly' },
  { label: 'Weekly (Sun)', value: '@weekly' },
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
    <div className="space-y-4">
      <div className="flex items-center justify-between select-none">
        <div>
          <h2 className="text-[15px] font-semibold text-[#F3F4F6]">Automated Schedules & Retention</h2>
          <p className="text-xs text-[#7A8291]">
            Executed by <code className="font-mono text-[#A6AEBD]">mysqlvault daemon</code> with automatic KeepLast / MaxAge pruning
          </p>
        </div>
        <button
          onClick={() => setDrawerOpen(true)}
          className="inline-flex items-center gap-1.5 rounded-md bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#07130E] hover:bg-emerald-400"
        >
          <Plus className="h-3.5 w-3.5" /> New Schedule
        </button>
      </div>

      <div className="surface-panel overflow-hidden rounded-lg">
        <table className="w-full text-left text-xs">
          <thead className="border-b border-[#222630] bg-[#14171D] text-[11px] font-medium uppercase tracking-wider text-[#7A8291] select-none">
            <tr>
              <th className="px-4 py-2.5">Schedule</th>
              <th className="px-4 py-2.5">Target & Schemas</th>
              <th className="px-4 py-2.5">Cron</th>
              <th className="px-4 py-2.5">Retention</th>
              <th className="px-4 py-2.5">Next Run (UTC)</th>
              <th className="px-4 py-2.5">Last State</th>
              <th className="px-4 py-2.5 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[#1C2029]">
            {schedules.length === 0 ? (
              <tr>
                <td colSpan={7} className="px-4 py-10 text-center text-[#6E7685]">
                  No recurring backup schedules configured. Click <strong>New Schedule</strong> to automate backups.
                </td>
              </tr>
            ) : (
              schedules.map((sc) => (
                <tr key={sc.id} className="hover:bg-[#161920]/80">
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-2 w-2 rounded-full ${
                          sc.enabled ? 'bg-emerald-400' : 'bg-[#4B5262]'
                        }`}
                      />
                      <span className="font-medium text-[#F3F4F6]">{sc.name}</span>
                      {sc.encrypted && <Lock className="h-3 w-3 text-amber-400" />}
                    </div>
                  </td>
                  <td className="px-4 py-3 text-[#B6BDCB]">
                    <span className="font-medium text-[#E6E8EC]">{sc.connection_name}</span>
                    <span className="text-[#6E7685]"> / </span>
                    <span>{sc.databases?.join(', ')}</span>
                  </td>
                  <td className="px-4 py-3 font-mono text-[11px] text-[#C8CDD6]">{sc.cron_expr}</td>
                  <td className="px-4 py-3 tabular-nums text-[#9AA3B5]">
                    {sc.keep_last > 0 ? `Keep ${sc.keep_last}` : 'All'} •{' '}
                    {sc.max_age_days > 0 ? `${sc.max_age_days}d` : '∞'}
                  </td>
                  <td className="px-4 py-3 tabular-nums text-[#9AA3B5]">
                    {sc.enabled && sc.next_run_at
                      ? new Date(sc.next_run_at).toISOString().replace('T', ' ').slice(0, 16)
                      : 'Paused'}
                  </td>
                  <td className="px-4 py-3">
                    {sc.last_status ? (
                      <span
                        className={`inline-flex rounded px-1.5 py-0.5 text-[11px] font-medium ${
                          sc.last_status === 'success'
                            ? 'bg-emerald-500/12 text-emerald-300'
                            : 'bg-rose-500/12 text-rose-300'
                        }`}
                      >
                        {sc.last_status}
                      </span>
                    ) : (
                      <span className="text-[#5E6675]">Pending</span>
                    )}
                  </td>
                  <td className="px-4 py-3 text-right select-none">
                    <div className="inline-flex items-center gap-1.5">
                      <button
                        disabled={runningName === sc.name}
                        onClick={() => handleRunNow(sc)}
                        title="Run immediately"
                        className="inline-flex items-center gap-1 rounded border border-[#2A303D] bg-[#161920] px-2 py-1 text-[11px] text-[#D4D8E1] hover:border-emerald-500/50 hover:text-emerald-300 disabled:opacity-40"
                      >
                        <Zap className="h-3 w-3" />
                        {runningName === sc.name ? 'Running...' : 'Run'}
                      </button>
                      <button
                        onClick={() => handleToggle(sc)}
                        title={sc.enabled ? 'Pause schedule' : 'Enable schedule'}
                        className="rounded border border-[#2A303D] bg-[#161920] p-1 text-[#9AA3B5] hover:text-white"
                      >
                        {sc.enabled ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                      </button>
                      <button
                        onClick={async () => {
                          await vaultAPI.deleteSchedule(sc.name);
                          await loadSchedules();
                        }}
                        title="Delete schedule"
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

      {/* Create Schedule Slide-Over Drawer */}
      {drawerOpen && (
        <div
          className="fixed inset-0 z-40 flex justify-end bg-black/60 backdrop-blur-[1px]"
          onClick={() => setDrawerOpen(false)}
        >
          <form
            onSubmit={handleCreate}
            onClick={(e) => e.stopPropagation()}
            className="flex h-full w-[460px] flex-col border-l border-[#222630] bg-[#111317] shadow-2xl"
          >
            <div className="flex items-center justify-between border-b border-[#222630] px-5 py-3.5 select-none">
              <div className="flex items-center gap-2">
                <Clock className="h-4 w-4 text-emerald-400" />
                <h3 className="text-sm font-semibold text-[#F3F4F6]">New Backup Schedule</h3>
              </div>
              <button
                type="button"
                onClick={() => setDrawerOpen(false)}
                className="text-xs text-[#8A93A5] hover:text-white"
              >
                Close
              </button>
            </div>

            <div className="flex-1 space-y-4 overflow-y-auto p-5 text-xs">
              <div>
                <label className="mb-1 block font-medium text-[#9AA3B5]">Schedule Name</label>
                <input
                  required
                  placeholder="nightly-prod-cluster"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="input-field w-full rounded-md px-3 py-2"
                />
              </div>

              <div>
                <label className="mb-1 block font-medium text-[#9AA3B5]">Source Connection</label>
                <select
                  value={connName}
                  onChange={(e) => setConnName(e.target.value)}
                  className="input-field w-full rounded-md px-3 py-2"
                >
                  {connections.map((c) => (
                    <option key={c.id} value={c.name}>
                      {c.name} ({c.host}:{c.port})
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label className="mb-1 block font-medium text-[#9AA3B5]">
                  Databases ({selectedDBs.length} selected)
                </label>
                <div className="max-h-36 space-y-1 overflow-y-auto rounded-md border border-[#262A34] bg-[#0B0C0E] p-2.5">
                  {availDBs.length === 0 ? (
                    <p className="text-[#6E7685]">No user databases discovered on connection.</p>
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
                          <span>{db.name}</span>
                        </span>
                        <span className="tabular-nums text-[11px] text-[#6E7685]">{db.table_count} tables</span>
                      </label>
                    ))
                  )}
                </div>
              </div>

              <div>
                <label className="mb-1 block font-medium text-[#9AA3B5]">Cron Expression (UTC)</label>
                <input
                  required
                  value={cronExpr}
                  onChange={(e) => setCronExpr(e.target.value)}
                  className="input-field w-full rounded-md px-3 py-2 font-mono"
                />
                <div className="mt-1.5 flex flex-wrap gap-1.5 select-none">
                  {CRON_PRESETS.map((p) => (
                    <button
                      type="button"
                      key={p.value}
                      onClick={() => setCronExpr(p.value)}
                      className="rounded border border-[#262A34] bg-[#161920] px-2 py-0.5 text-[11px] text-[#9AA3B5] hover:border-emerald-500/40 hover:text-white"
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Keep Last N Backups</label>
                  <input
                    type="number"
                    min={0}
                    value={keepLast}
                    onChange={(e) => setKeepLast(Number(e.target.value))}
                    className="input-field w-full rounded-md px-3 py-2 tabular-nums"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Max Age (Days)</label>
                  <input
                    type="number"
                    min={0}
                    value={maxAgeDays}
                    onChange={(e) => setMaxAgeDays(Number(e.target.value))}
                    className="input-field w-full rounded-md px-3 py-2 tabular-nums"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Archive Format</label>
                  <select
                    value={format}
                    onChange={(e) => setFormat(e.target.value as BackupFormat)}
                    className="input-field w-full rounded-md px-3 py-2"
                  >
                    <option value="mvault">.mvault (Zstd + Integrity)</option>
                    <option value="sql.gz">.sql.gz</option>
                    <option value="sql">.sql</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[#9AA3B5]">Output Directory</label>
                  <div className="flex gap-1.5">
                    <input
                      value={outputDir}
                      onChange={(e) => setOutputDir(e.target.value)}
                      className="input-field w-full rounded-md px-2.5 py-2 font-mono text-[11px]"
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
              </div>

              {format === 'mvault' && (
                <div className="space-y-2 rounded-md border border-[#232732] bg-[#0B0C0E] p-3">
                  <label className="flex items-center gap-2">
                    <input type="checkbox" checked={encrypt} onChange={(e) => setEncrypt(e.target.checked)} />
                    <span>Encrypt unattended archives (AES-256-GCM, keyring-backed)</span>
                  </label>
                  {encrypt && (
                    <input
                      required
                      type="password"
                      placeholder="Archive encryption passphrase"
                      value={passphrase}
                      onChange={(e) => setPassphrase(e.target.value)}
                      className="input-field w-full rounded-md px-3 py-2"
                    />
                  )}
                </div>
              )}
            </div>

            <div className="border-t border-[#222630] p-4 select-none">
              <button
                disabled={saving || selectedDBs.length === 0}
                type="submit"
                className="w-full rounded-md bg-emerald-500 px-4 py-2 text-xs font-semibold text-[#07130E] hover:bg-emerald-400 disabled:opacity-40"
              >
                {saving ? 'Saving Schedule...' : 'Save Schedule'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}