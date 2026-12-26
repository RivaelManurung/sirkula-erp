package f5fulfill

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Shipment represents an outbound shipping/expedition record (SAL-18).
type Shipment struct {
	ID               string          `json:"id"`
	Number           *string         `json:"number"`
	BranchID         string          `json:"branchId"`
	BranchCode       string          `json:"branchCode,omitempty"`
	DeliveryNoteID   *string         `json:"deliveryNoteId"`
	DeliveryNoteNo   *string         `json:"deliveryNoteNumber,omitempty"`
	PickListID       *string         `json:"pickListId"`
	PickListNo       *string         `json:"pickListNumber,omitempty"`
	CourierName      *string         `json:"courierName"`
	DriverName       *string         `json:"driverName"`
	VehicleNo        *string         `json:"vehicleNo"`
	TrackingNo       *string         `json:"trackingNo"`
	Status           string          `json:"status"`
	Version          int             `json:"version"`
	DispatchedAt     *time.Time      `json:"dispatchedAt"`
	DeliveredAt      *time.Time      `json:"deliveredAt"`
	ReceiverName     *string         `json:"receiverName"`
	PODNotes         *string         `json:"podNotes"`
	Notes            *string         `json:"notes"`
	CreatedBy        string          `json:"createdBy"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
	Events           []ShipmentEvent `json:"events"`
}

// ShipmentEvent represents a tracking timeline entry for a shipment.
type ShipmentEvent struct {
	ID         string    `json:"id"`
	ShipmentID string    `json:"shipmentId"`
	EventAt    time.Time `json:"eventAt"`
	Status     string    `json:"status"`
	Location   *string   `json:"location"`
	Notes      *string   `json:"notes"`
	CreatedBy  string    `json:"createdBy"`
}

// ShipmentFilter filters ListShipments.
type ShipmentFilter struct {
	BranchID string
	Status   string
	Query    string
	Limit    int
	Offset   int
}

// ShipmentInput creates or updates a shipment.
type ShipmentInput struct {
	BranchID       string `json:"branchId"`
	DeliveryNoteID string `json:"deliveryNoteId"`
	PickListID     string `json:"pickListId"`
	CourierName    string `json:"courierName"`
	DriverName     string `json:"driverName"`
	VehicleNo      string `json:"vehicleNo"`
	TrackingNo     string `json:"trackingNo"`
	Notes          string `json:"notes"`
	Version        int    `json:"version"`
}

// DeliverShipmentInput records Proof of Delivery (POD).
type DeliverShipmentInput struct {
	ReceiverName string `json:"receiverName"`
	DeliveredAt  string `json:"deliveredAt"`
	PODNotes     string `json:"podNotes"`
}

// ShipmentEventInput adds a tracking event to a shipment.
type ShipmentEventInput struct {
	Status   string `json:"status"`
	Location string `json:"location"`
	Notes    string `json:"notes"`
	EventAt  string `json:"eventAt"`
}

// ListShipments returns shipments scoped to actor branches (SAL-18).
func (s *Service) ListShipments(ctx context.Context, actor *auth.Actor, f ShipmentFilter) ([]Shipment, int, error) {
	if err := requireBranchAccess(actor, f.BranchID); err != nil {
		return nil, 0, err
	}
	allowedBranches := actorBranchIDs(actor)
	if len(allowedBranches) == 0 {
		return []Shipment{}, 0, nil
	}
	limit, offset := normalizeLimitOffset(f.Limit, f.Offset)

	where := `sh.branch_id = ANY($1)`
	args := []any{allowedBranches}
	idx := 2
	if strings.TrimSpace(f.BranchID) != "" {
		where += ` AND sh.branch_id = $` + itoa(idx)
		args = append(args, strings.TrimSpace(f.BranchID))
		idx++
	}
	if strings.TrimSpace(f.Status) != "" {
		where += ` AND sh.status = $` + itoa(idx)
		args = append(args, strings.TrimSpace(f.Status))
		idx++
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where += fmt.Sprintf(` AND (COALESCE(sh.number, '') ILIKE $%d OR COALESCE(sh.tracking_no, '') ILIKE $%d OR COALESCE(sh.courier_name, '') ILIKE $%d OR COALESCE(sh.driver_name, '') ILIKE $%d)`, idx, idx, idx, idx)
		args = append(args, like)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM shipment sh WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung daftar pengiriman.", err)
	}

	query := fmt.Sprintf(`
		SELECT sh.id, sh.number, sh.branch_id, b.code,
		       sh.delivery_note_id, dn.doc_number, sh.pick_list_id, pl.number,
		       sh.courier_name, sh.driver_name, sh.vehicle_no, sh.tracking_no,
		       sh.status, sh.version, sh.dispatched_at, sh.delivered_at,
		       sh.receiver_name, sh.pod_notes, sh.notes, sh.created_by,
		       sh.created_at, sh.updated_at
		FROM shipment sh
		JOIN branch b ON b.id = sh.branch_id
		LEFT JOIN delivery_note dn ON dn.id = sh.delivery_note_id
		LEFT JOIN pick_list pl ON pl.id = sh.pick_list_id
		WHERE %s
		ORDER BY sh.created_at DESC, sh.id DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1)
	args = append(args, limit, offset)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal mengambil daftar pengiriman.", err)
	}
	defer rows.Close()

	items := make([]Shipment, 0)
	for rows.Next() {
		var sh Shipment
		if err := rows.Scan(
			&sh.ID, &sh.Number, &sh.BranchID, &sh.BranchCode,
			&sh.DeliveryNoteID, &sh.DeliveryNoteNo, &sh.PickListID, &sh.PickListNo,
			&sh.CourierName, &sh.DriverName, &sh.VehicleNo, &sh.TrackingNo,
			&sh.Status, &sh.Version, &sh.DispatchedAt, &sh.DeliveredAt,
			&sh.ReceiverName, &sh.PODNotes, &sh.Notes, &sh.CreatedBy,
			&sh.CreatedAt, &sh.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai baris pengiriman.", err)
		}
		sh.Events = []ShipmentEvent{}
		items = append(items, sh)
	}
	return items, total, nil
}

