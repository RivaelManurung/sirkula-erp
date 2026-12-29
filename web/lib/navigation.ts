import { isSalesRole, type SessionUser } from "./api";
import { hasScreenPermission } from "./rbac";
import {
  ArrowLeftRight, BookOpen, Boxes, Building2, CalendarRange, ClipboardCheck,
  ClipboardList, FileSpreadsheet, FileStack, FolderTree, GitBranch, Hash, House,
  Landmark, Layers, MapPin, Package, Percent, ReceiptText, Ruler, Scale,
  ScrollText, Settings2, ShieldCheck, ShoppingBag, SlidersHorizontal, Tag, Tags, Upload,
  UserCheck, Users, Wallet, Warehouse, Truck, Store, Clock, FileText, Archive, Table2, KeyRound, Webhook, SquareKanban, UserPlus, CalendarCheck, Contact, Target, TrendingUp, Handshake, Banknote, HandCoins, DoorOpen, Factory, type LucideIcon,
} from "lucide-react";

export type Screen = {
  path: string;
  title: string;
  description: string;
  feature: string;
  icon: LucideIcon;
  permissions?: string[];
  restrictSalesRole?: boolean;
  hidden?: boolean;
};

export function canAccessScreen(user: SessionUser, screen: Screen) {
  return !(screen.restrictSalesRole && isSalesRole(user)) && (!screen.permissions || hasScreenPermission(user, screen.permissions));
}

export const home: Screen = {
  path: "/", title: "Beranda", description: "Ruang kerja Sirkula ERP",
  feature: "F0", icon: House,
};

export const documents: Screen = {
  path: "/documents", title: "Dokumen", description: "Kelola draft dan pantau status dokumen.",
  feature: "ADM-07", icon: FileStack, permissions: ["documents:view"],
  // Dokumen uji dari fondasi alur dokumen: rutenya tetap ada untuk tautan lama, tetapi tidak tampil di menu.
  hidden: true,
};

export const assignmentsScreen: Screen = {
  path: "/assignments", title: "Tugas Saya", description: "Daftar penugasan dokumen dengan tenggat.",
  feature: "ADM-28", icon: ClipboardCheck,
};

export const relatedEntriesScreen: Screen = {
  path: "/related-entries", title: "Cari Entri Terkait", description: "Lacak nomor dokumen atau lot ke jurnal dan mutasi stok.",
  feature: "RPT-05", icon: ScrollText,
};

