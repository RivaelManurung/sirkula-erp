"use client";

import Link from "next/link";
import { useEffect, useState, type ReactNode } from "react";
import { ArrowUpRight, ChartColumn } from "lucide-react";
import { DateInput } from "@/components/date-input";
import { useDisplayPreferences } from "@/components/display-preferences";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { DataTable, EmptyState } from "@/components/table";
import { api } from "@/lib/api";
import { currentMonthStart, showDate, today } from "@/lib/business-date";
import { amountChangePercent, compareDecimal, formatDecimal, isZeroDecimal, formatQty } from "@/lib/decimal";
import { dashboardCards } from "@/lib/display-preferences";
import { canAccessScreen, screens } from "@/lib/navigation";
import { MonthlyChart, type Month } from "./monthly-chart";

type Ranked = { id: string; name: string; netSales: string };
type Balance = { total: string; overdue: string };
type Summary = {
  from: string; to: string; previousFrom: string; previousTo: string; branchId: string;
  sales?: { current: string; previous: string; grossProfit?: string; grossMarginPercent?: string };
  cashBankBalance?: { total: string; cash: string; bank: string };
  receivables?: Balance;
  payables?: Balance;
  monthlyTrend?: Month[];
  arAging?: Record<"current" | "days1To30" | "days31To60" | "days61To90" | "over90" | "total", string>;
  topItems?: Ranked[];
  topCustomers?: Ranked[];
};
type Filters = { from: string; to: string; branchId: string };

const buckets = {
  current: "Belum jatuh tempo", days1To30: "1–30 hari", days31To60: "31–60 hari", days61To90: "61–90 hari", over90: "Lebih dari 90 hari",
} as const;

const queueTiles = [
  { key: "pendingApprovals", label: "Menunggu persetujuan", href: "/purchasing/approvals" },
  { key: "openSalesOrders", label: "Pesanan penjualan terbuka", href: "/sales/orders" },
  { key: "deliveriesToday", label: "Pengiriman hari ini", href: "/sales/deliveries" },
  { key: "unpaidInvoices", label: "Faktur belum lunas", href: "/sales/invoices" },
  { key: "overdueInvoices", label: "Faktur lewat jatuh tempo", href: "/sales/ar-aging" },
  { key: "heldBatches", label: "Batch ditahan", href: "/inventory/batches-serials?qualityStatus=ditahan" },
  { key: "lowStockItems", label: "Barang di bawah stok minimum", href: "/inventory/min-stock" },
  { key: "pendingSalesReturns", label: "Retur penjualan belum diposting", href: "/sales/returns" },
];

type Result<T> = { loading: true } | { data: T } | { error: string };

function useDashboardData<T>(path: string | undefined, attempt: number): Result<T> {
  const [loaded, setLoaded] = useState<{ path: string; attempt: number; result: Result<T> }>();
  useEffect(() => {
    if (!path) return;
    const controller = new AbortController();
    const finish = (result: Result<T>) => {
      if (!controller.signal.aborted) setLoaded({ path, attempt, result });
    };
    api<{ data: T }>(path, { signal: controller.signal })
      .then(({ data }) => finish({ data }))
      .catch((error: Error) => finish({ error: error.message }));
    return () => controller.abort();
  }, [path, attempt]);

  return loaded && loaded.path === path && loaded.attempt === attempt ? loaded.result : { loading: true };
}

const rupiah = (value: string) => `Rp\u00a0${formatDecimal(value)}`;

function SalesComparison({ summary }: { summary: Summary }) {
  if (!summary.sales) return null;
  const { current, previous } = summary.sales;
  const percent = amountChangePercent(current, previous);
  const direction = compareDecimal(current, previous);
  return <div className="muted">
    <div>Periode sebelumnya</div>
    <div>{showDate(summary.previousFrom)} – {showDate(summary.previousTo)}</div>
    <div>{rupiah(previous)}{percent !== undefined && (
      <> · {direction > 0 ? "Naik " : direction < 0 ? "Turun " : ""}{formatQty(percent.replace(/^-/, ""))}%</>
    )}</div>
  </div>;
}

