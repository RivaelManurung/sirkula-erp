package logistics

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Bin adalah lokasi bin/rak dalam gudang (INV-12). Penempatan bin tidak mengubah stok gudang.
type Bin struct {
	ID            string `json:"id"`
	WarehouseID   string `json:"warehouseId"`
	WarehouseName string `json:"warehouseName"`
	Code          string `json:"code"`
	Zone          string `json:"zone"`
	Aisle         string `json:"aisle"`
	Rack          string `json:"rack"`
	Level         string `json:"level"`
	CapacityQty   string `json:"capacityQty"`
	StockQty      string `json:"stockQty"`
	Active        bool   `json:"active"`
}

// BinInput adalah masukan create/update bin.
type BinInput struct {
	WarehouseID string `json:"warehouseId"`
	Code        string `json:"code"`
	Zone        string `json:"zone"`
	Aisle       string `json:"aisle"`
	Rack        string `json:"rack"`
	Level       string `json:"level"`
	CapacityQty string `json:"capacityQty"`
	Active      *bool  `json:"active"`
}

// BinMoveInput adalah masukan putaway atau pengambilan dari bin.
type BinMoveInput struct {
	BinID     string `json:"binId"`
	ItemID    string `json:"itemId"`
	Qty       string `json:"qty"`
	Reference string `json:"reference"`
}

// PickSuggestion adalah satu saran lokasi ambil.
type PickSuggestion struct {
	BinID        string `json:"binId"`
	BinCode      string `json:"binCode"`
	Zone         string `json:"zone"`
	AvailableQty string `json:"availableQty"`
	PickQty      string `json:"pickQty"`
}

// PickPlan memuat saran dan kekurangan qty.
type PickPlan struct {
	Suggestions []PickSuggestion `json:"suggestions"`
	ShortageQty string           `json:"shortageQty"`
}

const binSelect = `
	SELECT wb.id, wb.warehouse_id, w.name, wb.code, wb.zone, wb.aisle, wb.rack, wb.level, wb.capacity_qty::text,
	       COALESCE((SELECT sum(bs.qty) FROM bin_stock bs WHERE bs.bin_id = wb.id), 0)::numeric(20,6)::text, wb.active
	FROM warehouse_bin wb JOIN warehouse w ON w.id = wb.warehouse_id`

func scanBin(row pgx.Row) (Bin, error) {
	var b Bin
	err := row.Scan(&b.ID, &b.WarehouseID, &b.WarehouseName, &b.Code, &b.Zone, &b.Aisle, &b.Rack, &b.Level, &b.CapacityQty, &b.StockQty, &b.Active)
	return b, err
}

