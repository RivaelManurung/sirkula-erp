import { and, desc, eq, isNull, lte, or, gte } from "drizzle-orm"
import Decimal from "decimal.js"
import { db, type DbExecutor } from "@/db"
import { taxCode, taxRate } from "@/db/schema"
import { ValidationError } from "../shared/errors"
import { toDecimal } from "../shared/money"

export interface TaxSnapshot {
  taxCodeId: string
  taxCode: string
  taxName: string
  taxType: string
  taxRateId: string
  ratePercent: string
  dppNumerator: string
  dppDenominator: string
  effectiveFrom: string
  legalBasis: string | null
  verified: boolean
  baseAmount: string
  dppAmount: string
  taxAmount: string
  totalAmount: string
}

/**
 * TAX-01: Ambil tarif pajak yang berlaku pada transactionDate dari konfigurasi DB.
 * Tidak ada tarif atau faktor DPP yang ditulis di dalam kode.
 */
export async function resolveEffectiveTaxRate(
  taxCodeId: string,
  transactionDate: string,
  executor: DbExecutor = db,
) {
  const [code] = await executor.select().from(taxCode).where(eq(taxCode.id, taxCodeId))
  if (!code) {
    throw new ValidationError(`Kode pajak ${taxCodeId} tidak ditemukan.`)
  }

  const [rate] = await executor
    .select()
    .from(taxRate)
    .where(
      and(
        eq(taxRate.taxCodeId, taxCodeId),
        lte(taxRate.effectiveFrom, transactionDate),
        or(isNull(taxRate.effectiveTo), gte(taxRate.effectiveTo, transactionDate)),
      ),
    )
    .orderBy(desc(taxRate.effectiveFrom))
    .limit(1)

  if (!rate) {
    throw new ValidationError(
      `Tidak ada tarif pajak ${code.code} yang berlaku pada tanggal ${transactionDate}.`,
    )
  }

  return { code, rate }
}

/**
 * TAX-01: Hitung DPP dan nilai pajak menggunakan pembilang/penyebut dari DB (Decimal).
 * Contoh (bila tarif 12% faktor 11/12): 1.000.000 -> DPP 916.666,67 -> PPN 110.000,00.
 */
export async function calculateTaxSnapshot(
  taxCodeId: string,
  baseAmount: string,
  transactionDate: string,
  executor: DbExecutor = db,
): Promise<TaxSnapshot> {
  const { code, rate } = await resolveEffectiveTaxRate(taxCodeId, transactionDate, executor)
  const base = toDecimal(baseAmount)
  const num = toDecimal(rate.dppNumerator)
  const den = toDecimal(rate.dppDenominator)
  const pct = toDecimal(rate.ratePercent)

  // Hitung DPP exact sebelum pembulatan untuk nilai pajak (agar 1.000.000 * 11/12 * 12% = 110.000 tepat)
  const exactDpp = base.mul(num).div(den)
  const exactTax = exactDpp.mul(pct).div(new Decimal(100))

  const dppRounded = exactDpp.toFixed(2)
  const taxRounded = exactTax.toFixed(2)
  const totalRounded = base.plus(new Decimal(taxRounded)).toFixed(2)

  return {
    taxCodeId: code.id,
    taxCode: code.code,
    taxName: code.name,
    taxType: code.taxType,
    taxRateId: rate.id,
    ratePercent: rate.ratePercent,
    dppNumerator: rate.dppNumerator,
    dppDenominator: rate.dppDenominator,
    effectiveFrom: rate.effectiveFrom,
    legalBasis: rate.legalBasis,
    verified: rate.verified,
    baseAmount: base.toFixed(2),
    dppAmount: dppRounded,
    taxAmount: taxRounded,
    totalAmount: totalRounded,
  }
}
