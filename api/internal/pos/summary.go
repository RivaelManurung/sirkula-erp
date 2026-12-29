package pos

import (
	"context"

	"sirkula/api/internal/shared"
)

// MethodTotal adalah penerimaan bersih satu metode bayar non-tunai (penjualan dikurangi retur).
type MethodTotal struct {
	Method string `json:"method"`
	Amount string `json:"amount"`
}

// SessionSummary merinci dari mana angka "kas seharusnya" berasal.
type SessionSummary struct {
	CashReceived  string        `json:"cashReceived"`
	ChangeGiven   string        `json:"changeGiven"`
	CashRefunds   string        `json:"cashRefunds"`
	CashIn        string        `json:"cashIn"`
	CashOut       string        `json:"cashOut"`
	NonCash       []MethodTotal `json:"nonCash"`
	SaleCount     int           `json:"saleCount"`
	SaleTotal     string        `json:"saleTotal"`
	DiscountTotal string        `json:"discountTotal"`
	TaxTotal      string        `json:"taxTotal"`
	ReturnCount   int           `json:"returnCount"`
	ReturnTotal   string        `json:"returnTotal"`
	VoidCount     int           `json:"voidCount"`
	DraftCount    int           `json:"draftCount"`
}

func (s *Service) sessionSummary(ctx context.Context, sessionID string) (*SessionSummary, error) {
	var out SessionSummary
	if err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE((SELECT sum(p.amount) FROM pos_payment p JOIN pos_sale s ON s.id = p.sale_id
				WHERE s.session_id = $1 AND s.status = 'posted' AND s.kind = 'sale' AND p.method = 'cash'), 0)::numeric(20,2)::text,
			COALESCE((SELECT sum(change_amount) FROM pos_sale WHERE session_id = $1 AND status = 'posted' AND kind = 'sale'), 0)::numeric(20,2)::text,
			COALESCE((SELECT sum(p.amount) FROM pos_payment p JOIN pos_sale s ON s.id = p.sale_id
				WHERE s.session_id = $1 AND s.status = 'posted' AND s.kind = 'return' AND p.method = 'cash'), 0)::numeric(20,2)::text,
			COALESCE((SELECT sum(amount) FROM pos_cash_movement WHERE session_id = $1 AND direction = 'in'), 0)::numeric(20,2)::text,
			COALESCE((SELECT sum(amount) FROM pos_cash_movement WHERE session_id = $1 AND direction = 'out'), 0)::numeric(20,2)::text,
			count(*) FILTER (WHERE status = 'posted' AND kind = 'sale'),
			COALESCE(sum(grand_total) FILTER (WHERE status = 'posted' AND kind = 'sale'), 0)::numeric(20,2)::text,
			COALESCE(sum(discount_total) FILTER (WHERE status = 'posted' AND kind = 'sale'), 0)::numeric(20,2)::text,
			COALESCE(sum(tax_total) FILTER (WHERE status = 'posted' AND kind = 'sale'), 0)::numeric(20,2)::text,
			count(*) FILTER (WHERE status = 'posted' AND kind = 'return'),
			COALESCE(sum(grand_total) FILTER (WHERE status = 'posted' AND kind = 'return'), 0)::numeric(20,2)::text,
			count(*) FILTER (WHERE status = 'voided' AND number IS NOT NULL),
			count(*) FILTER (WHERE status = 'draft')
		FROM pos_sale WHERE session_id = $1
	`, sessionID).Scan(&out.CashReceived, &out.ChangeGiven, &out.CashRefunds, &out.CashIn, &out.CashOut,
		&out.SaleCount, &out.SaleTotal, &out.DiscountTotal, &out.TaxTotal,
		&out.ReturnCount, &out.ReturnTotal, &out.VoidCount, &out.DraftCount); err != nil {
		return nil, shared.Internal("Gagal merangkum sesi kasir.", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT p.method, sum(CASE WHEN s.kind = 'return' THEN -p.amount ELSE p.amount END)::numeric(20,2)::text
		FROM pos_payment p JOIN pos_sale s ON s.id = p.sale_id
		WHERE s.session_id = $1 AND s.status = 'posted' AND p.method <> 'cash'
		GROUP BY p.method ORDER BY p.method
	`, sessionID)
	if err != nil {
		return nil, shared.Internal("Gagal merangkum pembayaran non-tunai.", err)
	}
	defer rows.Close()
	out.NonCash = []MethodTotal{}
	for rows.Next() {
		var total MethodTotal
		if err := rows.Scan(&total.Method, &total.Amount); err != nil {
			return nil, shared.Internal("Gagal membaca pembayaran non-tunai.", err)
		}
		out.NonCash = append(out.NonCash, total)
	}
	return &out, rows.Err()
}
