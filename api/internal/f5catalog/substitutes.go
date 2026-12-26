package f5catalog

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// ItemSubstitute represents a direct or reverse bidirectional substitute relationship (MD-18).
type ItemSubstitute struct {
	ID                 string    `json:"id"`
	ItemID             string    `json:"itemId"`
	SubstituteItemID   string    `json:"substituteItemId"`
	SubstituteSKU      string    `json:"substituteSku"`
	SubstituteItemName string    `json:"substituteItemName"`
	IsBidirectional    bool      `json:"isBidirectional"`
	Priority           int       `json:"priority"`
	Notes              *string   `json:"notes"`
	Direction          string    `json:"direction"` // "outgoing" or "reverse"
	CreatedBy          string    `json:"createdBy"`
	CreatedAt          time.Time `json:"createdAt"`
}

// AddSubstituteInput holds fields for adding a substitute item link (MD-18).
type AddSubstituteInput struct {
	SubstituteItemID string `json:"substituteItemId"`
	IsBidirectional  bool   `json:"isBidirectional"`
	Priority         int    `json:"priority"`
	Notes            string `json:"notes"`
}

// ListSubstitutes returns substitute items for itemID, including reverse rows where is_bidirectional = true (MD-18).
func (s *Service) ListSubstitutes(ctx context.Context, actor *auth.Actor, itemID string) ([]ItemSubstitute, error) {
	if err := auth.Authorize(actor, "items:view", ""); err != nil {
		return nil, err
	}
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return nil, shared.BadRequest("ID barang wajib diisi.")
	}

	rows, err := s.pool.Query(ctx, `
		SELECT s.id, s.item_id, s.substitute_item_id, i.sku, i.name,
		       s.is_bidirectional, s.priority, s.notes, 'outgoing' AS direction,
		       s.created_by, s.created_at
		FROM item_substitute s
		JOIN item i ON i.id = s.substitute_item_id
		WHERE s.item_id = $1

		UNION ALL

		SELECT s.id, s.substitute_item_id AS item_id, s.item_id AS substitute_item_id, i.sku, i.name,
		       s.is_bidirectional, s.priority, s.notes, 'reverse' AS direction,
		       s.created_by, s.created_at
		FROM item_substitute s
		JOIN item i ON i.id = s.item_id
		WHERE s.substitute_item_id = $1 AND s.is_bidirectional = true

		ORDER BY priority ASC, substitute_item_id ASC
	`, itemID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar barang pengganti.", err)
	}
	defer rows.Close()

	out := []ItemSubstitute{}
	for rows.Next() {
		var sub ItemSubstitute
		if err := rows.Scan(
			&sub.ID, &sub.ItemID, &sub.SubstituteItemID, &sub.SubstituteSKU, &sub.SubstituteItemName,
			&sub.IsBidirectional, &sub.Priority, &sub.Notes, &sub.Direction,
			&sub.CreatedBy, &sub.CreatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai barang pengganti.", err)
		}
		out = append(out, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca barang pengganti.", err)
	}
	return out, nil
}

// AddSubstitute adds a substitute item mapping (MD-18).
func (s *Service) AddSubstitute(ctx context.Context, actor *auth.Actor, itemID string, in AddSubstituteInput, meta system.AuditMeta) (*ItemSubstitute, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	itemID = strings.TrimSpace(itemID)
	in.SubstituteItemID = strings.TrimSpace(in.SubstituteItemID)
	if itemID == "" || in.SubstituteItemID == "" {
		return nil, shared.BadRequest("Barang utama dan barang pengganti wajib diisi.")
	}
	if itemID == in.SubstituteItemID {
		return nil, shared.BadRequest("Barang tidak dapat menjadi pengganti dirinya sendiri.")
	}
	priority := in.Priority
	if priority <= 0 {
		priority = 1
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("sub")
	if _, err := tx.Exec(ctx, `
		INSERT INTO item_substitute (id, item_id, substitute_item_id, is_bidirectional, priority, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, id, itemID, in.SubstituteItemID, in.IsBidirectional, priority, emptyToNil(in.Notes), actor.ID); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Relasi barang pengganti sudah ada.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.NotFound("Barang utama atau pengganti tidak ditemukan.")
		}
		if isCheckViolation(err) {
			return nil, shared.BadRequest("Barang tidak dapat menjadi pengganti dirinya sendiri.")
		}
		return nil, shared.Internal("Gagal menambahkan barang pengganti.", err)
	}

	var sub ItemSubstitute
	err = tx.QueryRow(ctx, `
		SELECT s.id, s.item_id, s.substitute_item_id, i.sku, i.name,
		       s.is_bidirectional, s.priority, s.notes, 'outgoing',
		       s.created_by, s.created_at
		FROM item_substitute s
		JOIN item i ON i.id = s.substitute_item_id
		WHERE s.id = $1
	`, id).Scan(
		&sub.ID, &sub.ItemID, &sub.SubstituteItemID, &sub.SubstituteSKU, &sub.SubstituteItemName,
		&sub.IsBidirectional, &sub.Priority, &sub.Notes, &sub.Direction,
		&sub.CreatedBy, &sub.CreatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal membaca barang pengganti.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_substitute_add", "item_substitute", &sub.ID, nil, nil, sub, "Tambah barang pengganti", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan barang pengganti.", err)
	}
	return &sub, nil
}

// DeleteSubstitute removes a substitute item mapping (MD-18).
func (s *Service) DeleteSubstitute(ctx context.Context, actor *auth.Actor, itemID, subID string, meta system.AuditMeta) error {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return err
	}
	itemID = strings.TrimSpace(itemID)
	subID = strings.TrimSpace(subID)
	if itemID == "" || subID == "" {
		return shared.BadRequest("ID barang dan ID pengganti wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevItemID, prevSubID string
	var prevBidi bool
	err = tx.QueryRow(ctx, `
		SELECT item_id, substitute_item_id, is_bidirectional
		FROM item_substitute
		WHERE id = $1 AND (item_id = $2 OR (substitute_item_id = $2 AND is_bidirectional = true))
		FOR UPDATE
	`, subID, itemID).Scan(&prevItemID, &prevSubID, &prevBidi)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Relasi barang pengganti tidak ditemukan.")
		}
		return shared.Internal("Gagal membaca barang pengganti.", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM item_substitute WHERE id = $1`, subID); err != nil {
		return shared.Internal("Gagal menghapus barang pengganti.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "item_substitute_delete", "item_substitute", &subID, nil, map[string]any{
		"itemId":           prevItemID,
		"substituteItemId": prevSubID,
		"isBidirectional":  prevBidi,
	}, nil, "Hapus barang pengganti", meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menghapus barang pengganti.", err)
	}
	return nil
}
