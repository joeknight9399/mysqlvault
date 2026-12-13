import React, { useState } from 'react';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  FileArchive,
  Lock,
  RotateCcw,
  ShieldCheck,
  X,
} from 'lucide-react';
import type { BackupRecord } from '../types';

interface Props {
  record: BackupRecord | null;
  onClose: () => void;
  onRestoreRecord: (rec: BackupRecord) => void;
  onVerifyRecord: (rec: BackupRecord) => void;
  formatBytes: (b: number) => string;
}

export function ArchiveInspectorPane({
  record,
  onClose,
  onRestoreRecord,
  onVerifyRecord,
  formatBytes,
}: Props) {
  const [copiedField, setCopiedField] = useState<string | null>(null);

  const copyText = async (label: string, val?: string) => {
    if (!val) return;
    await navigator.clipboard.writeText(val);
    setCopiedField(label);
    setTimeout(() => setCopiedField(null), 1500);
  };

  if (!record) {
    return (
      <aside className="wb-panel flex w-[330px] shrink-0 flex-col items-center justify-center border-l p-6 text-center select-none">
        <FileArchive className="h-7 w-7 text-[#343E52]" />
        <p className="mt-2.5 text-xs font-medium text-[#8B95A7]">No Archive Selected</p>
        <p className="mt-1 text-[11px] leading-relaxed text-[#5C6678]">
          Select any row in the ledger to inspect its container manifest, SHA-256 digests, or verification diagnostics.
        </p>
      </aside>
    );
  }

  const savedPct =
    record.uncompressed_size_bytes > 0 &&
    record.file_size_bytes > 0 &&
    record.file_size_bytes < record.uncompressed_size_bytes
      ? Math.round((1 - record.file_size_bytes / record.uncompressed_size_bytes) * 100)
      : null;

  const isVerified = record.verification_status?.toLowerCase().startsWith('verified');
  const isVerifyFailed = record.verification_status?.toLowerCase().startsWith('failed');

  return (
    <aside className="wb-panel flex w-[340px] shrink-0 flex-col border-l">
      {/* Inspector Header */}
      <div className="flex h-9 shrink-0 items-center justify-between border-b border-[#1E2430] px-3.5 select-none">
        <div className="flex items-center gap-2">
          <span className="text-[11px] font-semibold uppercase tracking-wider text-[#7A8499]">
            Inspector
          </span>
          <span className="rounded bg-[#181E29] px-1.5 py-0.5 font-mono text-[10px] text-[#9AA5B8]">
            {record.format}
          </span>
        </div>
        <button
          onClick={onClose}
          title="Close inspector"
          className="rounded p-1 text-[#6E788C] hover:bg-[#19202C] hover:text-[#E5E9F0]"
        >
          <X className="h-3.5 w-3.5" />
        </button>
      </div>

      <div className="flex-1 space-y-4 overflow-y-auto p-3.5">
        {/* Title & Primary Actions */}
        <div>
          <div className="flex items-center justify-between gap-2">
            <h3 className="truncate text-[13px] font-semibold text-[#F1F5F9]">
              {record.databases?.join(', ') || 'Unknown Schema'}
            </h3>
            <span className="shrink-0 font-mono text-[11px] text-[#7A8499]">
              {record.connection_name}
            </span>
          </div>
          <p className="mt-0.5 tabular-nums text-[11px] text-[#6E788C]">
            {new Date(record.started_at).toLocaleString()}
          </p>

          <div className="mt-3 grid grid-cols-2 gap-2 select-none">
            <button
              disabled={record.status !== 'success'}
              onClick={() => onVerifyRecord(record)}
              className="flex items-center justify-center gap-1.5 rounded border border-[#252E3F] bg-[#161B24] px-2.5 py-1.5 text-[11.5px] font-medium text-[#E5E9F0] hover:border-emerald-500/50 hover:text-emerald-300 disabled:opacity-40"
            >
              <ShieldCheck className="h-3.5 w-3.5 text-emerald-400" />
              Verify
            </button>
            <button
              disabled={record.status !== 'success'}
              onClick={() => onRestoreRecord(record)}
              className="flex items-center justify-center gap-1.5 rounded bg-emerald-500 px-2.5 py-1.5 text-[11.5px] font-semibold text-[#06130D] hover:bg-emerald-400 disabled:opacity-40"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              Restore
            </button>
          </div>
        </div>

        {/* Verification / Diagnostic Status Box */}
        <div
          className={`rounded border p-2.5 text-[11.5px] ${
            isVerified
              ? 'border-emerald-500/25 bg-emerald-500/8 text-emerald-200'
              : isVerifyFailed || record.status === 'failed'
              ? 'border-rose-500/30 bg-rose-500/10 text-rose-200'
              : 'border-[#222937] bg-[#0D1015] text-[#9AA5B8]'
          }`}
        >
          <div className="flex items-center gap-1.5 font-medium">
            {isVerified ? (
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
            ) : isVerifyFailed || record.status === 'failed' ? (
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-rose-400" />
            ) : (
              <Clock className="h-3.5 w-3.5 shrink-0 text-[#7A8499]" />
            )}
            <span>
              {isVerified
                ? record.verification_status
                : isVerifyFailed
                ? 'Verification Failed'
                : record.status === 'failed'
                ? 'Backup Job Failed'
                : 'Not Yet Verified'}
            </span>
          </div>
          {(isVerifyFailed || record.error_message) && (
            <p className="mt-1.5 break-words font-mono text-[11px] leading-relaxed opacity-90">
              {isVerifyFailed ? record.verification_status : record.error_message}
            </p>
          )}
        </div>

        {/* Metadata Key-Value Grid */}
        <div className="divide-y divide-[#1C222E] rounded border border-[#1E2430] bg-[#0D1015] text-[11.5px]">
          <div className="flex items-center justify-between px-3 py-2">
            <span className="text-[#7A8499]">Container</span>
            <span className="inline-flex items-center gap-1.5 font-mono text-[#E5E9F0]">
              {record.format}
              {record.encrypted && (
                <span className="inline-flex items-center gap-1 rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300">
                  <Lock className="h-2.5 w-2.5" /> AES-256-GCM
                </span>
              )}
            </span>
          </div>
          <div className="flex items-center justify-between px-3 py-2 tabular-nums">
            <span className="text-[#7A8499]">Stored Size</span>
            <span className="font-medium text-[#E5E9F0]">
              {formatBytes(record.file_size_bytes)}
              {savedPct !== null && (
                <span className="ml-1.5 text-emerald-400">(-{savedPct}%)</span>
              )}
            </span>
          </div>
          <div className="flex items-center justify-between px-3 py-2 tabular-nums">
            <span className="text-[#7A8499]">Raw SQL Stream</span>
            <span className="text-[#B8C0CE]">{formatBytes(record.uncompressed_size_bytes)}</span>
          </div>
          <div className="flex items-center justify-between px-3 py-2 tabular-nums">
            <span className="text-[#7A8499]">Duration</span>
            <span className="text-[#B8C0CE]">
              {record.duration_ms > 0 ? `${(record.duration_ms / 1000).toFixed(2)}s` : '< 0.1s'}
            </span>
          </div>
        </div>

        {/* File Path */}
        <div className="space-y-1">
          <div className="flex items-center justify-between text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C] select-none">
            <span>Artifact Path</span>
            <button
              onClick={() => copyText('path', record.file_path)}
              className="inline-flex items-center gap-1 text-[#8B95A7] hover:text-white"
            >
              {copiedField === 'path' ? (
                <Check className="h-3 w-3 text-emerald-400" />
              ) : (
                <Copy className="h-3 w-3" />
              )}
              {copiedField === 'path' ? 'Copied' : 'Copy'}
            </button>
          </div>
          <div className="break-all rounded border border-[#1E2430] bg-[#090C10] p-2 font-mono text-[10.5px] text-[#B8C0CE] select-all">
            {record.file_path || '—'}
          </div>
        </div>

        {/* SHA-256 Digest */}
        {record.uncompressed_sha256 && (
          <div className="space-y-1">
            <div className="flex items-center justify-between text-[10.5px] font-semibold uppercase tracking-wider text-[#6E788C] select-none">
              <span>Uncompressed SHA-256</span>
              <button
                onClick={() => copyText('sha', record.uncompressed_sha256)}
                className="inline-flex items-center gap-1 text-[#8B95A7] hover:text-white"
              >
                {copiedField === 'sha' ? (
                  <Check className="h-3 w-3 text-emerald-400" />
                ) : (
                  <Copy className="h-3 w-3" />
                )}
                {copiedField === 'sha' ? 'Copied' : 'Copy'}
              </button>
            </div>
            <div className="break-all rounded border border-[#1E2430] bg-[#090C10] p-2 font-mono text-[10.5px] text-[#8B95A7] select-all">
              {record.uncompressed_sha256}
            </div>
          </div>
        )}
      </div>
    </aside>
  );
}