package platform

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// Querier is satisfied by both a pool and a transaction.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// entityDef says who may see one kind of record and where its branch and owner live.
type entityDef struct {
	// resources whose :view (read) or :create/:post/:cancel (write) permission opens the record.
	resources []string
	// perms replaces the resource rule for reading and writing when set.
	perms []string
	// query returns (branch ids, owner id) for $1.
	query string
}

const (
	noOwner  = `NULL::text`
	noBranch = `ARRAY[]::text[]`
)

func entityQuery(table, branches, owner string) string {
	return `SELECT array_remove(` + branches + `, NULL)::text[], ` + owner + ` FROM ` + table + ` t WHERE t.id = $1`
}

var entityDefs = buildEntityDefs()

func buildEntityDefs() map[string]entityDef {
	defs := map[string]entityDef{}
	add := func(resources []string, branches, owner string, tables ...string) {
		for _, t := range tables {
			defs[t] = entityDef{resources: resources, query: entityQuery(t, branches, owner)}
		}
	}
	res := func(r ...string) []string { return r }
	const own = `t.owner_id`
	const branch = `ARRAY[t.branch_id]`

	add(res("purchase_orders"), branch, noOwner, "purchase_order", "purchase_request", "rfq")
	add(res("purchase_orders"), noBranch, noOwner, "vendor_price_list")
	add(res("goods_receipts"), branch, noOwner, "goods_receipt", "purchase_return")
	add(res("invoices_payments"), branch, noOwner, "vendor_bill", "payment", "debit_note", "customer_receipt", "credit_note",
		"expense_claim", "payment_batch", "marketplace_settlement", "ar_collection_reminder", "ar_payment_promise")
	add(res("invoices_payments", "inventory"), branch, noOwner, "landed_cost")
	add(res("invoices_payments"), branch, own, "sales_invoice")
	add(res("invoices_payments", "accounting"), branch, noOwner, "cash_transaction", "cash_transfer", "bank_account",
		"bank_statement", "petty_cash_fund", "post_dated_cheque", "bad_debt_writeoff")
	add(res("sales_orders"), branch, own, "quotation", "sales_order", "crm_lead", "crm_opportunity")
	add(res("deliveries"), branch, own, "delivery_note")
	add(res("deliveries"), branch, noOwner, "sales_return")
	add(res("deliveries", "inventory"), branch, noOwner, "shipment", "pick_list")
	add(res("inventory"), branch, noOwner, "stock_adjustment", "stock_count", "stock_disposal", "stock_opening",
		"stock_value_adjustment", "repack_order", "warehouse")
	add(res("inventory"), `ARRAY[t.branch_id, t.to_branch_id]`, noOwner, "stock_transfer")
	add(res("inventory"), `ARRAY[t.requester_branch_id, t.source_branch_id]`, noOwner, "transfer_request")
	add(res("inventory"), noBranch, noOwner, "batch", "serial")
	add(res("accounting"), branch, noOwner, "journal_draft", "finance_opening", "budget", "recurring_journal_template",
		"fx_revaluation", "deferred_schedule", "fixed_asset", "fiscal_year_closing")
	add(res("accounting"), noBranch, noOwner, "account", "journal_template", "accounting_period", "fiscal_year",
		"currency", "exchange_rate", "dimension")
	add(res("pos"), branch, noOwner, "pos_sale", "pos_session")
	add(res("items"), noBranch, noOwner, "item", "item_category", "item_barcode", "item_bundle", "item_substitute",
		"partner_item_code", "uom")
	add(res("pricing"), noBranch, noOwner, "price_list")
	add(res("pricing"), branch, noOwner, "promo_rule")
	add(res("contacts"), branch, own, "party")
	add(res("contacts"), noBranch, noOwner, "party_group", "payment_term", "territory", "terms_template")
	add(res("tax"), noBranch, noOwner, "tax_code", "tax_rate", "withholding_tax", "tax_holiday", "input_vat_match")
	add(res("documents"), branch, noOwner, "doc_record")
	add(res("branches"), `ARRAY[t.id]`, noOwner, "branch")
	add(res("admin_settings"), noBranch, noOwner, "company", "role", "app_user", "system_setting", "email_setting",
		"api_token", "webhook_subscription", "custom_field_definition", "backup_log", "job_record", "approval_delegation")
	add(res("admin_settings"), branch, noOwner, "approval_rule", "doc_counter", "email_outbox")
	add(res("production"), branch, noOwner, "mfg_work_order", "mfg_job_card", "mfg_quality_inspection", "mfg_subcontract_order", "mfg_mrp_proposal")
	add(res("production"), noBranch, noOwner, "mfg_bom", "mfg_routing", "mfg_work_center")

	// Journals carry their branch on the lines; every line must be visible. A manual
	// journal is also addressed by the draft it was posted from.
	defs["journal_entry"] = entityDef{resources: res("accounting"), query: `SELECT ARRAY(SELECT DISTINCT l.branch_id FROM journal_line l WHERE l.entry_id = t.id), NULL::text
		FROM journal_entry t WHERE t.id = $1 OR (t.source_type = 'journal_draft' AND t.source_id = $1)
		ORDER BY t.id = $1 DESC, t.purpose = 'post' DESC LIMIT 1`}

	// Per-person HR and payroll data is closed to hr_payroll:view (totals only).
	hr := []string{"hr_payroll:create", "hr_payroll:approve", "hr_payroll:post"}
	person := func(branches string, tables ...string) {
		for _, t := range tables {
			defs[t] = entityDef{perms: hr, query: entityQuery(t, branches, noOwner)}
		}
	}
	person(branch, "hr_employee", "hr_contract", "hr_attendance", "hr_leave_request", "hr_overtime", "hr_shift",
		"hr_attendance_period", "payroll_exit", "payroll_loan", "payroll_severance_accrual", "payroll_branch_setting")
	person(`ARRAY[(SELECT e.branch_id FROM hr_employee e WHERE e.id = t.employee_id)]`,
		"payroll_profile", "payroll_salary", "payroll_opening", "hr_leave_ledger")
	person(noBranch, "hr_holiday", "hr_labor_param", "payroll_config", "payroll_thr_holiday")
	add(res("hr_payroll"), branch, noOwner, "payroll_run")

	// Tables keyed by something other than id.
	for table, key := range map[string]string{
		"currency": "code", "system_setting": "key", "payroll_branch_setting": "branch_id",
		"payroll_profile": "employee_id", "payroll_opening": "employee_id",
	} {
		def := defs[table]
		def.query = strings.TrimSuffix(def.query, "t.id = $1") + "t." + key + " = $1"
		defs[table] = def
	}
	return defs
}

