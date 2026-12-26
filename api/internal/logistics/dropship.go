package logistics

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// DropShip adalah pengiriman langsung pemasok ke pelanggan (SAL-15). Tidak pernah menulis stock_ledger.
type DropShip struct {
	ID              string         `json:"id"`
	Number          string         `json:"number"`
	BranchID        string         `json:"branchId"`
	BranchName      string         `json:"branchName"`
	SalesOrderID    string         `json:"salesOrderId"`
	PurchaseOrderID string         `json:"purchaseOrderId"`
	VendorID        string         `json:"vendorId"`
	VendorName      string         `json:"vendorName"`
	CustomerID      string         `json:"customerId"`
	CustomerName    string         `json:"customerName"`
	DocDate         string         `json:"docDate"`
	Status          string         `json:"status"`
	TrackingNumber  string         `json:"trackingNumber"`
	ReceiverName    string         `json:"receiverName"`
	DeliveredAt     string         `json:"deliveredAt"`
	CancelReason    string         `json:"cancelReason"`
	Notes           string         `json:"notes"`
	Version         int            `json:"version"`
	Lines           []DropShipLine `json:"lines,omitempty"`
}

// DropShipLine memakai qty dalam satuan dasar barang.
type DropShipLine struct {
	ItemID    string `json:"itemId"`
	ItemName  string `json:"itemName,omitempty"`
	Qty       string `json:"qty"`
	UnitCost  string `json:"unitCost"`
	UnitPrice string `json:"unitPrice"`
	Notes     string `json:"notes"`
}

// DropShipInput adalah masukan create/update.
type DropShipInput struct {
	BranchID        string         `json:"branchId"`
	SalesOrderID    string         `json:"salesOrderId"`
	PurchaseOrderID string         `json:"purchaseOrderId"`
	VendorID        string         `json:"vendorId"`
	CustomerID      string         `json:"customerId"`
	DocDate         string         `json:"docDate"`
	TrackingNumber  string         `json:"trackingNumber"`
	Notes           string         `json:"notes"`
	Version         int            `json:"version"`
	Lines           []DropShipLine `json:"lines"`
}

// DropShipAction adalah masukan dispatch/deliver/cancel.
type DropShipAction struct {
	Version        int    `json:"version"`
	TrackingNumber string `json:"trackingNumber"`
	ReceiverName   string `json:"receiverName"`
	DeliveredAt    string `json:"deliveredAt"`
	Reason         string `json:"reason"`
}

const dropShipSelect = `
	SELECT d.id, COALESCE(d.number,''), d.branch_id, b.name, COALESCE(d.sales_order_id,''), COALESCE(d.purchase_order_id,''),
	       d.vendor_id, v.name, d.customer_id, c.name, d.doc_date::text, d.status, d.tracking_no, d.receiver_name,
	       COALESCE(d.delivered_at::text,''), COALESCE(d.cancel_reason,''), d.notes, d.version
	FROM drop_ship_order d
	JOIN branch b ON b.id = d.branch_id
	JOIN party v ON v.id = d.vendor_id
	JOIN party c ON c.id = d.customer_id`

func scanDropShip(row pgx.Row) (DropShip, error) {
	var d DropShip
	err := row.Scan(&d.ID, &d.Number, &d.BranchID, &d.BranchName, &d.SalesOrderID, &d.PurchaseOrderID,
		&d.VendorID, &d.VendorName, &d.CustomerID, &d.CustomerName, &d.DocDate, &d.Status, &d.TrackingNumber, &d.ReceiverName,
		&d.DeliveredAt, &d.CancelReason, &d.Notes, &d.Version)
	return d, err
}