// GetShipment returns a single shipment with its tracking events (SAL-18).
func (s *Service) GetShipment(ctx context.Context, actor *auth.Actor, id string) (*Shipment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	return s.getShipmentTx(ctx, tx, actor, id)
}

func (s *Service) getShipmentTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id string) (*Shipment, error) {
	var sh Shipment
	err := tx.QueryRow(ctx, `
		SELECT sh.id, sh.number, sh.branch_id, b.code,
		       sh.delivery_note_id, dn.doc_number, sh.pick_list_id, pl.number,
		       sh.courier_name, sh.driver_name, sh.vehicle_no, sh.tracking_no,
		       sh.status, sh.version, sh.dispatched_at, sh.delivered_at,
		       sh.receiver_name, sh.pod_notes, sh.notes, sh.created_by,
		       sh.created_at, sh.updated_at
		FROM shipment sh
		JOIN branch b ON b.id = sh.branch_id
		LEFT JOIN delivery_note dn ON dn.id = sh.delivery_note_id
		LEFT JOIN pick_list pl ON pl.id = sh.pick_list_id
		WHERE sh.id = $1
	`, id).Scan(
		&sh.ID, &sh.Number, &sh.BranchID, &sh.BranchCode,
		&sh.DeliveryNoteID, &sh.DeliveryNoteNo, &sh.PickListID, &sh.PickListNo,
		&sh.CourierName, &sh.DriverName, &sh.VehicleNo, &sh.TrackingNo,
		&sh.Status, &sh.Version, &sh.DispatchedAt, &sh.DeliveredAt,
		&sh.ReceiverName, &sh.PODNotes, &sh.Notes, &sh.CreatedBy,
		&sh.CreatedAt, &sh.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Pengiriman tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca pengiriman.", err)
	}
	if err := requireBranchAccess(actor, sh.BranchID); err != nil {
		return nil, err
	}

	eRows, err := tx.Query(ctx, `
		SELECT id, shipment_id, event_at, status, location, notes, created_by
		FROM shipment_event
		WHERE shipment_id = $1
		ORDER BY event_at DESC, id DESC
	`, sh.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat pengiriman.", err)
	}
	defer eRows.Close()
	sh.Events = make([]ShipmentEvent, 0)
	for eRows.Next() {
		var ev ShipmentEvent
		if err := eRows.Scan(&ev.ID, &ev.ShipmentID, &ev.EventAt, &ev.Status, &ev.Location, &ev.Notes, &ev.CreatedBy); err != nil {
			return nil, shared.Internal("Gagal memindai riwayat pengiriman.", err)
		}
		sh.Events = append(sh.Events, ev)
	}
	return &sh, nil
}

