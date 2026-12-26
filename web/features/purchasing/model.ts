"use client";

import { api } from "@/lib/api";
import type { Field } from "@/components/document-form";
import type { Option } from "@/components/filter-bar";
import { buildPaymentAllocations, buildPaymentDeductions } from "@/lib/purchasing";

export type Dict = Record<string, string>;
export type Row = Record<string, unknown>;

export type ItemOpt = { id: string; code: string; name: string; itemType: string; baseUomId: string; hasBatch: boolean; hasSerial: boolean };
export type PoLineOpt = { id: string; itemId: string; uomId: string; unitPrice?: string; label: string; remaining: string };

export type Ctx = {
  poLines: PoLineOpt[];
  receiptLines: { id: string; itemId?: string; label: string; remaining: string }[];
};
export type Opts = {
  branches: Option[];
  vendors: Option[];
  warehouses: Option[];
  banks: Option[];
  uoms: Option[];
  taxCodes: Option[];
  terms: Option[];
  termsTemplates: Option[];
  withholding: Option[];
  accounts: Option[];
  items: ItemOpt[];
  prs: Option[];
  pos: Option[];
  receipts: Option[];
  bills: Option[];
  branchName: Record<string, string>;
  vendorName: Record<string, string>;
  warehouseName: Record<string, string>;
  itemById: Record<string, ItemOpt>;
  bankName: Record<string, string>;
};

export type Col = {
  key: string;
  label: string;
  kind: "item" | "uom" | "qty" | "price" | "text" | "date" | "select";
  options?: (o: Opts, header: Dict, ctx: Ctx) => Option[];
  width?: string;
};

export type DocAction = { key: string; label: string; needsReason?: boolean; idempotent?: boolean; path: string; body?: (doc: Row, reason: string, version: number) => unknown };

export type DocConfig = {
  slug: string;
  route: string;
  title: string;
  listPath: string;
  apiBase: string;
  header: (o: Opts) => Field[];
  columns: Col[];
  lineToApi?: (row: Dict, o: Opts, header: Dict, ctx: Ctx) => Record<string, unknown>;
  chargeColumns?: Col[];
  chargeToApi?: (row: Dict) => Record<string, unknown>;
  buildBody?: (header: Dict, o: Opts) => Record<string, unknown>;
  actions?: (doc: Row, o: Opts) => DocAction[];
  print?: string;
  emptyRow?: () => Dict;
};

export type DocPerms = { view: string[]; create: string; post: string; cancel: string };

const poPerms: DocPerms = { view: ["purchase_orders:view"], create: "purchase_orders:create", post: "purchase_orders:post", cancel: "purchase_orders:cancel" };
const grPerms: DocPerms = { view: ["goods_receipts:view"], create: "goods_receipts:create", post: "goods_receipts:post", cancel: "goods_receipts:cancel" };
const payPerms: DocPerms = { view: ["invoices_payments:view"], create: "invoices_payments:create", post: "invoices_payments:post", cancel: "invoices_payments:cancel" };
const invPerms: DocPerms = { view: ["inventory:view"], create: "inventory:create", post: "inventory:post", cancel: "inventory:cancel" };

export const docPerms: Record<string, DocPerms> = {
  "purchase-requests": poPerms,
  "purchase-orders": poPerms,
  "goods-receipts": grPerms,
  "vendor-bills": payPerms,
  "payments": payPerms,
  "purchase-returns": payPerms,
  "debit-notes": payPerms,
  "transfer-requests": invPerms,
  "cash-transfers": payPerms,
  "cash-transactions": payPerms,
};

function listOf<T = Row>(res: { data?: T[] }): T[] {
  return Array.isArray(res.data) ? res.data : [];
}

