package f5catalog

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

// PartnerItemCode maps an internal item to a customer or supplier SKU (MD-19).
type PartnerItemCode struct {
	ID          string    `json:"id"`
	PartyID     string    `json:"partyId"`
	PartyName   string    `json:"partyName"`
	ItemID      string    `json:"itemId"`
	ItemSKU     string    `json:"itemSku"`
	ItemName    string    `json:"itemName"`
	Kind        string    `json:"kind"` // customer | supplier
	PartnerSKU  string    `json:"partnerSku"`
	PartnerName *string   `json:"partnerName"`
	Notes       *string   `json:"notes"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// PartnerItemCodeFilter filters ListPartnerItemCodes.
type PartnerItemCodeFilter struct {
	PartyID string
	ItemID  string
	Kind    string
	Query   string
}

// CreatePartnerItemCodeInput holds fields for creating a partner item code (MD-19).
type CreatePartnerItemCodeInput struct {
	PartyID     string `json:"partyId"`
	ItemID      string `json:"itemId"`
	Kind        string `json:"kind"`
	PartnerSKU  string `json:"partnerSku"`
	PartnerName string `json:"partnerName"`
	Notes       string `json:"notes"`
}

// UpdatePartnerItemCodeInput holds fields for updating a partner item code (MD-19).
type UpdatePartnerItemCodeInput struct {
	PartnerSKU  string `json:"partnerSku"`
	PartnerName string `json:"partnerName"`
	Notes       string `json:"notes"`
}

// ListPartnerItemCodes lists partner-specific SKU mappings (MD-19).
func (s *Service) ListPartnerItemCodes(ctx context.Context, actor *auth.Actor, f PartnerItemCodeFilter) ([]PartnerItemCode, error) {
	if err := auth.AuthorizeAny(actor, []string{"items:view", "contacts:view"}, ""); err != nil {
		return nil, err
	}
	conds := []string{}
	args := []any{}
	idx := 1
	if v := strings.TrimSpace(f.PartyID); v != "" {
		conds = append(conds, fmt.Sprintf("pic.party_id = $%d", idx))
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.ItemID); v != "" {
		conds = append(conds, fmt.Sprintf("pic.item_id = $%d", idx))
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.Kind); v != "" {
		conds = append(conds, fmt.Sprintf("pic.kind = $%d", idx))
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.Query); v != "" {
		conds = append(conds, fmt.Sprintf("(pic.partner_sku ILIKE $%d OR COALESCE(pic.partner_name, '') ILIKE $%d OR i.sku ILIKE $%d OR i.name ILIKE $%d)", idx, idx, idx, idx))
		args = append(args, "%"+v+"%")
		idx++
	}

	sql := `
		SELECT pic.id, pic.party_id, p.name, pic.item_id, i.sku, i.name,
		       pic.kind, pic.partner_sku, pic.partner_name, pic.notes,
		       pic.created_by, pic.created_at, pic.updated_at
		FROM partner_item_code pic
		JOIN party p ON p.id = pic.party_id
		JOIN item i ON i.id = pic.item_id
	`
	if len(conds) > 0 {
		sql += " WHERE " + strings.Join(conds, " AND ")
	}
	sql += " ORDER BY p.name ASC, i.sku ASC"

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca kode barang pihak lain.", err)
	}
	defer rows.Close()

	out := []PartnerItemCode{}
	for rows.Next() {
		var r PartnerItemCode
		if err := rows.Scan(
			&r.ID, &r.PartyID, &r.PartyName, &r.ItemID, &r.ItemSKU, &r.ItemName,
			&r.Kind, &r.PartnerSKU, &r.PartnerName, &r.Notes,
			&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai kode barang pihak lain.", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca kode barang pihak lain.", err)
	}
	return out, nil
}

// CreatePartnerItemCode creates a new partner item SKU mapping (MD-19).
func (s *Service) CreatePartnerItemCode(ctx context.Context, actor *auth.Actor, in CreatePartnerItemCodeInput, meta system.AuditMeta) (*PartnerItemCode, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	in.PartyID = strings.TrimSpace(in.PartyID)
	in.ItemID = strings.TrimSpace(in.ItemID)
	in.Kind = strings.TrimSpace(in.Kind)
	in.PartnerSKU = strings.TrimSpace(in.PartnerSKU)
	if in.Kind == "" {
		in.Kind = "customer"
	}
	if in.Kind != "customer" && in.Kind != "supplier" {
		return nil, shared.BadRequest("Jenis kode barang harus 'customer' atau 'supplier'.")
	}
	if in.PartyID == "" || in.ItemID == "" || in.PartnerSKU == "" {
		return nil, shared.BadRequest("Pihak, barang, dan SKU pihak lain wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("pic")
	if _, err := tx.Exec(ctx, `
		INSERT INTO partner_item_code (id, party_id, item_id, kind, partner_sku, partner_name, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, id, in.PartyID, in.ItemID, in.Kind, in.PartnerSKU, emptyToNil(in.PartnerName), emptyToNil(in.Notes), actor.ID); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode barang untuk pihak, barang, dan jenis tersebut sudah ada.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.NotFound("Pihak atau barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal menyimpan kode barang pihak lain.", err)
	}

	var r PartnerItemCode
	err = tx.QueryRow(ctx, `
		SELECT pic.id, pic.party_id, p.name, pic.item_id, i.sku, i.name,
		       pic.kind, pic.partner_sku, pic.partner_name, pic.notes,
		       pic.created_by, pic.created_at, pic.updated_at
		FROM partner_item_code pic
		JOIN party p ON p.id = pic.party_id
		JOIN item i ON i.id = pic.item_id
		WHERE pic.id = $1
	`, id).Scan(
		&r.ID, &r.PartyID, &r.PartyName, &r.ItemID, &r.ItemSKU, &r.ItemName,
		&r.Kind, &r.PartnerSKU, &r.PartnerName, &r.Notes,
		&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal membaca kode barang yang baru dibuat.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "partner_item_code_create", "partner_item_code", &r.ID, nil, nil, r, "Tambah kode barang pihak lain", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan kode barang pihak lain.", err)
	}
	return &r, nil
}

