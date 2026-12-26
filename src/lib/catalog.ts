import { contacts, dateFromEnd, referenceDate, stock, transactions, type Section } from "@/lib/demo"

export type Field = {
  key: string
  label: string
  type?: "money" | "number" | "date" | "select" | "notes"
  options?: readonly string[]
  optional?: boolean
}

export type Module = {
  path: string
  title: string
  singular: string
  description: string
  prefix: string
  fields: readonly Field[]
  columns: readonly string[]
  statuses?: readonly string[]
  fixture?: readonly string[][]
}

export interface Entry {
  id: string
  values: Record<string, string>
  history: string[]
  lines?: LineItem[]
}

export interface LineItem {
  sku: string
  quantity: number
  price: number
}

export const supportsLines = (path: string) => ["penjualan", "penjualan/penawaran", "pembelian", "keuangan", "keuangan/tagihan-pemasok"].includes(path)
export const lineTotal = (line: LineItem) => line.quantity * line.price

const branch = { key: "branch", label: "Cabang", type: "select", options: ["Jakarta", "Surabaya"] } as const
const date = { key: "date", label: "Tanggal", type: "date" } as const
const quantity = { key: "quantity", label: "Kuantitas", type: "number" } as const
const amount = { key: "amount", label: "Nilai", type: "money" } as const
const note = { key: "note", label: "Catatan", type: "notes", optional: true } as const
const reference = { key: "reference", label: "Dokumen referensi" } as const
const warehouse = { key: "warehouse", label: "Gudang" } as const
const sku = { key: "sku", label: "Produk / SKU" } as const
const party = { key: "party", label: "Pelanggan" } as const
const vendor = { key: "party", label: "Pemasok" } as const
const flow = ["Draft", "Menunggu", "Diproses", "Selesai"] as const
export const referenceable = ["penjualan", "pembelian", "pengiriman", "keuangan", "persediaan"]

