// Isi beranda tiap modul: panduan awal, grafik ringkasan, dan tiga angka. Semua angka dari API.
import { sumDecimals } from "./decimal";

export type Row = Record<string, unknown>;
export type Bar = { label: string; value: string };

export type Step = { title: string; description: string; href: string; action: string; endpoint: string; match?: (row: Row) => boolean; optional?: boolean; importable?: boolean };
export type Stat = { label: string; endpoint: string; href: string; count?: (rows: Row[]) => number };
export type Chart = { title: string; empty: string; endpoint: string; money: boolean; bars: (rows: Row[]) => Bar[] };
export type Workspace = { slug: string; module: string; guide: string; steps: Step[]; stats: Stat[]; chart?: Chart };

const text = (row: Row, key: string) => String(row[key] ?? "");
const month = new Intl.DateTimeFormat("id-ID", { month: "short", year: "2-digit", timeZone: "UTC" });

function group(rows: Row[], key: (row: Row) => string, value: (row: Row) => string) {
  const map = new Map<string, string[]>();
  for (const row of rows) {
    const name = key(row);
    if (name) map.set(name, [...(map.get(name) ?? []), value(row) || "0"]);
  }
  return [...map].map(([label, values]) => ({ label, value: sumDecimals(values) }));
}

function perMonth(rows: Row[]) {
  return group(rows.filter((row) => row.status !== "cancelled"), (row) => text(row, "docDate").slice(0, 7), (row) => text(row, "grandTotal"))
    .sort((a, b) => a.label.localeCompare(b.label)).slice(-6)
    .map((bar) => ({ ...bar, label: month.format(new Date(`${bar.label}-01T00:00:00Z`)) }));
}

const pending = (rows: Row[]) => rows.filter((row) => row.status === "draft" || row.status === "pending_approval").length;

