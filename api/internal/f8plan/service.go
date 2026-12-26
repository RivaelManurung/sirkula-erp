package f8plan

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func normalizePaging(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func fmtQty(d decimal.Decimal) string { return d.Round(6).StringFixed(6) }

func parseNonNegDec(s, field string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil || d.IsNegative() {
		return decimal.Zero, shared.BadRequest(field + " harus angka >= 0.")
	}
	return d, nil
}

func authorizeAny(actor *auth.Actor, branchID string, perms ...string) error {
	var lastErr error
	for _, p := range perms {
		if err := auth.Authorize(actor, p, branchID); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

// --- Demand Forecast (INV-17, AC-F8-12) ---

type DemandForecast struct {
	ID          string    `json:"id"`
	BranchID    string    `json:"branchId"`
	ItemID      string    `json:"itemId"`
	ItemSKU     string    `json:"itemSku"`
	ItemName    string    `json:"itemName"`
	Period      string    `json:"period"`
	ForecastQty string    `json:"forecastQty"`
	Source      string    `json:"source"`
	Notes       string    `json:"notes"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type ForecastInput struct {
	BranchID    string `json:"branchId"`
	ItemID      string `json:"itemId"`
	Period      string `json:"period"`
	ForecastQty string `json:"forecastQty"`
	Notes       string `json:"notes"`
}

type ImportForecastInput struct {
	BranchID string          `json:"branchId"`
	Rows     []ForecastInput `json:"rows"`
}

type ImportForecastResult struct {
	Created int              `json:"created"`
	Updated int              `json:"updated"`
	Items   []DemandForecast `json:"items"`
}

func (s *Service) ListForecasts(ctx context.Context, actor *auth.Actor, branchID, itemID, period string, limit, offset int) ([]DemandForecast, int, error) {
	if err := authorizeAny(actor, branchID, "production:view", "inventory:view"); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "f.branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "f.branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if itemID != "" {
		where = append(where, "f.item_id = $"+itoa(idx))
		args = append(args, itemID)
		idx++
	}
	if period != "" {
		where = append(where, "f.period = $"+itoa(idx))
		args = append(args, period)
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM demand_forecast f WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.branch_id, f.item_id, i.sku, i.name, f.period, f.forecast_qty::text, f.source, f.notes, f.updated_at
		FROM demand_forecast f JOIN item i ON i.id = f.item_id
		WHERE `+cond+` ORDER BY f.period DESC, i.sku ASC LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []DemandForecast{}
	for rows.Next() {
		var df DemandForecast
		if err := rows.Scan(&df.ID, &df.BranchID, &df.ItemID, &df.ItemSKU, &df.ItemName, &df.Period, &df.ForecastQty, &df.Source, &df.Notes, &df.UpdatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, df)
	}
	return out, total, rows.Err()
}

func upsertForecastTx(ctx context.Context, tx pgx.Tx, actorID, branchID, itemID, period string, qty decimal.Decimal, source, notes string) (DemandForecast, bool, error) {
	var exists bool
	_ = tx.QueryRow(ctx, `SELECT true FROM demand_forecast WHERE branch_id = $1 AND item_id = $2 AND period = $3`, branchID, itemID, period).Scan(&exists)
	var df DemandForecast
	err := tx.QueryRow(ctx, `
		INSERT INTO demand_forecast (id, branch_id, item_id, period, forecast_qty, source, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (branch_id, item_id, period) DO UPDATE
		SET forecast_qty = EXCLUDED.forecast_qty,
		    source = EXCLUDED.source,
		    notes = EXCLUDED.notes,
		    updated_at = now()
		RETURNING id, branch_id, item_id, period, forecast_qty::text, source, notes, updated_at
	`, shared.NewID("df"), branchID, itemID, period, fmtQty(qty), source, strings.TrimSpace(notes), actorID).
		Scan(&df.ID, &df.BranchID, &df.ItemID, &df.Period, &df.ForecastQty, &df.Source, &df.Notes, &df.UpdatedAt)
	if err != nil {
		return df, false, err
	}
	_ = tx.QueryRow(ctx, `SELECT sku, name FROM item WHERE id = $1`, df.ItemID).Scan(&df.ItemSKU, &df.ItemName)
	return df, !exists, nil
}

func (s *Service) UpsertForecast(ctx context.Context, actor *auth.Actor, in ForecastInput, meta system.AuditMeta) (*DemandForecast, error) {
	if err := authorizeAny(actor, in.BranchID, "production:create", "inventory:create"); err != nil {
		return nil, err
	}
	if in.BranchID == "" || in.ItemID == "" || strings.TrimSpace(in.Period) == "" {
		return nil, shared.BadRequest("branchId, itemId, dan period wajib diisi.")
	}
	period := strings.TrimSpace(in.Period)
	if len(period) != 7 || period[4] != '-' {
		return nil, shared.BadRequest("Format period tidak valid (gunakan YYYY-MM).")
	}
	qty, err := parseNonNegDec(in.ForecastQty, "forecastQty")
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// D-18: pastikan item ada sebelum upsert agar tidak memicu 500 FK error.
	var itemExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM item WHERE id = $1)`, in.ItemID).Scan(&itemExists); err != nil {
		return nil, err
	}
	if !itemExists {
		return nil, shared.NotFound("Barang tidak ditemukan.")
	}
	df, _, err := upsertForecastTx(ctx, tx, actor.ID, in.BranchID, in.ItemID, period, qty, "manual", in.Notes)
	if err != nil {
		return nil, err
	}
	eid, bid := df.ID, df.BranchID
	if err := system.WriteAuditTx(ctx, tx, actor, "upsert", "mfg_demand_forecast", &eid, &bid, nil, df, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &df, nil
}

func (s *Service) ImportForecasts(ctx context.Context, actor *auth.Actor, in ImportForecastInput, meta system.AuditMeta) (*ImportForecastResult, error) {
	if err := authorizeAny(actor, in.BranchID, "production:create", "inventory:create"); err != nil {
		return nil, err
	}
	if len(in.Rows) == 0 {
		return nil, shared.BadRequest("rows tidak boleh kosong.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	res := &ImportForecastResult{Items: []DemandForecast{}}
	for _, r := range in.Rows {
		br := r.BranchID
		if br == "" {
			br = in.BranchID
		}
		if br == "" {
			return nil, shared.BadRequest("branchId wajib diisi.")
		}
		if err := authorizeAny(actor, br, "production:create", "inventory:create"); err != nil {
			return nil, err
		}
		qty, err := parseNonNegDec(r.ForecastQty, "forecastQty")
		if err != nil {
			return nil, err
		}
		df, created, err := upsertForecastTx(ctx, tx, actor.ID, br, r.ItemID, strings.TrimSpace(r.Period), qty, "import", r.Notes)
		if err != nil {
			return nil, err
		}
		if created {
			res.Created++
		} else {
			res.Updated++
		}
		res.Items = append(res.Items, df)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

// --- MRP (MFG-06, AC-F8-13) ---

type MRPDemandInput struct {
	ItemID string `json:"itemId"`
	Qty    string `json:"qty"`
}

type RunMRPInput struct {
	BranchID    string           `json:"branchId"`
	Period      string           `json:"period"`
	IgnoreScrap bool             `json:"ignoreScrap"`
	Demands     []MRPDemandInput `json:"demands"`
}

type MRPProposal struct {
	ID            string    `json:"id"`
	RunID         string    `json:"runId"`
	BranchID      string    `json:"branchId"`
	Period        string    `json:"period"`
	ProposalType  string    `json:"proposalType"`
	ItemID        string    `json:"itemId"`
	ItemSKU       string    `json:"itemSku"`
	BomID         *string   `json:"bomId"`
	GrossDemand   string    `json:"grossDemand"`
	OnHandQty     string    `json:"onHandQty"`
	OpenSupplyQty string    `json:"openSupplyQty"`
	NetQty        string    `json:"netQty"`
	Status        string    `json:"status"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type MRPRunResult struct {
	RunID     string        `json:"runId"`
	BranchID  string        `json:"branchId"`
	Period    string        `json:"period"`
	Proposals []MRPProposal `json:"proposals"`
}

func (s *Service) RunMRP(ctx context.Context, actor *auth.Actor, in RunMRPInput, meta system.AuditMeta) (*MRPRunResult, error) {
	if err := auth.Authorize(actor, "production:post", in.BranchID); err != nil {
		return nil, err
	}
	period := strings.TrimSpace(in.Period)
	if in.BranchID == "" || period == "" {
		return nil, shared.BadRequest("branchId dan period wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	demandMap := map[string]decimal.Decimal{}
	if len(in.Demands) > 0 {
		for _, d := range in.Demands {
			q, err := parseNonNegDec(d.Qty, "demands.qty")
			if err != nil {
				return nil, err
			}
			demandMap[d.ItemID] = demandMap[d.ItemID].Add(q)
		}
	} else {
		frows, err := tx.Query(ctx, `SELECT item_id, forecast_qty FROM demand_forecast WHERE branch_id = $1 AND period = $2`, in.BranchID, period)
		if err != nil {
			return nil, err
		}
		for frows.Next() {
			var iid string
			var q decimal.Decimal
			if err := frows.Scan(&iid, &q); err != nil {
				frows.Close()
				return nil, err
			}
			demandMap[iid] = demandMap[iid].Add(q)
		}
		frows.Close()
	}

	runID := shared.NewID("mrp")
	rmGross := map[string]decimal.Decimal{}
	proposals := []MRPProposal{}

	upsertProposal := func(propType, itemID string, bomID *string, gross, onHand, openSup, net decimal.Decimal) error {
		var p MRPProposal
		err := tx.QueryRow(ctx, `
			INSERT INTO mfg_mrp_proposal (
				id, run_id, branch_id, period, proposal_type, item_id, bom_id,
				gross_demand, on_hand_qty, open_supply_qty, net_qty, status, created_by
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'open',$12)
			ON CONFLICT (branch_id, period, proposal_type, item_id) DO UPDATE
			SET run_id = EXCLUDED.run_id,
			    bom_id = EXCLUDED.bom_id,
			    gross_demand = EXCLUDED.gross_demand,
			    on_hand_qty = EXCLUDED.on_hand_qty,
			    open_supply_qty = EXCLUDED.open_supply_qty,
			    net_qty = EXCLUDED.net_qty,
			    status = CASE WHEN mfg_mrp_proposal.status = 'dismissed' THEN 'dismissed' ELSE 'open' END,
			    updated_at = now()
			RETURNING id, run_id, branch_id, period, proposal_type, item_id, bom_id,
			          gross_demand::text, on_hand_qty::text, open_supply_qty::text, net_qty::text, status, updated_at
		`, shared.NewID("mrpp"), runID, in.BranchID, period, propType, itemID, bomID,
			fmtQty(gross), fmtQty(onHand), fmtQty(openSup), fmtQty(net), actor.ID).
			Scan(&p.ID, &p.RunID, &p.BranchID, &p.Period, &p.ProposalType, &p.ItemID, &p.BomID,
				&p.GrossDemand, &p.OnHandQty, &p.OpenSupplyQty, &p.NetQty, &p.Status, &p.UpdatedAt)
		if err != nil {
			return err
		}
		_ = tx.QueryRow(ctx, `SELECT sku FROM item WHERE id = $1`, itemID).Scan(&p.ItemSKU)
		proposals = append(proposals, p)
		return nil
	}

	// Step 1: Net finished goods demand against on-hand & open work orders
	for itemID, gross := range demandMap {
		if !gross.IsPositive() {
			continue
		}
		var onHand decimal.Decimal
		// D-19: untuk barang ber-batch, kecualikan batch ditolak/ditahan/kedaluwarsa dari stok tersedia MRP.
		var hasBatch bool
		_ = tx.QueryRow(ctx, `SELECT has_batch FROM item WHERE id = $1`, itemID).Scan(&hasBatch)
		if hasBatch {
			_ = tx.QueryRow(ctx, `
				SELECT COALESCE(SUM(sbb.qty), 0)
				FROM stock_batch_balance sbb
				JOIN batch b ON b.id = sbb.batch_id
				JOIN warehouse w ON w.id = sbb.warehouse_id
				WHERE sbb.item_id = $1 AND w.branch_id = $2 AND w.type = 'regular'
				  AND b.quality_status = 'tersedia' AND b.active = true
				  AND (b.expiry_date IS NULL OR b.expiry_date >= $3::date)
			`, itemID, in.BranchID, shared.TodayDate(shared.DefaultTimezone)).Scan(&onHand)
		} else {
			_ = tx.QueryRow(ctx, `
				SELECT COALESCE(SUM(sb.qty), 0)
				FROM stock_balance sb
				JOIN warehouse w ON w.id = sb.warehouse_id
				WHERE sb.item_id = $1 AND w.branch_id = $2 AND w.type = 'regular'
			`, itemID, in.BranchID).Scan(&onHand)
		}

		var openWO decimal.Decimal
		_ = tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(GREATEST(planned_qty - produced_qty, 0)), 0)
			FROM mfg_work_order
			WHERE item_id = $1 AND branch_id = $2 AND status IN ('released', 'in_progress', 'partial')
		`, itemID, in.BranchID).Scan(&openWO)

		net := gross.Sub(onHand).Sub(openWO)
		if net.IsNegative() {
			net = decimal.Zero
		}
		var bomID string
		var bomOutQty decimal.Decimal
		err := tx.QueryRow(ctx, `
			SELECT id, output_qty FROM mfg_bom
			WHERE item_id = $1 AND status = 'active' AND branch_id = $2
			ORDER BY is_default DESC, bom_version DESC LIMIT 1
		`, itemID, in.BranchID).Scan(&bomID, &bomOutQty)
		if err == nil && bomID != "" {
			if net.IsPositive() {
				bid := bomID
				if err := upsertProposal("work_order", itemID, &bid, gross, onHand, openWO, net); err != nil {
					return nil, err
				}
				// Explode BOM for raw materials
				ratio := net.Div(bomOutQty)
				blrows, err := tx.Query(ctx, `SELECT item_id, qty, scrap_percent FROM mfg_bom_line WHERE bom_id = $1`, bomID)
				if err != nil {
					return nil, err
				}
				for blrows.Next() {
					var rmID string
					var qty, scrap decimal.Decimal
					if err := blrows.Scan(&rmID, &qty, &scrap); err != nil {
						blrows.Close()
						return nil, err
					}
					need := qty.Mul(ratio)
					if !in.IgnoreScrap {
						need = need.Mul(decimal.NewFromInt(1).Add(scrap.Div(decimal.NewFromInt(100))))
					}
					rmGross[rmID] = rmGross[rmID].Add(need.Round(6))
				}
				blrows.Close()
			}
		} else if net.IsPositive() {
			// Leaf item without BOM → propose PO directly
			rmGross[itemID] = rmGross[itemID].Add(gross)
		}
	}

	// Step 2: Net raw materials against on-hand & open POs
	for rmID, gross := range rmGross {
		if !gross.IsPositive() {
			continue
		}
		var onHand decimal.Decimal
		_ = tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(sb.qty), 0)
			FROM stock_balance sb
			JOIN warehouse w ON w.id = sb.warehouse_id
			WHERE sb.item_id = $1 AND w.branch_id = $2 AND w.type = 'regular'
		`, rmID, in.BranchID).Scan(&onHand)

		var openPO decimal.Decimal
		_ = tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(GREATEST((pol.qty - pol.qty_received) * pol.conversion_factor, 0)), 0)
			FROM purchase_order_line pol
			JOIN purchase_order po ON po.id = pol.po_id
			WHERE pol.item_id = $1 AND po.branch_id = $2
			  AND po.status IN ('posted', 'approved') AND po.short_closed = false
		`, rmID, in.BranchID).Scan(&openPO)

		net := gross.Sub(onHand).Sub(openPO)
		if net.IsNegative() {
			net = decimal.Zero
		}
		if net.IsPositive() {
			if err := upsertProposal("purchase_order", rmID, nil, gross, onHand, openPO, net); err != nil {
				return nil, err
			}
		}
	}

	// Open proposals this run no longer needs would otherwise be bought or built twice.
	if _, err := tx.Exec(ctx, `DELETE FROM mfg_mrp_proposal WHERE branch_id = $1 AND period = $2 AND status = 'open' AND run_id <> $3`, in.BranchID, period, runID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &MRPRunResult{
		RunID:     runID,
		BranchID:  in.BranchID,
		Period:    period,
		Proposals: proposals,
	}, nil
}

func (s *Service) ListMRPProposals(ctx context.Context, actor *auth.Actor, branchID, period, propType, status string, limit, offset int) ([]MRPProposal, int, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "p.branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "p.branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if period != "" {
		where = append(where, "p.period = $"+itoa(idx))
		args = append(args, period)
		idx++
	}
	if propType != "" {
		where = append(where, "p.proposal_type = $"+itoa(idx))
		args = append(args, propType)
		idx++
	}
	if status != "" {
		where = append(where, "p.status = $"+itoa(idx))
		args = append(args, status)
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM mfg_mrp_proposal p WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.run_id, p.branch_id, p.period, p.proposal_type, p.item_id, i.sku, p.bom_id,
		       p.gross_demand::text, p.on_hand_qty::text, p.open_supply_qty::text, p.net_qty::text, p.status, p.updated_at
		FROM mfg_mrp_proposal p JOIN item i ON i.id = p.item_id
		WHERE `+cond+` ORDER BY p.period DESC, p.proposal_type DESC, i.sku ASC LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []MRPProposal{}
	for rows.Next() {
		var p MRPProposal
		if err := rows.Scan(&p.ID, &p.RunID, &p.BranchID, &p.Period, &p.ProposalType, &p.ItemID, &p.ItemSKU, &p.BomID, &p.GrossDemand, &p.OnHandQty, &p.OpenSupplyQty, &p.NetQty, &p.Status, &p.UpdatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

func (s *Service) DismissMRPProposal(ctx context.Context, actor *auth.Actor, id string) (*MRPProposal, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID string
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM mfg_mrp_proposal WHERE id = $1 FOR UPDATE`, id).Scan(&branchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Usulan MRP tidak ditemukan.")
		}
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", branchID); err != nil {
		return nil, err
	}
	var p MRPProposal
	err = tx.QueryRow(ctx, `
		UPDATE mfg_mrp_proposal SET status = 'dismissed', updated_at = now()
		WHERE id = $1
		RETURNING id, run_id, branch_id, period, proposal_type, item_id, bom_id,
		          gross_demand::text, on_hand_qty::text, open_supply_qty::text, net_qty::text, status, updated_at
	`, id).Scan(&p.ID, &p.RunID, &p.BranchID, &p.Period, &p.ProposalType, &p.ItemID, &p.BomID,
		&p.GrossDemand, &p.OnHandQty, &p.OpenSupplyQty, &p.NetQty, &p.Status, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	eid, bid := p.ID, p.BranchID
	if err := system.WriteAuditTx(ctx, tx, actor, "dismiss", "mfg_mrp_proposal", &eid, &bid, nil, p, "", system.AuditMeta{}); err != nil {
		return nil, err
	}
	_ = tx.QueryRow(ctx, `SELECT sku FROM item WHERE id = $1`, p.ItemID).Scan(&p.ItemSKU)
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &p, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
