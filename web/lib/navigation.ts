import {
  ArrowLeftRight, BookOpen, Boxes, Building2, CalendarRange, ClipboardCheck,
  ClipboardList, FileSpreadsheet, FileStack, FolderTree, GitBranch, Hash, House,
  Landmark, Layers, MapPin, Package, Percent, ReceiptText, Ruler, Scale,
  ScrollText, Settings2, ShieldCheck, SlidersHorizontal, Tag, Tags, Upload,
  UserCheck, Users, Wallet, Warehouse, type LucideIcon,
} from "lucide-react";

export type Screen = {
  path: string;
  title: string;
  description: string;
  feature: string;
  icon: LucideIcon;
  permissions?: string[];
};

export const home: Screen = {
  path: "/", title: "Beranda", description: "Ruang kerja Sirkula ERP",
  feature: "F0", icon: House,
};

export const documents: Screen = {
  path: "/dokumen", title: "Dokumen", description: "Kelola draft dan pantau status dokumen.",
  feature: "ADM-07", icon: FileStack, permissions: ["documents:view"],
};

export const inventoryScreens: Screen[] = [
  { path: "/persediaan/barang", title: "Barang & Jasa", description: "Master barang, jasa, satuan, pelacakan batch/seri, dan barcode.", feature: "MD-03–05", icon: Package, permissions: ["items:view"] },
  { path: "/persediaan/stok", title: "Saldo Stok", description: "Pantau stok tersedia per barang dan gudang.", feature: "INV-01", icon: Boxes, permissions: ["inventory:view"] },
  { path: "/persediaan/batch-seri", title: "Batch & Seri", description: "Pantau batch, kedaluwarsa, nomor seri, dan status mutu.", feature: "INV-10–11, 20", icon: Layers, permissions: ["inventory:view"] },
  { path: "/persediaan/saldo-awal", title: "Saldo Awal Stok", description: "Muat saldo awal stok per gudang dan batch/seri.", feature: "INV-03", icon: FileSpreadsheet, permissions: ["inventory:view"] },
  { path: "/persediaan/penyesuaian", title: "Penyesuaian Stok", description: "Penyesuaian kuantitas dan nilai stok dengan alasan wajib.", feature: "INV-04, 21", icon: SlidersHorizontal, permissions: ["inventory:view"] },
  { path: "/persediaan/transfer", title: "Transfer Stok", description: "Transfer dua langkah lewat gudang transit dan penyelesaian selisih.", feature: "INV-05, 22", icon: ArrowLeftRight, permissions: ["inventory:view"] },
  { path: "/persediaan/opname", title: "Stok Opname", description: "Hitung fisik per batch/seri dengan titik potong waktu hitung.", feature: "INV-06", icon: ClipboardCheck, permissions: ["inventory:view"] },
  { path: "/persediaan/gudang", title: "Gudang", description: "Kelola gudang biasa, transit, dan karantina per cabang.", feature: "MD-02", icon: Warehouse, permissions: ["inventory:view", "branches:view"] },
  { path: "/persediaan/kartu-stok", title: "Kartu Stok", description: "Riwayat mutasi stok per barang dan gudang.", feature: "INV-07", icon: ScrollText, permissions: ["inventory:view"] },
  { path: "/persediaan/laporan-stok", title: "Laporan Stok & Nilai", description: "Laporan saldo dan valuasi stok per tanggal.", feature: "RPT-04", icon: Scale, permissions: ["inventory:view"] },
  { path: "/persediaan/satuan", title: "Satuan", description: "Master satuan ukur (UOM).", feature: "MD-04", icon: Ruler, permissions: ["items:view"] },
  { path: "/persediaan/kategori", title: "Kategori Barang", description: "Pengelompokan barang dan jasa.", feature: "MD-03", icon: Tags, permissions: ["items:view"] },
];

export const contactScreens: Screen[] = [
  { path: "/kontak/daftar", title: "Kontak", description: "Master pelanggan dan pemasok.", feature: "MD-06", icon: Users, permissions: ["contacts:view"] },
  { path: "/kontak/termin", title: "Termin Pembayaran", description: "Jadwal jatuh tempo dan porsi pembayaran.", feature: "MD-07", icon: CalendarRange, permissions: ["contacts:view", "accounting:view"] },
  { path: "/kontak/grup", title: "Grup Kontak", description: "Kelompok pelanggan dan pemasok.", feature: "MD-14", icon: FolderTree, permissions: ["contacts:view"] },
  { path: "/kontak/wilayah", title: "Wilayah", description: "Hierarki wilayah penjualan.", feature: "MD-14", icon: MapPin, permissions: ["contacts:view"] },
];

export const periods: Screen = {
  path: "/keuangan/periode", title: "Periode", description: "Kelola periode akuntansi dan penguncian transaksi.",
  feature: "ADM-08", icon: CalendarRange, permissions: ["accounting:view", "documents:view", "admin_settings:view"],
};

