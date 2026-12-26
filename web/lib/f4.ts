import { readCsv } from "./csv.ts";
import { parseSignedIdrAmount } from "./decimal.ts";

export const efakturStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  belum: { label: "Belum diekspor", tone: "warn" },
  diekspor: { label: "Diekspor", tone: "warn" },
  disetujui_djp: { label: "Disetujui DJP", tone: "good" },
  pengganti: { label: "Pengganti", tone: "warn" },
  batal: { label: "Dibatalkan", tone: "bad" },
};

export const inputVatMatchStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  cocok: { label: "Cocok", tone: "good" },
  beda: { label: "Selisih", tone: "bad" },
  hanya_erp: { label: "Hanya ERP", tone: "warn" },
  hanya_coretax: { label: "Hanya Coretax", tone: "warn" },
};

export const expenseKindLabels: Record<string, string> = {
  expense: "Beban",
  petty_cash_replenishment: "Pengisian kas kecil",
  petty_cash_count: "Hitung fisik kas kecil",
  reimbursement: "Reimbursement",
};

export const paymentBatchStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  draft: { label: "Draft" },
  pending_approval: { label: "Menunggu persetujuan", tone: "warn" },
  approved: { label: "Disetujui", tone: "good" },
  generated: { label: "Draft pembayaran dibuat", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const assignmentStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  open: { label: "Terbuka", tone: "warn" },
  in_progress: { label: "Dikerjakan", tone: "warn" },
  done: { label: "Selesai", tone: "good" },
  cancelled: { label: "Dibatalkan", tone: "bad" },
};

export const approvalTriggerLabels: Record<string, string> = {
  amount: "Nominal dokumen",
  discount_percent: "Persen diskon",
  credit_limit: "Limit kredit",
  match_variance: "Selisih 3-way match",
  stock_count_variance: "Selisih stok opname",
  manual: "Manual",
};

const ZERO = BigInt(0);
const ONE = BigInt(1);
const TWO = BigInt(2);

function toScaled(value: string, scale = 2): bigint | null {
  const m = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value.trim());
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

/** Hitung sisa nominal string desimal tanpa float: a - b. */
export function subDecimalString(a: string, b: string, scale = 2): string {
  const ba = toScaled(a, scale) ?? ZERO;
  const bb = toScaled(b, scale) ?? ZERO;
  return fromScaled(ba - bb, scale);
}

/** Jumlahkan array string desimal tanpa float. */
export function sumDecimalStrings(values: string[], scale = 2): string {
  let total = ZERO;
  for (const v of values) {
    total += toScaled(v, scale) ?? ZERO;
  }
  return fromScaled(total, scale);
}

/** Bandingkan dua string desimal: -1, 0, atau 1. */
export function compareDecimalStrings(a: string, b: string, scale = 6): -1 | 0 | 1 {
  const ba = toScaled(a, scale) ?? ZERO;
  const bb = toScaled(b, scale) ?? ZERO;
  if (ba < bb) return -1;
  if (ba > bb) return 1;
  return 0;
}

/** Format label periode YYYY-MM menjadi nama bulan Indonesia. */
export function formatPeriodLabel(period: string): string {
  const months = [
    "Januari", "Februari", "Maret", "April", "Mei", "Juni",
    "Juli", "Agustus", "September", "Oktober", "November", "Desember",
  ];
  const m = /^(\d{4})-(\d{2})$/.exec(period.trim());
  if (!m) return period;
  const idx = parseInt(m[2], 10) - 1;
  if (idx < 0 || idx > 11) return period;
  return `${months[idx]} ${m[1]}`;
}

export type BankStatementCsvLine = {
  txDate: string;
  description: string;
  reference: string;
  amount: string;
  direction: "debit" | "credit";
  runningBalance?: string;
};

function csvMoney(raw: string) {
  return /^-?\d+\.\d{1,2}$/.test(raw) ? parseSignedIdrAmount(raw.replace(".", ",")) : parseSignedIdrAmount(raw);
}

export function parseBankStatementCsv(csvText: string): { lines: BankStatementCsvLine[]; errors: string[] } {
  const lines: BankStatementCsvLine[] = [];
  const errors: string[] = [];
  let rows: string[][];
  try {
    const firstLine = csvText.trimStart().split(/\r?\n/, 1)[0];
    rows = readCsv(csvText, /^(?:txdate|tanggal)\s*;/i.test(firstLine) ? ";" : ",");
  } catch (error) {
    return { lines, errors: [(error as Error).message] };
  }
  rows.forEach((cols, index) => {
    if (index === 0 && /^(?:txdate|tanggal)$/i.test(cols[0] ?? "")) return;
    const [txDate = "", description = "", reference = "", rawAmount = "", rawDir = "", balance = ""] = cols;
    const label = `Baris ${index + 1}`;
    if (cols.length < 5 || cols.length > 6) {
      errors.push(`${label}: jumlah kolom harus lima atau enam.`);
      return;
    }
    const date = new Date(`${txDate}T00:00:00Z`);
    if (!/^\d{4}-\d{2}-\d{2}$/.test(txDate) || !Number.isFinite(date.valueOf()) || !date.toISOString().startsWith(txDate)) {
      errors.push(`${label}: tanggal harus valid dengan format YYYY-MM-DD.`);
      return;
    }
    const amount = csvMoney(rawAmount);
    const scaled = amount === null ? null : toScaled(amount, 2);
    if (amount === null || scaled === null || scaled <= ZERO) {
      errors.push(`${label}: nominal harus valid dan lebih dari nol.`);
      return;
    }
    const dir = rawDir.toLowerCase();
    const direction = ["debit", "db", "keluar"].includes(dir) ? "debit"
      : ["credit", "kredit", "cr", "masuk"].includes(dir) ? "credit" : null;
    if (!direction) {
      errors.push(`${label}: arah harus debit/keluar atau kredit/masuk.`);
      return;
    }
    const runningBalance = balance ? csvMoney(balance) : undefined;
    if (runningBalance === null) {
      errors.push(`${label}: saldo berjalan tidak valid.`);
      return;
    }
    lines.push({ txDate, description, reference, amount, direction, runningBalance });
  });
  return { lines, errors };
}

/** Hitung SHA-256 hex dari teks di browser menggunakan SubtleCrypto. */
export async function sha256Hex(text: string): Promise<string> {
  const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(buf)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

/** Buat key idempotensi unik untuk aksi posting/batal. */
export function makeIdempotencyKey(prefix: string): string {
  const rand = typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
    ? crypto.randomUUID()
    : `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  return `${prefix}-${rand}`;
}

/** Bangun payload pembuatan/pembaruan batch pembayaran pemasok tanpa float. */
export function buildPaymentBatchPayload(input: {
  branchId: string;
  bankAccountId: string;
  paymentDate: string;
  notes?: string;
  items: { billId: string; vendorId: string; amount: string }[];
}) {
  const items = input.items.filter((i) => i.billId && i.vendorId && i.amount && compareDecimalStrings(i.amount, "0") > 0);
  return {
    branchId: input.branchId,
    bankAccountId: input.bankAccountId,
    paymentDate: input.paymentDate,
    notes: input.notes?.trim() ?? "",
    items,
  };
}

/** Ambil persentase stok terhadap minimum untuk tampilan teks eksak. */
export function computeShortageQty(minQty: string, availableQty: string): string {
  const diff = subDecimalString(minQty, availableQty, 6);
  return compareDecimalStrings(diff, "0") > 0 ? diff : "0.000000";
}

// Hindari peringatan variabel tidak terpakai bila TWO dipakai di masa depan.
void TWO;