export const inventoryScreens: Screen[] = [
  { path: "/inventory/items", title: "Barang & Jasa", description: "Master barang, jasa, satuan, pelacakan batch/seri, dan barcode.", feature: "MD-03–05", icon: Package, permissions: ["items:view"] },
  { path: "/inventory/stock", title: "Saldo Stok", description: "Pantau stok tersedia per barang dan gudang.", feature: "INV-01", icon: Boxes, permissions: ["inventory:view"] },
  { path: "/inventory/batches-serials", title: "Batch & Seri", description: "Pantau batch, kedaluwarsa, nomor seri, dan status mutu.", feature: "INV-10–11, 20", icon: Layers, permissions: ["inventory:view"] },
  { path: "/inventory/opening-stock", title: "Saldo Awal Stok", description: "Muat saldo awal stok per gudang dan batch/seri.", feature: "INV-03", icon: FileSpreadsheet, permissions: ["inventory:view"] },
  { path: "/inventory/adjustments", title: "Penyesuaian Stok", description: "Penyesuaian kuantitas dan nilai stok dengan alasan wajib.", feature: "INV-04, 21", icon: SlidersHorizontal, permissions: ["inventory:view"] },
  { path: "/inventory/transfers", title: "Transfer Stok", description: "Transfer dua langkah lewat gudang transit dan penyelesaian selisih.", feature: "INV-05, 22", icon: ArrowLeftRight, permissions: ["inventory:view"] },
  { path: "/inventory/stock-counts", title: "Stok Opname", description: "Hitung fisik per batch/seri dengan titik potong waktu hitung.", feature: "INV-06", icon: ClipboardCheck, permissions: ["inventory:view"] },
  { path: "/inventory/warehouses", title: "Gudang", description: "Kelola gudang biasa, transit, dan karantina per cabang.", feature: "MD-02", icon: Warehouse, permissions: ["inventory:view", "branches:view"] },
  { path: "/inventory/stock-card", title: "Kartu Stok", description: "Riwayat mutasi stok per barang dan gudang.", feature: "INV-07", icon: ScrollText, permissions: ["inventory:view"] },
  { path: "/inventory/stock-reports", title: "Laporan Stok & Nilai", description: "Laporan saldo dan valuasi stok per tanggal.", feature: "RPT-04", icon: Scale, permissions: ["inventory:view"] },
  { path: "/inventory/units", title: "Satuan", description: "Master satuan ukur (UOM).", feature: "MD-04", icon: Ruler, permissions: ["items:view"] },
  { path: "/inventory/categories", title: "Kategori Barang", description: "Pengelompokan barang dan jasa.", feature: "MD-03", icon: Tags, permissions: ["items:view"] },
  { path: "/inventory/min-stock", title: "Stok Minimum", description: "Daftar barang di bawah batas stok minimum.", feature: "INV-08", icon: Boxes, permissions: ["inventory:view"] },
  { path: "/inventory/restock", title: "Saran Restock", description: "Saran pembelian ulang dari min/max, lead time, dan proyeksi stok.", feature: "INV-09", icon: ClipboardList, permissions: ["inventory:view", "purchase_orders:view"] },
  { path: "/inventory/variants", title: "Varian Barang", description: "Kelola varian ukuran atau warna dari satu barang induk.", feature: "MD-12", icon: Layers, permissions: ["items:view"] },
  { path: "/inventory/bundles", title: "Paket Jual (Bundle)", description: "Paket tanpa stok yang mengeluarkan komponennya saat terjual.", feature: "MD-17", icon: Package, permissions: ["items:view"] },
  { path: "/inventory/substitutes", title: "Barang Pengganti", description: "Relasi alternatif barang satu atau dua arah.", feature: "MD-18", icon: ArrowLeftRight, permissions: ["items:view"] },
  { path: "/inventory/partner-codes", title: "Kode Barang Pihak Lain", description: "Kode barang versi pelanggan dan pemasok untuk cetak dokumen.", feature: "MD-19", icon: Tag, permissions: ["items:view", "contacts:view"] },
  { path: "/inventory/repacks", title: "Rakit & Pecah (Repack)", description: "Ubah bahan menjadi paket tanpa work order.", feature: "MFG-07", icon: SlidersHorizontal, permissions: ["inventory:view"] },
  { path: "/inventory/atp", title: "Cek ketersediaan kirim", description: "Tanggal janji kirim dari stok dan rencana penerimaan PO.", feature: "SAL-16", icon: CalendarRange, permissions: ["inventory:view", "sales_orders:view"] },
  { path: "/inventory/pick-lists", title: "Picking & Packing", description: "Daftar ambil, kemasan koli, dan cetak label kemasan.", feature: "SAL-17", icon: ClipboardCheck, permissions: ["inventory:view", "delivery_notes:view"] },
  { path: "/inventory/shipments", title: "Pengiriman & Ekspedisi", description: "Sopir, kendaraan, resi, pelacakan, dan bukti terima.", feature: "SAL-18", icon: Package, permissions: ["delivery_notes:view"] },
  { path: "/inventory/mobile", title: "Gudang Mobile", description: "Scan cepat barcode/batch/seri untuk terima, ambil, transfer, dan opname.", feature: "INV-13", icon: Boxes, permissions: ["inventory:view"] },
  { path: "/inventory/labels", title: "Label Barcode", description: "Cetak label barcode barang dan lokasi rak.", feature: "INV-14", icon: Hash, permissions: ["inventory:view", "items:view"] },
  { path: "/inventory/bins", title: "Lokasi Bin/Rak", description: "Putaway dan saran lokasi ambil.", feature: "INV-12", icon: MapPin, permissions: ["inventory:view"] },
];

