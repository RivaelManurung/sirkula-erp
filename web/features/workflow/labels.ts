import { displayDateValue } from "@/lib/business-date";

export const docTypeLabels: Record<string, string> = {
  purchase_request: "Permintaan pembelian", purchase_order: "Pesanan pembelian", goods_receipt: "Penerimaan barang",
  vendor_bill: "Tagihan pemasok", vendor_bill_match: "Selisih tagihan", purchase_return: "Retur pembelian",
  debit_note: "Nota koreksi", payment: "Pembayaran", cash_transfer: "Transfer kas", cash_transaction: "Transaksi kas",
  transfer_request: "Permintaan transfer", party_bank_account: "Rekening bank pemasok", stock_disposal: "Pemusnahan stok",
  quotation: "Penawaran", sales_order: "Pesanan penjualan", delivery_note: "Surat jalan", sales_invoice: "Faktur penjualan",
  ar_ap_offset: "Kompensasi piutang dan utang", doc_test: "Dokumen uji",
  customer_receipt: "Penerimaan pelanggan", sales_return: "Retur penjualan", credit_note: "Nota kredit",
};

export const printDocTypes = [
  "purchase_order", "goods_receipt", "vendor_bill", "payment", "purchase_return", "debit_note",
  "quotation", "sales_order", "delivery_note", "sales_invoice", "customer_receipt", "sales_return", "credit_note",
];

export const docLabel = (value: unknown) => docTypeLabels[String(value ?? "").toLowerCase()] ?? String(value ?? "—");

export function formatDate(value: unknown) {
  return value ? displayDateValue(String(value)) : "—";
}
