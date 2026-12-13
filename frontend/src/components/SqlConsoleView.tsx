import React, { useEffect, useRef, useState } from 'react';
import {
  AlertCircle,
  Check,
  Columns3,
  Copy,
  Database,
  FileJson,
  FileSpreadsheet,
  KeyRound,
  Loader2,
  Play,
  Plus,
  Table2,
  Terminal,
  X,
} from 'lucide-react';
import { vaultAPI } from '../api/vault';
import type { ColumnInfo, DatabaseInfo, QueryResult, TableInfo } from '../types';

export interface QueryTab {
  id: string;
  title: string;
  database: string;
  sql: string;
  result: QueryResult | null;
  error: string | null;
}

interface Props {
  activeConn: string;
  databases: DatabaseInfo[];
  tablesByDB: Record<string, TableInfo[]>;
  onEnsureTablesLoaded: (connName: string, dbName: string) => Promise<TableInfo[]>;
  externalQueryTrigger: {
    seq: number;
    database: string;
    tableName: string;
    sql: string;
    autoRun: boolean;
  } | null;
  modKey: string;
}

export function SqlConsoleView({
  activeConn,
  databases,
  tablesByDB,
  onEnsureTablesLoaded,
  externalQueryTrigger,
  modKey,
}: Props) {
  const [tabs, setTabs] = useState<QueryTab[]>([
    {
      id: 'tab-1',
      title: 'Query 1',
      database: databases[0]?.name || '',
      sql: 'SHOW TABLES;\n',
      result: null,
      error: null,
    },
  ]);
  const [activeTabId, setActiveTabId] = useState<string>('tab-1');
  const [maxRows, setMaxRows] = useState<number>(500);
  const [running, setRunning] = useState<boolean>(false);
  const [copiedExport, setCopiedExport] = useState<'csv' | 'json' | null>(null);

  // Column inspector state
  const [inspectedTable, setInspectedTable] = useState<string>('');
  const [columns, setColumns] = useState<ColumnInfo[]>([]);
  const [loadingCols, setLoadingCols] = useState<boolean>(false);
  const [showSchemaDrawer, setShowSchemaDrawer] = useState<boolean>(true);

  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const activeTab = tabs.find((t) => t.id === activeTabId) || tabs[0];

  // Sync default database when server switches
  useEffect(() => {
    if (databases.length === 0) return;
    setTabs((prev) =>
      prev.map((t) =>
        !t.database || !databases.some((d) => d.name === t.database)
          ? { ...t, database: databases[0].name }
          : t
      )
    );
  }, [activeConn, databases]);

  // Load tables for active tab's database
  useEffect(() => {
    if (!activeConn || !activeTab?.database) return;
    if (!tablesByDB[activeTab.database]) {
      onEnsureTablesLoaded(activeConn, activeTab.database);
    }
  }, [activeConn, activeTab?.database]);

  const updateActiveTab = (patch: Partial<QueryTab>) => {
    setTabs((prev) => prev.map((t) => (t.id === activeTab.id ? { ...t, ...patch } : t)));
  };

  const runQueryOnTab = async (tab: QueryTab, overrideSQL?: string) => {
    if (!activeConn) return;
    const rawSQL = (overrideSQL ?? tab.sql).trim();
    if (!rawSQL) return;

    setRunning(true);
    setTabs((prev) =>
      prev.map((t) => (t.id === tab.id ? { ...t, error: null } : t))
    );

    try {
      const res = await vaultAPI.executeQuery(activeConn, {
        database: tab.database || undefined,
        sql: rawSQL,
        max_rows: maxRows,
      });
      setTabs((prev) =>
        prev.map((t) => (t.id === tab.id ? { ...t, result: res, error: null } : t))
      );
    } catch (err: any) {
      setTabs((prev) =>
        prev.map((t) => (t.id === tab.id ? { ...t, error: String(err) } : t))
      );
    } finally {
      setRunning(false);
    }
  };

  // Handle table click from left Explorer sidebar
  useEffect(() => {
    if (!externalQueryTrigger) return;
    const newId = `tab-${Date.now()}`;
    const newTab: QueryTab = {
      id: newId,
      title: externalQueryTrigger.tableName,
      database: externalQueryTrigger.database,
      sql: externalQueryTrigger.sql,
      result: null,
      error: null,
    };
    setTabs((prev) => [...prev, newTab]);
    setActiveTabId(newId);
    inspectTableColumns(externalQueryTrigger.database, externalQueryTrigger.tableName);
    if (externalQueryTrigger.autoRun) {
      runQueryOnTab(newTab, externalQueryTrigger.sql);
    }
  }, [externalQueryTrigger?.seq]);

  const inspectTableColumns = async (dbName: string, tableName: string) => {
    if (!activeConn || !dbName || !tableName) return;
    setInspectedTable(tableName);
    setLoadingCols(true);
    try {
      const cols = await vaultAPI.describeTable(activeConn, dbName, tableName);
      setColumns(cols || []);
    } catch {
      setColumns([]);
    } finally {
      setLoadingCols(false);
    }
  };

  const handleRunButton = () => {
    if (!activeTab) return;
    const el = textareaRef.current;
    if (el && el.selectionStart !== el.selectionEnd) {
      const selectedSQL = activeTab.sql.slice(el.selectionStart, el.selectionEnd);
      runQueryOnTab(activeTab, selectedSQL);
      return;
    }
    runQueryOnTab(activeTab);
  };

  const addNewTab = () => {
    const id = `tab-${Date.now()}`;
    const nextNum = tabs.length + 1;
    setTabs((prev) => [
      ...prev,
      {
        id,
        title: `Query ${nextNum}`,
        database: activeTab?.database || databases[0]?.name || '',
        sql: '',
        result: null,
        error: null,
      },
    ]);
    setActiveTabId(id);
  };

  const closeTab = (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    if (tabs.length === 1) {
      updateActiveTab({ sql: '', result: null, error: null, title: 'Query 1' });
      return;
    }
    const idx = tabs.findIndex((t) => t.id === id);
    const nextTabs = tabs.filter((t) => t.id !== id);
    setTabs(nextTabs);
    if (activeTabId === id) {
      setActiveTabId(nextTabs[Math.max(0, idx - 1)].id);
    }
  };

  const copyResultsAsCSV = async () => {
    const res = activeTab?.result;
    if (!res || res.kind !== 'rows' || !res.columns || !res.rows) return;
    const esc = (val: any) => {
      if (val === null || val === undefined) return '';
      const s = String(val);
      if (s.includes(',') || s.includes('"') || s.includes('\n')) {
        return `"${s.replace(/"/g, '""')}"`;
      }
      return s;
    };
    const lines = [
      res.columns.map(esc).join(','),
      ...res.rows.map((row) => row.map(esc).join(',')),
    ];
    await navigator.clipboard.writeText(lines.join('\n'));
    setCopiedExport('csv');
    setTimeout(() => setCopiedExport(null), 1500);
  };

  const copyResultsAsJSON = async () => {
    const res = activeTab?.result;
    if (!res || res.kind !== 'rows' || !res.columns || !res.rows) return;
    const objects = res.rows.map((row) => {
      const obj: Record<string, any> = {};
      res.columns!.forEach((col, i) => {
        obj[col] = row[i];
      });
      return obj;
    });
    await navigator.clipboard.writeText(JSON.stringify(objects, null, 2));
    setCopiedExport('json');
    setTimeout(() => setCopiedExport(null), 1500);
  };

  const currentTables = activeTab?.database ? tablesByDB[activeTab.database] || [] : [];
  const lineCount = Math.max((activeTab?.sql || '').split('\n').length, 6);

  return (
    <div className="flex h-full min-w-0 flex-1 overflow-hidden bg-[#0A0D12]">
      {/* Main Editor + Result Grid Column */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        {/* Worksheet Tab Bar */}
        <div className="flex h-9 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-2 select-none">
          <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
            {tabs.map((t) => {
              const active = t.id === activeTab.id;
              return (
                <div
                  key={t.id}
                  onClick={() => setActiveTabId(t.id)}
                  className={`group flex h-7 max-w-[170px] cursor-pointer items-center gap-1.5 rounded px-2.5 text-[11.5px] ${
                    active
                      ? 'bg-[#171E2B] font-medium text-[#F1F5F9]'
                      : 'text-[#7A8499] hover:bg-[#131822] hover:text-[#CBD5E1]'
                  }`}
                >
                  <Terminal className={`h-3 w-3 shrink-0 ${active ? 'text-sky-400' : ''}`} />
                  <span className="truncate font-mono text-[11px]">{t.title}</span>
                  <button
                    onClick={(e) => closeTab(t.id, e)}
                    className="ml-1 rounded p-0.5 opacity-60 hover:bg-[#232D3F] hover:opacity-100"
                  >
                    <X className="h-2.5 w-2.5" />
                  </button>
                </div>
              );
            })}
            <button
              onClick={addNewTab}
              title="New SQL tab"
              className="rounded p-1 text-[#7A8499] hover:bg-[#161B24] hover:text-white"
            >
              <Plus className="h-3.5 w-3.5" />
            </button>
          </div>

          {/* Query Execution Controls */}
          <div className="flex shrink-0 items-center gap-2 pl-2">
            <div className="flex items-center gap-1 rounded border border-[#222937] bg-[#11151C] px-2 py-0.5 text-[11px]">
              <Database className="h-3 w-3 text-sky-400" />
              <select
                value={activeTab?.database || ''}
                onChange={(e) => updateActiveTab({ database: e.target.value })}
                className="bg-transparent font-mono text-[11px] text-[#E5E9F0] focus:outline-none"
              >
                <option value="" className="bg-[#11151C]">
                  (No Schema)
                </option>
                {databases.map((db) => (
                  <option key={db.name} value={db.name} className="bg-[#11151C]">
                    {db.name}
                  </option>
                ))}
              </select>
            </div>

            <select
              value={maxRows}
              onChange={(e) => setMaxRows(Number(e.target.value))}
              title="Maximum rows fetched per query"
              className="rounded border border-[#222937] bg-[#11151C] px-2 py-0.5 font-mono text-[11px] text-[#9AA5B8] focus:outline-none"
            >
              <option value={100}>Limit 100</option>
              <option value={500}>Limit 500</option>
              <option value={1000}>Limit 1,000</option>
              <option value={5000}>Limit 5,000</option>
            </select>

            <button
              disabled={running || !activeConn}
              onClick={handleRunButton}
              className="inline-flex items-center gap-1.5 rounded bg-emerald-500 px-2.5 py-1 text-[11.5px] font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
            >
              {running ? (
                <Loader2 className="h-3 w-3 animate-spin" />
              ) : (
                <Play className="h-3 w-3" />
              )}
              Run ({modKey}Enter)
            </button>

            <button
              onClick={() => setShowSchemaDrawer((v) => !v)}
              title="Toggle Schema & Columns pane"
              className={`rounded border p-1 ${
                showSchemaDrawer
                  ? 'border-sky-500/40 bg-sky-500/15 text-sky-300'
                  : 'border-[#222937] bg-[#11151C] text-[#7A8499] hover:text-white'
              }`}
            >
              <Columns3 className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        {/* SQL Code Editor Pane */}
        <div className="relative flex h-[210px] shrink-0 border-b border-[#1E2430] bg-[#080B0F]">
          {/* Gutter Line Numbers */}
          <div className="w-10 shrink-0 border-r border-[#161C26] bg-[#0B0E14] py-2.5 pr-2 text-right font-mono text-[11px] leading-[1.55] text-[#4B5568] select-none">
            {Array.from({ length: lineCount }).map((_, idx) => (
              <div key={idx}>{idx + 1}</div>
            ))}
          </div>

          <textarea
            ref={textareaRef}
            spellCheck={false}
            value={activeTab?.sql || ''}
            onChange={(e) => updateActiveTab({ sql: e.target.value })}
            onKeyDown={(e) => {
              if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                e.preventDefault();
                handleRunButton();
              } else if (e.key === 'Tab') {
                e.preventDefault();
                const el = e.currentTarget;
                const start = el.selectionStart;
                const end = el.selectionEnd;
                const nextVal =
                  activeTab.sql.substring(0, start) + '  ' + activeTab.sql.substring(end);
                updateActiveTab({ sql: nextVal });
                requestAnimationFrame(() => {
                  el.selectionStart = el.selectionEnd = start + 2;
                });
              }
            }}
            placeholder="-- Write SQL here (e.g. SELECT * FROM users LIMIT 50;). Highlight a statement and press Ctrl+Enter to run only the selection."
            className="h-full w-full resize-none bg-transparent p-2.5 font-mono text-[12.5px] leading-[1.55] text-[#E5E9F0] placeholder-[#434D60] focus:outline-none"
          />
        </div>

        {/* Result Telemetry & Export Bar */}
        <div className="flex h-8 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-3 text-[11px] select-none">
          <div className="flex items-center gap-3 tabular-nums">
            {activeTab?.error ? (
              <span className="inline-flex items-center gap-1.5 font-medium text-rose-400">
                <AlertCircle className="h-3.5 w-3.5" /> Query Error
              </span>
            ) : activeTab?.result ? (
              <>
                <span className="font-semibold text-emerald-400">
                  {activeTab.result.kind === 'rows'
                    ? `${activeTab.result.rows_returned} row${
                        activeTab.result.rows_returned === 1 ? '' : 's'
                      }${activeTab.result.truncated ? ` (capped at ${maxRows})` : ''}`
                    : `${activeTab.result.rows_affected} row${
                        activeTab.result.rows_affected === 1 ? '' : 's'
                      } affected`}
                </span>
                <span className="text-[#2A3344]">•</span>
                <span className="text-[#8B95A7]">{activeTab.result.duration_ms} ms</span>
                {activeTab.result.last_insert_id ? (
                  <>
                    <span className="text-[#2A3344]">•</span>
                    <span className="font-mono text-[#8B95A7]">
                      last_insert_id: {activeTab.result.last_insert_id}
                    </span>
                  </>
                ) : null}
              </>
            ) : (
              <span className="text-[#5C6678]">Ready</span>
            )}
          </div>

          {activeTab?.result?.kind === 'rows' && (activeTab.result.rows?.length || 0) > 0 && (
            <div className="flex items-center gap-1.5">
              <button
                onClick={copyResultsAsCSV}
                className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-2 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-emerald-500/40 hover:text-white"
              >
                {copiedExport === 'csv' ? (
                  <Check className="h-3 w-3 text-emerald-400" />
                ) : (
                  <FileSpreadsheet className="h-3 w-3 text-emerald-400" />
                )}
                {copiedExport === 'csv' ? 'Copied CSV' : 'Copy CSV'}
              </button>
              <button
                onClick={copyResultsAsJSON}
                className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-2 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-sky-500/40 hover:text-white"
              >
                {copiedExport === 'json' ? (
                  <Check className="h-3 w-3 text-emerald-400" />
                ) : (
                  <FileJson className="h-3 w-3 text-sky-400" />
                )}
                {copiedExport === 'json' ? 'Copied JSON' : 'Copy JSON'}
              </button>
            </div>
          )}
        </div>

        {/* Sticky Result Grid / Error Output */}
        <div className="flex-1 overflow-auto bg-[#0A0D12]">
          {activeTab?.error ? (
            <div className="m-4 rounded border border-rose-500/30 bg-rose-500/10 p-3.5 font-mono text-xs text-rose-200">
              {activeTab.error}
            </div>
          ) : !activeTab?.result ? (
            <div className="flex h-full items-center justify-center text-xs text-[#4E586B] select-none">
              Execute a query above or click any table in the Explorer to inspect rows.
            </div>
          ) : activeTab.result.kind === 'exec' ? (
            <div className="m-4 rounded border border-emerald-500/25 bg-emerald-500/8 p-4 text-xs text-emerald-200">
              <div className="font-semibold">Statement executed successfully.</div>
              <div className="mt-1 font-mono text-[11px] text-emerald-300/80">
                Rows affected: {activeTab.result.rows_affected} · Duration: {activeTab.result.duration_ms} ms
              </div>
            </div>
          ) : (
            <table className="w-full border-collapse text-left font-mono text-[11.5px]">
              <thead className="sticky top-0 z-10 border-b border-[#1E2430] bg-[#0F131A] text-[11px] font-semibold text-[#9AA5B8] select-none">
                <tr>
                  <th className="w-10 border-r border-[#181E29] px-2.5 py-1.5 text-right text-[10px] text-[#4B5568]">
                    #
                  </th>
                  {(activeTab.result.columns || []).map((col, idx) => (
                    <th
                      key={`${col}-${idx}`}
                      className="whitespace-nowrap border-r border-[#181E29] px-3 py-1.5"
                    >
                      <div className="flex items-center gap-1.5">
                        <span className="text-[#E5E9F0]">{col}</span>
                        {activeTab.result?.column_types?.[idx] && (
                          <span className="text-[9.5px] font-normal text-[#5C6678]">
                            {activeTab.result.column_types[idx]}
                          </span>
                        )}
                      </div>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y divide-[#141923]">
                {(activeTab.result.rows || []).length === 0 ? (
                  <tr>
                    <td
                      colSpan={(activeTab.result.columns?.length || 0) + 1}
                      className="px-4 py-10 text-center font-sans text-xs text-[#5C6678]"
                    >
                      Query returned 0 rows.
                    </td>
                  </tr>
                ) : (
                  (activeTab.result.rows || []).map((row, rIdx) => (
                    <tr key={rIdx} className="hover:bg-[#131823]">
                      <td className="border-r border-[#141923] px-2.5 py-1 text-right text-[10.5px] tabular-nums text-[#4B5568] select-none">
                        {rIdx + 1}
                      </td>
                      {row.map((cell, cIdx) => (
                        <td
                          key={cIdx}
                          className="max-w-[340px] truncate border-r border-[#141923] px-3 py-1 text-[#D8DEE9]"
                          title={cell === null ? 'NULL' : String(cell)}
                        >
                          {cell === null ? (
                            <span className="rounded bg-[#181E29] px-1 py-0.5 text-[10px] italic text-[#6E788C]">
                              NULL
                            </span>
                          ) : typeof cell === 'boolean' ? (
                            <span className="text-amber-300">{cell ? 'true' : 'false'}</span>
                          ) : typeof cell === 'number' ? (
                            <span className="text-sky-300">{cell}</span>
                          ) : (
                            String(cell)
                          )}
                        </td>
                      ))}
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          )}
        </div>
      </div>

      {/* Right Docked Table & Column Inspector */}
      {showSchemaDrawer && (
        <aside className="wb-panel flex w-[280px] shrink-0 flex-col border-l select-none">
          <div className="flex h-9 shrink-0 items-center justify-between border-b border-[#1E2430] px-3">
            <span className="text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C]">
              Schema Objects
            </span>
            <span className="font-mono text-[10.5px] text-sky-400">
              {activeTab?.database || '—'}
            </span>
          </div>

          {/* Table List */}
          <div className="max-h-[45%] overflow-y-auto border-b border-[#1E2430] p-1.5">
            {currentTables.length === 0 ? (
              <div className="p-3 text-center text-[11px] text-[#5C6678]">
                No tables in selected schema.
              </div>
            ) : (
              currentTables.map((tbl) => {
                const isInspected = inspectedTable === tbl.name;
                return (
                  <div
                    key={tbl.name}
                    className={`group flex items-center justify-between rounded px-2 py-1 text-[11.5px] ${
                      isInspected
                        ? 'bg-[#172030] text-[#F1F5F9]'
                        : 'text-[#9AA5B8] hover:bg-[#141923] hover:text-white'
                    }`}
                  >
                    <button
                      onClick={() => inspectTableColumns(activeTab.database, tbl.name)}
                      className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
                    >
                      <Table2 className="h-3 w-3 shrink-0 text-sky-400/80" />
                      <span className="truncate font-mono text-[11px]">{tbl.name}</span>
                    </button>
                    <button
                      onClick={() => {
                        const q = `SELECT * FROM \`${tbl.name}\` LIMIT 100;\n`;
                        updateActiveTab({ sql: q, title: tbl.name });
                        runQueryOnTab({ ...activeTab, sql: q, title: tbl.name }, q);
                      }}
                      title="Select top 100 rows"
                      className="ml-1 rounded bg-[#1A2230] px-1.5 py-0.5 text-[9.5px] font-medium text-emerald-300 opacity-0 group-hover:opacity-100"
                    >
                      Run
                    </button>
                  </div>
                );
              })
            )}
          </div>

          {/* Column Definitions for Selected Table */}
          <div className="flex h-7 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-3">
            <span className="text-[10px] font-semibold uppercase tracking-wider text-[#6E788C]">
              {inspectedTable ? `Columns · ${inspectedTable}` : 'Column Inspector'}
            </span>
          </div>

          <div className="flex-1 overflow-y-auto p-2">
            {loadingCols ? (
              <div className="p-2 text-[11px] text-[#5C6678]">Loading columns...</div>
            ) : columns.length === 0 ? (
              <div className="p-2 text-[11px] text-[#5C6678]">
                Click any table above to inspect columns, types, and primary keys.
              </div>
            ) : (
              <div className="space-y-1">
                {columns.map((col) => (
                  <div
                    key={col.name}
                    onClick={() => {
                      updateActiveTab({
                        sql: activeTab.sql
                          ? `${activeTab.sql.trimEnd()} \`${col.name}\``
                          : `SELECT \`${col.name}\` FROM \`${inspectedTable}\` LIMIT 100;`,
                      });
                    }}
                    title="Click to insert column name into editor"
                    className="flex cursor-pointer items-center justify-between rounded px-2 py-1 text-[11px] hover:bg-[#151B26]"
                  >
                    <span className="flex min-w-0 items-center gap-1.5">
                      {col.key === 'PRI' ? (
                        <KeyRound className="h-3 w-3 shrink-0 text-amber-400" />
                      ) : (
                        <span className="w-3 shrink-0" />
                      )}
                      <span className="truncate font-mono text-[#E5E9F0]">{col.name}</span>
                    </span>
                    <span className="ml-2 shrink-0 font-mono text-[10px] text-[#6E788C]">
                      {col.column_type}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>
        </aside>
      )}
    </div>
  );
}