export const salesScreens: Screen[] = [
  { path: "/sales/quotations", title: "Penawaran", description: "Penawaran harga pelanggan, revisi, dan konversi ke pesanan.", feature: "SAL-01", icon: FileStack, permissions: ["sales_orders:view"] },
  { path: "/sales/orders", title: "Pesanan Penjualan", description: "Pesanan penjualan, reservasi stok, limit kredit, dan proforma.", feature: "SAL-02, 05, 10, 22", icon: ShoppingBag, permissions: ["sales_orders:view"] },
  { path: "/sales/deliveries", title: "Surat Jalan", description: "Pengiriman parsial dengan prioritas kedaluwarsa terdekat, pilihan seri, dan sisa umur minimum.", feature: "SAL-06, INV-26", icon: Package, permissions: ["delivery_notes:view"] },
  { path: "/sales/invoices", title: "Faktur Penjualan", description: "Faktur dari surat jalan atau pesanan, serta jual langsung.", feature: "SAL-07, 24", icon: ReceiptText, permissions: ["invoices_payments:view"] },
  { path: "/sales/receipts", title: "Pembayaran Pelanggan", description: "Terima pembayaran, uang muka pelanggan, PPh, dan alokasi.", feature: "SAL-08, FIN-06, TAX-04", icon: Wallet, permissions: ["invoices_payments:view"] },
  { path: "/sales/returns", title: "Retur Penjualan", description: "Retur barang dari surat jalan atau faktur ke gudang karantina.", feature: "SAL-09", icon: ArrowLeftRight, permissions: ["delivery_notes:view"] },
  { path: "/sales/credit-notes", title: "Nota Kredit & Debit", description: "Nota kredit retur atau koreksi harga jual tanpa gerak stok.", feature: "SAL-09, 25", icon: FileStack, permissions: ["invoices_payments:view"] },
  { path: "/sales/offsets", title: "Kompensasi & Selisih", description: "Kompensasi piutang-utang pihak sama dan hapus selisih kecil.", feature: "FIN-24", icon: Scale, permissions: ["invoices_payments:view"] },
  { path: "/sales/price-lists", title: "Daftar Harga", description: "Daftar harga per pelanggan atau grup bertanggal efektif.", feature: "SAL-03", icon: Tag, permissions: ["price_lists:view"] },
  { path: "/sales/withholding-slips", title: "Bukti Potong PPh Masuk", description: "Catatan bukti potong PPh dari pelanggan sebagai kredit pajak.", feature: "TAX-04", icon: Percent, permissions: ["tax:view", "invoices_payments:view"] },
  { path: "/sales/reservations", title: "Reservasi Stok", description: "Pantau reservasi stok aktif per pesanan dan gudang.", feature: "SAL-05", icon: Boxes, permissions: ["inventory:view", "sales_orders:view"] },
  { path: "/sales/batch-trace", title: "Telusur & Recall Batch", description: "Lacak batch/seri dari pemasok ke pelanggan dan tahan recall.", feature: "INV-24", icon: Layers, permissions: ["inventory:view"] },
  { path: "/sales/disposals", title: "Pemusnahan Stok", description: "Pemusnahan barang kedaluwarsa atau rusak dengan alasan wajib.", feature: "INV-25", icon: SlidersHorizontal, permissions: ["inventory:view"] },
  { path: "/sales/ar-aging", title: "Umur Piutang", description: "Umur piutang usaha per pelanggan.", feature: "FIN-08", icon: Scale, permissions: ["financial_reports:view", "invoices_payments:view"] },
  { path: "/sales/customer-statement", title: "Rekening Pelanggan", description: "Kartu piutang dan rekening koran pelanggan.", feature: "RPT-10", icon: ScrollText, permissions: ["financial_reports:view", "invoices_payments:view"] },
  { path: "/sales/reports", title: "Laporan Penjualan", description: "Laporan penjualan dan margin per barang, pelanggan, sales, atau cabang.", feature: "RPT-02", icon: FileSpreadsheet, permissions: ["financial_reports:view", "sales_orders:view"] },
  { path: "/sales/delivered-not-invoiced", title: "Dikirim Belum Difaktur", description: "Daftar surat jalan yang belum seluruhnya difaktur.", feature: "RPT-11", icon: ClipboardList, permissions: ["invoices_payments:view", "sales_orders:view"] },
  { path: "/sales/settings", title: "Pengaturan Penjualan", description: "Kontrol urutan dokumen, limit kredit, batas diskon, dan penjaga harga.", feature: "SAL-04, 23, 27", icon: Settings2, permissions: ["sales_orders:view", "admin_settings:view"] },
  { path: "/sales/promos", title: "Aturan Promo", description: "Diskon persen, diskon nominal, gratis barang, prioritas, dan penggabungan.", feature: "SAL-13", icon: Tag, permissions: ["sales_orders:view", "price_lists:view"] },
  { path: "/sales/collections", title: "Penagihan Piutang", description: "Faktur lewat jatuh tempo, pengingat bertahap, dan janji bayar.", feature: "SAL-19", icon: ReceiptText, permissions: ["invoices_payments:view", "financial_reports:view"] },
  { path: "/pos/sessions", title: "Sesi Kasir (POS)", description: "Buka/tutup sesi kasir, kas masuk/keluar, dan selisih hitung fisik.", feature: "POS-01, 07", icon: Wallet, permissions: ["pos:view"] },
  { path: "/pos/terminal", title: "Kasir (POS)", description: "Layar jual cepat, pembayaran campuran, struk termal, retur, dan void.", feature: "POS-02–06", icon: ShoppingBag, permissions: ["pos:view"] },
  { path: "/sales/drop-ships", title: "Pengiriman langsung", description: "Pemasok kirim langsung ke pelanggan tanpa mutasi stok.", feature: "SAL-15", icon: Truck, permissions: ["sales_orders:view", "purchase_orders:view"] },
  { path: "/sales/marketplace-settlements", title: "Settlement Marketplace", description: "Cocokkan dana cair, potongan, dan faktur marketplace.", feature: "SAL-20", icon: Store, permissions: ["invoices_payments:view", "sales_orders:view"] },
];

