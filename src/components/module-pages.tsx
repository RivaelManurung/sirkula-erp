"use client"

import {
  ArrowDownUp, ArrowRight, ChevronLeft, ChevronRight, CircleCheck, Clock3, Download, FileText,
  History, Pencil, Plus, Printer, Search, SlidersHorizontal,
} from "lucide-react"
import Link from "next/link"
import { useRouter, useSearchParams } from "next/navigation"
import { useState, type FormEvent } from "react"
import { DemoNotice, EmptyState, FieldValue, MissingEntry, PageHeading, StatusBadge } from "@/components/erp-ui"
import { OrderLines } from "@/components/line-items"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { findDocument, identifier, lineTotal, modules, subnav, supportsLines, type Entry, type Field, type LineItem, type Module } from "@/lib/catalog"
import { dateLabel, referenceDate, type Section } from "@/lib/demo"
import { saveEntry, useWorkspace, visibleAtBranch } from "@/lib/store"

export function ModuleNav({ section, active }: { section: Section; active: string }) {
  const links = subnav[section]
  if (!links) return null
  return <nav className="module-nav" aria-label="Halaman modul">{links.map((path) => (
    <Link key={path} className={path === active ? "active" : undefined} aria-current={path === active ? "page" : undefined} href={`/${path}`}>
      {modules[path]?.title ?? (path === "pengaturan/profil" ? "Profil workspace" : "Ringkasan pengaturan")}
    </Link>
  ))}</nav>
}

const syntheticFields: Record<string, Field> = {
  stockStatus: { key: "stockStatus", label: "Status stok" },
}

function statusOf(module: Module, entry: Entry) {
  if (module.path === "persediaan") return Number(entry.values.available) <= Number(entry.values.minimum) ? "Stok menipis" : "Aman"
  return entry.values.status
}

function csvText(value: string) {
  const cleaned = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value
  return `"${cleaned.replaceAll('"', '""')}"`
}

