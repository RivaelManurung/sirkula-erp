"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert, Table2 } from "lucide-react";
import { DateInput } from "@/components/date-input";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { DataTable, EmptyState } from "@/components/table";
import { api, ApiError, has } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { pivotDimLabels, pivotMetricLabels, pivotSourceLabels } from "@/lib/asset-budget-labels";
import { screens } from "@/lib/navigation";

type Pivot = { metricLabel?: string; basisNote?: string;
  columns: { key: string; label: string }[];
  rows: { key: string; label: string; values: Record<string, string>; total: string }[];
  columnTotals: Record<string, string>;
  grandTotal: string;
};

const sources: Record<string, { perms: string[]; rows: string[]; cols: string[]; metrics: string[] }> = {
  sales: { perms: ["sales_orders:view", "financial_reports:view"], rows: ["branch", "month", "category", "party"], cols: ["month", "branch"], metrics: ["amount", "qty", "count"] },
  purchases: { perms: ["purchase_orders:view", "financial_reports:view"], rows: ["party", "branch", "month", "category"], cols: ["month", "branch"], metrics: ["amount", "qty", "count"] },
  stock: { perms: ["inventory:view"], rows: ["category", "branch", "month"], cols: ["month", "branch"], metrics: ["qty", "count", "amount"] },
  gl: { perms: ["accounting:view", "financial_reports:view"], rows: ["account", "branch", "month"], cols: ["month", "branch", "rootType"], metrics: ["amount", "count"] },
};

const notes: Record<string, string> = {
  sales: "Baris faktur penjualan terposting, belum dikurangi retur dan nota kredit.",
  purchases: "Baris tagihan pemasok terposting, tanpa biaya tambahan dan retur.",
  stock: "Mutasi bersih pada periode, bukan saldo stok.",
  gl: "Debit dikurangi kredit, tanpa jurnal penutup.",
};

const rootTypes: Record<string, string> = { asset: "Aset", liability: "Liabilitas", equity: "Ekuitas", income: "Pendapatan", revenue: "Pendapatan", expense: "Beban" };

const monthNames = ["Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"];
function formatPivotLabel(label: string) {
  const match = /^(\d{4})-(\d{2})$/.exec(label);
  if (!match) return label;
  const idx = Number.parseInt(match[2], 10) - 1;
  return idx >= 0 && idx < 12 ? `${monthNames[idx]} ${match[1]}` : label;
}

export function PivotScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const allowed = Object.keys(sources).filter((key) => has(user, sources[key].perms));
  const [choice, setChoice] = useState({ source: "", rowDim: "", colDim: "", metric: "" });
  const [range, setRange] = useState(() => {
    const asOf = today();
    return { from: `${asOf.slice(0, 4)}-01-01`, to: asOf };
  });
  const [branchId, setBranchId] = useState("");
  const [data, setData] = useState<Pivot>();
  const [problem, setProblem] = useState("");

  // Pilihan yang tidak berlaku untuk sumber ini jatuh ke pilihan pertama.
  const source = allowed.includes(choice.source) ? choice.source : allowed[0] ?? "";
  const config = sources[source];
  const metrics = config?.metrics.filter((m) => !(source === "stock" && m === "amount" && !has(user, "costing:view"))) ?? [];
  const rowDim = config?.rows.includes(choice.rowDim) ? choice.rowDim : config?.rows[0] ?? "";
  const colOptions = config?.cols.filter((c) => c !== rowDim) ?? [];
  const colDim = colOptions.includes(choice.colDim) ? choice.colDim : colOptions[0] ?? "";
  const metric = metrics.includes(choice.metric) ? choice.metric : metrics[0] ?? "";
  const query = source ? new URLSearchParams({ source, rowDim, colDim, metric, from: range.from, to: range.to, ...(branchId ? { branchId } : {}) }).toString() : "";

  useEffect(() => {
    if (!query) return;
    const controller = new AbortController();
    setData(undefined);
    api<{ data: Pivot }>(`/reports/pivot?${query}`, { signal: controller.signal })
      .then((r) => { setData(r.data); setProblem(""); })
      .catch((e: unknown) => {
        if (controller.signal.aborted) return;
        setData({ columns: [], rows: [], columnTotals: {}, grandTotal: "0" });
        setProblem(e instanceof ApiError ? e.message : "Gagal memuat pivot.");
      });
    return () => controller.abort();
  }, [query]);

  if (!screen || !config) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  const header = (label: string) => colDim === "rootType" ? rootTypes[label] ?? label : colDim === "month" ? formatPivotLabel(label) : label;
  const cell = (value: string | undefined) => value === undefined ? "—" : formatDecimal(value);
  const set = (key: keyof typeof choice, value: string) => setChoice({ source, rowDim, colDim, metric, [key]: value });
  const table = data ? [
    ...data.rows.map((r) => ({ id: `row:${r.key}`, label: rowDim === "month" ? formatPivotLabel(r.label) : r.label, values: r.values, total: r.total })),
    { id: "total", label: "Total", values: data.columnTotals, total: data.grandTotal },
  ] : [];
  const picker = (label: string, key: keyof typeof choice, value: string, options: string[], names: Record<string, string>) =>
    <label className="filter-field"><span>{label}</span>
      <Select value={value} onChange={(e) => set(key, e.target.value)}>
        {options.map((o) => <option key={o} value={o}>{names[o] ?? o}</option>)}
      </Select></label>;

  return <>
    <PageHeader title={screen.title} />
    <div className="filters">
      {picker("Sumber", "source", source, allowed, pivotSourceLabels)}
      {picker("Baris", "rowDim", rowDim, config.rows, pivotDimLabels)}
      {picker("Kolom", "colDim", colDim, colOptions, pivotDimLabels)}
      {picker("Ukuran", "metric", metric, metrics, pivotMetricLabels)}
      <label className="filter-field"><span>Cabang</span>
        <Select value={branchId} onChange={(e) => setBranchId(e.target.value)}>
          <option value="">Semua</option>
          {user.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
      <label className="filter-field"><span>Dari</span><DateInput aria-label="Dari tanggal" required value={range.from} onChange={(e) => setRange((r) => ({ ...r, from: e.target.value }))} /></label>
      <label className="filter-field"><span>Sampai</span><DateInput aria-label="Sampai tanggal" required value={range.to} onChange={(e) => setRange((r) => ({ ...r, to: e.target.value }))} /></label>
    </div>
    <p className="muted" style={{ margin: "0 16px 8px" }}>{data?.basisNote || notes[source]}</p>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!data ? <EmptyState icon={CircleAlert} title="Menghitung…" />
      : data.rows.length === 0 ? <EmptyState icon={Table2} title="Tidak ada data" description="Ubah rentang tanggal atau cabang." />
        : <DataTable rows={table} title="Hasil pivot" compact pageSizes={[100, 200]} columns={[
          { key: "label", label: pivotDimLabels[rowDim] ?? "Baris", render: (r) => r.id === "total" ? <strong>{r.label}</strong> : r.label },
          ...data.columns.map((c) => ({ key: `col:${c.key}`, label: header(c.label), numeric: true, render: (r: typeof table[number]) => cell(r.values[c.key]) })),
          { key: "total", label: data.metricLabel || "Total", numeric: true, render: (r) => <strong>{cell(r.total)}</strong> },
        ]} />}
  </>;
}
