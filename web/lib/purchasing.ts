// Pure helpers for F2 purchasing/payment payloads (no React, no floats).
import { compareDecimal, formatDecimal, mulDecimal, parseIdrQty, sumDecimals } from "./decimal.ts";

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
  purchase_request: "requests",
  purchase_order: "orders",
  goods_receipt: "receipts",
  vendor_bill: "bills",
  payment: "payments",
  purchase_return: "returns",
  debit_note: "debit-notes",
  transfer_request: "transfer-requests",
};

export function chainTypeToHref(type: string, id: string): string | undefined {
  const route = chainRoutes[type];
  return route ? `/purchasing/${route}/${encodeURIComponent(id)}` : undefined;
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

export function formatBillOptionLabel(bill: { number?: string | null; vendorBillNo?: string | null; vendorName?: string | null; outstandingAmount?: string | null }): string {
  const internal = (bill.number ?? "").trim();
  const vendorNo = (bill.vendorBillNo ?? "").trim();
  const main = internal || vendorNo || "Belum bernomor";
  const parts = [main];
  if (internal && vendorNo && vendorNo !== internal) parts.push(`(${vendorNo})`);
  if (bill.vendorName?.trim()) parts.push(`- ${bill.vendorName.trim()}`);
  if (bill.outstandingAmount !== undefined && bill.outstandingAmount !== null && String(bill.outstandingAmount).trim() !== "") {
    parts.push(`· sisa ${formatDecimal(String(bill.outstandingAmount))}`);
  }
  return parts.join(" ");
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

/** URL lookup harga pembelian terakhir / daftar harga pemasok dengan konversi satuan (PO-04, PO-38). */
export function poLastPriceUrl(vendorId: string, itemId: string, uomId?: string): string {
  const qs = new URLSearchParams({ vendorId, itemId });
  if (uomId) qs.set("uomId", uomId);
  return `/purchase-orders/last-price?${qs}`;
}

/** Baris PO yang sudah diterima atau ditagih tidak boleh diubah barang, satuan, atau harganya (PO-06). */
export function isPOLineLockedForPrice(line: Source): boolean {
  return !isZeroDecimalString(str(line.qtyReceived, "0")) || !isZeroDecimalString(str(line.qtyBilled, "0"));
}

/** Payload revisi baris PO yang mempertahankan seluruh field baris lain (PO-05, PO-12, PO-30). */
export function buildRevisePOLinesPayload(
  docLines: Source[],
  targetId: string,
  patch: { qty: string; unitPrice: string; description?: string; notes?: string; warehouseId?: string; neededDate?: string },
): Record<string, unknown>[] {
  return docLines.map((l) => {
    const id = str(l.id);
    const isTarget = id === targetId;
    const locked = isPOLineLockedForPrice(l);
    return {
      id,
      itemId: str(l.itemId),
      uomId: str(l.uomId),
      qty: isTarget ? patch.qty : str(l.qty),
      unitPrice: isTarget && !locked ? patch.unitPrice : str(l.unitPrice),
      discountPercent: str(l.discountPercent, "0"),
      taxCodeId: str(l.taxCodeId),
      sourceLineId: str(l.sourceLineId),
      warehouseId: isTarget && patch.warehouseId !== undefined ? patch.warehouseId : str(l.warehouseId),
      description: isTarget && patch.description !== undefined ? patch.description : str(l.description),
      notes: isTarget && patch.notes !== undefined ? patch.notes : str(l.notes),
      neededDate: isTarget && patch.neededDate !== undefined ? patch.neededDate : str(l.neededDate),
    };
  });
}

export type TaxRateLike = { ratePercent: string; effectiveFrom: string; effectiveTo?: string | null; dppNumerator?: number; dppDenominator?: number };

/** Pilih tarif pajak yang berlaku pada tanggal dokumen (bertanggal efektif, tanpa hardcode). */
export function effectiveTaxRate(rates: TaxRateLike[] | undefined, docDate: string): string {
  return effectiveTaxRule(rates, docDate)?.ratePercent ?? "0";
}

export function effectiveTaxRule(rates: TaxRateLike[] | undefined, docDate: string): TaxRateLike | undefined {
  const date = (docDate || "").slice(0, 10);
  return rates
    ?.filter((r) => (!date || r.effectiveFrom <= date) && (!date || !r.effectiveTo || r.effectiveTo >= date))
    .sort((a, b) => b.effectiveFrom.localeCompare(a.effectiveFrom))[0];
}

const TERBILANG_SATUAN: Record<string, string> = {
  0: "", 1: "satu", 2: "dua", 3: "tiga", 4: "empat", 5: "lima",
  6: "enam", 7: "tujuh", 8: "delapan", 9: "sembilan", 10: "sepuluh", 11: "sebelas",
};

function terbilangInt(n: bigint): string {
  if (n < ZERO) return `minus ${terbilangInt(-n)}`;
  if (n < BigInt(12)) return TERBILANG_SATUAN[n.toString()];
  if (n < BigInt(20)) return `${terbilangInt(n - BigInt(10))} belas`;
  if (n < BigInt(100)) return `${terbilangInt(n / BigInt(10))} puluh ${terbilangInt(n % BigInt(10))}`.trim();
  if (n < BigInt(200)) return `seratus ${terbilangInt(n - BigInt(100))}`.trim();
  if (n < BigInt(1000)) return `${terbilangInt(n / BigInt(100))} ratus ${terbilangInt(n % BigInt(100))}`.trim();
  if (n < BigInt(2000)) return `seribu ${terbilangInt(n - BigInt(1000))}`.trim();
  if (n < BigInt(1_000_000)) return `${terbilangInt(n / BigInt(1000))} ribu ${terbilangInt(n % BigInt(1000))}`.trim();
  if (n < BigInt(1_000_000_000)) return `${terbilangInt(n / BigInt(1_000_000))} juta ${terbilangInt(n % BigInt(1_000_000))}`.trim();
  if (n < BigInt(1_000_000_000_000)) return `${terbilangInt(n / BigInt(1_000_000_000))} miliar ${terbilangInt(n % BigInt(1_000_000_000))}`.trim();
  return `${terbilangInt(n / BigInt(1_000_000_000_000))} triliun ${terbilangInt(n % BigInt(1_000_000_000_000))}`.trim();
}

/** Konversi nominal rupiah kanonik ke teks terbilang Indonesia berbasis BigInt (tanpa float). */
export function formatTerbilangIdr(amount: string): string {
  const m = /^(-?)(\d+)(?:\.(\d+))?$/.exec((amount || "0").trim());
  if (!m) return "";
  const intPart = BigInt(m[2]);
  const senRaw = (m[3] ?? "").padEnd(2, "0").slice(0, 2);
  const senPart = BigInt(senRaw || "0");
  if (intPart === ZERO && senPart === ZERO) return "Nol rupiah";
  const prefix = m[1] === "-" ? "minus " : "";
  const main = intPart === ZERO ? "" : `${terbilangInt(intPart)} rupiah`;
  const sen = senPart === ZERO ? "" : `${terbilangInt(senPart)} sen`;
  const full = `${prefix}${[main, sen].filter(Boolean).join(" ")}`.trim().replace(/\s+/g, " ");
  return full.charAt(0).toUpperCase() + full.slice(1);
}

export type ScheduleLine = { dueDate: string; portionPercent: string; description: string };

export function paymentSchedulePayload(lines: ScheduleLine[]) {
  const parsed = lines.map((line, index) => {
    const portionPercent = parseIdrQty(line.portionPercent, 4);
    if (!line.dueDate || !portionPercent || compareDecimal(portionPercent, "0") <= 0 || compareDecimal(portionPercent, "100") > 0) {
      throw new Error("Jadwal bayar baris " + (index + 1) + ": isi jatuh tempo dan porsi di atas 0 sampai 100%.");
    }
    return { ...line, portionPercent };
  });
  if (parsed.length && sumDecimals(parsed.map((line) => line.portionPercent), 4) !== "100.0000") {
    throw new Error("Total porsi jadwal bayar harus tepat 100%.");
  }
  return parsed;
}
