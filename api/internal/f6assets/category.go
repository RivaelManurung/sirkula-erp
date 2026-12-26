package f6assets

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

var fiscalGroupOrder = []string{
	"kelompok_1", "kelompok_2", "kelompok_3", "kelompok_4",
	"bangunan_permanen", "bangunan_non_permanen", "non_depreciable",
}

func validFiscalGroup(g string) bool {
	for _, v := range fiscalGroupOrder {
		if v == g {
			return true
		}
	}
	return false
}

func validMethod(m string) bool { return m == "straight_line" || m == "declining_balance" }

// Category is an asset category with its GL accounts (AST-01).
type Category struct {
	ID                      string `json:"id"`
	Code                    string `json:"code"`
	Name                    string `json:"name"`
	AssetAccountID          string `json:"assetAccountId"`
	AssetAccountName        string `json:"assetAccountName"`
	AccumDepAccountID       string `json:"accumDepAccountId"`
	AccumDepAccountName     string `json:"accumDepAccountName"`
	DepExpenseAccountID     string `json:"depExpenseAccountId"`
	DepExpenseAccountName   string `json:"depExpenseAccountName"`
	DefaultUsefulLifeMonths int    `json:"defaultUsefulLifeMonths"`
	DefaultMethod           string `json:"defaultMethod"`
	FiscalGroup             string `json:"fiscalGroup"`
	Active                  bool   `json:"active"`
}

// CategoryInput is the create/update payload.
type CategoryInput struct {
	Code                    string `json:"code"`
	Name                    string `json:"name"`
	AssetAccountID          string `json:"assetAccountId"`
	AccumDepAccountID       string `json:"accumDepAccountId"`
	DepExpenseAccountID     string `json:"depExpenseAccountId"`
	DefaultUsefulLifeMonths int    `json:"defaultUsefulLifeMonths"`
	DefaultMethod           string `json:"defaultMethod"`
	FiscalGroup             string `json:"fiscalGroup"`
	Active                  *bool  `json:"active"`
}

const categorySelect = `
	SELECT c.id, c.code, c.name,
	       c.asset_account_id, a1.code || ' · ' || a1.name,
	       c.accum_dep_account_id, a2.code || ' · ' || a2.name,
	       c.dep_expense_account_id, a3.code || ' · ' || a3.name,
	       c.default_useful_life_months, c.default_method, c.fiscal_group, c.active
	FROM asset_category c
	JOIN account a1 ON a1.id = c.asset_account_id
	JOIN account a2 ON a2.id = c.accum_dep_account_id
	JOIN account a3 ON a3.id = c.dep_expense_account_id`

func scanCategory(row pgx.Row) (Category, error) {
	var c Category
	err := row.Scan(&c.ID, &c.Code, &c.Name, &c.AssetAccountID, &c.AssetAccountName,
		&c.AccumDepAccountID, &c.AccumDepAccountName, &c.DepExpenseAccountID, &c.DepExpenseAccountName,
		&c.DefaultUsefulLifeMonths, &c.DefaultMethod, &c.FiscalGroup, &c.Active)
	return c, err
}

