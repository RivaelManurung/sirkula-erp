package db

import (
	"context"
	"fmt"
)

// SeedF5 inserts idempotent Phase F5 baseline data: default account mappings
// for POS (cash variance, MDR expense, sales revenue, COGS, inventory),
// default email_setting row, and unverified POS config notes.
func SeedCommerce(ctx context.Context, connStr string) error {
	pool, err := OpenPool(ctx, connStr)
	if err != nil {
		return err
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Default disabled email_setting (ADM-15).
	if _, err := tx.Exec(ctx, `
		INSERT INTO email_setting (id, enabled, host, port, username, password_encrypted, from_email, from_name, use_tls, updated_by)
		VALUES ('default', false, '', 587, '', '', '', 'Sirkula ERP', true, 'seed')
		ON CONFLICT (id) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed email_setting: %w", err)
	}

	// Default F5 config (POS MDR default marked unverified).
	configs := []struct {
		id         string
		category   string
		key        string
		label      string
		valueJSON  string
		legalBasis string
		verified   bool
		note       string
	}{
		{
			id:         "cfg-pos-defaults",
			category:   "pos",
			key:        "pos.defaults",
			label:      "Pengaturan default kasir/POS",
			valueJSON:  `{"maxDiscountPercent":"20.00","qrisMdrPercent":"0.70","edcMdrPercent":"1.50","receiptWidth":"80mm"}`,
			legalBasis: "Konfigurasi operasional internal",
			verified:   false,
			note:       "Tarif MDR QRIS/EDC dan batas diskon kasir adalah nilai awal; belum diverifikasi dengan perjanjian bank/merchant.",
		},
	}
	for _, c := range configs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO app_config (id, category, key, label, value, effective_from, legal_basis, verified, note)
			VALUES ($1, $2, $3, $4, $5::jsonb, DATE '2025-01-01', $6, $7, $8)
			ON CONFLICT (category, key, effective_from) DO NOTHING
		`, c.id, c.category, c.key, c.label, c.valueJSON, c.legalBasis, c.verified, c.note); err != nil {
			return fmt.Errorf("seed app_config %s: %w", c.key, err)
		}
	}

	// Ensure F5 account mappings if the target accounts exist.
	type mappingSeed struct {
		scopeType  string
		scopeKey   string
		mappingKey string
		codes      []string
	}
	mappings := []mappingSeed{
		{"transaction", "pos", "cash_variance", []string{"6900", "6100", "6000"}},
		{"transaction", "pos", "mdr_expense", []string{"6800", "6900", "6100", "6000"}},
		{"transaction", "pos", "sales_revenue", []string{"4100", "4000"}},
		{"transaction", "pos", "cogs", []string{"5100", "5000"}},
		{"transaction", "pos", "inventory", []string{"1310", "1300"}},
		{"transaction", "pos", "tax_payable", []string{"2150", "2110", "2100"}},
		{"transaction", "pos", "cash_over_short_offset", []string{"1110", "1100"}},
	}
	for _, m := range mappings {
		var accID string
		for _, code := range m.codes {
			err := tx.QueryRow(ctx, `
				SELECT id FROM account WHERE code = $1 AND is_group = false AND active = true LIMIT 1
			`, code).Scan(&accID)
			if err == nil && accID != "" {
				break
			}
		}
		if accID == "" {
			continue
		}
		mapID := "map-" + m.scopeKey + "-" + m.mappingKey
		if _, err := tx.Exec(ctx, `
			INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id, updated_by)
			VALUES ($1, $2, $3, $4, $5, 'seed')
			ON CONFLICT (scope_type, scope_key, mapping_key) DO NOTHING
		`, mapID, m.scopeType, m.scopeKey, m.mappingKey, accID); err != nil {
			return fmt.Errorf("seed account_mapping %s.%s: %w", m.scopeKey, m.mappingKey, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}
