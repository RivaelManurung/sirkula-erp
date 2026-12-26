package db

import (
	"context"
	"fmt"
)

// SeedF6 inserts idempotent Phase F6 baseline data: currencies, unverified
// fiscal depreciation groups (PMK 72/2023), unverified UMKM PPh Final config
// (TAX-11), unverified PPh 22 marketplace config (TAX-12), and account mappings.
func SeedF6(ctx context.Context, connStr string) error {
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

	// Baseline currencies (FIN-17).
	currencies := []struct {
		code   string
		name   string
		symbol string
	}{
		{"IDR", "Rupiah Indonesia", "Rp"},
		{"USD", "Dolar Amerika Serikat", "$"},
		{"SGD", "Dolar Singapura", "S$"},
		{"EUR", "Euro", "€"},
		{"JPY", "Yen Jepang", "¥"},
	}
	for _, c := range currencies {
		if _, err := tx.Exec(ctx, `
			INSERT INTO currency (code, name, symbol, decimal_places, active)
			VALUES ($1, $2, $3, 2, true)
			ON CONFLICT (code) DO NOTHING
		`, c.code, c.name, c.symbol); err != nil {
			return fmt.Errorf("seed currency %s: %w", c.code, err)
		}
	}

	// Unverified effective-dated configs (Lampiran A).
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
			id:         "cfg-fiscal-depreciation",
			category:   "assets",
			key:        "fiscal.depreciation.groups",
			label:      "Kelompok penyusutan fiskal (PMK 72/2023)",
			valueJSON:  `{"kelompok_1":{"years":4,"slRate":"25.00","dbRate":"50.00"},"kelompok_2":{"years":8,"slRate":"12.50","dbRate":"25.00"},"kelompok_3":{"years":16,"slRate":"6.25","dbRate":"12.50"},"kelompok_4":{"years":20,"slRate":"5.00","dbRate":"10.00"},"bangunan_permanen":{"years":20,"slRate":"5.00","dbRate":"0.00"},"bangunan_non_permanen":{"years":10,"slRate":"10.00","dbRate":"0.00"},"non_depreciable":{"years":0,"slRate":"0.00","dbRate":"0.00"}}`,
			legalBasis: "PMK 72/2023",
			verified:   false,
			note:       "Belum diverifikasi ulang terhadap teks pasal lengkap dan aturan perubahan 2026/2027 (Lampiran A).",
		},
		{
			id:         "cfg-tax-umkm",
			category:   "tax",
			key:        "tax.pph_final_umkm",
			label:      "PPh Final UMKM (0,5% s.d. omzet Rp4,8 M)",
			valueJSON:  `{"ratePercent":"0.50","thresholdAmount":"4800000000.00","eligibleSubjects":["orang_pribadi","perseroan_perorangan","koperasi"]}`,
			legalBasis: "PP 55/2022 / PP 20/2026",
			verified:   false,
			note:       "Belum diverifikasi konsultan pajak untuk kelayakan subjek dan transisi tahun berjalan (Lampiran A V-10).",
		},
		{
			id:         "cfg-tax-pph22-mp",
			category:   "tax",
			key:        "tax.pph22_marketplace",
			label:      "PPh 22 Marketplace (0,5% omzet di luar PPN)",
			valueJSON:  `{"ratePercent":"0.50","effectiveDate":"2026-10-01","exemptThresholdOp":"500000000.00"}`,
			legalBasis: "PMK 37/2025",
			verified:   false,
			note:       "Belum diverifikasi ulang dengan teks PMK 37/2025 terbaru (Lampiran A V-09/V-20).",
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

	// Ensure F6 account mappings if matching accounts exist.
	type mappingSeed struct {
		scopeType  string
		scopeKey   string
		mappingKey string
		codes      []string
	}
	mappings := []mappingSeed{
		{"transaction", "assets", "fixed_asset_clearing", []string{"1510", "1500", "2110", "2100"}},
		{"transaction", "assets", "gain_loss_disposal", []string{"7900", "6900", "6100", "6000"}},
		{"transaction", "fx", "fx_gain_loss", []string{"7800", "6900", "6100", "6000"}},
		{"transaction", "marketplace", "fee_expense", []string{"6200", "6100", "6000"}},
		{"transaction", "marketplace", "shipping_expense", []string{"6200", "6100", "6000"}},
		{"transaction", "marketplace", "pph22_prepaid", []string{"1180", "1170", "1140", "1130"}},
		{"transaction", "marketplace", "ar_clearing", []string{"1120", "1130", "1100"}},
		{"transaction", "bad_debt", "expense", []string{"6900", "6100", "6000"}},
		{"transaction", "bad_debt", "ar_account", []string{"1120", "1130", "1100"}},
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
