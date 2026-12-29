"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { ArrowRight, ChevronRight } from "lucide-react";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { today } from "@/lib/business-date";
import { formatDecimal, sumDecimals, toScaledBigInt } from "@/lib/decimal";

type SalesRow = { key: string; label: string; netSales: string };
type Aging = { current: string; days1To30: string; days31To60: string; days61To90: string; over90: string; total: string };
type Queues = {
  pendingApprovals: number; openSalesOrders: number; deliveriesToday: number; unpaidInvoices: number;
  overdueInvoices: number; overdueAmount: string; heldBatches: number; lowStockItems: number; pendingSalesReturns: number;
};
type Month = { key: string; from: string; to: string; short: string; long: string };

const zero = BigInt(0);
const cents = (value: string) => toScaledBigInt(value, 2) ?? zero;
const rupiah = (value: string) => `Rp ${formatDecimal(value)}`;
/** Panjang relatif dalam persen, hanya untuk menggambar; nominalnya tetap dihitung sebagai BigInt. */
const share = (value: bigint, max: bigint) => max > zero && value > zero ? Number(value * BigInt(1000) / max) / 10 : 0;

function lastMonths(count: number, now: string): Month[] {
  const [year, month] = now.split("-").map((part) => parseInt(part, 10));
  return Array.from({ length: count }, (_, index) => {
    const start = new Date(Date.UTC(year, month - count + index, 1));
    const end = new Date(Date.UTC(start.getUTCFullYear(), start.getUTCMonth() + 1, 0));
    const name = (options: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat("id-ID", { ...options, timeZone: "UTC" }).format(start);
    const from = start.toISOString().slice(0, 10);
    return { key: from.slice(0, 7), from, to: end.toISOString().slice(0, 10), short: name({ month: "short" }), long: name({ month: "long", year: "numeric" }) };
  });
}

/** undefined selagi dimuat, null bila peran ini tidak boleh atau gagal. */
function useData<T>(path: string | undefined) {
  const [result, setResult] = useState<{ path: string; data: T | null }>();
  useEffect(() => {
    if (!path) return;
    const controller = new AbortController();
    api<{ data: T }>(path, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setResult({ path, data }); })
      .catch(() => { if (!controller.signal.aborted) setResult({ path, data: null }); });
    return () => controller.abort();
  }, [path]);
  if (!path) return null;
  return result?.path === path ? result.data : undefined;
}

function useMonthlySales(months: Month[]) {
  const [values, setValues] = useState<string[] | null>();
  const key = months.map((month) => `${month.from}:${month.to}`).join(",");
  useEffect(() => {
    let live = true;
    Promise.all(key.split(",").map(async (range) => {
      const [from, to] = range.split(":");
      const { data } = await api<{ data: SalesRow[] | null }>(`/reports/sales?from=${from}&to=${to}`);
      return sumDecimals((data ?? []).map((row) => row.netSales));
    })).then((found) => live && setValues(found), () => live && setValues(null));
    return () => { live = false; };
  }, [key]);
  return values;
}

function Trend({ months, values }: { months: Month[]; values: string[] }) {
  const [active, setActive] = useState(months.length - 1);
  const amounts = values.map(cents);
  const max = amounts.reduce((found, value) => value > found ? value : found, zero);
  // Ruang di atas garis supaya titik tertinggi tidak menempel tepi.
  const points = amounts.map((value, index) => ({ x: (index + 0.5) * 100 / months.length, y: 94 - share(value, max) * 0.86 }));
  const line = points.map((point, index) => `${index ? "L" : "M"}${point.x} ${point.y}`).join(" ");
  return <div className="trend">
    <p className="trend-readout" aria-live="polite"><strong>{rupiah(values[active])}</strong><span className="muted">{months[active].long}, di luar pajak</span></p>
    <div className="trend-plot" onMouseLeave={() => setActive(months.length - 1)}>
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
        <path className="trend-area" d={`${line} L${points[points.length - 1].x} 100 L${points[0].x} 100 Z`} />
        <path className="trend-line" d={line} />
      </svg>
      <span className="trend-dot" style={{ left: `${points[active].x}%`, top: `${points[active].y}%` }} />
      {months.map((month, index) => <button key={month.key} type="button" className={index === active ? "active" : undefined}
        aria-label={`${month.long}: ${rupiah(values[index])}`} onMouseEnter={() => setActive(index)} onFocus={() => setActive(index)}>
        <span>{month.short}</span>
      </button>)}
    </div>
  </div>;
}

function Ranking({ title, rows, href }: { title: string; rows: SalesRow[] | null | undefined; href: string }) {
  if (rows === null) return null;
  const top = (rows ?? []).filter((row) => cents(row.netSales) > zero)
    .sort((a, b) => cents(a.netSales) < cents(b.netSales) ? 1 : -1).slice(0, 5);
  const max = top.length ? cents(top[0].netSales) : zero;
  return <section className="ov-card">
    <header><h2>{title}</h2><Link href={href}>Laporan</Link></header>
    {top.length ? <ol className="ov-bars">{top.map((row) => <li key={row.key}>
      <span>{row.label}</span><b>{rupiah(row.netSales)}</b>
      <i style={{ width: `${share(cents(row.netSales), max)}%` }} />
    </li>)}</ol> : <p className="muted">{rows ? "Belum ada penjualan pada periode ini." : "Memuat…"}</p>}
  </section>;
}