// ListDropShips mengembalikan drop-ship pada cabang actor.
func (s *Service) ListDropShips(ctx context.Context, actor *auth.Actor, branchID, status string) ([]DropShip, error) {
	branches, err := scopeBranches(actor, branchID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, dropShipSelect+`
		WHERE d.branch_id = ANY($1) AND ($2 = '' OR d.status = $2)
		ORDER BY d.doc_date DESC, d.created_at DESC`, branches, strings.TrimSpace(status))
	if err != nil {
		return nil, shared.Internal("Gagal membaca drop-ship.", err)
	}
	defer rows.Close()
	out := []DropShip{}
	for rows.Next() {
		d, err := scanDropShip(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca drop-ship.", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDropShip membaca satu drop-ship beserta barisnya.
func (s *Service) GetDropShip(ctx context.Context, actor *auth.Actor, id string) (*DropShip, error) {
	d, err := scanDropShip(s.pool.QueryRow(ctx, dropShipSelect+` WHERE d.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Drop-ship tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca drop-ship.", err)
	}
	if err := requireBranch(actor, d.BranchID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT l.item_id, i.name, l.qty::text, l.unit_cost::text, l.unit_price::text, l.notes
		FROM drop_ship_line l JOIN item i ON i.id = l.item_id
		WHERE l.drop_ship_id = $1 ORDER BY l.id`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris drop-ship.", err)
	}
	defer rows.Close()
	d.Lines = []DropShipLine{}
	for rows.Next() {
		var l DropShipLine
		if err := rows.Scan(&l.ItemID, &l.ItemName, &l.Qty, &l.UnitCost, &l.UnitPrice, &l.Notes); err != nil {
			return nil, shared.Internal("Gagal membaca baris drop-ship.", err)
		}
		d.Lines = append(d.Lines, l)
	}
	return &d, rows.Err()
}

// SaveDropShip membuat (id kosong) atau mengubah draft drop-ship.
func (s *Service) SaveDropShip(ctx context.Context, actor *auth.Actor, id string, in DropShipInput, meta system.AuditMeta) (*DropShip, error) {
	docDate, err := parseDate(in.DocDate, "Tanggal")
	if err != nil {
		return nil, err
	}
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal satu baris barang.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if id != "" {
		var branchID, status string
		var version int
		err := tx.QueryRow(ctx, `SELECT branch_id, status, version FROM drop_ship_order WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Drop-ship tidak ditemukan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal membaca drop-ship.", err)
		}
		if err := requireBranch(actor, branchID); err != nil {
			return nil, err
		}
		if branchID != in.BranchID {
			return nil, shared.BadRequest("Cabang drop-ship tidak dapat diubah.")
		}
		if status != "draft" {
			return nil, shared.Conflict("Hanya draft yang dapat diubah.")
		}
		if version != in.Version {
			return nil, shared.Conflict("Drop-ship telah diubah pengguna lain.")
		}
	}

	if err := checkParty(ctx, tx, in.VendorID, "is_supplier", "Pemasok"); err != nil {
		return nil, err
	}
	if err := checkParty(ctx, tx, in.CustomerID, "is_customer", "Pelanggan"); err != nil {
		return nil, err
	}

	// Pesanan rujukan dikunci agar kuantitas kumulatif tidak bisa terlampaui bersamaan.
	refs := []struct {
		id, partyID, label, order, partyCol, column, lines, fk, qty string
	}{
		{in.SalesOrderID, in.CustomerID, "Pesanan penjualan", "sales_order", "customer_id", "sales_order_id", "sales_order_line", "sales_order_id", "base_qty"},
		{in.PurchaseOrderID, in.VendorID, "Pesanan pembelian", "purchase_order", "vendor_id", "purchase_order_id", "purchase_order_line", "po_id", "qty * conversion_factor"},
	}
	for _, r := range refs {
		if strings.TrimSpace(r.id) == "" {
			continue
		}
		var branchID, partyID, status string
		err := tx.QueryRow(ctx, `SELECT branch_id, `+r.partyCol+`, status FROM `+r.order+` WHERE id = $1 FOR UPDATE`, r.id).Scan(&branchID, &partyID, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.BadRequest(r.label + " tidak ditemukan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal memeriksa pesanan.", err)
		}
		if branchID != in.BranchID || partyID != r.partyID {
			return nil, shared.BadRequest(r.label + " milik cabang atau kontak lain.")
		}
		if status == "draft" || status == "cancelled" || status == "pending_approval" {
			return nil, shared.Conflict(r.label + " belum disetujui atau sudah dibatalkan.")
		}
	}

	total := map[string]decimal.Decimal{}
	for i := range in.Lines {
		l := &in.Lines[i]
		qty, err := positiveQty(l.Qty)
		if err != nil {
			return nil, err
		}
		for _, p := range []*string{&l.UnitCost, &l.UnitPrice} {
			if strings.TrimSpace(*p) == "" {
				*p = "0"
			}
			v, err := shared.ParseQty(*p)
			if err != nil || v.IsNegative() {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: harga tidak valid.", i+1))
			}
		}
		var itemType string
		var active bool
		err = tx.QueryRow(ctx, `SELECT item_type, active FROM item WHERE id = $1`, l.ItemID).Scan(&itemType, &active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang tidak ditemukan atau nonaktif.", i+1))
		}
		if err != nil {
			return nil, shared.Internal("Gagal memeriksa barang.", err)
		}
		total[l.ItemID] = total[l.ItemID].Add(qty)
	}

	for _, r := range refs {
		if strings.TrimSpace(r.id) == "" {
			continue
		}
		for itemID, qty := range total {
			var ordered, used string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(`+r.qty+`),0)::text FROM `+r.lines+` WHERE `+r.fk+` = $1 AND item_id = $2`, r.id, itemID).Scan(&ordered); err != nil {
				return nil, shared.Internal("Gagal memeriksa baris pesanan.", err)
			}
			if err := tx.QueryRow(ctx, `
				SELECT COALESCE(sum(l.qty),0)::text FROM drop_ship_line l JOIN drop_ship_order d ON d.id = l.drop_ship_id
				WHERE d.`+r.column+` = $1 AND l.item_id = $2 AND d.status <> 'cancelled' AND d.id <> $3`, r.id, itemID, id).Scan(&used); err != nil {
				return nil, shared.Internal("Gagal memeriksa drop-ship terkait.", err)
			}
			o, _ := decimal.NewFromString(ordered)
			u, _ := decimal.NewFromString(used)
			if u.Add(qty).GreaterThan(o) {
				return nil, shared.Conflict(fmt.Sprintf("%s: kuantitas drop-ship melebihi sisa pesanan.", r.label))
			}
		}
	}

	action := "drop_ship_update"
	if id == "" {
		action = "drop_ship_create"
		id = shared.NewID("ds")
		number, err := accounting.NextDocNumberTx(ctx, tx, "DS", in.BranchID, docDate, "DS")
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO drop_ship_order (id, number, branch_id, sales_order_id, purchase_order_id, vendor_id, customer_id, doc_date, tracking_no, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9,$10,$11)`,
			id, number, in.BranchID, emptyToNil(in.SalesOrderID), emptyToNil(in.PurchaseOrderID), in.VendorID, in.CustomerID, docDate,
			strings.TrimSpace(in.TrackingNumber), strings.TrimSpace(in.Notes), actor.ID)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan drop-ship.", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE drop_ship_order SET sales_order_id=$2, purchase_order_id=$3, vendor_id=$4, customer_id=$5, doc_date=$6::date,
			       tracking_no=$7, notes=$8, version=version+1, updated_at=now() WHERE id=$1`,
			id, emptyToNil(in.SalesOrderID), emptyToNil(in.PurchaseOrderID), in.VendorID, in.CustomerID, docDate,
			strings.TrimSpace(in.TrackingNumber), strings.TrimSpace(in.Notes)); err != nil {
			return nil, shared.Internal("Gagal memperbarui drop-ship.", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM drop_ship_line WHERE drop_ship_id = $1`, id); err != nil {
			return nil, shared.Internal("Gagal mengganti baris drop-ship.", err)
		}
	}
	for i, l := range in.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO drop_ship_line (id, drop_ship_id, item_id, qty, unit_cost, unit_price, notes)
			VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6::numeric,$7)`,
			fmt.Sprintf("%s-l%04d", id, i+1), id, l.ItemID, l.Qty, l.UnitCost, l.UnitPrice, l.Notes); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris drop-ship.", err)
		}
	}
	if err := audit(ctx, tx, actor, action, "drop_ship_order", id, in.BranchID, in, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetDropShip(ctx, actor, id)
}

// TransitionDropShip menjalankan dispatch, deliver, atau cancel.
func (s *Service) TransitionDropShip(ctx context.Context, actor *auth.Actor, id, action string, in DropShipAction, meta system.AuditMeta) (*DropShip, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var branchID, status, docDate string
	var version int
	err = tx.QueryRow(ctx, `SELECT branch_id, status, version, doc_date::text FROM drop_ship_order WHERE id = $1 FOR UPDATE`, id).Scan(&branchID, &status, &version, &docDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Drop-ship tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca drop-ship.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	if version != in.Version {
		return nil, shared.Conflict("Drop-ship telah diubah pengguna lain.")
	}

	switch action {
	case "dispatch":
		if status != "draft" {
			return nil, shared.Conflict("Hanya draft yang dapat ditandai dikirim.")
		}
		_, err = tx.Exec(ctx, `UPDATE drop_ship_order SET status='dispatched', tracking_no=COALESCE(NULLIF($2,''), tracking_no), version=version+1, updated_at=now() WHERE id=$1`,
			id, strings.TrimSpace(in.TrackingNumber))
	case "deliver":
		if status != "dispatched" {
			return nil, shared.Conflict("Hanya drop-ship yang sudah dikirim yang dapat diterima.")
		}
		receiver := strings.TrimSpace(in.ReceiverName)
		if receiver == "" {
			return nil, shared.BadRequest("Nama penerima wajib diisi.")
		}
		at, derr := parseDate(in.DeliveredAt, "Tanggal terima")
		if derr != nil {
			return nil, derr
		}
		if at < docDate {
			return nil, shared.BadRequest("Tanggal terima tidak boleh sebelum tanggal dokumen.")
		}
		_, err = tx.Exec(ctx, `UPDATE drop_ship_order SET status='delivered', receiver_name=$2, delivered_at=$3::date, version=version+1, updated_at=now() WHERE id=$1`, id, receiver, at)
	case "cancel":
		if status != "draft" && status != "dispatched" {
			return nil, shared.Conflict("Drop-ship yang sudah diterima atau dibatalkan tidak dapat dibatalkan.")
		}
		if strings.TrimSpace(in.Reason) == "" {
			return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
		}
		_, err = tx.Exec(ctx, `UPDATE drop_ship_order SET status='cancelled', cancel_reason=$2, version=version+1, updated_at=now() WHERE id=$1`, id, strings.TrimSpace(in.Reason))
	default:
		return nil, shared.BadRequest("Aksi tidak dikenal.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengubah status drop-ship.", err)
	}
	if err := audit(ctx, tx, actor, "drop_ship_"+action, "drop_ship_order", id, branchID, in, in.Reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetDropShip(ctx, actor, id)
}
