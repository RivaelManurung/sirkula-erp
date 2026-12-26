import { apiAll } from "./api";

// Jenis dokumen yang bisa dipilih pengguna; nama entitas sama dengan yang dipakai API.
export const documentKinds = [
  { entity: "sales_invoice", label: "Faktur penjualan", path: "/sales-invoices" },
  { entity: "sales_order", label: "Pesanan penjualan", path: "/sales-orders" },
  { entity: "quotation", label: "Penawaran", path: "/quotations" },
  { entity: "delivery_note", label: "Surat jalan", path: "/delivery-notes" },
  { entity: "purchase_order", label: "Pesanan pembelian", path: "/purchase-orders" },
  { entity: "vendor_bill", label: "Tagihan pemasok", path: "/vendor-bills" },
  { entity: "goods_receipt", label: "Penerimaan barang", path: "/goods-receipts" },
  { entity: "journal_draft", label: "Jurnal", path: "/journals" },
];

type Doc = { id: string; docNumber?: string; number?: string; customerName?: string; vendorName?: string; branchId?: string };

export type DocumentOption = { value: string; label: string; branchId: string };

/** Dokumen yang boleh dibaca pengguna, dengan value "entity:id". */
export async function documentOptions(entities?: string[]): Promise<DocumentOption[]> {
  const kinds = documentKinds.filter((kind) => !entities || entities.includes(kind.entity));
  const lists = await Promise.all(kinds.map(async (kind) => {
    const { data } = await apiAll<Doc>(kind.path).catch(() => ({ data: [] as Doc[] }));
    return data.map((doc) => ({
      value: `${kind.entity}:${doc.id}`,
      label: [kind.label, doc.docNumber || doc.number || "belum bernomor", doc.customerName ?? doc.vendorName].filter(Boolean).join(" · "),
      branchId: doc.branchId ?? "",
    }));
  }));
  return lists.flat();
}
