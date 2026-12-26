"use client"

import {
  ArrowDownRight, ArrowRight, ArrowUpRight, CalendarDays, ChevronDown, ChevronRight,
  ClipboardCheck, FileText, Package, PackageOpen, Plus, ReceiptText, ShoppingBag,
  ShoppingCart, Truck, WalletCards, type LucideIcon,
} from "lucide-react"
import Link from "next/link"
import { useState } from "react"
import { EmptyState, PageHeading, StatusBadge } from "@/components/erp-ui"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { documentPaths, type Entry } from "@/lib/catalog"
import { dateFromEnd, dateLabel, idr, rupiah, sections, type Kind, type Period } from "@/lib/demo"
import { useWorkspace, visibleAtBranch } from "@/lib/store"

const kindIcons = {
  Penjualan: { icon: ShoppingBag, tone: "violet" },
  Pembelian: { icon: ShoppingCart, tone: "blue" },
  Pengiriman: { icon: Truck, tone: "cyan" },
  Tagihan: { icon: FileText, tone: "amber" },
}
type ActivityTab = "Semua" | Kind
const tabs: ActivityTab[] = ["Semua", "Penjualan", "Pembelian", "Pengiriman", "Tagihan"]

function totalBetween(entries: Entry[], branch: string, from: string, to: string) {
  return entries
    .filter((item) => visibleAtBranch(item, branch) && item.values.status !== "Draft" && item.values.date >= from && item.values.date <= to)
    .reduce((sum, item) => sum + Number(item.values.amount), 0)
}

function MetricCards({ period }: { period: Period }) {
  const { entries, branch } = useWorkspace()
  const activeOrders = entries.penjualan.filter((entry) => visibleAtBranch(entry, branch) && !["Selesai", "Draft"].includes(entry.values.status)).length
  const lowStock = entries.persediaan.filter((entry) => visibleAtBranch(entry, branch) && Number(entry.values.available) <= Number(entry.values.minimum)).length
  const decimal = new Intl.NumberFormat("id-ID", { maximumFractionDigits: 1 })
  function moneyMetric(path: "penjualan" | "pembelian") {
    const current = totalBetween(entries[path], branch, dateFromEnd(period - 1), dateFromEnd(0))
    const previous = totalBetween(entries[path], branch, dateFromEnd(period * 2 - 1), dateFromEnd(period))
    const percent = previous ? (current - previous) / previous * 100 : 0
    return { value: `Rp ${decimal.format(current / 1000000)} jt`, change: previous ? `${percent < 0 ? "−" : "+"}${decimal.format(Math.abs(percent))}%` : undefined, positive: percent >= 0 }
  }
  const cards: { label: string; value: string; icon: LucideIcon; tone: string; hint: string; link: string; change?: string; positive?: boolean }[] = [
    { label: "Total penjualan", ...moneyMetric("penjualan"), icon: WalletCards, tone: "violet", hint: "vs. periode sebelumnya", link: `/laporan/penjualan?periode=${period}` },
    { label: "Total pembelian", ...moneyMetric("pembelian"), icon: ShoppingCart, tone: "blue", hint: "vs. periode sebelumnya", link: `/laporan/pembelian?periode=${period}` },
    { label: "Pesanan aktif", value: idr.format(activeOrders), icon: Package, tone: "cyan", hint: "Dalam proses pemenuhan", link: "/penjualan?status=Diproses" },
    { label: "Stok menipis", value: `${idr.format(lowStock)} SKU`, icon: PackageOpen, tone: "amber", hint: "Mencapai batas minimum", link: "/persediaan?status=Stok+menipis" },
  ]

  return <div className="metric-grid">{cards.map(({ label, value, icon: Icon, tone, change, hint, link, positive }) => (
    <Link key={label} href={link} className="panel metric-card">
      <div className="metric-top"><span className={`icon-tile tone-${tone}`}><Icon size={17} strokeWidth={1.9} /></span><ArrowUpRight className="metric-arrow" size={16} /></div>
      <div className="metric-label">{label}</div>
      <div className="metric-value">{value}</div>
      <div className="metric-caption">{change && <span className={`delta ${positive ? "delta-up" : "delta-down"}`}>{positive ? <ArrowUpRight size={12} /> : <ArrowDownRight size={12} />}{change}</span>}<span>{hint}</span></div>
    </Link>
  ))}</div>
}

