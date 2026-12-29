// Group the digits directly so large amounts and trailing decimal places survive formatting.
export function formatDecimal(value: string): string {
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value);
  if (!match) return value;
  const [, sign, units, raw] = match;
  // Nol di belakang dari kolom berpresisi 6 (qty, harga satuan) tidak perlu dibaca; uang 2 desimal tetap utuh.
  const fraction = raw !== undefined && raw.length > 2 ? raw.replace(/0+$/, "") || undefined : raw;
  return sign + units.replace(/\B(?=(\d{3})+(?!\d))/g, ".") +
    (fraction === undefined ? "" : `,${fraction}`);
}

/** Buang nol di ekor desimal: "48.00" menjadi "48", "2.50" menjadi "2.5". */
export function trimZeros(value: string): string {
  return /^-?\d+\.\d+$/.test(value) ? value.replace(/\.?0+$/, "") : value;
}

/** Jumlah dan persen: tanpa desimal nol, berbeda dengan uang. */
export function formatQty(value: string): string {
  return formatDecimal(trimZeros(value));
}

/** Harga satuan mempertahankan presisi dan menampilkan minimal dua desimal. */
export function formatUnitPrice(value: string): string {
  const match = /^(-?\d+)(?:\.(\d+))?$/.exec(value);
  if (!match) return value;
  const [, units, fraction = ""] = match;
  return `${formatDecimal(units)},${fraction.replace(/0+$/, "").padEnd(2, "0")}`;
}

/**
 * Memberi titik ribuan saat angka diketik, mengubah nilai input di tempat.
 * Tombol titik dianggap koma desimal; tempelan tidak diubah karena titiknya bisa berarti desimal.
 */
export function groupTyping(input: HTMLInputElement, event: Event) {
  const { data, inputType } = event as InputEvent;
  if (inputType?.startsWith("insertFromPaste") || inputType === "insertFromDrop") return;
  let text = input.value;
  let caret = input.selectionStart ?? text.length;
  if (data === "." && !text.includes(",")) text = `${text.slice(0, caret - 1)},${text.slice(caret)}`;
  const match = /^(-?)([\d.]*)(,\d*)?$/.exec(text);
  if (!match) return;
  const [, sign, units, rest = ""] = match;
  const kept = text.slice(0, caret).replace(/\./g, "").length;
  const next = sign + units.replace(/\./g, "").replace(/\B(?=(\d{3})+(?!\d))/g, ".") + rest;
  for (caret = 0; caret < next.length && next.slice(0, caret).replace(/\./g, "").length < kept; caret++);
  input.value = next;
  input.setSelectionRange(caret, caret);
}

export const idrInputHint = "Contoh: 150.000,50. Gunakan koma untuk desimal.";
export const idrInputError = "Masukkan nominal rupiah antara 0 dan 999.999.999.999.999.999,99 dengan maksimal dua angka desimal.";

export function parseIdrAmount(input: string): string | null {
  const match = /^(0|[1-9][0-9]*|[1-9][0-9]{0,2}(?:\.[0-9]{3})+)(?:,([0-9]{1,2}))?$/.exec(input.trim());
  if (!match) return null;
  const units = match[1].replaceAll(".", "");
  if (units.length > 18) return null;
  return `${units}.${(match[2] ?? "").padEnd(2, "0")}`;
}

export function parseSignedIdrAmount(input: string): string | null {
  const trimmed = input.trim();
  if (!trimmed) return null;
  const negative = trimmed.startsWith("-");
  const body = negative ? trimmed.slice(1) : trimmed;
  const parsed = parseIdrAmount(body);
  if (parsed === null) return null;
  if (negative && isZeroDecimal(parsed)) return "0.00";
  return negative ? `-${parsed}` : parsed;
}

export function parseIdrQty(input: string, maxDecimals = 4): string | null {
  const trimmed = input.trim();
  const match = /^(0|[1-9][0-9]*|[1-9][0-9]{0,2}(?:\.[0-9]{3})+)(?:,([0-9]+))?$/.exec(trimmed);
  if (!match) return null;
  const units = match[1].replaceAll(".", "");
  if (units.length > 18) return null;
  const fraction = match[2] ?? "";
  if (fraction.length > maxDecimals) return null;
  return fraction ? `${units}.${fraction}` : units;
}

const ZERO = BigInt(0);
const ONE = BigInt(1);
const TWO = BigInt(2);
const TEN = BigInt(10);
const TEN_THOUSAND = BigInt(10000);

function pow10(n: number): bigint {
  let result = ONE;
  for (let i = 0; i < n; i++) result *= TEN;
  return result;
}

function roundDivHalfAwayFromZero(numerator: bigint, denominator: bigint): bigint {
  if (denominator === ZERO) return ZERO;
  const negative = (numerator < ZERO) !== (denominator < ZERO);
  const absNum = numerator < ZERO ? -numerator : numerator;
  const absDen = denominator < ZERO ? -denominator : denominator;
  const quotient = absNum / absDen;
  const remainder = absNum % absDen;
  const rounded = remainder * TWO >= absDen ? quotient + ONE : quotient;
  return negative && rounded !== ZERO ? -rounded : rounded;
}

