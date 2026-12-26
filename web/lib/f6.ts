// Helper murni Fase F6 — bebas impor relatif agar dapat diuji langsung oleh node --test.

export const assetStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  active: { label: "Aktif", tone: "good" },
  disposed: { label: "Dilepas", tone: "bad" },
};

export const assetMethodLabels: Record<string, string> = {
  straight_line: "Garis lurus",
  declining_balance: "Saldo menurun",
};

export const fiscalGroupLabels: Record<string, string> = {
  kelompok_1: "Kelompok 1 (4 th)",
  kelompok_2: "Kelompok 2 (8 th)",
  kelompok_3: "Kelompok 3 (16 th)",
  kelompok_4: "Kelompok 4 (20 th)",
  bangunan_permanen: "Bangunan permanen (20 th)",
  bangunan_non_permanen: "Bangunan tidak permanen (10 th)",
  non_depreciable: "Tidak disusutkan",
};

export const recurringKindLabels: Record<string, string> = {
  recurring: "Jurnal berulang",
  accrual: "Akrual",
};

export const recurringFrequencyLabels: Record<string, string> = {
  monthly: "Bulanan",
  quarterly: "Kuartalan",
  yearly: "Tahunan",
};

export const deferredKindLabels: Record<string, string> = {
  revenue: "Pendapatan ditangguhkan",
  expense: "Beban ditangguhkan",
};

export const budgetControlModeLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  warn: { label: "Peringatan", tone: "warn" },
  block: { label: "Blokir", tone: "bad" },
};

export const writeoffStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  pending_approval: { label: "Menunggu persetujuan", tone: "warn" },
  approved: { label: "Disetujui", tone: "warn" },
  posted: { label: "Terposting", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const chequeStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  received: { label: "Diterima" },
  deposited: { label: "Disetor", tone: "warn" },
  cleared: { label: "Cair", tone: "good" },
  bounced: { label: "Ditolak", tone: "bad" },
};

export const dropShipStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  dispatched: { label: "Dikirim pemasok", tone: "warn" },
  delivered: { label: "Diterima pelanggan", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const settlementStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  reconciled: { label: "Terekonsiliasi", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const customFieldEntityLabels: Record<string, string> = {
  item: "Barang & Jasa",
  party: "Kontak",
  sales_order: "Pesanan Penjualan",
  purchase_order: "Pesanan Pembelian",
};

export const customFieldTypeLabels: Record<string, string> = {
  text: "Teks singkat",
  textarea: "Teks panjang",
  number: "Angka",
  date: "Tanggal",
  boolean: "Ya / Tidak",
  select: "Pilihan tunggal",
  multiselect: "Pilihan ganda",
  link: "Tautan data",
};

export const webhookDeliveryStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  pending: { label: "Menunggu", tone: "warn" },
  delivered: { label: "Terkirim", tone: "good" },
  failed: { label: "Gagal", tone: "bad" },
};

export const pivotSourceLabels: Record<string, string> = {
  sales: "Penjualan",
  purchases: "Pembelian",
  stock: "Persediaan",
  gl: "Buku Besar",
};

export const pivotDimLabels: Record<string, string> = {
  branch: "Cabang",
  month: "Bulan",
  category: "Kategori",
  party: "Kontak",
  account: "Akun",
  rootType: "Kelompok Akun",
};

export const pivotMetricLabels: Record<string, string> = {
  amount: "Nilai",
  qty: "Kuantitas",
  count: "Jumlah dokumen",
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
export function sumF6Decimals(values: string[], scale = 2): string {
  let total = ZERO;
  for (const v of values) total += toScaled(v, scale) ?? ZERO;
  return fromScaled(total, scale);
}

/** Hitung selisih string desimal eksak: a - b. */
export function diffF6Decimals(a: string, b: string, scale = 2): string {
  return fromScaled((toScaled(a, scale) ?? ZERO) - (toScaled(b, scale) ?? ZERO), scale);
}

/** Hitung dana cair seharusnya pada settlement marketplace: gross - fee - shipping - tax - pph22. */
export function computeSettlementExpectedNet(input: {
  grossAmount: string;
  feeAmount: string;
  shippingAmount: string;
  taxAmount: string;
  pph22Amount: string;
}): string {
  const gross = toScaled(input.grossAmount, 2) ?? ZERO;
  const deductions =
    (toScaled(input.feeAmount, 2) ?? ZERO) +
    (toScaled(input.shippingAmount, 2) ?? ZERO) +
    (toScaled(input.taxAmount, 2) ?? ZERO) +
    (toScaled(input.pph22Amount, 2) ?? ZERO);
  return fromScaled(gross - deductions, 2);
}

/** Hitung selisih settlement marketplace: netPayout - expectedNet. */
export function computeSettlementDiff(input: {
  grossAmount: string;
  feeAmount: string;
  shippingAmount: string;
  taxAmount: string;
  pph22Amount: string;
  netPayout: string;
}): { expectedNet: string; variance: string; balanced: boolean } {
  const expectedNet = computeSettlementExpectedNet(input);
  const variance = diffF6Decimals(input.netPayout, expectedNet, 2);
  return { expectedNet, variance, balanced: (toScaled(variance, 2) ?? ZERO) === ZERO };
}

/** Hitung perkiraan laba/rugi pelepasan aset: proceeds - (acquisitionCost - accumulatedDep). */
export function computeDisposalGainLoss(input: {
  acquisitionCost: string;
  accumulatedDep: string;
  proceedsAmount: string;
}): { bookValue: string; gainLoss: string } {
  const bookValue = diffF6Decimals(input.acquisitionCost, input.accumulatedDep, 2);
  const gainLoss = diffF6Decimals(input.proceedsAmount, bookValue, 2);
  return { bookValue, gainLoss };
}

/** Validasi key custom field: huruf kecil, angka, dan underscore; mulai dari huruf. */
export function isValidCustomFieldKey(key: string): boolean {
  return /^[a-z][a-z0-9_]{1,48}$/.test(String(key ?? "").trim());
}

/** Parse daftar opsi custom field dari teks dipisah koma atau baris baru. */
export function parseCustomFieldOptions(raw: string): string[] {
  return Array.from(
    new Set(
      String(raw ?? "")
        .split(/[\n,]+/)
        .map((s) => s.trim())
        .filter(Boolean),
    ),
  );
}

/** Buat Idempotency-Key unik untuk aksi posting/batal/eksekusi F6. */
export function makeF6IdempotencyKey(prefix: string): string {
  const rand = typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
    ? crypto.randomUUID()
    : `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  return `${prefix}-${rand}`;
}

/** Hitung total nilai pilihan approval massal secara eksak. */
export function computeBulkApprovalTotal(rows: { amount?: unknown }[]): string {
  return sumF6Decimals(rows.map((r) => String(r.amount ?? "0")), 2);
}

/** Cek apakah omzet tahunan melampaui ambang PPh final UMKM (default 4.800.000.000,00). */
export function computeUmkmThresholdStatus(totalTurnover: string, threshold = "4800000000.00"): {
  remaining: string;
  exceeded: boolean;
} {
  const diff = diffF6Decimals(threshold, totalTurnover, 2);
  const diffScaled = toScaled(diff, 2) ?? ZERO;
  return { remaining: diffScaled > ZERO ? diff : "0.00", exceeded: diffScaled < ZERO };
}
