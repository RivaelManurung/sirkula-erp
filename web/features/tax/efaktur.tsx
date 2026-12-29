"use client";

import { today } from "@/lib/business-date";
import { Select } from "@/components/select";
import { MonthInput } from "@/components/month-input";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Download, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { efakturStatusLabels } from "@/lib/finance-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
const txt = (r: Rec, k: string, fallback = "—") => (r[k] == null || r[k] === "" ? fallback : String(r[k]));

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function EFakturScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [period, setPeriod] = useState(() => today().slice(0, 7));
  const [statusFilter, setStatusFilter] = useState("");
  const [rows, setRows] = useState<Rec[]>();
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [editTarget, setEditTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const qs = new URLSearchParams();
    if (period) qs.set("period", period);
    if (statusFilter) qs.set("status", statusFilter);
    api<{ data: Rec[] }>(`/tax/efaktur${qs.size ? `?${qs}` : ""}`)
      .then((r) => { setRows((r.data ?? []).map((x) => ({ ...x, id: String(x.invoiceId ?? x.id) }))); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat data e-Faktur."); });
  }, [period, statusFilter, revision]);

  async function exportCoretax() {
    setProblem(""); setNotice("");
    try {
      const response = await fetch("/api/tax/coretax/export", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ period, invoiceIds: selectedIds }),
      });
      if (!response.ok) {
        const err = await response.json().catch(() => null);
        throw new Error(err?.error?.message ?? "Gagal mengekspor XML Coretax.");
      }
      const xml = await response.text();
      const blob = new Blob([xml], { type: "application/xml;charset=utf-8" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `coretax-${period || "ekspor"}.xml`;
      a.click();
      URL.revokeObjectURL(url);
      setNotice("XML Coretax berhasil diunduh. Status faktur diperbarui menjadi diekspor.");
      setSelectedIds([]);
      setRevision((v) => v + 1);
    } catch (e) {
      setProblem((e as Error).message);
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canPost = has(user, ["tax:post", "invoices_payments:post"]);
  const canExport = has(user, ["tax:export", "tax:view"]);

  return <>
    <PageHeader title={screen.title}>
      {canExport && (
        <button type="button" className="button primary" onClick={() => void exportCoretax()}>
          <Download /> Ekspor XML Coretax
        </button>
      )}
    </PageHeader>
    <p className="muted" style={{ marginBottom: 12 }}>
      <Status tone="warn">Skema XML belum diverifikasi</Status> — periksa kembali file XML sebelum diimpor manual ke Coretax.
    </p>
    <div className="report-filters inline-filters">
      <label className="form-field"><span>Masa pajak</span><MonthInput value={period} onChange={(e) => setPeriod(e.target.value)} /></label>
      <label className="form-field"><span>Status e-Faktur</span>
        <Select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)}>
          <option value="">Semua status</option>
          {Object.entries(efakturStatusLabels).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
        </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat e-Faktur…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada faktur pajak keluaran" description="Faktur penjualan yang sudah diposting akan tampil di sini." />
        : <DataTable
          rows={rows}
          title="Daftar e-Faktur keluaran"
          selectable={canExport}
          selectedIds={selectedIds}
          onSelectionChange={setSelectedIds}
          columns={[
            { key: "docNumber", label: "No. faktur", render: (r) => txt(r, "docNumber") },
            { key: "customerName", label: "Pelanggan", render: (r) => txt(r, "customerName") },
            { key: "postingDate", label: "Tanggal", render: (r) => txt(r, "postingDate") },
            { key: "netAmount", label: "Nilai sebelum pajak", numeric: true, detailOnly: true, render: (r) => r.netAmount == null ? "—" : formatDecimal(String(r.netAmount)) },
            { key: "dpp", label: "DPP PPN", numeric: true, render: (r) => formatDecimal(String(r.dpp ?? "0")) },
            { key: "taxTotal", label: "PPN", numeric: true, render: (r) => formatDecimal(String(r.taxTotal ?? "0")) },
            { key: "efakturNumber", label: "NSFP / No. e-Faktur", render: (r) => txt(r, "efakturNumber") },
            { key: "efakturStatus", label: "Status", render: (r) => {
              const st = efakturStatusLabels[String(r.efakturStatus ?? "belum")] ?? { label: String(r.efakturStatus ?? "—") };
              return <Status tone={st.tone}>{st.label}</Status>;
            } },
            { key: "id", label: "Aksi", render: (r) => canPost ? (
              <button type="button" className="button" onClick={() => setEditTarget(r)}>Ubah status</button>
            ) : "—" },
          ]}
        />}

    {editTarget && (
      <DocumentForm
        title="Perbarui status e-Faktur"
        submitLabel="Simpan status"
        fields={[
          { name: "status", label: "Status baru", kind: "select", required: true, value: String(editTarget.efakturStatus ?? "disetujui_djp"), options: [
            { value: "disetujui_djp", label: "Disetujui DJP" },
            { value: "pengganti", label: "Pengganti" },
            { value: "batal", label: "Batal" },
          ] },
          { name: "efakturNumber", label: "Nomor e-Faktur (NSFP)", value: String(editTarget.efakturNumber ?? "") },
          { name: "taxTransactionCode", label: "Kode transaksi (mis. 04)", value: String(editTarget.taxTransactionCode ?? "") },
          { name: "reason", label: "Alasan / catatan", kind: "textarea" },
        ]}
        onClose={() => setEditTarget(null)}
        onSave={async (v) => {
          await api(`/tax/efaktur/${encodeURIComponent(String(editTarget.invoiceId ?? editTarget.id))}/status`, {
            method: "POST",
            body: JSON.stringify(v),
          });
          setEditTarget(null);
          setNotice("Status e-Faktur diperbarui.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
