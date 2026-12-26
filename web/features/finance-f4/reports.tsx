"use client";

import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { useEffect, useState } from "react";
import { CircleAlert, Download, Printer, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";

type Rec = Record<string, unknown> & { id: string };

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

function useBranches() {
  const [branches, setBranches] = useState<{ id: string; name: string }[]>([]);
  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
  }, []);
  return branches;
}

export function BalanceSheetScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const branches = useBranches();
  const [asOf, setAsOf] = useState(() => new Date().toISOString().slice(0, 10));
  const [compareAsOf, setCompareAsOf] = useState("");
  const [branchId, setBranchId] = useState("");
  const [data, setData] = useState<Record<string, unknown> | null>(null);
  const [problem, setProblem] = useState("");

  const qs = new URLSearchParams();
  if (asOf) qs.set("asOf", asOf);
  if (compareAsOf) qs.set("compareAsOf", compareAsOf);
  if (branchId) qs.set("branchId", branchId);

  useEffect(() => {
    api<{ data?: Record<string, unknown> } & Record<string, unknown>>(`/reports/balance-sheet?${qs}`)
      .then((r) => { setData((r.data ?? r) as Record<string, unknown>); setProblem(""); })
      .catch((e: unknown) => { setData(null); setProblem(e instanceof ApiError ? e.message : "Gagal memuat neraca."); });
  }, [asOf, compareAsOf, branchId]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const rows: Rec[] = Array.isArray(data?.rows) ? (data.rows as Rec[]).map((r, i) => ({ ...r, id: String(r.id ?? r.accountId ?? i) })) : [];

  return <>
    <PageHeader title={screen.title}>
      <span className="inline-actions">
        <a className="button" href={`/api/reports/balance-sheet/export?${qs}`}><Download /> Ekspor CSV</a>
        <a className="button" href={`/api/reports/balance-sheet/print?${qs}`} target="_blank" rel="noreferrer"><Printer /> Cetak</a>
      </span>
    </PageHeader>
    <div className="form-fields" style={{ maxWidth: 720, marginBottom: 16 }}>
      <label className="form-field"><span>Per tanggal</span><DateInput value={asOf} onChange={(e) => setAsOf(e.target.value)} /></label>
      <label className="form-field"><span>Pembanding (opsional)</span><DateInput value={compareAsOf} onChange={(e) => setCompareAsOf(e.target.value)} /></label>
      <label className="form-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
          <option value="">Semua cabang</option>
          {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {data && (
      <div style={{ marginBottom: 12 }}>
        <Status tone={data.balanced ? "good" : "bad"}>{data.balanced ? "Neraca seimbang" : "Neraca belum seimbang"}</Status>
      </div>
    )}
    {!data ? <EmptyState icon={CircleAlert} title="Memuat neraca…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada data neraca" />
        : <DataTable rows={rows} title="Neraca" columns={[
          { key: "code", label: "Kode", render: (r) => String(r.code ?? r.accountCode ?? "—") },
          { key: "name", label: "Akun / kelompok", render: (r) => String(r.name ?? r.accountName ?? "—") },
          { key: "rootType", label: "Kategori", render: (r) => String(r.rootType ?? "—") },
          { key: "balance", label: "Saldo", numeric: true, render: (r) => formatDecimal(String(r.balance ?? "0")) },
          ...(compareAsOf ? [{ key: "compareBalance", label: "Pembanding", numeric: true, render: (r: Rec) => formatDecimal(String(r.compareBalance ?? "0")) }] : []),
        ]} />}
  </>;
}

export function IncomeStatementScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const branches = useBranches();
  const [from, setFrom] = useState(() => new Date().toISOString().slice(0, 8) + "01");
  const [to, setTo] = useState(() => new Date().toISOString().slice(0, 10));
  const [compareFrom, setCompareFrom] = useState("");
  const [compareTo, setCompareTo] = useState("");
  const [branchId, setBranchId] = useState("");
  const [data, setData] = useState<Record<string, unknown> | null>(null);
  const [problem, setProblem] = useState("");

  const qs = new URLSearchParams();
  if (from) qs.set("from", from);
  if (to) qs.set("to", to);
  if (compareFrom) qs.set("compareFrom", compareFrom);
  if (compareTo) qs.set("compareTo", compareTo);
  if (branchId) qs.set("branchId", branchId);

  useEffect(() => {
    api<{ data?: Record<string, unknown> } & Record<string, unknown>>(`/reports/income-statement?${qs}`)
      .then((r) => { setData((r.data ?? r) as Record<string, unknown>); setProblem(""); })
      .catch((e: unknown) => { setData(null); setProblem(e instanceof ApiError ? e.message : "Gagal memuat laba rugi."); });
  }, [from, to, compareFrom, compareTo, branchId]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const rows: Rec[] = Array.isArray(data?.rows) ? (data.rows as Rec[]).map((r, i) => ({ ...r, id: String(r.id ?? r.accountId ?? i) })) : [];

  return <>
    <PageHeader title={screen.title}>
      <span className="inline-actions">
        <a className="button" href={`/api/reports/income-statement/export?${qs}`}><Download /> Ekspor CSV</a>
        <a className="button" href={`/api/reports/income-statement/print?${qs}`} target="_blank" rel="noreferrer"><Printer /> Cetak</a>
      </span>
    </PageHeader>
    <div className="form-fields" style={{ maxWidth: 960, marginBottom: 16 }}>
      <label className="form-field"><span>Dari tanggal</span><DateInput value={from} onChange={(e) => setFrom(e.target.value)} /></label>
      <label className="form-field"><span>Sampai tanggal</span><DateInput value={to} onChange={(e) => setTo(e.target.value)} /></label>
      <label className="form-field"><span>Pembanding mulai</span><DateInput value={compareFrom} onChange={(e) => setCompareFrom(e.target.value)} /></label>
      <label className="form-field"><span>Pembanding sampai</span><DateInput value={compareTo} onChange={(e) => setCompareTo(e.target.value)} /></label>
      <label className="form-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
          <option value="">Semua cabang</option>
          {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {data?.netIncome !== undefined && (
      <p style={{ marginBottom: 12 }}>Laba bersih: <strong className="num">{formatDecimal(String(data.netIncome ?? "0"))}</strong></p>
    )}
    {!data ? <EmptyState icon={CircleAlert} title="Memuat laba rugi…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada data laba rugi" />
        : <DataTable rows={rows} title="Laba rugi" columns={[
          { key: "code", label: "Kode", render: (r) => String(r.code ?? r.accountCode ?? "—") },
          { key: "name", label: "Akun", render: (r) => String(r.name ?? r.accountName ?? "—") },
          { key: "rootType", label: "Kategori", render: (r) => r.rootType === "revenue" ? "Pendapatan" : r.rootType === "expense" ? "Beban" : String(r.rootType ?? "—") },
          { key: "amount", label: "Jumlah", numeric: true, render: (r) => formatDecimal(String(r.amount ?? r.balance ?? "0")) },
          ...(compareFrom || compareTo ? [{ key: "compareAmount", label: "Pembanding", numeric: true, render: (r: Rec) => formatDecimal(String(r.compareAmount ?? r.compareBalance ?? "0")) }] : []),
        ]} />}
  </>;
}

export function CashFlowScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const branches = useBranches();
  const [from, setFrom] = useState(() => new Date().toISOString().slice(0, 8) + "01");
  const [to, setTo] = useState(() => new Date().toISOString().slice(0, 10));
  const [branchId, setBranchId] = useState("");
  const [data, setData] = useState<Record<string, unknown> | null>(null);
  const [problem, setProblem] = useState("");

  const qs = new URLSearchParams();
  if (from) qs.set("from", from);
  if (to) qs.set("to", to);
  if (branchId) qs.set("branchId", branchId);

  useEffect(() => {
    api<{ data?: Record<string, unknown> } & Record<string, unknown>>(`/reports/cash-flow?${qs}`)
      .then((r) => { setData((r.data ?? r) as Record<string, unknown>); setProblem(""); })
      .catch((e: unknown) => { setData(null); setProblem(e instanceof ApiError ? e.message : "Gagal memuat arus kas."); });
  }, [from, to, branchId]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const rows: Rec[] = Array.isArray(data?.rows) ? (data.rows as Rec[]).map((r, i) => ({ ...r, id: String(r.id ?? r.accountId ?? i) })) : [];

  return <>
    <PageHeader title={screen.title}>
      <span className="inline-actions">
        <a className="button" href={`/api/reports/cash-flow/export?${qs}`}><Download /> Ekspor CSV</a>
        <a className="button" href={`/api/reports/cash-flow/print?${qs}`} target="_blank" rel="noreferrer"><Printer /> Cetak</a>
      </span>
    </PageHeader>
    <p className="muted" style={{ marginBottom: 12 }}>
      <Status tone="warn">Belum diverifikasi akuntan (Lampiran A V-02)</Status> — metode penyusunan arus kas menunggu persetujuan akuntan.
    </p>
    <div className="form-fields" style={{ maxWidth: 720, marginBottom: 16 }}>
      <label className="form-field"><span>Dari tanggal</span><DateInput value={from} onChange={(e) => setFrom(e.target.value)} /></label>
      <label className="form-field"><span>Sampai tanggal</span><DateInput value={to} onChange={(e) => setTo(e.target.value)} /></label>
      <label className="form-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
          <option value="">Semua cabang</option>
          {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {data && (
      <div className="form-fields" style={{ maxWidth: 920, marginBottom: 16 }}>
        <div><span className="muted">Kas awal</span><div><strong className="num">{formatDecimal(String(data.openingCash ?? "0"))}</strong></div></div>
        <div><span className="muted">Kenaikan kas laporan</span><div><strong className="num">{formatDecimal(String(data.netCashChange ?? "0"))}</strong></div></div>
        <div><span className="muted">Kas akhir</span><div><strong className="num">{formatDecimal(String(data.closingCash ?? "0"))}</strong></div></div>
        <div><span className="muted">Selisih buku kas</span><div><strong className="num">{formatDecimal(String(data.ledgerCashChange ?? "0"))}</strong></div></div>
        <div><span className="muted">Kecocokan</span><div><Status tone={data.reconciled ? "good" : "bad"}>{data.reconciled ? "Cocok" : "Belum cocok"}</Status></div></div>
      </div>
    )}
    {!data ? <EmptyState icon={CircleAlert} title="Memuat arus kas…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada data arus kas" />
        : <DataTable rows={rows} title="Arus kas" columns={[
          { key: "category", label: "Aktivitas", render: (r) => r.category === "operating" ? "Operasi" : r.category === "investing" ? "Investasi" : r.category === "financing" ? "Pendanaan" : String(r.category ?? "—") },
          { key: "name", label: "Akun / uraian", render: (r) => String(r.name ?? r.accountName ?? "—") },
          { key: "amount", label: "Arus kas", numeric: true, render: (r) => formatDecimal(String(r.amount ?? "0")) },
        ]} />}
  </>;
}