// ListBins mengembalikan bin pada gudang di cabang actor.
func (s *Service) ListBins(ctx context.Context, actor *auth.Actor, warehouseID string) ([]Bin, error) {
	if err := auth.Authorize(actor, "inventory:view", ""); err != nil {
		return nil, err
	}
	branches := actor.AllowedBranchIDs("inventory:view")
	if warehouseID != "" {
		branch, err := warehouseBranch(ctx, s.pool, actor, warehouseID)
		if err != nil {
			return nil, err
		}
		if err := auth.Authorize(actor, "inventory:view", branch); err != nil {
			return nil, err
		}
	}

	rows, err := s.pool.Query(ctx, binSelect+` WHERE wb.branch_id = ANY($1) AND ($2 = '' OR wb.warehouse_id = $2) ORDER BY w.name, wb.code`, branches, warehouseID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca bin.", err)
	}
	defer rows.Close()
	out := []Bin{}
	for rows.Next() {
		b, err := scanBin(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca bin.", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func warehouseBranch(ctx context.Context, q querier, actor *auth.Actor, warehouseID string) (string, error) {
	var branchID string
	err := q.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, warehouseID).Scan(&branchID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.NotFound("Gudang tidak ditemukan.")
	}
	if err != nil {
		return "", shared.Internal("Gagal membaca gudang.", err)
	}
	return branchID, requireBranch(actor, branchID)
}

// SaveBin membuat (id kosong) atau mengubah bin. Gudang bin tidak dapat dipindah.
func (s *Service) SaveBin(ctx context.Context, actor *auth.Actor, id string, in BinInput, meta system.AuditMeta) (*Bin, error) {
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		return nil, shared.BadRequest("Kode bin wajib diisi.")
	}
	if strings.TrimSpace(in.CapacityQty) == "" {
		in.CapacityQty = "0"
	}
	capacity, err := shared.ParseQty(in.CapacityQty)
	if err != nil || capacity.IsNegative() {
		return nil, shared.BadRequest("Kapasitas tidak valid.")
	}
	active := in.Active == nil || *in.Active

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	action := "warehouse_bin_update"
	if id != "" {
		var wh string
		err := tx.QueryRow(ctx, `SELECT warehouse_id FROM warehouse_bin WHERE id=$1 FOR UPDATE`, id).Scan(&wh)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Bin tidak ditemukan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal membaca bin.", err)
		}
		in.WarehouseID = wh
	}
	branchID, err := warehouseBranch(ctx, tx, actor, in.WarehouseID)
	if err != nil {
		return nil, err
	}
	args := []any{in.Code, strings.TrimSpace(in.Zone), strings.TrimSpace(in.Aisle), strings.TrimSpace(in.Rack), strings.TrimSpace(in.Level), in.CapacityQty, active}
	if id == "" {
		action = "warehouse_bin_create"
		id = shared.NewID("bin")
		_, err = tx.Exec(ctx, `
			INSERT INTO warehouse_bin (code, zone, aisle, rack, level, capacity_qty, active, id, warehouse_id, branch_id)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7,$8,$9,$10)`, append(args, id, in.WarehouseID, branchID)...)
	} else {
		if !active {
			var has bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bin_stock WHERE bin_id=$1 AND qty > 0)`, id).Scan(&has); err != nil {
				return nil, shared.Internal("Gagal memeriksa isi bin.", err)
			}
			if has {
				return nil, shared.Conflict("Bin yang masih berisi barang tidak dapat dinonaktifkan.")
			}
		}
		_, err = tx.Exec(ctx, `UPDATE warehouse_bin SET code=$1, zone=$2, aisle=$3, rack=$4, level=$5, capacity_qty=$6::numeric, active=$7 WHERE id=$8`, append(args, id)...)
	}
	if pgCode(err) == "23505" {
		return nil, shared.Conflict("Kode bin sudah dipakai di gudang ini.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan bin.", err)
	}
	if err := audit(ctx, tx, actor, action, "warehouse_bin", id, branchID, in, "", meta); err != nil {
		return nil, err
	}
	b, err := scanBin(tx.QueryRow(ctx, binSelect+` WHERE wb.id=$1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca bin.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return &b, nil
}

