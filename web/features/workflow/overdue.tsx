"use client";

import { useEffect, useState, useCallback } from "react";
import { BellRing, CircleAlert, Clock, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { DataTable, EmptyState } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { docLabel, formatDate } from "./labels";
import { Toast } from "@/components/toast";

type Overdue = {
  id: string; docType: string; docNumber: string | null; branchName: string; amount: string;
  requiredRole: string; requesterName: string; requestedAt: string; hoursWaiting: number;
};

export function OverdueApprovalsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const [rows, setRows] = useState<Overdue[]>();
  const [hours, setHours] = useState("24");
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setRows(undefined);
    api<{ data: Overdue[] }>(`/approvals/overdue?hours=${encodeURIComponent(hours)}`)
      .then((r) => { setRows(r.data); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat persetujuan terlambat."); });
  }, [hours]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  async function escalate() {
    setBusy(true); setProblem(""); setNotice("");
    try {
      const r = await api<{ data: { reminders: number; escalations: number } }>("/approvals/escalate", { method: "POST", body: JSON.stringify({ hours: Number.parseInt(hours, 10) }) });
      setNotice(`${r.data.reminders} pengingat dan ${r.data.escalations} eskalasi baru dikirim.`);
    } catch (e) { setProblem(e instanceof ApiError ? e.message : "Gagal mengirim pengingat."); }
    setBusy(false);
  }

  return <>
    <PageHeader title={screen.title}>
      <button type="button" className="button primary" disabled={busy || !rows?.length} onClick={() => void escalate()}><BellRing size={15} /> Kirim Pengingat</button>
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    <div className="filters">
      <label className="filter-field"><span>Menunggu lebih dari</span>
        <Select value={hours} onChange={(e) => setHours(e.target.value)}>
          <option value="24">1 hari</option>
          <option value="48">2 hari</option>
          <option value="72">3 hari</option>
          <option value="168">7 hari</option>
        </Select></label>
      <span className="muted">Eskalasi ke Pemilik setelah dua kali batas ini.</span>
    </div>
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat…" />
      : rows.length === 0 ? <EmptyState icon={Clock} title="Tidak ada persetujuan terlambat" />
        : <DataTable rows={rows} title="Persetujuan terlambat" columns={[
          { key: "docType", label: "Jenis dokumen", render: (r) => docLabel(r.docType) },
          { key: "docNumber", label: "Nomor", render: (r) => r.docNumber || "Belum bernomor" },
          { key: "branchName", label: "Cabang", render: (r) => r.branchName },
          { key: "requesterName", label: "Pemohon", render: (r) => r.requesterName },
          { key: "requiredRole", label: "Peran penyetuju", render: (r) => r.requiredRole },
          { key: "requestedAt", label: "Diajukan", render: (r) => formatDate(r.requestedAt) },
          { key: "hoursWaiting", label: "Jam menunggu", numeric: true, render: (r) => String(r.hoursWaiting) },
          { key: "amount", label: "Nilai", numeric: true, render: (r) => formatDecimal(r.amount) },
        ]} />}
  </>;
}