const documents = [
  { path: "penjualan", title: "Pesanan penjualan", singular: "pesanan penjualan", description: "Pesanan pelanggan, nilai transaksi, dan progres pemenuhan.", prefix: "SO", fields: [party, date, branch, amount, { ...reference, optional: true }, note], columns: ["party", "date", "branch", "amount"], statuses: flow },
  { path: "penjualan/penawaran", title: "Penawaran", singular: "penawaran", description: "Siapkan harga dan syarat penjualan untuk calon pembeli.", prefix: "QT", fields: [party, date, branch, amount, { key: "validUntil", label: "Berlaku sampai", type: "date" }, note], columns: ["party", "validUntil", "branch", "amount"], statuses: ["Draft", "Dikirim", "Diterima"], fixture: [["QT-2612-001", "PT Ritel Sejahtera", "2026-12-17", "Jakarta", "12500000", "2026-12-31", "Harga termasuk pengiriman Jakarta.", "Dikirim"]] },
  { path: "penjualan/retur", title: "Retur penjualan", singular: "retur penjualan", description: "Catat barang kembali dan lacak pesanan asalnya.", prefix: "SR", fields: [party, reference, sku, quantity, date, branch, note], columns: ["party", "reference", "quantity", "date"], statuses: flow, fixture: [["SR-2612-001", "PT Ritel Sejahtera", "SO-2612-084", "BRG-014", "2", "2026-12-17", "Jakarta", "Kemasan penyok.", "Menunggu"]] },
  { path: "pembelian", title: "Pesanan pembelian", singular: "pesanan pembelian", description: "Pesanan pemasok yang menunggu persetujuan atau penerimaan.", prefix: "PO", fields: [vendor, date, branch, amount, { ...reference, optional: true }, note], columns: ["party", "date", "branch", "amount"], statuses: flow },
  { path: "pembelian/permintaan", title: "Permintaan pembelian", singular: "permintaan pembelian", description: "Kebutuhan barang dari tim operasional sebelum PO dibuat.", prefix: "PR", fields: [{ key: "requester", label: "Pemohon" }, sku, quantity, date, branch, note], columns: ["requester", "sku", "quantity", "date"], statuses: ["Draft", "Menunggu", "Disetujui"], fixture: [["PR-2612-001", "Tim Gudang", "BRG-014", "60", "2026-12-17", "Jakarta", "Stok di bawah batas minimum.", "Menunggu"]] },
  { path: "pembelian/penerimaan", title: "Penerimaan barang", singular: "penerimaan barang", description: "Catat barang datang dan selisih penerimaan dari PO.", prefix: "GR", fields: [vendor, reference, sku, { ...quantity, label: "Kuantitas diterima" }, warehouse, date, branch, note], columns: ["reference", "party", "quantity", "date"], statuses: ["Draft", "Diperiksa", "Diterima"], fixture: [["GR-2612-001", "PT Nusantara Kemasan", "PO-2612-033", "BRG-032", "100", "Gudang Surabaya", "2026-12-14", "Surabaya", "Barang diterima dalam kondisi baik.", "Diterima"]] },
  { path: "pembelian/retur", title: "Retur pembelian", singular: "retur pembelian", description: "Pantau pengembalian barang ke pemasok.", prefix: "VR", fields: [vendor, reference, sku, quantity, date, branch, note], columns: ["party", "reference", "quantity", "date"], statuses: flow, fixture: [["VR-2612-001", "PT Nusantara Kemasan", "PO-2612-033", "BRG-032", "5", "2026-12-15", "Surabaya", "Kardus rusak saat pengiriman.", "Diproses"]] },
  { path: "persediaan", title: "Produk", singular: "produk", description: "Katalog barang, saldo tersedia, dan batas pengisian ulang.", prefix: "BRG", fields: [{ key: "name", label: "Nama produk" }, { key: "category", label: "Kategori" }, branch, { key: "available", label: "Stok tersedia", type: "number" }, { key: "minimum", label: "Stok minimum", type: "number" }, note], columns: ["name", "category", "branch", "available", "minimum"] },
  { path: "persediaan/mutasi", title: "Mutasi stok", singular: "mutasi stok", description: "Lacak pemindahan barang antar gudang.", prefix: "TR", fields: [sku, { key: "from", label: "Gudang asal" }, { key: "to", label: "Gudang tujuan" }, quantity, date, branch, note], columns: ["sku", "from", "to", "quantity", "date"], statuses: ["Draft", "Dalam perjalanan", "Diterima"], fixture: [["TR-2612-001", "BRG-032", "Gudang Jakarta", "Gudang Surabaya", "40", "2026-12-16", "Jakarta", "", "Dalam perjalanan"]] },
  { path: "persediaan/opname", title: "Stok opname", singular: "stok opname", description: "Bandingkan stok sistem dengan hasil penghitungan fisik.", prefix: "OP", fields: [sku, warehouse, { key: "system", label: "Stok sistem", type: "number" }, { key: "physical", label: "Stok fisik", type: "number" }, date, branch, note], columns: ["sku", "warehouse", "system", "physical", "date"], statuses: ["Draft", "Ditinjau", "Selesai"], fixture: [["OP-2612-001", "BRG-018", "Gudang Jakarta", "20", "18", "2026-12-15", "Jakarta", "Selisih dua unit rusak.", "Ditinjau"]] },
  { path: "persediaan/gudang", title: "Gudang", singular: "gudang", description: "Daftar lokasi penyimpanan dan penanggung jawab.", prefix: "GDG", fields: [{ key: "name", label: "Nama gudang" }, branch, { key: "address", label: "Alamat" }, { key: "manager", label: "Penanggung jawab" }, note], columns: ["name", "branch", "address", "manager"], fixture: [["GDG-001", "Gudang Jakarta", "Jakarta", "Jl. Raya Cakung 18", "Andi Saputra", ""], ["GDG-002", "Gudang Surabaya", "Surabaya", "Jl. Margomulyo 12", "Laras Putri", ""]] },
  { path: "pengiriman", title: "Surat jalan", singular: "surat jalan", description: "Pantau barang siap kirim, dalam perjalanan, dan terkirim.", prefix: "SJ", fields: [party, date, branch, amount, { ...reference, optional: true }, { key: "tracking", label: "Nomor resi", optional: true }, note], columns: ["party", "reference", "date", "branch"], statuses: flow },
  { path: "keuangan", title: "Faktur pelanggan", singular: "faktur pelanggan", description: "Faktur yang tercatat, jatuh tempo, dan status pembayaran.", prefix: "INV", fields: [party, date, branch, amount, { ...reference, optional: true }, { key: "due", label: "Jatuh tempo", type: "date", optional: true }, note], columns: ["party", "date", "due", "amount"], statuses: ["Draft", "Diproses", "Jatuh tempo", "Selesai"] },
  { path: "keuangan/tagihan-pemasok", title: "Tagihan pemasok", singular: "tagihan pemasok", description: "Tagihan vendor dengan referensi PO dan penerimaan barang.", prefix: "VB", fields: [vendor, reference, { key: "receipt", label: "Nomor penerimaan", optional: true }, date, branch, amount, note], columns: ["party", "reference", "receipt", "amount"], statuses: ["Draft", "Menunggu", "Selesai"], fixture: [["VB-2612-001", "PT Nusantara Kemasan", "PO-2612-033", "GR-2612-001", "2026-12-15", "Surabaya", "3500000", "", "Menunggu"]] },
  { path: "keuangan/pembayaran", title: "Pembayaran", singular: "pembayaran", description: "Penerimaan pelanggan dan pembayaran ke pemasok.", prefix: "PAY", fields: [{ ...party, label: "Pelanggan / pemasok" }, reference, date, branch, amount, { key: "method", label: "Metode", type: "select", options: ["Transfer bank", "Tunai"] }, note], columns: ["party", "reference", "date", "amount"], statuses: ["Draft", "Dicatat"], fixture: [["PAY-2612-001", "Toko Sembako Kita", "INV-2612-064", "2026-12-12", "Surabaya", "6800000", "Transfer bank", "", "Dicatat"]] },
  { path: "keuangan/rekonsiliasi", title: "Rekonsiliasi bank", singular: "rekonsiliasi", description: "Cocokkan mutasi bank dengan pembayaran yang tercatat.", prefix: "REC", fields: [{ key: "bank", label: "Rekening bank" }, reference, date, branch, amount, note], columns: ["bank", "reference", "date", "amount"], statuses: ["Draft", "Belum cocok", "Cocok"], fixture: [["REC-2612-001", "BCA Operasional", "PAY-2612-001", "2026-12-12", "Surabaya", "6800000", "Mutasi masuk sesuai pembayaran.", "Cocok"]] },
  { path: "keuangan/jurnal", title: "Jurnal umum", singular: "jurnal", description: "Telusuri pencatatan debit dan kredit ke dokumen sumbernya.", prefix: "JRN", fields: [{ key: "debit", label: "Akun debit" }, { key: "credit", label: "Akun kredit" }, reference, date, branch, amount, note], columns: ["debit", "credit", "reference", "amount"], statuses: ["Draft", "Diposting"], fixture: [["JRN-2612-001", "Bank", "Piutang usaha", "PAY-2612-001", "2026-12-12", "Surabaya", "6800000", "Pelunasan dari pelanggan.", "Diposting"]] },
  { path: "kontak", title: "Pelanggan dan pemasok", singular: "kontak", description: "Data mitra, jenis kontak, dan syarat pembayaran.", prefix: "KTK", fields: [{ key: "name", label: "Nama perusahaan" }, { key: "category", label: "Jenis kontak", type: "select", options: ["Pelanggan", "Pemasok"] }, branch, { key: "terms", label: "Syarat pembayaran" }, { key: "email", label: "Email", optional: true }, note], columns: ["name", "category", "branch", "terms"] },
  { path: "pengaturan/cabang", title: "Cabang", singular: "cabang", description: "Lokasi operasional dan kontak setiap cabang.", prefix: "CBG", fields: [{ key: "name", label: "Nama cabang" }, { key: "city", label: "Kota" }, { key: "address", label: "Alamat" }, { key: "manager", label: "Penanggung jawab" }, note], columns: ["name", "city", "address", "manager"], fixture: [["CBG-001", "Kantor Jakarta", "Jakarta", "Jl. Raya Cakung 18", "Rivael Aditya", ""], ["CBG-002", "Kantor Surabaya", "Surabaya", "Jl. Margomulyo 12", "Laras Putri", ""]] },
  { path: "pengaturan/pengguna", title: "Pengguna dan peran", singular: "pengguna", description: "Daftar anggota ruang kerja dan peran mereka.", prefix: "USR", fields: [{ key: "name", label: "Nama pengguna" }, { key: "role", label: "Peran", type: "select", options: ["Admin", "Penjualan", "Pembelian", "Gudang", "Keuangan"] }, branch, { key: "email", label: "Email" }, note], columns: ["name", "role", "branch", "email"], fixture: [["USR-001", "Rivael Aditya", "Admin", "Jakarta", "rivael@example.com", ""], ["USR-002", "Laras Putri", "Gudang", "Surabaya", "laras@example.com", ""]] },
] satisfies Module[]

