package db

import (
	"context"
	"fmt"
)

// SeedF3 inserts idempotent Phase F3 baseline data: default sales settings,
// approval rules for stock disposal and AR/AP offsets, and default quarantine
// warehouses per branch if missing (used as default sales return warehouse).
func SeedSales(ctx context.Context, connStr string) error {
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

	if _, err := tx.Exec(ctx, `
		INSERT INTO sales_setting (
			id, require_so_before_invoice, require_delivery_before_invoice,
			default_credit_limit, overdue_days_block, below_cost_policy,
			price_change_policy, role_discount_limits, updated_by
		)
		VALUES ('default', true, true, 0.00, 0, 'warn', 'warn', '{"sales":"10","manajer_penjualan":"25","pemilik":"100"}'::jsonb, 'seed')
		ON CONFLICT (id) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed sales_setting: %w", err)
	}

	// Default approval rules for F3 documents.
	rules := []struct {
		id      string
		docType string
		roleID  string
	}{
		{"rule-stock-disposal", "stock_disposal", "role-pemilik"},
		{"rule-ar-ap-offset", "ar_ap_offset", "role-pemilik"},
	}
	for _, r := range rules {
		if _, err := tx.Exec(ctx, `
			INSERT INTO approval_rule (id, doc_type, branch_id, min_amount, role_id, active, created_by)
			VALUES ($1, $2, NULL, 0.00, $3, true, 'seed')
			ON CONFLICT (id) DO NOTHING
		`, r.id, r.docType, r.roleID); err != nil {
			return fmt.Errorf("seed approval_rule %s: %w", r.docType, err)
		}
	}

	// Ensure default quarantine warehouse per branch (default sales return warehouse, D-10).
	rows, err := tx.Query(ctx, `SELECT id, code, name FROM branch ORDER BY code`)
	if err != nil {
		return fmt.Errorf("seed f3 branches: %w", err)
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
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM warehouse WHERE branch_id = $1 AND type = 'quarantine' AND active = true)
		`, b.id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec(ctx, `
				INSERT INTO warehouse (id, branch_id, code, name, type, active)
				VALUES ($1, $2, $3, $4, 'quarantine', true)
				ON CONFLICT (code) DO NOTHING
			`, "wh-"+b.code+"-karantina", b.id, "KRT-"+b.code, "Karantina "+b.name); err != nil {
				return fmt.Errorf("seed quarantine warehouse %s: %w", b.code, err)
			}
		}
	}

	// Grant price_lists and delivery_notes permissions if role_permission exists for standard roles.
	perms := []struct {
		roleID   string
		resource string
		action   string
	}{
		{"role-admin_sistem", "price_lists", "view"},
		{"role-pemilik", "price_lists", "view"},
		{"role-pemilik", "price_lists", "approve"},
		{"role-manajer_penjualan", "price_lists", "view"},
		{"role-manajer_penjualan", "price_lists", "create"},
		{"role-manajer_penjualan", "price_lists", "post"},
		{"role-manajer_penjualan", "price_lists", "approve"},
		{"role-sales", "price_lists", "view"},
		{"role-kasir", "price_lists", "view"},
		{"role-finance", "price_lists", "view"},
		{"role-akuntan", "price_lists", "view"},
		{"role-auditor", "price_lists", "view"},
		{"role-sales", "sales_orders", "view"},
		{"role-sales", "sales_orders", "create"},
		{"role-sales", "sales_orders", "post"},
		{"role-sales", "sales_orders", "export"},
		{"role-manajer_penjualan", "sales_orders", "view"},
		{"role-manajer_penjualan", "sales_orders", "create"},
		{"role-manajer_penjualan", "sales_orders", "post"},
		{"role-manajer_penjualan", "sales_orders", "approve"},
		{"role-manajer_penjualan", "sales_orders", "cancel"},
		{"role-manajer_penjualan", "sales_orders", "export"},
		{"role-pemilik", "sales_orders", "view"},
		{"role-pemilik", "sales_orders", "approve"},
		{"role-pemilik", "sales_orders", "export"},
		{"role-gudang", "delivery_notes", "view"},
		{"role-gudang", "delivery_notes", "create"},
		{"role-gudang", "delivery_notes", "post"},
		{"role-gudang", "delivery_notes", "cancel"},
		{"role-manajer_penjualan", "delivery_notes", "view"},
		{"role-sales", "delivery_notes", "view"},
		{"role-finance", "delivery_notes", "view"},
		{"role-akuntan", "delivery_notes", "view"},
		{"role-pemilik", "delivery_notes", "view"},
		{"role-auditor", "delivery_notes", "view"},
		{"role-gudang", "inventory", "create"},
		{"role-gudang", "inventory", "post"},
		{"role-gudang", "inventory", "cancel"},
		{"role-pemilik", "inventory", "cancel"},
	}
	for _, p := range perms {
		rpID := "rp-" + p.roleID + "-" + p.resource + "-" + p.action
		if _, err := tx.Exec(ctx, `
			INSERT INTO role_permission (id, role_id, resource, action)
			SELECT $1, $2, $3, $4 WHERE EXISTS (SELECT 1 FROM role WHERE id = $2)
			ON CONFLICT (role_id, resource, action) DO NOTHING
		`, rpID, p.roleID, p.resource, p.action); err != nil {
			return fmt.Errorf("seed role_permission %s %s:%s: %w", p.roleID, p.resource, p.action, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}