// UpdatePartnerItemCode updates an existing partner item SKU mapping (MD-19).
func (s *Service) UpdatePartnerItemCode(ctx context.Context, actor *auth.Actor, id string, in UpdatePartnerItemCodeInput, meta system.AuditMeta) (*PartnerItemCode, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID kode barang wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev PartnerItemCode
	err = tx.QueryRow(ctx, `
		SELECT pic.id, pic.party_id, p.name, pic.item_id, i.sku, i.name,
		       pic.kind, pic.partner_sku, pic.partner_name, pic.notes,
		       pic.created_by, pic.created_at, pic.updated_at
		FROM partner_item_code pic
		JOIN party p ON p.id = pic.party_id
		JOIN item i ON i.id = pic.item_id
		WHERE pic.id = $1
		FOR UPDATE OF pic
	`, id).Scan(
		&prev.ID, &prev.PartyID, &prev.PartyName, &prev.ItemID, &prev.ItemSKU, &prev.ItemName,
		&prev.Kind, &prev.PartnerSKU, &prev.PartnerName, &prev.Notes,
		&prev.CreatedBy, &prev.CreatedAt, &prev.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kode barang pihak lain tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca kode barang pihak lain.", err)
	}

	partnerSKU := strings.TrimSpace(in.PartnerSKU)
	if partnerSKU == "" {
		partnerSKU = prev.PartnerSKU
	}
	partnerName := emptyToNil(in.PartnerName)
	if in.PartnerName == "" {
		partnerName = prev.PartnerName
	}
	notes := emptyToNil(in.Notes)
	if in.Notes == "" {
		notes = prev.Notes
	}

	if _, err := tx.Exec(ctx, `
		UPDATE partner_item_code
		SET partner_sku = $2, partner_name = $3, notes = $4, updated_at = now()
		WHERE id = $1
	`, id, partnerSKU, partnerName, notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui kode barang pihak lain.", err)
	}

	after := prev
	after.PartnerSKU = partnerSKU
	after.PartnerName = partnerName
	after.Notes = notes

	if err := system.WriteAuditTx(ctx, tx, actor, "partner_item_code_update", "partner_item_code", &id, nil, prev, after, "Ubah kode barang pihak lain", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan kode barang pihak lain.", err)
	}
	return &after, nil
}

// DeletePartnerItemCode deletes a partner item SKU mapping (MD-19).
func (s *Service) DeletePartnerItemCode(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) error {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return shared.BadRequest("ID kode barang wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var partyID, itemID, partnerSKU string
	err = tx.QueryRow(ctx, `
		SELECT party_id, item_id, partner_sku FROM partner_item_code WHERE id = $1 FOR UPDATE
	`, id).Scan(&partyID, &itemID, &partnerSKU)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Kode barang pihak lain tidak ditemukan.")
		}
		return shared.Internal("Gagal membaca kode barang pihak lain.", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM partner_item_code WHERE id = $1`, id); err != nil {
		return shared.Internal("Gagal menghapus kode barang pihak lain.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "partner_item_code_delete", "partner_item_code", &id, nil, map[string]any{
		"partyId":    partyID,
		"itemId":     itemID,
		"partnerSku": partnerSKU,
	}, nil, "Hapus kode barang pihak lain", meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menghapus kode barang pihak lain.", err)
	}
	return nil
}
