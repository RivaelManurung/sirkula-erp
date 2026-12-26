export const PERMISSION_ACTIONS = ["view", "create", "post", "approve", "cancel", "export"] as const
export type PermissionAction = (typeof PERMISSION_ACTIONS)[number]

export const ACTION_SHORT_MAP: Record<string, PermissionAction> = {
  L: "view",
  B: "create",
  P: "post",
  S: "approve",
  C: "cancel",
  E: "export",
}

export const RESOURCES = [
  { key: "items", label: "Master barang" },
  { key: "contacts", label: "Kontak" },
  { key: "pricing", label: "Harga jual & diskon" },
  { key: "sales_orders", label: "Penawaran & pesanan jual" },
  { key: "deliveries", label: "Surat jalan & retur jual" },
  { key: "purchase_orders", label: "Permintaan & PO" },
  { key: "goods_receipts", label: "Penerimaan & retur beli" },
  { key: "inventory", label: "Stok, transfer, opname" },
  { key: "invoices_payments", label: "Faktur, tagihan, pembayaran" },
  { key: "pos", label: "POS" },
  { key: "accounting", label: "Jurnal, COA, periode" },
  { key: "tax", label: "Pajak" },
  { key: "costing", label: "Harga pokok & margin" },
  { key: "hr_payroll", label: "Karyawan & payroll" },
  { key: "production", label: "Produksi" },
  { key: "financial_reports", label: "Laporan keuangan" },
  { key: "admin_settings", label: "Pengguna & pengaturan" },
  { key: "audit_log", label: "Audit log" },
  { key: "documents", label: "Dokumen fondasi (F0)" },
  { key: "branches", label: "Cabang" },
] as const

export type ResourceKey = (typeof RESOURCES)[number]["key"]

export interface DefaultRoleDef {
  code: string
  name: string
  description: string
  permissions: Partial<Record<ResourceKey, string>>
}

