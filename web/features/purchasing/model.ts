"use client";

import { taxChoiceLabel } from "@/lib/display-labels";
import { today } from "@/lib/business-date";
import { apiAll, has, isSalesRole, type SessionUser } from "@/lib/api";
import type { Field } from "@/components/document-form";
import type { Option } from "@/components/filter-bar";
import { formatBillOptionLabel, keptFields, parseJson, paymentLines, paymentRows, receiptAllocations } from "@/lib/purchasing";

export type Dict = Record<string, string>;
export type Row = Record<string, unknown>;

export type ItemOpt = { id: string; code: string; name: string; itemType: string; baseUomId: string; hasBatch: boolean; hasSerial: boolean };
export type PoLineOpt = { id: string; itemId: string; uomId: string; unitPrice?: string; conversionFactor?: string; label: string; remaining: string; fill?: Dict };

export type Ctx = {
  poLines: PoLineOpt[];
  receiptLines: { id: string; itemId?: string; uomId?: string; conversionFactor?: string; label: string; remaining: string; fill?: Dict }[];
};
export type Opts = {
  branches: Option[];
  vendors: Option[];
  warehouses: (Option & { branchId?: string })[];
  banks: (Option & { branchId: string; accountId: string })[];
  uoms: (Option & { isIntegerOnly?: boolean })[];
  taxCodes: (Option & { priceInclusive?: boolean; rates?: { ratePercent: string; effectiveFrom: string; effectiveTo?: string | null }[] })[];
  terms: Option[];
  termsTemplates: Option[];
  withholding: Option[];
  accounts: (Option & { accountType?: string })[];
  items: ItemOpt[];
  prs: Option[];
  pos: (Option & { branchId?: string; vendorId?: string; receiveStatus?: string; billStatus?: string; onHold?: boolean })[];
  receipts: (Option & { vendorId?: string; branchId?: string })[];
  bills: Option[];
  billInfo: Record<string, { vendorId: string; outstandingAmount: string }>;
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
  /** Judul dan baris kedua (biaya tambahan / potongan); default "Biaya tambahan". */
  chargeTitle?: string;
  emptyCharge?: () => Dict;
  /** Field baris tersimpan yang tidak punya kolom isian tetapi harus dikirim ulang. */
  keep?: string[];
  rowFromLine?: (line: Row) => Dict;
  fromDoc?: (doc: Row) => { rows: Dict[]; charges: Dict[] };
  extraBody?: (header: Dict, rows: Dict[], charges: Dict[]) => Record<string, unknown>;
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

const list = <T extends { id?: string }>(path: string) => apiAll<T>(path).then((res) => res.data);

export async function loadOpts(user: SessionUser): Promise<Opts> {
  const allow = (...permissions: string[]) => has(user, permissions);
  const allowPurchaseOrders = !isSalesRole(user) && allow("purchase_orders:view");
  const scoped = <T extends { id: string }>(path: string, allowed: boolean) => allowed ? list<T>(path).catch(() => []) : Promise.resolve([]);
  const [branchRes, parties, warehouses, banks, uoms, taxCodes, terms, termsTemplates, withholding, accounts, items, prs, pos, receipts, bills] = await Promise.all([
    Promise.resolve(user.branches),
    list<{ id: string; name: string; isSupplier?: boolean }>("/parties").catch(() => []),
    list<{ id: string; name: string; branchId?: string; active?: boolean; type?: string }>("/warehouses?active=true").catch(() => []),
    scoped<{ id: string; name: string; branchId: string; active?: boolean; accountId: string }>("/bank-accounts", allow("invoices_payments:view", "accounting:view")),
    list<{ id: string; name: string; isIntegerOnly?: boolean }>("/uoms").catch(() => []),
    list<{ id: string; code: string; name: string; priceInclusive?: boolean; rates?: { ratePercent: string; effectiveFrom: string; effectiveTo?: string | null }[] }>("/tax-codes").catch(() => []),
    list<{ id: string; name: string }>("/payment-terms").catch(() => []),
    scoped<{ id: string; code: string; name: string; active?: boolean }>("/terms-templates", allow("documents:view")),
    scoped<{ id: string; code: string; name: string }>("/withholding-types", allow("tax:view", "accounting:view", "invoices_payments:view")),
    scoped<{ id: string; code: string; name: string; frozen?: boolean; accountType?: string }>("/accounts?active=true&isGroup=false", allow("accounting:view", "financial_reports:view", "tax:view", "invoices_payments:view", "inventory:view", "admin_settings:view")),
    list<{ id: string; sku: string; name: string; itemType: string; baseUomId: string; hasBatch: boolean; hasSerial: boolean }>("/items").catch(() => []),
    list<{ id: string; number?: string }>("/purchase-requests?status=posted").catch(() => []),
    scoped<{ id: string; number?: string; vendorName?: string; branchId?: string; vendorId?: string; receiveStatus?: string; billStatus?: string; onHold?: boolean }>("/purchase-orders?status=posted", allowPurchaseOrders),
    list<{ id: string; number?: string; vendorName?: string; vendorId?: string; branchId?: string }>("/goods-receipts?status=posted").catch(() => []),
    scoped<{ id: string; number?: string; vendorBillNo?: string; vendorName?: string; vendorId: string; outstandingAmount: string }>("/vendor-bills?status=posted", !isSalesRole(user) && allow("invoices_payments:view")),
  ]);
  const branches = branchRes;
  const vendorRows = parties.filter((p) => p.isSupplier !== false);
  const itemOpts = items.map((i) => ({ id: i.id, code: i.sku, name: i.name, itemType: i.itemType, baseUomId: i.baseUomId, hasBatch: !!i.hasBatch, hasSerial: !!i.hasSerial }));
  return {
    branches: branches.map((b) => ({ value: b.id, label: b.name })),
    vendors: vendorRows.map((v) => ({ value: v.id, label: v.name })),
    warehouses: warehouses.filter((w) => w.active !== false && w.type !== "transit").map((w) => ({ value: w.id, label: w.name, branchId: w.branchId })),
    banks: banks.filter((b) => b.active !== false).map((b) => ({ value: b.id, label: b.name, branchId: b.branchId, accountId: b.accountId })),
    uoms: uoms.map((u) => ({ value: u.id, label: u.name, isIntegerOnly: u.isIntegerOnly })),
    taxCodes: taxCodes.map((t) => ({ value: t.id, label: taxChoiceLabel(t.code, t.name), priceInclusive: t.priceInclusive, rates: t.rates })),
    terms: terms.map((t) => ({ value: t.id, label: t.name })),
    termsTemplates: termsTemplates.filter((t) => t.active !== false).map((t) => ({ value: t.id, label: taxChoiceLabel(t.code, t.name) })),
    withholding: withholding.map((w) => ({ value: w.id, label: `${w.code} - ${w.name}` })),
    accounts: accounts.filter((a) => !a.frozen).map((a) => ({ value: a.id, label: `${a.code} - ${a.name}`, accountType: a.accountType })),
    items: itemOpts,
    prs: prs.map((p) => ({ value: p.id, label: p.number ?? "Belum bernomor" })),
    pos: pos.map((p) => ({ value: p.id, branchId: p.branchId, vendorId: p.vendorId, receiveStatus: p.receiveStatus, billStatus: p.billStatus, onHold: p.onHold, label: `${p.number ?? "Belum bernomor"}${p.vendorName ? " - " + p.vendorName : ""}` })),
    receipts: receipts.map((p) => ({ value: p.id, vendorId: p.vendorId, branchId: p.branchId, label: `${p.number ?? "Belum bernomor"}${p.vendorName ? " - " + p.vendorName : ""}` })),
    bills: bills.map((p) => ({ value: p.id, label: formatBillOptionLabel(p) })),
    billInfo: Object.fromEntries(bills.map((b) => [b.id, { vendorId: b.vendorId, outstandingAmount: b.outstandingAmount }])),
    branchName: Object.fromEntries(branches.map((b) => [b.id, b.name])),
    vendorName: Object.fromEntries(vendorRows.map((v) => [v.id, v.name])),
    warehouseName: Object.fromEntries(warehouses.map((w) => [w.id, w.name])),
    bankName: Object.fromEntries(banks.map((b) => [b.id, b.name])),
    itemById: Object.fromEntries(itemOpts.map((i) => [i.id, i])),
  };
}


const branchField = (o: Opts, name = "branchId", label = "Cabang"): Field => ({ name, label, kind: "select", options: o.branches, required: true });
const docDateField = (): Field => ({ name: "docDate", label: "Tanggal dokumen", kind: "date", required: true, value: today() });
const postingDateField = (): Field => ({ name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: today() });
const itemCol: Col = { key: "itemId", label: "Barang", kind: "item", width: "260px" };
const uomCol: Col = { key: "uomId", label: "Satuan", kind: "uom", width: "130px" };
const yesNo = (label: string): Option[] => [{ value: "true", label: label }, { value: "false", label: "Tidak" }];
export const deductionTypes: Option[] = [
  { value: "pph", label: "PPh" }, { value: "bank_fee", label: "Biaya bank" }, { value: "rounding", label: "Pembulatan" }, { value: "other", label: "Lainnya" },
];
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
    slug: "purchase-requests", route: "requests", title: "Permintaan Pembelian", listPath: "/purchasing/requests", apiBase: "/purchase-requests",
    header: (o) => [branchField(o), docDateField(), { name: "neededDate", label: "Tanggal dibutuhkan", kind: "date" }, { name: "termsTemplateId", label: "Template syarat & ketentuan", kind: "select", options: o.termsTemplates }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [itemCol, uomCol, { key: "qty", label: "Jumlah", kind: "qty" }],
    keep: ["description", "notes"],
    lineToApi: (r) => ({ ...parseJson(r._keep, {}), itemId: r.itemId, uomId: r.uomId, qty: r.qty }),
  },
  "purchase-orders": {
    slug: "purchase-orders", route: "orders", title: "Pesanan Pembelian", listPath: "/purchasing/orders", apiBase: "/purchase-orders", print: "purchase-orders",
    header: (o) => [branchField(o), docDateField(), postingDateField(),
      { name: "neededDate", label: "Tanggal dibutuhkan", kind: "date" },
      { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors, required: true }, { name: "warehouseId", label: "Gudang", kind: "select", options: o.warehouses, required: true },
      { name: "paymentTermId", label: "Termin pembayaran", kind: "select", options: o.terms }, { name: "purchaseRequestId", label: "Dari permintaan pembelian", kind: "select", options: o.prs },
      { name: "termsTemplateId", label: "Template syarat & ketentuan", kind: "select", options: o.termsTemplates }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [itemCol, uomCol, { key: "qty", label: "Jumlah", kind: "qty" }, { key: "unitPrice", label: "Harga satuan", kind: "price" }, { key: "discountPercent", label: "Diskon %", kind: "qty", width: "90px" }, { key: "taxCodeId", label: "Pajak", kind: "select", options: (o) => o.taxCodes },
      { key: "neededDate", label: "Dibutuhkan", kind: "date", width: "140px" },
      { key: "warehouseId", label: "Gudang", kind: "select", width: "160px", options: (o, h) => o.warehouses.filter((w) => !h.branchId || w.branchId === h.branchId) },
      { key: "description", label: "Deskripsi", kind: "text", width: "180px" },
      { key: "notes", label: "Catatan", kind: "text", width: "180px" }],
    keep: ["id", "itemId", "sourceLineId", "sourceQuoteLineId"],
    lineToApi: (r) => {
      // Barang diganti: keterangan dan asal permintaan baris lama tidak berlaku lagi.
      const { itemId, ...kept } = parseJson<Record<string, string>>(r._keep, {});
      return {
        ...(itemId === r.itemId ? kept : {}),
        itemId: r.itemId, uomId: r.uomId, qty: r.qty, unitPrice: r.unitPrice, discountPercent: r.discountPercent || "0", taxCodeId: r.taxCodeId || "",
        neededDate: r.neededDate || "", warehouseId: r.warehouseId || "", description: r.description || "", notes: r.notes || "",
      };
    },
    chargeColumns: chargeCols,
    chargeToApi,
    actions: (doc) => doc.status === "posted" ? [
      { key: "copy", label: "Salin ke draf baru", path: "/purchase-orders/" + String(doc.id) + "/copy" },
      { key: "short-close", label: "Tutup sisa", needsReason: true, path: "/purchase-orders/" + String(doc.id) + "/short-close" },
      ...(doc.shortClosed ? [{ key: "reopen", label: "Buka kembali", needsReason: true, path: "/purchase-orders/" + String(doc.id) + "/reopen" }] : []),
    ] : [],
  },
  "goods-receipts": {
    slug: "goods-receipts", route: "receipts", title: "Penerimaan Barang", listPath: "/purchasing/receipts", apiBase: "/goods-receipts", print: "goods-receipts",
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
    keep: ["description", "notes", "taxCodeId", "inspectionStatus"],
    rowFromLine: (l) => {
      const allocations = (l.allocations as Record<string, string>[] | undefined) ?? [];
      const single = allocations.length === 1 ? allocations[0] : undefined;
      return {
        poLineId: String(l.poLineId ?? ""), qtyReceived: String(l.qtyReceived ?? ""), qtyRejected: String(l.qtyRejected ?? ""),
        qtyStored: String(l.qtyReceived ?? ""), allocations: allocations.length ? JSON.stringify(allocations) : "",
        batchNo: single?.batchNo ?? "", serialNo: single?.serialNo ?? "", expiryDate: single?.expiryDate ?? "",
      };
    },
    lineToApi: (r, o, _h, c) => {
      const pl = c.poLines.find((x) => x.id === r.poLineId);
      return {
        ...parseJson(r._keep, {}),
        poLineId: r.poLineId, itemId: pl?.itemId ?? "", uomId: pl?.uomId ?? "", qtyReceived: r.qtyReceived, qtyRejected: r.qtyRejected || "0",
        allocations: receiptAllocations(r, pl ? o.itemById[pl.itemId] : undefined, pl?.conversionFactor),
      };
    },
  },
  "vendor-bills": {
    slug: "vendor-bills", route: "bills", title: "Tagihan Pemasok", listPath: "/purchasing/bills", apiBase: "/vendor-bills", print: "vendor-bills",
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
    keep: ["description", "discountPercent", "notes"],
    lineToApi: (r) => ({ ...parseJson(r._keep, {}), itemId: r.itemId, uomId: r.uomId, qty: r.qty, unitPrice: r.unitPrice, taxCodeId: r.taxCodeId || "", accountId: r.accountId || "", poLineId: r.poLineId || "", receiptLineId: r.receiptLineId || "" }),
    chargeColumns: chargeCols,
    chargeToApi,
    actions: (doc) => doc.status === "posted" ? [
      { key: "hold", label: doc.paymentHold ? "Lepas tahan bayar" : "Tahan pembayaran", needsReason: true, path: "/vendor-bills/" + String(doc.id) + "/hold", body: (d, reason, version) => ({ version, hold: !d.paymentHold, reason }) },
    ] : [],
  },
  "payments": {
    slug: "payments", route: "payments", title: "Pembayaran Pemasok", listPath: "/purchasing/payments", apiBase: "/payments", print: "payments",
    header: (o) => [branchField(o), docDateField(), postingDateField(),
      { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors, required: true }, { name: "kind", label: "Jenis", kind: "select", options: [{ value: "payment", label: "Pembayaran tagihan" }, { value: "advance", label: "Uang muka pemasok" }], required: true, value: "payment" },
      { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", options: o.banks, required: true }, { name: "amount", label: "Jumlah dibayar", kind: "decimal", required: true },
      { name: "reference", label: "Referensi", kind: "text" }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [
      { key: "billId", label: "Alokasi ke tagihan", kind: "select", width: "300px", options: (o, h) => o.bills.filter((b) => !h.vendorId || o.billInfo[b.value]?.vendorId === h.vendorId) },
      { key: "amount", label: "Jumlah alokasi", kind: "price" },
    ],
    emptyRow: () => ({ billId: "", amount: "" }),
    chargeTitle: "Potongan",
    emptyCharge: () => ({ type: "pph", amount: "", withholdingTypeId: "", accountId: "", description: "" }),
    chargeColumns: [
      { key: "type", label: "Jenis potongan", kind: "select", width: "160px", options: () => deductionTypes },
      { key: "amount", label: "Nilai", kind: "price" },
      { key: "withholdingTypeId", label: "Jenis PPh", kind: "select", width: "200px", options: (o) => o.withholding },
      { key: "accountId", label: "Akun (selain PPh)", kind: "select", width: "220px", options: (o) => o.accounts },
      { key: "description", label: "Keterangan", kind: "text", width: "200px" },
    ],
    fromDoc: paymentRows,
    buildBody: (h) => ({ branchId: h.branchId, docDate: h.docDate, postingDate: h.postingDate, vendorId: h.vendorId, kind: h.kind || "payment", bankAccountId: h.bankAccountId, amount: h.amount, reference: h.reference || "", notes: h.notes || "" }),
    extraBody: (h, rows, charges) => paymentLines(h.kind, rows, charges),
  },
  "purchase-returns": {
    slug: "purchase-returns", route: "returns", title: "Retur Pembelian", listPath: "/purchasing/returns", apiBase: "/purchase-returns", print: "purchase-returns",
    header: (o) => [branchField(o), { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors }, { name: "receiptId", label: "Penerimaan barang", kind: "select", options: o.receipts, required: true }, { name: "reason", label: "Alasan retur", kind: "textarea", required: true }, docDateField(), postingDateField(),
      { name: "billId", label: "Tagihan terkait (opsional)", kind: "select", options: o.bills }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [{ key: "receiptLineId", label: "Baris penerimaan", kind: "select", options: (_o, _h, c) => c.receiptLines.map((l) => ({ value: l.id, label: `${l.label} (sisa ${l.remaining})` })), width: "260px" }, { key: "qty", label: "Jumlah diretur", kind: "qty" }],
    emptyRow: () => ({ receiptLineId: "", qty: "" }),
    keep: ["notes"],
    lineToApi: (r) => ({ ...parseJson(r._keep, {}), receiptLineId: r.receiptLineId, qty: r.qty }),
  },
  "debit-notes": {
    slug: "debit-notes", route: "debit-notes", title: "Nota Koreksi Harga", listPath: "/purchasing/debit-notes", apiBase: "/debit-notes", print: "debit-notes",
    header: (o) => [branchField(o), { name: "vendorId", label: "Pemasok", kind: "select", options: o.vendors }, { name: "billId", label: "Tagihan pemasok", kind: "select", options: o.bills, required: true }, { name: "direction", label: "Arah", kind: "select", options: [{ value: "debit", label: "Debit (harga turun)" }, { value: "credit", label: "Kredit (harga naik)" }], value: "debit", required: true }, { name: "reason", label: "Alasan koreksi", kind: "textarea", required: true }, docDateField(), postingDateField(), { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [{ key: "description", label: "Keterangan", kind: "text", width: "260px" }, { key: "qty", label: "Jumlah", kind: "qty" }, { key: "unitPrice", label: "Harga satuan", kind: "price" }, { key: "taxCodeId", label: "Pajak", kind: "select", options: (o) => o.taxCodes }],
    keep: ["itemId"],
    lineToApi: (r) => ({ ...parseJson(r._keep, {}), description: r.description, qty: r.qty, unitPrice: r.unitPrice, taxCodeId: r.taxCodeId || "" }),
  },
  "transfer-requests": {
    slug: "transfer-requests", route: "transfer-requests", title: "Permintaan Transfer", listPath: "/purchasing/transfer-requests", apiBase: "/transfer-requests",
    header: (o) => [branchField(o, "requesterBranchId", "Cabang peminta"), branchField(o, "sourceBranchId", "Cabang sumber"), { name: "fromWarehouseId", label: "Gudang asal", kind: "select", options: o.warehouses, required: true }, { name: "toWarehouseId", label: "Gudang tujuan", kind: "select", options: o.warehouses, required: true }, docDateField(), { name: "neededDate", label: "Tanggal dibutuhkan", kind: "date" }, { name: "notes", label: "Catatan", kind: "textarea" }],
    columns: [itemCol, uomCol, { key: "qty", label: "Jumlah", kind: "qty" }],
    keep: ["notes"],
    lineToApi: (r) => ({ ...parseJson(r._keep, {}), itemId: r.itemId, uomId: r.uomId, qty: r.qty }),
    actions: (doc) => doc.status === "posted" ? [{ key: "create-transfer", label: "Buat transfer stok", path: "/transfer-requests/" + String(doc.id) + "/create-transfer" }] : [],
  },
  "cash-transfers": {
    slug: "cash-transfers", route: "cash-transfers", title: "Transfer Kas/Bank", listPath: "/finance/cash-transfers", apiBase: "/cash-transfers",
    header: (o) => [branchField(o), { name: "fromBankAccountId", label: "Dari rekening", kind: "select", options: o.banks, required: true }, { name: "toBankAccountId", label: "Ke rekening", kind: "select", options: o.banks, required: true }, { name: "amount", label: "Jumlah", kind: "decimal", required: true }, { name: "fee", label: "Biaya bank", kind: "decimal" }, { name: "feeAccountId", label: "Akun biaya bank", kind: "select", options: o.accounts }, docDateField(), postingDateField(), { name: "description", label: "Keterangan", kind: "textarea" }],
    columns: [],
    buildBody: (h) => ({ branchId: h.branchId, docDate: h.docDate, postingDate: h.postingDate, fromBankAccountId: h.fromBankAccountId, toBankAccountId: h.toBankAccountId, amount: h.amount, fee: h.fee || "0", feeAccountId: h.feeAccountId || "", description: h.description || "" }),
  },
  "cash-transactions": {
    slug: "cash-transactions", route: "cash-transactions", title: "Transaksi Kas/Bank", listPath: "/finance/cash-transactions", apiBase: "/cash-transactions",
    header: (o) => [branchField(o), { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", options: o.banks, required: true }, { name: "direction", label: "Arah", kind: "select", options: [{ value: "keluar", label: "Keluar" }, { value: "masuk", label: "Masuk" }], required: true, value: "keluar" }, { name: "amount", label: "Jumlah", kind: "decimal", required: true }, { name: "offsetAccountId", label: "Akun lawan", kind: "select", options: o.accounts, required: true }, { name: "partyId", label: "Pihak (opsional)", kind: "select", options: o.vendors }, docDateField(), postingDateField(), { name: "reference", label: "Referensi", kind: "text" }, { name: "description", label: "Keterangan", kind: "textarea" }],
    columns: [],
    buildBody: (h) => ({ branchId: h.branchId, docDate: h.docDate, postingDate: h.postingDate, bankAccountId: h.bankAccountId, direction: h.direction, amount: h.amount, offsetAccountId: h.offsetAccountId, partyId: h.partyId || "", reference: h.reference || "", description: h.description || "" }),
  },
};

export const routeToSlug: Record<string, string> = Object.fromEntries(Object.values(docConfigs).map((cfg) => [cfg.route, cfg.slug]));