export const purchasingScreens: Screen[] = [
  { path: "/purchasing/requests", title: "Permintaan Pembelian", description: "Permintaan pembelian per cabang dan status dipesan.", feature: "PUR-01", icon: ClipboardList, permissions: ["purchase_orders:view"] },
  { path: "/purchasing/orders", title: "Pesanan Pembelian", description: "Pesanan pembelian, revisi baris, tutup sisa, dan salin draft.", feature: "PUR-02, 14, 17", icon: Package, restrictSalesRole: true, permissions: ["purchase_orders:view"] },
  { path: "/purchasing/receipts", title: "Penerimaan Barang", description: "Penerimaan barang dengan batch, kedaluwarsa, dan nomor seri.", feature: "PUR-03, INV-27", icon: ClipboardCheck, permissions: ["goods_receipts:view"] },
  { path: "/purchasing/bills", title: "Tagihan Pemasok", description: "Tagihan pemasok, cocok 3 arah, potongan PPh, dan tahan bayar.", feature: "PUR-04, 05, 08, 15", icon: ReceiptText, restrictSalesRole: true, permissions: ["invoices_payments:view"] },
  { path: "/purchasing/payments", title: "Pembayaran Pemasok", description: "Pembayaran tagihan, uang muka pemasok, dan alokasi pembayaran.", feature: "FIN-06, PUR-07", icon: Wallet, restrictSalesRole: true, permissions: ["invoices_payments:view"] },
  { path: "/purchasing/returns", title: "Retur Pembelian", description: "Retur pembelian merujuk penerimaan asal.", feature: "PUR-06", icon: ArrowLeftRight, permissions: ["invoices_payments:view"] },
  { path: "/purchasing/debit-notes", title: "Nota Koreksi Harga", description: "Koreksi harga beli tanpa pergerakan stok.", feature: "PUR-19", icon: FileStack, permissions: ["invoices_payments:view"] },
  { path: "/purchasing/transfer-requests", title: "Permintaan Transfer", description: "Permintaan transfer antar cabang dan pembuatan transfer stok.", feature: "INV-23", icon: ArrowLeftRight, permissions: ["inventory:view"] },
  { path: "/purchasing/terms-templates", title: "Template Syarat & Ketentuan", description: "Template syarat yang disalin ke dokumen pembelian.", feature: "DOC-09", icon: ScrollText, permissions: ["documents:view"] },
  { path: "/purchasing/approvals", title: "Persetujuan", description: "Inbox persetujuan: setujui atau tolak permintaan.", feature: "APR-02", icon: ShieldCheck },
  { path: "/purchasing/approval-rules", title: "Aturan Persetujuan", description: "Aturan persetujuan satu level per jenis dokumen dan nilai.", feature: "APR-01", icon: SlidersHorizontal, permissions: ["admin_settings:view"] },
  { path: "/purchasing/ap-aging", title: "Umur Utang", description: "Umur utang usaha per pemasok.", feature: "FIN-07", icon: Scale, permissions: ["financial_reports:view"] },
  { path: "/purchasing/reports", title: "Laporan Pembelian", description: "Laporan pembelian, diterima belum ditagih, dan dipesan belum diterima.", feature: "RPT-03, 11", icon: FileSpreadsheet, permissions: ["financial_reports:view"] },
  { path: "/purchasing/rfqs", title: "RFQ & Perbandingan", description: "Permintaan penawaran multi-pemasok dan perbandingan harga/lead time.", feature: "PUR-09", icon: Scale, permissions: ["purchase_orders:view"] },
  { path: "/purchasing/vendor-price-lists", title: "Daftar Harga Pemasok", description: "Harga pemasok bertanggal berlaku, lead time, dan impor CSV.", feature: "PUR-10", icon: Tag, permissions: ["purchase_orders:view", "contacts:view"] },
  { path: "/purchasing/landed-costs", title: "Biaya Perolehan Tambahan", description: "Sebar ongkir dan bea ke nilai barang penerimaan.", feature: "PUR-12", icon: ReceiptText, permissions: ["inventory:view", "invoices_payments:view"] },
  { path: "/purchasing/approval-delegations", title: "Delegasi Persetujuan", description: "Tunjuk pengganti penyetuju untuk rentang tanggal tertentu.", feature: "APR-05", icon: UserCheck },
  { path: "/purchasing/bulk-approvals", title: "Persetujuan Massal", description: "Setujui atau tolak beberapa dokumen berjenis sama.", feature: "APR-06", icon: ShieldCheck },
  { path: "/purchasing/overdue-approvals", title: "Persetujuan Terlambat", description: "Pengingat dan eskalasi persetujuan yang lama menunggu.", feature: "APR-07", icon: Clock, permissions: ["admin_settings:view", "admin_settings:create", "purchase_orders:view"] },
];

export const contactScreens: Screen[] = [
  { path: "/contacts/list", title: "Kontak", description: "Master pelanggan dan pemasok.", feature: "MD-06", icon: Users, permissions: ["contacts:view"] },
  { path: "/contacts/payment-terms", title: "Termin Pembayaran", description: "Jadwal jatuh tempo dan porsi pembayaran.", feature: "MD-07", icon: CalendarRange, permissions: ["contacts:view", "accounting:view"] },
  { path: "/contacts/groups", title: "Grup Kontak", description: "Kelompok pelanggan dan pemasok.", feature: "MD-14", icon: FolderTree, permissions: ["contacts:view"] },
  { path: "/contacts/territories", title: "Wilayah", description: "Hierarki wilayah penjualan.", feature: "MD-14", icon: MapPin, permissions: ["contacts:view"] },
];

export const periods: Screen = {
  path: "/finance/periods", title: "Periode", description: "Kelola periode akuntansi dan penguncian transaksi.",
  feature: "ADM-08", icon: CalendarRange, permissions: ["accounting:view", "documents:view", "admin_settings:view"],
};

