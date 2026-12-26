// Pure helpers for F2 purchasing/payment payloads (no React, no floats).

export const BANK_FEE_ACCOUNT_ID = "acc-5-9000";

export function isZeroDecimalString(value?: string | null): boolean {
  if (value === undefined || value === null) return true;
  const trimmed = value.trim();
  if (trimmed === "") return true;
  return /^-?0(?:\.0+)?$/.test(trimmed);
}

const ZERO = BigInt(0);
const ONE = BigInt(1);
const TEN = BigInt(10);

function parseDec(value: string): { scaled: bigint; scale: number } {
  const m = /^(-?)(\d+)(?:\.(\d+))?$/.exec((value || "0").trim());
  if (!m) return { scaled: ZERO, scale: 0 };
  const frac = m[3] ?? "";
  const raw = BigInt(m[2] + frac);
  return { scaled: m[1] === "-" ? -raw : raw, scale: frac.length };
}

function pow10(n: number): bigint {
  let r = ONE;
  for (let i = 0; i < n; i++) r *= TEN;
  return r;
}

export function remainingQtyString(qty: string, factor = "1", used = "0"): string {
  const a = parseDec(qty || "0");
  const b = parseDec(factor || "1");
  const u = parseDec(used || "0");
  const prodScale = a.scale + b.scale;
  const scale = Math.max(prodScale, u.scale);
  const prod = a.scaled * b.scaled * pow10(scale - prodScale);
  const usedScaled = u.scaled * pow10(scale - u.scale);
  const diff = prod - usedScaled;
  const neg = diff < ZERO;
  const digits = (neg ? -diff : diff).toString().padStart(scale + 1, "0");
  const out = scale === 0 ? digits : `${digits.slice(0, digits.length - scale)}.${digits.slice(digits.length - scale)}`;
  const trimmed = out.replace(/(\.\d*?[1-9])0+$/, "$1").replace(/\.0+$/, "");
  return neg && trimmed !== "0" ? `-${trimmed}` : trimmed;
}

const chainTypes: Record<string, string> = {
  "purchase-requests": "purchase_request",
  "purchase-orders": "purchase_order",
  "goods-receipts": "goods_receipt",
  "vendor-bills": "vendor_bill",
  "payments": "payment",
  "purchase-returns": "purchase_return",
};

export function docSlugToChainType(slug: string): string | undefined {
  return chainTypes[slug];
}

const chainRoutes: Record<string, string> = {
  purchase_request: "permintaan",
  purchase_order: "pesanan",
  goods_receipt: "penerimaan",
  vendor_bill: "tagihan",
  payment: "pembayaran",
  purchase_return: "retur",
  debit_note: "nota-koreksi",
  transfer_request: "permintaan-transfer",
};

export function chainTypeToHref(type: string, id: string): string | undefined {
  const route = chainRoutes[type];
  return route ? `/pembelian/${route}/${encodeURIComponent(id)}` : undefined;
}

export type PaymentDeductionBody = { type: "pph" | "bank_fee"; amount: string; withholdingTypeId?: string; accountId?: string };
export type PaymentAllocationBody = { billId: string; amount: string };

export function buildPaymentDeductions(input: {
  pphAmount?: string;
  withholdingTypeId?: string;
  bankFeeAmount?: string;
  bankFeeAccountId?: string;
}): PaymentDeductionBody[] {
  const out: PaymentDeductionBody[] = [];
  if (!isZeroDecimalString(input.pphAmount)) {
    out.push({ type: "pph", amount: String(input.pphAmount).trim(), withholdingTypeId: input.withholdingTypeId || "" });
  }
  if (!isZeroDecimalString(input.bankFeeAmount)) {
    out.push({ type: "bank_fee", amount: String(input.bankFeeAmount).trim(), accountId: input.bankFeeAccountId || BANK_FEE_ACCOUNT_ID });
  }
  return out;
}

export function buildPaymentAllocations(kind: string | undefined, billId: string | undefined, amount: string | undefined): PaymentAllocationBody[] {
  if (kind === "advance" || !billId || !amount) return [];
  return [{ billId, amount }];
}