export const workspaces: Workspace[] = [
  {
    slug: "sales", module: "Penjualan", guide: "Jual dan tagih pelanggan",
    steps: [
      { title: "Daftarkan pelanggan", importable: true, description: "Pelanggan dipakai di penawaran, pesanan, dan faktur.", href: "/kontak/daftar", action: "Buka kontak", endpoint: "/parties", match: (row) => row.isCustomer === true },
      { title: "Buat pesanan penjualan", description: "Pesanan mengunci harga dan stok untuk pelanggan.", href: "/sales/orders", action: "Buka pesanan", endpoint: "/sales-orders" },
      { title: "Kirim barang", optional: true, description: "Surat jalan mengurangi stok sesuai batch.", href: "/sales/deliveries", action: "Buka surat jalan", endpoint: "/delivery-notes" },
      { title: "Terbitkan faktur", description: "Faktur mencatat piutang dan pajak keluaran.", href: "/sales/invoices", action: "Buka faktur", endpoint: "/sales-invoices" },
    ],
    stats: [
      { label: "Pesanan penjualan", endpoint: "/sales-orders", href: "/sales/orders" },
      { label: "Surat jalan", endpoint: "/delivery-notes", href: "/sales/deliveries" },
      { label: "Faktur penjualan", endpoint: "/sales-invoices", href: "/sales/invoices" },
    ],
    chart: { title: "Faktur per bulan", empty: "Nilai faktur penjualan per bulan.", endpoint: "/sales-invoices", money: true, bars: perMonth },
  },
  {
    slug: "crm", module: "CRM", guide: "Kejar peluang jadi penjualan",
    steps: [
      { title: "Catat lead", description: "Calon pelanggan beserta sumbernya.", href: "/crm/leads", action: "Buka lead", endpoint: "/crm/leads" },
      { title: "Gerakkan peluang", description: "Pindahkan peluang antar tahap sampai menang atau kalah.", href: "/crm/pipeline", action: "Buka pipeline", endpoint: "/crm/opportunities" },
    ],
    stats: [
      { label: "Lead", endpoint: "/crm/leads", href: "/crm/leads" },
      { label: "Peluang", endpoint: "/crm/opportunities", href: "/crm/pipeline" },
      { label: "Aktivitas", endpoint: "/crm/activities", href: "/crm/activities" },
    ],
  },
  {
    slug: "production", module: "Produksi", guide: "Rencanakan dan catat produksi",
    steps: [
      { title: "Susun daftar bahan", description: "Tetapkan bahan, kuantitas hasil, scrap, dan operasi.", href: "/production/boms", action: "Buka BOM", endpoint: "/mfg/boms" },
      { title: "Rilis perintah kerja", description: "Tentukan BOM dan kuantitas yang akan diproduksi.", href: "/production/work-orders", action: "Buka perintah kerja", endpoint: "/mfg/work-orders", match: (row) => row.status !== "draft" && row.status !== "cancelled" },
      { title: "Periksa mutu hasil", description: "Catat hasil pemeriksaan untuk batch yang ditahan.", href: "/production/quality-inspections", action: "Buka inspeksi mutu", endpoint: "/mfg/quality-inspections", optional: true },
    ],
    stats: [
      { label: "Perintah kerja terbuka", endpoint: "/mfg/work-orders", href: "/production/work-orders", count: (rows) => rows.filter((row) => row.status !== "closed" && row.status !== "cancelled").length },
      { label: "Inspeksi menunggu", endpoint: "/mfg/quality-inspections", href: "/production/quality-inspections", count: pending },
      { label: "Usulan MRP terbuka", endpoint: "/mfg/mrp/proposals", href: "/production/mrp", count: (rows) => rows.filter((row) => row.status === "open").length },
    ],
  },
  {
    slug: "inventory", module: "Persediaan", guide: "Kelola barang dan stok",
    steps: [
      { title: "Tambah barang", importable: true, description: "Tentukan satuan dan pelacakan batch atau nomor seri.", href: "/persediaan/barang", action: "Buka barang", endpoint: "/items" },
      { title: "Muat saldo awal", importable: true, description: "Stok yang sudah ada dimasukkan sekali di awal.", href: "/persediaan/saldo-awal", action: "Buka saldo awal", endpoint: "/stock-openings" },
      { title: "Pindahkan stok", optional: true, description: "Transfer antar gudang berjalan dua langkah.", href: "/persediaan/transfer", action: "Buka transfer", endpoint: "/stock-transfers" },
    ],
    stats: [
      { label: "Barang", endpoint: "/items", href: "/persediaan/barang" },
      { label: "Batch", endpoint: "/inventory/batches", href: "/persediaan/batch-seri" },
      { label: "Transfer dalam perjalanan", endpoint: "/stock-transfers", href: "/persediaan/transfer", count: (rows) => rows.filter((row) => row.status === "dispatched" || row.status === "partially_received").length },
    ],
    chart: {
      title: "Nilai stok per gudang", empty: "Nilai persediaan di tiap gudang.", endpoint: "/reports/stock-valuation", money: true,
      bars: (rows) => group(rows, (row) => text(row, "warehouseName") || text(row, "warehouseCode"), (row) => text(row, "value")),
    },
  },
  {
    slug: "purchasing", module: "Pembelian", guide: "Beli dan bayar pemasok",
    steps: [
      { title: "Daftarkan pemasok", importable: true, description: "Pemasok dipakai di pesanan dan tagihan.", href: "/kontak/daftar", action: "Buka kontak", endpoint: "/parties", match: (row) => row.isSupplier === true },
      { title: "Buat pesanan pembelian", description: "Pesanan jadi acuan penerimaan dan tagihan.", href: "/pembelian/pesanan", action: "Buka pesanan", endpoint: "/purchase-orders" },
      { title: "Terima barang", description: "Catat batch, kedaluwarsa, dan nomor seri saat barang datang.", href: "/pembelian/penerimaan", action: "Buka penerimaan", endpoint: "/goods-receipts" },
      { title: "Catat tagihan pemasok", description: "Tagihan dicocokkan dengan pesanan dan penerimaan.", href: "/pembelian/tagihan", action: "Buka tagihan", endpoint: "/vendor-bills" },
    ],
    stats: [
      { label: "Pesanan pembelian", endpoint: "/purchase-orders", href: "/pembelian/pesanan" },
      { label: "Pesanan belum selesai diposting", endpoint: "/purchase-orders", href: "/pembelian/pesanan", count: pending },
      { label: "Menunggu persetujuan", endpoint: "/approvals?status=menunggu", href: "/pembelian/persetujuan" },
    ],
    chart: { title: "Pembelian per bulan", empty: "Nilai pesanan pembelian per bulan.", endpoint: "/purchase-orders", money: true, bars: perMonth },
  },
  {
    slug: "contacts", module: "Kontak", guide: "Kelola pelanggan dan pemasok",
    steps: [
      { title: "Tambah kontak", importable: true, description: "Satu kontak bisa jadi pelanggan sekaligus pemasok.", href: "/kontak/daftar", action: "Buka kontak", endpoint: "/parties" },
    ],
    stats: [
      { label: "Semua kontak", endpoint: "/parties", href: "/kontak/daftar" },
      { label: "Pelanggan", endpoint: "/parties", href: "/kontak/daftar", count: (rows) => rows.filter((row) => row.isCustomer).length },
      { label: "Pemasok", endpoint: "/parties", href: "/kontak/daftar", count: (rows) => rows.filter((row) => row.isSupplier).length },
    ],
  },
  {
    slug: "finance", module: "Keuangan", guide: "Catat kas, bank, dan jurnal",
    steps: [
      { title: "Periksa bagan akun", description: "Akun bawaan belum diverifikasi akuntan.", href: "/keuangan/akun", action: "Buka bagan akun", endpoint: "/accounts" },
      { title: "Catat transaksi kas atau bank", optional: true, description: "Penerimaan dan pengeluaran di luar tagihan.", href: "/keuangan/transaksi-kas", action: "Buka transaksi", endpoint: "/cash-transactions" },
    ],
    stats: [
      { label: "Rekening kas dan bank", endpoint: "/bank-accounts", href: "/keuangan/rekening" },
      { label: "Akun", endpoint: "/accounts", href: "/keuangan/akun" },
      { label: "Item terbuka", endpoint: "/open-items", href: "/keuangan/open-item" },
    ],
    chart: {
      title: "Saldo kas dan bank", empty: "Saldo akun kas dan bank saat ini.", endpoint: "/reports/trial-balance", money: true,
      bars: (rows) => rows.filter((row) => row.accountType === "cash" || row.accountType === "bank")
        .map((row) => ({ label: text(row, "accountName"), value: sumDecimals([text(row, "debit") || "0", `-${text(row, "credit") || "0"}`]) })),
    },
  },
  {
    slug: "tax", module: "Pajak", guide: "Siapkan tarif pajak",
    steps: [{ title: "Periksa kode pajak", description: "Tarif bawaan belum diverifikasi.", href: "/pajak/kode", action: "Buka kode pajak", endpoint: "/tax-codes" }],
    stats: [{ label: "Kode pajak", endpoint: "/tax-codes", href: "/pajak/kode" }],
  },
  {
    slug: "settings", module: "Pengaturan", guide: "Siapkan perusahaan",
    steps: [
      { title: "Lengkapi cabang", description: "Setiap dokumen tercatat pada satu cabang.", href: "/pengaturan/cabang", action: "Buka cabang", endpoint: "/branches" },
      { title: "Tambah pengguna", description: "Beri peran sesuai tugas masing-masing.", href: "/pengaturan/pengguna", action: "Buka pengguna", endpoint: "/users" },
    ],
    stats: [
      { label: "Cabang", endpoint: "/branches", href: "/pengaturan/cabang" },
      { label: "Pengguna", endpoint: "/users", href: "/pengaturan/pengguna" },
      { label: "Peran", endpoint: "/roles", href: "/pengaturan/pengguna" },
    ],
  },
];

export const workspaceOf = (module: string) => workspaces.find((workspace) => workspace.module === module);
export const workspacePath = (module: string) => {
  const found = workspaceOf(module);
  return found ? `/workspace/${found.slug}` : "/";
};
