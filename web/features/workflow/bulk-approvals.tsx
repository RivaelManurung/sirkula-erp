"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert, ShieldCheck } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { DataTable, EmptyState } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { formatDecimal } from "@/lib/decimal";
import { computeBulkApprovalTotal } from "@/lib/asset-budget-labels";
import { screens } from "@/lib/navigation";
import { approvalDocumentHref, docLabel } from "./labels";
import { confirmDialog } from "@/lib/confirm";

type Approval = { id: string; docType: string; docNumber: string | null; amount: string; requiredRole: string; requestedAt: string; docId?: string; partyName?: string; docDate?: string; canDecide: boolean };
type BulkResult = {
  totalAmount: string; successCount: number; failedCount: number;
  results: { id: string; docNumber: string | null; amount: string; ok: boolean; message: string }[];
};

export function BulkApprovalsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const [all, setAll] = useState<Approval[]>();
  const [docType, setDocType] = useState("");
  const [selected, setSelected] = useState<string[]>([]);
  const [reason, setReason] = useState("");
  const [result, setResult] = useState<BulkResult>();
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Approval[] }>("/approvals?status=menunggu")
      .then((r) => { setAll(r.data.filter((a) => a.canDecide)); setProblem(""); })
      .catch((e: unknown) => { setAll([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat persetujuan."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const types = Array.from(new Set((all ?? []).map((a) => a.docType)));
  const activeType = types.includes(docType) ? docType : types[0] ?? "";
  const rows = (all ?? []).filter((a) => a.docType === activeType);
  const chosen = rows.filter((a) => selected.includes(a.id));

  async function decide(decision: "setujui" | "tolak") {
    if (decision === "tolak" && !reason.trim()) { setProblem("Alasan wajib diisi untuk menolak."); return; }
    const total = formatDecimal(computeBulkApprovalTotal(chosen));
    if (!await confirmDialog(`${decision === "setujui" ? "Setujui" : "Tolak"} ${chosen.length} dokumen senilai ${total}?`)) return;
    setBusy(true); setProblem(""); setResult(undefined);
    try {
      const r = await api<{ data: BulkResult }>("/approvals/bulk-decide", {
        method: "POST",
        body: JSON.stringify({ docType: activeType, ids: chosen.map((a) => a.id), decision, reason: reason.trim() }),
      });
      setResult(r.data); setSelected([]); setReason(""); setRevision((v) => v + 1);
    } catch (e) { setProblem(e instanceof ApiError ? e.message : "Gagal memproses persetujuan."); }
    setBusy(false);
  }

  const failures = result?.results.filter((r) => !r.ok) ?? [];
  return <>
    <PageHeader title={screen.title} />
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {result && <p className="notice" role="status">
      {result.successCount} berhasil (total {formatDecimal(result.totalAmount)}){result.failedCount > 0 ? `, ${result.failedCount} gagal.` : "."}
      {failures.map((f) => <span key={f.id}><br />{f.docNumber || "Belum bernomor"}: {f.message}</span>)}
    </p>}
    {types.length > 0 && <div className="filters">
      <label className="filter-field"><span>Jenis</span>
        <Select value={activeType} onChange={(e) => { setDocType(e.target.value); setSelected([]); }}>
          {types.map((t) => <option key={t} value={t}>{docLabel(t)}</option>)}
        </Select></label>
      <label className="filter-field"><span>Alasan</span>
        <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Wajib untuk tolak" /></label>
      <span className="muted">Terpilih {chosen.length} · Total {formatDecimal(computeBulkApprovalTotal(chosen))}</span>
    </div>}
    {!all ? <EmptyState icon={CircleAlert} title="Memuat persetujuan…" />
      : rows.length === 0 ? <EmptyState icon={ShieldCheck} title="Tidak ada yang menunggu Anda" />
        : <DataTable rows={rows} title="Menunggu keputusan Anda" selectable selectedIds={selected} onSelectionChange={setSelected}
          bulkActions={<>
            <button type="button" className="button primary" disabled={busy || chosen.length === 0} onClick={() => void decide("setujui")}>Setujui</button>
            <button type="button" className="button" disabled={busy || chosen.length === 0} onClick={() => void decide("tolak")}>Tolak</button>
          </>}
          columns={[
            { key: "docNumber", label: "Nomor", render: (r) => {
              const href = approvalDocumentHref(r);
              const label = r.docNumber || "Belum bernomor";
              return href ? <Link href={href}>{label}</Link> : label;
            } },
            { key: "partyName", label: "Pihak terkait", render: (r) => r.partyName || "—" },
            { key: "docDate", label: "Tanggal dokumen", nowrap: true, render: (r) => showDate(r.docDate ?? "") },
            { key: "requestedAt", label: "Diajukan", render: (r) => showDate(r.requestedAt, true) },
            { key: "requiredRole", label: "Peran penyetuju", render: (r) => r.requiredRole },
            { key: "amount", label: "Nilai", numeric: true, render: (r) => r.amount ? formatDecimal(r.amount) : "—" },
          ]} />}
  </>;
}
