package master

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

var validRootTypes = map[string]bool{
	"asset":     true,
	"liability": true,
	"equity":    true,
	"income":    true,
	"expense":   true,
}

var validAccountTypes = map[string]bool{
	"cash":                     true,
	"bank":                     true,
	"receivable":               true,
	"payable":                  true,
	"advance_customer":         true,
	"advance_supplier":         true,
	"stock":                    true,
	"stock_transit":            true,
	"grni":                     true,
	"tax_input":                true,
	"tax_output":               true,
	"tax_payable":              true,
	"tax_prepaid":              true,
	"fixed_asset":              true,
	"accumulated_depreciation": true,
	"revenue":                  true,
	"cogs":                     true,
	"expense":                  true,
	"equity":                   true,
	"retained_earnings":        true,
	"opening_clearing":         true,
	"interbranch":              true,
	"rounding":                 true,
	"other":                    true,
}

var validCashFlowCategories = map[string]bool{
	"operating": true,
	"investing": true,
	"financing": true,
}

var validDimensionKinds = map[string]bool{
	"department": true,
	"project":    true,
}

var validMappingScopes = map[string]bool{
	"transaction":   true,
	"item_category": true,
	"party":         true,
}

// Account represents a chart-of-accounts entry (MD-08).
type Account struct {
	ID               string    `json:"id"`
	ParentID         *string   `json:"parentId"`
	Code             string    `json:"code"`
	Name             string    `json:"name"`
	RootType         string    `json:"rootType"`
	AccountType      string    `json:"accountType"`
	IsGroup          bool      `json:"isGroup"`
	Currency         string    `json:"currency"`
	CashFlowCategory *string   `json:"cashFlowCategory"`
	Active           bool      `json:"active"`
	Frozen           bool      `json:"frozen"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// AccountNode represents an account node in a hierarchical COA tree.
type AccountNode struct {
	Account
	Children []AccountNode `json:"children"`
}

// AccountFilter specifies filters for ListAccounts.
type AccountFilter struct {
	RootType    string
	AccountType string
	IsGroup     *bool
	Active      *bool
	Q           string
	Filters     []shared.ListFilter
	SortBy      string
	SortDir     string
}

type CreateAccountInput struct {
	ParentID         *string `json:"parentId"`
	Code             string  `json:"code"`
	Name             string  `json:"name"`
	RootType         string  `json:"rootType"`
	AccountType      string  `json:"accountType"`
	IsGroup          bool    `json:"isGroup"`
	Currency         string  `json:"currency"`
	CashFlowCategory *string `json:"cashFlowCategory"`
	Active           *bool   `json:"active"`
	Frozen           *bool   `json:"frozen"`
}

type UpdateAccountInput struct {
	Name             *string `json:"name"`
	RootType         *string `json:"rootType"`
	AccountType      *string `json:"accountType"`
	IsGroup          *bool   `json:"isGroup"`
	Currency         *string `json:"currency"`
	CashFlowCategory *string `json:"cashFlowCategory"`
	Active           *bool   `json:"active"`
	Frozen           *bool   `json:"frozen"`
	Reason           string  `json:"reason"`
}

// COATemplateRow represents one row in the default COA template or import batch.
type COATemplateRow struct {
	Code             string  `json:"code"`
	ParentCode       *string `json:"parentCode,omitempty"`
	Name             string  `json:"name"`
	RootType         string  `json:"rootType"`
	AccountType      string  `json:"accountType"`
	IsGroup          bool    `json:"isGroup"`
	Currency         string  `json:"currency"`
	CashFlowCategory *string `json:"cashFlowCategory,omitempty"`
}

// COATemplate describes the built-in Indonesian distribution PT COA template.
type COATemplate struct {
	Name     string           `json:"name"`
	Verified bool             `json:"verified"`
	Note     string           `json:"note"`
	Accounts []COATemplateRow `json:"accounts"`
}

func sp(s string) *string { return &s }

// DefaultCOATemplate returns an Indonesian distribution PT chart-of-accounts template.
func DefaultCOATemplate() COATemplate {
	return COATemplate{
		Name:     "Template COA Perusahaan Distribusi Indonesia (PT)",
		Verified: false,
		Note:     "Belum diverifikasi akuntan (Lampiran A V-01)",
		Accounts: []COATemplateRow{
			{Code: "1", Name: "Aset", RootType: "asset", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "1-1000", ParentCode: sp("1"), Name: "Aset Lancar", RootType: "asset", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "1-1100", ParentCode: sp("1-1000"), Name: "Kas", RootType: "asset", AccountType: "cash", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1200", ParentCode: sp("1-1000"), Name: "Bank", RootType: "asset", AccountType: "bank", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1300", ParentCode: sp("1-1000"), Name: "Piutang Usaha", RootType: "asset", AccountType: "receivable", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1400", ParentCode: sp("1-1000"), Name: "Uang Muka Pemasok", RootType: "asset", AccountType: "advance_supplier", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1500", ParentCode: sp("1-1000"), Name: "Persediaan Barang Dagang", RootType: "asset", AccountType: "stock", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1520", ParentCode: sp("1-1000"), Name: "Barang Dalam Proses (WIP)", RootType: "asset", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1510", ParentCode: sp("1-1000"), Name: "Persediaan Dalam Perjalanan", RootType: "asset", AccountType: "stock_transit", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1600", ParentCode: sp("1-1000"), Name: "PPN Masukan", RootType: "asset", AccountType: "tax_input", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1610", ParentCode: sp("1-1000"), Name: "Pajak Dibayar Dimuka", RootType: "asset", AccountType: "tax_prepaid", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-1700", ParentCode: sp("1-1000"), Name: "Piutang Karyawan (Kasbon)", RootType: "asset", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "1-2000", ParentCode: sp("1"), Name: "Aset Tetap", RootType: "asset", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "1-2100", ParentCode: sp("1-2000"), Name: "Aset Tetap - Peralatan & Kendaraan", RootType: "asset", AccountType: "fixed_asset", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("investing")},
			{Code: "1-2190", ParentCode: sp("1-2000"), Name: "Akumulasi Penyusutan Aset Tetap", RootType: "asset", AccountType: "accumulated_depreciation", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("investing")},

			{Code: "2", Name: "Liabilitas", RootType: "liability", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "2-1000", ParentCode: sp("2"), Name: "Liabilitas Jangka Pendek", RootType: "liability", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "2-1100", ParentCode: sp("2-1000"), Name: "Utang Usaha", RootType: "liability", AccountType: "payable", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1110", ParentCode: sp("2-1000"), Name: "Barang Diterima Belum Difaktur (GRNI)", RootType: "liability", AccountType: "grni", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1200", ParentCode: sp("2-1000"), Name: "Uang Muka Pelanggan", RootType: "liability", AccountType: "advance_customer", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1300", ParentCode: sp("2-1000"), Name: "PPN Keluaran", RootType: "liability", AccountType: "tax_output", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1310", ParentCode: sp("2-1000"), Name: "Utang Pajak", RootType: "liability", AccountType: "tax_payable", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1400", ParentCode: sp("2-1000"), Name: "Utang Gaji", RootType: "liability", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1410", ParentCode: sp("2-1000"), Name: "Utang PPh 21", RootType: "liability", AccountType: "tax_payable", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1420", ParentCode: sp("2-1000"), Name: "Utang BPJS", RootType: "liability", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1430", ParentCode: sp("2-1000"), Name: "Utang Potongan Karyawan", RootType: "liability", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1440", ParentCode: sp("2-1000"), Name: "Utang Reimbursement Karyawan", RootType: "liability", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1500", ParentCode: sp("2-1000"), Name: "Kewajiban Pesangon", RootType: "liability", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "2-1900", ParentCode: sp("2-1000"), Name: "Rekening Antar Cabang", RootType: "liability", AccountType: "interbranch", IsGroup: false, Currency: "IDR"},

			{Code: "3", Name: "Ekuitas", RootType: "equity", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "3-1000", ParentCode: sp("3"), Name: "Modal Disetor", RootType: "equity", AccountType: "equity", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("financing")},
			{Code: "3-2000", ParentCode: sp("3"), Name: "Laba Ditahan", RootType: "equity", AccountType: "retained_earnings", IsGroup: false, Currency: "IDR"},
			{Code: "3-9000", ParentCode: sp("3"), Name: "Akun Kliring Saldo Awal", RootType: "equity", AccountType: "opening_clearing", IsGroup: false, Currency: "IDR"},

			{Code: "4", Name: "Pendapatan", RootType: "income", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "4-1000", ParentCode: sp("4"), Name: "Penjualan Barang Dagang", RootType: "income", AccountType: "revenue", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "4-9000", ParentCode: sp("4"), Name: "Pendapatan Lain-lain", RootType: "income", AccountType: "other", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},

			{Code: "5", Name: "Beban Pokok & Operasional", RootType: "expense", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "5-1000", ParentCode: sp("5"), Name: "Harga Pokok Penjualan (HPP)", RootType: "expense", AccountType: "cogs", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-1100", ParentCode: sp("5"), Name: "Selisih Produksi", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-1110", ParentCode: sp("5"), Name: "Selisih Harga Pembelian", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-1120", ParentCode: sp("5"), Name: "Overhead Dibebankan ke Produksi", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-1130", ParentCode: sp("5"), Name: "Jasa Subkontrak Dibebankan", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-1140", ParentCode: sp("5"), Name: "Upah Dibebankan ke Produksi", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2000", ParentCode: sp("5"), Name: "Beban Operasional", RootType: "expense", AccountType: "other", IsGroup: true, Currency: "IDR"},
			{Code: "5-2100", ParentCode: sp("5-2000"), Name: "Beban Gaji & Tunjangan", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2110", ParentCode: sp("5-2000"), Name: "Beban BPJS Perusahaan", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2120", ParentCode: sp("5-2000"), Name: "Beban Pesangon", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2200", ParentCode: sp("5-2000"), Name: "Beban Sewa & Utilitas", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2300", ParentCode: sp("5-2000"), Name: "Beban Pengiriman & Logistik", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2410", ParentCode: sp("5-2000"), Name: "Beban Penyusutan", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2500", ParentCode: sp("5-2000"), Name: "Beban Layanan Marketplace", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2600", ParentCode: sp("5-2000"), Name: "Laba/Rugi Pelepasan Aset", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2700", ParentCode: sp("5-2000"), Name: "Selisih Kurs", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2800", ParentCode: sp("5-2000"), Name: "Beban Penghapusan Piutang", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-2900", ParentCode: sp("5-2000"), Name: "Selisih Penyesuaian Persediaan", RootType: "expense", AccountType: "expense", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
			{Code: "5-9000", ParentCode: sp("5"), Name: "Selisih Pembulatan", RootType: "expense", AccountType: "rounding", IsGroup: false, Currency: "IDR", CashFlowCategory: sp("operating")},
		},
	}
}

// BuildAccountTree builds a deterministic nested COA tree sorted by account code.
func BuildAccountTree(accounts []Account) []AccountNode {
	byID := make(map[string]Account, len(accounts))
	children := make(map[string][]Account)
	var roots []Account

	for _, a := range accounts {
		byID[a.ID] = a
	}
	for _, a := range accounts {
		if a.ParentID != nil && *a.ParentID != "" {
			if _, ok := byID[*a.ParentID]; ok {
				children[*a.ParentID] = append(children[*a.ParentID], a)
				continue
			}
		}
		roots = append(roots, a)
	}

	sort.Slice(roots, func(i, j int) bool { return roots[i].Code < roots[j].Code })

	var build func(a Account) AccountNode
	build = func(a Account) AccountNode {
		node := AccountNode{Account: a, Children: []AccountNode{}}
		kids := children[a.ID]
		if len(kids) > 0 {
			sort.Slice(kids, func(i, j int) bool { return kids[i].Code < kids[j].Code })
			node.Children = make([]AccountNode, 0, len(kids))
			for _, k := range kids {
				node.Children = append(node.Children, build(k))
			}
		}
		return node
	}

	result := make([]AccountNode, 0, len(roots))
	for _, r := range roots {
		result = append(result, build(r))
	}
	return result
}

func validateAccountFields(code, name, rootType, accountType, currency string, cashFlowCategory *string) error {
	if strings.TrimSpace(code) == "" || strings.TrimSpace(name) == "" {
		return shared.BadRequest("Kode dan nama akun wajib diisi.")
	}
	if !validRootTypes[rootType] {
		return shared.BadRequest("rootType akun tidak valid.")
	}
	if !validAccountTypes[accountType] {
		return shared.BadRequest("accountType akun tidak valid.")
	}
	if strings.TrimSpace(currency) == "" {
		return shared.BadRequest("Mata uang akun wajib diisi.")
	}
	if cashFlowCategory != nil && strings.TrimSpace(*cashFlowCategory) != "" {
		if !validCashFlowCategories[strings.TrimSpace(*cashFlowCategory)] {
			return shared.BadRequest("cashFlowCategory tidak valid (operating/investing/financing).")
		}
	}
	return nil
}

func (s *Service) ListAccounts(ctx context.Context, actor *auth.Actor, f AccountFilter) ([]Account, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view", "tax:view", "invoices_payments:view", "inventory:view", "admin_settings:view"}, ""); err != nil {
		return nil, err
	}

	where := "WHERE 1=1"
	args := []any{}
	idx := 1

	if v := strings.TrimSpace(f.RootType); v != "" {
		where += fmt.Sprintf(" AND root_type = $%d", idx)
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.AccountType); v != "" {
		where += fmt.Sprintf(" AND account_type = $%d", idx)
		args = append(args, v)
		idx++
	}
	if f.IsGroup != nil {
		where += fmt.Sprintf(" AND is_group = $%d", idx)
		args = append(args, *f.IsGroup)
		idx++
	}
	if f.Active != nil {
		where += fmt.Sprintf(" AND active = $%d", idx)
		args = append(args, *f.Active)
		idx++
	}
	if v := strings.TrimSpace(f.Q); v != "" {
		where += fmt.Sprintf(" AND (code ILIKE $%d OR name ILIKE $%d)", idx, idx)
		args = append(args, "%"+v+"%")
		idx++
	}
	extraSQL, extraArgs, _, err := shared.BuildFilterSQL(f.Filters, map[string]shared.FilterFieldSpec{
		"code":      {Column: "code", Type: shared.FieldText},
		"name":      {Column: "name", Type: shared.FieldText},
		"rootType":  {Column: "root_type", Type: shared.FieldText},
		"isGroup":   {Column: "is_group", Type: shared.FieldBool},
		"active":    {Column: "active", Type: shared.FieldBool},
		"createdAt": {Column: "created_at", Type: shared.FieldTimestamp},
		"updatedAt": {Column: "updated_at", Type: shared.FieldTimestamp},
	}, idx)
	if err != nil {
		return nil, err
	}
	where += extraSQL
	args = append(args, extraArgs...)
	orderSQL, err := shared.BuildSortSQL(f.SortBy, f.SortDir, map[string]string{
		"code":      "code",
		"name":      "name",
		"rootType":  "root_type",
		"active":    "active",
		"createdAt": "created_at",
		"updatedAt": "updated_at",
	}, "code ASC")
	if err != nil {
		return nil, err
	}

	query := fmt.Sprintf(`
		SELECT id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen, created_at, updated_at
		FROM account
		%s
		ORDER BY %s
	`, where, orderSQL)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar akun.", err)
	}
	defer rows.Close()

	out := []Account{}
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.ParentID, &a.Code, &a.Name, &a.RootType, &a.AccountType, &a.IsGroup, &a.Currency, &a.CashFlowCategory, &a.Active, &a.Frozen, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai akun.", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris akun.", err)
	}
	return out, nil
}

func (s *Service) GetAccountTree(ctx context.Context, actor *auth.Actor) ([]AccountNode, error) {
	accounts, err := s.ListAccounts(ctx, actor, AccountFilter{})
	if err != nil {
		return nil, err
	}
	return BuildAccountTree(accounts), nil
}

func (s *Service) CreateAccount(ctx context.Context, actor *auth.Actor, in CreateAccountInput, meta system.AuditMeta) (*Account, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	rootType := strings.TrimSpace(in.RootType)
	accountType := strings.TrimSpace(in.AccountType)
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "IDR"
	}
	cf := trimPtr(in.CashFlowCategory)
	if err := validateAccountFields(code, name, rootType, accountType, currency, cf); err != nil {
		return nil, err
	}
	parentID := trimPtr(in.ParentID)
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	frozen := false
	if in.Frozen != nil {
		frozen = *in.Frozen
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if parentID != nil {
		var parentIsGroup bool
		var parentRoot string
		err = tx.QueryRow(ctx, `SELECT is_group, root_type FROM account WHERE id = $1`, *parentID).Scan(&parentIsGroup, &parentRoot)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest("Akun induk tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal memeriksa akun induk.", err)
		}
		if !parentIsGroup {
			return nil, shared.BadRequest("Akun induk harus berupa akun grup.")
		}
		if parentRoot != rootType {
			return nil, shared.BadRequest("rootType akun anak harus sama dengan akun induk.")
		}
	}

	var a Account
	err = tx.QueryRow(ctx, `
		INSERT INTO account (id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen, created_at, updated_at
	`, shared.NewID("acc"), parentID, code, name, rootType, accountType, in.IsGroup, currency, cf, active, frozen).Scan(
		&a.ID, &a.ParentID, &a.Code, &a.Name, &a.RootType, &a.AccountType, &a.IsGroup, &a.Currency, &a.CashFlowCategory, &a.Active, &a.Frozen, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode akun sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat akun.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "account_create", "account", &a.ID, nil, nil, a, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log akun.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan akun.", err)
	}
	return &a, nil
}

func (s *Service) UpdateAccount(ctx context.Context, actor *auth.Actor, id string, in UpdateAccountInput, meta system.AuditMeta) (*Account, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID akun wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before Account
	err = tx.QueryRow(ctx, `
		SELECT id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen, created_at, updated_at
		FROM account
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(
		&before.ID, &before.ParentID, &before.Code, &before.Name, &before.RootType, &before.AccountType, &before.IsGroup, &before.Currency, &before.CashFlowCategory, &before.Active, &before.Frozen, &before.CreatedAt, &before.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Akun tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca akun.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama akun tidak boleh kosong.")
		}
		name = v
	}
	rootType := before.RootType
	if in.RootType != nil {
		rootType = strings.TrimSpace(*in.RootType)
	}
	accountType := before.AccountType
	if in.AccountType != nil {
		accountType = strings.TrimSpace(*in.AccountType)
	}
	isGroup := before.IsGroup
	if in.IsGroup != nil {
		isGroup = *in.IsGroup
	}
	currency := before.Currency
	if in.Currency != nil {
		currency = strings.ToUpper(strings.TrimSpace(*in.Currency))
	}
	cf := before.CashFlowCategory
	if in.CashFlowCategory != nil {
		cf = trimPtr(in.CashFlowCategory)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}
	frozen := before.Frozen
	if in.Frozen != nil {
		frozen = *in.Frozen
	}

	if err := validateAccountFields(before.Code, name, rootType, accountType, currency, cf); err != nil {
		return nil, err
	}

	structuralChanged := rootType != before.RootType ||
		accountType != before.AccountType ||
		isGroup != before.IsGroup ||
		currency != before.Currency

	if structuralChanged {
		var usedInJournal bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM journal_line WHERE account_id = $1)`, id).Scan(&usedInJournal); err != nil {
			return nil, shared.Internal("Gagal memeriksa penggunaan akun di jurnal.", err)
		}
		if usedInJournal {
			return nil, shared.Conflict("Akun sudah dipakai pada jurnal; rootType, accountType, isGroup, dan currency tidak dapat diubah.")
		}
	}

	var after Account
	err = tx.QueryRow(ctx, `
		UPDATE account
		SET name = $2, root_type = $3, account_type = $4, is_group = $5, currency = $6,
		    cash_flow_category = $7, active = $8, frozen = $9, updated_at = now()
		WHERE id = $1
		RETURNING id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen, created_at, updated_at
	`, id, name, rootType, accountType, isGroup, currency, cf, active, frozen).Scan(
		&after.ID, &after.ParentID, &after.Code, &after.Name, &after.RootType, &after.AccountType, &after.IsGroup, &after.Currency, &after.CashFlowCategory, &after.Active, &after.Frozen, &after.CreatedAt, &after.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui akun.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "account_update", "account", &after.ID, nil, before, after, strings.TrimSpace(in.Reason), meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log akun.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan akun.", err)
	}
	return &after, nil
}

type ImportAccountRowError struct {
	Row     int    `json:"row"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ImportAccountsPreview struct {
	TotalRows int                     `json:"totalRows"`
	ValidRows int                     `json:"validRows"`
	ErrorRows int                     `json:"errorRows"`
	Errors    []ImportAccountRowError `json:"errors"`
}

func validateImportRows(rows []COATemplateRow, existingCodes map[string]bool) ImportAccountsPreview {
	preview := ImportAccountsPreview{
		TotalRows: len(rows),
		Errors:    []ImportAccountRowError{},
	}
	batchCodes := make(map[string]COATemplateRow, len(rows))
	for i, r := range rows {
		code := strings.TrimSpace(r.Code)
		if code == "" {
			preview.Errors = append(preview.Errors, ImportAccountRowError{Row: i + 1, Code: code, Message: "Kode akun kosong."})
			continue
		}
		if _, dup := batchCodes[code]; dup {
			preview.Errors = append(preview.Errors, ImportAccountRowError{Row: i + 1, Code: code, Message: "Kode akun duplikat dalam batch impor."})
			continue
		}
		if existingCodes[code] {
			preview.Errors = append(preview.Errors, ImportAccountRowError{Row: i + 1, Code: code, Message: "Kode akun sudah terdaftar di database."})
			continue
		}
		currency := strings.TrimSpace(r.Currency)
		if currency == "" {
			currency = "IDR"
		}
		if err := validateAccountFields(code, r.Name, strings.TrimSpace(r.RootType), strings.TrimSpace(r.AccountType), currency, r.CashFlowCategory); err != nil {
			preview.Errors = append(preview.Errors, ImportAccountRowError{Row: i + 1, Code: code, Message: err.Error()})
			continue
		}
		batchCodes[code] = r
	}

	for i, r := range rows {
		code := strings.TrimSpace(r.Code)
		if _, ok := batchCodes[code]; !ok {
			continue
		}
		if r.ParentCode != nil && strings.TrimSpace(*r.ParentCode) != "" {
			pc := strings.TrimSpace(*r.ParentCode)
			if parentInBatch, ok := batchCodes[pc]; ok {
				if !parentInBatch.IsGroup {
					preview.Errors = append(preview.Errors, ImportAccountRowError{Row: i + 1, Code: code, Message: "Akun induk bukan akun grup."})
					continue
				}
			} else if !existingCodes[pc] {
				preview.Errors = append(preview.Errors, ImportAccountRowError{Row: i + 1, Code: code, Message: fmt.Sprintf("Akun induk %s tidak ditemukan.", pc)})
				continue
			}
		}
	}
	preview.ErrorRows = len(preview.Errors)
	preview.ValidRows = preview.TotalRows - preview.ErrorRows
	if preview.ValidRows < 0 {
		preview.ValidRows = 0
	}
	return preview
}

func (s *Service) PreviewImportAccounts(ctx context.Context, actor *auth.Actor, rows []COATemplateRow) (*ImportAccountsPreview, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	existing := map[string]bool{}
	dbRows, err := s.pool.Query(ctx, `SELECT code FROM account`)
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa akun eksisting.", err)
	}
	defer dbRows.Close()
	for dbRows.Next() {
		var c string
		if err := dbRows.Scan(&c); err != nil {
			return nil, shared.Internal("Gagal memindai kode akun.", err)
		}
		existing[c] = true
	}
	p := validateImportRows(rows, existing)
	return &p, nil
}

