package f5pos

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// ReturnLineInput describes an item quantity returned against an original POS sale (POS-06).
type ReturnLineInput struct {
	ItemID   string `json:"itemId"`
	UOMID    string `json:"uomId"`
	Qty      string `json:"qty"`
	BatchNo  string `json:"batchNo"`
	SerialNo string `json:"serialNo"`
}

// CreateReturnInput describes creating and posting a POS return (POS-06).
type CreateReturnInput struct {
	SessionID   string            `json:"sessionId"`
	PostingDate string            `json:"postingDate"`
	Notes       string            `json:"notes"`
	Lines       []ReturnLineInput `json:"lines"`
	Payments    []PaymentInput    `json:"payments"`
}

// CreateReturn creates and posts a POS return referencing an original posted sale,
// restoring stock and posting a reversal-style balanced journal (POS-06).
func (s *Service) CreateReturn(ctx context.Context, actor *auth.Actor, originalSaleID string, in CreateReturnInput, meta system.AuditMeta) (*POSSale, error) {
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:post", "invoices_payments:create"}, ""); err != nil {
		return nil, err
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal harus ada satu baris barang retur.")
	}
	postingDate := strings.TrimSpace(in.PostingDate)
	if postingDate == "" {
		postingDate = todayUTC()
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var origSessionID, branchID, warehouseID, origKind, origStatus string
	var origCustomerID *string
	err = tx.QueryRow(ctx, `
		SELECT session_id, branch_id, warehouse_id, customer_id, kind, status
		FROM pos_sale
		WHERE id = $1
		FOR UPDATE
	`, originalSaleID).Scan(&origSessionID, &branchID, &warehouseID, &origCustomerID, &origKind, &origStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Transaksi POS asal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci transaksi POS asal.", err)
	}
	if !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if origKind != "sale" || origStatus != "posted" {
		return nil, shared.Conflict("Retur hanya dapat dibuat dari penjualan POS yang sudah diposting.")
	}

	sessionID := strings.TrimSpace(in.SessionID)
	if sessionID == "" {
		sessionID = origSessionID
	}
	var cashAccountID, sessBranch, sessStatus, expectedCashStr string
	err = tx.QueryRow(ctx, `
		SELECT branch_id, cash_account_id, status, expected_cash::text
		FROM pos_session
		WHERE id = $1
		FOR UPDATE
	`, sessionID).Scan(&sessBranch, &cashAccountID, &sessStatus, &expectedCashStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Sesi kasir tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci sesi kasir.", err)
	}
	if sessBranch != branchID {
		return nil, shared.BadRequest("Sesi kasir retur bukan milik cabang transaksi asal.")
	}
	if sessStatus != "open" {
		return nil, shared.Conflict("Sesi kasir sudah ditutup.")
	}

	if _, err := s.requireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	// Load original sale lines for price/tax/cost lookup & qty validation.
	type origLine struct {
		itemID    string
		itemType  string
		uomID     string
		qty       decimal.Decimal
		baseQty   decimal.Decimal
		unitPrice decimal.Decimal
		discAmt   decimal.Decimal
		taxCodeID *string
		taxAmt    decimal.Decimal
		lineTotal decimal.Decimal
		unitCost  decimal.Decimal
		cogsAmt   decimal.Decimal
	}
	oRows, err := tx.Query(ctx, `
		SELECT l.item_id, i.item_type, l.uom_id, l.qty::text, l.base_qty::text,
		       l.unit_price::text, l.discount_amount::text, l.tax_code_id, l.tax_amount::text,
		       l.line_total::text, l.unit_cost::text, l.cogs_amount::text
		FROM pos_sale_line l
		JOIN item i ON i.id = l.item_id
		WHERE l.sale_id = $1
	`, originalSaleID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris penjualan asal.", err)
	}
	origByItem := map[string]origLine{}
	for oRows.Next() {
		var ol origLine
		var qStr, bqStr, upStr, daStr, taStr, ltStr, ucStr, caStr string
		if err := oRows.Scan(&ol.itemID, &ol.itemType, &ol.uomID, &qStr, &bqStr, &upStr, &daStr, &ol.taxCodeID, &taStr, &ltStr, &ucStr, &caStr); err != nil {
			oRows.Close()
			return nil, shared.Internal("Gagal membaca baris asal.", err)
		}
		ol.qty, _ = decimal.NewFromString(qStr)
		ol.baseQty, _ = decimal.NewFromString(bqStr)
		ol.unitPrice, _ = decimal.NewFromString(upStr)
		ol.discAmt, _ = decimal.NewFromString(daStr)
		ol.taxAmt, _ = decimal.NewFromString(taStr)
		ol.lineTotal, _ = decimal.NewFromString(ltStr)
		ol.unitCost, _ = decimal.NewFromString(ucStr)
		ol.cogsAmt, _ = decimal.NewFromString(caStr)
		origByItem[ol.itemID] = ol
	}
	oRows.Close()

	// Load already-returned base quantities for this original sale.
	retRows, err := tx.Query(ctx, `
		SELECT rl.item_id, COALESCE(SUM(rl.base_qty), 0)::text
		FROM pos_sale_line rl
		JOIN pos_sale rs ON rs.id = rl.sale_id
		WHERE rs.original_sale_id = $1 AND rs.kind = 'return' AND rs.status = 'posted'
		GROUP BY rl.item_id
	`, originalSaleID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat retur.", err)
	}
	alreadyReturned := map[string]decimal.Decimal{}
	for retRows.Next() {
		var itemID, qtyStr string
		if err := retRows.Scan(&itemID, &qtyStr); err != nil {
			retRows.Close()
			return nil, shared.Internal("Gagal membaca baris riwayat retur.", err)
		}
		q, _ := decimal.NewFromString(qtyStr)
		alreadyReturned[itemID] = q
	}
	retRows.Close()

	type prepRetLine struct {
		lineNo    int
		id        string
		itemID    string
		itemType  string
		uomID     string
		qty       decimal.Decimal
		baseQty   decimal.Decimal
		unitPrice decimal.Decimal
		discAmt   decimal.Decimal
		taxCodeID *string
		taxAmt    decimal.Decimal
		lineTotal decimal.Decimal
		unitCost  decimal.Decimal
		cogsAmt   decimal.Decimal
		batchNo   *string
		serialNo  *string
	}
	prepLines := make([]prepRetLine, 0, len(in.Lines))
	subtotal := decimal.Zero
	discTotal := decimal.Zero
	taxTotal := decimal.Zero
	grandTotal := decimal.Zero
	cogsTotal := decimal.Zero
	taxByAccount := map[string]decimal.Decimal{}

	for i, l := range in.Lines {
		itemID := strings.TrimSpace(l.ItemID)
		ol, ok := origByItem[itemID]
		if !ok {
			return nil, shared.BadRequest(fmt.Sprintf("Barang pada baris retur %d tidak ada pada penjualan asal.", i+1))
		}
		qty, err := shared.ParseQty(l.Qty)
		if err != nil || !qty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Kuantitas retur baris %d harus lebih dari 0.", i+1))
		}
		uomID := strings.TrimSpace(l.UOMID)
		if uomID == "" {
			uomID = ol.uomID
		}
		factor, err := resolveUOMFactorTx(ctx, tx, itemID, uomID)
		if err != nil {
			return nil, err
		}
		baseQty := qty.Mul(factor).Round(6)
		remaining := ol.baseQty.Sub(alreadyReturned[itemID])
		if baseQty.GreaterThan(remaining) {
			return nil, shared.Conflict(fmt.Sprintf("Kuantitas retur baris %d (%s) melebihi sisa yang dapat diretur (%s).", i+1, baseQty.StringFixed(6), remaining.StringFixed(6)))
		}
		alreadyReturned[itemID] = alreadyReturned[itemID].Add(baseQty)

		ratio := baseQty.DivRound(ol.baseQty, 12)
		lineGross := shared.RoundMoney(qty.Mul(ol.unitPrice))
		lineDisc := shared.RoundMoney(ol.discAmt.Mul(ratio))
		lineTax := shared.RoundMoney(ol.taxAmt.Mul(ratio))
		lineTotal := shared.RoundMoney(ol.lineTotal.Mul(ratio))
		lineCOGS := shared.RoundMoney(ol.cogsAmt.Mul(ratio))

		subtotal = subtotal.Add(lineGross)
		discTotal = discTotal.Add(lineDisc)
		taxTotal = taxTotal.Add(lineTax)
		grandTotal = grandTotal.Add(lineTotal)
		cogsTotal = cogsTotal.Add(lineCOGS)

		if lineTax.IsPositive() && ol.taxCodeID != nil {
			tAcct, err := resolveTaxAccountTx(ctx, tx, *ol.taxCodeID)
			if err != nil {
				return nil, err
			}
			taxByAccount[tAcct] = taxByAccount[tAcct].Add(lineTax)
		}

		prepLines = append(prepLines, prepRetLine{
			lineNo:    i + 1,
			id:        shared.NewID("posl"),
			itemID:    itemID,
			itemType:  ol.itemType,
			uomID:     uomID,
			qty:       qty,
			baseQty:   baseQty,
			unitPrice: ol.unitPrice,
			discAmt:   lineDisc,
			taxCodeID: ol.taxCodeID,
			taxAmt:    lineTax,
			lineTotal: lineTotal,
			unitCost:  ol.unitCost,
			cogsAmt:   lineCOGS,
			batchNo:   nullIfEmpty(l.BatchNo),
			serialNo:  nullIfEmpty(l.SerialNo),
		})
	}

	// Default refund to cash for grandTotal if payments not provided.
	type prepPay struct {
		method        string
		bankAccountID *string
		amount        decimal.Decimal
		reference     *string
	}
	var pays []prepPay
	if len(in.Payments) == 0 {
		pays = append(pays, prepPay{method: "cash", amount: grandTotal})
	} else {
		paySum := decimal.Zero
		for i, p := range in.Payments {
			method := strings.ToLower(strings.TrimSpace(p.Method))
			if method != "cash" && method != "transfer" && method != "qris" && method != "edc" {
				return nil, shared.BadRequest(fmt.Sprintf("Metode refund #%d tidak valid.", i+1))
			}
			amt, err := shared.ParseMoney(p.Amount)
			if err != nil || !amt.IsPositive() {
				return nil, shared.BadRequest(fmt.Sprintf("Nominal refund #%d harus lebih dari 0.", i+1))
			}
			paySum = paySum.Add(amt)
			pays = append(pays, prepPay{
				method:        method,
				bankAccountID: nullIfEmpty(p.BankAccountID),
				amount:        amt,
				reference:     nullIfEmpty(p.Reference),
			})
		}
		if !paySum.Equal(grandTotal) {
			return nil, shared.BadRequest(fmt.Sprintf("Total refund (%s) harus sama dengan total retur (%s).", shared.FormatMoney(paySum), shared.FormatMoney(grandTotal)))
		}
	}

	retID := shared.NewID("pos")
	num, err := s.nextDocNumberTx(ctx, tx, "POSR", branchID, postingDate, "RTR")
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO pos_sale (
			id, number, session_id, branch_id, warehouse_id, customer_id,
			kind, original_sale_id, doc_date, posting_date,
			subtotal, discount_total, tax_total, grand_total, cogs_total,
			status, version, notes, created_by, posted_by, posted_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			'return', $7, $8::date, $8::date,
			$9::numeric, $10::numeric, $11::numeric, $12::numeric, $13::numeric,
			'posted', 1, $14, $15, $15, now()
		)
	`, retID, num, sessionID, branchID, warehouseID, origCustomerID,
		originalSaleID, postingDate,
		shared.FormatMoney(subtotal), shared.FormatMoney(discTotal), shared.FormatMoney(taxTotal),
		shared.FormatMoney(grandTotal), shared.FormatMoney(cogsTotal),
		nullIfEmpty(in.Notes), actor.ID,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan retur POS.", err)
	}

	// Post incoming stock movements.
	postingAt := time.Now().UTC()
	var stockAcctID string
	stockValTotal := decimal.Zero
	for _, l := range prepLines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO pos_sale_line (
				id, sale_id, line_no, item_id, uom_id, qty, base_qty, unit_price,
				discount_amount, tax_code_id, tax_amount, line_total,
				unit_cost, cogs_amount, batch_no, serial_no
			) VALUES (
				$1, $2, $3, $4, $5, $6::numeric, $7::numeric, $8::numeric,
				$9::numeric, $10, $11::numeric, $12::numeric,
				$13::numeric, $14::numeric, $15, $16
			)
		`, l.id, retID, l.lineNo, l.itemID, l.uomID, shared.FormatQty(l.qty), shared.FormatQty(l.baseQty), l.unitPrice.StringFixed(6),
			shared.FormatMoney(l.discAmt), l.taxCodeID, shared.FormatMoney(l.taxAmt), shared.FormatMoney(l.lineTotal),
			l.unitCost.StringFixed(6), shared.FormatMoney(l.cogsAmt), l.batchNo, l.serialNo,
		); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris retur POS.", err)
		}
		if l.itemType != "stock" {
			continue
		}
		if stockAcctID == "" {
			stockAcctID, err = inventory.ResolveStockAccountTx(ctx, tx, warehouseID)
			if err != nil {
				return nil, err
			}
		}
		var allocs []inventory.StockAllocation
		if l.batchNo != nil || l.serialNo != nil {
			allocs = append(allocs, inventory.StockAllocation{
				BatchNo:  l.batchNo,
				SerialNo: l.serialNo,
				BaseQty:  l.baseQty,
			})
		}
		valOverride := l.cogsAmt
		_, err = inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:        l.itemID,
			WarehouseID:   warehouseID,
			BranchID:      branchID,
			PostingAt:     postingAt,
			PostingDate:   postingDate,
			SourceType:    "pos_return",
			SourceID:      retID,
			SourceLineID:  l.id,
			QtyDelta:      l.baseQty,
			UnitCost:      l.unitCost,
			ValueDelta:    &valOverride,
			IsBonusSample: valOverride.IsZero(),
			CustomerID:    origCustomerID,
			Allocations:   allocs,
		})
		if err != nil {
			return nil, err
		}
		stockValTotal = stockValTotal.Add(l.cogsAmt)
	}

	// Insert refund payments & build balanced reversal-style journal.
	revAcctID, err := resolveSalesRevenueAccountTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	var jLines []accounting.JournalLineInput
	netRev := shared.RoundMoney(grandTotal.Sub(taxTotal))
	if netRev.IsPositive() {
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: revAcctID,
			BranchID:  branchID,
			Debit:     netRev,
			Credit:    decimal.Zero,
			Memo:      "Retur penjualan POS " + num,
		})
	}
	for tAcct, tAmt := range taxByAccount {
		if tAmt.IsPositive() {
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: tAcct,
				BranchID:  branchID,
				Debit:     shared.RoundMoney(tAmt),
				Credit:    decimal.Zero,
				Memo:      "Pembalikan pajak keluaran retur POS " + num,
			})
		}
	}
	if stockValTotal.IsPositive() {
		cogsAcctID, err := resolveCOGSAccountTx(ctx, tx)
		if err != nil {
			return nil, err
		}
		jLines = append(jLines,
			accounting.JournalLineInput{
				AccountID: stockAcctID,
				BranchID:  branchID,
				Debit:     shared.RoundMoney(stockValTotal),
				Credit:    decimal.Zero,
				Memo:      "Persediaan masuk retur POS " + num,
			},
			accounting.JournalLineInput{
				AccountID: cogsAcctID,
				BranchID:  branchID,
				Debit:     decimal.Zero,
				Credit:    shared.RoundMoney(stockValTotal),
				Memo:      "Pembalikan HPP retur POS " + num,
			},
		)
	}

	cashRefund := decimal.Zero
	for _, p := range pays {
		pid := shared.NewID("posp")
		if _, err := tx.Exec(ctx, `
			INSERT INTO pos_payment (id, sale_id, method, bank_account_id, amount, reference)
			VALUES ($1, $2, $3, $4, $5::numeric, $6)
		`, pid, retID, p.method, p.bankAccountID, shared.FormatMoney(p.amount), p.reference); err != nil {
			return nil, shared.Internal("Gagal menyimpan pembayaran retur POS.", err)
		}
		if p.method == "cash" {
			cashRefund = cashRefund.Add(p.amount)
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: cashAccountID,
				BranchID:  branchID,
				Debit:     decimal.Zero,
				Credit:    p.amount,
				Memo:      "Refund tunai retur POS " + num,
			})
		} else {
			bankGL, err := resolveBankGLAccountTx(ctx, tx, p.bankAccountID, branchID)
			if err != nil {
				return nil, err
			}
			jLines = append(jLines, accounting.JournalLineInput{
				AccountID: bankGL,
				BranchID:  branchID,
				Debit:     decimal.Zero,
				Credit:    p.amount,
				Memo:      "Refund non-tunai retur POS " + num,
			})
		}
	}

	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "JE",
		DefaultPrefix: "POSRJ",
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    "pos_return",
		SourceID:      retID,
		Purpose:       "post",
		Memo:          "Retur POS " + num,
		Lines:         jLines,
	}, meta)
	if err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `UPDATE pos_sale SET journal_entry_id = $2 WHERE id = $1`, retID, jeID); err != nil {
		return nil, shared.Internal("Gagal menautkan jurnal retur POS.", err)
	}
	if cashRefund.IsPositive() {
		expectedCash, _ := decimal.NewFromString(expectedCashStr)
		if _, err := tx.Exec(ctx, `
			UPDATE pos_session SET expected_cash = $2::numeric, version = version + 1 WHERE id = $1
		`, sessionID, shared.FormatMoney(expectedCash.Sub(cashRefund))); err != nil {
			return nil, shared.Internal("Gagal memperbarui saldo kas sesi.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "pos_return_post", "pos_sale", &retID, &branchID, nil, map[string]any{
		"number":         num,
		"originalSaleId": originalSaleID,
		"grandTotal":     shared.FormatMoney(grandTotal),
		"journalEntryId": jeID,
	}, "Posting retur POS", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit retur POS.", err)
	}
	result, err := s.getSaleTx(ctx, tx, retID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan retur POS.", err)
	}
	return result, nil
}

