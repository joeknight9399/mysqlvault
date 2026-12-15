import React, { useMemo, useState } from 'react';
import { CheckSquare, Search, Square, Table2 } from 'lucide-react';

interface Props {
  label: string;
  availableTables: string[];
  selectedTables: string[]; // empty array = all tables included
  onChange: (nextSelected: string[]) => void;
}

export function TableSelectorBox({
  label,
  availableTables,
  selectedTables,
  onChange,
}: Props) {
  const [filter, setFilter] = useState('');
  const allSelected = selectedTables.length === 0;

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return availableTables;
    return availableTables.filter((t) => t.toLowerCase().includes(q));
  }, [availableTables, filter]);

  if (availableTables.length === 0) return null;

  const toggleTable = (tbl: string) => {
    if (allSelected) {
      // Transition from "All" to all-except-clicked
      onChange(availableTables.filter((t) => t !== tbl));
      return;
    }
    const exists = selectedTables.includes(tbl);
    const next = exists
      ? selectedTables.filter((t) => t !== tbl)
      : [...selectedTables, tbl];
    if (next.length === availableTables.length) {
      onChange([]);
    } else {
      onChange(next);
    }
  };

  return (
    <div className="rounded border border-[#222937] bg-[#0B0E14] p-2.5">
      <div className="flex items-center justify-between gap-2 pb-2">
        <span className="text-[11px] font-medium text-[#CBD5E1]">
          {label}{' '}
          <span className="font-mono text-[10.5px] text-sky-400">
            ({allSelected ? `All ${availableTables.length}` : `${selectedTables.length} of ${availableTables.length}`})
          </span>
        </span>
        <div className="flex items-center gap-1.5 text-[10.5px]">
          <button
            type="button"
            onClick={() => onChange([])}
            className="rounded border border-[#222937] bg-[#141923] px-1.5 py-0.5 text-[#CBD5E1] hover:text-white"
          >
            All
          </button>
          <button
            type="button"
            onClick={() => onChange(['__none__'])}
            className="rounded border border-[#222937] bg-[#141923] px-1.5 py-0.5 text-[#CBD5E1] hover:text-white"
          >
            None
          </button>
        </div>
      </div>

      {availableTables.length > 6 && (
        <div className="relative mb-2">
          <Search className="pointer-events-none absolute left-2 top-1/2 h-3 w-3 -translate-y-1/2 text-[#5C6678]" />
          <input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder="Filter tables..."
            className="wb-input w-full rounded py-1 pl-6 pr-2 text-[11px]"
          />
        </div>
      )}

      <div className="grid max-h-[130px] grid-cols-2 gap-1 overflow-y-auto pr-1">
        {filtered.map((tbl) => {
          const checked = allSelected || selectedTables.includes(tbl);
          return (
            <button
              key={tbl}
              type="button"
              onClick={() => toggleTable(tbl)}
              className={`flex items-center gap-1.5 rounded px-2 py-1 text-left font-mono text-[11px] ${
                checked
                  ? 'bg-[#162030] text-[#F1F5F9]'
                  : 'text-[#6E788C] hover:bg-[#131823] hover:text-[#CBD5E1]'
              }`}
            >
              {checked ? (
                <CheckSquare className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
              ) : (
                <Square className="h-3.5 w-3.5 shrink-0 text-[#4B5568]" />
              )}
              <Table2 className="h-3 w-3 shrink-0 text-sky-400/75" />
              <span className="truncate">{tbl}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}