import React, { useState } from 'react';
import { EyeOff, Plus, Sparkles, Trash2 } from 'lucide-react';
import type { ColumnInfo, MaskRule, MaskStrategy } from '../types';

interface Props {
  rules: MaskRule[];
  onChange: (next: MaskRule[]) => void;
  availableTables: string[];
  columnsByTable: Record<string, ColumnInfo[]>;
  onEnsureColumnsLoaded: (tableName: string) => void;
  onAutoDetectPII: () => Promise<void>;
  autoDetecting?: boolean;
}

const STRATEGIES: { value: MaskStrategy; label: string }[] = [
  { value: 'email', label: 'Email (user_hash@domain)' },
  { value: 'phone', label: 'Phone (+25*******5678)' },
  { value: 'hash', label: 'Hash (SHA-256 Join-Safe)' },
  { value: 'partial', label: 'Partial (Keep First/Last 2)' },
  { value: 'redact', label: 'Redact ([REDACTED])' },
  { value: 'null', label: 'Nullify (SQL NULL)' },
  { value: 'fake', label: 'Synthetic (Masked_hex)' },
];

export function MaskingRulesEditor({
  rules,
  onChange,
  availableTables,
  columnsByTable,
  onEnsureColumnsLoaded,
  onAutoDetectPII,
  autoDetecting = false,
}: Props) {
  const [expanded, setExpanded] = useState(false);

  const addRule = () => {
    setExpanded(true);
    const defaultTable = availableTables[0] || '*';
    if (defaultTable !== '*') {
      onEnsureColumnsLoaded(defaultTable);
    }
    onChange([
      ...rules,
      { table: defaultTable, column: '', strategy: 'redact' },
    ]);
  };

  const updateRule = (idx: number, patch: Partial<MaskRule>) => {
    const next = rules.map((r, i) => (i === idx ? { ...r, ...patch } : r));
    if (patch.table && patch.table !== '*') {
      onEnsureColumnsLoaded(patch.table);
    }
    onChange(next);
  };

  const removeRule = (idx: number) => {
    onChange(rules.filter((_, i) => i !== idx));
  };

  return (
    <div className="rounded border border-[#222937] bg-[#0B0E14] p-2.5">
      <div className="flex items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex items-center gap-1.5 text-left text-[11px] font-medium text-[#CBD5E1] hover:text-white"
        >
          <EyeOff className="h-3.5 w-3.5 text-amber-400" />
          <span>PII Data Masking on Export</span>
          <span className="font-mono text-[10.5px] text-amber-400">
            ({rules.length === 0 ? 'Off' : `${rules.length} rule${rules.length === 1 ? '' : 's'}`})
          </span>
        </button>

        <div className="flex items-center gap-1.5 text-[10.5px]">
          {availableTables.length > 0 && (
            <button
              type="button"
              disabled={autoDetecting}
              onClick={async () => {
                setExpanded(true);
                await onAutoDetectPII();
              }}
              className="flex items-center gap-1 rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-amber-300 hover:bg-amber-500/20 disabled:opacity-50"
            >
              <Sparkles className="h-3 w-3" />
              {autoDetecting ? 'Scanning...' : 'Auto-Detect PII'}
            </button>
          )}
          <button
            type="button"
            onClick={addRule}
            className="flex items-center gap-1 rounded border border-[#222937] bg-[#141923] px-1.5 py-0.5 text-[#CBD5E1] hover:text-white"
          >
            <Plus className="h-3 w-3" />
            Add Rule
          </button>
        </div>
      </div>

      {expanded && (
        <div className="mt-2.5 space-y-2 border-t border-[#1A202C] pt-2.5">
          {rules.length === 0 ? (
            <p className="text-[11px] text-[#6E788C]">
              No masking rules active. Click <strong className="text-[#CBD5E1]">Auto-Detect PII</strong> or{' '}
              <strong className="text-[#CBD5E1]">Add Rule</strong> to sanitize sensitive columns before writing to disk.
            </p>
          ) : (
            <div className="max-h-[180px] space-y-1.5 overflow-y-auto pr-1">
              {rules.map((rule, idx) => {
                const cols = columnsByTable[rule.table] || [];
                const listId = `mask-cols-${idx}`;
                return (
                  <div
                    key={idx}
                    className="grid grid-cols-[1fr_1fr_1.15fr_auto] items-center gap-1.5 rounded bg-[#121722] p-1.5"
                  >
                    {availableTables.length > 0 ? (
                      <select
                        value={rule.table}
                        onChange={(e) => updateRule(idx, { table: e.target.value })}
                        className="wb-input rounded px-1.5 py-1 font-mono text-[11px]"
                      >
                        <option value="*">* (all tables)</option>
                        {availableTables.map((t) => (
                          <option key={t} value={t}>
                            {t}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <input
                        value={rule.table}
                        onChange={(e) => updateRule(idx, { table: e.target.value })}
                        placeholder="table or *"
                        className="wb-input rounded px-1.5 py-1 font-mono text-[11px]"
                      />
                    )}

                    <div>
                      <input
                        list={listId}
                        value={rule.column}
                        onChange={(e) => updateRule(idx, { column: e.target.value })}
                        placeholder="column_name"
                        className="wb-input w-full rounded px-1.5 py-1 font-mono text-[11px]"
                      />
                      {cols.length > 0 && (
                        <datalist id={listId}>
                          {cols.map((c) => (
                            <option key={c.name} value={c.name} />
                          ))}
                        </datalist>
                      )}
                    </div>

                    <select
                      value={rule.strategy}
                      onChange={(e) =>
                        updateRule(idx, { strategy: e.target.value as MaskStrategy })
                      }
                      className="wb-input rounded px-1.5 py-1 text-[11px]"
                    >
                      {STRATEGIES.map((s) => (
                        <option key={s.value} value={s.value}>
                          {s.label}
                        </option>
                      ))}
                    </select>

                    <button
                      type="button"
                      onClick={() => removeRule(idx)}
                      title="Remove rule"
                      className="rounded p-1 text-[#6E788C] hover:bg-[#1E2534] hover:text-rose-400"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}
    </div>
  );
}