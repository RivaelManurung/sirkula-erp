export type Section = "ringkasan" | "penjualan" | "pembelian" | "persediaan" | "pengiriman" | "keuangan" | "kontak" | "laporan" | "pengaturan"
export type Branch = "Jakarta" | "Surabaya"
export type Kind = "Penjualan" | "Pembelian" | "Pengiriman" | "Tagihan"
export type Status = "Selesai" | "Diproses" | "Menunggu" | "Jatuh tempo" | "Draft"

export interface Transaction {
  id: string
  kind: Kind
  party: string
  date: string
  amount: number
  status: Status
  branch: Branch
}

export const referenceDate = "2026-12-17"

export const sections: Record<Section, { label: string; description: string }> = {
  ringkasan: { label: "Ringkasan", description: "Pantau penjualan, pembelian, dan aktivitas gudang dalam satu tampilan." },
  penjualan: { label: "Penjualan", description: "Lacak pesanan pelanggan dari konfirmasi hingga pengiriman." },
  pembelian: { label: "Pembelian", description: "Pantau pesanan pemasok, penerimaan barang, dan persetujuan." },
  persediaan: { label: "Persediaan", description: "Lihat ketersediaan produk dan kebutuhan pengisian ulang per cabang." },
  pengiriman: { label: "Pengiriman", description: "Pantau pengiriman dan status pemenuhan pesanan pelanggan." },
  keuangan: { label: "Keuangan", description: "Pantau tagihan dan pembayaran pelanggan." },
  kontak: { label: "Kontak", description: "Temukan informasi pelanggan dan pemasok." },
  laporan: { label: "Laporan", description: "Bandingkan penjualan dan pembelian berdasarkan periode." },
  pengaturan: { label: "Pengaturan", description: "Lihat informasi ruang kerja dan cabang yang aktif." },
}

type SeedRow = [string, Kind, string, number, number, Status, Branch]
const seedRows: SeedRow[] = [
  ["SO-2612-084", "Penjualan", "PT Ritel Sejahtera", 17, 15840000, "Selesai", "Jakarta"],
  ["PO-2612-036", "Pembelian", "CV Sumber Makmur", 17, 8750000, "Menunggu", "Jakarta"],
  ["SJ-2612-061", "Pengiriman", "Toko Sembako Kita", 16, 6240000, "Diproses", "Surabaya"],
  ["INV-2612-079", "Tagihan", "PT Karya Pangan", 16, 12500000, "Jatuh tempo", "Jakarta"],
  ["SO-2612-081", "Penjualan", "UD Grosir Sentosa", 15, 4860000, "Diproses", "Jakarta"],
  ["PO-2612-033", "Pembelian", "PT Nusantara Kemasan", 14, 3500000, "Selesai", "Surabaya"],
  ["SO-2612-076", "Penjualan", "PT Karya Pangan", 13, 13920000, "Selesai", "Surabaya"],
  ["SJ-2612-054", "Pengiriman", "PT Ritel Sejahtera", 12, 7250000, "Selesai", "Jakarta"],
  ["PO-2612-030", "Pembelian", "CV Sumber Makmur", 11, 9760000, "Menunggu", "Surabaya"],
  ["INV-2612-064", "Tagihan", "Toko Sembako Kita", 9, 6800000, "Selesai", "Surabaya"],
  ["INV-2612-062", "Tagihan", "UD Grosir Sentosa", 7, 4940000, "Jatuh tempo", "Jakarta"],
  ["SO-2612-068", "Penjualan", "Toko Sembako Kita", 5, 7950000, "Diproses", "Surabaya"],
]

export const transactions: Transaction[] = seedRows.map(([id, kind, party, day, amount, status, branch]) => ({
  id, kind, party, date: `2026-12-${String(day).padStart(2, "0")}`, amount, status, branch,
}))

type StockRow = [string, string, string, Branch, number, number]
export const stock: StockRow[] = [
  ["BRG-001", "Beras Premium 5 kg", "Sembako", "Jakarta", 124, 30],
  ["BRG-014", "Minyak Goreng 2 L", "Sembako", "Jakarta", 12, 30],
  ["BRG-018", "Gula Pasir 1 kg", "Sembako", "Jakarta", 18, 25],
  ["BRG-025", "Tepung Terigu 1 kg", "Bahan baku", "Surabaya", 8, 20],
  ["BRG-032", "Kardus Kemasan M", "Kemasan", "Jakarta", 240, 60],
  ["BRG-043", "Mi Instan 40 pcs", "Makanan", "Surabaya", 56, 20],
  ["BRG-057", "Air Mineral 600 ml", "Minuman", "Surabaya", 90, 40],
]

type ContactRow = [string, string, "Pelanggan" | "Pemasok", Branch, string]
export const contacts: ContactRow[] = [
  ["KTK-001", "PT Ritel Sejahtera", "Pelanggan", "Jakarta", "30 hari"],
  ["KTK-002", "CV Sumber Makmur", "Pemasok", "Jakarta", "14 hari"],
  ["KTK-003", "Toko Sembako Kita", "Pelanggan", "Surabaya", "Tunai"],
  ["KTK-004", "PT Karya Pangan", "Pelanggan", "Jakarta", "30 hari"],
  ["KTK-005", "UD Grosir Sentosa", "Pelanggan", "Jakarta", "14 hari"],
  ["KTK-006", "PT Nusantara Kemasan", "Pemasok", "Surabaya", "30 hari"],
]

export type Period = 7 | 14
export function dateFromEnd(days: number) {
  const date = new Date(`${referenceDate}T12:00:00Z`)
  date.setUTCDate(date.getUTCDate() - days)
  return date.toISOString().slice(0, 10)
}

export const idr = new Intl.NumberFormat("id-ID")
export const rupiah = (amount: number) => `Rp ${idr.format(amount)}`
const formatDate = new Intl.DateTimeFormat("id-ID", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" })
export const dateLabel = (date: string) => formatDate.format(new Date(`${date}T00:00:00Z`))