export function exportEntries(module: Module, rows: Entry[], prefix = module.prefix) {
  const fields = module.fields.filter((field) => field.type !== "notes")
  const header = ["Nomor", ...fields.map(({ label }) => label), "Status"]
  const lines = rows.map((entry) => [entry.id, ...fields.map(({ key }) => entry.values[key] ?? ""), statusOf(module, entry) ?? ""])
  const csv = [header, ...lines].map((row) => row.map(csvText).join(",")).join("\r\n")
  const url = URL.createObjectURL(new Blob(["\uFEFF", csv], { type: "text/csv;charset=utf-8" }))
  const link = document.createElement("a")
  link.href = url
  link.download = `${prefix.toLowerCase()}-sirkula.csv`
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function RecordsTable({ module, rows, report = false }: { module: Module; rows: Entry[]; report?: boolean }) {
  const columns = module.columns.map((key) => module.fields.find((field) => field.key === key) ?? syntheticFields[key])
  const withStatus = Boolean(module.statuses) || module.path === "persediaan"
  return <Table className="erp-table records-table">
    <TableHeader><TableRow>
      <TableHead>Nomor</TableHead>
      {columns.map((field) => <TableHead key={field.key} className={field.type === "money" || field.type === "number" ? "amount-cell" : undefined}>{field.label}</TableHead>)}
      {withStatus && <TableHead>Status</TableHead>}
      <TableHead className="row-end"><span className="sr-only">Detail</span></TableHead>
    </TableRow></TableHeader>
    <TableBody>{rows.map((entry) => {
      const href = `/${module.path}/${entry.id}`
      return <TableRow key={entry.id}>
        <TableCell><Link className="record-id" href={href}><FileText size={15} />{entry.id}</Link></TableCell>
        {columns.map((field) => <TableCell key={field.key} className={field.type === "money" || field.type === "number" ? "amount-cell" : undefined}><FieldValue field={field} value={entry.values[field.key]} /></TableCell>)}
        {withStatus && <TableCell><StatusBadge status={statusOf(module, entry)} /></TableCell>}
        <TableCell className="row-end"><Link href={href} className="row-link" aria-label={`${report ? "Buka sumber" : "Buka"} ${entry.id}`}><ChevronRight size={15} /></Link></TableCell>
      </TableRow>
    })}</TableBody>
  </Table>
}

function RecordList({ module, initialStatus }: { module: Module; initialStatus: string }) {
  const { entries, branch } = useWorkspace()
  const [query, setQuery] = useState("")
  const [status, setStatus] = useState(initialStatus)
  const [ascending, setAscending] = useState(false)
  const [page, setPage] = useState(1)
  const options = module.statuses ?? (module.path === "persediaan" ? ["Stok menipis", "Aman"] : module.path === "kontak" ? ["Pelanggan", "Pemasok"] : [])
  const needle = query.toLowerCase().trim()
  const sourceRows = (entries[module.path] ?? []).filter((entry) => visibleAtBranch(entry, branch))
  const rows = sourceRows.filter((entry) => {
    const matchesStatus = !status || (module.path === "kontak" ? entry.values.category : statusOf(module, entry)) === status
    return matchesStatus && [entry.id, ...Object.values(entry.values)].some((value) => value.toLowerCase().includes(needle))
  }).sort((a, b) => ascending ? a.id.localeCompare(b.id, "id", { numeric: true }) : b.id.localeCompare(a.id, "id", { numeric: true }))
  const pageSize = 8
  const maxPage = Math.max(1, Math.ceil(rows.length / pageSize))
  const visiblePage = Math.min(page, maxPage)
  const first = (visiblePage - 1) * pageSize
  const pageRows = rows.slice(first, first + pageSize)

  return <section className="panel module-panel">
    <div className="module-toolbar">
      <div className="module-search"><Search size={16} /><Input value={query} onChange={(event) => { setQuery(event.target.value); setPage(1) }} placeholder={`Cari ${module.singular}…`} aria-label={`Cari ${module.singular}`} /></div>
      <div className="toolbar-actions">
        {options.length > 0 && <label className="select-with-icon"><SlidersHorizontal size={14} /><select value={status} onChange={(event) => { setStatus(event.target.value); setPage(1) }} aria-label="Filter status">
          <option value="">{module.path === "kontak" ? "Semua tipe" : "Semua status"}</option>{options.map((option) => <option key={option} value={option}>{option}</option>)}
        </select></label>}
        <Button type="button" variant="outline" size="icon" aria-label={ascending ? "Urutkan Z ke A" : "Urutkan A ke Z"} onClick={() => { setAscending(!ascending); setPage(1) }}><ArrowDownUp size={15} /></Button>
        <Button type="button" variant="outline" onClick={() => exportEntries(module, rows)} disabled={!rows.length}><Download size={15} />Ekspor</Button>
      </div>
    </div>
    {pageRows.length ? <RecordsTable module={module} rows={pageRows} /> : <EmptyState />}
    <div className="table-footer pagination">
      <span>{rows.length ? `${first + 1}–${first + pageRows.length} dari ${rows.length} hasil` : "0 hasil"}</span>
      {maxPage > 1 && <div><Button variant="outline" size="icon-xs" disabled={visiblePage === 1} onClick={() => setPage(visiblePage - 1)} aria-label="Halaman sebelumnya"><ChevronLeft /></Button><span>{visiblePage} / {maxPage}</span><Button variant="outline" size="icon-xs" disabled={visiblePage === maxPage} onClick={() => setPage(visiblePage + 1)} aria-label="Halaman berikutnya"><ChevronRight /></Button></div>}
    </div>
  </section>
}

export function ModuleList({ module }: { module: Module }) {
  const initialStatus = useSearchParams().get("status") ?? ""
  return <>
    <PageHeading title={module.title} description={module.description}>
      <Button asChild className="primary-action"><Link href={`/${module.path}/baru`}><Plus size={16} />Tambah {module.singular}</Link></Button>
    </PageHeading>
    <ModuleNav section={module.path.split("/")[0] as Section} active={module.path} />
    <RecordList key={`${module.path}:${initialStatus}`} module={module} initialStatus={initialStatus} />
  </>
}

const followups: Record<string, { path: string; name: string }[]> = {
  penjualan: [{ path: "pengiriman", name: "Buat surat jalan" }, { path: "keuangan", name: "Buat faktur" }, { path: "penjualan/retur", name: "Catat retur" }],
  "penjualan/penawaran": [{ path: "penjualan", name: "Buat pesanan penjualan" }],
  pembelian: [{ path: "pembelian/penerimaan", name: "Catat penerimaan" }, { path: "keuangan/tagihan-pemasok", name: "Buat tagihan pemasok" }, { path: "pembelian/retur", name: "Catat retur" }],
  "pembelian/permintaan": [{ path: "pembelian", name: "Buat pesanan pembelian" }],
  "pembelian/penerimaan": [{ path: "keuangan/tagihan-pemasok", name: "Buat tagihan pemasok" }],
  persediaan: [{ path: "persediaan/mutasi", name: "Buat mutasi stok" }, { path: "persediaan/opname", name: "Catat stok opname" }],
  keuangan: [{ path: "keuangan/pembayaran", name: "Catat pembayaran" }],
  "keuangan/tagihan-pemasok": [{ path: "keuangan/pembayaran", name: "Catat pembayaran" }],
  "keuangan/pembayaran": [{ path: "keuangan/rekonsiliasi", name: "Rekonsiliasi pembayaran" }],
}

export function ModuleDetail({ module, id }: { module: Module; id: string }) {
  const { entries } = useWorkspace()
  const row = entries[module.path]?.find((item) => item.id === id)
  if (!row) return <MissingEntry path={module.path} title={module.title} />

  const title = row.values.name || id
  const status = statusOf(module, row)
  const nextStatus = module.statuses?.[(module.statuses.indexOf(status) ?? -1) + 1]
  const related = Object.entries(entries).flatMap(([path, allRows]) => allRows
    .filter((item) => item.id !== id && [item.values.reference, item.values.receipt, item.values.sku].includes(id))
    .map((item) => ({ path, id: item.id, title: modules[path].title })))
  const information = module.fields.filter(({ type }) => type !== "notes")

  function updateStatus() {
    if (!nextStatus || !row) return
    saveEntry(module.path, { ...row, values: { ...row.values, status: nextStatus }, history: [`Status diperbarui menjadi ${nextStatus}.`, ...row.history] })
  }

  return <>
    <PageHeading title={title} description={row.values.name ? id : `${module.title}${row.values.party ? ` · ${row.values.party}` : ""}`} back={{ href: `/${module.path}`, label: module.title }}>
      <Button variant="outline" onClick={() => window.print()}><Printer size={16} />Cetak</Button>
      <Button variant="outline" asChild><Link href={`/${module.path}/${id}/edit`}><Pencil size={15} />Edit</Link></Button>
      {nextStatus && <Button className="primary-action" onClick={updateStatus}><CircleCheck size={16} />Tandai {nextStatus.toLowerCase()}</Button>}
    </PageHeading>
    <div className="detail-grid">
      <section className="panel detail-panel">
        <header className="inner-heading"><div><h2>Informasi {module.singular}</h2><p>Data dan referensi dokumen</p></div>{status && <StatusBadge status={status} />}</header>
        <dl className="detail-fields">{information.map((field) => {
          const value = row.values[field.key]
          const linked = ["reference", "receipt", "sku"].includes(field.key) && value ? findDocument(entries, value) : undefined
          return <div key={field.key}><dt>{field.label}</dt><dd><FieldValue field={field} value={value} href={linked ? `/${linked.path}/${linked.entry.id}` : undefined} /></dd></div>
        })}</dl>
        {!!row.lines?.length && <OrderLines lines={row.lines} products={entries.persediaan} />}
        {module.path === "persediaan/opname" && <div className="detail-note"><h3>Selisih jumlah</h3><p>{Number(row.values.physical) - Number(row.values.system)} unit</p></div>}
        <div className="detail-note"><h3>Catatan</h3><p>{row.values.note || "Belum ada catatan."}</p></div>
      </section>
      <div className="detail-side">
        {followups[module.path]?.length > 0 && <section className="panel">
          <header className="inner-heading"><h2>Tindakan terkait</h2></header>
          <div className="related-list">{followups[module.path].map(({ path, name }) => <Link href={`/${path}/baru?ref=${encodeURIComponent(id)}`} key={path}><Plus size={16} />{name}<ArrowRight size={14} /></Link>)}</div>
        </section>}
        {related.length > 0 && <section className="panel">
          <header className="inner-heading"><h2>Dokumen terkait</h2></header>
          <div className="related-list">{related.map((item) => <Link key={item.id} href={`/${item.path}/${item.id}`}><FileText size={15} /><span>{item.id}<small>{item.title}</small></span><ChevronRight size={15} /></Link>)}</div>
        </section>}
        <section className="panel">
          <header className="inner-heading"><h2><History size={16} />Riwayat aktivitas</h2></header>
          <ul className="history-list">{row.history.length ? row.history.map((entry, index) => <li key={`${index}:${entry}`}><Clock3 size={13} />{entry}</li>) : <li>Belum ada perubahan.</li>}</ul>
        </section>
      </div>
    </div>
  </>
}

function FieldInput({ field, value, references }: { field: Field; value?: string; references: string[] }) {
  const required = !field.optional
  if (field.type === "select") {
    return <select className="form-select" id={field.key} name={field.key} defaultValue={value ?? ""} required={required}>
      <option value="" disabled>Pilih {field.label.toLowerCase()}</option>
      {field.options?.map((option) => <option key={option} value={option}>{option}</option>)}
    </select>
  }
  if (field.type === "notes") return <textarea id={field.key} name={field.key} rows={3} defaultValue={value} placeholder="Tambahkan catatan…" />
  const isNumber = field.type === "money" || field.type === "number"
  const type = field.type === "date" ? "date" : isNumber ? "number" : field.key === "email" ? "email" : "text"
  return <>
    <Input id={field.key} name={field.key} type={type} defaultValue={value} required={required} min={isNumber ? 0 : undefined} step={isNumber ? 1 : undefined} list={references.length ? `values-${field.key}` : undefined} placeholder={isNumber ? "0" : undefined} />
    {!!references.length && <datalist id={`values-${field.key}`}>{references.map((option) => <option key={option} value={option} />)}</datalist>}
  </>
}

export function ModuleForm({ module, id }: { module: Module; id?: string }) {
  const sourceId = useSearchParams().get("ref") ?? ""
  const { entries } = useWorkspace()
  const row = id ? entries[module.path]?.find((entry) => entry.id === id) : undefined
  const source = sourceId ? findDocument(entries, sourceId) : undefined
  if (id && !row) return <MissingEntry path={module.path} title={module.title} />
  return <RecordForm key={`${module.path}:${id ?? "baru"}:${sourceId}`} module={module} row={row} source={source} />
}

function RecordForm({ module, row, source }: { module: Module; row?: Entry; source?: ReturnType<typeof findDocument> }) {
  const router = useRouter()
  const { entries, branch } = useWorkspace()
  const rows = entries[module.path] ?? []
  const sourceValues = source?.entry.values
  const id = row?.id
  const sourceId = source?.entry.id ?? ""
  const allowLines = supportsLines(module.path)
  const [lines, setLines] = useState<LineItem[]>(() => row?.lines ?? source?.entry.lines ?? [])
  const [error, setError] = useState("")
  const back = id ? `/${module.path}/${id}` : `/${module.path}`
  const prefill: Record<string, string> = {
    date: referenceDate,
    branch: sourceValues?.branch || (branch === "Semua cabang" ? "" : branch),
    party: sourceValues?.party ?? "",
    amount: sourceValues?.amount ?? "",
    reference: source?.path === "pembelian/penerimaan" ? sourceValues?.reference ?? "" : sourceId,
    receipt: source?.path === "pembelian/penerimaan" ? sourceId : "",
    sku: source?.path === "persediaan" ? sourceId : sourceValues?.sku ?? "",
  }
  const suggestions = {
    reference: Object.values(entries).flatMap((allRows) => allRows.filter((item) => item.values.date).map((item) => item.id)),
    receipt: entries["pembelian/penerimaan"].map((item) => item.id),
    sku: entries.persediaan.map((item) => item.id),
    party: [...new Set(entries.kontak.map((item) => item.values.name))],
    warehouse: entries["persediaan/gudang"].map((item) => item.values.name),
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const values = Object.fromEntries(module.fields.map((field) => [field.key, String(fields.get(field.key) ?? "").trim()]))
    if (allowLines && lines.length) values.amount = String(lines.reduce((sum, item) => sum + lineTotal(item), 0))
    if (module.fields.some((field) => !field.optional && !values[field.key])) {
      setError("Isi semua kolom yang wajib diisi.")
      return
    }
    if (module.path === "persediaan/mutasi" && values.from === values.to) {
      setError("Gudang tujuan harus berbeda dari gudang asal.")
      return
    }
    if (module.path === "keuangan/jurnal" && values.debit === values.credit) {
      setError("Akun debit dan kredit harus berbeda.")
      return
    }
    if (values.validUntil && values.date > values.validUntil) {
      setError("Masa berlaku harus berakhir pada atau setelah tanggal penawaran.")
      return
    }
    const newId = row?.id ?? identifier(module.path, rows)
    if (module.statuses) values.status = row?.values.status ?? module.statuses[0]
    saveEntry(module.path, { id: newId, values, lines: allowLines ? lines : undefined, history: [row ? "Informasi diperbarui." : "Dokumen dibuat.", ...(row?.history ?? [])] })
    router.push(`/${module.path}/${newId}`)
  }

  const showDate = row?.values.date
  const heading = `${row ? "Edit" : "Tambah"} ${module.singular}`
  return <>
    <PageHeading title={heading} description={row ? [row.id, showDate && dateLabel(showDate)].filter(Boolean).join(" · ") : module.description} back={{ href: back, label: row ? row.id : module.title }} />
    <form onSubmit={submit} className="panel record-form">
      <header className="inner-heading"><div><h2>Informasi {module.singular}</h2><p>Kolom bertanda * wajib diisi.</p></div></header>
      <div className="form-fields">{module.fields.filter((field) => field.key !== "amount" || !allowLines || !lines.length).map((field) => (
        <div key={field.key} className={field.type === "notes" ? "form-wide form-field" : "form-field"}>
          <label htmlFor={field.key}>{field.label}{!field.optional && <span className="field-required"> *</span>}{field.type === "money" ? " (Rp)" : ""}</label>
          <FieldInput field={field} value={row?.values[field.key] ?? prefill[field.key]} references={suggestions[field.key as keyof typeof suggestions] ?? []} />
        </div>
      ))}</div>
      {allowLines && <OrderLines lines={lines} products={entries.persediaan} onChange={setLines} />}
      {error && <p className="form-error" role="alert">{error}</p>}
      <footer className="form-footer"><Button asChild variant="outline"><Link href={back}>Batal</Link></Button><Button type="submit" className="primary-action">{row ? "Simpan perubahan" : module.statuses ? "Simpan draft" : "Simpan"}</Button></footer>
    </form>
    <DemoNotice />
  </>
}
