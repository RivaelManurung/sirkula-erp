package db

import (
	"context"
	"fmt"
)

// SeedF4 inserts idempotent Phase F4 baseline data: default account mappings
// for closing/petty cash/reimbursement, stamp duty threshold config (marked
// unverified per Lampiran A), and sample unverified tax holidays/approval rule.
func SeedFinance(ctx context.Context, connStr string) error {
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

	// Default app_config for stamp duty (TAX-10) & tax calendar note (TAX-09).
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
			id:         "cfg-tax-stamp-duty",
			category:   "tax",
			key:        "tax.stamp_duty",
			label:      "Ambang & tarif bea meterai",
			valueJSON:  `{"thresholdAmount":"5000000.00","dutyAmount":"10000.00"}`,
			legalBasis: "UU 10/2020 (Lampiran A)",
			verified:   false,
			note:       "Ambang bea meterai > Rp5.000.000; tarif Rp10.000. Belum diverifikasi konsultan pajak.",
		},
		{
			id:         "cfg-tax-calendar-due-days",
			category:   "tax",
			key:        "tax.calendar_due_days",
			label:      "Jatuh tempo pajak bulanan",
			valueJSON:  `{"pphDepositDay":15,"pphReportDay":20,"efakturUploadDay":20,"ppnReportEndOfNextMonth":true}`,
			legalBasis: "PMK 81/2024 & PER-11/PJ/2025 (Lampiran A V-24)",
			verified:   false,
			note:       "Jatuh tempo pajak bulanan belum diverifikasi ulang (V-24).",
		},
		{
			id:         "cfg-tax-coretax-template",
			category:   "tax",
			key:        "tax.coretax_template",
			label:      "Template XML Coretax",
			valueJSON:  `{"version":"draft-unverified","decimalSeparator":".","decimals":2}`,
			legalBasis: "Lampiran A V-07",
			verified:   false,
			note:       "Skema XML Coretax resmi belum diambil/diverifikasi (V-07).",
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

	// Ensure dedicated reimbursement payable account exists (C-01).
	if _, err := tx.Exec(ctx, `
		INSERT INTO account (id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen)
		SELECT 'acc-2-1440', p.id, '2-1440', 'Utang Reimbursement Karyawan', 'liability', 'other', false, 'IDR', 'operating', true, false
		FROM account p WHERE p.code = '2-1000'
		ON CONFLICT (code) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed account 2-1440: %w", err)
	}

	// Ensure F4 account mappings if the target accounts exist.
	type mappingSeed struct {
		scopeType  string
		scopeKey   string
		mappingKey string
		codes      []string
	}
	mappings := []mappingSeed{
		{"transaction", "closing", "retained_earnings", []string{"3-2000", "3-1000", "3200", "3100", "3000"}},
		{"transaction", "petty_cash", "cash_variance", []string{"5-9000", "5-2900", "6900", "6100", "6000"}},
		{"transaction", "petty_cash", "reimbursement_payable", []string{"2-1440", "2-1100", "2190", "2110", "2100"}},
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

	// Ensure approval rules for payment_batch exist.
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_rule (id, doc_type, branch_id, min_amount, role_id, level, trigger_kind, active, created_by)
		VALUES ('rule-payment-batch', 'payment_batch', NULL, 0.00, 'role-pemilik', 1, 'amount', true, 'seed')
		ON CONFLICT (id) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed approval_rule payment_batch: %w", err)
	}

	// Seed basic F4 role permissions idempotently.
	perms := []struct {
		roleID   string
		resource string
		action   string
	}{
		{"role-finance", "financial_reports", "view"},
		{"role-finance", "financial_reports", "export"},
		{"role-akuntan", "financial_reports", "view"},
		{"role-akuntan", "financial_reports", "export"},
		{"role-pemilik", "financial_reports", "view"},
		{"role-pemilik", "financial_reports", "export"},
		{"role-auditor", "financial_reports", "view"},
		{"role-auditor", "financial_reports", "export"},
		{"role-finance", "tax", "view"},
		{"role-finance", "tax", "create"},
		{"role-finance", "tax", "post"},
		{"role-finance", "tax", "export"},
		{"role-akuntan", "tax", "view"},
		{"role-akuntan", "tax", "create"},
		{"role-akuntan", "tax", "post"},
		{"role-akuntan", "tax", "export"},
		{"role-pemilik", "tax", "view"},
		{"role-pemilik", "tax", "export"},
		{"role-auditor", "tax", "view"},
		{"role-finance", "accounting", "view"},
		{"role-akuntan", "accounting", "view"},
		{"role-akuntan", "accounting", "post"},
		{"role-akuntan", "accounting", "cancel"},
		{"role-pemilik", "accounting", "view"},
		{"role-pemilik", "accounting", "post"},
	}
	for _, p := range perms {
		rpID := "rp-" + p.roleID + "-" + p.resource + "-" + p.action
		if _, err := tx.Exec(ctx, `
			INSERT INTO role_permission (id, role_id, resource, action)
			SELECT $1, $2, $3, $4 WHERE EXISTS (SELECT 1 FROM role WHERE id = $2)
			ON CONFLICT (role_id, resource, action) DO NOTHING
		`, rpID, p.roleID, p.resource, p.action); err != nil {
			return fmt.Errorf("seed f4 role_permission %s %s:%s: %w", p.roleID, p.resource, p.action, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}
