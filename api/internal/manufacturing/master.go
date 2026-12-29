package manufacturing

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// --- Work Center (MFG-03) ---

type WorkCenter struct {
	ID                  string    `json:"id"`
	BranchID            string    `json:"branchId"`
	Code                string    `json:"code"`
	Name                string    `json:"name"`
	LaborRatePerHour    string    `json:"laborRatePerHour"`
	OverheadRatePerHour string    `json:"overheadRatePerHour"`
	Description         string    `json:"description"`
	Active              bool      `json:"active"`
	Version             int       `json:"version"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type WorkCenterInput struct {
	BranchID            string `json:"branchId"`
	Code                string `json:"code"`
	Name                string `json:"name"`
	LaborRatePerHour    string `json:"laborRatePerHour"`
	OverheadRatePerHour string `json:"overheadRatePerHour"`
	Description         string `json:"description"`
	Active              *bool  `json:"active"`
	Version             *int   `json:"version"`
}

func (s *Service) ListWorkCenters(ctx context.Context, actor *auth.Actor, branchID, q string, activeOnly bool, limit, offset int) ([]WorkCenter, int, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if activeOnly {
		where = append(where, "active = true")
	}
	if strings.TrimSpace(q) != "" {
		where = append(where, "(code ILIKE $"+itoa(idx)+" OR name ILIKE $"+itoa(idx)+")")
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM mfg_work_center WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT id, branch_id, code, name, labor_rate_per_hour::text, overhead_rate_per_hour::text,
		       description, active, version, created_at, updated_at
		FROM mfg_work_center
		WHERE `+cond+`
		ORDER BY code ASC
		LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []WorkCenter{}
	for rows.Next() {
		var w WorkCenter
		if err := rows.Scan(&w.ID, &w.BranchID, &w.Code, &w.Name, &w.LaborRatePerHour, &w.OverheadRatePerHour, &w.Description, &w.Active, &w.Version, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, w)
	}
	return out, total, rows.Err()
}

func (s *Service) GetWorkCenter(ctx context.Context, actor *auth.Actor, id string) (*WorkCenter, error) {
	var w WorkCenter
	err := s.pool.QueryRow(ctx, `
		SELECT id, branch_id, code, name, labor_rate_per_hour::text, overhead_rate_per_hour::text,
		       description, active, version, created_at, updated_at
		FROM mfg_work_center WHERE id = $1
	`, id).Scan(&w.ID, &w.BranchID, &w.Code, &w.Name, &w.LaborRatePerHour, &w.OverheadRatePerHour, &w.Description, &w.Active, &w.Version, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Pusat kerja tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:view", w.BranchID); err != nil {
		return nil, err
	}
	return &w, nil
}

func (s *Service) CreateWorkCenter(ctx context.Context, actor *auth.Actor, in WorkCenterInput, meta system.AuditMeta) (*WorkCenter, error) {
	if err := auth.Authorize(actor, "production:create", in.BranchID); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" || in.BranchID == "" {
		return nil, shared.BadRequest("Cabang, kode, dan nama wajib diisi.")
	}
	labor, err := parseNonNegDec(in.LaborRatePerHour, "laborRatePerHour")
	if err != nil {
		return nil, err
	}
	overhead, err := parseNonNegDec(in.OverheadRatePerHour, "overheadRatePerHour")
	if err != nil {
		return nil, err
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	id := shared.NewID("wc")
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var w WorkCenter
	err = tx.QueryRow(ctx, `
		INSERT INTO mfg_work_center (id, branch_id, code, name, labor_rate_per_hour, overhead_rate_per_hour, description, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, branch_id, code, name, labor_rate_per_hour::text, overhead_rate_per_hour::text, description, active, version, created_at, updated_at
	`, id, in.BranchID, code, name, fmtMoney(labor), fmtMoney(overhead), strings.TrimSpace(in.Description), active).
		Scan(&w.ID, &w.BranchID, &w.Code, &w.Name, &w.LaborRatePerHour, &w.OverheadRatePerHour, &w.Description, &w.Active, &w.Version, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode pusat kerja sudah digunakan.")
		}
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, w.BranchID, "create", "mfg_work_center", w.ID, nil, w, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &w, nil
}

func (s *Service) UpdateWorkCenter(ctx context.Context, actor *auth.Actor, id string, in WorkCenterInput, meta system.AuditMeta) (*WorkCenter, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var cur WorkCenter
	err = tx.QueryRow(ctx, `
		SELECT id, branch_id, code, name, labor_rate_per_hour::text, overhead_rate_per_hour::text, description, active, version, created_at, updated_at
		FROM mfg_work_center WHERE id = $1 FOR UPDATE
	`, id).Scan(&cur.ID, &cur.BranchID, &cur.Code, &cur.Name, &cur.LaborRatePerHour, &cur.OverheadRatePerHour, &cur.Description, &cur.Active, &cur.Version, &cur.CreatedAt, &cur.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Pusat kerja tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:create", cur.BranchID); err != nil {
		return nil, err
	}
	// D-15: optimistic concurrency check when version is supplied.
	if in.Version != nil && *in.Version > 0 && *in.Version != cur.Version {
		return nil, shared.Conflict("Versi pusat kerja sudah berubah. Muat ulang data terbaru.")
	}
	if in.Version != nil && *in.Version != cur.Version {
		return nil, shared.Conflict("Versi pusat kerja tidak cocok.")
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	labor, _ := decimal.NewFromString(cur.LaborRatePerHour)
	if strings.TrimSpace(in.LaborRatePerHour) != "" {
		labor, err = parseNonNegDec(in.LaborRatePerHour, "laborRatePerHour")
		if err != nil {
			return nil, err
		}
	}
	overhead, _ := decimal.NewFromString(cur.OverheadRatePerHour)
	if strings.TrimSpace(in.OverheadRatePerHour) != "" {
		overhead, err = parseNonNegDec(in.OverheadRatePerHour, "overheadRatePerHour")
		if err != nil {
			return nil, err
		}
	}
	desc := cur.Description
	if in.Description != "" {
		desc = strings.TrimSpace(in.Description)
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	var updated WorkCenter
	err = tx.QueryRow(ctx, `
		UPDATE mfg_work_center
		SET name = $2, labor_rate_per_hour = $3, overhead_rate_per_hour = $4,
		    description = $5, active = $6, version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING id, branch_id, code, name, labor_rate_per_hour::text, overhead_rate_per_hour::text, description, active, version, created_at, updated_at
	`, id, name, fmtMoney(labor), fmtMoney(overhead), desc, active).
		Scan(&updated.ID, &updated.BranchID, &updated.Code, &updated.Name, &updated.LaborRatePerHour, &updated.OverheadRatePerHour, &updated.Description, &updated.Active, &updated.Version, &updated.CreatedAt, &updated.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, cur.BranchID, "update", "mfg_work_center", id, cur, updated, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &updated, nil
}

// --- Routing (MFG-03) ---

type RoutingOp struct {
	ID                  string `json:"id"`
	Sequence            int    `json:"sequence"`
	WorkCenterID        string `json:"workCenterId"`
	WorkCenterCode      string `json:"workCenterCode"`
	WorkCenterName      string `json:"workCenterName"`
	OperationName       string `json:"operationName"`
	StdHours            string `json:"stdHours"`
	LaborRatePerHour    string `json:"laborRatePerHour"`
	OverheadRatePerHour string `json:"overheadRatePerHour"`
}

type Routing struct {
	ID         string      `json:"id"`
	BranchID   string      `json:"branchId"`
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	Active     bool        `json:"active"`
	Version    int         `json:"version"`
	Operations []RoutingOp `json:"operations"`
	CreatedAt  time.Time   `json:"createdAt"`
	UpdatedAt  time.Time   `json:"updatedAt"`
}

type RoutingOpInput struct {
	Sequence      int    `json:"sequence"`
	WorkCenterID  string `json:"workCenterId"`
	OperationName string `json:"operationName"`
	StdHours      string `json:"stdHours"`
}

type RoutingInput struct {
	BranchID   string           `json:"branchId"`
	Code       string           `json:"code"`
	Name       string           `json:"name"`
	Active     *bool            `json:"active"`
	Version    int              `json:"version"`
	Operations []RoutingOpInput `json:"operations"`
}

func loadRoutingOps(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, routingID string) ([]RoutingOp, error) {
	rows, err := q.Query(ctx, `
		SELECT o.id, o.sequence, o.work_center_id, wc.code, wc.name, o.operation_name,
		       o.std_hours::text, wc.labor_rate_per_hour::text, wc.overhead_rate_per_hour::text
		FROM mfg_routing_op o
		JOIN mfg_work_center wc ON wc.id = o.work_center_id
		WHERE o.routing_id = $1
		ORDER BY o.sequence ASC
	`, routingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ops := []RoutingOp{}
	for rows.Next() {
		var op RoutingOp
		if err := rows.Scan(&op.ID, &op.Sequence, &op.WorkCenterID, &op.WorkCenterCode, &op.WorkCenterName, &op.OperationName, &op.StdHours, &op.LaborRatePerHour, &op.OverheadRatePerHour); err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

func (s *Service) ListRoutings(ctx context.Context, actor *auth.Actor, branchID, q string, activeOnly bool, limit, offset int) ([]Routing, int, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if activeOnly {
		where = append(where, "active = true")
	}
	if strings.TrimSpace(q) != "" {
		where = append(where, "(code ILIKE $"+itoa(idx)+" OR name ILIKE $"+itoa(idx)+")")
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM mfg_routing WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT id, branch_id, code, name, active, version, created_at, updated_at
		FROM mfg_routing WHERE `+cond+` ORDER BY code ASC LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	out := []Routing{}
	for rows.Next() {
		var rt Routing
		if err := rows.Scan(&rt.ID, &rt.BranchID, &rt.Code, &rt.Name, &rt.Active, &rt.Version, &rt.CreatedAt, &rt.UpdatedAt); err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, rt)
	}
	rows.Close()
	for i := range out {
		ops, err := loadRoutingOps(ctx, s.pool, out[i].ID)
		if err != nil {
			return nil, 0, err
		}
		out[i].Operations = ops
	}
	return out, total, nil
}

func (s *Service) GetRouting(ctx context.Context, actor *auth.Actor, id string) (*Routing, error) {
	var rt Routing
	err := s.pool.QueryRow(ctx, `
		SELECT id, branch_id, code, name, active, version, created_at, updated_at
		FROM mfg_routing WHERE id = $1
	`, id).Scan(&rt.ID, &rt.BranchID, &rt.Code, &rt.Name, &rt.Active, &rt.Version, &rt.CreatedAt, &rt.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Routing tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:view", rt.BranchID); err != nil {
		return nil, err
	}
	ops, err := loadRoutingOps(ctx, s.pool, rt.ID)
	if err != nil {
		return nil, err
	}
	rt.Operations = ops
	return &rt, nil
}

func (s *Service) CreateRouting(ctx context.Context, actor *auth.Actor, in RoutingInput, meta system.AuditMeta) (*Routing, error) {
	if err := auth.Authorize(actor, "production:create", in.BranchID); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" || in.BranchID == "" {
		return nil, shared.BadRequest("Cabang, kode, dan nama wajib diisi.")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	id := shared.NewID("rt")
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var rt Routing
	err = tx.QueryRow(ctx, `
		INSERT INTO mfg_routing (id, branch_id, code, name, active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, branch_id, code, name, active, version, created_at, updated_at
	`, id, in.BranchID, code, name, active).
		Scan(&rt.ID, &rt.BranchID, &rt.Code, &rt.Name, &rt.Active, &rt.Version, &rt.CreatedAt, &rt.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode routing sudah digunakan.")
		}
		return nil, err
	}
	if err := replaceRoutingOpsTx(ctx, tx, rt.ID, in.Operations); err != nil {
		return nil, err
	}
	ops, err := loadRoutingOps(ctx, tx, rt.ID)
	if err != nil {
		return nil, err
	}
	rt.Operations = ops
	if err := auditTx(ctx, tx, actor.ID, actor.Email, rt.BranchID, "create", "mfg_routing", rt.ID, nil, rt, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &rt, nil
}

func (s *Service) UpdateRouting(ctx context.Context, actor *auth.Actor, id string, in RoutingInput, meta system.AuditMeta) (*Routing, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var cur Routing
	err = tx.QueryRow(ctx, `
		SELECT id, branch_id, code, name, active, version, created_at, updated_at
		FROM mfg_routing WHERE id = $1 FOR UPDATE
	`, id).Scan(&cur.ID, &cur.BranchID, &cur.Code, &cur.Name, &cur.Active, &cur.Version, &cur.CreatedAt, &cur.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Routing tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:create", cur.BranchID); err != nil {
		return nil, err
	}
	// D-15: optimistic concurrency check when version is supplied.
	if in.Version > 0 && in.Version != cur.Version {
		return nil, shared.Conflict("Versi routing sudah berubah. Muat ulang data terbaru.")
	}
	name := cur.Name
	if strings.TrimSpace(in.Name) != "" {
		name = strings.TrimSpace(in.Name)
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	err = tx.QueryRow(ctx, `
		UPDATE mfg_routing SET name = $2, active = $3, version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING id, branch_id, code, name, active, version, created_at, updated_at
	`, id, name, active).Scan(&cur.ID, &cur.BranchID, &cur.Code, &cur.Name, &cur.Active, &cur.Version, &cur.CreatedAt, &cur.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if in.Operations != nil {
		if err := replaceRoutingOpsTx(ctx, tx, id, in.Operations); err != nil {
			return nil, err
		}
	}
	ops, err := loadRoutingOps(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	cur.Operations = ops
	if err := auditTx(ctx, tx, actor.ID, actor.Email, cur.BranchID, "update", "mfg_routing", id, nil, cur, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &cur, nil
}

func replaceRoutingOpsTx(ctx context.Context, tx pgx.Tx, routingID string, ops []RoutingOpInput) error {
	if _, err := tx.Exec(ctx, `DELETE FROM mfg_routing_op WHERE routing_id = $1`, routingID); err != nil {
		return err
	}
	for i, op := range ops {
		seq := op.Sequence
		if seq <= 0 {
			seq = i + 1
		}
		if strings.TrimSpace(op.WorkCenterID) == "" || strings.TrimSpace(op.OperationName) == "" {
			return shared.BadRequest("Pusat kerja dan nama operasi wajib diisi pada operasi routing.")
		}
		stdH, err := parseNonNegDec(op.StdHours, "stdHours")
		if err != nil {
			return err
		}
		var sameBranch bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM mfg_work_center wc JOIN mfg_routing r ON r.branch_id = wc.branch_id
			              WHERE wc.id = $1 AND r.id = $2)`, op.WorkCenterID, routingID).Scan(&sameBranch); err != nil {
			return err
		}
		if !sameBranch {
			return shared.BadRequest("Pusat kerja bukan milik cabang routing.")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mfg_routing_op (id, routing_id, sequence, work_center_id, operation_name, std_hours)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, shared.NewID("rtop"), routingID, seq, op.WorkCenterID, strings.TrimSpace(op.OperationName), fmtQty(stdH)); err != nil {
			if isUniqueViolation(err) {
				return shared.Conflict("Urutan operasi routing tidak boleh duplikat.")
			}
			return err
		}
	}
	return nil
}

