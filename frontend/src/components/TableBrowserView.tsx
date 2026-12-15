import React, { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Check,
  ChevronLeft,
  ChevronRight,
  Code2,
  Database,
  Eye,
  Filter,
  Key,
  Layers,
  Lock,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Table2,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';
import { vaultAPI } from '../api/vault';
import type {
  ColumnInfo,
  DatabaseInfo,
  RowMutation,
  TableBrowseResult,
  TableInfo,
} from '../types';

interface Props {
  activeConn: string;
  databases: DatabaseInfo[];
  tablesByDB: Record<string, TableInfo[]>;
  onEnsureTablesLoaded: (connName: string, dbName: string) => Promise<TableInfo[]>;
  externalTableTrigger: {
    seq: number;
    database: string;
    tableName: string;
  } | null;
  onOpenInSqlConsole: (database: string, tableName: string) => void;
  onNotify: (type: 'ok' | 'err', text: string) => void;
}

type PendingInsert = {
  tempId: string;
  values: Record<string, any>;
};

export const TableBrowserView: React.FC<Props> = ({
  activeConn,
  databases,
  tablesByDB,
  onEnsureTablesLoaded,
  externalTableTrigger,
  onOpenInSqlConsole,
  onNotify,
}) => {
  const [selectedDB, setSelectedDB] = useState('');
  const [selectedTable, setSelectedTable] = useState('');
  const [subTab, setSubTab] = useState<'data' | 'structure'>('data');

  // Pagination, sort & filter state
  const [limit, setLimit] = useState(100);
  const [offset, setOffset] = useState(0);
  const [sortCol, setSortCol] = useState('');
  const [sortDir, setSortDir] = useState<'ASC' | 'DESC'>('ASC');
  const [filterCol, setFilterCol] = useState('');
  const [filterOp, setFilterOp] = useState('=');
  const [filterVal, setFilterVal] = useState('');
  const [appliedFilter, setAppliedFilter] = useState<{
    col: string;
    op: string;
    val: string;
  } | null>(null);

  // Loaded dataset
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<TableBrowseResult | null>(null);

  // Inline cell editing & batch mutation staging
  const [editingCell, setEditingCell] = useState<{ rowIdx: number; colName: string } | null>(null);
  const [draftValue, setDraftValue] = useState<string>('');
  const [draftIsNull, setDraftIsNull] = useState<boolean>(false);

  // Map<rowIdx, Record<colName, newValue>>
  const [cellEdits, setCellEdits] = useState<Record<number, Record<string, any>>>({});
  // Set<rowIdx> marked for deletion
  const [deletedRows, setDeletedRows] = useState<Record<number, boolean>>({});
  // Staged inserts
  const [insertedRows, setInsertedRows] = useState<PendingInsert[]>([]);

  // Insert row drawer
  const [showInsertModal, setShowInsertModal] = useState(false);
  const [newRowValues, setNewRowValues] = useState<Record<string, string>>({});
  const [newRowNulls, setNewRowNulls] = useState<Record<string, boolean>>({});

  // SQL Preview modal & commit loading
  const [showSQLPreview, setShowSQLPreview] = useState(false);
  const [committing, setCommitting] = useState(false);

  const clearPendingChanges = () => {
    setEditingCell(null);
    setCellEdits({});
    setDeletedRows({});
    setInsertedRows([]);
  };

  // Sync external table trigger from Explorer
  useEffect(() => {
    if (!externalTableTrigger) return;
    setSelectedDB(externalTableTrigger.database);
    setSelectedTable(externalTableTrigger.tableName);
    setOffset(0);
    setSortCol('');
    setFilterCol('');
    setFilterVal('');
    setAppliedFilter(null);
    setSubTab('data');
    clearPendingChanges();
  }, [externalTableTrigger]);

  // Default DB selection when switching connections or opening browser directly
  useEffect(() => {
    if (!activeConn || databases.length === 0) {
      setSelectedDB('');
      setSelectedTable('');
      setResult(null);
      return;
    }
    if (!selectedDB || !databases.some((d) => d.name === selectedDB)) {
      const firstDB = databases[0].name;
      setSelectedDB(firstDB);
      onEnsureTablesLoaded(activeConn, firstDB).then((tbls) => {
        if (tbls.length > 0) {
          setSelectedTable(tbls[0].name);
        }
      });
    }
  }, [activeConn, databases]);

  // Ensure tables loaded for selectedDB
  useEffect(() => {
    if (!activeConn || !selectedDB) return;
    if (!tablesByDB[selectedDB]) {
      onEnsureTablesLoaded(activeConn, selectedDB).then((tbls) => {
        if (!selectedTable && tbls.length > 0) {
          setSelectedTable(tbls[0].name);
        }
      });
    } else if (!selectedTable && tablesByDB[selectedDB].length > 0) {
      setSelectedTable(tablesByDB[selectedDB][0].name);
    }
  }, [activeConn, selectedDB]);

  const fetchRows = async () => {
    if (!activeConn || !selectedDB || !selectedTable) return;
    setLoading(true);
    try {
      const data = await vaultAPI.browseTable(activeConn, {
        database: selectedDB,
        table: selectedTable,
        limit,
        offset,
        sort_column: sortCol || undefined,
        sort_dir: sortCol ? sortDir : undefined,
        filter_column: appliedFilter?.col || undefined,
        filter_op: appliedFilter?.col ? appliedFilter.op : undefined,
        filter_value: appliedFilter?.col ? appliedFilter.val : undefined,
      });
      setResult(data);
      clearPendingChanges();
    } catch (err: any) {
      onNotify('err', String(err));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchRows();
  }, [activeConn, selectedDB, selectedTable, limit, offset, sortCol, sortDir, appliedFilter]);

  const columns = result?.columns || [];
  const primaryKeys = result?.primary_keys || [];
  const canEdit = primaryKeys.length > 0;

  const colIndexMap = useMemo(() => {
    const map: Record<string, number> = {};
    columns.forEach((c, idx) => {
      map[c.name] = idx;
    });
    return map;
  }, [columns]);

  const handleSortClick = (colName: string) => {
    if (sortCol !== colName) {
      setSortCol(colName);
      setSortDir('ASC');
      setOffset(0);
    } else if (sortDir === 'ASC') {
      setSortDir('DESC');
      setOffset(0);
    } else {
      setSortCol('');
      setOffset(0);
    }
  };

  const startCellEdit = (rowIdx: number, col: ColumnInfo, currentVal: any) => {
    if (!canEdit) return;
    setEditingCell({ rowIdx, colName: col.name });
    if (currentVal === null || currentVal === undefined) {
      setDraftIsNull(true);
      setDraftValue('');
    } else {
      setDraftIsNull(false);
      setDraftValue(String(currentVal));
    }
  };

  const commitCellEdit = () => {
    if (!editingCell || !result) return;
    const { rowIdx, colName } = editingCell;
    const colIdx = colIndexMap[colName];
    const origVal = result.rows[rowIdx]?.[colIdx];

    const colMeta = columns[colIdx];
    let nextVal: any = draftIsNull ? null : draftValue;
    if (!draftIsNull && colMeta) {
      const dt = colMeta.data_type.toLowerCase();
      if (
        (dt.includes('int') || dt === 'decimal' || dt === 'float' || dt === 'double') &&
        draftValue.trim() !== '' &&
        !Number.isNaN(Number(draftValue))
      ) {
        nextVal = Number(draftValue);
      }
    }

    setCellEdits((prev) => {
      const rowPatch = { ...(prev[rowIdx] || {}) };
      if (nextVal === origVal || (nextVal === null && origVal === null)) {
        delete rowPatch[colName];
      } else {
        rowPatch[colName] = nextVal;
      }
      const next = { ...prev };
      if (Object.keys(rowPatch).length === 0) {
        delete next[rowIdx];
      } else {
        next[rowIdx] = rowPatch;
      }
      return next;
    });
    setEditingCell(null);
  };

  const buildRowPrimaryKeyWhere = (row: any[]): Record<string, any> => {
    const where: Record<string, any> = {};
    for (const pk of primaryKeys) {
      const idx = colIndexMap[pk];
      if (idx !== undefined) {
        where[pk] = row[idx];
      }
    }
    return where;
  };

  // Build ordered mutations list for preview & atomic commit
  const pendingMutations = useMemo<RowMutation[]>(() => {
    if (!result) return [];
    const list: RowMutation[] = [];

    // 1. Deletes
    Object.keys(deletedRows).forEach((idxStr) => {
      const idx = Number(idxStr);
      if (deletedRows[idx] && result.rows[idx]) {
        list.push({
          kind: 'delete',
          where: buildRowPrimaryKeyWhere(result.rows[idx]),
        });
      }
    });

    // 2. Updates (skip rows also marked for delete)
    Object.entries(cellEdits).forEach(([idxStr, patch]) => {
      const idx = Number(idxStr);
      if (deletedRows[idx] || !result.rows[idx]) return;
      if (Object.keys(patch).length > 0) {
        list.push({
          kind: 'update',
          where: buildRowPrimaryKeyWhere(result.rows[idx]),
          values: patch,
        });
      }
    });

    // 3. Inserts
    insertedRows.forEach((ins) => {
      list.push({
        kind: 'insert',
        values: ins.values,
      });
    });

    return list;
  }, [result, cellEdits, deletedRows, insertedRows, primaryKeys, colIndexMap]);

  const modifiedRowCount = Object.keys(cellEdits).filter((k) => !deletedRows[Number(k)]).length;
  const deletedRowCount = Object.values(deletedRows).filter(Boolean).length;
  const insertedRowCount = insertedRows.length;

  const previewStatements = useMemo(() => {
    if (!selectedDB || !selectedTable) return [];
    const tbl = `\`${selectedDB}\`.\`${selectedTable}\``;
    const fmt = (v: any) =>
      v === null || v === undefined
        ? 'NULL'
        : typeof v === 'number'
        ? String(v)
        : `'${String(v).replace(/'/g, "''")}'`;

    return pendingMutations.map((m) => {
      if (m.kind === 'delete') {
        const w = Object.entries(m.where || {})
          .map(([k, v]) => `\`${k}\` = ${fmt(v)}`)
          .join(' AND ');
        return `DELETE FROM ${tbl} WHERE ${w} LIMIT 1;`;
      }
      if (m.kind === 'update') {
        const s = Object.entries(m.values || {})
          .map(([k, v]) => `\`${k}\` = ${fmt(v)}`)
          .join(', ');
        const w = Object.entries(m.where || {})
          .map(([k, v]) => `\`${k}\` = ${fmt(v)}`)
          .join(' AND ');
        return `UPDATE ${tbl} SET ${s} WHERE ${w} LIMIT 1;`;
      }
      const cols = Object.keys(m.values || {}).map((k) => `\`${k}\``);
      const vals = Object.values(m.values || {}).map(fmt);
      return `INSERT INTO ${tbl} (${cols.join(', ')}) VALUES (${vals.join(', ')});`;
    });
  }, [pendingMutations, selectedDB, selectedTable]);

  const handleCommitChanges = async () => {
    if (!activeConn || !selectedDB || !selectedTable || pendingMutations.length === 0) return;
    setCommitting(true);
    try {
      const res = await vaultAPI.applyTableMutations(activeConn, {
        database: selectedDB,
        table: selectedTable,
        mutations: pendingMutations,
      });
      onNotify(
        'ok',
        `Committed ${res.statements_executed} change(s) (${res.rows_affected} row(s) affected) in ${res.duration_ms}ms.`
      );
      setShowSQLPreview(false);
      await fetchRows();
    } catch (err: any) {
      onNotify('err', String(err));
    } finally {
      setCommitting(false);
    }
  };

  const openInsertDrawer = () => {
    const initVals: Record<string, string> = {};
    const initNulls: Record<string, boolean> = {};
    for (const col of columns) {
      const isAuto = (col.extra || '').toLowerCase().includes('auto_increment');
      if (isAuto) {
        initNulls[col.name] = true;
        initVals[col.name] = '';
      } else if (col.default_val !== undefined && col.default_val !== '') {
        initNulls[col.name] = false;
        initVals[col.name] = col.default_val;
      } else if (col.nullable) {
        initNulls[col.name] = true;
        initVals[col.name] = '';
      } else {
        initNulls[col.name] = false;
        initVals[col.name] = '';
      }
    }
    setNewRowValues(initVals);
    setNewRowNulls(initNulls);
    setShowInsertModal(true);
  };

  const tablesForSelectedDB = tablesByDB[selectedDB] || [];
  const totalRows = result?.total_rows ?? 0;
  const pageStart = totalRows === 0 ? 0 : offset + 1;
  const pageEnd = Math.min(offset + (result?.rows?.length || 0), totalRows);

  return (
    <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-[#0A0D12]">
      {/* TOP BAR: Schema/Table Picker + Sub-tabs + Actions */}
      <div className="flex h-10 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0D1015] px-3.5 select-none">
        <div className="flex items-center gap-2.5">
          {/* Schema Selector */}
          <div className="flex items-center gap-1.5 rounded border border-[#222937] bg-[#11151C] px-2 py-1">
            <Database className="h-3.5 w-3.5 text-sky-400" />
            <select
              value={selectedDB}
              onChange={(e) => {
                setSelectedDB(e.target.value);
                setSelectedTable('');
                setOffset(0);
                setSortCol('');
                setAppliedFilter(null);
              }}
              className="bg-transparent font-mono text-[11.5px] text-[#E5E9F0] focus:outline-none"
            >
              {databases.length === 0 ? (
                <option value="">No schemas</option>
              ) : (
                databases.map((db) => (
                  <option key={db.name} value={db.name} className="bg-[#11151C]">
                    {db.name}
                  </option>
                ))
              )}
            </select>
          </div>

          {/* Table Selector */}
          <div className="flex items-center gap-1.5 rounded border border-[#222937] bg-[#11151C] px-2 py-1">
            <Table2 className="h-3.5 w-3.5 text-emerald-400" />
            <select
              value={selectedTable}
              onChange={(e) => {
                setSelectedTable(e.target.value);
                setOffset(0);
                setSortCol('');
                setAppliedFilter(null);
              }}
              className="bg-transparent font-mono text-[11.5px] text-[#E5E9F0] focus:outline-none"
            >
              {tablesForSelectedDB.length === 0 ? (
                <option value="">No tables</option>
              ) : (
                tablesForSelectedDB.map((t) => (
                  <option key={t.name} value={t.name} className="bg-[#11151C]">
                    {t.name}
                  </option>
                ))
              )}
            </select>
          </div>

          {/* Data vs Structure Toggle */}
          <div className="flex items-center rounded border border-[#1E2430] bg-[#090C10] p-0.5 text-[11px]">
            <button
              onClick={() => setSubTab('data')}
              className={`flex items-center gap-1 rounded px-2 py-0.5 font-medium ${
                subTab === 'data'
                  ? 'bg-[#19202D] text-[#F1F5F9]'
                  : 'text-[#7A8499] hover:text-[#CBD5E1]'
              }`}
            >
              <Layers className="h-3 w-3 text-emerald-400" /> Data
            </button>
            <button
              onClick={() => setSubTab('structure')}
              className={`flex items-center gap-1 rounded px-2 py-0.5 font-medium ${
                subTab === 'structure'
                  ? 'bg-[#19202D] text-[#F1F5F9]'
                  : 'text-[#7A8499] hover:text-[#CBD5E1]'
              }`}
            >
              <Code2 className="h-3 w-3 text-sky-400" /> Structure ({columns.length})
            </button>
          </div>

          {/* Primary Key / Read-only Status Badge */}
          {result && (
            <span
              className={`inline-flex items-center gap-1 rounded px-2 py-0.5 text-[10.5px] font-medium ${
                canEdit
                  ? 'bg-emerald-500/12 text-emerald-300'
                  : 'bg-amber-500/12 text-amber-300'
              }`}
              title={
                canEdit
                  ? `Primary key: ${primaryKeys.join(', ')}. Double-click any cell to edit.`
                  : 'Table has no PRIMARY KEY; inline editing is disabled to prevent ambiguous updates.'
              }
            >
              {canEdit ? (
                <>
                  <Key className="h-2.5 w-2.5" /> PK: {primaryKeys.join(', ')}
                </>
              ) : (
                <>
                  <Lock className="h-2.5 w-2.5" /> Read-Only (No PK)
                </>
              )}
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          {selectedDB && selectedTable && (
            <>
              <button
                onClick={openInsertDrawer}
                className="inline-flex items-center gap-1 rounded border border-emerald-500/35 bg-emerald-500/12 px-2 py-1 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/20"
              >
                <Plus className="h-3 w-3" /> Insert Row
              </button>
              <button
                onClick={() => onOpenInSqlConsole(selectedDB, selectedTable)}
                className="inline-flex items-center gap-1 rounded border border-[#252E3F] bg-[#141923] px-2 py-1 text-[11px] font-medium text-[#CBD5E1] hover:border-[#344056] hover:text-white"
              >
                <Terminal className="h-3 w-3 text-sky-400" /> SQL Console
              </button>
            </>
          )}
          <button
            onClick={fetchRows}
            disabled={loading || !selectedTable}
            title="Reload table rows"
            className="rounded border border-[#222937] bg-[#11151C] p-1.5 text-[#8B95A7] hover:border-[#303A4E] hover:text-white disabled:opacity-40"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* FILTER & PAGINATION STRIP (Data Tab) */}
      {subTab === 'data' && (
        <div className="flex h-9 shrink-0 items-center justify-between border-b border-[#1E2430] bg-[#0B0E14] px-3.5 text-[11px] select-none">
          {/* Column Filter Form */}
          <form
            onSubmit={(e) => {
              e.preventDefault();
              setOffset(0);
              setAppliedFilter(
                filterCol ? { col: filterCol, op: filterOp, val: filterVal } : null
              );
            }}
            className="flex items-center gap-1.5"
          >
            <Filter className="h-3 w-3 text-[#6E788C]" />
            <select
              value={filterCol}
              onChange={(e) => setFilterCol(e.target.value)}
              className="wb-input rounded px-2 py-0.5 font-mono text-[11px]"
            >
              <option value="">All columns (no filter)</option>
              {columns.map((c) => (
                <option key={c.name} value={c.name}>
                  {c.name}
                </option>
              ))}
            </select>

            {filterCol && (
              <>
                <select
                  value={filterOp}
                  onChange={(e) => setFilterOp(e.target.value)}
                  className="wb-input rounded px-1.5 py-0.5 font-mono text-[11px]"
                >
                  <option value="=">=</option>
                  <option value="!=">!=</option>
                  <option value="LIKE">LIKE</option>
                  <option value=">">&gt;</option>
                  <option value="<">&lt;</option>
                  <option value=">=">&gt;=</option>
                  <option value="<=">&lt;=</option>
                  <option value="IS NULL">IS NULL</option>
                  <option value="IS NOT NULL">IS NOT NULL</option>
                </select>

                {filterOp !== 'IS NULL' && filterOp !== 'IS NOT NULL' && (
                  <input
                    value={filterVal}
                    onChange={(e) => setFilterVal(e.target.value)}
                    placeholder={filterOp === 'LIKE' ? '%pattern%' : 'Value...'}
                    className="wb-input w-40 rounded px-2 py-0.5 font-mono text-[11px]"
                  />
                )}

                <button
                  type="submit"
                  className="rounded bg-[#1B2434] px-2 py-0.5 font-medium text-sky-300 hover:bg-[#232F44]"
                >
                  Apply
                </button>
              </>
            )}

            {appliedFilter && (
              <button
                type="button"
                onClick={() => {
                  setFilterCol('');
                  setFilterVal('');
                  setAppliedFilter(null);
                  setOffset(0);
                }}
                className="inline-flex items-center gap-0.5 rounded bg-rose-500/15 px-1.5 py-0.5 text-[10.5px] text-rose-300 hover:bg-rose-500/25"
              >
                <X className="h-2.5 w-2.5" /> Clear
              </button>
            )}
          </form>

          {/* Pagination Controls */}
          <div className="flex items-center gap-2.5 tabular-nums text-[#8B95A7]">
            <span>
              Rows <strong className="text-[#E5E9F0]">{pageStart}</strong>–
              <strong className="text-[#E5E9F0]">{pageEnd}</strong> of{' '}
              <strong className="text-[#E5E9F0]">{totalRows.toLocaleString()}</strong>
            </span>

            <select
              value={limit}
              onChange={(e) => {
                setLimit(Number(e.target.value));
                setOffset(0);
              }}
              className="wb-input rounded px-1.5 py-0.5 text-[11px]"
            >
              <option value={50}>50 / page</option>
              <option value={100}>100 / page</option>
              <option value={250}>250 / page</option>
              <option value={500}>500 / page</option>
            </select>

            <div className="inline-flex items-center gap-1">
              <button
                disabled={offset === 0 || loading}
                onClick={() => setOffset(Math.max(0, offset - limit))}
                className="rounded border border-[#222937] bg-[#11151C] p-1 text-[#CBD5E1] hover:border-[#344056] disabled:opacity-35"
              >
                <ChevronLeft className="h-3.5 w-3.5" />
              </button>
              <button
                disabled={offset + limit >= totalRows || loading}
                onClick={() => setOffset(offset + limit)}
                className="rounded border border-[#222937] bg-[#11151C] p-1 text-[#CBD5E1] hover:border-[#344056] disabled:opacity-35"
              >
                <ChevronRight className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>
      )}

      {/* STAGED CHANGES TRANSACTION BAR */}
      {pendingMutations.length > 0 && subTab === 'data' && (
        <div className="flex shrink-0 items-center justify-between border-b border-amber-500/30 bg-amber-500/10 px-3.5 py-1.5 text-[11.5px] text-amber-200">
          <div className="flex items-center gap-2">
            <AlertTriangle className="h-3.5 w-3.5 text-amber-400" />
            <span>
              <strong>{pendingMutations.length}</strong> uncommitted change(s):{' '}
              {modifiedRowCount > 0 && `${modifiedRowCount} updated`}
              {modifiedRowCount > 0 && (insertedRowCount > 0 || deletedRowCount > 0) && ', '}
              {insertedRowCount > 0 && `${insertedRowCount} inserted`}
              {insertedRowCount > 0 && deletedRowCount > 0 && ', '}
              {deletedRowCount > 0 && `${deletedRowCount} deleted`}
            </span>
          </div>

          <div className="flex items-center gap-2 select-none">
            <button
              onClick={() => setShowSQLPreview(true)}
              className="inline-flex items-center gap-1 rounded border border-amber-400/35 bg-[#151A23] px-2 py-0.5 text-[11px] font-medium text-amber-200 hover:bg-[#1C2330]"
            >
              <Eye className="h-3 w-3" /> Preview SQL
            </button>
            <button
              onClick={clearPendingChanges}
              disabled={committing}
              className="inline-flex items-center gap-1 rounded border border-[#2A3344] bg-[#141923] px-2 py-0.5 text-[11px] text-[#CBD5E1] hover:text-white"
            >
              <RotateCcw className="h-3 w-3" /> Discard
            </button>
            <button
              onClick={handleCommitChanges}
              disabled={committing}
              className="inline-flex items-center gap-1 rounded bg-emerald-500 px-2.5 py-0.5 text-[11px] font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-50"
            >
              <Save className="h-3 w-3" /> {committing ? 'Committing...' : 'Commit Transaction'}
            </button>
          </div>
        </div>
      )}

      {/* MAIN CONTENT AREA */}
      {subTab === 'data' ? (
        <div className="flex-1 overflow-auto">
          {!selectedTable ? (
            <div className="flex h-full items-center justify-center text-xs text-[#5C6678]">
              Select a schema and table from the Explorer or top toolbar to browse live rows.
            </div>
          ) : (
            <table className="w-full border-collapse text-left font-mono text-[11.5px]">
              <thead className="sticky top-0 z-10 border-b border-[#1E2430] bg-[#0F131A] text-[10.5px] font-semibold text-[#8B95A7] select-none">
                <tr>
                  <th className="w-10 border-r border-[#181E29] px-2.5 py-2 text-center text-[#5C6678]">
                    #
                  </th>
                  {columns.map((col) => {
                    const isPK = col.key.toUpperCase() === 'PRI';
                    const sorted = sortCol === col.name;
                    return (
                      <th
                        key={col.name}
                        onClick={() => handleSortClick(col.name)}
                        className="cursor-pointer border-r border-[#181E29] px-3 py-1.5 hover:bg-[#161C27] hover:text-white"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="flex items-center gap-1">
                            {isPK && <Key className="h-2.5 w-2.5 text-amber-400" />}
                            <span className="text-[#E5E9F0]">{col.name}</span>
                          </span>
                          <span className="flex items-center gap-1 font-normal text-[#5C6678]">
                            <span>{col.data_type}</span>
                            {sorted &&
                              (sortDir === 'ASC' ? (
                                <ArrowUp className="h-3 w-3 text-emerald-400" />
                              ) : (
                                <ArrowDown className="h-3 w-3 text-emerald-400" />
                              ))}
                          </span>
                        </div>
                      </th>
                    );
                  })}
                  {canEdit && <th className="w-10 px-2 py-1.5 text-center">Del</th>}
                </tr>
              </thead>

              <tbody className="divide-y divide-[#151A23]">
                {/* Staged Inserted Rows */}
                {insertedRows.map((ins, i) => (
                  <tr key={ins.tempId} className="bg-emerald-500/10">
                    <td className="border-r border-[#181E29] px-2.5 py-1.5 text-center text-[10px] font-semibold text-emerald-400">
                      +NEW
                    </td>
                    {columns.map((col) => {
                      const val = ins.values[col.name];
                      return (
                        <td
                          key={col.name}
                          className="max-w-[260px] truncate border-r border-[#181E29] px-3 py-1.5 text-emerald-200"
                        >
                          {val === null || val === undefined ? (
                            <span className="italic text-[#5C6678]">NULL</span>
                          ) : (
                            String(val)
                          )}
                        </td>
                      );
                    })}
                    <td className="px-2 py-1 text-center">
                      <button
                        onClick={() =>
                          setInsertedRows((prev) => prev.filter((_, idx) => idx !== i))
                        }
                        title="Remove staged insert"
                        className="rounded p-1 text-rose-300 hover:bg-rose-500/20"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </td>
                  </tr>
                ))}

                {/* Existing Database Rows */}
                {(result?.rows || []).length === 0 && insertedRows.length === 0 ? (
                  <tr>
                    <td
                      colSpan={columns.length + (canEdit ? 2 : 1)}
                      className="px-4 py-12 text-center font-sans text-xs text-[#5C6678]"
                    >
                      {loading ? 'Loading rows...' : 'No rows match the current query.'}
                    </td>
                  </tr>
                ) : (
                  (result?.rows || []).map((row, rowIdx) => {
                    const isDeleted = !!deletedRows[rowIdx];
                    const rowPatch = cellEdits[rowIdx] || {};
                    return (
                      <tr
                        key={rowIdx}
                        className={`group transition-colors ${
                          isDeleted
                            ? 'bg-rose-500/12 text-rose-300/65 line-through'
                            : 'hover:bg-[#121721]'
                        }`}
                      >
                        <td className="border-r border-[#181E29] px-2.5 py-1.5 text-center text-[10.5px] tabular-nums text-[#5C6678]">
                          {offset + rowIdx + 1}
                        </td>

                        {columns.map((col, colIdx) => {
                          const hasEdit = Object.prototype.hasOwnProperty.call(rowPatch, col.name);
                          const displayVal = hasEdit ? rowPatch[col.name] : row[colIdx];
                          const isEditing =
                            editingCell?.rowIdx === rowIdx && editingCell?.colName === col.name;

                          if (isEditing) {
                            return (
                              <td
                                key={col.name}
                                className="border-r border-[#181E29] bg-[#162033] p-1"
                              >
                                <div className="flex items-center gap-1">
                                  <input
                                    autoFocus
                                    disabled={draftIsNull}
                                    value={draftIsNull ? 'NULL' : draftValue}
                                    onChange={(e) => setDraftValue(e.target.value)}
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter') {
                                        e.preventDefault();
                                        commitCellEdit();
                                      } else if (e.key === 'Escape') {
                                        e.preventDefault();
                                        setEditingCell(null);
                                      }
                                    }}
                                    className="wb-input min-w-[110px] flex-1 rounded px-1.5 py-0.5 text-[11px] disabled:opacity-45"
                                  />
                                  {col.nullable && (
                                    <button
                                      type="button"
                                      onClick={() => setDraftIsNull((v) => !v)}
                                      title="Toggle SQL NULL"
                                      className={`rounded px-1.5 py-0.5 text-[9.5px] font-semibold ${
                                        draftIsNull
                                          ? 'bg-amber-500/25 text-amber-200'
                                          : 'bg-[#1D2430] text-[#7A8499]'
                                      }`}
                                    >
                                      NULL
                                    </button>
                                  )}
                                  <button
                                    type="button"
                                    onClick={commitCellEdit}
                                    className="rounded bg-emerald-500/20 p-1 text-emerald-300 hover:bg-emerald-500/30"
                                  >
                                    <Check className="h-3 w-3" />
                                  </button>
                                </div>
                              </td>
                            );
                          }

                          return (
                            <td
                              key={col.name}
                              onDoubleClick={() =>
                                !isDeleted && startCellEdit(rowIdx, col, displayVal)
                              }
                              title={
                                canEdit && !isDeleted
                                  ? 'Double-click to edit cell'
                                  : displayVal === null
                                  ? 'NULL'
                                  : String(displayVal)
                              }
                              className={`max-w-[280px] truncate border-r border-[#181E29] px-3 py-1.5 ${
                                hasEdit
                                  ? 'bg-amber-500/15 text-amber-200 ring-1 ring-inset ring-amber-400/40'
                                  : 'text-[#D8DEE9]'
                              } ${canEdit && !isDeleted ? 'cursor-text' : ''}`}
                            >
                              {displayVal === null || displayVal === undefined ? (
                                <span className="italic text-[#5C6678]">NULL</span>
                              ) : (
                                String(displayVal)
                              )}
                            </td>
                          );
                        })}

                        {canEdit && (
                          <td className="px-2 py-1 text-center select-none">
                            <button
                              onClick={() =>
                                setDeletedRows((prev) => ({
                                  ...prev,
                                  [rowIdx]: !prev[rowIdx],
                                }))
                              }
                              title={isDeleted ? 'Undo delete' : 'Stage row for deletion'}
                              className={`rounded p-1 ${
                                isDeleted
                                  ? 'bg-rose-500/25 text-rose-200'
                                  : 'text-[#5C6678] opacity-60 hover:bg-rose-500/15 hover:text-rose-300 group-hover:opacity-100'
                              }`}
                            >
                              <Trash2 className="h-3 w-3" />
                            </button>
                          </td>
                        )}
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          )}
        </div>
      ) : (
        /* STRUCTURE & DDL SUB-TAB */
        <div className="flex flex-1 flex-col gap-4 overflow-auto p-4">
          <div className="overflow-hidden rounded border border-[#1E2430]">
            <table className="w-full border-collapse text-left text-[12px]">
              <thead className="border-b border-[#1E2430] bg-[#0F131A] text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C]">
                <tr>
                  <th className="px-3.5 py-2">Column</th>
                  <th className="px-3 py-2">Type</th>
                  <th className="px-3 py-2">Nullable</th>
                  <th className="px-3 py-2">Key</th>
                  <th className="px-3 py-2">Default</th>
                  <th className="px-3 py-2">Extra</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#151A23] font-mono text-[11.5px]">
                {columns.map((c) => (
                  <tr key={c.name} className="hover:bg-[#121721]">
                    <td className="px-3.5 py-1.5 font-medium text-[#F1F5F9]">{c.name}</td>
                    <td className="px-3 py-1.5 text-sky-300">{c.column_type}</td>
                    <td className="px-3 py-1.5 text-[#8B95A7]">{c.nullable ? 'YES' : 'NO'}</td>
                    <td className="px-3 py-1.5">
                      {c.key ? (
                        <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10.5px] text-amber-300">
                          {c.key}
                        </span>
                      ) : (
                        '—'
                      )}
                    </td>
                    <td className="px-3 py-1.5 text-[#8B95A7]">{c.default_val || 'NULL'}</td>
                    <td className="px-3 py-1.5 text-emerald-300">{c.extra || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {result?.create_ddl && (
            <div className="space-y-1.5">
              <div className="text-[11px] font-semibold uppercase tracking-wider text-[#6E788C]">
                Table DDL (`SHOW CREATE TABLE`)
              </div>
              <pre className="overflow-x-auto rounded border border-[#1E2430] bg-[#0F131A] p-3 font-mono text-[11.5px] text-[#CBD5E1]">
                {result.create_ddl}
              </pre>
            </div>
          )}
        </div>
      )}

      {/* INSERT NEW ROW DRAWER */}
      {showInsertModal && (
        <div
          className="fixed inset-0 z-50 flex justify-end bg-black/55 backdrop-blur-[1px]"
          onClick={() => setShowInsertModal(false)}
        >
          <form
            onClick={(e) => e.stopPropagation()}
            onSubmit={(e) => {
              e.preventDefault();
              const payload: Record<string, any> = {};
              for (const col of columns) {
                const isAuto = (col.extra || '').toLowerCase().includes('auto_increment');
                if (newRowNulls[col.name]) {
                  if (!isAuto) {
                    payload[col.name] = null;
                  }
                } else {
                  const raw = newRowValues[col.name] ?? '';
                  const dt = col.data_type.toLowerCase();
                  if (
                    (dt.includes('int') || dt === 'decimal' || dt === 'float' || dt === 'double') &&
                    raw.trim() !== '' &&
                    !Number.isNaN(Number(raw))
                  ) {
                    payload[col.name] = Number(raw);
                  } else {
                    payload[col.name] = raw;
                  }
                }
              }
              setInsertedRows((prev) => [
                ...prev,
                { tempId: `${Date.now()}-${Math.random()}`, values: payload },
              ]);
              setShowInsertModal(false);
            }}
            className="wb-panel flex h-full w-[430px] flex-col border-l shadow-2xl"
          >
            <div className="flex h-10 items-center justify-between border-b border-[#1E2430] px-4 select-none">
              <span className="font-semibold text-[#F1F5F9]">
                Insert Row into `{selectedTable}`
              </span>
              <button type="button" onClick={() => setShowInsertModal(false)}>
                <X className="h-4 w-4 text-[#7A8499]" />
              </button>
            </div>

            <div className="flex-1 space-y-3 overflow-y-auto p-4 text-xs">
              {columns.map((col) => {
                const isNull = !!newRowNulls[col.name];
                const isAuto = (col.extra || '').toLowerCase().includes('auto_increment');
                return (
                  <div key={col.name} className="space-y-1">
                    <div className="flex items-center justify-between">
                      <label className="font-mono text-[11px] font-medium text-[#E5E9F0]">
                        {col.name}{' '}
                        <span className="text-[10px] font-normal text-[#6E788C]">
                          ({col.column_type}
                          {isAuto ? ' · auto_increment' : ''})
                        </span>
                      </label>
                      {(col.nullable || isAuto) && (
                        <label className="flex cursor-pointer items-center gap-1 text-[10.5px] text-[#8B95A7]">
                          <input
                            type="checkbox"
                            checked={isNull}
                            onChange={(e) =>
                              setNewRowNulls((prev) => ({
                                ...prev,
                                [col.name]: e.target.checked,
                              }))
                            }
                          />
                          <span>{isAuto ? 'Auto / NULL' : 'NULL'}</span>
                        </label>
                      )}
                    </div>
                    <input
                      disabled={isNull}
                      value={isNull ? '' : newRowValues[col.name] ?? ''}
                      placeholder={isNull ? (isAuto ? 'AUTO_INCREMENT' : 'NULL') : ''}
                      onChange={(e) =>
                        setNewRowValues((prev) => ({
                          ...prev,
                          [col.name]: e.target.value,
                        }))
                      }
                      className="wb-input w-full rounded px-2.5 py-1.5 font-mono text-[11.5px] disabled:opacity-45"
                    />
                  </div>
                );
              })}
            </div>

            <div className="border-t border-[#1E2430] p-3.5 select-none">
              <button
                type="submit"
                className="flex w-full items-center justify-center gap-1.5 rounded bg-emerald-500 px-3 py-1.5 text-xs font-semibold text-[#06130D] hover:bg-emerald-400"
              >
                <Plus className="h-3.5 w-3.5" /> Stage Row for Commit
              </button>
            </div>
          </form>
        </div>
      )}

      {/* SQL PREVIEW MODAL */}
      {showSQLPreview && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
          onClick={() => setShowSQLPreview(false)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="wb-panel flex max-h-[80vh] w-full max-w-2xl flex-col rounded border border-[#252E3F] shadow-2xl"
          >
            <div className="flex h-10 items-center justify-between border-b border-[#1E2430] px-4 select-none">
              <span className="font-semibold text-[#F1F5F9]">
                Transaction SQL Preview ({previewStatements.length} statement(s))
              </span>
              <button onClick={() => setShowSQLPreview(false)}>
                <X className="h-4 w-4 text-[#7A8499]" />
              </button>
            </div>

            <pre className="flex-1 overflow-auto bg-[#090C10] p-4 font-mono text-[11.5px] leading-relaxed text-emerald-200">
              {['BEGIN;', ...previewStatements, 'COMMIT;'].join('\n')}
            </pre>

            <div className="flex justify-end gap-2 border-t border-[#1E2430] p-3 select-none">
              <button
                onClick={() => setShowSQLPreview(false)}
                className="rounded border border-[#252E3F] bg-[#141923] px-3 py-1 text-xs text-[#CBD5E1] hover:text-white"
              >
                Close
              </button>
              <button
                onClick={handleCommitChanges}
                disabled={committing}
                className="rounded bg-emerald-500 px-3 py-1 text-xs font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-50"
              >
                {committing ? 'Committing...' : 'Execute Transaction'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};