/** Parse a canonical decimal string (dot decimal, e.g. "123.45") into a scaled BigInt. */
export function toScaledBigInt(value: string, scale: number): bigint | null {
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value.trim());
  if (!match) return null;
  const [, sign, units, fraction = ""] = match;
  const factor = pow10(scale);
  let scaled = BigInt(units) * factor;
  if (fraction.length <= scale) {
    scaled += BigInt(fraction.padEnd(scale, "0"));
  } else {
    const keep = fraction.slice(0, scale);
    const rest = fraction.slice(scale);
    scaled += BigInt(keep || "0");
    if (rest[0] >= "5") scaled += ONE;
  }
  return sign === "-" && scaled !== ZERO ? -scaled : scaled;
}

export function fromScaledBigInt(value: bigint, scale: number): string {
  const negative = value < ZERO;
  const abs = negative ? -value : value;
  const digits = abs.toString().padStart(scale + 1, "0");
  if (scale === 0) return (negative ? "-" : "") + digits;
  const intPart = digits.slice(0, digits.length - scale);
  const fracPart = digits.slice(digits.length - scale);
  return `${negative ? "-" : ""}${intPart}.${fracPart}`;
}

export function isZeroDecimal(value: string): boolean {
  const scaled = toScaledBigInt(value, 6);
  return scaled === ZERO;
}

/** Persentase perubahan nominal dua desimal relatif terhadap besarnya periode awal. */
export function amountChangePercent(current: string, previous: string): string | undefined {
  const currentAmount = toScaledBigInt(current, 2);
  const previousAmount = toScaledBigInt(previous, 2);
  if (currentAmount === null || previousAmount === null || previousAmount === ZERO) return;
  const baseline = previousAmount < ZERO ? -previousAmount : previousAmount;
  return fromScaledBigInt(roundDivHalfAwayFromZero((currentAmount - previousAmount) * TEN_THOUSAND, baseline), 2);
}

export function compareDecimal(a: string, b: string): -1 | 0 | 1 {
  const scale = 6;
  const ba = toScaledBigInt(a, scale) ?? ZERO;
  const bb = toScaledBigInt(b, scale) ?? ZERO;
  if (ba < bb) return -1;
  if (ba > bb) return 1;
  return 0;
}

export function addDecimal(a: string, b: string, scale = 2): string {
  const ba = toScaledBigInt(a, scale) ?? ZERO;
  const bb = toScaledBigInt(b, scale) ?? ZERO;
  return fromScaledBigInt(ba + bb, scale);
}

export function subDecimal(a: string, b: string, scale = 2): string {
  const ba = toScaledBigInt(a, scale) ?? ZERO;
  const bb = toScaledBigInt(b, scale) ?? ZERO;
  return fromScaledBigInt(ba - bb, scale);
}

export function mulDecimal(a: string, b: string, outScale = 2): string {
  const matchA = /^(-?)(\d+)(?:\.(\d+))?$/.exec(a.trim());
  const matchB = /^(-?)(\d+)(?:\.(\d+))?$/.exec(b.trim());
  if (!matchA || !matchB) return fromScaledBigInt(ZERO, outScale);
  const scaleA = (matchA[3] ?? "").length;
  const scaleB = (matchB[3] ?? "").length;
  const intA = BigInt(matchA[2] + (matchA[3] ?? "")) * (matchA[1] === "-" ? -ONE : ONE);
  const intB = BigInt(matchB[2] + (matchB[3] ?? "")) * (matchB[1] === "-" ? -ONE : ONE);
  const product = intA * intB;
  const totalScale = scaleA + scaleB;
  if (totalScale === outScale) return fromScaledBigInt(product, outScale);
  if (totalScale < outScale) return fromScaledBigInt(product * pow10(outScale - totalScale), outScale);
  return fromScaledBigInt(roundDivHalfAwayFromZero(product, pow10(totalScale - outScale)), outScale);
}

export function percentOfDecimal(amount: string, percent: string, outScale = 2): string {
  const matchA = /^(-?)(\d+)(?:\.(\d+))?$/.exec(amount.trim());
  const matchP = /^(-?)(\d+)(?:\.(\d+))?$/.exec(percent.trim());
  if (!matchA || !matchP) return fromScaledBigInt(ZERO, outScale);
  const scaleA = (matchA[3] ?? "").length;
  const scaleP = (matchP[3] ?? "").length;
  const intA = BigInt(matchA[2] + (matchA[3] ?? "")) * (matchA[1] === "-" ? -ONE : ONE);
  const intP = BigInt(matchP[2] + (matchP[3] ?? "")) * (matchP[1] === "-" ? -ONE : ONE);
  const product = intA * intP;
  const totalScale = scaleA + scaleP + 2; // divide by 100
  if (totalScale === outScale) return fromScaledBigInt(product, outScale);
  if (totalScale < outScale) return fromScaledBigInt(product * pow10(outScale - totalScale), outScale);
  return fromScaledBigInt(roundDivHalfAwayFromZero(product, pow10(totalScale - outScale)), outScale);
}

