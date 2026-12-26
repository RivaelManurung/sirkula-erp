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
 * ADM-13: Menjalankan pemeriksaan invariant fondasi (F0) dan inti (F1) dari PRD bagian 8.3.
 */
export async function runF0InvariantChecks(
  executor: DbExecutor = db,
): Promise<InvariantCheckResult[]> {
  return runAllInvariantChecks(executor)
}

export async function runAllInvariantChecks(
  executor: DbExecutor = db,
): Promise<InvariantCheckResult[]> {
  const results: InvariantCheckResult[] = []

  // INV-T01: Tiap jurnal total debit = total kredit (journal_line & doc_ledger_event)
  const t01Journal = await executor.execute(sql`
    SELECT e.id, COALESCE(SUM(l.debit), 0)::text AS debit, COALESCE(SUM(l.credit), 0)::text AS credit
    FROM journal_entry e
    LEFT JOIN journal_line l ON l.entry_id = e.id
    GROUP BY e.id
    HAVING COALESCE(SUM(l.debit), 0) <> COALESCE(SUM(l.credit), 0) OR COUNT(l.id) < 2
  `)
  const t01Doc = await executor.execute(sql`
    SELECT id FROM doc_ledger_event WHERE debit <> credit OR debit < 0 OR credit < 0
  `)
  results.push({
    id: "INV-T01",
    label: "Tiap jurnal seimbang (total debit = total kredit)",
    ok: t01Journal.rows.length === 0 && t01Doc.rows.length === 0,
    violations: t01Journal.rows.length + t01Doc.rows.length,
    detail:
      t01Journal.rows.length > 0 ? JSON.stringify(t01Journal.rows.slice(0, 5)) : undefined,
  })

  // INV-T02: Neraca saldo seimbang secara keseluruhan
  const t02 = await executor.execute(sql`
    SELECT COALESCE(SUM(debit), 0)::text AS total_debit,
           COALESCE(SUM(credit), 0)::text AS total_credit
    FROM journal_line
    HAVING COALESCE(SUM(debit), 0) <> COALESCE(SUM(credit), 0)
  `)
  results.push({
    id: "INV-T02",
    label: "Neraca saldo seimbang (SUM debit = SUM kredit)",
    ok: t02.rows.length === 0,
    violations: t02.rows.length,
    detail: t02.rows.length > 0 ? JSON.stringify(t02.rows) : undefined,
  })

  // INV-T03: Aset = Kewajiban + Ekuitas (+ Laba Berjalan = Pendapatan - Beban)
  const t03 = await executor.execute(sql`
    WITH totals AS (
      SELECT
        COALESCE(SUM(CASE WHEN a.type = 'asset' THEN l.debit - l.credit ELSE 0 END), 0) AS assets,
        COALESCE(SUM(CASE WHEN a.type = 'liability' THEN l.credit - l.debit ELSE 0 END), 0) AS liabilities,
        COALESCE(SUM(CASE WHEN a.type = 'equity' THEN l.credit - l.debit ELSE 0 END), 0) AS equity,
        COALESCE(SUM(CASE WHEN a.type = 'revenue' THEN l.credit - l.debit ELSE 0 END), 0) AS revenue,
        COALESCE(SUM(CASE WHEN a.type = 'expense' THEN l.debit - l.credit ELSE 0 END), 0) AS expense
      FROM journal_line l
      JOIN account a ON a.id = l.account_id
    )
    SELECT assets::text, liabilities::text, equity::text, (revenue - expense)::text AS current_earnings
    FROM totals
    WHERE assets <> (liabilities + equity + revenue - expense)
  `)
  results.push({
    id: "INV-T03",
    label: "Aset = Kewajiban + Ekuitas (termasuk laba berjalan)",
    ok: t03.rows.length === 0,
    violations: t03.rows.length,
    detail: t03.rows.length > 0 ? JSON.stringify(t03.rows) : undefined,
  })

  // INV-T04: stock_balance.qty = SUM(qty_delta) dan stock_balance.value = SUM(value_delta)
  const t04 = await executor.execute(sql`
    WITH ledger AS (
      SELECT item_id, warehouse_id,
             COALESCE(SUM(qty_delta), 0) AS sum_qty,
             COALESCE(SUM(value_delta), 0) AS sum_val
      FROM stock_ledger
      GROUP BY item_id, warehouse_id
    )
    SELECT COALESCE(b.item_id, l.item_id) AS item_id,
           COALESCE(b.warehouse_id, l.warehouse_id) AS warehouse_id,
           COALESCE(b.qty, 0)::text AS bal_qty,
           COALESCE(l.sum_qty, 0)::text AS led_qty,
           COALESCE(b.value, 0)::text AS bal_val,
           COALESCE(l.sum_val, 0)::text AS led_val
    FROM stock_balance b
    FULL OUTER JOIN ledger l ON l.item_id = b.item_id AND l.warehouse_id = b.warehouse_id
    WHERE COALESCE(b.qty, 0) <> COALESCE(l.sum_qty, 0)
       OR COALESCE(b.value, 0) <> COALESCE(l.sum_val, 0)
  `)
  results.push({
    id: "INV-T04",
    label: "stock_balance cocok dengan penjumlahan stock_ledger per barang-gudang",
    ok: t04.rows.length === 0,
    violations: t04.rows.length,
    detail: t04.rows.length > 0 ? JSON.stringify(t04.rows.slice(0, 5)) : undefined,
  })

  // INV-T05: qty >= 0; qty = 0 berarti value = 0
  const t05 = await executor.execute(sql`
    SELECT item_id, warehouse_id, qty::text, value::text
    FROM stock_balance
    WHERE qty < 0 OR (qty = 0 AND value <> 0)
  `)
  results.push({
    id: "INV-T05",
    label: "Stok tidak negatif; qty = 0 berarti nilai = 0",
    ok: t05.rows.length === 0,
    violations: t05.rows.length,
    detail: t05.rows.length > 0 ? JSON.stringify(t05.rows.slice(0, 5)) : undefined,
  })

  // INV-T06: Total nilai stock_ledger = saldo akun kontrol persediaan di buku besar
  const t06 = await executor.execute(sql`
    WITH sl AS (
      SELECT COALESCE(SUM(value_delta), 0) AS stock_total FROM stock_ledger
    ),
    gl AS (
      SELECT COALESCE(SUM(l.debit - l.credit), 0) AS gl_total
      FROM journal_line l
      JOIN account a ON a.id = l.account_id
      WHERE a.control_type = 'inventory'
    )
    SELECT sl.stock_total::text, gl.gl_total::text
    FROM sl, gl
    WHERE sl.stock_total <> gl.gl_total
  `)
  results.push({
    id: "INV-T06",
    label: "Total nilai stock ledger = saldo akun persediaan di buku besar",
    ok: t06.rows.length === 0,
    violations: t06.rows.length,
    detail: t06.rows.length > 0 ? JSON.stringify(t06.rows) : undefined,
  })

  // INV-T08: Draft = 0 entri ledger; posted = tepat 1 set; cancelled = asli + pembalik bernetto nol
  const t08Doc = await executor.execute(sql`
    SELECT d.id, d.status
    FROM doc_record d
    LEFT JOIN doc_ledger_event e ON e.doc_id = d.id
    GROUP BY d.id, d.status
    HAVING
      (d.status IN ('draft', 'pending_approval', 'approved') AND COUNT(e.id) > 0)
      OR (d.status = 'posted' AND (COUNT(e.id) FILTER (WHERE e.purpose = 'post') <> 1 OR COUNT(e.id) FILTER (WHERE e.purpose = 'reverse') <> 0))
      OR (d.status = 'cancelled' AND (COUNT(e.id) FILTER (WHERE e.purpose = 'post') <> 1 OR COUNT(e.id) FILTER (WHERE e.purpose = 'reverse') <> 1 OR COALESCE(SUM(CASE WHEN e.purpose = 'post' THEN e.debit ELSE -e.debit END), 0) <> 0))
  `)
  const t08StockDoc = await executor.execute(sql`
    SELECT d.id, d.doc_type, d.status,
           COUNT(sl.id)::int AS sl_cnt,
           COALESCE(SUM(sl.qty_delta), 0)::text AS net_qty
    FROM stock_document d
    LEFT JOIN stock_ledger sl ON sl.doc_id = d.id AND sl.doc_type = d.doc_type
    GROUP BY d.id, d.doc_type, d.status
    HAVING
      (d.status IN ('draft', 'counting', 'reviewed') AND COUNT(sl.id) > 0)
      OR (d.status = 'posted' AND COUNT(sl.id) FILTER (WHERE sl.purpose = 'post') = 0)
      OR (d.status = 'cancelled' AND COALESCE(SUM(sl.qty_delta), 0) <> 0)
  `)
  const t08Draft = await executor.execute(sql`
    SELECT d.id, d.status
    FROM journal_draft d
    LEFT JOIN journal_entry e ON e.source_id = d.id AND e.source_type = d.doc_type
    GROUP BY d.id, d.status
    HAVING
      (d.status = 'draft' AND COUNT(e.id) > 0)
      OR (d.status = 'posted' AND (COUNT(e.id) FILTER (WHERE e.purpose = 'post') <> 1 OR COUNT(e.id) FILTER (WHERE e.purpose = 'reverse') <> 0))
      OR (d.status = 'cancelled' AND d.journal_entry_id IS NOT NULL AND COUNT(e.id) FILTER (WHERE e.purpose = 'reverse') <> 1)
  `)
  const t08Violations = t08Doc.rows.length + t08StockDoc.rows.length + t08Draft.rows.length
  results.push({
    id: "INV-T08",
    label: "Status dokumen cocok dengan entri ledger (draft=0, posted=1, cancelled=netto 0)",
    ok: t08Violations === 0,
    violations: t08Violations,
  })

  // INV-T09: Tidak ada entri ledger yang dibuat setelah periode dikunci
  const t09Doc = await executor.execute(sql`
    SELECT e.id FROM doc_ledger_event e
    JOIN accounting_period p ON p.id = e.period_id
    WHERE p.status = 'locked' AND p.locked_at IS NOT NULL AND e.created_at > p.locked_at
  `)
  const t09Journal = await executor.execute(sql`
    SELECT e.id FROM journal_entry e
    JOIN accounting_period p ON p.id = e.period_id
    WHERE p.status = 'locked' AND p.locked_at IS NOT NULL AND e.created_at > p.locked_at
  `)
  results.push({
    id: "INV-T09",
    label: "Tidak ada entri ledger bertanggal periode terkunci yang dibuat setelah dikunci",
    ok: t09Doc.rows.length === 0 && t09Journal.rows.length === 0,
    violations: t09Doc.rows.length + t09Journal.rows.length,
  })

  // INV-T10: Trigger append-only terpasang di semua tabel ledger & audit
  const t10 = await executor.execute(sql`
    SELECT tgname FROM pg_trigger
    WHERE tgname IN (
      'trg_audit_log_append_only',
      'trg_doc_ledger_event_append_only',
      'trg_journal_entry_append_only',
      'trg_journal_line_append_only',
      'trg_stock_ledger_append_only'
    )
  `)
  results.push({
    id: "INV-T10",
    label: "Trigger append-only aktif pada audit_log, doc_ledger_event, journal_entry, journal_line, stock_ledger",
    ok: t10.rows.length === 5,
    violations: 5 - t10.rows.length,
  })

  return results
}
