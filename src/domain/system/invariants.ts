import { sql } from "drizzle-orm"
import { db, type DbExecutor } from "@/db"

export interface InvariantCheckResult {
  id: string
  label: string
  ok: boolean
  violations: number
  detail?: string
}

/**
 * Menjalankan pemeriksaan invariant fondasi F0 (bagian 8.3).
 */
export async function runF0InvariantChecks(
  executor: DbExecutor = db,
): Promise<InvariantCheckResult[]> {
  const results: InvariantCheckResult[] = []

  // INV-T08: Draft = 0 entri ledger; posted = tepat 1 set (post); cancelled = post + reverse bernetto nol.
  const t08 = await executor.execute(sql`
    SELECT d.id, d.status,
           COUNT(e.id) FILTER (WHERE e.purpose = 'post')::int AS post_cnt,
           COUNT(e.id) FILTER (WHERE e.purpose = 'reverse')::int AS rev_cnt,
           COALESCE(SUM(CASE WHEN e.purpose = 'post' THEN e.debit ELSE -e.debit END), 0)::text AS net_debit
    FROM doc_record d
    LEFT JOIN doc_ledger_event e ON e.doc_id = d.id
    GROUP BY d.id, d.status
    HAVING
      (d.status IN ('draft', 'pending_approval', 'approved') AND COUNT(e.id) > 0)
      OR (d.status = 'posted' AND (COUNT(e.id) FILTER (WHERE e.purpose = 'post') <> 1 OR COUNT(e.id) FILTER (WHERE e.purpose = 'reverse') <> 0))
      OR (d.status = 'cancelled' AND (COUNT(e.id) FILTER (WHERE e.purpose = 'post') <> 1 OR COUNT(e.id) FILTER (WHERE e.purpose = 'reverse') <> 1 OR COALESCE(SUM(CASE WHEN e.purpose = 'post' THEN e.debit ELSE -e.debit END), 0) <> 0))
  `)
  results.push({
    id: "INV-T08",
    label: "Status dokumen cocok dengan entri ledger (draft=0, posted=1, cancelled=netto 0)",
    ok: t08.rows.length === 0,
    violations: t08.rows.length,
    detail: t08.rows.length > 0 ? JSON.stringify(t08.rows.slice(0, 5)) : undefined,
  })

  // INV-T09: Tidak ada entri ledger yang dibuat setelah periode dikunci.
  const t09 = await executor.execute(sql`
    SELECT e.id, p.code AS period_code
    FROM doc_ledger_event e
    JOIN accounting_period p ON p.id = e.period_id
    WHERE p.status = 'locked' AND p.locked_at IS NOT NULL AND e.created_at > p.locked_at
  `)
  results.push({
    id: "INV-T09",
    label: "Tidak ada entri ledger bertanggal periode terkunci yang dibuat setelah dikunci",
    ok: t09.rows.length === 0,
    violations: t09.rows.length,
  })

  // INV-T01 (subset F0): Setiap entri doc_ledger_event debit = credit
  const t01 = await executor.execute(sql`
    SELECT id FROM doc_ledger_event WHERE debit <> credit OR debit < 0 OR credit < 0
  `)
  results.push({
    id: "INV-T01",
    label: "Setiap entri ledger seimbang (debit = kredit)",
    ok: t01.rows.length === 0,
    violations: t01.rows.length,
  })

  // Trigger append-only terpasang (INV-T10 metadata check)
  const t10 = await executor.execute(sql`
    SELECT tgname FROM pg_trigger
    WHERE tgname IN ('trg_audit_log_append_only', 'trg_doc_ledger_event_append_only')
  `)
  results.push({
    id: "INV-T10",
    label: "Trigger append-only aktif pada audit_log dan doc_ledger_event",
    ok: t10.rows.length === 2,
    violations: 2 - t10.rows.length,
  })

  return results
}
