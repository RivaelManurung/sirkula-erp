// Pure helpers for F2 purchasing/payment payloads (no React, no floats).
import { mulDecimal } from "./decimal.ts";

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

type Fields = Record<string, string>;
type Source = Record<string, unknown>;

const present = (values: Source) => Object.fromEntries(Object.entries(values).filter(([, value]) => value !== undefined && value !== null && value !== ""));

/** Field baris yang tidak punya kolom isian, disimpan supaya tidak hilang saat draft disimpan ulang. */
export function keptFields(line: Source, keys: string[]): string {
  return JSON.stringify(present(Object.fromEntries(keys.map((key) => [key, line[key]]))));
}

export function parseJson<T>(raw: string | undefined, fallback: T): T {
  if (!raw) return fallback;
  try { return JSON.parse(raw) as T; } catch { return fallback; }
}

/**
 * Alokasi batch/seri satu baris penerimaan. Data tersimpan dikirim ulang apa adanya
 * (termasuk tanggal produksi); tidak pernah mengarang nomor batch.
 */
export function receiptAllocations(row: Fields, item: { hasBatch: boolean; hasSerial: boolean } | undefined, factor = "1"): Source[] {
  if (!item || (!item.hasBatch && !item.hasSerial)) return [];
  const stored = parseJson<Source[]>(row.allocations, []);
  // Banyak alokasi (mis. satu per nomor seri) tidak diubah lewat tiga kolom ini.
  if (stored.length > 1) return stored.map(present);
  const typed = present({ batchNo: row.batchNo, serialNo: row.serialNo, expiryDate: row.expiryDate });
  if (!Object.keys(typed).length) return [];
  const { batchNo: _batch, serialNo: _serial, expiryDate: _expiry, baseQty, ...rest } = stored[0] ?? {};
  const unchanged = baseQty !== undefined && row.qtyReceived === row.qtyStored;
  return [{ ...present(rest), ...typed, baseQty: unchanged ? baseQty : mulDecimal(row.qtyReceived || "0", factor || "1", 6) }];
}

/** Baris isian pembayaran dari dokumen tersimpan: semua alokasi aktif dan semua potongan. */
export function paymentRows(doc: Source): { rows: Fields[]; charges: Fields[] } {
  const list = (value: unknown) => (Array.isArray(value) ? value as Source[] : []);
  const text = (value: unknown) => value === null || value === undefined ? "" : String(value);
  return {
    rows: list(doc.allocations).filter((a) => a.billId && a.status !== "dilepas")
      .map((a) => ({ billId: text(a.billId), amount: text(a.amount) })),
    charges: list(doc.deductions).map((d) => ({
      type: text(d.type), amount: text(d.amount), withholdingTypeId: text(d.withholdingTypeId),
      accountId: text(d.accountId), description: text(d.description),
    })),
  };
}

export function paymentLines(kind: string | undefined, rows: Fields[], charges: Fields[]) {
  return {
    allocations: kind === "advance" ? [] : rows.filter((r) => r.billId || r.amount).map((r) => ({ billId: r.billId ?? "", amount: r.amount ?? "" })),
    deductions: charges.filter((d) => !isZeroDecimalString(d.amount)).map((d) => present({
      type: d.type || "pph",
      amount: d.amount,
      withholdingTypeId: (d.type || "pph") === "pph" ? d.withholdingTypeId : "",
      // Akun PPh ditentukan API dari jenis PPh.
      accountId: d.type === "bank_fee" ? d.accountId || BANK_FEE_ACCOUNT_ID : d.type === "pph" || !d.type ? "" : d.accountId,
      description: d.description,
    })),
  };
}

/** Qty dasar (6 desimal) menjadi qty dalam satuan baris; "" bila tidak ada sisa. */
export function lineQty(base: string, factor: string): string {
  const b = parseDec(base);
  const f = parseDec(factor || "1");
  if (b.scaled <= ZERO || f.scaled <= ZERO) return "";
  const scaled = (b.scaled * pow10(f.scale + 6)) / (f.scaled * pow10(b.scale));
  const digits = scaled.toString().padStart(7, "0");
  const out = remainingQtyString(`${digits.slice(0, -6)}.${digits.slice(-6)}`);
  return isZeroDecimalString(out) ? "" : out;
}

const str = (value: unknown, fallback = "") => value === null || value === undefined || value === "" ? fallback : String(value);

/** Baris penerimaan dari sisa barang PO yang belum diterima; jasa tidak diterima di gudang. */
export function receiveRows(poLines: Source[]): Fields[] {
  return poLines.flatMap((l) => {
    if (l.itemType === "service") return [];
    const factor = str(l.conversionFactor, "1");
    const qty = lineQty(remainingQtyString(str(l.qty, "0"), factor, str(l.qtyReceived, "0")), factor);
    return qty ? [{ poLineId: str(l.id), qtyReceived: qty, qtyRejected: "", batchNo: "", serialNo: "", expiryDate: "" }] : [];
  });
}

/** Isian baris tagihan yang berasal dari satu baris PO (dan baris penerimaannya bila ada). */
export function billRow(poLine: Source, qty: string, receiptLineId = ""): Fields {
  const price = str(poLine.unitPrice);
  return {
    poLineId: str(poLine.id), receiptLineId, itemId: str(poLine.itemId), uomId: str(poLine.uomId), qty,
    unitPrice: price && remainingQtyString(price), taxCodeId: str(poLine.taxCodeId), accountId: "",
    _keep: keptFields({ discountPercent: poLine.discountPercent }, ["discountPercent"]),
  };
}

/**
 * Baris tagihan dari sisa yang belum ditagih: barang per baris penerimaan (diterima - ditagih - diretur),
 * jasa dari baris PO.
 */
export function billRows(poLines: Source[], receiptLines: Source[]): Fields[] {
  return poLines.flatMap((pl) => {
    const factor = str(pl.conversionFactor, "1");
    if (pl.itemType === "service") {
      const qty = lineQty(remainingQtyString(str(pl.qty, "0"), factor, str(pl.qtyBilled, "0")), factor);
      return qty ? [billRow(pl, qty)] : [];
    }
    return receiptLines.filter((r) => r.poLineId === pl.id && str(r.inspectionStatus, "lulus") === "lulus").flatMap((r) => {
      const unbilled = remainingQtyString(str(r.baseQty, "0"), "1", str(r.qtyBilled, "0"));
      const qty = lineQty(remainingQtyString(unbilled, "1", str(r.qtyReturned, "0")), factor);
      return qty ? [billRow(pl, qty, str(r.id))] : [];
    });
  });
}
