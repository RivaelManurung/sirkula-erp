package purchasing

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// TransferRequest is an inter-branch/inter-warehouse stock transfer request (INV-23).
type TransferRequest struct {
	ID                string                `json:"id"`
	Number            *string               `json:"number"`
	RequesterBranchID string                `json:"requesterBranchId"`
	SourceBranchID    string                `json:"sourceBranchId"`
	FromWarehouseID   string                `json:"fromWarehouseId"`
	FromWarehouseName string                `json:"fromWarehouseName,omitempty"`
	ToWarehouseID     string                `json:"toWarehouseId"`
	ToWarehouseName   string                `json:"toWarehouseName,omitempty"`
	DocDate           string                `json:"docDate"`
	NeededDate        *string               `json:"neededDate"`
	RequesterID       string                `json:"requesterId"`
	RequesterName     string                `json:"requesterName,omitempty"`
	Status            string                `json:"status"`
	DispatchStatus    string                `json:"dispatchStatus"`
	Version           int                   `json:"version"`
	Notes             *string               `json:"notes"`
	CancelReason      *string               `json:"cancelReason"`
	CreatedBy         string                `json:"createdBy"`
	ApprovedBy        *string               `json:"approvedBy"`
	PostedBy          *string               `json:"postedBy"`
	PostedAt          *string               `json:"postedAt"`
	CreatedAt         string                `json:"createdAt"`
	UpdatedAt         string                `json:"updatedAt"`
	Lines             []TransferRequestLine `json:"lines,omitempty"`
	Approval          *approvalInfo         `json:"approval,omitempty"`
}

type TransferRequestLine struct {
	ID       string  `json:"id"`
	LineNo   int     `json:"lineNo"`
	ItemID   string  `json:"itemId"`
	ItemName string  `json:"itemName,omitempty"`
	UOMID    string  `json:"uomId"`
	Qty      string  `json:"qty"`
	SentQty  string  `json:"sentQty"`
	Notes    *string `json:"notes"`
}

type TransferRequestLineInput struct {
	ItemID string `json:"itemId"`
	UOMID  string `json:"uomId"`
	Qty    string `json:"qty"`
	Notes  string `json:"notes"`
}

type TransferRequestInput struct {
	RequesterBranchID string                     `json:"requesterBranchId"`
	SourceBranchID    string                     `json:"sourceBranchId"`
	FromWarehouseID   string                     `json:"fromWarehouseId"`
	ToWarehouseID     string                     `json:"toWarehouseId"`
	DocDate           string                     `json:"docDate"`
	NeededDate        string                     `json:"neededDate"`
	Notes             string                     `json:"notes"`
	Lines             []TransferRequestLineInput `json:"lines"`
}

const transferReqCols = `r.id, r.number, r.requester_branch_id, r.source_branch_id, r.from_warehouse_id, COALESCE(wf.name, ''),
	r.to_warehouse_id, COALESCE(wt.name, ''), r.doc_date::text, r.needed_date::text, r.requester_id, COALESCE(u.name, ''),
	r.status, r.version, r.notes, r.cancel_reason, r.created_by, r.approved_by, r.posted_by, r.posted_at::text,
	r.created_at::text, r.updated_at::text`

func transferReqSelect() string {
	return `SELECT ` + transferReqCols + ` FROM transfer_request r
		LEFT JOIN warehouse wf ON wf.id = r.from_warehouse_id LEFT JOIN warehouse wt ON wt.id = r.to_warehouse_id
		LEFT JOIN app_user u ON u.id = r.requester_id`
}

func scanTransferReq(row pgx.Row) (*TransferRequest, error) {
	var r TransferRequest
	err := row.Scan(&r.ID, &r.Number, &r.RequesterBranchID, &r.SourceBranchID, &r.FromWarehouseID, &r.FromWarehouseName,
		&r.ToWarehouseID, &r.ToWarehouseName, &r.DocDate, &r.NeededDate, &r.RequesterID, &r.RequesterName,
		&r.Status, &r.Version, &r.Notes, &r.CancelReason, &r.CreatedBy, &r.ApprovedBy, &r.PostedBy, &r.PostedAt,
		&r.CreatedAt, &r.UpdatedAt)
	return &r, err
}