export function SalesOverview() {
  const user = useSession();
  const [months] = useState(() => lastMonths(6, today()));
  const range = `from=${months[0].from}&to=${months[months.length - 1].to}`;
  const sales = useMonthlySales(months);
  const customers = useData<SalesRow[]>(`/reports/sales?${range}&groupBy=customer`);
  const items = useData<SalesRow[]>(`/reports/sales?${range}&groupBy=item`);
  const aging = useData<Aging[]>(has(user, ["financial_reports:view", "invoices_payments:view"]) ? "/reports/ar-aging" : undefined);
  const queues = useData<Queues>("/dashboard/queues");

  const buckets = ([["current", "Belum jatuh tempo"], ["days1To30", "Lewat 1–30 hari"], ["days31To60", "Lewat 31–60 hari"], ["days61To90", "Lewat 61–90 hari"], ["over90", "Lewat di atas 90 hari"]] as const)
    .map(([key, label]) => ({ key, label, value: sumDecimals((aging ?? []).map((row) => row[key])) }));
  const receivable = sumDecimals((aging ?? []).map((row) => row.total));
  const largest = buckets.reduce((found, bucket) => cents(bucket.value) > found ? cents(bucket.value) : found, zero);

  const tiles = [
    sales !== null && { label: "Penjualan bersih bulan ini", href: "/sales/reports", value: sales ? rupiah(sales[sales.length - 1]) : "…", note: sales ? `Bulan lalu ${rupiah(sales[sales.length - 2])}` : "" },
    aging !== null && { label: "Piutang belum lunas", href: "/sales/ar-aging", value: aging ? rupiah(receivable) : "…", note: queues ? `${queues.unpaidInvoices} faktur` : "" },
    queues !== null && { label: "Piutang lewat jatuh tempo", href: "/sales/collections", value: queues ? rupiah(queues.overdueAmount) : "…", note: queues ? `${queues.overdueInvoices} faktur` : "", warn: !!queues?.overdueInvoices },
    queues !== null && { label: "Pesanan belum selesai", href: "/sales/orders", value: queues ? String(queues.openSalesOrders) : "…", note: queues ? `${queues.deliveriesToday} surat jalan hari ini` : "" },
  ].filter((tile) => !!tile);

  const tasks = queues ? [
    { label: "Persetujuan menunggu", count: queues.pendingApprovals, href: "/purchasing/approvals" },
    { label: "Faktur lewat jatuh tempo", count: queues.overdueInvoices, href: "/sales/collections" },
    { label: "Retur penjualan masih draf", count: queues.pendingSalesReturns, href: "/sales/returns" },
    { label: "Barang di bawah stok minimum", count: queues.lowStockItems, href: "/inventory/min-stock" },
    { label: "Batch ditahan mutu", count: queues.heldBatches, href: "/inventory/batches-serials" },
  ].filter((task) => task.count > 0) : [];

  return <div className="overview">
    <p className="ov-actions">
      {has(user, "pos:create") && <Link className="button" href="/pos/terminal">Buka kasir</Link>}
      {has(user, "sales_orders:create") && <Link className="button" href="/sales/quotations/new">Buat penawaran</Link>}
      {has(user, "sales_orders:create") && <Link className="button primary" href="/sales/orders/new">Buat pesanan <ArrowRight /></Link>}
    </p>

    <div className="ov-tiles">{tiles.map((tile) => <Link key={tile.label} href={tile.href} className="ov-tile">
      <span className="muted">{tile.label}</span>
      <strong className={tile.warn ? "warn" : undefined}>{tile.value}</strong>
      <small className="muted">{tile.note}</small>
    </Link>)}</div>

    <div className="ov-main">
      {sales !== null && <section className="ov-card">
        <header><h2>Penjualan bersih 6 bulan</h2><Link href="/sales/reports">Laporan</Link></header>
        {sales ? <Trend months={months} values={sales} /> : <p className="muted">Memuat…</p>}
      </section>}
      {queues !== null && <section className="ov-card">
        <header><h2>Perlu ditindaklanjuti</h2></header>
        {tasks.length ? <ul className="ov-tasks">{tasks.map((task) => <li key={task.label}><Link href={task.href}>
          <span>{task.label}</span><b>{task.count}</b><ChevronRight aria-hidden />
        </Link></li>)}</ul> : <p className="muted">{queues ? "Tidak ada yang menunggu." : "Memuat…"}</p>}
      </section>}
    </div>

    <div className="ov-three">
      {aging !== null && <section className="ov-card">
        <header><h2>Umur piutang</h2><Link href="/sales/ar-aging">Laporan</Link></header>
        {aging ? <ol className="ov-bars">{buckets.map((bucket) => <li key={bucket.key}>
          <span>{bucket.label}</span><b>{rupiah(bucket.value)}</b>
          <i style={{ width: `${share(cents(bucket.value), largest)}%` }} />
        </li>)}</ol> : <p className="muted">Memuat…</p>}
      </section>}
      <Ranking title="Pelanggan teratas" rows={customers} href="/sales/reports" />
      <Ranking title="Barang terlaris" rows={items} href="/sales/reports" />
    </div>
  </div>;
}