// CreateShipment creates a new draft shipment (SAL-18).
func (s *Service) CreateShipment(ctx context.Context, actor *auth.Actor, in ShipmentInput, meta system.AuditMeta) (*Shipment, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if in.BranchID == "" {
		return nil, shared.BadRequest("Cabang wajib diisi.")
	}
	if err := requireBranchAccess(actor, in.BranchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	today := time.Now().UTC().Format("2006-01-02")
	id := shared.NewID("shp")
	num, err := system.NextDocNumberTx(ctx, tx, "shipment", in.BranchID, today)
	if err != nil || num == "" {
		num = fmt.Sprintf("SHP-%s-%s", strings.ReplaceAll(today, "-", ""), strings.ToUpper(id[len(id)-4:]))
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO shipment (
			id, number, branch_id, delivery_note_id, pick_list_id,
			courier_name, driver_name, vehicle_no, tracking_no,
			status, version, notes, created_by
		) VALUES (
			$1, $2, $3, $4, $5,
			$6, $7, $8, $9,
			'draft', 1, $10, $11
		)
	`, id, num, in.BranchID, emptyToNil(in.DeliveryNoteID), emptyToNil(in.PickListID),
		emptyToNil(in.CourierName), emptyToNil(in.DriverName), emptyToNil(in.VehicleNo), emptyToNil(in.TrackingNo),
		emptyToNil(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan pengiriman.", err)
	}

	created, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "create", "shipment", &id, &in.BranchID, nil, created, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi pengiriman.", err)
	}
	return created, nil
}

// UpdateShipment updates courier/tracking metadata of a non-delivered, non-cancelled shipment (SAL-18).
func (s *Service) UpdateShipment(ctx context.Context, actor *auth.Actor, id string, in ShipmentInput, meta system.AuditMeta) (*Shipment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if before.Status == "delivered" || before.Status == "cancelled" {
		return nil, shared.Conflict("Pengiriman berstatus " + before.Status + " tidak dapat diubah.")
	}
	if in.Version > 0 && in.Version != before.Version {
		return nil, shared.Conflict("Pengiriman telah diubah pengguna lain. Muat ulang data.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE shipment
		SET delivery_note_id = $2,
		    pick_list_id = $3,
		    courier_name = $4,
		    driver_name = $5,
		    vehicle_no = $6,
		    tracking_no = $7,
		    notes = $8,
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, id, emptyToNil(in.DeliveryNoteID), emptyToNil(in.PickListID),
		emptyToNil(in.CourierName), emptyToNil(in.DriverName), emptyToNil(in.VehicleNo), emptyToNil(in.TrackingNo),
		emptyToNil(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui pengiriman.", err)
	}

	after, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "update", "shipment", &id, &before.BranchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan pengiriman.", err)
	}
	return after, nil
}

// DispatchShipment transitions a shipment from draft -> dispatched and logs a tracking event (SAL-18).
func (s *Service) DispatchShipment(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*Shipment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if before.Status != "draft" {
		return nil, shared.Conflict("Hanya pengiriman berstatus draft yang dapat diberangkatkan.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE shipment
		SET status = 'dispatched',
		    dispatched_at = now(),
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, id); err != nil {
		return nil, shared.Internal("Gagal memberangkatkan pengiriman.", err)
	}

	evID := shared.NewID("shpe")
	if _, err := tx.Exec(ctx, `
		INSERT INTO shipment_event (id, shipment_id, event_at, status, notes, created_by)
		VALUES ($1, $2, now(), 'dispatched', 'Pengiriman diberangkatkan', $3)
	`, evID, id, actor.ID); err != nil {
		return nil, shared.Internal("Gagal mencatat event pemberangkatan.", err)
	}

	after, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "dispatch", "shipment", &id, &before.BranchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi pemberangkatan.", err)
	}
	return after, nil
}

// DeliverShipment transitions a shipment to delivered and records POD fields (SAL-18).
func (s *Service) DeliverShipment(ctx context.Context, actor *auth.Actor, id string, in DeliverShipmentInput, meta system.AuditMeta) (*Shipment, error) {
	receiver := strings.TrimSpace(in.ReceiverName)
	if receiver == "" {
		return nil, shared.BadRequest("Nama penerima (receiverName) wajib diisi.")
	}

	deliveredAt := time.Now().UTC()
	if raw := strings.TrimSpace(in.DeliveredAt); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			deliveredAt = t
		} else if t, err := time.Parse("2006-01-02", raw); err == nil {
			deliveredAt = t
		} else {
			return nil, shared.BadRequest("Format deliveredAt tidak valid (gunakan RFC3339 atau YYYY-MM-DD).")
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if before.Status != "dispatched" && before.Status != "in_transit" {
		return nil, shared.Conflict("Pengiriman hanya dapat diselesaikan dari status dispatched atau in_transit.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE shipment
		SET status = 'delivered',
		    delivered_at = $2,
		    receiver_name = $3,
		    pod_notes = $4,
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, id, deliveredAt, receiver, emptyToNil(in.PODNotes)); err != nil {
		return nil, shared.Internal("Gagal mencatat bukti terima pengiriman.", err)
	}

	evID := shared.NewID("shpe")
	note := "Diterima oleh " + receiver
	if strings.TrimSpace(in.PODNotes) != "" {
		note += " — " + strings.TrimSpace(in.PODNotes)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO shipment_event (id, shipment_id, event_at, status, notes, created_by)
		VALUES ($1, $2, $3, 'delivered', $4, $5)
	`, evID, id, deliveredAt, note, actor.ID); err != nil {
		return nil, shared.Internal("Gagal mencatat event penerimaan.", err)
	}

	after, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "deliver", "shipment", &id, &before.BranchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi penerimaan.", err)
	}
	return after, nil
}

