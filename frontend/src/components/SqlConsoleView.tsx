import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Bookmark,
  Check,
  Columns3,
  Copy,
  Database,
  Download,
  Eye,
  FileCode2,
  FileJson,
  FileSpreadsheet,
  History,
  KeyRound,
  Loader2,
  Play,
  Plus,
  Search,
  Star,
  Table2,
  Terminal,
  Trash2,
  Wand2,
  X,
} from 'lucide-react';
import { vaultAPI } from '../api/vault';
import type {
  ColumnInfo,
  DatabaseInfo,
  QueryHistoryEntry,
  QueryResult,
  StatementResult,
  TableInfo,
} from '../types';

export interface QueryTab {
  id: string;
  title: string;
  database: string;
  sql: string;
  result: QueryResult | null;
  selectedStmtIdx: number;
  error: string | null;
}

interface InspectedCell {
  column: string;
  columnType: string;
  rowIndex: number;
  value: any;
}

interface CompletionItem {
  label: string;
  insertText: string;
  kind: 'table' | 'column' | 'database' | 'keyword';
  detail: string;
  isPrimaryKey?: boolean;
}

type SidePanelMode = 'schema' | 'history' | 'saved';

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

const SQL_KEYWORDS = [
  'SELECT',
  'DISTINCT',
  'FROM',
  'WHERE',
  'AND',
  'OR',
  'NOT',
  'IN',
  'IS NULL',
  'IS NOT NULL',
  'LIKE',
  'BETWEEN',
  'EXISTS',
  'INNER JOIN',
  'LEFT JOIN',
  'RIGHT JOIN',
  'CROSS JOIN',
  'ON',
  'USING',
  'GROUP BY',
  'HAVING',
  'ORDER BY',
  'ASC',
  'DESC',
  'LIMIT',
  'OFFSET',
  'UNION',
  'UNION ALL',
  'INSERT INTO',
  'VALUES',
  'UPDATE',
  'SET',
  'DELETE FROM',
  'CREATE TABLE',
  'ALTER TABLE',
  'DROP TABLE',
  'SHOW TABLES',
  'SHOW DATABASES',
  'SHOW CREATE TABLE',
  'DESCRIBE',
  'EXPLAIN',
  'EXPLAIN FORMAT=JSON',
  'WITH',
  'CASE WHEN',
  'COUNT(*)',
  'SUM(',
  'AVG(',
  'MIN(',
  'MAX(',
  'COALESCE(',
  'IFNULL(',
  'CONCAT(',
  'DATE_FORMAT(',
  'NOW()',
  'JSON_EXTRACT(',
];

const FORMATTER_UPPER_WORDS = new Set([
  'SELECT',
  'DISTINCT',
  'FROM',
  'WHERE',
  'AND',
  'OR',
  'NOT',
  'IN',
  'IS',
  'NULL',
  'LIKE',
  'ILIKE',
  'BETWEEN',
  'EXISTS',
  'JOIN',
  'INNER',
  'LEFT',
  'RIGHT',
  'OUTER',
  'CROSS',
  'ON',
  'USING',
  'GROUP',
  'BY',
  'HAVING',
  'ORDER',
  'ASC',
  'DESC',
  'LIMIT',
  'OFFSET',
  'UNION',
  'ALL',
  'INSERT',
  'INTO',
  'VALUES',
  'UPDATE',
  'SET',
  'DELETE',
  'CREATE',
  'TABLE',
  'ALTER',
  'DROP',
  'TRUNCATE',
  'SHOW',
  'TABLES',
  'DATABASES',
  'DESCRIBE',
  'EXPLAIN',
  'WITH',
  'AS',
  'CASE',
  'WHEN',
  'THEN',
  'ELSE',
  'END',
  'COUNT',
  'SUM',
  'AVG',
  'MIN',
  'MAX',
  'COALESCE',
  'IFNULL',
  'NOW',
]);

