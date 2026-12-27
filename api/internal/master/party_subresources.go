package master

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

func (s *Service) ensurePartyExistsTx(ctx context.Context, tx pgx.Tx, partyID string) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM party WHERE id = $1)`, partyID).Scan(&exists); err != nil {
		return shared.Internal("Gagal memeriksa kontak.", err)
	}
	if !exists {
		return shared.NotFound("Kontak tidak ditemukan.")
	}
	return nil
}

// --- A-13: Party Addresses CRUD ---

func (s *Service) ListPartyAddresses(ctx context.Context, actor *auth.Actor, partyID string) ([]PartyAddress, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:view", "sales_orders:view", "purchase_orders:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, party_id, label, address_type, address, city, postal_code, is_default, created_at
		FROM party_address WHERE party_id = $1 ORDER BY is_default DESC, created_at ASC
	`, partyID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alamat kontak.", err)
	}
	defer rows.Close()
	out := []PartyAddress{}
	for rows.Next() {
		var a PartyAddress
		if err := rows.Scan(&a.ID, &a.PartyID, &a.Label, &a.AddressType, &a.Address, &a.City, &a.PostalCode, &a.IsDefault, &a.CreatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai alamat kontak.", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Service) CreatePartyAddress(ctx context.Context, actor *auth.Actor, partyID string, in PartyAddressInput, meta system.AuditMeta) (*PartyAddress, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:create", "contacts:update"}, ""); err != nil {
		return nil, err
	}
	label := strings.TrimSpace(in.Label)
	addrType := strings.TrimSpace(in.AddressType)
	addr := strings.TrimSpace(in.Address)
	if label == "" || addr == "" {
		return nil, shared.BadRequest("Label dan alamat wajib diisi.")
	}
	if addrType == "" {
		addrType = "billing"
	}
	if addrType != "billing" && addrType != "shipping" && addrType != "other" {
		return nil, shared.BadRequest("Tipe alamat harus 'billing', 'shipping', atau 'other'.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.ensurePartyExistsTx(ctx, tx, partyID); err != nil {
		return nil, err
	}
	if in.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE party_address SET is_default = false WHERE party_id = $1 AND address_type = $2`, partyID, addrType); err != nil {
			return nil, shared.Internal("Gagal mereset alamat default.", err)
		}
	}
	id := shared.NewID("pa")
	var out PartyAddress
	err = tx.QueryRow(ctx, `
		INSERT INTO party_address (id, party_id, label, address_type, address, city, postal_code, is_default)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, party_id, label, address_type, address, city, postal_code, is_default, created_at
	`, id, partyID, label, addrType, addr, in.City, in.PostalCode, in.IsDefault).Scan(
		&out.ID, &out.PartyID, &out.Label, &out.AddressType, &out.Address, &out.City, &out.PostalCode, &out.IsDefault, &out.CreatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan alamat kontak.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "party_address_create", "party_address", &id, nil, nil, out, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return &out, nil
}

func (s *Service) UpdatePartyAddress(ctx context.Context, actor *auth.Actor, partyID, addressID string, in PartyAddressInput, meta system.AuditMeta) (*PartyAddress, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:create", "contacts:update"}, ""); err != nil {
		return nil, err
	}
	label := strings.TrimSpace(in.Label)
	addrType := strings.TrimSpace(in.AddressType)
	addr := strings.TrimSpace(in.Address)
	if label == "" || addr == "" {
		return nil, shared.BadRequest("Label dan alamat wajib diisi.")
	}
	if addrType == "" {
		addrType = "billing"
	}
	if addrType != "billing" && addrType != "shipping" && addrType != "other" {
		return nil, shared.BadRequest("Tipe alamat harus 'billing', 'shipping', atau 'other'.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before PartyAddress
	err = tx.QueryRow(ctx, `
		SELECT id, party_id, label, address_type, address, city, postal_code, is_default, created_at
		FROM party_address WHERE id = $1 AND party_id = $2 FOR UPDATE
	`, addressID, partyID).Scan(&before.ID, &before.PartyID, &before.Label, &before.AddressType, &before.Address, &before.City, &before.PostalCode, &before.IsDefault, &before.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Alamat kontak tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca alamat kontak.", err)
	}
	if in.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE party_address SET is_default = false WHERE party_id = $1 AND address_type = $2 AND id <> $3`, partyID, addrType, addressID); err != nil {
			return nil, shared.Internal("Gagal mereset alamat default.", err)
		}
	}
	var out PartyAddress
	err = tx.QueryRow(ctx, `
		UPDATE party_address
		SET label = $3, address_type = $4, address = $5, city = $6, postal_code = $7, is_default = $8
		WHERE id = $1 AND party_id = $2
		RETURNING id, party_id, label, address_type, address, city, postal_code, is_default, created_at
	`, addressID, partyID, label, addrType, addr, in.City, in.PostalCode, in.IsDefault).Scan(
		&out.ID, &out.PartyID, &out.Label, &out.AddressType, &out.Address, &out.City, &out.PostalCode, &out.IsDefault, &out.CreatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui alamat kontak.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "party_address_update", "party_address", &addressID, nil, before, out, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return &out, nil
}