func (s *Service) loadTransferReqTx(ctx context.Context, tx pgx.Tx, id string) (*TransferRequest, error) {
	r, err := scanTransferReq(tx.QueryRow(ctx, transferReqSelect()+` WHERE r.id = $1`, id))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT l.id, l.line_no, l.item_id, COALESCE(i.name, ''), l.uom_id, l.qty::text, l.notes,
		COALESCE((SELECT sum(tl.base_qty) FROM stock_transfer_line tl JOIN stock_transfer t ON t.id = tl.transfer_id
			WHERE tl.transfer_request_line_id = l.id AND t.status IN ('dispatched', 'received', 'closed')), 0)::text
		FROM transfer_request_line l LEFT JOIN item i ON i.id = l.item_id WHERE l.request_id = $1 ORDER BY l.line_no`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris permintaan transfer.", err)
	}
	defer rows.Close()
	r.Lines = []TransferRequestLine{}
	for rows.Next() {
		var l TransferRequestLine
		if err := rows.Scan(&l.ID, &l.LineNo, &l.ItemID, &l.ItemName, &l.UOMID, &l.Qty, &l.Notes, &l.SentQty); err != nil {
			return nil, shared.Internal("Gagal memindai baris permintaan transfer.", err)
		}
		r.Lines = append(r.Lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris permintaan transfer.", err)
	}
	// Derive dispatch status from linked stock transfers.
	allFull := len(r.Lines) > 0
	anySent := false
	for _, l := range r.Lines {
		// convert sent base qty to requested uom is approximated by comparing base qty via item_uom factor
		var factorStr string
		_ = tx.QueryRow(ctx, `SELECT conversion_factor::text FROM item_uom WHERE item_id = $1 AND uom_id = $2`, l.ItemID, l.UOMID).Scan(&factorStr)
		factor := decimal.NewFromInt(1)
		if factorStr != "" {
			factor = mustDec(factorStr)
		}
		reqBase := mustDec(l.Qty).Mul(factor)
		sent := mustDec(l.SentQty)
		if sent.IsPositive() {
			anySent = true
		}
		if sent.LessThan(reqBase) {
			allFull = false
		}
	}
	switch {
	case r.Status != "posted":
		r.DispatchStatus = "belum"
	case allFull:
		r.DispatchStatus = "penuh"
	case anySent:
		r.DispatchStatus = "sebagian"
	default:
		r.DispatchStatus = "belum"
	}
	return r, nil
}

func (s *Service) ListTransferRequests(ctx context.Context, actor *auth.Actor, branchID, status string, limit, offset int) ([]TransferRequest, int, error) {
	if err := auth.Authorize(actor, "inventory:view", ""); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	rows, err := s.pool.Query(ctx, `SELECT `+transferReqCols+`, count(*) OVER()
		FROM transfer_request r LEFT JOIN warehouse wf ON wf.id = r.from_warehouse_id LEFT JOIN warehouse wt ON wt.id = r.to_warehouse_id
		LEFT JOIN app_user u ON u.id = r.requester_id
		WHERE ($1 = '' OR r.requester_branch_id = $1 OR r.source_branch_id = $1) AND ($2 = '' OR r.status = $2)
		ORDER BY r.created_at DESC, r.id DESC LIMIT $3 OFFSET $4`, strings.TrimSpace(branchID), strings.TrimSpace(status), limit, offset)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca permintaan transfer.", err)
	}
	defer rows.Close()
	out := []TransferRequest{}
	total := 0
	for rows.Next() {
		var r TransferRequest
		var c int
		if err := rows.Scan(&r.ID, &r.Number, &r.RequesterBranchID, &r.SourceBranchID, &r.FromWarehouseID, &r.FromWarehouseName,
			&r.ToWarehouseID, &r.ToWarehouseName, &r.DocDate, &r.NeededDate, &r.RequesterID, &r.RequesterName,
			&r.Status, &r.Version, &r.Notes, &r.CancelReason, &r.CreatedBy, &r.ApprovedBy, &r.PostedBy, &r.PostedAt,
			&r.CreatedAt, &r.UpdatedAt, &c); err != nil {
			return nil, 0, shared.Internal("Gagal memindai permintaan transfer.", err)
		}
		total = c
		if actor.HasBranch(r.RequesterBranchID) || actor.HasBranch(r.SourceBranchID) {
			out = append(out, r)
		}
	}
	return out, total, rows.Err()
}

func (s *Service) GetTransferRequest(ctx context.Context, actor *auth.Actor, id string) (*TransferRequest, error) {
	if err := auth.Authorize(actor, "inventory:view", ""); err != nil {
		return nil, err
	}
	r, err := scanTransferReq(s.pool.QueryRow(ctx, transferReqSelect()+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Permintaan transfer tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca permintaan transfer.", err)
	}
	if !actor.HasBranch(r.RequesterBranchID) && !actor.HasBranch(r.SourceBranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang dokumen ini.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	out, err := s.loadTransferReqTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca permintaan transfer.", err)
	}
	out.Approval, _ = latestApprovalTx(ctx, tx, "transfer_request", id)
	return out, nil
}

func saveTransferReqLinesTx(ctx context.Context, tx pgx.Tx, reqID string, inputs []TransferRequestLineInput) error {
	if len(inputs) == 0 {
		return shared.BadRequest("Minimal satu baris permintaan transfer harus diisi.")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM transfer_request_line WHERE request_id = $1`, reqID); err != nil {
		return shared.Internal("Gagal mengganti baris permintaan transfer.", err)
	}
	for i, in := range inputs {
		lineNo := i + 1
		if strings.TrimSpace(in.ItemID) == "" || strings.TrimSpace(in.UOMID) == "" {
			return shared.BadRequest("Baris " + itoa(lineNo) + ": barang dan satuan wajib diisi.")
		}
		qty, err := shared.ParseQty(strings.TrimSpace(in.Qty))
		if err != nil || !qty.IsPositive() {
			return shared.BadRequest("Baris " + itoa(lineNo) + ": jumlah tidak valid.")
		}
		var itemType string
		if err := tx.QueryRow(ctx, `SELECT item_type FROM item WHERE id = $1 AND active = true`, in.ItemID).Scan(&itemType); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return shared.BadRequest("Baris " + itoa(lineNo) + ": barang tidak ditemukan.")
			}
			return shared.Internal("Gagal membaca barang.", err)
		}
		if itemType != "stock" {
			return shared.BadRequest("Baris " + itoa(lineNo) + ": hanya barang persediaan yang dapat ditransfer.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO transfer_request_line (id, request_id, line_no, item_id, uom_id, qty, notes)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7)`, shared.NewID("trl"), reqID, lineNo, in.ItemID, in.UOMID, qty.String(), strPtr(in.Notes)); err != nil {
			return shared.Internal("Gagal menyimpan baris permintaan transfer.", err)
		}
	}
	return nil
}

