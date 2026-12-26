package system

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type InvariantCheckResult struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type InvariantReport struct {
	OK     bool                   `json:"ok"`
	Checks []InvariantCheckResult `json:"checks"`
}

// RunF0Invariants verifies INV-T08, INV-T09, INV-T10, and INV-T12 on real Postgres.
func RunCoreInvariants(ctx context.Context, pool *pgxpool.Pool) (*InvariantReport, error) {
	checks := []InvariantCheckResult{}
	allOK := true

	// INV-T08: draft/pending/approved => 0 ledger rows; posted => 1 post row; cancelled => post + reverse net zero.
	var invT08Bad int
	err := pool.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT d.id
			FROM doc_record d
			LEFT JOIN doc_ledger_event e ON e.doc_id = d.id
			GROUP BY d.id, d.status
			HAVING
				(d.status IN ('draft', 'pending_approval', 'approved') AND count(e.id) <> 0)
				OR (d.status = 'posted' AND count(e.id) FILTER (WHERE e.purpose = 'post') <> 1)
				OR (d.status = 'posted' AND count(e.id) FILTER (WHERE e.purpose = 'reverse') <> 0)
				OR (d.status = 'cancelled' AND count(e.id) FILTER (WHERE e.purpose = 'post') <> 1)
				OR (d.status = 'cancelled' AND count(e.id) FILTER (WHERE e.purpose = 'reverse') <> 1)
				OR (d.status = 'cancelled' AND COALESCE(sum(CASE WHEN e.purpose = 'post' THEN e.debit ELSE -e.debit END), 0) <> 0)
		) bad
	`).Scan(&invT08Bad)
	if err != nil {
		return nil, err
	}
	ledgerBad, err := countDocLedgerViolations(ctx, pool)
	if err != nil {
		return nil, err
	}
	invT08Bad += ledgerBad
	ok08 := invT08Bad == 0
	if !ok08 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T08",
		OK:     ok08,
		Detail: fmt.Sprintf("Pelanggaran status vs ledger dokumen: %d", invT08Bad),
	})

	// INV-T09: No ledger event created after its accounting period was locked (ignoring reopened periods).
	var invT09Bad int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM doc_ledger_event e
		JOIN accounting_period p ON p.id = e.period_id
		WHERE p.status = 'locked'
		  AND p.locked_at IS NOT NULL
		  AND e.created_at > p.locked_at
		  AND (p.reopened_at IS NULL OR e.created_at > p.reopened_at)
	`).Scan(&invT09Bad)
	if err != nil {
		return nil, err
	}
	var lateLedger int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT e.posting_date, e.created_at FROM journal_entry e WHERE e.source_type <> 'fiscal_year_closing' -- tutup tahun memang menulis ke periode terkunci
			UNION ALL SELECT s.posting_date, s.created_at FROM stock_ledger s
			UNION ALL SELECT o.posting_date, o.created_at FROM open_item_entry o
		) x JOIN accounting_period p ON x.posting_date BETWEEN p.start_date AND p.end_date
		WHERE p.status = 'locked' AND p.locked_at IS NOT NULL AND x.created_at > p.locked_at
		  AND (p.reopened_at IS NULL OR x.created_at > p.reopened_at)
	`).Scan(&lateLedger); err != nil {
		return nil, err
	}
	invT09Bad += lateLedger
	ok09 := invT09Bad == 0
	if !ok09 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T09",
		OK:     ok09,
		Detail: fmt.Sprintf("Entri dibuat setelah periode dikunci: %d", invT09Bad),
	})

	// INV-T10: Append-only triggers exist on audit_log and doc_ledger_event.
	var trgCount int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM pg_trigger t
		JOIN pg_class c ON c.oid = t.tgrelid
		WHERE t.tgname = 'trg_' || c.relname || '_append_only'
		  AND c.relname IN ('audit_log', 'doc_ledger_event', 'journal_entry', 'journal_line', 'stock_ledger', 'open_item_entry')
		  AND NOT t.tgisinternal AND t.tgenabled <> 'D'
	`).Scan(&trgCount)
	if err != nil {
		return nil, err
	}
	ok10 := trgCount == 6
	if !ok10 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T10",
		OK:     ok10,
		Detail: fmt.Sprintf("Trigger append-only aktif: %d/6", trgCount),
	})

	// INV-T12: Every doc_record (all statuses) has at least one audit log entry,
	// and every doc_ledger_event has a matching post/cancel audit log entry.
	var invT12DocBad int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM doc_record d
		WHERE NOT EXISTS (
			SELECT 1 FROM audit_log a
			WHERE a.entity = 'doc_record' AND a.entity_id = d.id
		)
	`).Scan(&invT12DocBad)
	if err != nil {
		return nil, err
	}
	var invT12LedgerBad int
	err = pool.QueryRow(ctx, `
		SELECT count(*)
		FROM doc_ledger_event e
		WHERE NOT EXISTS (
			SELECT 1 FROM audit_log a
			WHERE a.entity = 'doc_record'
			  AND a.entity_id = e.doc_id
			  AND a.action = CASE WHEN e.purpose = 'post' THEN 'doc_post' ELSE 'doc_cancel' END
		)
	`).Scan(&invT12LedgerBad)
	if err != nil {
		return nil, err
	}
	invT12Bad := invT12DocBad + invT12LedgerBad
	ok12 := invT12Bad == 0
	if !ok12 {
		allOK = false
	}
	checks = append(checks, InvariantCheckResult{
		ID:     "INV-T12",
		OK:     ok12,
		Detail: fmt.Sprintf("Dokumen tanpa jejak audit: %d, ledger event tanpa audit post/cancel: %d", invT12DocBad, invT12LedgerBad),
	})

	// Run F1 invariant checks (INV-T01..T06, T13..T16) when tables exist.
	masterChecks, masterOK, err := runMasterInvariants(ctx, pool)
	if err != nil {
		return nil, err
	}
	checks = append(checks, masterChecks...)
	if !masterOK {
		allOK = false
	}

	return &InvariantReport{OK: allOK, Checks: checks}, nil
}

// countDocLedgerViolations memeriksa INV-T08 pada ledger nyata. Dokumen dikenali dari tabel
// yang punya kolom status dan posted_by; ledger dicocokkan lewat source_id.
func countDocLedgerViolations(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	rows, err := pool.Query(ctx, `
		SELECT table_name::text FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name IN ('id', 'status', 'posted_by')
		GROUP BY table_name HAVING count(*) = 3 ORDER BY table_name
	`)
	if err != nil {
		return 0, err
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) == 0 {
		return 0, err
	}
	parts := make([]string, len(tables))
	for i, t := range tables {
		parts[i] = `SELECT id, status::text AS status FROM ` + pgx.Identifier{t}.Sanitize()
	}
	var bad int
	err = pool.QueryRow(ctx, `WITH doc AS (`+strings.Join(parts, " UNION ALL ")+`)
		SELECT
			-- belum diposting: tidak boleh punya entri ledger apa pun
			(SELECT count(*) FROM doc d WHERE d.status IN ('draft', 'pending_approval', 'approved') AND (
				EXISTS (SELECT 1 FROM journal_entry e WHERE e.source_id = d.id)
				OR EXISTS (SELECT 1 FROM stock_ledger s WHERE s.source_id = d.id)
				OR EXISTS (SELECT 1 FROM open_item_entry o WHERE o.source_id = d.id)))
			-- diposting: jurnal posting tidak boleh sudah dibalik
			+ (SELECT count(*) FROM doc d WHERE d.status = 'posted' AND EXISTS (
				SELECT 1 FROM journal_entry e JOIN journal_entry r ON r.reverses_id = e.id
				WHERE e.source_id = d.id AND e.purpose = 'post'))
			-- dibatalkan: jurnal posting harus dibalik, open item dan qty stok bernetto nol
			+ (SELECT count(*) FROM doc d WHERE d.status = 'cancelled' AND EXISTS (
				SELECT 1 FROM journal_entry e WHERE e.source_id = d.id AND e.purpose = 'post' AND e.reverses_id IS NULL
					AND NOT EXISTS (SELECT 1 FROM journal_entry r WHERE r.reverses_id = e.id
						OR (r.source_type = e.source_type AND r.source_id = e.source_id AND r.purpose = 'reverse'))))
			+ (SELECT count(*) FROM (
				SELECT o.source_id FROM open_item_entry o JOIN doc d ON d.id = o.source_id AND d.status = 'cancelled'
				GROUP BY o.source_id, o.target_type, o.target_id, o.kind HAVING sum(o.amount) <> 0) x)
			+ (SELECT count(*) FROM (
				SELECT s.source_id FROM stock_ledger s JOIN doc d ON d.id = s.source_id AND d.status = 'cancelled'
				GROUP BY s.source_id, s.item_id HAVING sum(s.qty_delta) <> 0) y)
			-- dibatalkan tanpa gerakan stok: jurnalnya harus bernetto nol per akun dan cabang
			+ (SELECT count(*) FROM (
				SELECT e.source_id FROM journal_entry e
				JOIN doc d ON d.id = e.source_id AND d.status = 'cancelled'
				JOIN journal_line l ON l.entry_id = e.id
				WHERE NOT EXISTS (SELECT 1 FROM stock_ledger s WHERE s.source_id = e.source_id)
				GROUP BY e.source_id, l.account_id, l.branch_id HAVING sum(l.debit) <> sum(l.credit)) z)
	`).Scan(&bad)
	return bad, err
}

func runMasterInvariants(ctx context.Context, pool *pgxpool.Pool) ([]InvariantCheckResult, bool, error) {
	var hasJournal bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.journal_entry') IS NOT NULL`).Scan(&hasJournal); err != nil || !hasJournal {
		return nil, true, err
	}

	checks := []InvariantCheckResult{}
	allOK := true
	add := func(id string, bad int, msg string) {
		ok := bad == 0
		if !ok {
			allOK = false
		}
		checks = append(checks, InvariantCheckResult{ID: id, OK: ok, Detail: fmt.Sprintf("%s: %d", msg, bad)})
	}

	// INV-T01: Every journal entry has SUM(debit) = SUM(credit).
	var badT01 int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT e.id
			FROM journal_entry e
			LEFT JOIN journal_line l ON l.entry_id = e.id
			GROUP BY e.id
			HAVING COALESCE(sum(l.debit), 0) <> COALESCE(sum(l.credit), 0) OR count(l.id) < 2
		) t
	`).Scan(&badT01); err != nil {
		return nil, false, err
	}
	add("INV-T01", badT01, "Jurnal tidak seimbang (debit != kredit)")

	// INV-T02: Trial balance balanced across all posted lines.
	var badT02 int
	if err := pool.QueryRow(ctx, `
		SELECT CASE WHEN COALESCE(sum(debit), 0) = COALESCE(sum(credit), 0) THEN 0 ELSE 1 END
		FROM journal_line
	`).Scan(&badT02); err != nil {
		return nil, false, err
	}
	add("INV-T02", badT02, "Neraca saldo tidak seimbang")

	// INV-T03: Asset = Liability + Equity + Income - Expense.
	var badT03 int
	if err := pool.QueryRow(ctx, `
		SELECT CASE WHEN COALESCE(sum(
			CASE a.root_type
				WHEN 'asset' THEN l.debit - l.credit
				WHEN 'expense' THEN l.debit - l.credit
				ELSE l.debit - l.credit
			END
		), 0) = 0 THEN 0 ELSE 1 END
		FROM journal_line l
		JOIN account a ON a.id = l.account_id
	`).Scan(&badT03); err != nil {
		return nil, false, err
	}
	add("INV-T03", badT03, "Persamaan akuntansi (Aset = Kewajiban + Ekuitas + Laba Berjalan)")

	// INV-T04: stock_balance matches SUM(stock_ledger) per item-warehouse.
	var badT04 int
	if err := pool.QueryRow(ctx, `
		WITH agg AS (
			SELECT item_id, warehouse_id, COALESCE(sum(qty_delta), 0) AS qty, COALESCE(sum(value_delta), 0) AS val
			FROM stock_ledger
			GROUP BY item_id, warehouse_id
		)
		SELECT count(*)
		FROM stock_balance b
		FULL OUTER JOIN agg a ON a.item_id = b.item_id AND a.warehouse_id = b.warehouse_id
		WHERE COALESCE(b.qty, 0) <> COALESCE(a.qty, 0)
		   OR COALESCE(b.value, 0) <> COALESCE(a.val, 0)
	`).Scan(&badT04); err != nil {
		return nil, false, err
	}
	add("INV-T04", badT04, "Selisih stock_balance vs SUM(stock_ledger)")

	// INV-T05: qty >= 0; qty = 0 => value = 0.
	var badT05 int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM stock_balance
		WHERE qty < 0 OR (qty = 0 AND value <> 0)
	`).Scan(&badT05); err != nil {
		return nil, false, err
	}
	add("INV-T05", badT05, "Saldo stok negatif atau qty=0 dengan nilai<>0")

	// INV-T06: Total stock_ledger value = GL balance of stock/stock_transit accounts.
	var badT06 int
	if err := pool.QueryRow(ctx, `
		SELECT CASE WHEN
			COALESCE((SELECT sum(value_delta) FROM stock_ledger), 0)
			= COALESCE((
				SELECT sum(l.debit - l.credit)
				FROM journal_line l
				JOIN account a ON a.id = l.account_id
				WHERE a.account_type IN ('stock', 'stock_transit')
			), 0)
		THEN 0 ELSE 1 END
	`).Scan(&badT06); err != nil {
		return nil, false, err
	}
	add("INV-T06", badT06, "Selisih total nilai stock ledger vs buku besar persediaan")

	// INV-T13: Every journal entry balanced per branch.
	var badT13 int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT entry_id, branch_id
			FROM journal_line
			GROUP BY entry_id, branch_id
			HAVING sum(debit) <> sum(credit)
		) t
	`).Scan(&badT13); err != nil {
		return nil, false, err
	}
	add("INV-T13", badT13, "Jurnal tidak seimbang per cabang")

	// INV-T14: Batch balance >= 0 and SUM(batch balance) = stock_balance.qty for batch-tracked items.
	var badT14 int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM stock_batch_balance WHERE qty < 0
	`).Scan(&badT14); err != nil {
		return nil, false, err
	}
	var badT14Sum int
	if err := pool.QueryRow(ctx, `
		WITH bb AS (
			SELECT item_id, warehouse_id, COALESCE(sum(qty), 0) AS qty
			FROM stock_batch_balance
			GROUP BY item_id, warehouse_id
		)
		SELECT count(*)
		FROM stock_balance b
		JOIN item i ON i.id = b.item_id
		LEFT JOIN bb ON bb.item_id = b.item_id AND bb.warehouse_id = b.warehouse_id
		WHERE i.has_batch = true
		  AND b.qty <> COALESCE(bb.qty, 0)
	`).Scan(&badT14Sum); err != nil {
		return nil, false, err
	}
	add("INV-T14", badT14+badT14Sum, "Selisih atau saldo batch negatif")

	// INV-T15: Serials with status='di_gudang' per item-warehouse = stock_balance.qty for serial-tracked items.
	var badT15 int
	if err := pool.QueryRow(ctx, `
		WITH sc AS (
			SELECT item_id, warehouse_id, count(*)::numeric(20,6) AS qty
			FROM serial
			WHERE status IN ('di_gudang', 'dalam_perjalanan') AND warehouse_id IS NOT NULL
			GROUP BY item_id, warehouse_id
		)
		SELECT count(*)
		FROM stock_balance b
		JOIN item i ON i.id = b.item_id
		LEFT JOIN sc ON sc.item_id = b.item_id AND sc.warehouse_id = b.warehouse_id
		WHERE i.has_serial = true
		  AND b.qty <> COALESCE(sc.qty, 0)
	`).Scan(&badT15); err != nil {
		return nil, false, err
	}
	add("INV-T15", badT15, "Selisih jumlah seri di gudang vs stock_balance")

	// INV-T16: Open item targets do not flip sign.
	// Invoices, bills, advances, and debit notes stay >= 0; credit notes (direction='credit')
	// naturally carry a negative balance (reducing AR) until allocated/refunded, so they stay <= 0.
	var badT16 int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM (
			SELECT o.target_type, o.target_id, o.kind, sum(o.amount) AS rem,
			       COALESCE(cn.direction, '') AS cn_dir
			FROM open_item_entry o
			LEFT JOIN credit_note cn ON o.target_type = 'credit_note' AND cn.id = o.target_id
			GROUP BY o.target_type, o.target_id, o.kind, cn.direction
			HAVING CASE
				WHEN o.target_type = 'credit_note' AND COALESCE(cn.direction, '') = 'credit' THEN sum(o.amount) > 0
				ELSE sum(o.amount) < 0
			END
		) t
	`).Scan(&badT16); err != nil {
		return nil, false, err
	}
	add("INV-T16", badT16, "Sisa open item berbalik tanda")

	// INV-T07 (F2): Saldo akun piutang/utang/uang muka = jumlah open_item_entry; saldo GRNI = penerimaan belum ditagih.
	var hasPurchasing bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.goods_receipt_line') IS NOT NULL`).Scan(&hasPurchasing); err == nil && hasPurchasing {
		var badT07 int
		if err := pool.QueryRow(ctx, `
			SELECT count(*) FROM (
				SELECT a.id,
					COALESCE((
						SELECT sum(CASE WHEN a.root_type = 'liability' THEN jl.credit - jl.debit ELSE jl.debit - jl.credit END)
						FROM journal_line jl WHERE jl.account_id = a.id
					), 0)::numeric(20,2) AS gl,
					COALESCE((SELECT sum(o.amount) FROM open_item_entry o WHERE o.account_id = a.id), 0)::numeric(20,2) AS oi
				FROM account a
				WHERE a.account_type IN ('receivable', 'payable', 'advance_customer', 'advance_supplier')
			) t WHERE t.gl <> t.oi
		`).Scan(&badT07); err != nil {
			return nil, false, err
		}
		add("INV-T07", badT07, "Saldo GL akun kontrol tidak sama dengan open item")

		var grniBad int
		if err := pool.QueryRow(ctx, `
			WITH grni AS (
				SELECT a.id,
					COALESCE((SELECT sum(jl.credit - jl.debit) FROM journal_line jl WHERE jl.account_id = a.id), 0) AS gl
				FROM account a WHERE a.account_type = 'grni'
			), expected AS (
				SELECT
					COALESCE((SELECT sum(l.line_value) FROM goods_receipt_line l JOIN goods_receipt g ON g.id = l.receipt_id WHERE g.status = 'posted'), 0)
					- COALESCE((SELECT sum(l.grni_amount) FROM vendor_bill_line l JOIN vendor_bill b ON b.id = l.bill_id WHERE b.status = 'posted'), 0)
					- COALESCE((SELECT sum(l.grni_amount) FROM purchase_return_line l JOIN purchase_return r ON r.id = l.return_id WHERE r.status = 'posted'), 0) AS val
			)
			SELECT CASE WHEN (SELECT count(*) FROM grni) = 0 THEN 0
				WHEN (SELECT COALESCE(sum(gl), 0) FROM grni) = (SELECT val FROM expected) THEN 0 ELSE 1 END
		`).Scan(&grniBad); err != nil {
			return nil, false, err
		}
		add("INV-T07-GRNI", grniBad, "Saldo GL akun GRNI tidak sama dengan penerimaan belum ditagih")
	}

	// INV-T17 (F3): stock_balance.reserved_qty = jumlah sisa reservasi aktif.
	var hasReservation bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.stock_reservation') IS NOT NULL`).Scan(&hasReservation); err == nil && hasReservation {
		var badT17 int
		if err := pool.QueryRow(ctx, `
			SELECT count(*)
			FROM (
				SELECT b.item_id, b.warehouse_id, b.reserved_qty, COALESCE(r.res_qty, 0) AS expected_qty
				FROM stock_balance b
				LEFT JOIN (
					SELECT item_id, warehouse_id, sum(GREATEST(qty - qty_delivered, 0)) AS res_qty
					FROM stock_reservation
					WHERE status = 'aktif'
					GROUP BY item_id, warehouse_id
				) r ON r.item_id = b.item_id AND r.warehouse_id = b.warehouse_id
				UNION
				SELECT r.item_id, r.warehouse_id, COALESCE(b.reserved_qty, 0) AS reserved_qty, r.res_qty AS expected_qty
				FROM (
					SELECT item_id, warehouse_id, sum(GREATEST(qty - qty_delivered, 0)) AS res_qty
					FROM stock_reservation
					WHERE status = 'aktif'
					GROUP BY item_id, warehouse_id
				) r
				LEFT JOIN stock_balance b ON b.item_id = r.item_id AND b.warehouse_id = r.warehouse_id
			) t
			WHERE t.reserved_qty <> t.expected_qty
		`).Scan(&badT17); err != nil {
			return nil, false, err
		}
		add("INV-T17", badT17, "Selisih reserved_qty vs jumlah sisa reservasi aktif")
	}

	return checks, allOK, nil
}