export function sumDecimals(values: string[], scale = 2): string {
  let total = ZERO;
  for (const value of values) {
    total += toScaledBigInt(value, scale) ?? ZERO;
  }
  return fromScaledBigInt(total, scale);
}

export function validateDiscountPercent(value: string): string | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  const scaled = toScaledBigInt(trimmed, 6);
  if (scaled === null) return "Masukkan diskon persen yang valid.";
  if (scaled < ZERO) return "Diskon tidak boleh negatif.";
  if (scaled > BigInt(100) * pow10(6)) return "Diskon persen maksimal 100%.";
  return null;
}

export function validateDiscountAmount(amount: string, gross: string): string | null {
  const trimmed = amount.trim();
  if (!trimmed) return null;
  const discScaled = toScaledBigInt(trimmed, 2);
  if (discScaled === null) return "Masukkan nominal diskon yang valid.";
  if (discScaled < ZERO) return "Diskon tidak boleh negatif.";
  const grossScaled = toScaledBigInt(gross.trim() || "0", 2) ?? ZERO;
  if (grossScaled < ZERO || discScaled > grossScaled) return "Diskon tidak boleh melebihi nilai baris.";
  return null;
}

export function clampNonNegative(value: string, scale = 2): string {
  const scaled = toScaledBigInt(value, scale);
  if (scaled === null || scaled < ZERO) return fromScaledBigInt(ZERO, scale);
  return fromScaledBigInt(scaled, scale);
}

export function calculateLineAmounts({
  qty,
  price,
  discountPercent = "0",
}: {
  qty: string;
  price: string;
  discountPercent?: string;
}): { gross: string; discount: string; net: string } {
  const rawGross = mulDecimal(qty, price, 2);
  const gross = clampNonNegative(rawGross, 2);
  const pctScaled = toScaledBigInt(discountPercent || "0", 6);
  let effectivePct = "0";
  if (pctScaled !== null && pctScaled > ZERO) {
    effectivePct = pctScaled > BigInt(100) * pow10(6) ? "100" : discountPercent;
  }
  const discount = isZeroDecimal(effectivePct) ? "0.00" : percentOfDecimal(gross, effectivePct, 2);
  const rawNet = subDecimal(gross, discount, 2);
  const net = clampNonNegative(rawNet, 2);
  return { gross, discount, net };
}

export function calculateDocumentTotals(
  lines: {
    gross: string; discount: string; net: string;
    taxRate?: string; taxInclusive?: boolean; dppNumerator?: number; dppDenominator?: number;
  }[],
): { subtotal: string; discount: string; dpp: string; tax: string; total: string } {
  let subtotal = ZERO;
  let discount = ZERO;
  let dpp = ZERO;
  let tax = ZERO;
  let total = ZERO;
  for (const line of lines) {
    const lineGross = toScaledBigInt(line.gross, 2) ?? ZERO;
    const safeGross = lineGross < ZERO ? ZERO : lineGross;
    const rawLineDiscount = toScaledBigInt(line.discount, 2) ?? ZERO;
    const safeDiscount = rawLineDiscount < ZERO ? ZERO : (rawLineDiscount > safeGross ? safeGross : rawLineDiscount);
    const rawNet = toScaledBigInt(line.net, 2) ?? ZERO;
    const net = rawNet < ZERO ? ZERO : rawNet;
    subtotal += safeGross;
    discount += safeDiscount;
    const rate = line.taxRate ?? "0";
    const rateScale = (rate.split(".")[1] ?? "").length;
    const percent = toScaledBigInt(rate, rateScale) ?? ZERO;
    if (percent === ZERO) {
      dpp += net;
      total += net;
      continue;
    }
    const numerator = BigInt(Math.max(1, line.dppNumerator ?? 1));
    const denominator = BigInt(Math.max(1, line.dppDenominator ?? 1));
    const taxNumerator = numerator * percent;
    const taxDenominator = denominator * pow10(rateScale + 2);
    const base = line.taxInclusive ? roundDivHalfAwayFromZero(net * taxDenominator, taxDenominator + taxNumerator) : net;
    const lineTax = line.taxInclusive ? net - base : roundDivHalfAwayFromZero(base * taxNumerator, taxDenominator);
    dpp += roundDivHalfAwayFromZero(base * numerator, denominator);
    tax += lineTax;
    total += base + lineTax;
  }
  return {
    subtotal: fromScaledBigInt(subtotal < ZERO ? ZERO : subtotal, 2),
    discount: fromScaledBigInt(discount < ZERO ? ZERO : discount, 2),
    dpp: fromScaledBigInt(dpp < ZERO ? ZERO : dpp, 2),
    tax: fromScaledBigInt(tax < ZERO ? ZERO : tax, 2),
    total: fromScaledBigInt(total < ZERO ? ZERO : total, 2),
  };
}

export function hasFractionalQuantity(value: string) {
  return /^-?\d+\.\d*[1-9]\d*$/.test(value.trim());
}