export const financeScreens: Screen[] = [
  { path: "/finance/journals", title: "Jurnal Umum", description: "Jurnal manual multi-baris dan reversal.", feature: "FIN-02, 14", icon: BookOpen, permissions: ["accounting:view"] },
  { path: "/finance/journal-templates", title: "Template Jurnal", description: "Template akun tanpa nominal untuk membuat draft jurnal.", feature: "FIN-23", icon: FileStack, permissions: ["accounting:view"] },
  { path: "/finance/opening-balances", title: "Saldo Awal Keuangan", description: "Saldo awal piutang, utang, dan uang muka per dokumen.", feature: "FIN-04", icon: Wallet, permissions: ["accounting:view"] },
  { path: "/finance/open-items", title: "Buku Pembantu", description: "Buku pembantu piutang, utang, dan uang muka.", feature: "FIN-22", icon: ReceiptText, permissions: ["accounting:view", "invoices_payments:view"] },
  { path: "/finance/accounts", title: "Bagan Akun", description: "Hierarki bagan akun (COA).", feature: "MD-08", icon: Landmark, permissions: ["accounting:view"] },
  periods,
  { path: "/finance/fiscal-years", title: "Tahun Buku", description: "Kelola rentang tahun buku.", feature: "MD-13", icon: CalendarRange, permissions: ["accounting:view", "admin_settings:view"] },
  { path: "/finance/general-ledger", title: "Buku Besar", description: "Mutasi dan saldo berjalan per akun.", feature: "RPT-09", icon: ScrollText, permissions: ["accounting:view", "financial_reports:view"] },
  { path: "/finance/trial-balance", title: "Neraca Saldo", description: "Neraca saldo per tanggal potong dan cabang.", feature: "FIN-03", icon: Scale, permissions: ["accounting:view", "financial_reports:view"] },
  { path: "/finance/dimensions", title: "Dimensi", description: "Master departemen dan proyek.", feature: "MD-11", icon: Tag, permissions: ["accounting:view"] },
  { path: "/finance/account-mappings", title: "Pemetaan Akun", description: "Akun default per transaksi, kategori, dan kontak.", feature: "MD-09", icon: FolderTree, permissions: ["accounting:view"] },
  { path: "/finance/bank-accounts", title: "Rekening Kas & Bank", description: "Rekening kas dan bank per cabang.", feature: "FIN-05", icon: Landmark, permissions: ["invoices_payments:view"] },
  { path: "/finance/cash-transfers", title: "Transfer Kas/Bank", description: "Transfer antar rekening kas dan bank.", feature: "FIN-05", icon: ArrowLeftRight, permissions: ["invoices_payments:view"] },
  { path: "/finance/cash-transactions", title: "Transaksi Kas/Bank", description: "Penerimaan dan pengeluaran kas atau bank.", feature: "FIN-05", icon: Wallet, permissions: ["invoices_payments:view"] },
  { path: "/finance/withholding-types", title: "Jenis Potongan PPh", description: "Tarif potongan PPh bertanggal berlaku.", feature: "TAX-03", icon: Percent, permissions: ["tax:view", "accounting:view", "invoices_payments:view"] },
  { path: "/finance/petty-cash", title: "Dana Kas Kecil", description: "Kelola dana tetap kas kecil per cabang.", feature: "FIN-09", icon: Wallet, permissions: ["invoices_payments:view"] },
  { path: "/finance/expense-claims", title: "Beban & Kas Kecil", description: "Beban, pengisian kembali, hitung fisik, dan reimbursement.", feature: "FIN-09", icon: ReceiptText, permissions: ["invoices_payments:view"] },
  { path: "/finance/bank-reconciliation", title: "Rekonsiliasi Bank", description: "Impor CSV anti-dobel dan pencocokan mutasi bank.", feature: "FIN-10", icon: Landmark, permissions: ["invoices_payments:view"] },
  { path: "/finance/payment-batches", title: "Batch Pembayaran", description: "Usulan batch pembayaran pemasok menjadi draft.", feature: "FIN-26", icon: FileStack, permissions: ["invoices_payments:view"] },
  { path: "/finance/balance-sheet", title: "Neraca", description: "Laporan posisi keuangan per periode dan cabang.", feature: "FIN-11", icon: Scale, permissions: ["financial_reports:view", "accounting:view"] },
  { path: "/finance/income-statement", title: "Laba Rugi", description: "Laporan laba rugi per periode dan cabang.", feature: "FIN-11", icon: FileSpreadsheet, permissions: ["financial_reports:view", "accounting:view"] },
  { path: "/finance/cash-flow", title: "Arus Kas", description: "Laporan arus kas berdasarkan kategori akun.", feature: "FIN-12", icon: ArrowLeftRight, permissions: ["financial_reports:view", "accounting:view"] },
  { path: "/finance/closing", title: "Tutup Periode & Tahun", description: "Daftar periksa tutup periode, kunci, dan jurnal penutup tahun.", feature: "FIN-13", icon: ShieldCheck, permissions: ["accounting:view"] },
  { path: "/accounting/fixed-assets", title: "Aset Tetap", description: "Register aset, kapitalisasi, penyusutan, transfer, dan pelepasan.", feature: "AST-01–06", icon: Landmark, permissions: ["accounting:view"] },
  { path: "/accounting/asset-categories", title: "Kategori Aset", description: "Akun, umur manfaat, metode, dan kelompok fiskal aset.", feature: "AST-01", icon: FolderTree, permissions: ["accounting:view"] },
  { path: "/finance/recurring-journals", title: "Jurnal Berulang", description: "Template jurnal berulang dan akrual.", feature: "FIN-15", icon: CalendarRange, permissions: ["accounting:view"] },
  { path: "/finance/deferred-schedules", title: "Pendapatan & Beban Ditangguhkan", description: "Pengakuan bertahap per periode.", feature: "FIN-27", icon: FileStack, permissions: ["accounting:view"] },
  { path: "/finance/budgets", title: "Anggaran", description: "Anggaran dan realisasi.", feature: "FIN-16", icon: Scale, permissions: ["accounting:view", "financial_reports:view"] },
  { path: "/finance/bad-debt-writeoffs", title: "Penghapusan Piutang", description: "Pengajuan, persetujuan, dan posting.", feature: "FIN-19", icon: ReceiptText, permissions: ["invoices_payments:view", "accounting:view"] },
  { path: "/finance/post-dated-cheques", title: "Giro Mundur", description: "Giro diterima, disetor, cair, ditolak.", feature: "FIN-20", icon: Wallet, permissions: ["invoices_payments:view"] },
  { path: "/finance/cash-projection", title: "Proyeksi Kas", description: "Perkiraan kas dari jatuh tempo.", feature: "FIN-21", icon: ArrowLeftRight, permissions: ["financial_reports:view", "invoices_payments:view", "accounting:view"] },
  { path: "/finance/currencies", title: "Mata Uang & Kurs", description: "Kurs, selisih kurs, dan revaluasi.", feature: "FIN-17, 18", icon: Landmark, permissions: ["accounting:view"] },
  { path: "/finance/pivot", title: "Analisis Pivot", description: "Silang dimensi penjualan, pembelian, persediaan, dan buku besar.", feature: "RPT-07", icon: Table2, permissions: ["financial_reports:view", "accounting:view", "sales_orders:view", "purchase_orders:view", "inventory:view"] },
];

