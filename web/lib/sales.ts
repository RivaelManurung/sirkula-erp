// Pure helpers for F3 sales/receivables payloads (no React, no floats).

export const RECEIPT_BANK_FEE_ACCOUNT_ID = "acc-5-9000";

export type ReceiptDeductionBody = {
  type: "pph" | "bank_fee" | "rounding" | "other";
  amount: string;
  withholdingTypeId?: string;
  accountId?: string;
  slipNo?: string;
  slipDate?: string;
};

export type ReceiptAllocationBody = {
  invoiceId: string;
  amount: string;
};

export function isZeroDecimal(value?: string | null): boolean {
  if (value === undefined || value === null) return true;
  const trimmed = value.trim();
  if (trimmed === "") return true;
  return /^-?0(?:\.0+)?$/.test(trimmed);
}

export function buildReceiptDeductions(input: {
  pphAmount?: string;
  withholdingTypeId?: string;
  slipNo?: string;
  slipDate?: string;
  bankFeeAmount?: string;
  bankFeeAccountId?: string;
  roundingAmount?: string;
  roundingAccountId?: string;
}): ReceiptDeductionBody[] {
  const out: ReceiptDeductionBody[] = [];
  if (!isZeroDecimal(input.pphAmount)) {
    out.push({
      type: "pph",
      amount: String(input.pphAmount).trim(),
      withholdingTypeId: input.withholdingTypeId || "",
      slipNo: input.slipNo || "",
      slipDate: input.slipDate || "",
    });
  }
  if (!isZeroDecimal(input.bankFeeAmount)) {
    out.push({
      type: "bank_fee",
      amount: String(input.bankFeeAmount).trim(),
      accountId: input.bankFeeAccountId || RECEIPT_BANK_FEE_ACCOUNT_ID,
    });
  }
  if (!isZeroDecimal(input.roundingAmount)) {
    out.push({
      type: "rounding",
      amount: String(input.roundingAmount).trim(),
      accountId: input.roundingAccountId || "",
    });
  }
  return out;
}

export function buildReceiptAllocations(
  kind: string | undefined,
  invoiceId: string | undefined,
  amount: string | undefined,
): ReceiptAllocationBody[] {
  if (kind === "advance" || !invoiceId || !amount || isZeroDecimal(amount)) return [];
  return [{ invoiceId, amount: amount.trim() }];
}

const salesChainTypes: Record<string, string> = {
  quotations: "quotation",
  "sales-orders": "sales_order",
  "delivery-notes": "delivery_note",
  "sales-invoices": "sales_invoice",
  "customer-receipts": "customer_receipt",
  "sales-returns": "sales_return",
  "credit-notes": "credit_note",
  "stock-disposals": "stock_disposal",
};

export function salesSlugToChainType(slug: string): string | undefined {
  return salesChainTypes[slug];
}

const salesChainRoutes: Record<string, string> = {
  quotation: "/sales/quotations",
  sales_order: "/sales/orders",
  delivery_note: "/sales/deliveries",
  sales_invoice: "/sales/invoices",
  customer_receipt: "/sales/receipts",
  sales_return: "/sales/returns",
  credit_note: "/sales/credit-notes",
  stock_disposal: "/sales/disposals",
  purchase_request: "/pembelian/permintaan",
  purchase_order: "/pembelian/pesanan",
  goods_receipt: "/pembelian/penerimaan",
  vendor_bill: "/pembelian/tagihan",
  payment: "/pembelian/pembayaran",
  purchase_return: "/pembelian/retur",
};

export function salesChainTypeToHref(type: string, id: string): string | undefined {
  const base = salesChainRoutes[type];
  return base ? `${base}/${encodeURIComponent(id)}` : undefined;
}

export const salesStatusLabels: Record<string, string> = {
  draft: "Draft",
  pending_approval: "Menunggu persetujuan",
  approved: "Disetujui",
  posted: "Diposting",
  cancelled: "Dibatalkan",
  belum: "Belum",
  sebagian: "Sebagian",
  penuh: "Penuh",
  ditutup: "Ditutup",
  lunas: "Lunas",
  terbuka: "Terbuka",
  menang: "Menang",
  kalah: "Kalah",
  kedaluwarsa: "Kedaluwarsa",
  aktif: "Aktif",
  dilepas: "Dilepas",
  terpenuhi: "Terpenuhi",
  tersedia: "Tersedia",
  ditahan: "Ditahan",
  ditolak: "Ditolak",
};

export const salesDocRouteMap: Record<string, string> = {
  quotations: "quotations",
  orders: "sales-orders",
  deliveries: "delivery-notes",
  invoices: "sales-invoices",
  receipts: "customer-receipts",
  returns: "sales-returns",
  "credit-notes": "credit-notes",
  offsets: "ar-ap-offsets",
  disposals: "stock-disposals",
};

export const salesApiSlugToRoute: Record<string, string> = Object.fromEntries(
  Object.entries(salesDocRouteMap).map(([route, slug]) => [slug, route]),
);
