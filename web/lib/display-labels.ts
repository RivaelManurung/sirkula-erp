export const permissionResources: Record<string, string> = {
  admin_settings: "Pengguna dan pengaturan", audit_log: "Riwayat audit", branches: "Cabang",
  items: "Master barang", contacts: "Kontak", pricing: "Harga jual dan diskon", price_lists: "Daftar harga",
  sales_orders: "Penawaran dan pesanan jual", deliveries: "Surat jalan dan retur jual", delivery_notes: "Surat jalan",
  purchase_orders: "Permintaan dan pesanan beli", goods_receipts: "Penerimaan dan retur beli",
  inventory: "Stok, transfer, dan opname", invoices_payments: "Faktur, tagihan, dan pembayaran",
  pos: "Kasir", accounting: "Akuntansi", tax: "Pajak", costing: "Harga pokok dan margin",
  hr_payroll: "SDM dan penggajian", production: "Produksi", financial_reports: "Laporan keuangan", documents: "Dokumen",
};

export const permissionActions: Record<string, string> = {
  view: "Lihat", create: "Buat", update: "Ubah", post: "Posting", approve: "Setujui", cancel: "Batalkan", export: "Ekspor",
};

export const accountRoles: Record<string, string> = {
  gain_loss_disposal: "Laba/rugi pelepasan aset", bad_debt: "Beban piutang tak tertagih",
  ar_account: "Piutang usaha", receivable_account: "Piutang usaha", payable_account: "Utang usaha", purchase_variance: "Selisih pembelian",
  opening_clearing: "Kliring saldo awal", fx_gain_loss: "Laba/rugi selisih kurs",
  stock_account: "Persediaan", stock_transit: "Persediaan dalam perjalanan", stock_adjustment: "Penyesuaian persediaan",
  variance_account: "Selisih persediaan", adjustment_account: "Penyesuaian persediaan",
  revenue_account: "Pendapatan", cogs_account: "Harga pokok penjualan", grni_account: "Penerimaan belum ditagih",
  wip_account: "Barang dalam proses", labor_applied_account: "Upah dibebankan ke produksi",
  overhead_applied_account: "Overhead dibebankan ke produksi", subcontract_expense_account: "Beban jasa subkontrak",
  pph22_prepaid: "PPh Pasal 22 dibayar di muka", ar_clearing: "Kliring piutang",
  fee_expense: "Beban layanan marketplace", shipping_expense: "Beban pengiriman",
  expense: "Beban", retained_earnings: "Laba ditahan", cash_variance: "Selisih kas",
  reimbursement_payable: "Utang penggantian biaya", mdr_expense: "Beban biaya transaksi pembayaran",
  sales_revenue: "Pendapatan penjualan", cogs: "Harga pokok penjualan", inventory: "Persediaan",
  tax_payable: "Utang pajak", cash_over_short_offset: "Akun lawan selisih kas",
  tax_input: "PPN masukan", rounding: "Selisih pembulatan",
  revenue: "Pendapatan", sales_account: "Pendapatan penjualan", hpp: "Harga pokok penjualan",
  bank_fee: "Beban administrasi bank", payment_fee: "Beban layanan pembayaran",
  output_ppn: "PPN keluaran", ppn_keluaran: "PPN keluaran",
  bank_account: "Rekening bank", default_bank: "Rekening bank bawaan",
};

const subjectLabels: Record<string, string> = {
  orang_pribadi: "Orang pribadi", perseroan_perorangan: "Perseroan perorangan", koperasi: "Koperasi",
};

export function readableCode(value: string): string {
  if (!value) return "—";
  return value.split("_").map((part, index) => index === 0 ? part.charAt(0).toUpperCase() + part.slice(1).toLowerCase() : part.toLowerCase()).join(" ");
}

export function displayCode(value: string): string {
  return subjectLabels[value] ?? (value === "PPN_UMUM" ? "PPN Umum" : value);
}

export function taxChoiceLabel(code: string, name: string) {
  return code === "PPN_UMUM" ? name || displayCode(code) : [code, name].filter(Boolean).join(" · ");
}