func validateTransferWarehousesTx(ctx context.Context, tx pgx.Tx, fromID, toID string) (fromBranch, toBranch string, err error) {
	if fromID == "" || toID == "" || fromID == toID {
		return "", "", shared.BadRequest("Gudang asal dan tujuan wajib diisi dan tidak boleh sama.")
	}
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1 AND active = true`, fromID).Scan(&fromBranch); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", shared.BadRequest("Gudang asal tidak ditemukan.")
		}
		return "", "", shared.Internal("Gagal membaca gudang asal.", err)
	}
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1 AND active = true`, toID).Scan(&toBranch); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", shared.BadRequest("Gudang tujuan tidak ditemukan.")
		}
		return "", "", shared.Internal("Gagal membaca gudang tujuan.", err)
	}
	return fromBranch, toBranch, nil
}

func (s *Service) CreateTransferRequest(ctx context.Context, actor *auth.Actor, in TransferRequestInput, meta system.AuditMeta) (*TransferRequest, error) {
	if in.RequesterBranchID == "" {
		in.RequesterBranchID = actor.Branches[0].ID
	}
	if err := auth.Authorize(actor, "inventory:create", in.RequesterBranchID); err != nil {
		return nil, err
	}
	if in.DocDate == "" {
		in.DocDate = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(in.DocDate) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	if in.NeededDate != "" && !validDate(in.NeededDate) {
		return nil, shared.BadRequest("Tanggal dibutuhkan tidak valid.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	fromBranch, toBranch, err := validateTransferWarehousesTx(ctx, tx, in.FromWarehouseID, in.ToWarehouseID)
	if err != nil {
		return nil, err
	}
	if in.SourceBranchID != "" && in.SourceBranchID != fromBranch {
		return nil, shared.BadRequest("Cabang asal tidak sesuai gudang asal.")
	}
	if toBranch != in.RequesterBranchID {
		return nil, shared.BadRequest("Gudang tujuan harus berada di cabang peminta.")
	}
	id := shared.NewID("trq")
	if _, err := tx.Exec(ctx, `INSERT INTO transfer_request (id, requester_branch_id, source_branch_id, from_warehouse_id, to_warehouse_id, doc_date, needed_date, requester_id, status, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6::date,$7::date,$8,'draft',$9,$10)`,
		id, in.RequesterBranchID, fromBranch, in.FromWarehouseID, in.ToWarehouseID, in.DocDate, dateOrNil(in.NeededDate), actor.ID, strPtr(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan permintaan transfer.", err)
	}
	if err := saveTransferReqLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit permintaan transfer.", err)
	}
	_ = meta
	return s.GetTransferRequest(ctx, actor, id)
}

func (s *Service) UpdateTransferRequest(ctx context.Context, actor *auth.Actor, id string, version int, in TransferRequestInput, meta system.AuditMeta) (*TransferRequest, error) {
	prev, err := s.GetTransferRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:create", prev.RequesterBranchID); err != nil {
		return nil, err
	}
	if in.DocDate == "" {
		in.DocDate = prev.DocDate
	}
	if in.FromWarehouseID == "" {
		in.FromWarehouseID = prev.FromWarehouseID
	}
	if in.ToWarehouseID == "" {
		in.ToWarehouseID = prev.ToWarehouseID
	}
	if in.NeededDate == "" && prev.NeededDate != nil {
		in.NeededDate = *prev.NeededDate
	}
	if !validDate(in.DocDate) || (in.NeededDate != "" && !validDate(in.NeededDate)) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM transfer_request WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci permintaan transfer.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status != "draft" {
		return nil, shared.Conflict("Hanya permintaan transfer draft yang dapat diubah.")
	}
	fromBranch, toBranch, err := validateTransferWarehousesTx(ctx, tx, in.FromWarehouseID, in.ToWarehouseID)
	if err != nil {
		return nil, err
	}
	if toBranch != prev.RequesterBranchID {
		return nil, shared.BadRequest("Gudang tujuan harus berada di cabang peminta.")
	}
	if _, err := tx.Exec(ctx, `UPDATE transfer_request SET source_branch_id = $2, from_warehouse_id = $3, to_warehouse_id = $4,
		doc_date = $5::date, needed_date = $6::date, notes = $7, version = version + 1, updated_at = now() WHERE id = $1`,
		id, fromBranch, in.FromWarehouseID, in.ToWarehouseID, in.DocDate, dateOrNil(in.NeededDate), strPtr(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui permintaan transfer.", err)
	}
	if err := saveTransferReqLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit permintaan transfer.", err)
	}
	_ = meta
	return s.GetTransferRequest(ctx, actor, id)
}

func (s *Service) SubmitTransferRequest(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*TransferRequest, error) {
	prev, err := s.GetTransferRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:create", prev.RequesterBranchID); err != nil {
		return nil, err
	}
	if err := submitGeneric(ctx, s, actor, "transfer_request", id, version, prev.RequesterBranchID, "0.00", meta); err != nil {
		return nil, err
	}
	return s.GetTransferRequest(ctx, actor, id)
}

func (s *Service) PostTransferRequest(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (*TransferRequest, error) {
	prev, err := s.GetTransferRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:post", prev.SourceBranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM transfer_request WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci permintaan transfer.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status != "draft" && status != "approved" {
		return nil, shared.Conflict("Permintaan transfer tidak dapat diposting pada status saat ini.")
	}
	if err := requireApprovalTx(ctx, tx, "transfer_request", prev.RequesterBranchID, status, decimal.Zero); err != nil {
		return nil, err
	}
	number, err := system.NextDocNumberTx(ctx, tx, "TRANSFER_REQUEST", prev.RequesterBranchID, prev.DocDate)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE transfer_request SET number = $2, status = 'posted', posted_by = $3, posted_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, number, actor.ID); err != nil {
		return nil, shared.Internal("Gagal memposting permintaan transfer.", err)
	}
	out, err := s.loadTransferReqTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "transfer_request_post", "transfer_request", out.ID, out.RequesterBranchID, prev, out, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit permintaan transfer.", err)
	}
	return out, nil
}