func (s *Service) ImportAccounts(ctx context.Context, actor *auth.Actor, rows []COATemplateRow, meta system.AuditMeta) ([]Account, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, shared.BadRequest("Daftar akun yang diimpor tidak boleh kosong.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	existingCodeToID := map[string]string{}
	existingCodes := map[string]bool{}
	dbRows, err := tx.Query(ctx, `SELECT id, code FROM account`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca akun eksisting.", err)
	}
	for dbRows.Next() {
		var id, code string
		if err := dbRows.Scan(&id, &code); err != nil {
			dbRows.Close()
			return nil, shared.Internal("Gagal memindai akun eksisting.", err)
		}
		existingCodeToID[code] = id
		existingCodes[code] = true
	}
	dbRows.Close()

	preview := validateImportRows(rows, existingCodes)
	if preview.ErrorRows > 0 {
		first := preview.Errors[0]
		return nil, shared.BadRequest(fmt.Sprintf("Impor dibatalkan (%d kesalahan). Baris %d (%s): %s", preview.ErrorRows, first.Row, first.Code, first.Message))
	}

	// Pre-assign IDs so parent_id can be resolved regardless of row order.
	codeToID := make(map[string]string, len(existingCodeToID)+len(rows))
	for c, id := range existingCodeToID {
		codeToID[c] = id
	}
	for _, r := range rows {
		code := strings.TrimSpace(r.Code)
		codeToID[code] = shared.NewID("acc")
	}

	// Insert groups first, then non-groups, using a pending loop for multi-level groups.
	pending := append([]COATemplateRow(nil), rows...)
	inserted := make([]Account, 0, len(rows))
	doneCodes := make(map[string]bool, len(existingCodes)+len(rows))
	for c := range existingCodes {
		doneCodes[c] = true
	}

	for len(pending) > 0 {
		next := make([]COATemplateRow, 0)
		progressed := false
		for _, r := range pending {
			var parentID *string
			if r.ParentCode != nil && strings.TrimSpace(*r.ParentCode) != "" {
				pc := strings.TrimSpace(*r.ParentCode)
				if !doneCodes[pc] {
					next = append(next, r)
					continue
				}
				pid := codeToID[pc]
				parentID = &pid
			}

			code := strings.TrimSpace(r.Code)
			currency := strings.ToUpper(strings.TrimSpace(r.Currency))
			if currency == "" {
				currency = "IDR"
			}
			var a Account
			err = tx.QueryRow(ctx, `
				INSERT INTO account (id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true, false)
				RETURNING id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen, created_at, updated_at
			`, codeToID[code], parentID, code, strings.TrimSpace(r.Name), strings.TrimSpace(r.RootType), strings.TrimSpace(r.AccountType), r.IsGroup, currency, trimPtr(r.CashFlowCategory)).Scan(
				&a.ID, &a.ParentID, &a.Code, &a.Name, &a.RootType, &a.AccountType, &a.IsGroup, &a.Currency, &a.CashFlowCategory, &a.Active, &a.Frozen, &a.CreatedAt, &a.UpdatedAt,
			)
			if err != nil {
				if isUniqueViolation(err) {
					return nil, shared.Conflict("Kode akun sudah digunakan: " + code)
				}
				return nil, shared.Internal("Gagal mengimpor akun: "+code, err)
			}
			doneCodes[code] = true
			inserted = append(inserted, a)
			progressed = true
		}
		if !progressed {
			return nil, shared.BadRequest("Terdapat siklus atau akun induk tidak valid pada data impor COA.")
		}
		pending = next
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "account_import", "account", nil, nil, nil, map[string]any{"count": len(inserted)}, "Impor COA", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log impor akun.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan hasil impor akun.", err)
	}
	return inserted, nil
}

// =========================================================================
// Dimensions (MD-11: department / project)
// =========================================================================

type Dimension struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type CreateDimensionInput struct {
	Kind   string `json:"kind"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Active *bool  `json:"active"`
}

type UpdateDimensionInput struct {
	Name   *string `json:"name"`
	Active *bool   `json:"active"`
}

func (s *Service) ListDimensions(ctx context.Context, actor *auth.Actor, kind string) ([]Dimension, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "financial_reports:view", "documents:view", "admin_settings:view"}, ""); err != nil {
		return nil, err
	}
	where := ""
	args := []any{}
	if v := strings.TrimSpace(kind); v != "" {
		if !validDimensionKinds[v] {
			return nil, shared.BadRequest("kind dimensi harus 'department' atau 'project'.")
		}
		where = "WHERE kind = $1"
		args = append(args, v)
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, kind, code, name, active, created_at, updated_at
		FROM dimension
		%s
		ORDER BY kind ASC, code ASC
	`, where), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca dimensi.", err)
	}
	defer rows.Close()

	out := []Dimension{}
	for rows.Next() {
		var d Dimension
		if err := rows.Scan(&d.ID, &d.Kind, &d.Code, &d.Name, &d.Active, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai dimensi.", err)
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Service) CreateDimension(ctx context.Context, actor *auth.Actor, in CreateDimensionInput, meta system.AuditMeta) (*Dimension, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	kind := strings.TrimSpace(in.Kind)
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if !validDimensionKinds[kind] {
		return nil, shared.BadRequest("kind dimensi harus 'department' atau 'project'.")
	}
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama dimensi wajib diisi.")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var d Dimension
	err = tx.QueryRow(ctx, `
		INSERT INTO dimension (id, kind, code, name, active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, kind, code, name, active, created_at, updated_at
	`, shared.NewID("dim"), kind, code, name, active).Scan(&d.ID, &d.Kind, &d.Code, &d.Name, &d.Active, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode dimensi sudah digunakan pada jenis yang sama.")
		}
		return nil, shared.Internal("Gagal membuat dimensi.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "dimension_create", "dimension", &d.ID, nil, nil, d, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log dimensi.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan dimensi.", err)
	}
	return &d, nil
}

