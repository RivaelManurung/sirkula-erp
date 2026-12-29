"use client";

import { taxChoiceLabel } from "@/lib/display-labels";
import { today } from "@/lib/business-date";
import { api } from "@/lib/api";
import type { Field } from "@/components/document-form";
import type { Option } from "@/components/filter-bar";
import { buildReceiptDeductions, isZeroDecimal } from "@/lib/sales";
import { formatDecimal, mulDecimal } from "@/lib/decimal";
import { loadAll } from "../catalog/options";
import { mergeReceiptDeductions, receiptAllocations } from "./payload";

export type Dict = Record<string, string>;
export type Row = Record<string, unknown>;

export type SalesItemOpt = {
  id: string;
  code: string;
  name: string;
  itemType: string;
  baseUomId: string;
  hasBatch: boolean;
  hasSerial: boolean;
};

export type SalesLineRefOpt = {
  id: string;
  itemId: string;
  uomId: string;
  warehouseId?: string;
  unitPrice?: string;
  conversionFactor?: string;
  label: string;
  remaining: string;
  allocations?: { batchId?: string; batchNo?: string; serialId?: string; serialNo?: string; baseQty?: string }[];
};

export type SalesCtx = {
  orderLines: SalesLineRefOpt[];
  deliveryLines: SalesLineRefOpt[];
  invoiceLines: SalesLineRefOpt[];
  addresses: Option[];
};

export type SalesReference = Option & { outstandingAmount?: string; branchId?: string; customerId?: string };

export type SalesOpts = {
  branches: Option[];
  customers: SalesReference[];
  parties: Option[];
  warehouses: (Option & { branchId?: string })[];
  banks: Option[];
  uoms: (Option & { isIntegerOnly?: boolean })[];
  taxCodes: Option[];
  terms: Option[];
  termsTemplates: Option[];
  priceLists: Option[];
  withholding: Option[];
  accounts: Option[];
  users: Option[];
  items: SalesItemOpt[];
  quotations: Option[];
  orders: SalesReference[];
  deliveries: SalesReference[];
  deliveryRows: Row[];
  invoices: SalesReference[];
  bills: Option[];
  branchName: Record<string, string>;
  customerName: Record<string, string>;
  warehouseName: Record<string, string>;
  itemById: Record<string, SalesItemOpt>;
  bankName: Record<string, string>;
};

export type SalesCol = {
  key: string;
  label: string;
  kind: "item" | "uom" | "qty" | "price" | "text" | "date" | "select";
  options?: (o: SalesOpts, header: Dict, ctx: SalesCtx) => Option[];
  width?: string;
};

export type SalesDocAction = {
  key: string;
  label: string;
  needsReason?: boolean;
  /** Hak yang dibutuhkan; tanpa hak, tombol disembunyikan. */
  perm?: "create" | "post";
  idempotent?: boolean;
  path: string;
  extraFields?: Field[];
  body?: (doc: Row, values: Dict, version: number) => unknown;
};

export type SalesDocConfig = {
  slug: string;
  route: string;
  title: string;
  listPath: string;
  apiBase: string;
  header: (o: SalesOpts, ctx: SalesCtx) => Field[];
  columns: SalesCol[];
  lineToApi?: (row: Dict, o: SalesOpts, header: Dict, ctx: SalesCtx) => Record<string, unknown>;
  buildBody?: (header: Dict, o: SalesOpts, doc?: Row) => Record<string, unknown>;
  actions?: (doc: Row, o: SalesOpts) => SalesDocAction[];
  print?: string;
  proforma?: boolean;
  hasLineAllocations?: boolean;
  emptyRow?: () => Dict;
};

export type SalesDocPerms = { view: string[]; create: string; post: string; cancel: string };

const soPerms: SalesDocPerms = {
  view: ["sales_orders:view"],
  create: "sales_orders:create",
  post: "sales_orders:post",
  cancel: "sales_orders:cancel",
};
const dnPerms: SalesDocPerms = {
  view: ["delivery_notes:view"],
  create: "delivery_notes:create",
  post: "delivery_notes:post",
  cancel: "delivery_notes:cancel",
};
const invPayPerms: SalesDocPerms = {
  view: ["invoices_payments:view"],
  create: "invoices_payments:create",
  post: "invoices_payments:post",
  cancel: "invoices_payments:cancel",
};
const stockPerms: SalesDocPerms = {
  view: ["inventory:view"],
  create: "inventory:create",
  post: "inventory:post",
  cancel: "inventory:cancel",
};