// --- Bill of Materials (MFG-01) ---

type BOMLine struct {
	ID           string `json:"id"`
	LineNo       int    `json:"lineNo"`
	ItemID       string `json:"itemId"`
	ItemSKU      string `json:"itemSku"`
	ItemName     string `json:"itemName"`
	UomID        string `json:"uomId"`
	Qty          string `json:"qty"`
	ScrapPercent string `json:"scrapPercent"`
	EffectiveQty string `json:"effectiveQty"`
	StdUnitCost  string `json:"stdUnitCost"`
	StdTotalCost string `json:"stdTotalCost"`
}

type BOMOpSummary struct {
	Sequence            int    `json:"sequence"`
	WorkCenterID        string `json:"workCenterId"`
	WorkCenterCode      string `json:"workCenterCode"`
	OperationName       string `json:"operationName"`
	StdHours            string `json:"stdHours"`
	LaborRatePerHour    string `json:"laborRatePerHour"`
	OverheadRatePerHour string `json:"overheadRatePerHour"`
	StdLaborCost        string `json:"stdLaborCost"`
	StdOverheadCost     string `json:"stdOverheadCost"`
}

type BOM struct {
	ID              string         `json:"id"`
	BranchID        string         `json:"branchId"`
	Code            string         `json:"code"`
	ItemID          string         `json:"itemId"`
	ItemSKU         string         `json:"itemSku"`
	ItemName        string         `json:"itemName"`
	BomVersion      int            `json:"bomVersion"`
	OutputQty       string         `json:"outputQty"`
	UomID           string         `json:"uomId"`
	RoutingID       *string        `json:"routingId"`
	Status          string         `json:"status"`
	IsDefault       bool           `json:"isDefault"`
	Notes           string         `json:"notes"`
	StdMaterialCost string         `json:"stdMaterialCost"`
	StdLaborCost    string         `json:"stdLaborCost"`
	StdOverheadCost string         `json:"stdOverheadCost"`
	StdTotalCost    string         `json:"stdTotalCost"`
	StdUnitCost     string         `json:"stdUnitCost"`
	Version         int            `json:"version"`
	Lines           []BOMLine      `json:"lines"`
	Operations      []BOMOpSummary `json:"operations"`
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
}

