import React, { useState } from 'react';
import { Check, Copy, Lock, RotateCcw, ShieldCheck, X } from 'lucide-react';
import type { BackupRecord } from '../types';

interface Props {
  record: BackupRecord | null;
  onClose: () => void;
  onRestoreRecord: (rec: BackupRecord) => void;
  onVerifyRecord: (rec: BackupRecord) => void;
  formatBytes: (b: number) => string;
}

export function HistoryInspector({ record, onClose, onRestoreRecord, onVerifyRecord, formatBytes }: Props) {
  const [copiedField, setCopiedField] = useState<string | null>(null);

  if (!record) return null;

  const copyText = async (label: string, val?: string) => {
    if (!val) return;
    await navigator.clipboard.writeText(val);
    setCopiedField(label);
    setTimeout(() => setCopiedField(null), 1500);
  };

  const ratio =
    record.uncompressed_size_bytes > 0 && record.file_size_bytes > 0
      ? `${((1 - record.file_size_bytes / record.uncompressed_size_bytes) * 100).toFixed(0)}% saved`
      : '—';

  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/55 backdrop-blur-[1px]" onClick={onClose}>
      <aside
        className="flex h-full w-[440px] flex-col border-l border-[#222630] bg-[#111317] shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-[#222630] px-5 py-3.5 select-none">
          <div>
            <p className="text-[11px] font-medium uppercase tracking-wider text-[#7A8291]">Archive Manifest</p>
            <h3 className="mt-0.5 text-sm font-semibold text-[#F3F4F6]">{record.connection_name}</h3>
          </div>
          <button
            onClick={onClose}
            className="rounded-md p-1.5 text-[#8A93A5] hover:bg-[#1B1F27] hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 space-y-5 overflow-y-auto p-5">
          {/* Quick Actions */}
          <div className="grid grid-cols-2 gap-2.5 select-none">
            <button
              disabled={record.status !== 'success'}
              onClick={() => onVerifyRecord(record)}
              className="flex items-center justify-center gap-2 rounded-md border border-[#2A303D] bg-[#161920] px-3 py-2 text-xs font-medium text-[#E6E8EC] hover:border-emerald-500/50 hover:text-emerald-300 disabled:opacity-40"
            >
              <ShieldCheck className="h-3.5 w-3.5 text-emerald-400" />
              Verify Integrity
            </button>
            <button
              disabled={record.status !== 'success'}
              onClick={() => onRestoreRecord(record)}
              className="flex items-center justify-center gap-2 rounded-md bg-emerald-500 px-3 py-2 text-xs font-semibold text-[#07130E] hover:bg-emerald-400 disabled:opacity-40"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              Restore Archive
            </button>
          </div>

          {/* Core Metrics */}
          <div className="surface-elevated divide-y divide-[#232732] rounded-lg text-xs">
            <div className="flex justify-between px-3.5 py-2.5">
              <span className="text-[#8A93A5]">Databases</span>
              <span className="font-medium text-[#E6E8EC]">{record.databases?.join(', ') || '—'}</span>
            </div>
            <div className="flex justify-between px-3.5 py-2.5">
              <span className="text-[#8A93A5]">Format & Cipher</span>
              <span className="inline-flex items-center gap-1.5 font-mono text-[#E6E8EC]">
                {record.format}
                {record.encrypted ? (
                  <span className="inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] text-amber-300">
                    <Lock className="h-2.5 w-2.5" /> AES-256-GCM
                  </span>
                ) : (
                  <span className="text-[#6E7685]">Unencrypted</span>
                )}
              </span>
            </div>
            <div className="flex justify-between px-3.5 py-2.5 tabular-nums">
              <span className="text-[#8A93A5]">Archive Size</span>
              <span className="font-medium text-[#E6E8EC]">
                {formatBytes(record.file_size_bytes)}{' '}
                <span className="text-[#7A8291]">({ratio})</span>
              </span>
            </div>
            <div className="flex justify-between px-3.5 py-2.5 tabular-nums">
              <span className="text-[#8A93A5]">Raw SQL Size</span>
              <span className="text-[#C8CDD6]">{formatBytes(record.uncompressed_size_bytes)}</span>
            </div>
            <div className="flex justify-between px-3.5 py-2.5 tabular-nums">
              <span className="text-[#8A93A5]">Duration</span>
              <span className="text-[#C8CDD6]">
                {record.duration_ms > 0 ? `${(record.duration_ms / 1000).toFixed(2)}s` : '< 0.1s'}
              </span>
            </div>
            <div className="flex justify-between px-3.5 py-2.5">
              <span className="text-[#8A93A5]">Verification</span>
              <span className="font-medium text-emerald-400">{record.verification_status || 'Unverified'}</span>
            </div>
          </div>

          {/* File Path */}
          <div className="space-y-1.5">
            <div className="flex items-center justify-between text-[11px] font-medium text-[#8A93A5] select-none">
              <span>FILE PATH</span>
              <button
                onClick={() => copyText('path', record.file_path)}
                className="inline-flex items-center gap-1 text-[#9AA3B5] hover:text-white"
              >
                {copiedField === 'path' ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                {copiedField === 'path' ? 'Copied' : 'Copy'}
              </button>
            </div>
            <div className="break-all rounded-md border border-[#232732] bg-[#0B0C0E] p-2.5 font-mono text-[11px] text-[#C8CDD6] select-all">
              {record.file_path || '—'}
            </div>
          </div>

          {/* SHA-256 Digests */}
          {record.uncompressed_sha256 && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-[11px] font-medium text-[#8A93A5] select-none">
                <span>UNCOMPRESSED SQL SHA-256</span>
                <button
                  onClick={() => copyText('sql_sha', record.uncompressed_sha256)}
                  className="inline-flex items-center gap-1 text-[#9AA3B5] hover:text-white"
                >
                  {copiedField === 'sql_sha' ? (
                    <Check className="h-3 w-3 text-emerald-400" />
                  ) : (
                    <Copy className="h-3 w-3" />
                  )}
                  {copiedField === 'sql_sha' ? 'Copied' : 'Copy'}
                </button>
              </div>
              <div className="break-all rounded-md border border-[#232732] bg-[#0B0C0E] p-2.5 font-mono text-[11px] text-[#9AA3B5] select-all">
                {record.uncompressed_sha256}
              </div>
            </div>
          )}

          {record.error_message && (
            <div className="rounded-md border border-rose-500/30 bg-rose-500/10 p-3 text-xs text-rose-200">
              {record.error_message}
            </div>
          )}
        </div>
      </aside>
    </div>
  );
}