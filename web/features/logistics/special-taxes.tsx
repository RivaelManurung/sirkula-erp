"use client";

import { useEffect, useState } from "react";
import { CircleAlert, Percent, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { api } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";

type Named = { id: string; name: string };
type UmkmSummary = {
  rows: { month: string; turnover: string; cumulative: string; rate: string; taxAmount: string }[];
  totalTurnover: string; totalTax: string; threshold: string; remaining: string;
  exceeded: boolean; verified: boolean; partialScope: boolean;
};
type Pph22Report = {
  rows: { number: string; platform: string; period: string; payoutDate: string; branchName: string; grossAmount: string; baseAmount: string; rate: string; pph22Amount: string; verified: boolean }[];
  totalBaseAmount: string; totalPph22Amount: string;
};

const thisYear = new Date().getFullYear();
const years = [thisYear - 2, thisYear - 1, thisYear, thisYear + 1].map(String);

function useReport<T>(url: string) {
  const [branches, setBranches] = useState<Named[]>([]);
  const [data, setData] = useState<T>();
  const [problem, setProblem] = useState("");
  useEffect(() => {
    api<{ data: Named[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
  }, []);
  useEffect(() => {
    let live = true;
    setData(undefined);
    setProblem("");
    api<{ data: T }>(url)
      .then((r) => { if (live) setData(r.data); })
      .catch((e: Error) => { if (live) setProblem(e.message); });
    return () => { live = false; };
  }, [url]);
  return { branches, data, problem };
}

function BranchFilter({ branches, value, onChange }: { branches: Named[]; value: string; onChange: (id: string) => void }) {
  return <Select aria-label="Cabang" value={value} onChange={(e) => onChange(e.target.value)}>
    <option value="">Semua cabang</option>
    {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
  </Select>;
}

export function UmkmTaxScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const [branchId, setBranchId] = useState("");
  const [year, setYear] = useState(String(thisYear));
  const { branches, data, problem } = useReport<UmkmSummary>(`/tax/umkm-summary?year=${year}${branchId ? `&branchId=${encodeURIComponent(branchId)}` : ""}`);
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  return <>
    <PageHeader title={screen.title} />
    <div className="filters">
      <Select aria-label="Tahun pajak" value={year} onChange={(e) => setYear(e.target.value)}>
        {years.map((y) => <option key={y} value={y}>{y}</option>)}
      </Select>
      <BranchFilter branches={branches} value={branchId} onChange={setBranchId} />
    </div>
    {data && <p className="notice" role="status">
      Omzet <strong>{formatDecimal(data.totalTurnover)}</strong>
      {data.threshold && <> · Ambang <strong>{formatDecimal(data.threshold)}</strong> · Sisa <strong>{formatDecimal(data.remaining)}</strong>{" "}
        {data.exceeded ? <Status tone="bad">Melewati ambang</Status> : <Status tone="good">Di bawah ambang</Status>}</>}
      {" "}· PPh final <strong>{formatDecimal(data.totalTax)}</strong>
      {!data.verified && <> · <Status tone="warn">Tarif belum diverifikasi</Status></>}
      {data.partialScope && <> · Hanya sebagian cabang, bukan omzet seluruh perusahaan.</>}
    </p>}
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!data ? !problem && <EmptyState icon={CircleAlert} title="Memuat rekap UMKM…" />
      : data.rows.length === 0 ? <EmptyState icon={Percent} title="Belum ada omzet" description="Rekap muncul setelah ada penjualan terposting." />
      : <DataTable rows={data.rows.map((r) => ({ ...r, id: r.month }))} title={`Rekap PPh final UMKM ${year}`} columns={[
        { key: "month", label: "Bulan", render: (r) => r.month },
        { key: "turnover", label: "Omzet", numeric: true, render: (r) => formatDecimal(r.turnover) },
        { key: "cumulative", label: "Akumulasi", numeric: true, render: (r) => formatDecimal(r.cumulative) },
        { key: "rate", label: "Tarif (%)", numeric: true, render: (r) => r.rate ? formatDecimal(r.rate) : "—" },
        { key: "taxAmount", label: "Estimasi PPh final", numeric: true, render: (r) => r.taxAmount ? formatDecimal(r.taxAmount) : "—" },
      ]} />}
  </>;
}

export function Pph22MarketplaceScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const [branchId, setBranchId] = useState("");
  const [year, setYear] = useState(String(thisYear));
  const [month, setMonth] = useState("");
  const query = new URLSearchParams();
  if (month) query.set("period", `${year}-${month}`);
  if (branchId) query.set("branchId", branchId);
  const { branches, data, problem } = useReport<Pph22Report>(`/tax/pph22-marketplace?${query.toString()}`);
  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  return <>
    <PageHeader title={screen.title} />
    <div className="filters">
      <Select aria-label="Bulan" value={month} onChange={(e) => setMonth(e.target.value)}>
        <option value="">Semua periode</option>
        {Array.from({ length: 12 }, (_, i) => String(i + 1).padStart(2, "0")).map((m) => <option key={m} value={m}>Bulan {m}</option>)}
      </Select>
      <Select aria-label="Tahun" value={year} disabled={!month} onChange={(e) => setYear(e.target.value)}>
        {years.map((y) => <option key={y} value={y}>{y}</option>)}
      </Select>
      <BranchFilter branches={branches} value={branchId} onChange={setBranchId} />
    </div>
    {data && <p className="notice" role="status">
      Dasar <strong>{formatDecimal(data.totalBaseAmount)}</strong> · PPh 22 dipungut <strong>{formatDecimal(data.totalPph22Amount)}</strong>. Tarif dari konfigurasi bertanggal efektif.
    </p>}
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!data ? !problem && <EmptyState icon={CircleAlert} title="Memuat PPh 22 marketplace…" />
      : data.rows.length === 0 ? <EmptyState icon={Percent} title="Belum ada pungutan PPh 22" description="Tercatat otomatis saat settlement direkonsiliasi." />
      : <DataTable rows={data.rows.map((r) => ({ ...r, id: r.number }))} title="Pungutan PPh 22 marketplace" columns={[
        { key: "number", label: "Settlement", render: (r) => r.number },
        { key: "platform", label: "Platform", render: (r) => r.platform },
        { key: "period", label: "Periode", render: (r) => r.period },
        { key: "payoutDate", label: "Tanggal cair", render: (r) => r.payoutDate },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "grossAmount", label: "Bruto", numeric: true, render: (r) => formatDecimal(r.grossAmount) },
        { key: "baseAmount", label: "Dasar", numeric: true, render: (r) => formatDecimal(r.baseAmount) },
        { key: "rate", label: "Tarif (%)", numeric: true, render: (r) => r.rate ? formatDecimal(r.rate) : "—" },
        { key: "pph22Amount", label: "PPh 22", numeric: true, render: (r) => formatDecimal(r.pph22Amount) },
        { key: "verified", label: "Verifikasi tarif", render: (r) => r.verified ? <Status tone="good">Terverifikasi</Status> : <Status tone="warn">Belum</Status> },
      ]} />}
  </>;
}