export async function loadOpts(branchList?: { id: string; name: string }[]): Promise<Opts> {
  const [branchRes, parties, warehouses, banks, uoms, taxCodes, terms, termsTemplates, withholding, accounts, items, prs, pos, receipts, bills] = await Promise.all([
    branchList ? Promise.resolve(branchList) : api<{ data: { id: string; name: string }[] }>("/branches").then(listOf).catch(() => []),
    api<{ data: { id: string; name: string; isSupplier?: boolean }[] }>("/parties?limit=500").then(listOf).catch(() => []),
    api<{ data: { id: string; name: string }[] }>("/warehouses").then(listOf).catch(() => []),
    api<{ data: { id: string; name: string; branchId: string }[] }>("/bank-accounts").then(listOf).catch(() => []),
    api<{ data: { id: string; name: string }[] }>("/uoms").then(listOf).catch(() => []),
    api<{ data: { id: string; code: string; name: string }[] }>("/tax-codes").then(listOf).catch(() => []),
    api<{ data: { id: string; name: string }[] }>("/payment-terms").then(listOf).catch(() => []),
    api<{ data: { id: string; code: string; name: string; active?: boolean }[] }>("/terms-templates").then(listOf).catch(() => []),
    api<{ data: { id: string; code: string; name: string }[] }>("/withholding-types").then(listOf).catch(() => []),
    api<{ data: { id: string; code: string; name: string }[] }>("/accounts").then(listOf).catch(() => []),
    api<{ data: { id: string; sku: string; name: string; itemType: string; baseUomId: string; hasBatch: boolean; hasSerial: boolean }[] }>("/items?limit=500").then(listOf).catch(() => []),
    api<{ data: { id: string; number?: string }[] }>("/purchase-requests?status=posted&limit=200").then(listOf).catch(() => []),
    api<{ data: { id: string; number?: string; vendorName?: string }[] }>("/purchase-orders?status=posted&limit=200").then(listOf).catch(() => []),
    api<{ data: { id: string; number?: string; vendorName?: string }[] }>("/goods-receipts?status=posted&limit=200").then(listOf).catch(() => []),
    api<{ data: { id: string; number?: string; vendorBillNo?: string; vendorName?: string }[] }>("/vendor-bills?status=posted&limit=200").then(listOf).catch(() => []),
  ]);
  const branches = branchRes;
  const vendorRows = parties.filter((p) => p.isSupplier !== false);
  const itemOpts = items.map((i) => ({ id: i.id, code: i.sku, name: i.name, itemType: i.itemType, baseUomId: i.baseUomId, hasBatch: !!i.hasBatch, hasSerial: !!i.hasSerial }));
  return {
    branches: branches.map((b) => ({ value: b.id, label: b.name })),
    vendors: vendorRows.map((v) => ({ value: v.id, label: v.name })),
    warehouses: warehouses.map((w) => ({ value: w.id, label: w.name })),
    banks: banks.map((b) => ({ value: b.id, label: b.name })),
    uoms: uoms.map((u) => ({ value: u.id, label: u.name })),
    taxCodes: taxCodes.map((t) => ({ value: t.id, label: `${t.code} - ${t.name}` })),
    terms: terms.map((t) => ({ value: t.id, label: t.name })),
    termsTemplates: termsTemplates.filter((t) => t.active !== false).map((t) => ({ value: t.id, label: `${t.code} - ${t.name}` })),
    withholding: withholding.map((w) => ({ value: w.id, label: `${w.code} - ${w.name}` })),
    accounts: accounts.map((a) => ({ value: a.id, label: `${a.code} - ${a.name}` })),
    items: itemOpts,
    prs: prs.map((p) => ({ value: p.id, label: p.number ?? p.id })),
    pos: pos.map((p) => ({ value: p.id, label: `${p.number ?? p.id}${p.vendorName ? " - " + p.vendorName : ""}` })),
    receipts: receipts.map((p) => ({ value: p.id, label: `${p.number ?? p.id}${p.vendorName ? " - " + p.vendorName : ""}` })),
    bills: bills.map((p) => ({ value: p.id, label: `${p.number ?? p.vendorBillNo ?? p.id}${p.vendorName ? " - " + p.vendorName : ""}` })),
    branchName: Object.fromEntries(branches.map((b) => [b.id, b.name])),
    vendorName: Object.fromEntries(vendorRows.map((v) => [v.id, v.name])),
    warehouseName: Object.fromEntries(warehouses.map((w) => [w.id, w.name])),
    bankName: Object.fromEntries(banks.map((b) => [b.id, b.name])),
    itemById: Object.fromEntries(itemOpts.map((i) => [i.id, i])),
  };
}