export const taxScreens: Screen[] = [
  { path: "/tax/codes", title: "Kode Pajak", description: "Tarif bertanggal efektif, faktor DPP, dan kalkulator pajak.", feature: "MD-10, TAX-01", icon: Percent, permissions: ["tax:view", "accounting:view"] },
  { path: "/tax/efaktur", title: "e-Faktur & Coretax", description: "Status e-Faktur keluaran dan ekspor XML Coretax.", feature: "TAX-05, 06", icon: FileSpreadsheet, permissions: ["tax:view", "invoices_payments:view"] },
  { path: "/tax/ppn-summary", title: "Rekap PPN Masa", description: "Rekap PPN keluaran/masukan, kunci masa, dan pencocokan.", feature: "TAX-07, 13", icon: Scale, permissions: ["tax:view", "accounting:view"] },
  { path: "/tax/unification", title: "Bukti Potong Unifikasi", description: "Rekap dan ekspor CSV bukti potong PPh unifikasi.", feature: "TAX-08", icon: Percent, permissions: ["tax:view"] },
  { path: "/tax/calendar", title: "Kalender Pajak", description: "Jatuh tempo setor/lapor dan hari libur nasional.", feature: "TAX-09", icon: CalendarRange, permissions: ["tax:view", "accounting:view"] },
  { path: "/tax/stamp-duty", title: "Bea Meterai", description: "Cek ambang bea meterai dokumen dari konfigurasi.", feature: "TAX-10", icon: ReceiptText, permissions: ["tax:view", "invoices_payments:view", "sales_orders:view"] },
  { path: "/tax/umkm", title: "PPh Final UMKM", description: "Rekap omzet dan estimasi PPh final.", feature: "TAX-11", icon: Percent, permissions: ["tax:view", "accounting:view"] },
  { path: "/tax/pph22-marketplace", title: "PPh 22 Marketplace", description: "Pungutan PPh 22 dari settlement.", feature: "TAX-12", icon: Percent, permissions: ["tax:view", "accounting:view"] },
];