export const modules: Record<string, Module> = Object.fromEntries(documents.map((definition) => [definition.path, definition]))
export const documentPaths = { Penjualan: "penjualan", Pembelian: "pembelian", Pengiriman: "pengiriman", Tagihan: "keuangan" } as const

export const reports = {
  penjualan: { title: "Laporan penjualan", description: "Pesanan pelanggan dan total nilai per periode.", source: "penjualan" },
  pembelian: { title: "Laporan pembelian", description: "Pesanan pemasok dan total pembelian yang tercatat.", source: "pembelian" },
  persediaan: { title: "Laporan persediaan", description: "Stok tersedia dan produk di bawah batas minimum.", source: "persediaan" },
  piutang: { title: "Laporan piutang", description: "Faktur pelanggan yang masih perlu dibayar.", source: "keuangan" },
} as const

export function getReport(key: string) {
  return Object.hasOwn(reports, key) ? reports[key as keyof typeof reports] : undefined
}

export const subnav: Partial<Record<Section, string[]>> = {
  penjualan: ["penjualan", "penjualan/penawaran", "penjualan/retur"],
  pembelian: ["pembelian", "pembelian/permintaan", "pembelian/penerimaan", "pembelian/retur"],
  persediaan: ["persediaan", "persediaan/mutasi", "persediaan/opname", "persediaan/gudang"],
  keuangan: ["keuangan", "keuangan/tagihan-pemasok", "keuangan/pembayaran", "keuangan/rekonsiliasi", "keuangan/jurnal"],
  pengaturan: ["pengaturan", "pengaturan/profil", "pengaturan/cabang", "pengaturan/pengguna"],
}