function formatSQL(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return raw;

  // Tokenize preserving strings, backticks, and comments intact.
  const tokenRegex =
    /('(?:\\.|''|[^'])*'|"(?:\\.|""|[^"])*"|`(?:``|[^`])*`|--[^\n]*|#[^\n]*|\/\*[\s\S]*?\*\/|[(),;=<>!+-/*]+|\s+|[A-Za-z_][A-Za-z0-9_$]*|\d+(?:\.\d+)?)/g;
  const rawTokens = trimmed.match(tokenRegex) || [];

  const tokens: { type: 'ws' | 'comment' | 'quoted' | 'word' | 'punct'; text: string }[] = [];
  for (const t of rawTokens) {
    if (/^\s+$/.test(t)) {
      tokens.push({ type: 'ws', text: ' ' });
    } else if (t.startsWith('--') || t.startsWith('#') || t.startsWith('/*')) {
      tokens.push({ type: 'comment', text: t });
    } else if (t.startsWith("'") || t.startsWith('"') || t.startsWith('`')) {
      tokens.push({ type: 'quoted', text: t });
    } else if (/^[A-Za-z_][A-Za-z0-9_$]*$/.test(t)) {
      const up = t.toUpperCase();
      tokens.push({
        type: 'word',
        text: FORMATTER_UPPER_WORDS.has(up) ? up : t,
      });
    } else {
      tokens.push({ type: 'punct', text: t });
    }
  }

  // Collapse whitespace tokens and inspect meaningful tokens
  const meaningful = tokens.filter((t) => t.type !== 'ws');
  const out: string[] = [];
  let depth = 0;

  const newlineWithIndent = (extraIndent = 0) => {
    out.push('\n' + '  '.repeat(Math.max(0, depth + extraIndent)));
  };

  for (let i = 0; i < meaningful.length; i++) {
    const cur = meaningful[i];
    const prev = i > 0 ? meaningful[i - 1] : null;
    const next = i + 1 < meaningful.length ? meaningful[i + 1] : null;
    const next2 = i + 2 < meaningful.length ? meaningful[i + 2] : null;

    if (cur.type === 'comment') {
      if (out.length > 0 && !out[out.length - 1].endsWith('\n')) {
        out.push(' ');
      }
      out.push(cur.text);
      newlineWithIndent();
      continue;
    }

    if (cur.text === '(') {
      if (prev && prev.type === 'word' && !FORMATTER_UPPER_WORDS.has(prev.text)) {
        // Function call like COUNT( or JSON_EXTRACT( — no space before (
      } else if (out.length > 0 && !out[out.length - 1].endsWith('\n') && !out[out.length - 1].endsWith('(')) {
        out.push(' ');
      }
      out.push('(');
      depth++;
      continue;
    }

    if (cur.text === ')') {
      depth = Math.max(0, depth - 1);
      out.push(')');
      continue;
    }

    if (cur.text === ',') {
      out.push(',');
      if (depth === 0) {
        newlineWithIndent(1);
      } else {
        out.push(' ');
      }
      continue;
    }

    if (cur.text === ';') {
      out.push(';');
      if (i + 1 < meaningful.length) {
        out.push('\n\n');
      }
      continue;
    }

    if (cur.type === 'word' && depth === 0) {
      const w = cur.text;
      // Multi-word major clauses
      if (
        (w === 'INNER' || w === 'LEFT' || w === 'RIGHT' || w === 'CROSS' || w === 'FULL') &&
        next?.text === 'JOIN'
      ) {
        if (out.length > 0) newlineWithIndent();
        out.push(`${w} JOIN`);
        i++;
        continue;
      }
      if ((w === 'GROUP' || w === 'ORDER') && next?.text === 'BY') {
        if (out.length > 0) newlineWithIndent();
        out.push(`${w} BY`);
        i++;
        continue;
      }
      if (w === 'UNION' && next?.text === 'ALL') {
        if (out.length > 0) newlineWithIndent();
        out.push('UNION ALL');
        i++;
        continue;
      }
      if ((w === 'INSERT' && next?.text === 'INTO') || (w === 'DELETE' && next?.text === 'FROM')) {
        if (out.length > 0) newlineWithIndent();
        out.push(`${w} ${next.text}`);
        i++;
        continue;
      }
      if (
        w === 'SELECT' ||
        w === 'FROM' ||
        w === 'WHERE' ||
        w === 'JOIN' ||
        w === 'HAVING' ||
        w === 'LIMIT' ||
        w === 'OFFSET' ||
        w === 'UNION' ||
        w === 'UPDATE' ||
        w === 'SET' ||
        w === 'VALUES'
      ) {
        if (out.length > 0) newlineWithIndent();
        out.push(w);
        if (w === 'SELECT' && next?.text === 'DISTINCT') {
          out.push(' DISTINCT');
          i++;
        }
        continue;
      }
      if (w === 'AND' || w === 'OR') {
        // Keep BETWEEN x AND y on one line
        const prev2 = i >= 2 ? meaningful[i - 2] : null;
        if (w === 'AND' && prev2?.text === 'BETWEEN') {
          out.push(' AND');
          continue;
        }
        newlineWithIndent(1);
        out.push(w);
        continue;
      }
    }

    const noSpaceBefore =
      out.length === 0 ||
      out[out.length - 1].endsWith('\n') ||
      out[out.length - 1].endsWith(' ') ||
      out[out.length - 1].endsWith('(') ||
      cur.text === '.';
    const noSpaceAfterPrev = prev?.text === '.';

    if (!noSpaceBefore && !noSpaceAfterPrev && !(cur.text === '*' && prev?.text === '.')) {
      out.push(' ');
    }
    out.push(cur.text);
    void next2;
  }

  return out.join('').trim() + '\n';
}

function extractReferencedTables(sql: string): string[] {
  const found = new Set<string>();
  const regex = /\b(?:FROM|JOIN|UPDATE|INTO|DESCRIBE|DESC)\s+`?([A-Za-z0-9_]+)`?/gi;
  let match: RegExpExecArray | null;
  while ((match = regex.exec(sql)) !== null) {
    if (match[1]) {
      found.add(match[1]);
    }
  }
  return Array.from(found);
}

function extractPrimaryTableForExport(sql: string): string {
  const match = /\bFROM\s+`?([A-Za-z0-9_]+)`?/i.exec(sql);
  return match?.[1] || 'exported_rows';
}

