import Decimal from "decimal.js"

Decimal.set({ precision: 34, rounding: Decimal.ROUND_HALF_UP })

const MONEY_RE = /^-?\d+(?:\.\d{1,2})?$/
const QTY_RE = /^-?\d+(?:\.\d{1,6})?$/
const COST_RE = /^-?\d+(?:\.\d{1,6})?$/
const FACTOR_RE = /^-?\d+(?:\.\d{1,9})?$/

export function toDecimal(value: string | Decimal): Decimal {
  if (value instanceof Decimal) return value
  const cleaned = value.trim()
  if (!cleaned) return new Decimal(0)
  return new Decimal(cleaned)
}

export function assertMoneyString(value: string, fieldName = "nominal"): string {
  const cleaned = value.trim()
  if (!MONEY_RE.test(cleaned)) {
    throw new Error(`Format ${fieldName} tidak valid. Gunakan angka desimal maksimal 2 digit.`)
  }
  return new Decimal(cleaned).toFixed(2)
}

export function assertQtyString(value: string, fieldName = "qty"): string {
  const cleaned = value.trim()
  if (!QTY_RE.test(cleaned)) {
    throw new Error(`Format ${fieldName} tidak valid. Gunakan angka desimal maksimal 6 digit.`)
  }
  return new Decimal(cleaned).toFixed(6)
}

export function assertCostString(value: string, fieldName = "harga satuan"): string {
  const cleaned = value.trim()
  if (!COST_RE.test(cleaned)) {
    throw new Error(`Format ${fieldName} tidak valid. Gunakan angka desimal maksimal 6 digit.`)
  }
  return new Decimal(cleaned).toFixed(6)
}

export function assertFactorString(value: string, fieldName = "faktor konversi"): string {
  const cleaned = value.trim()
  if (!FACTOR_RE.test(cleaned)) {
    throw new Error(`Format ${fieldName} tidak valid. Gunakan angka desimal maksimal 9 digit.`)
  }
  const d = new Decimal(cleaned)
  if (!d.isPositive()) {
    throw new Error(`${fieldName} harus lebih besar dari nol.`)
  }
  return d.toFixed(9)
}

export function formatRupiahString(value: string): string {
  const d = toDecimal(value)
  const isNegative = d.isNegative()
  const abs = d.abs().toFixed(2)
  const [intPart, decPart] = abs.split(".")
  const grouped = intPart.replace(/\B(?=(\d{3})+(?!\d))/g, ".")
  const suffix = decPart === "00" ? "" : `,${decPart}`
  return `${isNegative ? "-" : ""}Rp ${grouped}${suffix}`
}

export function addMoney(a: string, b: string): string {
  return toDecimal(a).plus(toDecimal(b)).toFixed(2)
}

export function subMoney(a: string, b: string): string {
  return toDecimal(a).minus(toDecimal(b)).toFixed(2)
}

export function negMoney(a: string): string {
  const d = toDecimal(a)
  return d.isZero() ? "0.00" : d.neg().toFixed(2)
}

export function addQty(a: string, b: string): string {
  return toDecimal(a).plus(toDecimal(b)).toFixed(6)
}

export function subQty(a: string, b: string): string {
  return toDecimal(a).minus(toDecimal(b)).toFixed(6)
}

export function negQty(a: string): string {
  const d = toDecimal(a)
  return d.isZero() ? "0.000000" : d.neg().toFixed(6)
}

export function mulQtyFactor(qty: string, factor: string): string {
  return toDecimal(qty).mul(toDecimal(factor)).toFixed(6)
}

export function mulQtyCost(qty: string, unitCost: string): string {
  return toDecimal(qty).mul(toDecimal(unitCost)).toFixed(2)
}

export function divValueByQty(value: string, qty: string): string {
  const q = toDecimal(qty)
  if (q.isZero()) return "0.000000"
  return toDecimal(value).div(q).toFixed(6)
}

export function roundMoney(value: string | Decimal): string {
  return toDecimal(value).toFixed(2)
}

export function roundQty(value: string | Decimal): string {
  return toDecimal(value).toFixed(6)
}

export function roundCost(value: string | Decimal): string {
  return toDecimal(value).toFixed(6)
}

export function cmpDecimal(a: string, b: string): number {
  return toDecimal(a).comparedTo(toDecimal(b))
}

export function isZeroDecimal(a: string): boolean {
  return toDecimal(a).isZero()
}

export function isPositiveDecimal(a: string): boolean {
  return toDecimal(a).isPositive()
}

export function isNegativeDecimal(a: string): boolean {
  return toDecimal(a).isNegative()
}