type BOMLineInput struct {
	ItemID       string `json:"itemId"`
	UomID        string `json:"uomId"`
	Qty          string `json:"qty"`
	ScrapPercent string `json:"scrapPercent"`
	StdUnitCost  string `json:"stdUnitCost"`
}

type BOMInput struct {
	BranchID  string         `json:"branchId"`
	Code      string         `json:"code"`
	ItemID    string         `json:"itemId"`
	OutputQty string         `json:"outputQty"`
	UomID     string         `json:"uomId"`
	RoutingID *string        `json:"routingId"`
	Status    string         `json:"status"`
	IsDefault *bool          `json:"isDefault"`
	Notes     string         `json:"notes"`
	Version   int            `json:"version"`
	Lines     []BOMLineInput `json:"lines"`
}

func EffectiveQty(qty, scrapPercent decimal.Decimal) decimal.Decimal {
	factor := decimal.NewFromInt(1).Add(scrapPercent.Div(decimal.NewFromInt(100)))
	return qty.Mul(factor).Round(6)
}

func loadBOMDetails(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, b *BOM) error {
	rows, err := q.Query(ctx, `
		SELECT l.id, l.line_no, l.item_id, i.sku, i.name, l.uom_id,
		       l.qty::text, l.scrap_percent::text, l.std_unit_cost::text
		FROM mfg_bom_line l
		JOIN item i ON i.id = l.item_id
		WHERE l.bom_id = $1
		ORDER BY l.line_no ASC
	`, b.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	lines := []BOMLine{}
	for rows.Next() {
		var l BOMLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.ItemID, &l.ItemSKU, &l.ItemName, &l.UomID, &l.Qty, &l.ScrapPercent, &l.StdUnitCost); err != nil {
			return err
		}
		qDec, _ := decimal.NewFromString(l.Qty)
		sDec, _ := decimal.NewFromString(l.ScrapPercent)
		cDec, _ := decimal.NewFromString(l.StdUnitCost)
		eff := EffectiveQty(qDec, sDec)
		l.EffectiveQty = fmtQty(eff)
		l.StdTotalCost = fmtMoney(eff.Mul(cDec))
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	b.Lines = lines
	ops := []BOMOpSummary{}
	if b.RoutingID != nil && *b.RoutingID != "" {
		rops, err := loadRoutingOps(ctx, q, *b.RoutingID)
		if err != nil {
			return err
		}
		for _, op := range rops {
			h, _ := decimal.NewFromString(op.StdHours)
			lr, _ := decimal.NewFromString(op.LaborRatePerHour)
			or, _ := decimal.NewFromString(op.OverheadRatePerHour)
			ops = append(ops, BOMOpSummary{
				Sequence:            op.Sequence,
				WorkCenterID:        op.WorkCenterID,
				WorkCenterCode:      op.WorkCenterCode,
				OperationName:       op.OperationName,
				StdHours:            op.StdHours,
				LaborRatePerHour:    op.LaborRatePerHour,
				OverheadRatePerHour: op.OverheadRatePerHour,
				StdLaborCost:        fmtMoney(h.Mul(lr)),
				StdOverheadCost:     fmtMoney(h.Mul(or)),
			})
		}
	}
	b.Operations = ops
	return nil
}

func (s *Service) ListBOMs(ctx context.Context, actor *auth.Actor, branchID, itemID, status, q string, limit, offset int) ([]BOM, int, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "b.branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "b.branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if itemID != "" {
		where = append(where, "b.item_id = $"+itoa(idx))
		args = append(args, itemID)
		idx++
	}
	if status != "" {
		where = append(where, "b.status = $"+itoa(idx))
		args = append(args, status)
		idx++
	}
	if strings.TrimSpace(q) != "" {
		where = append(where, "(b.code ILIKE $"+itoa(idx)+" OR i.sku ILIKE $"+itoa(idx)+" OR i.name ILIKE $"+itoa(idx)+")")
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM mfg_bom b JOIN item i ON i.id = b.item_id WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT b.id, b.branch_id, b.code, b.item_id, i.sku, i.name, b.bom_version,
		       b.output_qty::text, b.uom_id, b.routing_id, b.status, b.is_default, b.notes,
		       b.std_material_cost::text, b.std_labor_cost::text, b.std_overhead_cost::text,
		       b.std_total_cost::text, b.std_unit_cost::text, b.version, b.created_at, b.updated_at
		FROM mfg_bom b JOIN item i ON i.id = b.item_id
		WHERE `+cond+`
		ORDER BY i.sku ASC, b.bom_version DESC
		LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	out := []BOM{}
	for rows.Next() {
		var b BOM
		if err := rows.Scan(&b.ID, &b.BranchID, &b.Code, &b.ItemID, &b.ItemSKU, &b.ItemName, &b.BomVersion, &b.OutputQty, &b.UomID, &b.RoutingID, &b.Status, &b.IsDefault, &b.Notes, &b.StdMaterialCost, &b.StdLaborCost, &b.StdOverheadCost, &b.StdTotalCost, &b.StdUnitCost, &b.Version, &b.CreatedAt, &b.UpdatedAt); err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, b)
	}
	rows.Close()
	for i := range out {
		if err := loadBOMDetails(ctx, s.pool, &out[i]); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

func (s *Service) GetBOM(ctx context.Context, actor *auth.Actor, id string) (*BOM, error) {
	var b BOM
	err := s.pool.QueryRow(ctx, `
		SELECT b.id, b.branch_id, b.code, b.item_id, i.sku, i.name, b.bom_version,
		       b.output_qty::text, b.uom_id, b.routing_id, b.status, b.is_default, b.notes,
		       b.std_material_cost::text, b.std_labor_cost::text, b.std_overhead_cost::text,
		       b.std_total_cost::text, b.std_unit_cost::text, b.version, b.created_at, b.updated_at
		FROM mfg_bom b JOIN item i ON i.id = b.item_id
		WHERE b.id = $1
	`, id).Scan(&b.ID, &b.BranchID, &b.Code, &b.ItemID, &b.ItemSKU, &b.ItemName, &b.BomVersion, &b.OutputQty, &b.UomID, &b.RoutingID, &b.Status, &b.IsDefault, &b.Notes, &b.StdMaterialCost, &b.StdLaborCost, &b.StdOverheadCost, &b.StdTotalCost, &b.StdUnitCost, &b.Version, &b.CreatedAt, &b.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("BOM tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:view", b.BranchID); err != nil {
		return nil, err
	}
	if err := loadBOMDetails(ctx, s.pool, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Service) insertBOMTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, in BOMInput, meta system.AuditMeta) (*BOM, error) {
	if in.BranchID == "" || in.ItemID == "" {
		return nil, shared.BadRequest("Cabang dan barang wajib diisi.")
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("BOM wajib memiliki minimal satu baris bahan.")
	}
	outQty, err := parsePosDec(in.OutputQty, "outputQty")
	if err != nil {
		return nil, err
	}
	var itemSKU, itemName, baseUomID string
	if err := tx.QueryRow(ctx, `SELECT sku, name, base_uom_id FROM item WHERE id = $1`, in.ItemID).Scan(&itemSKU, &itemName, &baseUomID); err != nil {
		return nil, shared.NotFound("Barang jadi tidak ditemukan.")
	}
	uomID := strings.TrimSpace(in.UomID)
	if uomID == "" {
		uomID = baseUomID
	}
	if uomID != baseUomID {
		return nil, shared.BadRequest("Satuan hasil BOM harus satuan dasar barang.")
	}
	seenItems := map[string]bool{}
	var maxVer int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(bom_version), 0) FROM mfg_bom WHERE item_id = $1`, in.ItemID).Scan(&maxVer); err != nil {
		return nil, err
	}
	bomVer := maxVer + 1
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = "BOM-" + itemSKU + "-V" + itoa(bomVer)
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "active"
	}
	if status != "draft" && status != "active" && status != "inactive" {
		return nil, shared.BadRequest("Status BOM tidak valid.")
	}
	isDefault := false
	if in.IsDefault != nil {
		isDefault = *in.IsDefault
	} else if bomVer == 1 {
		isDefault = true
	}
	if isDefault {
		if _, err := tx.Exec(ctx, `UPDATE mfg_bom SET is_default = false WHERE item_id = $1`, in.ItemID); err != nil {
			return nil, err
		}
	}

	// Calculate standard costs from lines & routing
	stdMat := decimal.Zero
	type preparedLine struct {
		itemID, uomID string
		qty, scrap    decimal.Decimal
		unitCost      decimal.Decimal
	}
	plines := make([]preparedLine, 0, len(in.Lines))
	for _, l := range in.Lines {
		if strings.TrimSpace(l.ItemID) == "" {
			return nil, shared.BadRequest("Barang bahan wajib dipilih.")
		}
		qty, err := parsePosDec(l.Qty, "qty")
		if err != nil {
			return nil, err
		}
		scrap, err := parseNonNegDec(l.ScrapPercent, "scrapPercent")
		if err != nil {
			return nil, err
		}
		if scrap.GreaterThanOrEqual(decimal.NewFromInt(100)) {
			return nil, shared.BadRequest("Persentase sisa bahan harus kurang dari 100.")
		}
		var lBaseUom string
		if err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, l.ItemID).Scan(&lBaseUom); err != nil {
			return nil, shared.NotFound("Bahan tidak ditemukan.")
		}
		lUom := strings.TrimSpace(l.UomID)
		if lUom == "" {
			lUom = lBaseUom
		}
		if lUom != lBaseUom {
			return nil, shared.BadRequest("Satuan bahan BOM harus satuan dasar barang.")
		}
		if l.ItemID == in.ItemID || seenItems[l.ItemID] {
			return nil, shared.BadRequest("Bahan BOM tidak boleh ganda atau sama dengan barang jadi.")
		}
		seenItems[l.ItemID] = true
		unitCost := decimal.Zero
		if strings.TrimSpace(l.StdUnitCost) != "" {
			unitCost, err = parseNonNegDec(l.StdUnitCost, "stdUnitCost")
			if err != nil {
				return nil, err
			}
		} else {
			// Try moving average from stock_balance
			var totQ, totV decimal.Decimal
			_ = tx.QueryRow(ctx, `SELECT COALESCE(SUM(qty),0), COALESCE(SUM(value),0) FROM stock_balance WHERE item_id = $1`, l.ItemID).Scan(&totQ, &totV)
			if totQ.IsPositive() {
				unitCost = totV.Div(totQ).Round(2)
			}
		}
		eff := EffectiveQty(qty, scrap)
		stdMat = stdMat.Add(eff.Mul(unitCost).Round(2))
		plines = append(plines, preparedLine{
			itemID: l.ItemID, uomID: lUom, qty: qty, scrap: scrap, unitCost: unitCost,
		})
	}

	stdLab := decimal.Zero
	stdOvh := decimal.Zero
	var routingPtr *string
	if in.RoutingID != nil && strings.TrimSpace(*in.RoutingID) != "" {
		rid := strings.TrimSpace(*in.RoutingID)
		routingPtr = &rid
		var sameBranch bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mfg_routing WHERE id = $1 AND branch_id = $2)`, rid, in.BranchID).Scan(&sameBranch); err != nil {
			return nil, err
		}
		if !sameBranch {
			return nil, shared.BadRequest("Routing bukan milik cabang BOM.")
		}
		rops, err := loadRoutingOps(ctx, tx, rid)
		if err != nil {
			return nil, err
		}
		for _, op := range rops {
			h, _ := decimal.NewFromString(op.StdHours)
			lr, _ := decimal.NewFromString(op.LaborRatePerHour)
			or, _ := decimal.NewFromString(op.OverheadRatePerHour)
			stdLab = stdLab.Add(h.Mul(lr).Round(2))
			stdOvh = stdOvh.Add(h.Mul(or).Round(2))
		}
	}
	stdTotal := stdMat.Add(stdLab).Add(stdOvh).Round(2)
	stdUnit := stdTotal.Div(outQty).Round(2)

	bomID := shared.NewID("bom")
	var b BOM
	err = tx.QueryRow(ctx, `
		INSERT INTO mfg_bom (
			id, branch_id, code, item_id, bom_version, output_qty, uom_id, routing_id,
			status, is_default, notes, std_material_cost, std_labor_cost, std_overhead_cost,
			std_total_cost, std_unit_cost, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		RETURNING id, branch_id, code, item_id, bom_version, output_qty::text, uom_id, routing_id,
		          status, is_default, notes, std_material_cost::text, std_labor_cost::text,
		          std_overhead_cost::text, std_total_cost::text, std_unit_cost::text, version, created_at, updated_at
	`, bomID, in.BranchID, code, in.ItemID, bomVer, fmtQty(outQty), uomID, routingPtr,
		status, isDefault, strings.TrimSpace(in.Notes), fmtMoney(stdMat), fmtMoney(stdLab), fmtMoney(stdOvh),
		fmtMoney(stdTotal), fmtMoney(stdUnit), actor.ID).
		Scan(&b.ID, &b.BranchID, &b.Code, &b.ItemID, &b.BomVersion, &b.OutputQty, &b.UomID, &b.RoutingID,
			&b.Status, &b.IsDefault, &b.Notes, &b.StdMaterialCost, &b.StdLaborCost,
			&b.StdOverheadCost, &b.StdTotalCost, &b.StdUnitCost, &b.Version, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode atau versi BOM sudah ada.")
		}
		return nil, err
	}
	b.ItemSKU = itemSKU
	b.ItemName = itemName

	for i, pl := range plines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO mfg_bom_line (id, bom_id, line_no, item_id, uom_id, qty, scrap_percent, std_unit_cost)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		`, shared.NewID("boml"), b.ID, i+1, pl.itemID, pl.uomID, fmtQty(pl.qty), fmtPct(pl.scrap), fmtMoney(pl.unitCost)); err != nil {
			return nil, err
		}
	}
	if err := loadBOMDetails(ctx, tx, &b); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, b.BranchID, "create", "mfg_bom", b.ID, nil, b, "", meta); err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Service) CreateBOM(ctx context.Context, actor *auth.Actor, in BOMInput, meta system.AuditMeta) (*BOM, error) {
	if err := auth.Authorize(actor, "production:create", in.BranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	b, err := s.insertBOMTx(ctx, tx, actor, in, meta)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return b, nil
}

func (s *Service) UpdateBOM(ctx context.Context, actor *auth.Actor, id string, in BOMInput, meta system.AuditMeta) (*BOM, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var branchID, itemID, status string
	var isDefault bool
	var curVer int
	err = tx.QueryRow(ctx, `SELECT branch_id, item_id, status, is_default, version FROM mfg_bom WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &itemID, &status, &isDefault, &curVer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("BOM tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:create", branchID); err != nil {
		return nil, err
	}
	// D-15: optimistic concurrency check when version is supplied.
	if in.Version > 0 && in.Version != curVer {
		return nil, shared.Conflict("Versi BOM sudah berubah. Muat ulang data terbaru.")
	}
	var usedCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mfg_work_order WHERE bom_id = $1 AND status <> 'draft'`, id).Scan(&usedCount); err != nil {
		return nil, shared.Internal("Gagal memeriksa pemakaian BOM pada work order.", err)
	}
	if usedCount > 0 && len(in.Lines) > 0 {
		return nil, shared.Conflict("BOM sudah dipakai oleh work order yang dirilis. Buat versi baru BOM.")
	}
	newStatus := status
	if strings.TrimSpace(in.Status) != "" {
		newStatus = strings.TrimSpace(in.Status)
		// D-14: validasi status BOM agar tidak memicu 500 dari CHECK constraint.
		if newStatus != "draft" && newStatus != "active" && newStatus != "inactive" && newStatus != "obsolete" {
			return nil, shared.BadRequest("Status BOM tidak valid. Pilih: draft, active, inactive, atau obsolete.")
		}
	}
	// D-14: cegah aktivasi BOM yang membentuk siklus.
	if newStatus == "active" {
		if err := checkBOMCycleTx(ctx, tx, id, itemID); err != nil {
			return nil, err
		}
	}
	newDefault := isDefault
	if in.IsDefault != nil {
		newDefault = *in.IsDefault
	}
	if newDefault {
		if _, err := tx.Exec(ctx, `UPDATE mfg_bom SET is_default = false WHERE item_id = $1`, itemID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mfg_bom SET status = $2, is_default = $3, notes = $4, version = version + 1, updated_at = now()
		WHERE id = $1
	`, id, newStatus, newDefault, strings.TrimSpace(in.Notes)); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, branchID, "update", "mfg_bom", id,
		map[string]any{"status": status, "isDefault": isDefault},
		map[string]any{"status": newStatus, "isDefault": newDefault, "notes": strings.TrimSpace(in.Notes)},
		"", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetBOM(ctx, actor, id)
}