export const settings: Screen[] = [
  { path: "/settings/appearance", title: "Tampilan", description: "Atur tampilan perusahaan, tabel, dan Beranda.", feature: "ADM-05, 24; RPT-01", icon: SlidersHorizontal },
  { path: "/settings/company", title: "Perusahaan", description: "Kelola identitas dan informasi perpajakan perusahaan.", feature: "ADM-05", icon: Building2 },
  { path: "/settings/branches", title: "Cabang", description: "Kelola cabang perusahaan.", feature: "MD-01", icon: GitBranch, permissions: ["branches:view"] },
  { path: "/settings/users", title: "Pengguna & Peran", description: "Kelola akun, peran, dan cakupan cabang.", feature: "ADM-01–03, 20", icon: Users, permissions: ["admin_settings:view"] },
  { path: "/settings/who-can", title: "Siapa yang punya izin?", description: "Cari pengguna yang memiliki izin tertentu.", feature: "ADM-22", icon: ShieldCheck, permissions: ["admin_settings:view"] },
  { path: "/settings/effective-permissions", title: "Hak Efektif", description: "Ringkasan izin efektif pengguna per cabang.", feature: "ADM-22", icon: UserCheck },
  { path: "/settings/my-defaults", title: "Default & Sandi", description: "Cabang/gudang bawaan dan ganti kata sandi.", feature: "ADM-20, 23", icon: SlidersHorizontal },
  { path: "/settings/numbering", title: "Penomoran", description: "Atur pola nomor resmi dokumen.", feature: "ADM-06, 25", icon: Hash, permissions: ["admin_settings:view"] },
  { path: "/settings/import", title: "Impor Data", description: "Unggah, validasi, dan simpan impor CSV atau Excel.", feature: "ADM-11", icon: Upload, permissions: ["admin_settings:view"] },
  { path: "/settings/application", title: "Pengaturan Sistem", description: "Zona waktu, format, sesi, aturan sandi, dan batas unggahan.", feature: "ADM-24", icon: Settings2, permissions: ["admin_settings:view"] },
  { path: "/settings/audit", title: "Audit", description: "Telusuri aktivitas dan perubahan data.", feature: "ADM-04", icon: ClipboardList, permissions: ["audit_log:view"] },
  { path: "/settings/system", title: "Sistem", description: "Pantau layanan, pekerjaan latar belakang, dan cadangan.", feature: "ADM-09–10, 13", icon: ShieldCheck, permissions: ["admin_settings:view", "audit_log:view"] },
  { path: "/settings/staging", title: "Lingkungan Uji & Kesiapan", description: "Status lingkungan uji, cadangan, daftar periksa uji, dan panduan bersih data uji.", feature: "ADM-27", icon: ShieldCheck, permissions: ["admin_settings:view"] },
  { path: "/settings/email", title: "Email & Notifikasi", description: "Konfigurasi SMTP opsional, kotak keluar, dan kirim dokumen via email.", feature: "ADM-15, DOC-07", icon: Settings2, permissions: ["admin_settings:view", "documents:view"] },
  { path: "/settings/print-templates", title: "Template Cetak", description: "Atur kop, kolom, dan catatan cetakan dokumen.", feature: "DOC-05", icon: FileText, permissions: ["admin_settings:view", "documents:view"] },
  { path: "/settings/document-archive", title: "Arsip Dokumen", description: "Cari dan ekspor dokumen terposting atau dibatalkan.", feature: "DOC-06", icon: Archive, permissions: ["audit_log:view", "audit_log:export", "documents:view"] },
  { path: "/settings/custom-fields", title: "Isian Tambahan", description: "Tambah isian sendiri di barang, kontak, dan pesanan.", feature: "ADM-16", icon: SlidersHorizontal, permissions: ["admin_settings:view"] },
  { path: "/settings/api-tokens", title: "Token API", description: "Akses terbatas untuk aplikasi lain.", feature: "ADM-17", icon: KeyRound, permissions: ["admin_settings:view"] },
  { path: "/settings/webhooks", title: "Webhook", description: "Kirim event keluar dan pantau log pengiriman.", feature: "ADM-18", icon: Webhook, permissions: ["admin_settings:view"] },
];

export const crmScreens: Screen[] = [
  { path: "/crm/pipeline", title: "Papan Peluang", description: "Papan peluang per tahap.", feature: "CRM-02, 05", icon: SquareKanban, permissions: ["sales_orders:view"] },
  { path: "/crm/leads", title: "Calon Pelanggan", description: "Calon pelanggan, sumber, dan cek duplikat.", feature: "CRM-01, 05", icon: UserPlus, permissions: ["contacts:view"] },
  { path: "/crm/activities", title: "Aktivitas", description: "Telepon, kunjungan, tugas, dan pengingat.", feature: "CRM-03", icon: CalendarCheck, permissions: ["sales_orders:view"] },
  { path: "/crm/customers", title: "Riwayat Pelanggan", description: "Dokumen, tagihan, dan komunikasi per pelanggan.", feature: "CRM-04", icon: Contact, permissions: ["contacts:view"] },
  { path: "/crm/targets", title: "Target & Komisi", description: "Target sales dan komisi dari faktur lunas.", feature: "CRM-07", icon: Target, permissions: ["sales_orders:view"] },
  { path: "/crm/forecast", title: "Perkiraan Penjualan", description: "Nilai tertimbang peluang per tahap.", feature: "CRM-08", icon: TrendingUp, permissions: ["sales_orders:view"] },
];

const hrAccess = ["hr_payroll:create", "hr_payroll:approve", "hr_payroll:post"];

export const hrScreens: Screen[] = [
  { path: "/hr/employees", title: "Karyawan", description: "Data karyawan, departemen, mutasi.", feature: "HR-01, 02", icon: Contact, permissions: hrAccess },
  { path: "/hr/contracts", title: "Kontrak Kerja", description: "PKWT dan PKWTT.", feature: "HR-03", icon: FileText, permissions: hrAccess },
  { path: "/hr/attendance", title: "Absensi & Shift", description: "Absensi, koreksi, kunci periode.", feature: "HR-04", icon: Clock, permissions: hrAccess },
  { path: "/hr/leave", title: "Cuti & Izin", description: "Pengajuan dan saldo cuti.", feature: "HR-05", icon: CalendarCheck, permissions: hrAccess },
  { path: "/hr/overtime", title: "Lembur", description: "Perintah dan persetujuan lembur.", feature: "HR-06", icon: CalendarRange },
  { path: "/hr/settings", title: "Pengaturan SDM", description: "Hari libur dan aturan ketenagakerjaan.", feature: "HR-04–06", icon: SlidersHorizontal, permissions: hrAccess },
  { path: "/hr/payroll", title: "Payroll", description: "Hitung, setujui, posting, dan bayar gaji.", feature: "HR-08, 09, 11", icon: Banknote, permissions: ["hr_payroll:view", "hr_payroll:create", "hr_payroll:approve", "hr_payroll:post"] },
  { path: "/hr/payroll-setup", title: "Pengaturan Payroll", description: "Komponen gaji, PPh 21, BPJS, dan tarif.", feature: "HR-07, 10", icon: Settings2, permissions: hrAccess },
  { path: "/hr/loans", title: "Kasbon", description: "Pengajuan, pencairan, dan sisa kasbon.", feature: "HR-13", icon: HandCoins, permissions: [...hrAccess, "invoices_payments:create"] },
  { path: "/hr/exits", title: "Karyawan Keluar", description: "Serah terima, penyelesaian akhir, dan pesangon.", feature: "HR-15, 16", icon: DoorOpen, permissions: hrAccess },
  { path: "/hr/payslips", title: "Slip Gaji Saya", description: "Slip gaji dan bukti potong sendiri.", feature: "HR-12", icon: ReceiptText },
];