func getCategory(ctx context.Context, q querier, id string) (Category, error) {
	c, err := scanCategory(q.QueryRow(ctx, categorySelect+` WHERE c.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, shared.NotFound("Kategori aset tidak ditemukan.")
	}
	if err != nil {
		return c, shared.Internal("Gagal membaca kategori aset.", err)
	}
	return c, nil
}

// ListCategories returns all asset categories.
func (s *Service) ListCategories(ctx context.Context, actor *auth.Actor) ([]Category, error) {
	if err := auth.Authorize(actor, permView, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, categorySelect+` ORDER BY c.code`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca kategori aset.", err)
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, shared.Internal("Gagal memindai kategori aset.", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCategory returns one category.
func (s *Service) GetCategory(ctx context.Context, actor *auth.Actor, id string) (Category, error) {
	if err := auth.Authorize(actor, permView, ""); err != nil {
		return Category{}, err
	}
	return getCategory(ctx, s.pool, id)
}

// SaveCategory creates (id empty) or updates a category.
func (s *Service) SaveCategory(ctx context.Context, actor *auth.Actor, id string, in CategoryInput, meta system.AuditMeta) (Category, error) {
	var none Category
	if err := auth.Authorize(actor, permCreate, ""); err != nil {
		return none, err
	}
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	if in.Code == "" || in.Name == "" {
		return none, shared.BadRequest("Kode dan nama kategori wajib diisi.")
	}
	if !validMethod(in.DefaultMethod) {
		return none, shared.BadRequest("Metode penyusutan tidak valid.")
	}
	if !validFiscalGroup(in.FiscalGroup) {
		return none, shared.BadRequest("Kelompok fiskal tidak valid.")
	}
	if in.DefaultUsefulLifeMonths < 0 || in.DefaultUsefulLifeMonths > 1200 {
		return none, shared.BadRequest("Umur manfaat harus 0 sampai 1200 bulan.")
	}

	tx, err := s.begin(ctx)
	if err != nil {
		return none, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	a, err := leafAccount(ctx, tx, in.AssetAccountID, "Akun aset tetap")
	if err != nil {
		return none, err
	}
	if a.accountType != "fixed_asset" {
		return none, shared.BadRequest("Akun aset tetap harus bertipe aset tetap.")
	}
	acc, err := leafAccount(ctx, tx, in.AccumDepAccountID, "Akun akumulasi penyusutan")
	if err != nil {
		return none, err
	}
	if acc.accountType != "accumulated_depreciation" {
		return none, shared.BadRequest("Akun akumulasi harus bertipe akumulasi penyusutan.")
	}
	exp, err := leafAccount(ctx, tx, in.DepExpenseAccountID, "Akun beban penyusutan")
	if err != nil {
		return none, err
	}
	if exp.rootType != "expense" {
		return none, shared.BadRequest("Akun beban penyusutan harus akun beban.")
	}

	var before any
	action := "asset_category_create"
	active := in.Active == nil || *in.Active
	if id == "" {
		id = shared.NewID("asc")
		_, err = tx.Exec(ctx, `
			INSERT INTO asset_category (id, code, name, asset_account_id, accum_dep_account_id, dep_expense_account_id,
				default_useful_life_months, default_method, fiscal_group, active, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			id, in.Code, in.Name, a.id, acc.id, exp.id, in.DefaultUsefulLifeMonths, in.DefaultMethod, in.FiscalGroup, active, actor.ID)
	} else {
		action = "asset_category_update"
		prev, gerr := getCategory(ctx, tx, id)
		if gerr != nil {
			return none, gerr
		}
		before = prev
		if in.Active == nil {
			active = prev.Active
		}
		// Changing accounts after assets are on the books would strand GL balances.
		if prev.AssetAccountID != a.id || prev.AccumDepAccountID != acc.id {
			var used bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fixed_asset WHERE category_id = $1 AND status <> 'draft')`, id).Scan(&used); err != nil {
				return none, shared.Internal("Gagal memeriksa pemakaian kategori.", err)
			}
			if used {
				return none, shared.Conflict("Akun aset dan akumulasi tidak dapat diganti karena kategori sudah dipakai aset terkapitalisasi.")
			}
		}
		_, err = tx.Exec(ctx, `
			UPDATE asset_category SET code=$2, name=$3, asset_account_id=$4, accum_dep_account_id=$5, dep_expense_account_id=$6,
				default_useful_life_months=$7, default_method=$8, fiscal_group=$9, active=$10, updated_at=now()
			WHERE id=$1`,
			id, in.Code, in.Name, a.id, acc.id, exp.id, in.DefaultUsefulLifeMonths, in.DefaultMethod, in.FiscalGroup, active)
	}
	if isUniqueViolation(err) {
		return none, shared.Conflict("Kode kategori sudah dipakai.")
	}
	if err != nil {
		return none, shared.Internal("Gagal menyimpan kategori aset.", err)
	}
	out, err := getCategory(ctx, tx, id)
	if err != nil {
		return none, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, action, "asset_category", &id, nil, before, out, "Simpan kategori aset", meta); err != nil {
		return none, shared.Internal("Gagal mencatat audit.", err)
	}
	return out, commit(ctx, tx)
}