// checkBOMCycleTx mendeteksi siklus langsung/tidak langsung antar BOM aktif saat aktivasi (D-14).
func checkBOMCycleTx(ctx context.Context, tx pgx.Tx, bomID, rootItemID string) error {
	visited := map[string]bool{rootItemID: true}
	var walk func(curBomID string) error
	walk = func(curBomID string) error {
		rows, err := tx.Query(ctx, `SELECT item_id FROM mfg_bom_line WHERE bom_id = $1`, curBomID)
		if err != nil {
			return err
		}
		var compItems []string
		for rows.Next() {
			var cid string
			if err := rows.Scan(&cid); err != nil {
				rows.Close()
				return err
			}
			compItems = append(compItems, cid)
		}
		rows.Close()
		for _, cid := range compItems {
			if visited[cid] {
				return shared.BadRequest("BOM membentuk siklus melingkar pada salah satu bahan penyusunnya.")
			}
			var childBomID string
			if err := tx.QueryRow(ctx, `
				SELECT id FROM mfg_bom WHERE item_id = $1 AND status = 'active'
				ORDER BY is_default DESC, bom_version DESC LIMIT 1
			`, cid).Scan(&childBomID); err == nil && childBomID != "" {
				visited[cid] = true
				if err := walk(childBomID); err != nil {
					return err
				}
				delete(visited, cid)
			}
		}
		return nil
	}
	return walk(bomID)
}