const today = () => new Date().toISOString().slice(0, 10);

const branchField = (o: Opts, name = "branchId", label = "Cabang"): Field => ({ name, label, kind: "select", options: o.branches, required: true });
const docDateField = (): Field => ({ name: "docDate", label: "Tanggal dokumen", kind: "date", required: true, value: today() });
const postingDateField = (): Field => ({ name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: today() });
const itemCol: Col = { key: "itemId", label: "Barang", kind: "item", width: "260px" };
const uomCol: Col = { key: "uomId", label: "Satuan", kind: "uom", width: "130px" };
const yesNo = (label: string): Option[] => [{ value: "true", label: label }, { value: "false", label: "Tidak" }];
const chargeCols: Col[] = [
  { key: "description", label: "Keterangan biaya", kind: "text", width: "220px" },
  { key: "amount", label: "Nilai", kind: "price" },
  { key: "addsToStock", label: "Tambah nilai stok", kind: "select", options: () => yesNo("Ya") },
  { key: "addsToPayable", label: "Tambah utang", kind: "select", options: () => yesNo("Ya") },
  { key: "accountId", label: "Akun lawan", kind: "select", options: (o) => o.accounts },
];
const chargeToApi = (r: Dict) => ({
  description: r.description ?? "", amount: r.amount ?? "",
  addsToStock: r.addsToStock === "true", addsToPayable: r.addsToPayable === "true", accountId: r.accountId || "",
});

