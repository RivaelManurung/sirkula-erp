// Helper murni Fase F5 — bebas impor relatif agar dapat diuji langsung oleh node --test.

export const rfqStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  sent: { label: "Terkirim", tone: "warn" },
  awarded: { label: "Dipilih", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const landedCostStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  posted: { label: "Terposting", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const landedAllocationLabels: Record<string, string> = {
  value: "Berdasarkan nilai",
  qty: "Berdasarkan qty",
  weight: "Berdasarkan berat",
  volume: "Berdasarkan volume",
};

export const promoTypeLabels: Record<string, string> = {
  percent_discount: "Diskon persen",
  fixed_discount: "Diskon nominal",
  free_item: "Gratis barang",
};

export const repackStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  posted: { label: "Terposting", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const pickListStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  confirmed: { label: "Diambil", tone: "warn" },
  packed: { label: "Dikemas", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const shipmentStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Siap kirim" },
  dispatched: { label: "Dalam pengiriman", tone: "warn" },
  delivered: { label: "Diterima", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const posSessionStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  open: { label: "Terbuka", tone: "good" },
  closed: { label: "Ditutup" },
};

export const posSaleStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  posted: { label: "Lunas / Terposting", tone: "good" },
  returned: { label: "Retur", tone: "warn" },
  voided: { label: "Void", tone: "bad" },
};

export const posPaymentMethodLabels: Record<string, string> = {
  cash: "Tunai",
  transfer: "Transfer",
  qris: "QRIS",
  edc: "EDC / Kartu",
};

export const promiseStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  open: { label: "Menunggu", tone: "warn" },
  kept: { label: "Ditepati", tone: "good" },
  broken: { label: "Terlewat", tone: "bad" },
};

export const emailOutboxStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  queued: { label: "Antrean", tone: "warn" },
  sent: { label: "Terkirim", tone: "good" },
  skipped_smtp_disabled: { label: "Dilewati (SMTP nonaktif)" },
  failed: { label: "Gagal", tone: "bad" },
};

export const warehouseMobileActionLabels: Record<string, string> = {
  receive: "Terima",
  pick: "Ambil",
  transfer: "Transfer",
  count: "Opname",
};

export const reminderChannelLabels: Record<string, string> = {
  manual: "Manual",
  email: "Email",
  whatsapp: "WhatsApp",
};

const ZERO = BigInt(0);
const ONE = BigInt(1);

function toScaled(value: string, scale = 2): bigint | null {
  const m = /^(-?)(\d+)(?:\.(\d+))?$/.exec(String(value ?? "").trim());
  if (!m) return null;
  const [, sign, units, frac = ""] = m;
  let factor = ONE;
  for (let i = 0; i < scale; i++) factor *= BigInt(10);
  let scaled = BigInt(units) * factor;
  if (frac.length <= scale) {
    scaled += BigInt(frac.padEnd(scale, "0"));
  } else {
    const keep = frac.slice(0, scale);
    const rest = frac.slice(scale);
    scaled += BigInt(keep || "0");
    if (rest[0] >= "5") scaled += ONE;
  }
  return sign === "-" && scaled !== ZERO ? -scaled : scaled;
}

function fromScaled(value: bigint, scale = 2): string {
  const neg = value < ZERO;
  const abs = neg ? -value : value;
  const digits = abs.toString().padStart(scale + 1, "0");
  if (scale === 0) return (neg ? "-" : "") + digits;
  return `${neg ? "-" : ""}${digits.slice(0, digits.length - scale)}.${digits.slice(digits.length - scale)}`;
}

/** Hitung jumlah string desimal eksak berbasis BigInt (tanpa float). */
export function sumMoneyStrings(values: string[], scale = 2): string {
  let total = ZERO;
  for (const v of values) total += toScaled(v, scale) ?? ZERO;
  return fromScaled(total, scale);
}

/** Hitung selisih string desimal eksak: a - b. */
export function diffMoneyStrings(a: string, b: string, scale = 2): string {
  return fromScaled((toScaled(a, scale) ?? ZERO) - (toScaled(b, scale) ?? ZERO), scale);
}

/** Hitung perkalian qty * unitPrice menjadi string uang 2 desimal eksak. */
export function mulQtyPrice(qty: string, unitPrice: string): string {
  const q = toScaled(qty, 6) ?? ZERO;
  const p = toScaled(unitPrice, 2) ?? ZERO;
  const divisor = BigInt(1_000_000);
  const raw = q * p;
  const half = raw >= ZERO ? divisor / BigInt(2) : -(divisor / BigInt(2));
  return fromScaled((raw + half) / divisor, 2);
}

/** Hitung kas seharusnya pada sesi kasir: modal + penjualan tunai + kas masuk - kas keluar. */
export function computePosExpectedCash(input: {
  openingFloat: string;
  cashSales: string;
  cashIn: string;
  cashOut: string;
}): string {
  const totalIn = sumMoneyStrings([input.openingFloat, input.cashSales, input.cashIn], 2);
  return diffMoneyStrings(totalIn, input.cashOut, 2);
}

/** Hitung selisih kas sesi kasir: hitung fisik - kas seharusnya. */
export function computePosCashVariance(countedCash: string, expectedCash: string): string {
  return diffMoneyStrings(countedCash, expectedCash, 2);
}

/** Hitung subtotal baris keranjang POS (qty * price - discount). */
export function computePosLineSubtotal(input: {
  qty: string;
  unitPrice: string;
  discountPercent?: string;
  discountAmount?: string;
}): string {
  const gross = mulQtyPrice(input.qty, input.unitPrice);
  const grossScaled = toScaled(gross, 2) ?? ZERO;
  let disc = ZERO;
  if (input.discountAmount && (toScaled(input.discountAmount, 2) ?? ZERO) > ZERO) {
    disc = toScaled(input.discountAmount, 2) ?? ZERO;
  } else if (input.discountPercent && (toScaled(input.discountPercent, 4) ?? ZERO) > ZERO) {
    const pct = toScaled(input.discountPercent, 4) ?? ZERO;
    const denom = BigInt(1_000_000);
    const raw = grossScaled * pct;
    disc = (raw + denom / BigInt(2)) / denom;
  }
  const net = grossScaled - disc;
  return fromScaled(net > ZERO ? net : ZERO, 2);
}

/** Hitung sisa bayar dan kembalian pada checkout POS. */
export function computePosCheckoutBalance(grandTotal: string, paymentAmounts: string[]): {
  paid: string;
  remaining: string;
  change: string;
} {
  const paid = sumMoneyStrings(paymentAmounts, 2);
  const diff = diffMoneyStrings(paid, grandTotal, 2);
  const diffScaled = toScaled(diff, 2) ?? ZERO;
  if (diffScaled >= ZERO) {
    return { paid, remaining: "0.00", change: diff };
  }
  return { paid, remaining: fromScaled(-diffScaled, 2), change: "0.00" };
}

/** Buat Idempotency-Key unik untuk aksi posting/void/cancel F5. */
export function makeF5IdempotencyKey(prefix: string): string {
  const rand = typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
    ? crypto.randomUUID()
    : `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  return `${prefix}-${rand}`;
}

/** Parse CSV daftar harga pemasok: sku,uomCode,minQty,unitPrice,leadTimeDays. */
export function parseVendorPriceListCsv(csvText: string): {
  items: { sku: string; uomCode: string; minQty: string; unitPrice: string; leadTimeDays: number }[];
  errors: string[];
} {
  const rows = csvText.replace(/\r\n/g, "\n").replace(/\r/g, "\n").split("\n").map((l) => l.trim()).filter(Boolean);
  const items: { sku: string; uomCode: string; minQty: string; unitPrice: string; leadTimeDays: number }[] = [];
  const errors: string[] = [];
  rows.forEach((raw, idx) => {
    const cols = raw.split(",").map((c) => c.trim().replace(/^"|"$/g, ""));
    if (idx === 0 && /^(sku|kode)/i.test(cols[0] ?? "")) return;
    const [sku = "", uomCode = "", minQty = "1", unitPrice = "", leadTimeRaw = "0"] = cols;
    if (!sku) {
      errors.push(`Baris ${idx + 1}: SKU wajib diisi.`);
      return;
    }
    const price = toScaled(unitPrice, 2);
    if (price === null || price <= ZERO) {
      errors.push(`Baris ${idx + 1}: harga satuan tidak valid (${unitPrice || "kosong"}).`);
      return;
    }
    const mq = toScaled(minQty || "1", 6);
    if (mq === null || mq <= ZERO) {
      errors.push(`Baris ${idx + 1}: min qty tidak valid (${minQty}).`);
      return;
    }
    const lead = Number.isFinite(parseInt(leadTimeRaw, 10)) ? Math.max(0, parseInt(leadTimeRaw, 10)) : 0;
    items.push({ sku, uomCode, minQty: fromScaled(mq, 6), unitPrice: fromScaled(price, 2), leadTimeDays: lead });
  });
  return { items, errors };
}

/** Validasi bahwa nilai string desimal > 0. */
export function isPositiveDecimalString(value: string, scale = 6): boolean {
  const v = toScaled(value, scale);
  return v !== null && v > ZERO;
}