function Card({ title, href, children }: { title: string; href?: string; children: ReactNode }) {
  return <section className="dashboard-card">
    <h2>{href ? <Link href={href}>{title}<ArrowUpRight aria-hidden="true" /></Link> : title}</h2>
    {children}
  </section>;
}

function DataStatus({ result, retry }: { result: Result<unknown>; retry: () => void }) {
  if ("loading" in result) return <p className="muted" role="status">Memuat data…</p>;
  if ("error" in result) return <div className="inline-actions" role="alert">
    <span>{result.error}</span><button type="button" className="button" onClick={retry}>Coba lagi</button>
  </div>;
  return null;
}

export function Dashboard() {
  const user = useSession();
  const { personal } = useDisplayPreferences();
  const [filters, setFilters] = useState<Filters>(() => ({ from: currentMonthStart(), to: today(), branchId: "" }));
  const [applied, setApplied] = useState(filters);
  const [filterError, setFilterError] = useState("");
  const [summaryAttempt, setSummaryAttempt] = useState(0);
  const [queueAttempt, setQueueAttempt] = useState(0);
  const visible = (card: keyof typeof dashboardCards) => !personal?.hiddenDashboardCards.includes(card);
  const params = new URLSearchParams({ from: applied.from, to: applied.to });
  if (applied.branchId) params.set("branchId", applied.branchId);
  const summary = useDashboardData<Summary>(`/dashboard/summary?${params}`, summaryAttempt);
  const queues = useDashboardData<Record<string, unknown> | null>(visible("queues") ? `/dashboard/queues?${params}` : undefined, queueAttempt);
  const values = "data" in summary ? summary.data : undefined;
  const queueData = "data" in queues ? queues.data : undefined;
  const canLink = (href: string) => screens.some((screen) => screen.path === href.split("?")[0] && canAccessScreen(user, screen));
  const queueRows = queueTiles.filter((tile) => canLink(tile.href) && typeof queueData?.[tile.key] === "number");
  const branch = applied.branchId ? { branchId: applied.branchId } : undefined;
  const dated = { from: applied.from, to: applied.to, ...branch };
  const asOf = { asOf: applied.to, ...branch };
  function report(path: string, filters: Record<string, string>) {
    return canLink(path) ? `${path}?${new URLSearchParams(filters)}` : undefined;
  }

  const metrics = [
    { key: "sales", value: values?.sales?.current, href: report("/sales/reports", dated), note: undefined },
    { key: "grossProfit", value: values?.sales?.grossProfit, href: report("/sales/reports", dated),
      note: values?.sales?.grossMarginPercent !== undefined ? `Margin kotor ${formatQty(values.sales.grossMarginPercent)}%` : undefined },
    { key: "cashBankBalance", value: values?.cashBankBalance?.total, href: report("/finance/balance-sheet", asOf),
      note: values?.cashBankBalance && `Kas ${rupiah(values.cashBankBalance.cash)} · Bank ${rupiah(values.cashBankBalance.bank)}` },
    { key: "receivables", value: values?.receivables?.total, href: report("/sales/ar-aging", asOf),
      note: values?.receivables && `Lewat jatuh tempo ${rupiah(values.receivables.overdue)}` },
    { key: "payables", value: values?.payables?.total, href: report("/purchasing/ap-aging", asOf),
      note: values?.payables && `Lewat jatuh tempo ${rupiah(values.payables.overdue)}` },
  ] as const;
  const shownMetrics = metrics.filter(({ key, value }) => value !== undefined && visible(key));
  // API dapat menghilangkan array kosong. Ringkasan penjualan memakai izin yang sama.
  const ranks = [
    { key: "topItems", rows: values?.topItems ?? (values?.sales && []), groupBy: "item" },
    { key: "topCustomers", rows: values?.topCustomers ?? (values?.sales && []), groupBy: "customer" },
  ] as const;
  const trend = values?.monthlyTrend && visible("monthlyTrend");
  const aging = visible("arAging") ? values?.arAging : undefined;

  return <>
    <PageHeader title="Beranda"><Link className="button" href="/settings/appearance">Atur tampilan</Link></PageHeader>
    <div className="dashboard">
      <form className="report-filters" onSubmit={(event) => {
        event.preventDefault();
        if (filters.from > filters.to) { setFilterError("Tanggal awal harus sebelum atau sama dengan tanggal akhir."); return; }
        setFilterError("");
        setApplied(filters);
        setSummaryAttempt((value) => value + 1);
        setQueueAttempt((value) => value + 1);
      }}>
        <label className="form-field"><span>Dari</span><DateInput required value={filters.from}
          onChange={(event) => setFilters({ ...filters, from: event.target.value })} /></label>
        <label className="form-field"><span>Sampai</span><DateInput required value={filters.to}
          onChange={(event) => setFilters({ ...filters, to: event.target.value })} /></label>
        <label className="form-field"><span>Cabang</span><Select value={filters.branchId}
          onChange={(event) => setFilters({ ...filters, branchId: event.target.value })}>
          <option value="">Semua cabang</option>
          {user.branches.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
        </Select></label>
        <button className="button primary">Tampilkan</button>
      </form>
      {filterError && <p role="alert">{filterError}</p>}
      <DataStatus result={summary} retry={() => setSummaryAttempt((value) => value + 1)} />
      {!!shownMetrics.length && <div className="dashboard-metrics">
        {shownMetrics.map(({ key, value, href, note }) => <Card key={key} title={dashboardCards[key]} href={href}>
          <strong className="dashboard-amount">{value === undefined ? "Belum ada data" : rupiah(value)}</strong>
          {key === "sales" && values && <SalesComparison summary={values} />}
          {note && <p className="muted">{note}</p>}
        </Card>)}
      </div>}
      <div className="dashboard-panels">
        {trend && <Card title={dashboardCards.monthlyTrend}><MonthlyChart rows={values.monthlyTrend!} /></Card>}
        {aging && <Card title={dashboardCards.arAging} href={report("/sales/ar-aging", asOf)}>
          {isZeroDecimal(aging.total) && Object.keys(buckets).every((key) => isZeroDecimal(aging[key as keyof typeof buckets])) ? <p className="muted">Belum ada data</p>
            : <dl className="dashboard-aging">
              {Object.entries(buckets).map(([key, label]) => <div key={key}><dt>{label}</dt><dd>{rupiah(aging[key as keyof typeof buckets])}</dd></div>)}
              <div><dt>Total</dt><dd>{rupiah(aging.total)}</dd></div>
            </dl>}
        </Card>}
        {ranks.map(({ key, rows, groupBy }) => rows && visible(key) && <Card key={key} title={dashboardCards[key]} href={report("/sales/reports", { ...dated, groupBy })}>
          {rows.length ? <DataTable title={dashboardCards[key]} rows={rows} paginate={false} columns={[
            { key: "name", label: key === "topItems" ? "Barang" : "Pelanggan", render: (row) => row.name },
            { key: "netSales", label: "Penjualan bersih", numeric: true, render: (row) => rupiah(row.netSales) },
          ]} /> : <p className="muted">Belum ada data</p>}
        </Card>)}
      </div>
      {visible("queues") && <Card title={dashboardCards.queues}>
        <DataStatus result={queues} retry={() => setQueueAttempt((value) => value + 1)} />
        {queueData !== undefined && (queueRows.some(({ key }) => queueData?.[key] !== 0)
          ? <ul className="dashboard-queues">{queueRows.map(({ key, label, href }) => {
            const [path, search] = href.split("?");
            const query = new URLSearchParams(search);
            if (applied.branchId) query.set("branchId", applied.branchId);
            return <li key={key}><Link href={query.size ? `${path}?${query}` : path}>{label}<strong>{String(queueData?.[key])}</strong></Link></li>;
          })}</ul> : <p className="muted">Belum ada data</p>)}
      </Card>}
      {values && !shownMetrics.length && !trend && !aging && !ranks.some(({ key, rows }) => rows && visible(key)) && !visible("queues")
        && <EmptyState icon={ChartColumn} title="Belum ada data" />}
    </div>
  </>;
}