export const financeScreens: Screen[] = [
  { path: "/keuangan/jurnal", title: "Jurnal Umum", description: "Jurnal manual multi-baris dan reversal.", feature: "FIN-02, 14", icon: BookOpen, permissions: ["accounting:view"] },
  { path: "/keuangan/template-jurnal", title: "Template Jurnal", description: "Template akun tanpa nominal untuk membuat draft jurnal.", feature: "FIN-23", icon: FileStack, permissions: ["accounting:view"] },
  { path: "/keuangan/saldo-awal", title: "Saldo Awal Keuangan", description: "Saldo awal piutang, utang, dan uang muka per dokumen.", feature: "FIN-04", icon: Wallet, permissions: ["accounting:view"] },
  { path: "/keuangan/open-item", title: "Open Item", description: "Buku pembantu piutang, utang, dan uang muka.", feature: "FIN-22", icon: ReceiptText, permissions: ["accounting:view", "invoices_payments:view"] },
  { path: "/keuangan/akun", title: "Bagan Akun", description: "Hierarki bagan akun (COA).", feature: "MD-08", icon: Landmark, permissions: ["accounting:view"] },
  periods,
  { path: "/keuangan/tahun-buku", title: "Tahun Buku", description: "Kelola rentang tahun buku.", feature: "MD-13", icon: CalendarRange, permissions: ["accounting:view", "admin_settings:view"] },
  { path: "/keuangan/buku-besar", title: "Buku Besar", description: "Mutasi dan saldo berjalan per akun.", feature: "RPT-09", icon: ScrollText, permissions: ["accounting:view", "financial_reports:view"] },
  { path: "/keuangan/neraca-saldo", title: "Neraca Saldo", description: "Neraca saldo per tanggal potong dan cabang.", feature: "FIN-03", icon: Scale, permissions: ["accounting:view", "financial_reports:view"] },
  { path: "/keuangan/dimensi", title: "Dimensi", description: "Master departemen dan proyek.", feature: "MD-11", icon: Tag, permissions: ["accounting:view"] },
  { path: "/keuangan/pemetaan-akun", title: "Pemetaan Akun", description: "Akun default per transaksi, kategori, dan kontak.", feature: "MD-09", icon: FolderTree, permissions: ["accounting:view"] },
];

export const taxScreens: Screen[] = [
  { path: "/pajak/kode", title: "Kode Pajak", description: "Tarif bertanggal efektif, faktor DPP, dan kalkulator pajak.", feature: "MD-10, TAX-01", icon: Percent, permissions: ["tax:view", "accounting:view"] },
];

export const settings: Screen[] = [
  { path: "/pengaturan/perusahaan", title: "Perusahaan", description: "Kelola identitas dan informasi perpajakan perusahaan.", feature: "ADM-05", icon: Building2 },
  { path: "/pengaturan/cabang", title: "Cabang", description: "Kelola cabang perusahaan.", feature: "MD-01", icon: GitBranch, permissions: ["branches:view"] },
  { path: "/pengaturan/pengguna", title: "Pengguna & Peran", description: "Kelola akun, peran, dan cakupan cabang.", feature: "ADM-01–03, 20", icon: Users, permissions: ["admin_settings:view"] },
  { path: "/pengaturan/hak-efektif", title: "Hak Efektif", description: "Ringkasan izin efektif pengguna per cabang.", feature: "ADM-22", icon: UserCheck },
  { path: "/pengaturan/default-saya", title: "Default & Sandi", description: "Cabang/gudang bawaan dan ganti kata sandi.", feature: "ADM-20, 23", icon: SlidersHorizontal },
  { path: "/pengaturan/penomoran", title: "Penomoran", description: "Atur pola nomor resmi dokumen.", feature: "ADM-06, 25", icon: Hash, permissions: ["admin_settings:view"] },
  { path: "/pengaturan/impor", title: "Impor Data", description: "Unggah, validasi, pratinjau, dan commit CSV/Excel.", feature: "ADM-11", icon: Upload, permissions: ["admin_settings:view", "items:create", "contacts:create", "accounting:create"] },
  { path: "/pengaturan/sistem-aplikasi", title: "Pengaturan Sistem", description: "Zona waktu, format, sesi, aturan sandi, dan batas unggahan.", feature: "ADM-24", icon: Settings2, permissions: ["admin_settings:view"] },
  { path: "/pengaturan/audit", title: "Audit", description: "Telusuri aktivitas dan perubahan data.", feature: "ADM-04", icon: ClipboardList, permissions: ["audit_log:view"] },
  { path: "/pengaturan/sistem", title: "Sistem", description: "Pantau layanan, pekerjaan latar belakang, dan cadangan.", feature: "ADM-09–10, 13", icon: ShieldCheck, permissions: ["admin_settings:view", "audit_log:view"] },
];

export const modules = [
  { title: "Ruang kerja", icon: House, screens: [home, documents] },
  { title: "Persediaan", icon: Boxes, screens: inventoryScreens },
  { title: "Kontak", icon: Users, screens: contactScreens },
  { title: "Keuangan", icon: Landmark, screens: financeScreens },
  { title: "Pajak", icon: Percent, screens: taxScreens },
  { title: "Pengaturan", icon: Settings2, screens: settings },
];

export const screens = modules.flatMap((module) => module.screens);
