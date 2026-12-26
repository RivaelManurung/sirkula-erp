"use client"

import { ArrowRight, Building2, ChartNoAxesCombined, ContactRound, Download, FileText, Package, ReceiptText, ShoppingBag, ShoppingCart, Truck, WalletCards } from "lucide-react"
import Link from "next/link"
import { useSearchParams } from "next/navigation"
import { useState, type FormEvent } from "react"
import { ActivityTable, Dashboard, PeriodPicker, TrendChart } from "@/components/dashboard"
import { DemoNotice, EmptyState, PageHeading } from "@/components/erp-ui"
import { exportEntries, ModuleDetail, ModuleForm, ModuleList, ModuleNav, RecordsTable } from "@/components/module-pages"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { modules, reports } from "@/lib/catalog"
import { dateFromEnd, idr, rupiah, type Period } from "@/lib/demo"
import type { WorkspaceRoute } from "@/lib/routes"
import { updateWorkspace, useWorkspace, visibleAtBranch } from "@/lib/store"

function NewTransaction() {
  const actions = [
    { module: "penjualan", icon: ShoppingBag, tone: "violet" },
    { module: "pembelian", icon: ShoppingCart, tone: "blue" },
    { module: "pembelian/penerimaan", icon: Package, tone: "cyan" },
    { module: "pengiriman", icon: Truck, tone: "cyan" },
    { module: "keuangan", icon: ReceiptText, tone: "amber" },
    { module: "keuangan/pembayaran", icon: WalletCards, tone: "green" },
  ]
  return <>
    <PageHeading title="Buat transaksi" description="Pilih dokumen yang ingin dibuat." back={{ href: "/", label: "Ringkasan" }} />
    <div className="directory-grid">{actions.map(({ module, icon: Icon, tone }) => <Link className="panel directory-card" key={module} href={`/${module}/baru`}>
      <span className={`icon-tile tone-${tone}`}><Icon size={17} /></span>
      <div><h2>{modules[module].title}</h2><p>{modules[module].description}</p></div><ArrowRight size={16} />
    </Link>)}</div>
  </>
}

function Settings() {
  const { company, branch } = useWorkspace()
  const options = [
    { href: "/pengaturan/profil", title: "Profil workspace", description: company, icon: Building2 },
    { href: "/pengaturan/cabang", title: "Cabang", description: `Cabang aktif: ${branch}`, icon: Package },
    { href: "/pengaturan/pengguna", title: "Pengguna dan peran", description: "Anggota dan pembagian peran", icon: ContactRound },
  ]
  return <>
    <PageHeading title="Pengaturan" description="Kelola profil, cabang, dan pengguna workspace." />
    <ModuleNav section="pengaturan" active="pengaturan" />
    <div className="directory-grid">{options.map(({ href, title, description, icon: Icon }) => <Link className="panel directory-card" key={href} href={href}>
      <span className="icon-tile tone-violet"><Icon size={17} /></span>
      <div><h2>{title}</h2><p>{description}</p></div><ArrowRight size={16} />
    </Link>)}</div>
  </>
}

function Profile() {
  const { company, email, branch } = useWorkspace()
  const [saved, setSaved] = useState(false)
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const name = String(fields.get("company") ?? "").trim()
    if (!name) return
    updateWorkspace((data) => ({ ...data, company: name, email: String(fields.get("email") ?? "").trim() }))
    setSaved(true)
  }
  return <>
    <PageHeading title="Profil workspace" description="Identitas organisasi dan kontak operasional." back={{ href: "/pengaturan", label: "Pengaturan" }} />
    <form className="panel record-form" onSubmit={submit} onChange={() => setSaved(false)} key={`${company}:${email}`}>
      <header className="inner-heading"><div><h2>Informasi organisasi</h2><p>Cabang aktif: {branch}</p></div></header>
      <div className="form-fields">
        <div className="form-field"><label htmlFor="company">Nama perusahaan</label><Input id="company" name="company" defaultValue={company} required /></div>
        <div className="form-field"><label htmlFor="email">Email operasional</label><Input id="email" name="email" type="email" defaultValue={email} required /></div>
      </div>
      <footer className="form-footer">{saved && <span role="status" className="form-success">Perubahan tersimpan.</span>}<Button type="submit" className="primary-action">Simpan profil</Button></footer>
    </form>
    <DemoNotice />
  </>
}