func (s *Service) DeletePartyAddress(ctx context.Context, actor *auth.Actor, partyID, addressID string, meta system.AuditMeta) error {
	if err := auth.AuthorizeAny(actor, []string{"contacts:create", "contacts:update"}, ""); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `DELETE FROM party_address WHERE id = $1 AND party_id = $2`, addressID, partyID)
	if err != nil {
		return shared.Internal("Gagal menghapus alamat kontak.", err)
	}
	if tag.RowsAffected() == 0 {
		return shared.NotFound("Alamat kontak tidak ditemukan.")
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "party_address_delete", "party_address", &addressID, nil, map[string]any{"partyId": partyID}, nil, "", meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return tx.Commit(ctx)
}

// --- A-13: Party Contacts CRUD ---

func (s *Service) ListPartyContacts(ctx context.Context, actor *auth.Actor, partyID string) ([]PartyContact, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:view", "sales_orders:view", "purchase_orders:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, party_id, name, role_title, phone, email, is_primary, created_at
		FROM party_contact WHERE party_id = $1 ORDER BY is_primary DESC, created_at ASC
	`, partyID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca narahubung kontak.", err)
	}
	defer rows.Close()
	out := []PartyContact{}
	for rows.Next() {
		var c PartyContact
		if err := rows.Scan(&c.ID, &c.PartyID, &c.Name, &c.RoleTitle, &c.Phone, &c.Email, &c.IsPrimary, &c.CreatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai narahubung kontak.", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) CreatePartyContact(ctx context.Context, actor *auth.Actor, partyID string, in PartyContactInput, meta system.AuditMeta) (*PartyContact, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:create", "contacts:update"}, ""); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, shared.BadRequest("Nama narahubung wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.ensurePartyExistsTx(ctx, tx, partyID); err != nil {
		return nil, err
	}
	if in.IsPrimary {
		if _, err := tx.Exec(ctx, `UPDATE party_contact SET is_primary = false WHERE party_id = $1`, partyID); err != nil {
			return nil, shared.Internal("Gagal mereset narahubung utama.", err)
		}
	}
	id := shared.NewID("pc")
	var out PartyContact
	err = tx.QueryRow(ctx, `
		INSERT INTO party_contact (id, party_id, name, role_title, phone, email, is_primary)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, party_id, name, role_title, phone, email, is_primary, created_at
	`, id, partyID, name, in.RoleTitle, in.Phone, in.Email, in.IsPrimary).Scan(
		&out.ID, &out.PartyID, &out.Name, &out.RoleTitle, &out.Phone, &out.Email, &out.IsPrimary, &out.CreatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan narahubung.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "party_contact_create", "party_contact", &id, nil, nil, out, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return &out, nil
}

func (s *Service) UpdatePartyContact(ctx context.Context, actor *auth.Actor, partyID, contactID string, in PartyContactInput, meta system.AuditMeta) (*PartyContact, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:create", "contacts:update"}, ""); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, shared.BadRequest("Nama narahubung wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before PartyContact
	err = tx.QueryRow(ctx, `
		SELECT id, party_id, name, role_title, phone, email, is_primary, created_at
		FROM party_contact WHERE id = $1 AND party_id = $2 FOR UPDATE
	`, contactID, partyID).Scan(&before.ID, &before.PartyID, &before.Name, &before.RoleTitle, &before.Phone, &before.Email, &before.IsPrimary, &before.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Narahubung tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca narahubung.", err)
	}
	if in.IsPrimary {
		if _, err := tx.Exec(ctx, `UPDATE party_contact SET is_primary = false WHERE party_id = $1 AND id <> $2`, partyID, contactID); err != nil {
			return nil, shared.Internal("Gagal mereset narahubung utama.", err)
		}
	}
	var out PartyContact
	err = tx.QueryRow(ctx, `
		UPDATE party_contact
		SET name = $3, role_title = $4, phone = $5, email = $6, is_primary = $7
		WHERE id = $1 AND party_id = $2
		RETURNING id, party_id, name, role_title, phone, email, is_primary, created_at
	`, contactID, partyID, name, in.RoleTitle, in.Phone, in.Email, in.IsPrimary).Scan(
		&out.ID, &out.PartyID, &out.Name, &out.RoleTitle, &out.Phone, &out.Email, &out.IsPrimary, &out.CreatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui narahubung.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "party_contact_update", "party_contact", &contactID, nil, before, out, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return &out, nil
}

func (s *Service) DeletePartyContact(ctx context.Context, actor *auth.Actor, partyID, contactID string, meta system.AuditMeta) error {
	if err := auth.AuthorizeAny(actor, []string{"contacts:create", "contacts:update"}, ""); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `DELETE FROM party_contact WHERE id = $1 AND party_id = $2`, contactID, partyID)
	if err != nil {
		return shared.Internal("Gagal menghapus narahubung.", err)
	}
	if tag.RowsAffected() == 0 {
		return shared.NotFound("Narahubung tidak ditemukan.")
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "party_contact_delete", "party_contact", &contactID, nil, map[string]any{"partyId": partyID}, nil, "", meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return tx.Commit(ctx)
}