export const salesDocPerms: Record<string, SalesDocPerms> = {
  quotations: soPerms,
  "sales-orders": soPerms,
  "delivery-notes": dnPerms,
  "sales-invoices": invPayPerms,
  "customer-receipts": invPayPerms,
  "sales-returns": dnPerms,
  "credit-notes": invPayPerms,
  "ar-ap-offsets": invPayPerms,
  "stock-disposals": stockPerms,
};

function listOf<T = Row>(res: { data?: T[] }): T[] {
  return Array.isArray(res.data) ? res.data : [];
}


export async function loadSalesOpts(branchList?: { id: string; name: string }[], permissions?: string[], salesRole = false): Promise<SalesOpts> {
  const allow = (...requested: string[]) => !permissions || requested.some((permission) => permissions.includes(permission));
  const lookup = <T,>(path: string, allowed: boolean) => allowed
    ? api<{ data: T[] }>(path).then(listOf).catch(() => [] as T[]) : Promise.resolve([] as T[]);
  const [
    branchRes, parties, warehouses, banks, uoms, taxCodes, terms, termsTemplates,
    priceLists, withholding, accounts, users, items, quotations, orders, deliveries,
    invoices, bills,
  ] = await Promise.all([
    branchList ? Promise.resolve(branchList) : api<{ data: { id: string; name: string }[] }>("/branches").then(listOf).catch(() => []),
    loadAll<Row>("/parties?active=true").catch((): Row[] => []),
    api<{ data: { id: string; name: string; type?: string; branchId?: string; active?: boolean }[] }>("/warehouses?active=true").then(listOf).catch(() => []),
    lookup<{ id: string; name: string; branchId: string }>("/bank-accounts", allow("invoices_payments:view", "accounting:view")),
    api<{ data: { id: string; name: string; isIntegerOnly?: boolean }[] }>("/uoms").then(listOf).catch(() => []),
    api<{ data: { id: string; code: string; name: string }[] }>("/tax-codes").then(listOf).catch(() => []),
    api<{ data: { id: string; name: string }[] }>("/payment-terms").then(listOf).catch(() => []),
    lookup<{ id: string; name: string }>("/terms-templates", allow("documents:view")),
    api<{ data: { id: string; code: string; name: string }[] }>("/price-lists").then(listOf).catch(() => []),
    lookup<{ id: string; code: string; name: string; ratePercent?: string }>("/withholding-types", allow("tax:view", "accounting:view", "invoices_payments:view")),
    api<{ data: { id: string; code: string; name: string }[] }>("/accounts").then(listOf).catch(() => []),
    api<{ data: { id: string; name: string }[] }>("/salespeople").then(listOf).catch(() => []),
    loadAll<Row>("/items").catch((): Row[] => []),
    allow("sales_orders:view") ? loadAll<Row>("/quotations?status=posted").catch(() => []) : [],
    allow("sales_orders:view") ? loadAll<Row>("/sales-orders?status=posted").catch(() => []) : [],
    allow("deliveries:view") ? loadAll<Row>("/delivery-notes?status=posted").catch((): Row[] => []) : [],
    allow("invoices_payments:view") ? loadAll<Row>("/sales-invoices?status=posted").catch(() => []) : [],
    !salesRole && allow("invoices_payments:view") ? loadAll<Row>("/vendor-bills?status=posted").catch(() => []) : [],
  ]);

  const branchName: Record<string, string> = {};
  const branches = branchRes.map((b) => {
    branchName[b.id] = b.name;
    return { value: b.id, label: b.name };
  });

  const customerName: Record<string, string> = {};
  const allParties: Option[] = [];
  const customers: SalesReference[] = [];
  for (const p of parties) {
    const id = String(p.id ?? "");
    const name = String(p.name ?? "Kontak");
    customerName[id] = name;
    allParties.push({ value: id, label: name });
    if (p.isCustomer !== false) customers.push({ value: id, label: name, branchId: p.branchId ? String(p.branchId) : undefined });
  }

  const warehouseName: Record<string, string> = {};
  const warehouseOpts = warehouses.filter((warehouse) => warehouse.active !== false && warehouse.type !== "transit").map((w) => {
    warehouseName[w.id] = w.name;
    return { value: w.id, label: w.name, branchId: w.branchId };
  });

  const bankName: Record<string, string> = {};
  const bankOpts = banks.map((b) => {
    bankName[b.id] = b.name;
    return { value: b.id, label: b.name };
  });

  const itemById: Record<string, SalesItemOpt> = {};
  const itemList: SalesItemOpt[] = items.map((r) => {
    const item: SalesItemOpt = {
      id: String(r.id ?? ""),
      code: String(r.sku ?? r.code ?? ""),
      name: String(r.name ?? ""),
      itemType: String(r.itemType ?? "stock"),
      baseUomId: String(r.baseUomId ?? ""),
      hasBatch: Boolean(r.hasBatch),
      hasSerial: Boolean(r.hasSerial),
    };
    itemById[item.id] = item;
    return item;
  });

  // ID database tidak pernah ditampilkan: dokumen tanpa nomor disebut Draf.
  const docOpt = (r: Row, noKey = "docNumber"): SalesReference => ({
    value: String(r.id ?? ""),
    branchId: r.branchId ? String(r.branchId) : undefined,
    customerId: r.customerId ? String(r.customerId) : undefined,
    label: [String(r[noKey] || r.number || "Draf"), String(r.customerName ?? "")].filter(Boolean).join(" — "),
  });

  return {
    branches,
    customers,
    parties: allParties,
    warehouses: warehouseOpts,
    banks: bankOpts,
    uoms: uoms.map((u) => ({ value: u.id, label: u.name, isIntegerOnly: u.isIntegerOnly })),
    taxCodes: taxCodes.map((t) => ({ value: t.id, label: taxChoiceLabel(t.code, t.name) })),
    terms: terms.map((t) => ({ value: t.id, label: t.name })),
    termsTemplates: termsTemplates.map((t) => ({ value: t.id, label: t.name })),
    priceLists: priceLists.map((pl) => ({ value: pl.id, label: `${pl.code} — ${pl.name}` })),
    withholding: withholding.map((w) => ({
      value: w.id,
      label: w.ratePercent ? `${w.code} — ${w.name} (${w.ratePercent}%)` : `${w.code} — ${w.name}`,
    })),
    accounts: accounts.map((a) => ({ value: a.id, label: `${a.code} — ${a.name}` })),
    users: users.map((u) => ({ value: u.id, label: u.name })),
    items: itemList,
    quotations: quotations.map((q) => docOpt(q)),
    orders: orders.map((o) => docOpt(o)),
    deliveries: deliveries.map((d) => docOpt(d)),
    deliveryRows: deliveries,
    invoices: invoices.map((i) => ({
      ...docOpt(i),
      outstandingAmount: String(i.outstandingAmount ?? "0"),
      label: `${String(i.docNumber || "Draf")}${i.outstandingAmount ? ` (sisa ${formatDecimal(String(i.outstandingAmount))})` : ""}`,
    })),
    bills: bills.map((b) => ({
      ...docOpt(b, "vendorBillNo"),
      label: [
        String(b.number || b.vendorBillNo || "Draf"),
        b.number && b.vendorBillNo && b.vendorBillNo !== b.number ? `(${String(b.vendorBillNo)})` : "",
        b.outstandingAmount !== undefined && b.outstandingAmount !== "" ? `· sisa ${formatDecimal(String(b.outstandingAmount))}` : "",
      ].filter(Boolean).join(" "),
    })),
    branchName,
    customerName,
    warehouseName,
    itemById,
    bankName,
  };
}