function Reports() {
  return <>
    <PageHeading title="Laporan" description="Buka laporan operasional dan ekspor data yang sedang ditampilkan." />
    <div className="directory-grid">{Object.entries(reports).map(([slug, report]) => <Link href={`/laporan/${slug}`} className="panel directory-card" key={slug}>
      <span className="icon-tile tone-violet"><ChartNoAxesCombined size={17} /></span><div><h2>{report.title}</h2><p>{report.description}</p></div><ArrowRight size={16} />
    </Link>)}</div>
  </>
}

function ReportDetail({ report }: { report: { title: string; description: string; source: string } }) {
  const { entries, branch } = useWorkspace()
  const search = useSearchParams()
  const [period, setPeriod] = useState<Period>(() => search.get("periode") === "7" ? 7 : 14)
  const isStock = report.source === "persediaan"
  const isReceivable = report.source === "keuangan"
  const definition = modules[report.source]
  const fromDate = dateFromEnd(period - 1)
  const rows = entries[report.source].filter((entry) => visibleAtBranch(entry, branch)
    && (isStock || (entry.values.date >= fromDate && entry.values.date <= dateFromEnd(0) && entry.values.status !== "Draft"))
    && (!isReceivable || !["Draft", "Selesai"].includes(entry.values.status)))
  const stockTotal = rows.reduce((sum, { values }) => sum + Number(values.available || 0), 0)
  const moneyTotal = rows.reduce((sum, { values }) => sum + Number(values.amount || 0), 0)
  return <>
    <PageHeading title={report.title} description={report.description} back={{ href: "/laporan", label: "Semua laporan" }}>
      {!isStock && <PeriodPicker period={period} setPeriod={setPeriod} />}
      <Button variant="outline" onClick={() => exportEntries(definition, rows, report.title.replaceAll(" ", "-"))} disabled={!rows.length}><Download size={16} />Ekspor CSV</Button>
    </PageHeading>
    <div className="report-metrics">
      <div className="panel report-metric"><span>{isStock ? "Jumlah SKU" : "Jumlah dokumen"}</span><strong>{idr.format(rows.length)}</strong></div>
      <div className="panel report-metric"><span>{isStock ? "Total unit tersedia" : "Total nilai tercatat"}</span><strong>{isStock ? idr.format(stockTotal) : rupiah(moneyTotal)}</strong></div>
      <div className="panel report-metric"><span>Cabang</span><strong>{branch}</strong></div>
    </div>
    {!isStock && !isReceivable && <div className="report-trend"><TrendChart period={period} /></div>}
    <section className="panel module-panel">
      <header className="inner-heading"><div><h2>Rincian sumber</h2><p>Buka nomor untuk melihat dokumen yang menyusun laporan.</p></div><FileText className="muted" size={18} /></header>
      {rows.length ? <RecordsTable module={definition} rows={rows} report /> : <EmptyState />}
    </section>
  </>
}

export function WorkspacePage({ route }: { route: WorkspaceRoute }) {
  switch (route.view) {
    case "dashboard": return <Dashboard />
    case "new": return <NewTransaction />
    case "activity": return <><PageHeading title="Aktivitas transaksi" description="Telusuri penjualan, pembelian, pengiriman, dan tagihan." back={{ href: "/", label: "Ringkasan" }} /><ActivityTable /></>
    case "list": return <ModuleList module={route.module} />
    case "detail": return <ModuleDetail id={route.id} module={route.module} />
    case "create": return <ModuleForm module={route.module} />
    case "edit": return <ModuleForm id={route.id} module={route.module} />
    case "reports": return <Reports />
    case "report": return <ReportDetail report={route.report} />
    case "settings": return <Settings />
    case "profile": return <Profile />
  }
}