// EntityAccess is the parent record an actor has been cleared to work with.
type EntityAccess struct {
	// BranchIDs lists the record's branches the actor holds; empty for branchless records.
	BranchIDs []string
}

// AuthorizeEntity checks permission, branch, and owner scope of the record behind
// (entity, entityID). Unknown entity types are rejected. write asks for a changing right.
func AuthorizeEntity(ctx context.Context, q Querier, actor *auth.Actor, entity, entityID string, write bool) (*EntityAccess, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	entity, entityID = strings.TrimSpace(entity), strings.TrimSpace(entityID)
	if entity == "" || entityID == "" {
		return nil, shared.BadRequest("entity dan entityId wajib diisi.")
	}
	def, ok := entityDefs[entity]
	if !ok {
		return nil, shared.BadRequest("Jenis entitas tidak didukung.")
	}
	perms := def.perms
	if perms == nil {
		actions := []string{auth.ActionView}
		if write {
			actions = []string{auth.ActionCreate, auth.ActionPost, auth.ActionCancel}
		}
		for _, r := range def.resources {
			for _, a := range actions {
				perms = append(perms, r+":"+a)
			}
		}
	}
	if err := auth.AuthorizeAny(actor, perms, ""); err != nil {
		return nil, err
	}

	var branches []string
	var owner *string
	if err := q.QueryRow(ctx, def.query, entityID).Scan(&branches, &owner); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Data tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa akses data.", err)
	}
	out := &EntityAccess{BranchIDs: []string{}}
	for _, b := range branches {
		if auth.AuthorizeAny(actor, perms, b) == nil {
			out.BranchIDs = append(out.BranchIDs, b)
		}
	}
	// A journal needs every line's branch; a transfer needs one of its two ends.
	if len(branches) > 0 && (len(out.BranchIDs) == 0 || (entity == "journal_entry" && len(out.BranchIDs) != len(branches))) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if strings.Contains(def.query, "t.owner_id") && (IsOwnerScoped(actor) || (len(def.resources) == 1 && def.resources[0] == "sales_orders" && actor.RequiresOwnerScope("sales_orders:view"))) && (owner == nil || *owner != actor.ID) {
		return nil, shared.Forbidden("Anda hanya dapat mengakses data milik sendiri.")
	}
	if entity == "journal_entry" {
		var source string
		if err := q.QueryRow(ctx, `SELECT COALESCE((SELECT source_type FROM journal_entry WHERE id = $1), '')`, entityID).Scan(&source); err != nil {
			return nil, shared.Internal("Gagal memeriksa akses jurnal.", err)
		}
		if strings.HasPrefix(source, "payroll") && !actor.HasPermission("hr_payroll:view") {
			return nil, shared.Forbidden("Anda tidak memiliki izin melihat jurnal payroll.")
		}
	}
	return out, nil
}