// Matrix from PRD section 2
export const DEFAULT_ROLES: DefaultRoleDef[] = [
  {
    code: "admin_sistem",
    name: "Admin Sistem",
    description: "Pengguna, peran, pengaturan, backup. Tidak otomatis boleh posting transaksi.",
    permissions: {
      items: "LBE",
      contacts: "LBE",
      pricing: "L",
      sales_orders: "L",
      deliveries: "L",
      purchase_orders: "L",
      goods_receipts: "L",
      inventory: "L",
      pos: "L",
      production: "L",
      admin_settings: "LBPC",
      audit_log: "L",
      branches: "LBPC",
      documents: "LB",
    },
  },
  {
    code: "pemilik",
    name: "Pemilik/Direktur",
    description: "Lihat semua, menyetujui nilai besar.",
    permissions: {
      items: "LE",
      contacts: "LE",
      pricing: "LS",
      sales_orders: "LSE",
      deliveries: "L",
      purchase_orders: "LSE",
      goods_receipts: "L",
      inventory: "LSE",
      invoices_payments: "LSE",
      pos: "L",
      accounting: "LE",
      tax: "LE",
      costing: "LE",
      hr_payroll: "LS",
      production: "LE",
      financial_reports: "LE",
      admin_settings: "L",
      audit_log: "L",
      branches: "L",
      documents: "LBSPCE",
    },
  },
  {
    code: "manajer_penjualan",
    name: "Manajer Penjualan",
    description: "Menyetujui order, diskon, limit kredit.",
    permissions: {
      items: "L",
      contacts: "LBE",
      pricing: "LBPS",
      sales_orders: "LBPSCE",
      deliveries: "L",
      purchase_orders: "L",
      inventory: "L",
      invoices_payments: "L",
      pos: "L",
      costing: "L",
      branches: "L",
      documents: "LBPSCE",
    },
  },
  {
    code: "sales",
    name: "Sales",
    description: "Prospek, penawaran, pesanan.",
    permissions: {
      items: "L",
      contacts: "LB",
      pricing: "L",
      sales_orders: "LBPE",
      deliveries: "L",
      inventory: "L",
      invoices_payments: "L",
      branches: "L",
      documents: "LB",
    },
  },
  {
    code: "pembelian",
    name: "Pembelian",
    description: "Permintaan, RFQ, PO.",
    permissions: {
      items: "LB",
      contacts: "LB",
      sales_orders: "L",
      purchase_orders: "LBPCE",
      goods_receipts: "L",
      inventory: "L",
      invoices_payments: "L",
      costing: "L",
      production: "L",
      branches: "L",
      documents: "LB",
    },
  },
  {
    code: "gudang",
    name: "Gudang",
    description: "Terima, kirim, transfer, opname.",
    permissions: {
      items: "LB",
      contacts: "L",
      sales_orders: "L",
      deliveries: "LBPC",
      purchase_orders: "L",
      goods_receipts: "LBPC",
      inventory: "LBPE",
      production: "LB",
      branches: "L",
    },
  },
  {
    code: "kasir",
    name: "Kasir",
    description: "POS, setoran kas.",
    permissions: {
      items: "L",
      contacts: "LB",
      pricing: "L",
      inventory: "L",
      pos: "LBP",
      branches: "L",
    },
  },
  {
    code: "finance",
    name: "Finance",
    description: "Tagihan, faktur, pembayaran, rekonsiliasi.",
    permissions: {
      items: "L",
      contacts: "LBE",
      pricing: "L",
      sales_orders: "L",
      deliveries: "L",
      purchase_orders: "L",
      goods_receipts: "L",
      inventory: "L",
      invoices_payments: "LBPCE",
      pos: "LS",
      accounting: "L",
      tax: "LB",
      costing: "LE",
      hr_payroll: "L",
      production: "L",
      financial_reports: "LE",
      branches: "L",
      documents: "LBPCE",
    },
  },
  {
    code: "akuntan",
    name: "Akuntan",
    description: "COA, jurnal, pajak, tutup periode.",
    permissions: {
      items: "L",
      contacts: "L",
      pricing: "L",
      sales_orders: "L",
      deliveries: "L",
      purchase_orders: "L",
      goods_receipts: "L",
      inventory: "L",
      invoices_payments: "LBPCE",
      pos: "L",
      accounting: "LBPCE",
      tax: "LBPE",
      costing: "LE",
      hr_payroll: "L",
      production: "L",
      financial_reports: "LE",
      branches: "L",
      documents: "LBPSCE",
    },
  },
  {
    code: "hr",
    name: "HR",
    description: "Karyawan, absensi, payroll.",
    permissions: {
      hr_payroll: "LBPCE",
      branches: "L",
    },
  },
  {
    code: "produksi",
    name: "Produksi",
    description: "BoM, work order, hasil produksi.",
    permissions: {
      items: "L",
      sales_orders: "L",
      purchase_orders: "LB",
      inventory: "LB",
      costing: "L",
      production: "LBPCE",
      branches: "L",
    },
  },
  {
    code: "auditor",
    name: "Auditor",
    description: "Baca saja termasuk audit log.",
    permissions: {
      items: "L",
      contacts: "L",
      pricing: "L",
      sales_orders: "L",
      deliveries: "L",
      purchase_orders: "L",
      goods_receipts: "L",
      inventory: "L",
      invoices_payments: "L",
      pos: "L",
      accounting: "L",
      tax: "L",
      costing: "L",
      production: "L",
      financial_reports: "LE",
      admin_settings: "L",
      audit_log: "LE",
      branches: "L",
      documents: "LE",
    },
  },
]

export interface RiskyPermissionPair {
  id: string
  label: string
  left: { resource: ResourceKey; action: PermissionAction }
  right: { resource: ResourceKey; action: PermissionAction }
}

// PRD section 2: Pasangan hak yang berisiko menampilkan peringatan saat peran diberikan
export const RISKY_PERMISSION_PAIRS: RiskyPermissionPair[] = [
  {
    id: "vendor_create_pay",
    label: "Membuat kontak pemasok dan membayar tagihan",
    left: { resource: "contacts", action: "create" },
    right: { resource: "invoices_payments", action: "post" },
  },
  {
    id: "po_create_receive",
    label: "Membuat PO dan menerima barang",
    left: { resource: "purchase_orders", action: "create" },
    right: { resource: "goods_receipts", action: "post" },
  },
]

export function expandPermissionCodes(codes: string): PermissionAction[] {
  return [...codes]
    .map((ch) => ACTION_SHORT_MAP[ch])
    .filter((v): v is PermissionAction => Boolean(v))
}

export function detectRiskyPairs(
  perms: Array<{ resource: string; action: string }>,
): RiskyPermissionPair[] {
  const set = new Set(perms.map((p) => `${p.resource}:${p.action}`))
  return RISKY_PERMISSION_PAIRS.filter(
    (pair) =>
      set.has(`${pair.left.resource}:${pair.left.action}`) &&
      set.has(`${pair.right.resource}:${pair.right.action}`),
  )
}