func (s *Service) CancelTransferRequest(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (*TransferRequest, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	prev, err := s.GetTransferRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "inventory:cancel", prev.RequesterBranchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var v int
	if err := tx.QueryRow(ctx, `SELECT status, version FROM transfer_request WHERE id = $1 FOR UPDATE`, id).Scan(&status, &v); err != nil {
		return nil, shared.Internal("Gagal mengunci permintaan transfer.", err)
	}
	if v != version {
		return nil, shared.Conflict("Konflik versi dokumen. Muat ulang halaman.")
	}
	if status == "cancelled" {
		return nil, shared.Conflict("Permintaan transfer sudah dibatalkan.")
	}
	var linked int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM stock_transfer WHERE transfer_request_id = $1 AND status <> 'cancelled'`, id).Scan(&linked); err != nil {
		return nil, shared.Internal("Gagal memeriksa transfer terkait.", err)
	}
	if linked > 0 {
		return nil, shared.Conflict("Permintaan transfer sudah memiliki transfer stok; batalkan transfer stok terlebih dahulu.")
	}
	if _, err := tx.Exec(ctx, `UPDATE transfer_request SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now(), version = version + 1, updated_at = now() WHERE id = $1`, id, reason, actor.ID); err != nil {
		return nil, shared.Internal("Gagal membatalkan permintaan transfer.", err)
	}
	out, err := s.loadTransferReqTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := writeDocAuditTx(ctx, tx, actor, "transfer_request_cancel", "transfer_request", out.ID, out.RequesterBranchID, prev, out, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pembatalan permintaan transfer.", err)
	}
	return out, nil
}

// CreateTransferFromRequest creates a draft stock transfer for the remaining requested quantities (INV-23).
func (s *Service) CreateTransferFromRequest(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*inventory.StockTransfer, error) {
	req, err := s.GetTransferRequest(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if req.Status != "posted" {
		return nil, shared.Conflict("Hanya permintaan transfer yang sudah diposting yang dapat ditindaklanjuti.")
	}
	if req.DispatchStatus == "penuh" {
		return nil, shared.Conflict("Permintaan transfer sudah terkirim penuh.")
	}
	var lines []inventory.StockTransferLineInput
	for _, l := range req.Lines {
		var factorStr string
		_ = s.pool.QueryRow(ctx, `SELECT conversion_factor::text FROM item_uom WHERE item_id = $1 AND uom_id = $2`, l.ItemID, l.UOMID).Scan(&factorStr)
		factor := decimal.NewFromInt(1)
		if factorStr != "" {
			factor = mustDec(factorStr)
		}
		reqBase := mustDec(l.Qty).Mul(factor)
		remainingBase := reqBase.Sub(mustDec(l.SentQty))
		if !remainingBase.IsPositive() {
			continue
		}
		lines = append(lines, inventory.StockTransferLineInput{ItemID: l.ItemID, UOMID: l.UOMID, Qty: shared.FormatQty(remainingBase.Div(factor))})
	}
	if len(lines) == 0 {
		return nil, shared.Conflict("Tidak ada sisa jumlah yang perlu ditransfer.")
	}
	tr, err := s.inv.CreateStockTransfer(ctx, actor, inventory.StockTransferInput{
		SourceWarehouseID: req.FromWarehouseID, DestWarehouseID: req.ToWarehouseID,
		DocDate: shared.TodayDate(shared.DefaultTimezone), PostingDate: shared.TodayDate(shared.DefaultTimezone),
		Notes: strPtr("Dari permintaan transfer " + deref(req.Number)), Lines: lines,
	}, meta)
	if err != nil {
		return nil, err
	}
	// Link created transfer lines to the request (FIFO by remaining requested qty).
	if _, err := s.pool.Exec(ctx, `UPDATE stock_transfer SET transfer_request_id = $2 WHERE id = $1`, tr.ID, req.ID); err != nil {
		return nil, shared.Internal("Gagal menautkan transfer ke permintaan.", err)
	}
	for i, tl := range tr.Lines {
		var lineID string
		if i < len(req.Lines) {
			// match by item
			for _, rl := range req.Lines {
				if rl.ItemID == tl.ItemID {
					lineID = rl.ID
					break
				}
			}
		}
		if lineID == "" {
			continue
		}
		if _, err := s.pool.Exec(ctx, `UPDATE stock_transfer_line SET transfer_request_line_id = $2 WHERE id = $1`, tl.ID, lineID); err != nil {
			return nil, shared.Internal("Gagal menautkan baris transfer ke permintaan.", err)
		}
	}
	return s.inv.GetStockTransferByID(ctx, actor, tr.ID)
}