// VoidSale voids a posted POS sale or return. Requires a non-empty reason AND
// supervisor permission (invoices_payments:approve or invoices_payments:cancel) (POS-06).
func (s *Service) VoidSale(ctx context.Context, actor *auth.Actor, saleID string, version int, reason string, meta system.AuditMeta) (*POSSale, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan void transaksi POS wajib diisi.")
	}
	if err := auth.AuthorizeAny(actor, []string{"invoices_payments:approve", "invoices_payments:cancel"}, ""); err != nil {
		return nil, shared.Forbidden("Void transaksi POS memerlukan izin supervisor (invoices_payments:approve atau invoices_payments:cancel).")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var sessionID, branchID, kind, postingDate, status, changeStr string
	var journalIDPtr *string
	var curVersion int
	err = tx.QueryRow(ctx, `
		SELECT session_id, branch_id, kind, posting_date::text, status, version, journal_entry_id, change_amount::text
		FROM pos_sale
		WHERE id = $1
		FOR UPDATE
	`, saleID).Scan(&sessionID, &branchID, &kind, &postingDate, &status, &curVersion, &journalIDPtr, &changeStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Transaksi POS tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci transaksi POS.", err)
	}
	if !actor.HasBranch(branchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if status != "posted" {
		return nil, shared.Conflict("Hanya transaksi POS berstatus posted yang dapat di-void.")
	}
	if version > 0 && version != curVersion {
		return nil, shared.Conflict("Versi transaksi POS berubah, silakan muat ulang.")
	}

	var expectedCashStr, sessStatus string
	if err := tx.QueryRow(ctx, `SELECT expected_cash::text, status FROM pos_session WHERE id = $1 FOR UPDATE`, sessionID).Scan(&expectedCashStr, &sessStatus); err != nil {
		return nil, shared.Internal("Gagal mengunci sesi kasir.", err)
	}
	if sessStatus != "open" {
		return nil, shared.Conflict("Transaksi dari sesi kasir yang sudah ditutup tidak dapat di-void. Gunakan retur.")
	}
	// Baris penjualan sudah terkunci, jadi retur tidak bisa masuk bersamaan.
	var returned bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pos_sale WHERE original_sale_id = $1 AND kind = 'return' AND status = 'posted')`, saleID).Scan(&returned); err != nil {
		return nil, shared.Internal("Gagal memeriksa retur.", err)
	}
	if returned {
		return nil, shared.Conflict("Transaksi sudah memiliki retur; void returnya dulu.")
	}

	if _, err := s.requireOpenPeriodTx(ctx, tx, postingDate); err != nil {
		return nil, err
	}

	// Reverse every stock_ledger entry created for this sale/return.
	srcType := "pos_sale"
	if kind == "return" {
		srcType = "pos_return"
	}
	slRows, err := tx.Query(ctx, `
		SELECT id, item_id, warehouse_id, source_line_id, qty_delta::text, unit_cost::text, value_delta::text, batch_id, serial_id
		FROM stock_ledger
		WHERE source_type = $1 AND source_id = $2
		ORDER BY id ASC
	`, srcType, saleID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca buku stok transaksi POS.", err)
	}
	type slEntry struct {
		id           string
		itemID       string
		warehouseID  string
		sourceLineID string
		qtyDelta     decimal.Decimal
		unitCost     decimal.Decimal
		valueDelta   decimal.Decimal
		batchID      *string
		serialID     *string
	}
	var entries []slEntry
	for slRows.Next() {
		var e slEntry
		var qStr, ucStr, vStr string
		if err := slRows.Scan(&e.id, &e.itemID, &e.warehouseID, &e.sourceLineID, &qStr, &ucStr, &vStr, &e.batchID, &e.serialID); err != nil {
			slRows.Close()
			return nil, shared.Internal("Gagal membaca baris buku stok.", err)
		}
		e.qtyDelta, _ = decimal.NewFromString(qStr)
		e.unitCost, _ = decimal.NewFromString(ucStr)
		e.valueDelta, _ = decimal.NewFromString(vStr)
		entries = append(entries, e)
	}
	slRows.Close()

	postingAt := time.Now().UTC()
	for _, e := range entries {
		revQty := e.qtyDelta.Neg()
		revVal := e.valueDelta.Abs()
		var allocs []inventory.StockAllocation
		if e.batchID != nil || e.serialID != nil {
			allocs = append(allocs, inventory.StockAllocation{
				BatchID:  e.batchID,
				SerialID: e.serialID,
				BaseQty:  revQty.Abs(),
			})
		}
		revID := e.id
		_, err = inventory.ApplyStockMovementTx(ctx, tx, actor, inventory.StockMovementInput{
			ItemID:        e.itemID,
			WarehouseID:   e.warehouseID,
			BranchID:      branchID,
			PostingAt:     postingAt,
			PostingDate:   postingDate,
			SourceType:    srcType + "_void",
			SourceID:      saleID,
			SourceLineID:  e.sourceLineID,
			QtyDelta:      revQty,
			UnitCost:      e.unitCost,
			ValueDelta:    &revVal,
			IsBonusSample: revVal.IsZero(),
			ReversesID:    &revID,
			Allocations:   allocs,
		})
		if err != nil {
			return nil, err
		}
	}

	// Reverse journal entry if present.
	var revJournalIDPtr *string
	if journalIDPtr != nil && *journalIDPtr != "" {
		jlRows, err := tx.Query(ctx, `
			SELECT account_id, branch_id, debit::text, credit::text, memo
			FROM journal_line
			WHERE entry_id = $1
			ORDER BY line_no ASC
		`, *journalIDPtr)
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris jurnal asal.", err)
		}
		var revLines []accounting.JournalLineInput
		for jlRows.Next() {
			var acctID, bID, dStr, cStr string
			var memo *string
			if err := jlRows.Scan(&acctID, &bID, &dStr, &cStr, &memo); err != nil {
				jlRows.Close()
				return nil, shared.Internal("Gagal membaca detail jurnal asal.", err)
			}
			d, _ := decimal.NewFromString(dStr)
			c, _ := decimal.NewFromString(cStr)
			m := "Pembalikan void POS"
			if memo != nil && *memo != "" {
				m = "Void: " + *memo
			}
			revLines = append(revLines, accounting.JournalLineInput{
				AccountID: acctID,
				BranchID:  bID,
				Debit:     c,
				Credit:    d,
				Memo:      m,
			})
		}
		jlRows.Close()

		if len(revLines) > 0 {
			rjeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
				DocType:       "JE",
				DefaultPrefix: "POSX",
				BranchID:      branchID,
				PostingDate:   postingDate,
				SourceType:    srcType + "_void",
				SourceID:      saleID,
				Purpose:       "reverse",
				ReversesID:    *journalIDPtr,
				Memo:          "Void POS: " + reason,
				Lines:         revLines,
			}, meta)
			if err != nil {
				return nil, err
			}
			revJournalIDPtr = &rjeID
		}
	}

	// Adjust session expected_cash.
	var cashSumStr string
	_ = tx.QueryRow(ctx, `SELECT COALESCE(SUM(amount), 0)::text FROM pos_payment WHERE sale_id = $1 AND method = 'cash'`, saleID).Scan(&cashSumStr)
	cashSum, _ := decimal.NewFromString(cashSumStr)
	changeAmt, _ := decimal.NewFromString(changeStr)
	expectedCash, _ := decimal.NewFromString(expectedCashStr)
	var newExpected decimal.Decimal
	if kind == "sale" {
		netCash := cashSum.Sub(changeAmt)
		if netCash.IsNegative() {
			netCash = decimal.Zero
		}
		newExpected = expectedCash.Sub(netCash)
	} else {
		newExpected = expectedCash.Add(cashSum)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE pos_session SET expected_cash = $2::numeric, version = version + 1 WHERE id = $1
	`, sessionID, shared.FormatMoney(newExpected)); err != nil {
		return nil, shared.Internal("Gagal memperbarui saldo kas sesi.", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE pos_sale
		SET status = 'voided',
		    void_reason = $2,
		    voided_by = $3,
		    voided_at = now(),
		    reversal_journal_id = $4,
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, saleID, reason, actor.ID, revJournalIDPtr); err != nil {
		return nil, shared.Internal("Gagal mem-void transaksi POS.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "pos_sale_void", "pos_sale", &saleID, &branchID, nil, map[string]any{
		"reversalJournalId": revJournalIDPtr,
		"reason":            reason,
	}, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit void POS.", err)
	}

	result, err := s.getSaleTx(ctx, tx, saleID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan void transaksi POS.", err)
	}
	return result, nil
}
