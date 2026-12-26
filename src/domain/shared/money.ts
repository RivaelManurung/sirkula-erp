import Decimal from "decimal.js"

Decimal.set({ precision: 34, rounding: Decimal.ROUND_HALF_UP })

const MONEY_RE = /^-?\d+(?:\.\d{1,2})?$/
const QTY_RE = /^-?\d+(?:\.\d{1,6})?$/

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

export function cmpDecimal(a: string, b: string): number {
  return toDecimal(a).comparedTo(toDecimal(b))
}