const productionView = ["production:view"];
export const productionScreens: Screen[] = [
  { path: "/production/work-orders", title: "Perintah Kerja", description: "Rilis perintah kerja, pakai bahan, dan catat hasil produksi.", feature: "MFG-02, MFG-04", icon: ClipboardList, permissions: productionView },
  { path: "/production/job-cards", title: "Kartu Kerja", description: "Catat waktu, hasil, scrap, dan kuantitas tertunda per operasi.", feature: "MFG-11", icon: Clock, permissions: productionView },
  { path: "/production/quality-inspections", title: "Inspeksi Mutu", description: "Periksa hasil produksi dan barang masuk dari pemasok.", feature: "MFG-09, INV-16", icon: ClipboardCheck, permissions: ["production:view", "goods_receipts:view", "inventory:view"] },
  { path: "/production/subcontract-orders", title: "Subkontrak", description: "Kirim bahan ke pemasok dan terima hasil beserta biaya jasa.", feature: "MFG-08", icon: Truck, permissions: productionView },
  { path: "/production/demand-forecasts", title: "Prakiraan Permintaan", description: "Simpan atau impor kebutuhan barang per periode.", feature: "INV-17", icon: TrendingUp, permissions: ["production:view", "inventory:view"] },
  { path: "/production/mrp", title: "Perencanaan Material (MRP)", description: "Hitung usulan produksi dan pembelian dari kebutuhan bersih.", feature: "MFG-06", icon: Layers, permissions: productionView },
  { path: "/production/boms", title: "Daftar Bahan (BOM)", description: "Kelola versi, bahan, scrap, dan hasil standar.", feature: "MFG-01", icon: FileStack, permissions: productionView },
  { path: "/production/work-centers", title: "Pusat Kerja", description: "Kelola pusat kerja dan tarif per jam.", feature: "MFG-03", icon: Factory, permissions: productionView },
  { path: "/production/routings", title: "Urutan Operasi", description: "Susun operasi, pusat kerja, dan jam standar.", feature: "MFG-03", icon: GitBranch, permissions: productionView },
  { path: "/production/wip", title: "Biaya Produksi & WIP", description: "Rekonsiliasi saldo barang dalam proses dengan akun WIP.", feature: "MFG-05", icon: Scale, permissions: productionView },
  { path: "/production/batch-trace", title: "Telusur Batch Produksi", description: "Telusuri batch bahan dan batch hasil lewat perintah kerja.", feature: "AC-F8-08", icon: Layers, permissions: ["production:view", "inventory:view"] },
];

export const modules = [
  { title: "Ruang kerja", icon: House, screens: [home, documents, assignmentsScreen, relatedEntriesScreen] },
  { title: "Penjualan", icon: ShoppingBag, screens: salesScreens },
  { title: "CRM", icon: Handshake, screens: crmScreens },
  { title: "Persediaan", icon: Boxes, screens: inventoryScreens },
  { title: "Produksi", icon: Factory, screens: productionScreens },
  { title: "Pembelian", icon: Package, screens: purchasingScreens },
  { title: "Kontak", icon: Users, screens: contactScreens },
  { title: "Keuangan", icon: Landmark, screens: financeScreens },
  { title: "Pajak", icon: Percent, screens: taxScreens },
  { title: "SDM", icon: UserCheck, screens: hrScreens },
  { title: "Pengaturan", icon: Settings2, screens: settings },
];

export const screens = modules.flatMap((module) => module.screens);

export const reportTitles = ["Kartu Stok", "Laporan Stok & Nilai", "Buku Pembantu", "Buku Besar", "Neraca Saldo", "Neraca", "Laba Rugi", "Arus Kas", "Umur Utang", "Laporan Pembelian", "Umur Piutang", "Rekening Pelanggan", "Laporan Penjualan", "Dikirim Belum Difaktur", "Telusur & Recall Batch", "PPh Final UMKM", "PPh 22 Marketplace", "Rekap PPN Masa", "Proyeksi Kas", "Analisis Pivot", "Arsip Dokumen", "Biaya Produksi & WIP", "Telusur Batch Produksi"];

export function relatedReports(user: SessionUser, path: string) {
  const module = modules.find((entry) => entry.screens.some((screen) => screen.path === path));
  return module?.screens.filter((screen) => screen.path !== path && !screen.hidden
    && reportTitles.includes(screen.title) && canAccessScreen(user, screen)) ?? [];
}