func (s *Service) UpdateDimension(ctx context.Context, actor *auth.Actor, id string, in UpdateDimensionInput, meta system.AuditMeta) (*Dimension, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID dimensi wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before Dimension
	err = tx.QueryRow(ctx, `
		SELECT id, kind, code, name, active, created_at, updated_at
		FROM dimension
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&before.ID, &before.Kind, &before.Code, &before.Name, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Dimensi tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca dimensi.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama dimensi tidak boleh kosong.")
		}
		name = v
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	var after Dimension
	err = tx.QueryRow(ctx, `
		UPDATE dimension
		SET name = $2, active = $3, updated_at = now()
		WHERE id = $1
		RETURNING id, kind, code, name, active, created_at, updated_at
	`, id, name, active).Scan(&after.ID, &after.Kind, &after.Code, &after.Name, &after.Active, &after.CreatedAt, &after.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui dimensi.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "dimension_update", "dimension", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log dimensi.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan dimensi.", err)
	}
	return &after, nil
}

// =========================================================================
// Account Mappings (MD-09)
// =========================================================================

type AccountMapping struct {
	ID         string    `json:"id"`
	ScopeType  string    `json:"scopeType"`
	ScopeKey   string    `json:"scopeKey"`
	MappingKey string    `json:"mappingKey"`
	AccountID  string    `json:"accountId"`
	UpdatedBy  *string   `json:"updatedBy"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type UpsertAccountMappingInput struct {
	ScopeType  string `json:"scopeType"`
	ScopeKey   string `json:"scopeKey"`
	MappingKey string `json:"mappingKey"`
	AccountID  string `json:"accountId"`
}

func (s *Service) ListAccountMappings(ctx context.Context, actor *auth.Actor, scopeType string) ([]AccountMapping, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "admin_settings:view"}, ""); err != nil {
		return nil, err
	}
	where := ""
	args := []any{}
	if v := strings.TrimSpace(scopeType); v != "" {
		if !validMappingScopes[v] {
			return nil, shared.BadRequest("scopeType mapping tidak valid.")
		}
		where = "WHERE scope_type = $1"
		args = append(args, v)
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, scope_type, scope_key, mapping_key, account_id, updated_by, updated_at
		FROM account_mapping
		%s
		ORDER BY scope_type ASC, scope_key ASC, mapping_key ASC
	`, where), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pemetaan akun.", err)
	}
	defer rows.Close()

	out := []AccountMapping{}
	for rows.Next() {
		var m AccountMapping
		if err := rows.Scan(&m.ID, &m.ScopeType, &m.ScopeKey, &m.MappingKey, &m.AccountID, &m.UpdatedBy, &m.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai pemetaan akun.", err)
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Service) UpsertAccountMapping(ctx context.Context, actor *auth.Actor, in UpsertAccountMappingInput, meta system.AuditMeta) (*AccountMapping, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	scopeType := strings.TrimSpace(in.ScopeType)
	scopeKey := strings.TrimSpace(in.ScopeKey)
	mappingKey := strings.TrimSpace(in.MappingKey)
	accountID := strings.TrimSpace(in.AccountID)
	if !validMappingScopes[scopeType] {
		return nil, shared.BadRequest("scopeType harus 'transaction', 'item_category', atau 'party'.")
	}
	if scopeKey == "" || mappingKey == "" || accountID == "" {
		return nil, shared.BadRequest("scopeKey, mappingKey, dan accountId wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var isGroup bool
	err = tx.QueryRow(ctx, `SELECT is_group FROM account WHERE id = $1`, accountID).Scan(&isGroup)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.BadRequest("Akun tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa akun.", err)
	}
	if isGroup {
		return nil, shared.BadRequest("Pemetaan akun tidak boleh menggunakan akun grup.")
	}

	var before *AccountMapping
	var existing AccountMapping
	err = tx.QueryRow(ctx, `
		SELECT id, scope_type, scope_key, mapping_key, account_id, updated_by, updated_at
		FROM account_mapping
		WHERE scope_type = $1 AND scope_key = $2 AND mapping_key = $3
		FOR UPDATE
	`, scopeType, scopeKey, mappingKey).Scan(&existing.ID, &existing.ScopeType, &existing.ScopeKey, &existing.MappingKey, &existing.AccountID, &existing.UpdatedBy, &existing.UpdatedAt)
	if err == nil {
		before = &existing
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal membaca pemetaan akun.", err)
	}

	var after AccountMapping
	err = tx.QueryRow(ctx, `
		INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id, updated_by, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (scope_type, scope_key, mapping_key)
		DO UPDATE SET account_id = EXCLUDED.account_id, updated_by = EXCLUDED.updated_by, updated_at = now()
		RETURNING id, scope_type, scope_key, mapping_key, account_id, updated_by, updated_at
	`, shared.NewID("amap"), scopeType, scopeKey, mappingKey, accountID, actor.ID).Scan(
		&after.ID, &after.ScopeType, &after.ScopeKey, &after.MappingKey, &after.AccountID, &after.UpdatedBy, &after.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan pemetaan akun.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "account_mapping_upsert", "account_mapping", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log pemetaan akun.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan pemetaan akun.", err)
	}
	return &after, nil
}