export function PeriodPicker({ period, setPeriod }: { period: Period; setPeriod: (period: Period) => void }) {
  return <DropdownMenu>
    <DropdownMenuTrigger asChild><Button variant="outline" className="period-button"><CalendarDays size={16} /><span>{period === 7 ? "11–17 Des 2026" : "4–17 Des 2026"}</span><ChevronDown size={14} /></Button></DropdownMenuTrigger>
    <DropdownMenuContent align="end"><DropdownMenuItem onSelect={() => setPeriod(7)}>7 hari terakhir</DropdownMenuItem><DropdownMenuItem onSelect={() => setPeriod(14)}>14 hari terakhir</DropdownMenuItem></DropdownMenuContent>
  </DropdownMenu>
}

export function TrendChart({ period }: { period: Period }) {
  const { entries, branch } = useWorkspace()
  const [selected, setSelected] = useState<number | null>(null)
  const step = period / 7
  const points = Array.from({ length: 7 }, (_, index) => {
    const to = dateFromEnd(step * (6 - index))
    const from = dateFromEnd(step * (7 - index) - 1)
    return {
      day: Number(to.slice(-2)), firstDay: Number(from.slice(-2)),
      sales: totalBetween(entries.penjualan, branch, from, to) / 1000000,
      purchases: totalBetween(entries.pembelian, branch, from, to) / 1000000,
    }
  })
  const active = selected === null ? undefined : points[selected]
  const max = Math.max(20, Math.ceil(Math.max(...points.map(({ sales }) => sales)) / 20) * 20)
  return (
    <section className="panel chart-panel" aria-labelledby="trend-title">
      <div className="chart-heading">
        <div><h2 id="trend-title">Tren penjualan &amp; pembelian</h2><p>Juta rupiah {step > 1 ? "per dua hari" : "per hari"}</p></div>
        <div className="chart-legend"><span><i className="legend-swatch sales" />Penjualan</span><span><i className="legend-swatch purchases" />Pembelian</span></div>
      </div>
      <div className="chart-grid">
        <div className="chart-lines" aria-hidden="true">{[1, .75, .5, .25, 0].map((tick) => <div className="chart-line" key={tick}><span>{max * tick === 0 ? "0" : `${max * tick} jt`}</span><i /></div>)}</div>
        <div className="chart-columns">
          {points.map(({ day, firstDay, sales, purchases }, index) => (
            <button key={day} type="button" className="chart-column" data-active={selected === index || undefined}
              onMouseEnter={() => setSelected(index)} onMouseLeave={() => setSelected(null)}
              onFocus={() => setSelected(index)} onBlur={() => setSelected(null)} onClick={() => setSelected(index)}
              aria-label={`${firstDay === day ? day : `${firstDay} sampai ${day}`} Desember. Penjualan ${sales} juta. Pembelian ${purchases} juta.`}>
              <span className="chart-bars"><i className="sales" style={{ height: `${sales / max * 100}%` }} /><i className="purchases" style={{ height: `${purchases / max * 100}%` }} /></span>
              <span className="chart-day">{day} Des</span>
            </button>
          ))}
        </div>
      </div>
      <div className={`chart-readout${active ? " chart-readout-visible" : ""}`} aria-hidden="true">
        {active && <><strong>{active.firstDay === active.day ? active.day : `${active.firstDay}–${active.day}`} Des</strong><span>Penjualan {idr.format(active.sales)} jt</span><span>Pembelian {idr.format(active.purchases)} jt</span></>}
      </div>
    </section>
  )
}