function toSQLLiteral(val: any): string {
  if (val === null || val === undefined) return 'NULL';
  if (typeof val === 'number') return Number.isFinite(val) ? String(val) : 'NULL';
  if (typeof val === 'boolean') return val ? '1' : '0';
  const s = String(val);
  if (s.startsWith('0x') && /^0x[0-9A-Fa-f]+$/.test(s)) {
    return s;
  }
  const escaped = s
    .replace(/\\/g, '\\\\')
    .replace(/'/g, "\\'")
    .replace(/\n/g, '\\n')
    .replace(/\r/g, '\\r')
    .replace(/\t/g, '\\t');
  return `'${escaped}'`;
}

function tryPrettyJSON(value: any): { isJSON: boolean; formatted: string } {
  if (typeof value !== 'string') {
    return { isJSON: false, formatted: String(value) };
  }
  const trimmed = value.trim();
  if (
    (trimmed.startsWith('{') && trimmed.endsWith('}')) ||
    (trimmed.startsWith('[') && trimmed.endsWith(']'))
  ) {
    try {
      const parsed = JSON.parse(trimmed);
      return { isJSON: true, formatted: JSON.stringify(parsed, null, 2) };
    } catch {
      return { isJSON: false, formatted: value };
    }
  }
  return { isJSON: false, formatted: value };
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
      selectedStmtIdx: 0,
      error: null,
    },
  ]);
  const [activeTabId, setActiveTabId] = useState<string>('tab-1');
  const [maxRows, setMaxRows] = useState<number>(500);
  const [running, setRunning] = useState<boolean>(false);
  const [statusFeedback, setStatusFeedback] = useState<string | null>(null);

  // Right docked drawer state
  const [showSideDrawer, setShowSideDrawer] = useState<boolean>(true);
  const [sideMode, setSideMode] = useState<SidePanelMode>('schema');

  // Schema & column inspector state
  const [inspectedTable, setInspectedTable] = useState<string>('');
  const [columns, setColumns] = useState<ColumnInfo[]>([]);
  const [loadingCols, setLoadingCols] = useState<boolean>(false);
  const [columnsCache, setColumnsCache] = useState<Record<string, ColumnInfo[]>>({});

  // Autocomplete popup state
  const [acOpen, setAcOpen] = useState<boolean>(false);
  const [acItems, setAcItems] = useState<CompletionItem[]>([]);
  const [acIndex, setAcIndex] = useState<number>(0);
  const [acReplaceStart, setAcReplaceStart] = useState<number>(0);
  const [acReplaceEnd, setAcReplaceEnd] = useState<number>(0);

  // History & saved snippets state
  const [historyItems, setHistoryItems] = useState<QueryHistoryEntry[]>([]);
  const [historyFilter, setHistoryFilter] = useState<string>('');
  const [loadingHistory, setLoadingHistory] = useState<boolean>(false);

  // Cell payload inspector state
  const [inspectedCell, setInspectedCell] = useState<InspectedCell | null>(null);
  const [prettyCellJSON, setPrettyCellJSON] = useState<boolean>(true);

  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const activeTab = tabs.find((t) => t.id === activeTabId) || tabs[0];

  const showTransientFeedback = (msg: string) => {
    setStatusFeedback(msg);
    setTimeout(() => {
      setStatusFeedback((prev) => (prev === msg ? null : prev));
    }, 2200);
  };

  const loadHistory = async () => {
    setLoadingHistory(true);
    try {
      const items = await vaultAPI.listQueryHistory(activeConn, false, 150);
      setHistoryItems(items || []);
    } catch {
      setHistoryItems([]);
    } finally {
      setLoadingHistory(false);
    }
  };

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
    setColumnsCache({});
  }, [activeConn, databases]);

  useEffect(() => {
    loadHistory();
  }, [activeConn]);

  // Load tables for active tab's database
  useEffect(() => {
    if (!activeConn || !activeTab?.database) return;
    if (!tablesByDB[activeTab.database]) {
      onEnsureTablesLoaded(activeConn, activeTab.database);
    }
  }, [activeConn, activeTab?.database]);

  // Background-fetch column schemas for tables referenced in the current query so autocomplete has column info ready
  useEffect(() => {
    if (!activeConn || !activeTab?.database || !activeTab?.sql) return;
    const dbName = activeTab.database;
    const knownTables = new Set((tablesByDB[dbName] || []).map((t) => t.name.toLowerCase()));
    if (knownTables.size === 0) return;

    const referenced = extractReferencedTables(activeTab.sql);
    for (const refTbl of referenced) {
      const matchedTable = (tablesByDB[dbName] || []).find(
        (t) => t.name.toLowerCase() === refTbl.toLowerCase()
      );
      if (!matchedTable) continue;
      const cacheKey = `${activeConn}:${dbName}.${matchedTable.name}`;
      if (!columnsCache[cacheKey]) {
        vaultAPI
          .describeTable(activeConn, dbName, matchedTable.name)
          .then((cols) => {
            if (cols) {
              setColumnsCache((prev) => ({ ...prev, [cacheKey]: cols }));
            }
          })
          .catch(() => {});
      }
    }
  }, [activeConn, activeTab?.database, activeTab?.sql, tablesByDB]);

  const updateActiveTab = (patch: Partial<QueryTab>) => {
    setTabs((prev) => prev.map((t) => (t.id === activeTab.id ? { ...t, ...patch } : t)));
  };

  const runQueryOnTab = async (tab: QueryTab, overrideSQL?: string) => {
    if (!activeConn) return;
    const rawSQL = (overrideSQL ?? tab.sql).trim();
    if (!rawSQL) return;

    setAcOpen(false);
    setRunning(true);
    setInspectedCell(null);
    setTabs((prev) => prev.map((t) => (t.id === tab.id ? { ...t, error: null } : t)));

    try {
      const res = await vaultAPI.executeQuery(activeConn, {
        database: tab.database || undefined,
        sql: rawSQL,
        max_rows: maxRows,
      });

      const stmts = res.statements || [];
      let defaultIdx = Math.max(0, stmts.length - 1);
      for (let i = stmts.length - 1; i >= 0; i--) {
        if (stmts[i].kind === 'rows') {
          defaultIdx = i;
          break;
        }
      }

      setTabs((prev) =>
        prev.map((t) =>
          t.id === tab.id
            ? {
                ...t,
                database: res.active_database || t.database,
                result: res,
                selectedStmtIdx: defaultIdx,
                error: null,
              }
            : t
        )
      );
      await loadHistory();
    } catch (err: any) {
      setTabs((prev) => prev.map((t) => (t.id === tab.id ? { ...t, error: String(err) } : t)));
      await loadHistory();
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
      selectedStmtIdx: 0,
      error: null,
    };
    setTabs((prev) => [...prev, newTab]);
    setActiveTabId(newId);
    setSideMode('schema');
    inspectTableColumns(externalQueryTrigger.database, externalQueryTrigger.tableName);
    if (externalQueryTrigger.autoRun) {
      runQueryOnTab(newTab, externalQueryTrigger.sql);
    }
  }, [externalQueryTrigger?.seq]);

  const inspectTableColumns = async (dbName: string, tableName: string) => {
    if (!activeConn || !dbName || !tableName) return;
    setInspectedTable(tableName);
    const cacheKey = `${activeConn}:${dbName}.${tableName}`;
    if (columnsCache[cacheKey]) {
      setColumns(columnsCache[cacheKey]);
      return;
    }
    setLoadingCols(true);
    try {
      const cols = await vaultAPI.describeTable(activeConn, dbName, tableName);
      const safeCols = cols || [];
      setColumns(safeCols);
      setColumnsCache((prev) => ({ ...prev, [cacheKey]: safeCols }));
    } catch {
      setColumns([]);
    } finally {
      setLoadingCols(false);
    }
  };

  // Compute schema-aware autocomplete candidates for current cursor position
  const updateAutocomplete = (sqlText: string, cursorPos: number, forceOpen = false) => {
    const beforeCursor = sqlText.slice(0, cursorPos);
    const match = /(?:`?([A-Za-z0-9_]+)`?\.)?`?([A-Za-z0-9_]*)$/.exec(beforeCursor);
    if (!match) {
      setAcOpen(false);
      return;
    }

    const qualifier = match[1] || '';
    const partial = match[2] || '';
    const partialLower = partial.toLowerCase();

    if (!forceOpen && !qualifier && partial.length < 2) {
      setAcOpen(false);
      return;
    }

    const dbName = activeTab?.database || '';
    const activeTables = dbName ? tablesByDB[dbName] || [] : [];
    const candidates: CompletionItem[] = [];

    if (qualifier) {
      // Qualified: table.column OR database.table
      const matchedTable = activeTables.find(
        (t) => t.name.toLowerCase() === qualifier.toLowerCase()
      );
      if (matchedTable) {
        const cacheKey = `${activeConn}:${dbName}.${matchedTable.name}`;
        const cols = columnsCache[cacheKey] || (inspectedTable === matchedTable.name ? columns : []);
        for (const c of cols) {
          if (!partialLower || c.name.toLowerCase().includes(partialLower)) {
            candidates.push({
              label: c.name,
              insertText: c.name,
              kind: 'column',
              detail: `${matchedTable.name} · ${c.column_type}`,
              isPrimaryKey: c.key === 'PRI',
            });
          }
        }
      } else {
        const dbTables = tablesByDB[qualifier] || [];
        for (const t of dbTables) {
          if (!partialLower || t.name.toLowerCase().includes(partialLower)) {
            candidates.push({
              label: t.name,
              insertText: t.name,
              kind: 'table',
              detail: `${qualifier} · ${t.engine || 'Table'}`,
            });
          }
        }
      }
    } else {
      // Unqualified: columns from referenced/inspected tables, tables in active DB, databases, and SQL keywords
      const seen = new Set<string>();
      const referencedTables = new Set(
        extractReferencedTables(sqlText).map((t) => t.toLowerCase())
      );
      if (inspectedTable) {
        referencedTables.add(inspectedTable.toLowerCase());
      }

      for (const tbl of activeTables) {
        if (!referencedTables.has(tbl.name.toLowerCase())) continue;
        const cacheKey = `${activeConn}:${dbName}.${tbl.name}`;
        const cols = columnsCache[cacheKey] || (inspectedTable === tbl.name ? columns : []);
        for (const c of cols) {
          if (!partialLower || c.name.toLowerCase().includes(partialLower)) {
            const key = `col:${c.name}`;
            if (seen.has(key)) continue;
            seen.add(key);
            candidates.push({
              label: c.name,
              insertText: c.name,
              kind: 'column',
              detail: `${tbl.name} · ${c.column_type}`,
              isPrimaryKey: c.key === 'PRI',
            });
          }
        }
      }

      for (const tbl of activeTables) {
        if (!partialLower || tbl.name.toLowerCase().includes(partialLower)) {
          candidates.push({
            label: tbl.name,
            insertText: tbl.name,
            kind: 'table',
            detail: `${tbl.engine || 'Table'} · ~${tbl.row_estimate.toLocaleString()} rows`,
          });
        }
      }

      for (const db of databases) {
        if (!partialLower || db.name.toLowerCase().includes(partialLower)) {
          candidates.push({
            label: db.name,
            insertText: db.name,
            kind: 'database',
            detail: `Schema (${db.table_count} tables)`,
          });
        }
      }

      for (const kw of SQL_KEYWORDS) {
        if (!partialLower || kw.toLowerCase().startsWith(partialLower)) {
          candidates.push({
            label: kw,
            insertText: kw,
            kind: 'keyword',
            detail: 'SQL',
          });
        }
      }
    }

    if (candidates.length === 0) {
      setAcOpen(false);
      return;
    }

    setAcItems(candidates.slice(0, 12));
    setAcIndex(0);
    setAcReplaceStart(cursorPos - partial.length);
    setAcReplaceEnd(cursorPos);
    setAcOpen(true);
  };

  const applyCompletion = (item: CompletionItem) => {
    const el = textareaRef.current;
    if (!el || !activeTab) return;
    const nextSQL =
      activeTab.sql.slice(0, acReplaceStart) + item.insertText + activeTab.sql.slice(acReplaceEnd);
    const nextCursor = acReplaceStart + item.insertText.length;
    updateActiveTab({ sql: nextSQL });
    setAcOpen(false);
    requestAnimationFrame(() => {
      el.focus();
      el.selectionStart = el.selectionEnd = nextCursor;
    });
  };

  const handleFormatSQL = () => {
    if (!activeTab?.sql.trim()) return;
    updateActiveTab({ sql: formatSQL(activeTab.sql) });
    setAcOpen(false);
    showTransientFeedback('Formatted SQL');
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
        selectedStmtIdx: 0,
        error: null,
      },
    ]);
    setActiveTabId(id);
  };

  const closeTab = (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    if (tabs.length === 1) {
      updateActiveTab({
        sql: '',
        result: null,
        selectedStmtIdx: 0,
        error: null,
        title: 'Query 1',
      });
      return;
    }
    const idx = tabs.findIndex((t) => t.id === id);
    const nextTabs = tabs.filter((t) => t.id !== id);
    setTabs(nextTabs);
    if (activeTabId === id) {
      setActiveTabId(nextTabs[Math.max(0, idx - 1)].id);
    }
  };

  // Active statement view (supports single and multi-statement results)
  const statements = activeTab?.result?.statements || [];
  const activeStatement: StatementResult | null = useMemo(() => {
    if (!activeTab?.result) return null;
    if (statements.length > 0) {
      return statements[activeTab.selectedStmtIdx] || statements[statements.length - 1];
    }
    return {
      index: 1,
      statement: activeTab.result.executed_sql,
      kind: activeTab.result.kind,
      columns: activeTab.result.columns,
      column_types: activeTab.result.column_types,
      rows: activeTab.result.rows,
      rows_returned: activeTab.result.rows_returned,
      truncated: activeTab.result.truncated,
      rows_affected: activeTab.result.rows_affected,
      last_insert_id: activeTab.result.last_insert_id,
      duration_ms: activeTab.result.duration_ms,
    };
  }, [activeTab?.result, activeTab?.selectedStmtIdx]);

  const buildCSVContent = (): string | null => {
    if (!activeStatement || activeStatement.kind !== 'rows' || !activeStatement.columns || !activeStatement.rows) {
      return null;
    }
    const esc = (val: any) => {
      if (val === null || val === undefined) return '';
      const s = String(val);
      if (s.includes(',') || s.includes('"') || s.includes('\n')) {
        return `"${s.replace(/"/g, '""')}"`;
      }
      return s;
    };
    return [
      activeStatement.columns.map(esc).join(','),
      ...activeStatement.rows.map((row) => row.map(esc).join(',')),
    ].join('\n');
  };

  const buildJSONContent = (): string | null => {
    if (!activeStatement || activeStatement.kind !== 'rows' || !activeStatement.columns || !activeStatement.rows) {
      return null;
    }
    const objects = activeStatement.rows.map((row) => {
      const obj: Record<string, any> = {};
      activeStatement.columns!.forEach((col, i) => {
        obj[col] = row[i];
      });
      return obj;
    });
    return JSON.stringify(objects, null, 2);
  };

  const buildSQLInsertContent = (): string | null => {
    if (!activeStatement || activeStatement.kind !== 'rows' || !activeStatement.columns || !activeStatement.rows) {
      return null;
    }
    const tableName = extractPrimaryTableForExport(activeStatement.statement);
    const quotedCols = activeStatement.columns
      .map((c) => `\`${c.replace(/`/g, '``')}\``)
      .join(', ');
    const lines = activeStatement.rows.map((row) => {
      const vals = row.map(toSQLLiteral).join(', ');
      return `INSERT INTO \`${tableName.replace(/`/g, '``')}\` (${quotedCols}) VALUES (${vals});`;
    });
    return lines.join('\n') + '\n';
  };

  const copyResultsAsCSV = async () => {
    const csv = buildCSVContent();
    if (!csv) return;
    await navigator.clipboard.writeText(csv);
    showTransientFeedback('Copied CSV');
  };

  const copyResultsAsJSON = async () => {
    const json = buildJSONContent();
    if (!json) return;
    await navigator.clipboard.writeText(json);
    showTransientFeedback('Copied JSON');
  };

  const exportResultsToFile = async (ext: 'csv' | 'json' | 'sql') => {
    const content =
      ext === 'csv'
        ? buildCSVContent()
        : ext === 'json'
        ? buildJSONContent()
        : buildSQLInsertContent();
    if (!content) return;

    const baseTable = extractPrimaryTableForExport(activeStatement?.statement || '');
    const stamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19);
    const savedPath = await vaultAPI.saveQueryExportFile(`${baseTable}_${stamp}.${ext}`, content);
    if (savedPath) {
      const shortName = savedPath.split(/[\\/]/).pop() || savedPath;
      showTransientFeedback(`Saved ${shortName}`);
    }
  };

  const filteredHistory = useMemo(() => {
    const q = historyFilter.trim().toLowerCase();
    return historyItems.filter((item) => {
      if (sideMode === 'saved' && !item.saved) return false;
      if (!q) return true;
      return (
        item.sql.toLowerCase().includes(q) ||
        (item.title || '').toLowerCase().includes(q) ||
        (item.database || '').toLowerCase().includes(q)
      );
    });
  }, [historyItems, historyFilter, sideMode]);

  const currentTables = activeTab?.database ? tablesByDB[activeTab.database] || [] : [];
  const lineCount = Math.max((activeTab?.sql || '').split('\n').length, 6);

  const inspectedJSON = useMemo(
    () => (inspectedCell ? tryPrettyJSON(inspectedCell.value) : { isJSON: false, formatted: '' }),
    [inspectedCell]
  );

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

          {/* Query Execution & Formatting Controls */}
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
              title="Maximum rows fetched per statement"
              className="rounded border border-[#222937] bg-[#11151C] px-2 py-0.5 font-mono text-[11px] text-[#9AA5B8] focus:outline-none"
            >
              <option value={100}>Limit 100</option>
              <option value={500}>Limit 500</option>
              <option value={1000}>Limit 1,000</option>
              <option value={5000}>Limit 5,000</option>
            </select>

            <button
              onClick={handleFormatSQL}
              title={`Format SQL (${modKey}Shift+F)`}
              className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#11151C] px-2 py-1 text-[11px] text-[#CBD5E1] hover:border-sky-500/40 hover:text-white"
            >
              <Wand2 className="h-3 w-3 text-sky-400" />
              Format
            </button>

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
              onClick={() => setShowSideDrawer((v) => !v)}
              title="Toggle Schema, History & Snippets drawer"
              className={`rounded border p-1 ${
                showSideDrawer
                  ? 'border-sky-500/40 bg-sky-500/15 text-sky-300'
                  : 'border-[#222937] bg-[#11151C] text-[#7A8499] hover:text-white'
              }`}
            >
              <Columns3 className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        {/* SQL Code Editor Pane + Schema Autocomplete Popup */}
        <div className="relative flex h-[200px] shrink-0 border-b border-[#1E2430] bg-[#080B0F]">
          <div className="w-10 shrink-0 border-r border-[#161C26] bg-[#0B0E14] py-2.5 pr-2 text-right font-mono text-[11px] leading-[1.55] text-[#4B5568] select-none">
            {Array.from({ length: lineCount }).map((_, idx) => (
              <div key={idx}>{idx + 1}</div>
            ))}
          </div>

          <textarea
            ref={textareaRef}
            spellCheck={false}
            value={activeTab?.sql || ''}
            onChange={(e) => {
              const val = e.target.value;
              const pos = e.target.selectionStart ?? val.length;
              updateActiveTab({ sql: val });
              updateAutocomplete(val, pos, false);
            }}
            onClick={(e) => {
              const el = e.currentTarget;
              updateAutocomplete(el.value, el.selectionStart ?? el.value.length, false);
            }}
            onBlur={() => {
              setTimeout(() => setAcOpen(false), 140);
            }}
            onKeyDown={(e) => {
              if (e.ctrlKey && e.code === 'Space') {
                e.preventDefault();
                const el = e.currentTarget;
                updateAutocomplete(el.value, el.selectionStart ?? el.value.length, true);
                return;
              }

              if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === 'f') {
                e.preventDefault();
                handleFormatSQL();
                return;
              }

              if (acOpen && acItems.length > 0) {
                if (e.key === 'ArrowDown') {
                  e.preventDefault();
                  setAcIndex((prev) => (prev + 1) % acItems.length);
                  return;
                }
                if (e.key === 'ArrowUp') {
                  e.preventDefault();
                  setAcIndex((prev) => (prev - 1 + acItems.length) % acItems.length);
                  return;
                }
                if (e.key === 'Tab' || (e.key === 'Enter' && !e.ctrlKey && !e.metaKey)) {
                  e.preventDefault();
                  applyCompletion(acItems[acIndex]);
                  return;
                }
                if (e.key === 'Escape') {
                  e.preventDefault();
                  setAcOpen(false);
                  return;
                }
              }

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
            placeholder="-- Run single queries or semicolon-separated scripts. Press Ctrl+Space for schema autocomplete or Ctrl+Shift+F to format."
            className="h-full w-full resize-none bg-transparent p-2.5 font-mono text-[12.5px] leading-[1.55] text-[#E5E9F0] placeholder-[#434D60] focus:outline-none"
          />

          {/* Schema-Aware Autocomplete Popover */}
          {acOpen && acItems.length > 0 && (
            <div className="absolute bottom-2 left-12 z-30 w-[340px] overflow-hidden rounded-md border border-[#2A3446] bg-[#10141D] shadow-2xl">
              <div className="flex items-center justify-between border-b border-[#1C2230] bg-[#0B0E14] px-2.5 py-1 text-[9.5px] text-[#6E788C] select-none">
                <span>SCHEMA AUTOCOMPLETE</span>
                <span>Tab / Enter to insert · Esc</span>
              </div>
              <div className="max-h-[155px] overflow-y-auto py-1">
                {acItems.map((item, idx) => {
                  const selected = idx === acIndex;
                  return (
                    <button
                      key={`${item.kind}-${item.label}-${idx}`}
                      type="button"
                      onMouseDown={(e) => {
                        e.preventDefault();
                        applyCompletion(item);
                      }}
                      className={`flex w-full items-center justify-between gap-2 px-2.5 py-1 text-left text-[11px] ${
                        selected
                          ? 'bg-sky-500/20 text-[#F1F5F9]'
                          : 'text-[#CBD5E1] hover:bg-[#161D2B]'
                      }`}
                    >
                      <span className="flex min-w-0 items-center gap-1.5">
                        {item.kind === 'table' ? (
                          <Table2 className="h-3 w-3 shrink-0 text-sky-400" />
                        ) : item.kind === 'column' ? (
                          item.isPrimaryKey ? (
                            <KeyRound className="h-3 w-3 shrink-0 text-amber-400" />
                          ) : (
                            <Columns3 className="h-3 w-3 shrink-0 text-emerald-400" />
                          )
                        ) : item.kind === 'database' ? (
                          <Database className="h-3 w-3 shrink-0 text-purple-400" />
                        ) : (
                          <span className="inline-block w-3 shrink-0 text-center font-mono text-[9px] font-bold text-[#6E788C]">
                            K
                          </span>
                        )}
                        <span className="truncate font-mono">{item.label}</span>
                      </span>
                      <span className="shrink-0 font-mono text-[9.5px] text-[#6E788C]">
                        {item.detail}
                      </span>
                    </button>
                  );
                })}
              </div>
            </div>
          )}
        </div>

        {/* Result Telemetry & Export Bar */}
        <div className="flex h-8 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-3 text-[11px] select-none">
          <div className="flex items-center gap-3 tabular-nums">
            {activeTab?.error ? (
              <span className="inline-flex items-center gap-1.5 font-medium text-rose-400">
                <AlertCircle className="h-3.5 w-3.5" /> Query Error
              </span>
            ) : activeStatement ? (
              <>
                <span className="font-semibold text-emerald-400">
                  {activeStatement.kind === 'rows'
                    ? `${activeStatement.rows_returned} row${
                        activeStatement.rows_returned === 1 ? '' : 's'
                      }${activeStatement.truncated ? ` (capped at ${maxRows})` : ''}`
                    : `${activeStatement.rows_affected} row${
                        activeStatement.rows_affected === 1 ? '' : 's'
                      } affected`}
                </span>
                <span className="text-[#2A3344]">•</span>
                <span className="text-[#8B95A7]">{activeTab.result?.duration_ms} ms</span>
                {statements.length > 1 && (
                  <>
                    <span className="text-[#2A3344]">•</span>
                    <span className="text-sky-300">{statements.length} statements</span>
                  </>
                )}
                {activeStatement.last_insert_id ? (
                  <>
                    <span className="text-[#2A3344]">•</span>
                    <span className="font-mono text-[#8B95A7]">
                      last_insert_id: {activeStatement.last_insert_id}
                    </span>
                  </>
                ) : null}
              </>
            ) : (
              <span className="text-[#5C6678]">Ready</span>
            )}

            {statusFeedback && (
              <>
                <span className="text-[#2A3344]">•</span>
                <span className="inline-flex items-center gap-1 font-medium text-sky-300">
                  <Check className="h-3 w-3 text-emerald-400" /> {statusFeedback}
                </span>
              </>
            )}
          </div>

          {activeStatement?.kind === 'rows' && (activeStatement.rows?.length || 0) > 0 && (
            <div className="flex items-center gap-1.5">
              <button
                onClick={copyResultsAsCSV}
                title="Copy CSV to clipboard"
                className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-2 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-emerald-500/40 hover:text-white"
              >
                <FileSpreadsheet className="h-3 w-3 text-emerald-400" />
                Copy CSV
              </button>
              <button
                onClick={copyResultsAsJSON}
                title="Copy JSON to clipboard"
                className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-2 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-sky-500/40 hover:text-white"
              >
                <FileJson className="h-3 w-3 text-sky-400" />
                Copy JSON
              </button>

              <span className="mx-0.5 text-[#222937]">|</span>

              <button
                onClick={() => exportResultsToFile('csv')}
                title="Save results as .csv file"
                className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-2 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-emerald-500/40 hover:text-white"
              >
                <Download className="h-3 w-3 text-emerald-400" />
                .csv
              </button>
              <button
                onClick={() => exportResultsToFile('json')}
                title="Save results as .json file"
                className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-2 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-sky-500/40 hover:text-white"
              >
                <Download className="h-3 w-3 text-sky-400" />
                .json
              </button>
              <button
                onClick={() => exportResultsToFile('sql')}
                title="Save results as .sql INSERT statements"
                className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-2 py-0.5 text-[10.5px] text-[#CBD5E1] hover:border-amber-500/40 hover:text-white"
              >
                <FileCode2 className="h-3 w-3 text-amber-400" />
                .sql
              </button>
            </div>
          )}
        </div>

        {/* Multi-Statement Result Switcher Strip */}
        {statements.length > 1 && (
          <div className="flex h-7 shrink-0 items-center gap-1.5 overflow-x-auto border-b border-[#1E2430] bg-[#0B0E14] px-3 select-none">
            {statements.map((st, idx) => {
              const isSel = idx === activeTab.selectedStmtIdx;
              const preview = st.statement.replace(/\s+/g, ' ').slice(0, 28);
              return (
                <button
                  key={`${st.index}-${idx}`}
                  onClick={() => {
                    setInspectedCell(null);
                    updateActiveTab({ selectedStmtIdx: idx });
                  }}
                  className={`inline-flex items-center gap-1.5 rounded px-2 py-0.5 font-mono text-[10.5px] ${
                    isSel
                      ? 'bg-[#1A2436] font-semibold text-sky-300'
                      : 'text-[#7A8499] hover:bg-[#141923] hover:text-[#CBD5E1]'
                  }`}
                >
                  <span>#{st.index}</span>
                  <span className="max-w-[140px] truncate">{preview}</span>
                  <span className="text-[9.5px] opacity-75">
                    ({st.kind === 'rows' ? `${st.rows_returned}r` : `${st.rows_affected}aff`})
                  </span>
                </button>
              );
            })}
          </div>
        )}

        {/* Sticky Result Grid + Optional Cell Detail Drawer */}
        <div className="flex min-h-0 flex-1 overflow-hidden">
          <div className="flex-1 overflow-auto bg-[#0A0D12]">
            {activeTab?.error ? (
              <div className="m-4 rounded border border-rose-500/30 bg-rose-500/10 p-3.5 font-mono text-xs text-rose-200">
                {activeTab.error}
              </div>
            ) : !activeStatement ? (
              <div className="flex h-full items-center justify-center text-xs text-[#4E586B] select-none">
                Execute a query above or click any table in the Explorer to inspect rows.
              </div>
            ) : activeStatement.kind === 'exec' ? (
              <div className="m-4 rounded border border-emerald-500/25 bg-emerald-500/8 p-4 text-xs text-emerald-200">
                <div className="font-semibold">Statement executed successfully.</div>
                <div className="mt-1 font-mono text-[11px] text-emerald-300/80">
                  Rows affected: {activeStatement.rows_affected} · Duration:{' '}
                  {activeStatement.duration_ms} ms
                </div>
                <pre className="mt-2 overflow-x-auto rounded bg-[#080B0F] p-2 font-mono text-[11px] text-[#9AA5B8]">
                  {activeStatement.statement}
                </pre>
              </div>
            ) : (
              <table className="w-full border-collapse text-left font-mono text-[11.5px]">
                <thead className="sticky top-0 z-10 border-b border-[#1E2430] bg-[#0F131A] text-[11px] font-semibold text-[#9AA5B8] select-none">
                  <tr>
                    <th className="w-10 border-r border-[#181E29] px-2.5 py-1.5 text-right text-[10px] text-[#4B5568]">
                      #
                    </th>
                    {(activeStatement.columns || []).map((col, idx) => (
                      <th
                        key={`${col}-${idx}`}
                        className="whitespace-nowrap border-r border-[#181E29] px-3 py-1.5"
                      >
                        <div className="flex items-center gap-1.5">
                          <span className="text-[#E5E9F0]">{col}</span>
                          {activeStatement.column_types?.[idx] && (
                            <span className="text-[9.5px] font-normal text-[#5C6678]">
                              {activeStatement.column_types[idx]}
                            </span>
                          )}
                        </div>
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-[#141923]">
                  {(activeStatement.rows || []).length === 0 ? (
                    <tr>
                      <td
                        colSpan={(activeStatement.columns?.length || 0) + 1}
                        className="px-4 py-10 text-center font-sans text-xs text-[#5C6678]"
                      >
                        Query returned 0 rows.
                      </td>
                    </tr>
                  ) : (
                    (activeStatement.rows || []).map((row, rIdx) => (
                      <tr key={rIdx} className="hover:bg-[#131823]">
                        <td className="border-r border-[#141923] px-2.5 py-1 text-right text-[10.5px] tabular-nums text-[#4B5568] select-none">
                          {rIdx + 1}
                        </td>
                        {row.map((cell, cIdx) => {
                          const isCellSelected =
                            inspectedCell?.rowIndex === rIdx &&
                            inspectedCell?.column === activeStatement.columns?.[cIdx];
                          return (
                            <td
                              key={cIdx}
                              onClick={() =>
                                setInspectedCell({
                                  column: activeStatement.columns?.[cIdx] || `col_${cIdx}`,
                                  columnType: activeStatement.column_types?.[cIdx] || '',
                                  rowIndex: rIdx,
                                  value: cell,
                                })
                              }
                              className={`max-w-[340px] cursor-pointer truncate border-r border-[#141923] px-3 py-1 ${
                                isCellSelected
                                  ? 'bg-sky-500/15 text-sky-200'
                                  : 'text-[#D8DEE9] hover:bg-[#182030]'
                              }`}
                              title="Click to inspect full cell value"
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
                          );
                        })}
                      </tr>
                    ))
                  )}
                </tbody>
              </table>
            )}
          </div>

          {/* Cell Value Inspector Pane */}
          {inspectedCell && (
            <div className="flex w-[320px] shrink-0 flex-col border-l border-[#1E2430] bg-[#0D1015]">
              <div className="flex h-8 shrink-0 items-center justify-between border-b border-[#1E2430] px-3 select-none">
                <div className="flex min-w-0 items-center gap-1.5">
                  <Eye className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                  <span className="truncate font-mono text-[11px] font-semibold text-[#F1F5F9]">
                    {inspectedCell.column}
                  </span>
                  <span className="text-[10px] text-[#5C6678]">Row #{inspectedCell.rowIndex + 1}</span>
                </div>
                <button
                  onClick={() => setInspectedCell(null)}
                  className="rounded p-0.5 text-[#7A8499] hover:text-white"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>

              <div className="flex items-center justify-between border-b border-[#181E29] bg-[#0A0D12] px-3 py-1.5 text-[10.5px] text-[#7A8499] select-none">
                <span className="font-mono">
                  {inspectedCell.value === null
                    ? 'NULL'
                    : `${inspectedCell.columnType || typeof inspectedCell.value} · ${
                        String(inspectedCell.value).length
                      } chars`}
                </span>
                <div className="flex items-center gap-1.5">
                  {inspectedJSON.isJSON && (
                    <button
                      onClick={() => setPrettyCellJSON((v) => !v)}
                      className="rounded border border-[#222937] bg-[#141923] px-1.5 py-0.5 text-[10px] text-sky-300 hover:border-sky-500/40"
                    >
                      {prettyCellJSON ? 'Raw' : 'Pretty JSON'}
                    </button>
                  )}
                  <button
                    onClick={async () => {
                      const text =
                        inspectedCell.value === null
                          ? 'NULL'
                          : inspectedJSON.isJSON && prettyCellJSON
                          ? inspectedJSON.formatted
                          : String(inspectedCell.value);
                      await navigator.clipboard.writeText(text);
                      showTransientFeedback('Copied cell');
                    }}
                    className="inline-flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-1.5 py-0.5 text-[10px] text-[#CBD5E1] hover:text-white"
                  >
                    <Copy className="h-2.5 w-2.5" />
                    Copy
                  </button>
                </div>
              </div>

              <div className="flex-1 overflow-auto p-3">
                {inspectedCell.value === null ? (
                  <span className="rounded bg-[#181E29] px-2 py-1 font-mono text-xs italic text-[#7A8499]">
                    NULL
                  </span>
                ) : (
                  <pre className="whitespace-pre-wrap break-all font-mono text-[11.5px] leading-relaxed text-[#E5E9F0]">
                    {inspectedJSON.isJSON && prettyCellJSON
                      ? inspectedJSON.formatted
                      : String(inspectedCell.value)}
                  </pre>
                )}
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Right Docked Drawer: Schema Objects / Query History / Saved Snippets */}
      {showSideDrawer && (
        <aside className="wb-panel flex w-[290px] shrink-0 flex-col border-l select-none">
          {/* Drawer Mode Switcher */}
          <div className="flex h-9 shrink-0 items-center justify-between border-b border-[#1E2430] px-2">
            <div className="flex items-center gap-1 rounded bg-[#090C10] p-0.5 text-[10.5px]">
              <button
                onClick={() => setSideMode('schema')}
                className={`inline-flex items-center gap-1 rounded px-2 py-1 font-medium ${
                  sideMode === 'schema'
                    ? 'bg-[#19202D] text-[#F1F5F9]'
                    : 'text-[#7A8499] hover:text-white'
                }`}
              >
                <Table2 className="h-3 w-3 text-sky-400" /> Schema
              </button>
              <button
                onClick={() => {
                  setSideMode('history');
                  loadHistory();
                }}
                className={`inline-flex items-center gap-1 rounded px-2 py-1 font-medium ${
                  sideMode === 'history'
                    ? 'bg-[#19202D] text-[#F1F5F9]'
                    : 'text-[#7A8499] hover:text-white'
                }`}
              >
                <History className="h-3 w-3 text-emerald-400" /> History
              </button>
              <button
                onClick={() => {
                  setSideMode('saved');
                  loadHistory();
                }}
                className={`inline-flex items-center gap-1 rounded px-2 py-1 font-medium ${
                  sideMode === 'saved'
                    ? 'bg-[#19202D] text-[#F1F5F9]'
                    : 'text-[#7A8499] hover:text-white'
                }`}
              >
                <Bookmark className="h-3 w-3 text-amber-400" /> Saved
              </button>
            </div>
          </div>

          {sideMode === 'schema' ? (
            <>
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

              {/* Column Definitions */}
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
            </>
          ) : (
            /* History & Saved Snippets Drawer */
            <div className="flex min-h-0 flex-1 flex-col">
              <div className="flex items-center gap-1.5 border-b border-[#1E2430] p-2">
                <div className="relative flex-1">
                  <Search className="pointer-events-none absolute left-2 top-1/2 h-3 w-3 -translate-y-1/2 text-[#5C6678]" />
                  <input
                    value={historyFilter}
                    onChange={(e) => setHistoryFilter(e.target.value)}
                    placeholder={
                      sideMode === 'saved' ? 'Filter saved snippets...' : 'Filter query history...'
                    }
                    className="wb-input w-full rounded py-1 pl-6 pr-2 text-[11px]"
                  />
                </div>
                {sideMode === 'history' && (
                  <button
                    onClick={async () => {
                      await vaultAPI.clearQueryHistory(activeConn);
                      await loadHistory();
                    }}
                    title="Clear un-saved query history"
                    className="rounded border border-[#222937] bg-[#141923] p-1 text-[#7A8499] hover:border-rose-500/40 hover:text-rose-300"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>

              <div className="flex-1 space-y-1.5 overflow-y-auto p-2">
                {loadingHistory ? (
                  <div className="p-3 text-center text-[11px] text-[#5C6678]">Loading...</div>
                ) : filteredHistory.length === 0 ? (
                  <div className="p-4 text-center text-[11px] text-[#5C6678]">
                    {sideMode === 'saved'
                      ? 'Star any query in History to pin it here.'
                      : 'Executed SQL queries will appear here automatically.'}
                  </div>
                ) : (
                  filteredHistory.map((item) => (
                    <div
                      key={item.id}
                      className="group rounded border border-[#1B2230] bg-[#0D1016] p-2 hover:border-[#2B364B]"
                    >
                      <div className="flex items-center justify-between gap-1 text-[10px] text-[#6E788C]">
                        <div className="flex items-center gap-1.5 truncate">
                          <span
                            className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                              item.status === 'success' ? 'bg-emerald-400' : 'bg-rose-400'
                            }`}
                          />
                          <span className="truncate font-mono text-sky-400/90">
                            {item.database || 'default'}
                          </span>
                          <span>· {item.duration_ms}ms</span>
                        </div>
                        <div className="flex items-center gap-1">
                          <button
                            onClick={async () => {
                              await vaultAPI.toggleSaveQuery(item.id, !item.saved, item.title || '');
                              await loadHistory();
                            }}
                            title={item.saved ? 'Remove from Saved' : 'Save snippet'}
                            className={`rounded p-0.5 ${
                              item.saved
                                ? 'text-amber-400'
                                : 'text-[#5C6678] hover:text-amber-300'
                            }`}
                          >
                            <Star className={`h-3 w-3 ${item.saved ? 'fill-amber-400' : ''}`} />
                          </button>
                          <button
                            onClick={async () => {
                              await vaultAPI.deleteQueryHistory(item.id);
                              await loadHistory();
                            }}
                            title="Delete entry"
                            className="rounded p-0.5 text-[#5C6678] opacity-0 hover:text-rose-300 group-hover:opacity-100"
                          >
                            <X className="h-3 w-3" />
                          </button>
                        </div>
                      </div>

                      <pre
                        onClick={() =>
                          updateActiveTab({
                            sql: item.sql,
                            database: item.database || activeTab.database,
                          })
                        }
                        title="Click to load into active editor"
                        className="mt-1.5 max-h-16 cursor-pointer overflow-hidden whitespace-pre-wrap break-all font-mono text-[10.5px] leading-snug text-[#CBD5E1] hover:text-white"
                      >
                        {item.sql}
                      </pre>

                      <div className="mt-1.5 flex items-center justify-between pt-1 text-[10px]">
                        <span className="tabular-nums text-[#5C6678]">
                          {item.status === 'success' ? `${item.rows_count} rows` : 'Failed'}
                        </span>
                        <button
                          onClick={() => {
                            const nextTab = {
                              ...activeTab,
                              sql: item.sql,
                              database: item.database || activeTab.database,
                            };
                            updateActiveTab({
                              sql: item.sql,
                              database: item.database || activeTab.database,
                            });
                            runQueryOnTab(nextTab, item.sql);
                          }}
                          className="inline-flex items-center gap-1 rounded bg-[#16202E] px-1.5 py-0.5 font-medium text-emerald-300 hover:bg-[#1E2C40]"
                        >
                          <Play className="h-2.5 w-2.5" /> Run
                        </button>
                      </div>
                    </div>
                  ))
                )}
              </div>
            </div>
          )}
        </aside>
      )}
    </div>
  );
}