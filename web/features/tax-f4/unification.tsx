"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState } from "react";
import { CircleAlert, Download, ShieldAlert } from "lucide-react";
import { MonthInput } from "@/components/month-input";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";

type Rec = Record<string, unknown> & { id: string };
const txt = (r: Rec, k: string, fallback = "—") => (r[k] == null || r[k] === "" ? fallback : String(r[k]));

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function UnificationTaxScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [period, setPeriod] = useState(() => today().slice(0, 7));
  const [rows, setRows] = useState<Rec[]>();
  const [problem, setProblem] = useState("");

  useEffect(() => {
    const qs = period ? `?period=${encodeURIComponent(period)}` : "";
    api<{ data: Rec[] }>(`/tax/unification${qs}`)
      .then((r) => { setRows((r.data ?? []).map((x, i) => ({ ...x, id: String(x.id ?? i) }))); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat bukti potong unifikasi."); });
  }, [period]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const exportQs = period ? `?period=${encodeURIComponent(period)}` : "";

  return <>
    <PageHeader title={screen.title}>
      <a className="button primary" href={`/api/tax/unification/export${exportQs}`}><Download /> Ekspor CSV</a>
    </PageHeader>
    <div className="form-fields" style={{ maxWidth: 280, marginBottom: 16 }}>
      <label className="form-field"><span>Masa pajak</span><MonthInput value={period} onChange={(e) => setPeriod(e.target.value)} /></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada bukti potong unifikasi" description="Potongan PPh dari pembayaran dan bukti potong pelanggan akan muncul di sini." />
        : <DataTable rows={rows} title="Bukti potong unifikasi" columns={[
          { key: "source", label: "Sumber", render: (r) => r.source === "payment_deduction" ? "Pembayaran pemasok" : "Bukti potong pelanggan" },
          { key: "referenceNumber", label: "No. bukti potong", render: (r) => txt(r, "referenceNumber") },
          { key: "docDate", label: "Tanggal", render: (r) => txt(r, "docDate") },
          { key: "partyName", label: "Lawan transaksi", render: (r) => txt(r, "partyName") },
          { key: "partyNpwp", label: "NPWP", render: (r) => txt(r, "partyNpwp") },
          { key: "withholdingCode", label: "Jenis PPh", render: (r) => [r.withholdingCode, r.withholdingName].filter(Boolean).join(" — ") || "—" },
          { key: "baseAmount", label: "DPP", numeric: true, render: (r) => formatDecimal(String(r.baseAmount ?? "0")) },
          { key: "taxAmount", label: "PPh", numeric: true, render: (r) => formatDecimal(String(r.taxAmount ?? "0")) },
        ]} />}
  </>;
}
