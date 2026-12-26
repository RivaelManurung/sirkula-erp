package db

import (
	"context"
	"fmt"
)

// SeedF2 inserts idempotent Phase F2 baseline data: default cash/bank accounts
// per branch and default approval rules for 3-way match and sensitive master changes.
func SeedPurchasing(ctx context.Context, connStr string) error {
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

	findAccID := func(accountType string) (string, error) {
		var id string
		err := tx.QueryRow(ctx, `
			SELECT id FROM account
			WHERE account_type = $1 AND is_group = false AND active = true
			ORDER BY code ASC LIMIT 1
		`, accountType).Scan(&id)
		return id, err
	}
	cashID, _ := findAccID("cash")
	bankID, _ := findAccID("bank")

	rows, err := tx.Query(ctx, `SELECT id, code, name FROM branch ORDER BY code`)
	if err != nil {
		return fmt.Errorf("seed f2 branches: %w", err)
	}
	type br struct{ id, code, name string }
	var branches []br
	for rows.Next() {
		var b br
		if err := rows.Scan(&b.id, &b.code, &b.name); err != nil {
			rows.Close()
			return err
		}
		branches = append(branches, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, b := range branches {
		if cashID != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO bank_account (id, branch_id, code, name, account_id, active)
				VALUES ($1, $2, $3, $4, $5, true)
				ON CONFLICT (code) DO NOTHING
			`, "bank-"+b.code+"-kas", b.id, "KAS-"+b.code, "Kas "+b.name, cashID); err != nil {
				return fmt.Errorf("seed bank_account kas %s: %w", b.code, err)
			}
		}
		if bankID != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO bank_account (id, branch_id, code, name, account_id, active)
				VALUES ($1, $2, $3, $4, $5, true)
				ON CONFLICT (code) DO NOTHING
			`, "bank-"+b.code+"-bank", b.id, "BANK-"+b.code, "Bank "+b.name, bankID); err != nil {
				return fmt.Errorf("seed bank_account bank %s: %w", b.code, err)
			}
		}
	}

	// Default approval rules (APR-01, PUR-05, APR-08). Threshold 0 means every
	// document of that type requires approval; admin can adjust via /api/approval-rules.
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_rule (id, doc_type, branch_id, min_amount, role_id, active, created_by)
		VALUES ('rule-vendor-bill-match', 'vendor_bill_match', NULL, 0.00, 'role-pemilik', true, 'seed')
		ON CONFLICT (id) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed approval_rule match: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_rule (id, doc_type, branch_id, min_amount, role_id, active, created_by)
		VALUES ('rule-party-bank-account', 'party_bank_account', NULL, 0.00, 'role-pemilik', true, 'seed')
		ON CONFLICT (id) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed approval_rule bank account: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}