// MoveBin mencatat putaway atau pengambilan. Total seluruh bin tidak boleh melebihi stok gudang.
func (s *Service) MoveBin(ctx context.Context, actor *auth.Actor, direction string, in BinMoveInput, idemKey string, meta system.AuditMeta) (*Bin, error) {
	qty, err := positiveQty(in.Qty)
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var warehouseID, branchID string
	var capacity decimal.Decimal
	var active bool
	err = tx.QueryRow(ctx, `SELECT warehouse_id, branch_id, capacity_qty, active FROM warehouse_bin WHERE id=$1 FOR UPDATE`, in.BinID).Scan(&warehouseID, &branchID, &capacity, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Bin tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca bin.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	claimed, err := claimKey(ctx, tx, idemKey, "bin_"+direction, actor.ID, hashJSON([]any{in, direction}))
	if err != nil {
		return nil, err
	}
	if claimed {
		if !active {
			return nil, shared.Conflict("Bin nonaktif.")
		}
		delta := qty
		if direction == "putaway" {
			// Kunci saldo gudang agar putaway serentak ke bin berbeda tidak melampaui stok.
			var onHand decimal.Decimal
			err := tx.QueryRow(ctx, `SELECT qty FROM stock_balance WHERE item_id=$1 AND warehouse_id=$2 FOR UPDATE`, in.ItemID, warehouseID).Scan(&onHand)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.Internal("Gagal membaca stok.", err)
			}
			var placed, inBin decimal.Decimal
			if err := tx.QueryRow(ctx, `
				SELECT COALESCE(sum(qty) FILTER (WHERE warehouse_id=$2 AND item_id=$1),0), COALESCE(sum(qty) FILTER (WHERE bin_id=$3),0)
				FROM bin_stock WHERE warehouse_id=$2`, in.ItemID, warehouseID, in.BinID).Scan(&placed, &inBin); err != nil {
				return nil, shared.Internal("Gagal membaca isi bin.", err)
			}
			if placed.Add(qty).GreaterThan(onHand) {
				return nil, shared.Conflict("Kuantitas melebihi stok gudang yang belum ditempatkan (" + shared.FormatQty(decimal.Max(onHand.Sub(placed), decimal.Zero)) + ").")
			}
			if capacity.IsPositive() && inBin.Add(qty).GreaterThan(capacity) {
				return nil, shared.Conflict("Kuantitas melebihi kapasitas bin.")
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO bin_stock (id, bin_id, warehouse_id, item_id, qty) VALUES ($1,$2,$3,$4,$5::numeric)
				ON CONFLICT (bin_id, item_id) DO UPDATE SET qty = bin_stock.qty + EXCLUDED.qty, updated_at = now()`,
				shared.NewID("bst"), in.BinID, warehouseID, in.ItemID, delta.String()); err != nil {
				return nil, shared.Internal("Gagal menyimpan isi bin.", err)
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE bin_stock SET qty = qty - $3::numeric, updated_at = now() WHERE bin_id=$1 AND item_id=$2 AND qty >= $3::numeric`,
				in.BinID, in.ItemID, delta.String())
			if err != nil {
				return nil, shared.Internal("Gagal mengurangi isi bin.", err)
			}
			if tag.RowsAffected() == 0 {
				return nil, shared.Conflict("Isi bin tidak mencukupi.")
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO bin_movement (id, bin_id, warehouse_id, branch_id, item_id, direction, qty, reference, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8,$9)`,
			shared.NewID("bmv"), in.BinID, warehouseID, branchID, in.ItemID, direction, qty.String(), strings.TrimSpace(in.Reference), actor.ID); err != nil {
			return nil, shared.Internal("Gagal mencatat mutasi bin.", err)
		}
		if err := audit(ctx, tx, actor, "warehouse_bin_"+direction, "warehouse_bin", in.BinID, branchID, in, "", meta); err != nil {
			return nil, err
		}
	}
	b, err := scanBin(tx.QueryRow(ctx, binSelect+` WHERE wb.id=$1`, in.BinID))
	if err != nil {
		return nil, shared.Internal("Gagal membaca bin.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return &b, nil
}

// SuggestPick menyarankan bin dengan isi paling lama dulu.
func (s *Service) SuggestPick(ctx context.Context, actor *auth.Actor, warehouseID, itemID, rawQty string) (*PickPlan, error) {
	need, err := positiveQty(rawQty)
	if err != nil {
		return nil, err
	}
	branch, err := warehouseBranch(ctx, s.pool, actor, warehouseID)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:view", branch); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT wb.id, wb.code, wb.zone, bs.qty
		FROM bin_stock bs JOIN warehouse_bin wb ON wb.id = bs.bin_id
		WHERE bs.warehouse_id=$1 AND bs.item_id=$2 AND bs.qty > 0 AND wb.active
		ORDER BY bs.updated_at, wb.code`, warehouseID, itemID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca isi bin.", err)
	}
	defer rows.Close()
	plan := &PickPlan{Suggestions: []PickSuggestion{}}
	for rows.Next() && need.IsPositive() {
		var p PickSuggestion
		var avail decimal.Decimal
		if err := rows.Scan(&p.BinID, &p.BinCode, &p.Zone, &avail); err != nil {
			return nil, shared.Internal("Gagal membaca isi bin.", err)
		}
		take := decimal.Min(avail, need)
		need = need.Sub(take)
		p.AvailableQty, p.PickQty = shared.FormatQty(avail), shared.FormatQty(take)
		plan.Suggestions = append(plan.Suggestions, p)
	}
	plan.ShortageQty = shared.FormatQty(need)
	return plan, rows.Err()
}
