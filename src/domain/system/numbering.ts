import crypto from "node:crypto"
import { and, eq, sql } from "drizzle-orm"
import type { DbTx } from "@/db"
import { branch, docCounter } from "@/db/schema"
import { NotFoundError } from "../shared/errors"

const DEFAULT_PREFIXES: Record<string, string> = {
  DOC_TEST: "DT",
  SALES_ORDER: "SO",
  PURCHASE_ORDER: "PO",
  JOURNAL: "JU",
  OPENING_BALANCE: "SAJ",
  OPENING_STOCK: "SAS",
  STOCK_ADJUSTMENT: "ADJ",
  STOCK_COUNT: "OPN",
  STOCK_TRANSFER: "TRF",
  DELIVERY: "SJ",
  INVOICE: "SI",
  GOODS_RECEIPT: "GR",
  VENDOR_BILL: "VB",
}

export function formatDocNumber(
  template: string,
  params: { prefix: string; series: string; period: string; seq: number; padding: number },
): string {
  const seqStr = String(params.seq).padStart(params.padding, "0")
  return template
    .replaceAll("{PREFIX}", params.prefix)
    .replaceAll("{SERIES}", params.series)
    .replaceAll("{BRANCH}", params.series)
    .replaceAll("{PERIOD}", params.period)
    .replaceAll("{SEQ}", seqStr)
}

export function dateToCounterPeriod(dateStr: string): string {
  // Expects YYYY-MM-DD -> YYYYMM
  return dateStr.slice(0, 7).replace("-", "")
}

/**
 * ADM-06 & BR-10: Ambil nomor resmi dari tabel doc_counter di dalam transaksi posting.
 * Wajib dipanggil paling akhir sebelum commit untuk meminimalkan durasi lock counter.
 */
export async function allocateDocumentNumber(
  tx: DbTx,
  params: { docType: string; branchId: string; postingDate: string },
): Promise<string> {
  const period = dateToCounterPeriod(params.postingDate)
  const [br] = await tx
    .select({ id: branch.id, docSeries: branch.docSeries })
    .from(branch)
    .where(eq(branch.id, params.branchId))
  if (!br) throw new NotFoundError(`Cabang ${params.branchId} tidak ditemukan.`)

  const defaultPrefix = DEFAULT_PREFIXES[params.docType] ?? params.docType.slice(0, 3).toUpperCase()

  // Ensure counter row exists atomically
  await tx
    .insert(docCounter)
    .values({
      id: `ctr_${crypto.randomUUID()}`,
      docType: params.docType,
      branchId: params.branchId,
      period,
      prefix: defaultPrefix,
      nextSeq: 1,
      padding: 4,
      format: "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}",
    })
    .onConflictDoNothing({
      target: [docCounter.docType, docCounter.branchId, docCounter.period],
    })

  // Row lock FOR UPDATE on counter
  const locked = await tx.execute(
    sql`SELECT id, prefix, next_seq, padding, format
        FROM doc_counter
        WHERE doc_type = ${params.docType}
          AND branch_id = ${params.branchId}
          AND period = ${period}
        FOR UPDATE`,
  )
  const row = locked.rows[0] as {
    id: string
    prefix: string
    next_seq: number
    padding: number
    format: string
  }

  const seq = Number(row.next_seq)
  await tx
    .update(docCounter)
    .set({ nextSeq: seq + 1, updatedAt: new Date() })
    .where(eq(docCounter.id, row.id))

  return formatDocNumber(row.format, {
    prefix: row.prefix,
    series: br.docSeries,
    period,
    seq,
    padding: Number(row.padding),
  })
}

export async function updateDocCounterConfig(
  tx: DbTx,
  params: {
    docType: string
    branchId: string
    period: string
    prefix: string
    padding: number
    format: string
  },
) {
  const existing = await tx
    .select()
    .from(docCounter)
    .where(
      and(
        eq(docCounter.docType, params.docType),
        eq(docCounter.branchId, params.branchId),
        eq(docCounter.period, params.period),
      ),
    )

  if (existing.length > 0) {
    const [updated] = await tx
      .update(docCounter)
      .set({
        prefix: params.prefix,
        padding: params.padding,
        format: params.format,
        updatedAt: new Date(),
      })
      .where(eq(docCounter.id, existing[0].id))
      .returning()
    return { before: existing[0], after: updated }
  }

  const [created] = await tx
    .insert(docCounter)
    .values({
      id: `ctr_${crypto.randomUUID()}`,
      docType: params.docType,
      branchId: params.branchId,
      period: params.period,
      prefix: params.prefix,
      nextSeq: 1,
      padding: params.padding,
      format: params.format,
    })
    .returning()
  return { before: null, after: created }
}