func (s *Service) NewBOMVersion(ctx context.Context, actor *auth.Actor, sourceID string, in BOMInput, meta system.AuditMeta) (*BOM, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var src BOM
	err = tx.QueryRow(ctx, `
		SELECT id, branch_id, code, item_id, bom_version, output_qty::text, uom_id, routing_id, status, is_default, notes
		FROM mfg_bom WHERE id = $1 FOR UPDATE
	`, sourceID).Scan(&src.ID, &src.BranchID, &src.Code, &src.ItemID, &src.BomVersion, &src.OutputQty, &src.UomID, &src.RoutingID, &src.Status, &src.IsDefault, &src.Notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("BOM sumber tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:create", src.BranchID); err != nil {
		return nil, err
	}
	if err := loadBOMDetails(ctx, tx, &src); err != nil {
		return nil, err
	}
	merged := BOMInput{
		BranchID:  src.BranchID,
		Code:      in.Code,
		ItemID:    src.ItemID,
		OutputQty: src.OutputQty,
		UomID:     src.UomID,
		RoutingID: src.RoutingID,
		Status:    "active",
		Notes:     src.Notes,
		IsDefault: in.IsDefault,
	}
	if strings.TrimSpace(in.OutputQty) != "" {
		merged.OutputQty = in.OutputQty
	}
	if in.RoutingID != nil {
		merged.RoutingID = in.RoutingID
	}
	if strings.TrimSpace(in.Status) != "" {
		merged.Status = in.Status
	}
	if strings.TrimSpace(in.Notes) != "" {
		merged.Notes = in.Notes
	}
	if len(in.Lines) > 0 {
		merged.Lines = in.Lines
	} else {
		for _, l := range src.Lines {
			merged.Lines = append(merged.Lines, BOMLineInput{
				ItemID:       l.ItemID,
				UomID:        l.UomID,
				Qty:          l.Qty,
				ScrapPercent: l.ScrapPercent,
				StdUnitCost:  l.StdUnitCost,
			})
		}
	}
	isDef := true
	if merged.IsDefault != nil {
		isDef = *merged.IsDefault
	}
	merged.IsDefault = &isDef
	b, err := s.insertBOMTx(ctx, tx, actor, merged, meta)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return b, nil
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