const branchField = (o: SalesOpts): Field => ({
  name: "branchId", label: "Cabang", kind: "select", options: o.branches, required: true,
});
const customerField = (o: SalesOpts): Field => ({
  name: "customerId", label: "Pelanggan", kind: "select", options: o.customers, required: true,
});
const docDateField = (label = "Tanggal dokumen"): Field => ({
  name: "docDate", label, kind: "date", required: true, value: today(),
});
const postingDateField = (): Field => ({
  name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: today(),
});
const itemCol: SalesCol = { key: "itemId", label: "Barang", kind: "item", width: "240px" };
const uomCol: SalesCol = { key: "uomId", label: "Satuan", kind: "uom", width: "120px" };
const whCol: SalesCol = { key: "warehouseId", label: "Gudang", kind: "select", options: (o, h) => o.warehouses.filter((warehouse) => warehouse.branchId === h.branchId), width: "160px" };
const taxCol: SalesCol = { key: "taxCodeId", label: "Pajak", kind: "select", options: (o) => o.taxCodes, width: "150px" };

const salesLineBase = (row: Dict, o: SalesOpts) => {
  const item = o.itemById[row.itemId];
  return {
    itemId: row.itemId,
    uomId: row.uomId || item?.baseUomId || "",
    warehouseId: row.warehouseId || "",
    qty: row.qty || "0",
    unitPrice: row.unitPrice || "0.00",
    discountPercent: row.discountPercent || "0",
    discountAmount: row.discountAmount || "0.00",
    taxCodeId: row.taxCodeId || "",
    deliveryDate: row.deliveryDate || "",
    notes: row.notes || "",
  };
};