export const docConfigs: Record<string, DocConfig> = {
  "purchase-requests": {
    slug: "purchase-requests", route: "permintaan", title: "Permintaan Pembelian", listPath: "/pembelian/permintaan", apiBase: "/purchase-requests",
    header: (o) => [branchField(o), docDateField(), { name: "neededDate", label: "Tanggal dibutuhkan", kind: "date" }, { name: "termsTemplateId", label: "Template syarat & ketentuan", kind: "select", options: o.termsTemplates }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [itemCol, uomCol, { key: "qty", label: "Jumlah", kind: "qty" }],
    lineToApi: (r) => ({ itemId: r.itemId, uomId: r.uomId, qty: r.qty }),
  },
  "purchase-orders": {
    slug: "purchase-orders", route: "pesanan", title: "Pesanan Pembelian", listPath: "/pembelian/pesanan", apiBase: "/purchase-orders", print: "purchase-orders",
    header: (o) => [branchField(o), docDateField(), postingDateField(),
      { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors, required: true }, { name: "warehouseId", label: "Gudang", kind: "select", options: o.warehouses, required: true },
      { name: "paymentTermId", label: "Termin pembayaran", kind: "select", options: o.terms }, { name: "purchaseRequestId", label: "Dari permintaan pembelian", kind: "select", options: o.prs },
      { name: "termsTemplateId", label: "Template syarat & ketentuan", kind: "select", options: o.termsTemplates }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [itemCol, uomCol, { key: "qty", label: "Jumlah", kind: "qty" }, { key: "unitPrice", label: "Harga satuan", kind: "price" }, { key: "discountPercent", label: "Diskon %", kind: "text", width: "90px" }, { key: "taxCodeId", label: "Pajak", kind: "select", options: (o) => o.taxCodes }],
    lineToApi: (r) => ({ itemId: r.itemId, uomId: r.uomId, qty: r.qty, unitPrice: r.unitPrice, discountPercent: r.discountPercent || "0", taxCodeId: r.taxCodeId || "" }),
    chargeColumns: chargeCols,
    chargeToApi,
    actions: (doc) => doc.status === "posted" ? [
      { key: "copy", label: "Salin ke draft baru", path: "/purchase-orders/" + String(doc.id) + "/copy" },
      { key: "short-close", label: "Tutup sisa", needsReason: true, path: "/purchase-orders/" + String(doc.id) + "/short-close" },
      ...(doc.shortClosed ? [{ key: "reopen", label: "Buka kembali", needsReason: true, path: "/purchase-orders/" + String(doc.id) + "/reopen" }] : []),
    ] : [],
  },
  "goods-receipts": {
    slug: "goods-receipts", route: "penerimaan", title: "Penerimaan Barang", listPath: "/pembelian/penerimaan", apiBase: "/goods-receipts", print: "goods-receipts",
    header: (o) => [branchField(o), docDateField(), postingDateField(),
      { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors, required: true }, { name: "poId", label: "Pesanan pembelian", kind: "select", options: o.pos, required: true },
      { name: "warehouseId", label: "Gudang tujuan", kind: "select", options: o.warehouses, required: true },
      { name: "inspectionRequired", label: "Perlu inspeksi masuk (karantina)", kind: "check" },
      { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [
      { key: "poLineId", label: "Baris PO", kind: "select", options: (_o, _h, c) => c.poLines.map((l) => ({ value: l.id, label: `${l.label} (sisa ${l.remaining})` })), width: "240px" },
      { key: "qtyReceived", label: "Diterima", kind: "qty" }, { key: "qtyRejected", label: "Ditolak", kind: "qty", width: "90px" },
      { key: "batchNo", label: "Batch", kind: "text", width: "110px" },
      { key: "serialNo", label: "Nomor seri", kind: "text", width: "120px" },
      { key: "expiryDate", label: "Kedaluwarsa", kind: "date", width: "140px" },
    ],
    emptyRow: () => ({ poLineId: "", qtyReceived: "", qtyRejected: "", batchNo: "", serialNo: "", expiryDate: "" }),
    lineToApi: (r, o, _h, c) => {
      const pl = c.poLines.find((x) => x.id === r.poLineId);
      const item = pl ? o.itemById[pl.itemId] : undefined;
      const allocs: Record<string, string>[] = [];
      if (item && (item.hasBatch || item.hasSerial)) {
        const batch = r.batchNo || (item.hasBatch ? "B-" + today() : "");
        allocs.push({ batchNo: batch, serialNo: r.serialNo || "", expiryDate: r.expiryDate || "", baseQty: r.qtyReceived });
      }
      return { poLineId: r.poLineId, itemId: pl?.itemId ?? "", uomId: pl?.uomId ?? "", qtyReceived: r.qtyReceived, qtyRejected: r.qtyRejected || "0", allocations: allocs };
    },
  },
  "vendor-bills": {
    slug: "vendor-bills", route: "tagihan", title: "Tagihan Pemasok", listPath: "/pembelian/tagihan", apiBase: "/vendor-bills", print: "vendor-bills",
    header: (o) => [branchField(o), docDateField(), postingDateField(),
      { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors, required: true }, { name: "vendorBillNo", label: "Nomor tagihan pemasok", required: true },
      { name: "poId", label: "Pesanan pembelian", kind: "select", options: o.pos }, { name: "paymentTermId", label: "Termin pembayaran", kind: "select", options: o.terms },
      { name: "withholdingTypeId", label: "Jenis potongan PPh", kind: "select", options: o.withholding },
      { name: "termsTemplateId", label: "Template syarat & ketentuan", kind: "select", options: o.termsTemplates }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [
      { key: "poLineId", label: "Baris PO (opsional)", kind: "select", options: (_o, _h, c) => c.poLines.map((l) => ({ value: l.id, label: `${l.label} (sisa ${l.remaining})` })), width: "200px" },
      { key: "receiptLineId", label: "Baris GR (opsional)", kind: "select", options: (_o, _h, c) => c.receiptLines.map((l) => ({ value: l.id, label: `${l.label} (sisa ${l.remaining})` })), width: "200px" },
      itemCol, uomCol, { key: "qty", label: "Jumlah", kind: "qty" }, { key: "unitPrice", label: "Harga satuan", kind: "price" }, { key: "taxCodeId", label: "Pajak", kind: "select", options: (o) => o.taxCodes }, { key: "accountId", label: "Akun beban (jasa)", kind: "select", options: (o) => o.accounts },
    ],
    lineToApi: (r) => ({ itemId: r.itemId, uomId: r.uomId, qty: r.qty, unitPrice: r.unitPrice, taxCodeId: r.taxCodeId || "", accountId: r.accountId || "", poLineId: r.poLineId || "", receiptLineId: r.receiptLineId || "" }),
    chargeColumns: chargeCols,
    chargeToApi,
    actions: (doc) => doc.status === "posted" ? [
      { key: "hold", label: doc.paymentHold ? "Lepas tahan bayar" : "Tahan pembayaran", needsReason: true, path: "/vendor-bills/" + String(doc.id) + "/hold", body: (d, reason, version) => ({ version, hold: !d.paymentHold, reason }) },
    ] : [],
  },
  "payments": {
    slug: "payments", route: "pembayaran", title: "Pembayaran Pemasok", listPath: "/pembelian/pembayaran", apiBase: "/payments", print: "payments",
    header: (o) => [branchField(o), docDateField(), postingDateField(),
      { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors, required: true }, { name: "kind", label: "Jenis", kind: "select", options: [{ value: "payment", label: "Pembayaran tagihan" }, { value: "advance", label: "Uang muka pemasok" }], required: true, value: "payment" },
      { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", options: o.banks, required: true }, { name: "amount", label: "Jumlah dibayar", kind: "decimal", required: true },
      { name: "billId", label: "Alokasikan ke tagihan", kind: "select", options: o.bills }, { name: "pphAmount", label: "Potongan PPh", kind: "decimal" },
      { name: "withholdingTypeId", label: "Jenis PPh", kind: "select", options: o.withholding }, { name: "bankFeeAmount", label: "Biaya bank", kind: "decimal" },
      { name: "bankFeeAccountId", label: "Akun biaya bank", kind: "select", options: o.accounts },
      { name: "reference", label: "Referensi", kind: "text" }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [],
    buildBody: (h) => {
      const deductions = buildPaymentDeductions({ pphAmount: h.pphAmount, withholdingTypeId: h.withholdingTypeId, bankFeeAmount: h.bankFeeAmount, bankFeeAccountId: h.bankFeeAccountId });
      const allocations = buildPaymentAllocations(h.kind, h.billId, h.amount);
      return { branchId: h.branchId, docDate: h.docDate, postingDate: h.postingDate, vendorId: h.vendorId, kind: h.kind || "payment", bankAccountId: h.bankAccountId, amount: h.amount, reference: h.reference || "", notes: h.notes || "", deductions, allocations };
    },
  },
  "purchase-returns": {
    slug: "purchase-returns", route: "retur", title: "Retur Pembelian", listPath: "/pembelian/retur", apiBase: "/purchase-returns", print: "purchase-returns",
    header: (o) => [branchField(o), { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors }, { name: "receiptId", label: "Penerimaan barang", kind: "select", options: o.receipts, required: true }, { name: "reason", label: "Alasan retur", kind: "textarea", required: true }, docDateField(), postingDateField(),
      { name: "billId", label: "Tagihan terkait (opsional)", kind: "select", options: o.bills }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [{ key: "receiptLineId", label: "Baris penerimaan", kind: "select", options: (_o, _h, c) => c.receiptLines.map((l) => ({ value: l.id, label: `${l.label} (sisa ${l.remaining})` })), width: "260px" }, { key: "qty", label: "Jumlah diretur", kind: "qty" }],
    emptyRow: () => ({ receiptLineId: "", qty: "" }),
    lineToApi: (r) => ({ receiptLineId: r.receiptLineId, qty: r.qty }),
  },
  "debit-notes": {
    slug: "debit-notes", route: "nota-koreksi", title: "Nota Koreksi Harga", listPath: "/pembelian/nota-koreksi", apiBase: "/debit-notes", print: "debit-notes",
    header: (o) => [branchField(o), { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors }, { name: "billId", label: "Tagihan pemasok", kind: "select", options: o.bills, required: true }, { name: "direction", label: "Arah", kind: "select", options: [{ value: "debit", label: "Debit (harga turun)" }, { value: "credit", label: "Kredit (harga naik)" }], value: "debit", required: true }, { name: "reason", label: "Alasan koreksi", kind: "textarea", required: true }, docDateField(), postingDateField(), { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [{ key: "description", label: "Keterangan", kind: "text", width: "260px" }, { key: "qty", label: "Jumlah", kind: "qty" }, { key: "unitPrice", label: "Harga satuan", kind: "price" }, { key: "taxCodeId", label: "Pajak", kind: "select", options: (o) => o.taxCodes }],
    lineToApi: (r) => ({ description: r.description, qty: r.qty, unitPrice: r.unitPrice, taxCodeId: r.taxCodeId || "" }),
  },
  "transfer-requests": {
    slug: "transfer-requests", route: "permintaan-transfer", title: "Permintaan Transfer", listPath: "/pembelian/permintaan-transfer", apiBase: "/transfer-requests",
    header: (o) => [branchField(o, "requesterBranchId", "Cabang peminta"), branchField(o, "sourceBranchId", "Cabang sumber"), { name: "fromWarehouseId", label: "Gudang asal", kind: "select", options: o.warehouses, required: true }, { name: "toWarehouseId", label: "Gudang tujuan", kind: "select", options: o.warehouses, required: true }, docDateField(), { name: "neededDate", label: "Tanggal dibutuhkan", kind: "date" }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [itemCol, uomCol, { key: "qty", label: "Jumlah", kind: "qty" }],
    lineToApi: (r) => ({ itemId: r.itemId, uomId: r.uomId, qty: r.qty }),
    actions: (doc) => doc.status === "posted" ? [{ key: "create-transfer", label: "Buat transfer stok", path: "/transfer-requests/" + String(doc.id) + "/create-transfer" }] : [],
  },
  "cash-transfers": {
    slug: "cash-transfers", route: "transfer-kas", title: "Transfer Kas/Bank", listPath: "/keuangan/transfer-kas", apiBase: "/cash-transfers",
    header: (o) => [branchField(o), { name: "fromBankAccountId", label: "Dari rekening", kind: "select", options: o.banks, required: true }, { name: "toBankAccountId", label: "Ke rekening", kind: "select", options: o.banks, required: true }, { name: "amount", label: "Jumlah", kind: "decimal", required: true }, { name: "fee", label: "Biaya bank", kind: "decimal" }, { name: "feeAccountId", label: "Akun biaya bank", kind: "select", options: o.accounts }, docDateField(), postingDateField(), { name: "description", label: "Keterangan", kind: "textarea" }],
    columns: [],
    buildBody: (h) => ({ branchId: h.branchId, docDate: h.docDate, postingDate: h.postingDate, fromBankAccountId: h.fromBankAccountId, toBankAccountId: h.toBankAccountId, amount: h.amount, fee: h.fee || "0", feeAccountId: h.feeAccountId || "", description: h.description || "" }),
  },
  "cash-transactions": {
    slug: "cash-transactions", route: "transaksi-kas", title: "Transaksi Kas/Bank", listPath: "/keuangan/transaksi-kas", apiBase: "/cash-transactions",
    header: (o) => [branchField(o), { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", options: o.banks, required: true }, { name: "direction", label: "Arah", kind: "select", options: [{ value: "keluar", label: "Keluar" }, { value: "masuk", label: "Masuk" }], required: true, value: "keluar" }, { name: "amount", label: "Jumlah", kind: "decimal", required: true }, { name: "offsetAccountId", label: "Akun lawan", kind: "select", options: o.accounts, required: true }, { name: "partyId", label: "Pihak (opsional)", kind: "select", options: o.vendors }, docDateField(), postingDateField(), { name: "reference", label: "Referensi", kind: "text" }, { name: "description", label: "Keterangan", kind: "textarea" }],
    columns: [],
    buildBody: (h) => ({ branchId: h.branchId, docDate: h.docDate, postingDate: h.postingDate, bankAccountId: h.bankAccountId, direction: h.direction, amount: h.amount, offsetAccountId: h.offsetAccountId, partyId: h.partyId || "", reference: h.reference || "", description: h.description || "" }),
  },
};

export const routeToSlug: Record<string, string> = Object.fromEntries(Object.values(docConfigs).map((cfg) => [cfg.route, cfg.slug]));