// AddShipmentEvent appends a tracking event to a shipment (SAL-18).
func (s *Service) AddShipmentEvent(ctx context.Context, actor *auth.Actor, id string, in ShipmentEventInput, meta system.AuditMeta) (*Shipment, error) {
	status := strings.TrimSpace(in.Status)
	if status == "" {
		return nil, shared.BadRequest("Status event wajib diisi.")
	}
	eventAt := time.Now().UTC()
	if raw := strings.TrimSpace(in.EventAt); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			eventAt = t
		} else if t, err := time.Parse("2006-01-02", raw); err == nil {
			eventAt = t
		} else {
			return nil, shared.BadRequest("Format eventAt tidak valid.")
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	sh, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if sh.Status == "cancelled" {
		return nil, shared.Conflict("Tidak dapat menambahkan event pada pengiriman yang dibatalkan.")
	}

	evID := shared.NewID("shpe")
	if _, err := tx.Exec(ctx, `
		INSERT INTO shipment_event (id, shipment_id, event_at, status, location, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, evID, id, eventAt, status, emptyToNil(in.Location), emptyToNil(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal mencatat event pengiriman.", err)
	}

	// If event marks in_transit while dispatched, advance status.
	if status == "in_transit" && sh.Status == "dispatched" {
		if _, err := tx.Exec(ctx, `
			UPDATE shipment SET status = 'in_transit', version = version + 1, updated_at = now() WHERE id = $1
		`, id); err != nil {
			return nil, shared.Internal("Gagal memperbarui status pengiriman.", err)
		}
	}

	after, err := s.getShipmentTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "add_event", "shipment", &id, &sh.BranchID, nil, in, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan event pengiriman.", err)
	}
	return after, nil
}