function parseAllocations(row: Dict, factor = "1"): Record<string, unknown>[] {
  const out: Record<string, unknown>[] = [];
  if (row.batchNo || row.serialNo) {
    out.push({
      batchNo: row.batchNo || "",
      serialNo: row.serialNo || "",
      baseQty: mulDecimal(row.qty || "0", factor, 6),
      mfgDate: row.mfgDate || undefined,
      expiryDate: row.expiryDate || undefined,
      overrideReason: row.overrideReason || "",
    });
  }
  return out;
}

export const salesDocConfigs: Record<string, SalesDocConfig> = {
  quotations: {
    slug: "quotations",
    route: "quotations",
    title: "Penawaran",
    listPath: "/sales/quotations",
    apiBase: "/quotations",
    print: "/quotations/:id/print",
    header: (o, ctx) => [
      branchField(o),
      customerField(o),
      docDateField(),
      { name: "validUntil", label: "Berlaku sampai", kind: "date" },
      { name: "priceListId", label: "Daftar harga", kind: "select", options: o.priceLists },
      { name: "paymentTermId", label: "Termin pembayaran", kind: "select", options: o.terms },
      { name: "salespersonId", label: "Sales", kind: "select", options: o.users },
      { name: "billingAddressId", label: "Alamat tagih", kind: "select", options: ctx.addresses },
      { name: "shippingAddressId", label: "Alamat kirim", kind: "select", options: ctx.addresses },
      { name: "termsTemplateId", label: "Template syarat", kind: "select", options: o.termsTemplates },
      { name: "docDiscountPercent", label: "Diskon dokumen %", kind: "decimal" },
      { name: "docDiscountAmount", label: "Diskon dokumen Rp", kind: "decimal" },
      { name: "notes", label: "Catatan", kind: "textarea" },
    ],
    columns: [
      itemCol,
      uomCol,
      whCol,
      { key: "qty", label: "Jumlah", kind: "qty", width: "100px" },
      { key: "unitPrice", label: "Harga", kind: "price", width: "130px" },
      { key: "discountPercent", label: "Disk %", kind: "qty", width: "90px" },
      taxCol,
    ],
    lineToApi: (row, o) => salesLineBase(row, o),
    actions: () => [
      {
        key: "outcome",
        label: "Ubah hasil penawaran",
        perm: "create",
        path: "/status",
        needsReason: false,
        extraFields: [
          {
            name: "outcome",
            label: "Hasil",
            kind: "select",
            required: true,
            options: [
              { value: "menang", label: "Menang" },
              { value: "kalah", label: "Kalah" },
              { value: "kedaluwarsa", label: "Kedaluwarsa" },
            ],
          },
          { name: "reason", label: "Alasan (wajib bila kalah)", kind: "textarea" },
        ],
        body: (_doc, values, version) => ({ version, outcome: values.outcome, reason: values.reason || "" }),
      },
      {
        key: "to-order",
        label: "Konversi ke pesanan",
        perm: "create",
        path: "/to-order",
        idempotent: true,
        body: (_doc, _values, version) => ({ version }),
      },
    ],
  },

  "sales-orders": {
    slug: "sales-orders",
    route: "orders",
    title: "Pesanan Penjualan",
    listPath: "/sales/orders",
    apiBase: "/sales-orders",
    print: "/sales-orders/:id/print",
    proforma: true,
    header: (o, ctx) => [
      branchField(o),
      customerField(o),
      docDateField(),
      { name: "deliveryDate", label: "Tanggal kirim", kind: "date" },
      { name: "priceListId", label: "Daftar harga", kind: "select", options: o.priceLists },
      { name: "paymentTermId", label: "Termin pembayaran", kind: "select", options: o.terms },
      { name: "salespersonId", label: "Sales", kind: "select", options: o.users },
      { name: "billingAddressId", label: "Alamat tagih", kind: "select", options: ctx.addresses },
      { name: "shippingAddressId", label: "Alamat kirim", kind: "select", options: ctx.addresses },
      { name: "termsTemplateId", label: "Template syarat", kind: "select", options: o.termsTemplates },
      { name: "docDiscountPercent", label: "Diskon dokumen %", kind: "decimal" },
      { name: "docDiscountAmount", label: "Diskon dokumen Rp", kind: "decimal" },
      { name: "overrideCreditReason", label: "Alasan override limit kredit", kind: "text" },
      { name: "overrideDiscountReason", label: "Alasan override diskon", kind: "text" },
      { name: "overridePriceReason", label: "Alasan override harga", kind: "text" },
      { name: "notes", label: "Catatan", kind: "textarea" },
    ],
    columns: [
      itemCol,
      whCol,
      uomCol,
      { key: "qty", label: "Jumlah", kind: "qty", width: "95px" },
      { key: "unitPrice", label: "Harga", kind: "price", width: "130px" },
      { key: "discountPercent", label: "Disk %", kind: "qty", width: "85px" },
      taxCol,
      { key: "deliveryDate", label: "Tgl kirim", kind: "date", width: "140px" },
    ],
    lineToApi: (row, o) => salesLineBase(row, o),
    actions: (doc) => [
      {
        key: "hold",
        label: doc.isHeld ? "Lepas tahan pesanan" : "Tahan pesanan",
        perm: "post",
        path: "/hold",
        needsReason: true,
        body: (_d, values, version) => ({ version, hold: !doc.isHeld, reason: values.reason || "" }),
      },
      {
        key: "short-close",
        label: "Tutup sisa (short-close)",
        perm: "post",
        path: "/short-close",
        needsReason: true,
        body: (_d, values, version) => ({ version, reason: values.reason || "" }),
      },
      {
        key: "reopen",
        label: "Buka kembali pesanan",
        perm: "post",
        path: "/reopen",
        needsReason: true,
        body: (_d, values, version) => ({ version, reason: values.reason || "" }),
      },
      {
        key: "copy",
        label: "Salin jadi draf baru",
        perm: "create",
        path: "/copy",
        idempotent: true,
        body: (_d, _v, version) => ({ version }),
      },
    ],
  },

  "delivery-notes": {
    slug: "delivery-notes",
    route: "deliveries",
    title: "Surat Jalan",
    listPath: "/sales/deliveries",
    apiBase: "/delivery-notes",
    print: "/delivery-notes/:id/print",
    hasLineAllocations: true,
    header: (o, ctx) => [
      branchField(o),
      customerField(o),
      { name: "salesOrderId", label: "Pesanan penjualan", kind: "select", options: o.orders },
      docDateField(),
      postingDateField(),
      { name: "shippingAddressId", label: "Alamat kirim", kind: "select", options: ctx.addresses },
      { name: "notes", label: "Catatan", kind: "textarea" },
    ],
    columns: [
      { key: "salesOrderLineId", label: "Baris SO", kind: "select", options: (_o, _h, ctx) => ctx.orderLines.map((l) => ({ value: l.id, label: l.label })), width: "220px" },
      itemCol,
      whCol,
      uomCol,
      { key: "qty", label: "Jumlah", kind: "qty", width: "95px" },
      { key: "batchNo", label: "Batch", kind: "text", width: "130px" },
      { key: "serialNo", label: "Seri", kind: "text", width: "130px" },
      { key: "overrideReason", label: "Alasan ganti batch", kind: "text", width: "150px" },
    ],
    lineToApi: (row, o) => {
      const item = o.itemById[row.itemId];
      return {
        salesOrderLineId: row.salesOrderLineId || "",
        itemId: row.itemId,
        warehouseId: row.warehouseId || "",
        uomId: row.uomId || item?.baseUomId || "",
        qty: row.qty || "0",
        allocations: parseAllocations(row),
      };
    },
    actions: () => [
      {
        key: "mark-received",
        label: "Tandai diterima pelanggan",
        path: "/mark-received",
        extraFields: [
          { name: "receivedAt", label: "Tanggal diterima", kind: "date", required: true, value: today() },
          { name: "receiverName", label: "Nama penerima", kind: "text", required: true },
          { name: "notes", label: "Catatan", kind: "textarea" },
        ],
        body: (_d, values, version) => ({
          version,
          receivedAt: values.receivedAt || today(),
          receiverName: values.receiverName || "",
          notes: values.notes || "",
        }),
      },
    ],
  },

  "sales-invoices": {
    slug: "sales-invoices",
    route: "invoices",
    title: "Faktur Penjualan",
    listPath: "/sales/invoices",
    apiBase: "/sales-invoices",
    print: "/sales-invoices/:id/print",
    header: (o, ctx) => [
      branchField(o),
      customerField(o),
      docDateField(),
      postingDateField(),
      { name: "salesOrderId", label: "Pesanan penjualan", kind: "select", options: o.orders },
      { name: "paymentTermId", label: "Termin pembayaran", kind: "select", options: o.terms },
      { name: "salespersonId", label: "Sales", kind: "select", options: o.users },
      { name: "billingAddressId", label: "Alamat tagih", kind: "select", options: ctx.addresses },
      { name: "shippingAddressId", label: "Alamat kirim", kind: "select", options: ctx.addresses },
      { name: "withholdingTypeId", label: "Potongan PPh", kind: "select", options: o.withholding },
      { name: "updateStock", label: "Perbarui stok langsung", kind: "check" },
      { name: "docDiscountPercent", label: "Diskon dokumen %", kind: "decimal" },
      { name: "docDiscountAmount", label: "Diskon dokumen Rp", kind: "decimal" },
      { name: "priceOverrideReason", label: "Alasan perubahan harga", kind: "text" },
      { name: "notes", label: "Catatan", kind: "textarea" },
    ],
    columns: [
      itemCol,
      whCol,
      uomCol,
      { key: "qty", label: "Jumlah", kind: "qty", width: "90px" },
      { key: "unitPrice", label: "Harga", kind: "price", width: "125px" },
      { key: "discountPercent", label: "Disk %", kind: "qty", width: "80px" },
      taxCol,
      { key: "servicePeriodStart", label: "Mulai layanan", kind: "date", width: "135px" },
      { key: "servicePeriodEnd", label: "Akhir layanan", kind: "date", width: "135px" },
      { key: "batchNo", label: "Batch", kind: "text", width: "120px" },
    ],
    lineToApi: (row, o) => ({
      ...salesLineBase(row, o),
      salesOrderLineId: row.salesOrderLineId || "",
      deliveryNoteLineId: row.deliveryNoteLineId || "",
      servicePeriodStart: row.servicePeriodStart || "",
      servicePeriodEnd: row.servicePeriodEnd || "",
      allocations: parseAllocations(row),
    }),
    buildBody: (header) => ({
      ...header,
      updateStock: header.updateStock === "true",
      deliveryNoteIds: header.deliveryNoteIds ? header.deliveryNoteIds.split(",").map((s) => s.trim()).filter(Boolean) : [],
    }),
    actions: (doc) => [
      {
        key: "hold",
        label: doc.paymentHold ? "Lepas tahan faktur" : "Tahan faktur",
        path: "/hold",
        needsReason: true,
        body: (_d, values, version) => ({ version, hold: !doc.paymentHold, reason: values.reason || "" }),
      },
    ],
  },

  "customer-receipts": {
    slug: "customer-receipts",
    route: "receipts",
    title: "Pembayaran Pelanggan",
    listPath: "/sales/receipts",
    apiBase: "/customer-receipts",
    print: "/customer-receipts/:id/print",
    header: (o) => [
      branchField(o),
      customerField(o),
      docDateField(),
      postingDateField(),
      {
        name: "kind",
        label: "Jenis",
        kind: "select",
        required: true,
        value: "receipt",
        options: [
          { value: "receipt", label: "Pembayaran faktur" },
          { value: "advance", label: "Uang muka pelanggan" },
        ],
      },
      { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", options: o.banks, required: true },
      { name: "amount", label: "Jumlah diterima (kotor)", kind: "decimal", required: true },
      { name: "invoiceId", label: "Faktur tujuan (opsional)", kind: "select", options: o.invoices },
      { name: "allocationAmount", label: "Dialokasikan ke faktur (kosong = seluruhnya)", kind: "decimal" },
      { name: "pphAmount", label: "Potongan PPh", kind: "decimal" },
      { name: "withholdingTypeId", label: "Jenis PPh", kind: "select", options: o.withholding },
      { name: "slipNo", label: "Nomor bukti potong", kind: "text" },
      { name: "slipDate", label: "Tanggal bukti potong", kind: "date" },
      { name: "bankFeeAmount", label: "Biaya bank / MDR", kind: "decimal" },
      { name: "bankFeeAccountId", label: "Akun biaya bank", kind: "select", options: o.accounts },
      { name: "roundingAmount", label: "Pembulatan / selisih", kind: "decimal" },
      { name: "roundingAccountId", label: "Akun pembulatan", kind: "select", options: o.accounts },
      { name: "notes", label: "Catatan", kind: "textarea" },
    ],
    columns: [],
    buildBody: (header, _o, doc) => ({
      branchId: header.branchId,
      customerId: header.customerId,
      referenceNo: header.referenceNo || "",
      docDate: header.docDate,
      postingDate: header.postingDate,
      kind: header.kind || "receipt",
      bankAccountId: header.bankAccountId,
      amount: header.amount || "0.00",
      notes: header.notes || "",
      deductions: mergeReceiptDeductions(buildReceiptDeductions({
        pphAmount: header.pphAmount,
        withholdingTypeId: header.withholdingTypeId,
        slipNo: header.slipNo,
        slipDate: header.slipDate,
        bankFeeAmount: header.bankFeeAmount,
        bankFeeAccountId: header.bankFeeAccountId,
        roundingAmount: header.roundingAmount,
        roundingAccountId: header.roundingAccountId,
      }), doc),
      allocations: receiptAllocations(header, doc),
    }),
  },

  "sales-returns": {
    slug: "sales-returns",
    route: "returns",
    title: "Retur Penjualan",
    listPath: "/sales/returns",
    apiBase: "/sales-returns",
    print: "/sales-returns/:id/print",
    header: (o) => [
      branchField(o),
      customerField(o),
      { name: "deliveryNoteId", label: "Surat jalan asal", kind: "select", options: o.deliveries },
      { name: "salesInvoiceId", label: "Faktur asal", kind: "select", options: o.invoices },
      { name: "warehouseId", label: "Gudang retur (default karantina)", kind: "select", options: o.warehouses },
      docDateField(),
      postingDateField(),
      { name: "reopenOrder", label: "Buka kembali sisa pesanan", kind: "check" },
      { name: "reason", label: "Alasan retur", kind: "textarea", required: true },
    ],
    columns: [
      { key: "deliveryNoteLineId", label: "Baris surat jalan", kind: "select", options: (_o, _h, ctx) => ctx.deliveryLines.map((l) => ({ value: l.id, label: l.label })), width: "220px" },
      itemCol,
      uomCol,
      { key: "qty", label: "Jumlah retur", kind: "qty", width: "100px" },
      { key: "batchNo", label: "Batch", kind: "text", width: "130px" },
      { key: "mfgDate", label: "Tanggal produksi", kind: "date", width: "132px" },
      { key: "expiryDate", label: "Kedaluwarsa", kind: "date", width: "132px" },
      { key: "serialNo", label: "Seri (pisahkan dengan koma)", kind: "text", width: "170px" },
    ],
    lineToApi: (row, o, _header, ctx) => {
      const source = ctx.deliveryLines.find((line) => line.id === row.deliveryNoteLineId);
      const itemId = row.itemId || source?.itemId || "";
      const item = o.itemById[itemId];
      const batchNo = row.batchNo?.trim();
      const serialNos = [...new Set((row.serialNo || "").split(",").map((serial) => serial.trim()).filter(Boolean))];
      const batchId = batchNo ? source?.allocations?.find((allocation) => allocation.batchNo === batchNo)?.batchId : undefined;
      const selectedSerials = serialNos.map((serial) => source?.allocations?.find((allocation) =>
        allocation.serialNo === serial && (!batchNo || allocation.batchNo === batchNo)));
      if (source?.allocations?.length && ((batchNo && !batchId) || selectedSerials.some((allocation) => !allocation?.serialId))) {
        throw new Error("Pilih batch dan nomor seri yang tercatat pada baris surat jalan.");
      }
      const serialIds = selectedSerials.flatMap((allocation) => allocation?.serialId ? [allocation.serialId] : []);
      const allocations = serialIds.length ? selectedSerials.map((allocation) => ({
        batchId: allocation?.batchId, serialId: allocation?.serialId, baseQty: allocation?.baseQty || "1",
      })) : parseAllocations(row, source?.conversionFactor).map((allocation) => ({ ...allocation, batchId }));
      return {
        deliveryNoteLineId: row.deliveryNoteLineId || "",
        salesInvoiceLineId: row.salesInvoiceLineId || "",
        itemId,
        uomId: row.uomId || source?.uomId || (row.deliveryNoteLineId ? "" : item?.baseUomId || ""),
        qty: row.qty || "0",
        batchId,
        serialIds: serialIds.length ? serialIds : undefined,
        allocations,
      };
    },
    buildBody: (header) => ({
      ...header,
      reopenOrder: header.reopenOrder === "true",
    }),
  },

  "credit-notes": {
    slug: "credit-notes",
    route: "credit-notes",
    title: "Nota Kredit & Debit",
    listPath: "/sales/credit-notes",
    apiBase: "/credit-notes",
    print: "/credit-notes/:id/print",
    header: (o) => [
      branchField(o),
      customerField(o),
      { name: "salesInvoiceId", label: "Faktur asal", kind: "select", options: o.invoices },
      {
        name: "direction",
        label: "Arah",
        kind: "select",
        required: true,
        value: "credit",
        options: [
          { value: "credit", label: "Nota Kredit (mengurangi piutang)" },
          { value: "debit", label: "Nota Debit (menambah piutang)" },
        ],
      },
      {
        name: "kind",
        label: "Jenis",
        kind: "select",
        required: true,
        value: "price_adjustment",
        options: [
          { value: "return", label: "Retur barang" },
          { value: "price_adjustment", label: "Koreksi harga (tanpa stok)" },
        ],
      },
      docDateField(),
      postingDateField(),
      { name: "reason", label: "Alasan", kind: "textarea", required: true },
    ],
    columns: [
      { key: "description", label: "Uraian", kind: "text", width: "260px" },
      { key: "qty", label: "Jumlah", kind: "qty", width: "100px" },
      { key: "unitPrice", label: "Harga", kind: "price", width: "130px" },
      taxCol,
    ],
    lineToApi: (row) => ({
      description: row.description || "",
      qty: row.qty || "1",
      unitPrice: row.unitPrice || "0.00",
      taxCodeId: row.taxCodeId || "",
    }),
  },

  "ar-ap-offsets": {
    slug: "ar-ap-offsets",
    route: "offsets",
    title: "Kompensasi & Selisih Kecil",
    listPath: "/sales/offsets",
    apiBase: "/ar-ap-offsets",
    header: (o) => [
      branchField(o),
      {
        name: "kind",
        label: "Jenis",
        kind: "select",
        required: true,
        value: "offset",
        options: [
          { value: "offset", label: "Kompensasi piutang-utang" },
          { value: "small_diff", label: "Hapus selisih kecil" },
        ],
      },
      { name: "partyId", label: "Kontak", kind: "select", options: o.parties, required: true },
      postingDateField(),
      { name: "amount", label: "Nominal", kind: "decimal", required: true },
      { name: "arDocId", label: "Faktur piutang", kind: "select", options: o.invoices },
      { name: "apDocId", label: "Tagihan utang", kind: "select", options: o.bills },
      { name: "writeOffAccountId", label: "Akun selisih kecil", kind: "select", options: o.accounts },
      { name: "reason", label: "Alasan", kind: "textarea", required: true },
    ],
    columns: [],
    buildBody: (header) => ({
      branchId: header.branchId,
      kind: header.kind || "offset",
      partyId: header.partyId,
      postingDate: header.postingDate,
      amount: header.amount || "0.00",
      arDocId: header.arDocId || "",
      apDocId: header.apDocId || "",
      writeOffAccountId: header.writeOffAccountId || "",
      reason: header.reason || "",
    }),
  },

  "stock-disposals": {
    slug: "stock-disposals",
    route: "disposals",
    title: "Pemusnahan Stok",
    listPath: "/sales/disposals",
    apiBase: "/stock-disposals",
    header: (o) => [
      branchField(o),
      postingDateField(),
      { name: "reason", label: "Alasan pemusnahan", kind: "textarea", required: true },
    ],
    columns: [
      itemCol,
      whCol,
      uomCol,
      { key: "qty", label: "Jumlah", kind: "qty", width: "100px" },
      { key: "batchNo", label: "Batch", kind: "text", width: "130px" },
      { key: "serialNo", label: "Seri", kind: "text", width: "130px" },
    ],
    lineToApi: (row, o) => {
      const item = o.itemById[row.itemId];
      return {
        itemId: row.itemId,
        warehouseId: row.warehouseId || "",
        uomId: row.uomId || item?.baseUomId || "",
        qty: row.qty || "0",
        allocations: parseAllocations(row),
      };
    },
  },
};

export function isNonZeroAmount(value?: string | null): boolean {
  return !isZeroDecimal(value);
}