function fixturesFor(module: Module): Entry[] {
  return (module.fixture ?? []).map(([id, ...values]) => ({
    id, values: Object.fromEntries([...module.fields.map((field, index) => [field.key, values[index] ?? ""]), ["status", values[module.fields.length] ?? ""]]),
    history: ["Dokumen ditambahkan ke data contoh."],
  }))
}

export const initialEntries: Record<string, Entry[]> = Object.fromEntries(documents.map(({ path }) => [path, fixturesFor(modules[path])]))

for (const { id, kind, party, date, branch, amount, status } of transactions) {
  const reference = kind === "Tagihan" ? ({ "INV-2612-079": "SO-2612-076", "INV-2612-064": "SO-2612-068", "INV-2612-062": "SO-2612-081" }[id] ?? "") : kind === "Pengiriman" ? ({ "SJ-2612-061": "SO-2612-068", "SJ-2612-054": "SO-2612-084" }[id] ?? "") : ""
  initialEntries[documentPaths[kind]].push({
    id,
    values: { party, date, branch, amount: String(amount), status, reference, due: status === "Jatuh tempo" ? date : "", note: "", time: "12:00" },
    history: [`Status saat ini: ${status}.`, "Dokumen ditambahkan ke data contoh."],
    lines: supportsLines(documentPaths[kind]) ? [{ sku: branch === "Jakarta" ? "BRG-001" : "BRG-043", quantity: 20, price: amount / 20 }] : undefined,
  })
}

const sampleVolumes = { penjualan: [22, 35, 29, 39, 33, 49, 41.6], pembelian: [13, 21, 17, 26, 21, 32, 25] }
for (const path of ["penjualan", "pembelian"] as const) {
  for (let days = 0; days < 28; days += 1) {
    const reportDate = dateFromEnd(days)
    const volume = sampleVolumes[path][6 - (days % 7)] * (days < 7 ? 1 : path === "penjualan" ? 0.89 : 1.03)
    for (const [index, city] of ["Jakarta", "Surabaya"].entries()) {
      const target = Math.round(volume * (index ? 36000 : 64000)) * 10
      const existing = initialEntries[path].filter((item) => item.values.date === reportDate && item.values.branch === city)
        .reduce((sum, item) => sum + Number(item.values.amount), 0)
      const value = target - existing
      if (value <= 0) continue
      const serial = 42 - days - index * 28 + 28
      const period = reportDate.slice(2, 7).replace("-", "")
      const id = `${modules[path].prefix}-${period}-${String(serial + (path === "pembelian" ? 42 : 110)).padStart(3, "0")}`
      const sampleParty = path === "penjualan" ? (index ? "Toko Sembako Kita" : "PT Ritel Sejahtera") : (index ? "PT Nusantara Kemasan" : "CV Sumber Makmur")
      initialEntries[path].push({
        id, values: { party: sampleParty, date: reportDate, branch: city, amount: String(value), status: "Selesai", time: "08:00" },
        lines: [{ sku: index ? "BRG-043" : "BRG-001", quantity: 10, price: value / 10 }],
        history: ["Dokumen ditambahkan ke data contoh."],
      })
    }
  }
}

initialEntries.persediaan = stock.map(([id, name, category, branch, available, minimum]) => ({
  id, values: { name, category, branch, available: String(available), minimum: String(minimum), note: "" }, history: [],
}))
initialEntries.kontak = contacts.map(([id, name, category, branch, terms]) => ({
  id, values: { name, category, branch, terms, email: "", note: "" }, history: [],
}))

export function findDocument(entries: Record<string, Entry[]>, id: string) {
  for (const [path, rows] of Object.entries(entries)) {
    const entry = rows.find((row) => row.id.toLowerCase() === id.toLowerCase())
    if (entry) return { path, entry }
  }
}

export function identifier(path: string, rows: Entry[]) {
  const prefix = modules[path].prefix
  const index = Math.max(0, ...rows.map(({ id }) => Number(id.split("-").at(-1)) || 0)) + 1
  const isDocument = Boolean(modules[path].statuses)
  return `${prefix}-${isDocument ? `${referenceDate.slice(2, 4)}${referenceDate.slice(5, 7)}-` : ""}${String(index).padStart(3, "0")}`
}