function Attention() {
  const { entries, branch } = useWorkspace()
  const read = (path: string, predicate: (entry: Entry) => boolean) => entries[path].filter((entry) => visibleAtBranch(entry, branch) && predicate(entry)).length
  const alerts = [
    { title: "PO menunggu persetujuan", description: "Tinjau pesanan pembelian", count: read("pembelian", (entry) => entry.values.status === "Menunggu"), icon: ClipboardCheck, tone: "amber", href: "/pembelian?status=Menunggu" },
    { title: "Stok di bawah minimum", description: "Periksa kebutuhan barang", count: read("persediaan", (entry) => Number(entry.values.available) <= Number(entry.values.minimum)), icon: PackageOpen, tone: "red", href: "/persediaan?status=Stok+menipis" },
    { title: "Faktur jatuh tempo", description: "Tindak lanjuti pembayaran", count: read("keuangan", (entry) => entry.values.status === "Jatuh tempo"), icon: ReceiptText, tone: "violet", href: "/keuangan?status=Jatuh+tempo" },
  ]

  return <section className="panel attention-panel">
    <div className="attention-heading"><h2>Perlu perhatian</h2><span className="attention-total">{alerts.reduce((sum, alert) => sum + alert.count, 0)}</span></div>
    <div className="attention-list">{alerts.map(({ title, description, count, icon: Icon, tone, href }) => (
      <Link key={title} href={href} className="attention-row">
        <span className={`icon-tile tone-${tone}`}><Icon size={17} /></span>
        <span className="attention-copy"><strong>{title}</strong><small>{description}</small></span>
        <span className="attention-count">{count}</span><ChevronRight size={14} className="attention-chevron" />
      </Link>
    ))}</div>
    <Link href="/aktivitas" className="attention-footer">Lihat aktivitas <ArrowRight size={14} /></Link>
  </section>
}

export function ActivityTable({ compact = false }: { compact?: boolean }) {
  const { entries, branch } = useWorkspace()
  const [filter, setFilter] = useState<ActivityTab>("Semua")
  const activities = (Object.entries(documentPaths) as [Kind, string][])
    .filter(([kind]) => filter === "Semua" || filter === kind)
    .flatMap(([kind, path]) => entries[path].filter((entry) => visibleAtBranch(entry, branch)).map((entry) => ({ ...entry, path, kind })))
    .sort((a, b) => b.values.date.localeCompare(a.values.date) || (b.values.time ?? "23:59").localeCompare(a.values.time ?? "23:59"))
  const displayed = compact ? activities.slice(0, 5) : activities

  return <section className="panel activity-panel">
    <div className="activity-heading"><div><h2>{compact ? "Transaksi terbaru" : "Transaksi"}</h2><p>Dokumen operasional dari seluruh tim</p></div>
      {compact && <Button asChild variant="outline" className="all-activity"><Link href="/aktivitas">Lihat semua <ArrowRight size={14} /></Link></Button>}
    </div>
    <div className="activity-tabs" aria-label="Jenis transaksi">{tabs.map((tab) => <button type="button" key={tab} onClick={() => setFilter(tab)} aria-pressed={filter === tab}>{tab}</button>)}</div>
    {displayed.length ? <Table className="erp-table activity-table">
      <TableHeader><TableRow><TableHead>Dokumen</TableHead><TableHead>Mitra</TableHead><TableHead>Tanggal</TableHead><TableHead>Status</TableHead><TableHead className="amount-cell">Nilai</TableHead><TableHead className="row-end"><span className="sr-only">Detail</span></TableHead></TableRow></TableHeader>
      <TableBody>{displayed.map(({ id, values, kind, path }) => {
        const { icon: Icon, tone } = kindIcons[kind]
        const href = `/${path}/${id}`
        return <TableRow key={id}>
          <TableCell><Link href={href} className="doc-link"><span className={`icon-tile doc-icon tone-${tone}`}><Icon size={15} /></span><span><strong>{id}</strong><small>{kind}</small></span></Link></TableCell>
          <TableCell className="party-cell">{values.party}</TableCell>
          <TableCell className="muted"><time dateTime={values.date}>{dateLabel(values.date)}</time></TableCell>
          <TableCell><StatusBadge status={values.status} /></TableCell>
          <TableCell className="amount-cell">{rupiah(Number(values.amount))}</TableCell>
          <TableCell className="row-end"><Link href={href} aria-label={`Buka ${id}`} className="row-link"><ChevronRight size={16} /></Link></TableCell>
        </TableRow>
      })}</TableBody>
    </Table> : <EmptyState />}
    <div className="table-footer">Menampilkan {displayed.length} dari {activities.length} transaksi</div>
  </section>
}

export function Dashboard() {
  const [period, setPeriod] = useState<Period>(7)
  return <>
    <PageHeading title="Ringkasan" description={sections.ringkasan.description}>
      <PeriodPicker period={period} setPeriod={setPeriod} />
      <Button asChild className="primary-action"><Link href="/baru"><Plus size={17} />Buat transaksi</Link></Button>
    </PageHeading>
    <MetricCards period={period} />
    <div className="dashboard-middle"><TrendChart period={period} /><Attention /></div>
    <ActivityTable compact />
  </>
}
