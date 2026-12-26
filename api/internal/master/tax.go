package master

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

var validTaxTreatments = map[string]bool{
	"taxable":    true,
	"zero_rated": true,
	"exempt":     true,
	"non_object": true,
}

// TaxCode represents a tax definition (MD-10, TAX-01).
type TaxCode struct {
	ID             string    `json:"id"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	TaxKind        string    `json:"taxKind"`
	Treatment      string    `json:"treatment"`
	PriceInclusive bool      `json:"priceInclusive"`
	AccountID      *string   `json:"accountId"`
	PartyCategory  *string   `json:"partyCategory"`
	ItemCategory   *string   `json:"itemCategory"`
	Active         bool      `json:"active"`
	Rates          []TaxRate `json:"rates"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// TaxRate represents an effective-dated tax rate (MD-10).
type TaxRate struct {
	ID             string    `json:"id"`
	TaxCodeID      string    `json:"taxCodeId"`
	RatePercent    string    `json:"ratePercent"`
	DPPNumerator   int       `json:"dppNumerator"`
	DPPDenominator int       `json:"dppDenominator"`
	EffectiveFrom  string    `json:"effectiveFrom"`
	EffectiveTo    *string   `json:"effectiveTo"`
	LegalBasis     *string   `json:"legalBasis"`
	Verified       bool      `json:"verified"`
	Note           *string   `json:"note"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// TaxCalculationResult contains exact decimal strings for tax calculation output.
type TaxCalculationResult struct {
	TaxCode        string `json:"taxCode"`
	Treatment      string `json:"treatment"`
	PriceInclusive bool   `json:"priceInclusive"`
	RatePercent    string `json:"ratePercent"`
	DPPNumerator   int    `json:"dppNumerator"`
	DPPDenominator int    `json:"dppDenominator"`
	BaseAmount     string `json:"baseAmount"`
	DPPAmount      string `json:"dppAmount"`
	TaxAmount      string `json:"taxAmount"`
	TotalAmount    string `json:"totalAmount"`
	EffectiveDate  string `json:"effectiveDate"`
	Verified       bool   `json:"verified"`
}

type CreateTaxCodeInput struct {
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	TaxKind        string  `json:"taxKind"`
	Treatment      string  `json:"treatment"`
	PriceInclusive bool    `json:"priceInclusive"`
	AccountID      *string `json:"accountId"`
	PartyCategory  *string `json:"partyCategory"`
	ItemCategory   *string `json:"itemCategory"`
	Active         *bool   `json:"active"`
}

type UpdateTaxCodeInput struct {
	Name           *string `json:"name"`
	TaxKind        *string `json:"taxKind"`
	Treatment      *string `json:"treatment"`
	PriceInclusive *bool   `json:"priceInclusive"`
	AccountID      *string `json:"accountId"`
	PartyCategory  *string `json:"partyCategory"`
	ItemCategory   *string `json:"itemCategory"`
	Active         *bool   `json:"active"`
}

type AddTaxRateInput struct {
	RatePercent    string  `json:"ratePercent"`
	DPPNumerator   int     `json:"dppNumerator"`
	DPPDenominator int     `json:"dppDenominator"`
	EffectiveFrom  string  `json:"effectiveFrom"`
	EffectiveTo    *string `json:"effectiveTo"`
	LegalBasis     *string `json:"legalBasis"`
	Verified       bool    `json:"verified"`
	Note           *string `json:"note"`
}

type CalculateTaxInput struct {
	TaxCodeID      string `json:"taxCodeId"`
	TaxCode        string `json:"taxCode"`
	Amount         string `json:"amount"`
	Date           string `json:"date"`
	PriceInclusive *bool  `json:"priceInclusive"`
}

// ComputeTaxAmount performs exact decimal tax computation with zero float usage.
// Using exact rational multiplication before rounding ensures:
// 1,000,000.00 * (11 / 12) * (12 / 100) = 110,000.00 exact.
func ComputeTaxAmount(base decimal.Decimal, ratePercent decimal.Decimal, dppNum, dppDen int, treatment string, priceInclusive bool) TaxCalculationResult {
	res := TaxCalculationResult{
		Treatment:      treatment,
		PriceInclusive: priceInclusive,
		RatePercent:    ratePercent.StringFixed(4),
		DPPNumerator:   dppNum,
		DPPDenominator: dppDen,
	}

	if dppDen <= 0 {
		dppDen = 1
	}
	if dppNum <= 0 {
		dppNum = 1
	}
	hundred := decimal.NewFromInt(100)
	num := decimal.NewFromInt(int64(dppNum))
	den := decimal.NewFromInt(int64(dppDen))

	if treatment == "zero_rated" || treatment == "exempt" || treatment == "non_object" || ratePercent.IsZero() {
		rounded := shared.RoundMoney(base)
		res.BaseAmount = shared.FormatMoney(rounded)
		res.DPPAmount = shared.FormatMoney(rounded)
		res.TaxAmount = "0.00"
		res.TotalAmount = shared.FormatMoney(rounded)
		return res
	}

	if priceInclusive {
		// effectiveFactor = (dppNum / dppDen) * (ratePercent / 100)
		// baseAmount = total / (1 + effectiveFactor) = total * (den * 100) / (den * 100 + num * ratePercent)
		denomScale := den.Mul(hundred)
		effNum := num.Mul(ratePercent)
		totalDec := shared.RoundMoney(base)

		baseExact := totalDec.Mul(denomScale).Div(denomScale.Add(effNum))
		baseRounded := shared.RoundMoney(baseExact)
		dppRounded := shared.RoundMoney(baseRounded.Mul(num).Div(den))
		taxRounded := totalDec.Sub(baseRounded)

		res.BaseAmount = shared.FormatMoney(baseRounded)
		res.DPPAmount = shared.FormatMoney(dppRounded)
		res.TaxAmount = shared.FormatMoney(taxRounded)
		res.TotalAmount = shared.FormatMoney(totalDec)
		return res
	}

	baseRounded := shared.RoundMoney(base)
	dppRounded := shared.RoundMoney(baseRounded.Mul(num).Div(den))
	// Exact rational order: (base * num * ratePercent) / (den * 100)
	taxExact := baseRounded.Mul(num).Mul(ratePercent).Div(den.Mul(hundred))
	taxRounded := shared.RoundMoney(taxExact)
	totalRounded := baseRounded.Add(taxRounded)

	res.BaseAmount = shared.FormatMoney(baseRounded)
	res.DPPAmount = shared.FormatMoney(dppRounded)
	res.TaxAmount = shared.FormatMoney(taxRounded)
	res.TotalAmount = shared.FormatMoney(totalRounded)
	return res
}

func (s *Service) ListTaxCodes(ctx context.Context, actor *auth.Actor) ([]TaxCode, error) {
	if err := auth.AuthorizeAny(actor, []string{"tax:view", "accounting:view", "sales_orders:view", "purchase_orders:view", "invoices_payments:view", "admin_settings:view"}, ""); err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, tax_kind, treatment, price_inclusive, account_id, party_category, item_category, active, created_at, updated_at
		FROM tax_code
		ORDER BY code ASC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca kode pajak.", err)
	}
	defer rows.Close()

	out := []TaxCode{}
	index := map[string]int{}
	for rows.Next() {
		var tc TaxCode
		if err := rows.Scan(&tc.ID, &tc.Code, &tc.Name, &tc.TaxKind, &tc.Treatment, &tc.PriceInclusive, &tc.AccountID, &tc.PartyCategory, &tc.ItemCategory, &tc.Active, &tc.CreatedAt, &tc.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai kode pajak.", err)
		}
		tc.Rates = []TaxRate{}
		index[tc.ID] = len(out)
		out = append(out, tc)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar kode pajak.", err)
	}

	if len(out) == 0 {
		return out, nil
	}

	rRows, err := s.pool.Query(ctx, `
		SELECT id, tax_code_id, rate_percent::text, dpp_numerator, dpp_denominator, effective_from::text, effective_to::text, legal_basis, verified, note, created_at, updated_at
		FROM tax_rate
		ORDER BY effective_from DESC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca tarif pajak.", err)
	}
	defer rRows.Close()

	for rRows.Next() {
		var r TaxRate
		if err := rRows.Scan(&r.ID, &r.TaxCodeID, &r.RatePercent, &r.DPPNumerator, &r.DPPDenominator, &r.EffectiveFrom, &r.EffectiveTo, &r.LegalBasis, &r.Verified, &r.Note, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai tarif pajak.", err)
		}
		if idx, ok := index[r.TaxCodeID]; ok {
			out[idx].Rates = append(out[idx].Rates, r)
		}
	}
	return out, nil
}

func (s *Service) CreateTaxCode(ctx context.Context, actor *auth.Actor, in CreateTaxCodeInput, meta system.AuditMeta) (*TaxCode, error) {
	if err := auth.AuthorizeAny(actor, []string{"tax:create", "accounting:create"}, ""); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	taxKind := strings.TrimSpace(in.TaxKind)
	if taxKind == "" {
		taxKind = "ppn"
	}
	treatment := strings.TrimSpace(in.Treatment)
	if treatment == "" {
		treatment = "taxable"
	}
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama pajak wajib diisi.")
	}
	if !validTaxTreatments[treatment] {
		return nil, shared.BadRequest("treatment pajak tidak valid.")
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

	var tc TaxCode
	err = tx.QueryRow(ctx, `
		INSERT INTO tax_code (id, code, name, tax_kind, treatment, price_inclusive, account_id, party_category, item_category, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, code, name, tax_kind, treatment, price_inclusive, account_id, party_category, item_category, active, created_at, updated_at
	`, shared.NewID("tax"), code, name, taxKind, treatment, in.PriceInclusive, trimPtr(in.AccountID), trimPtr(in.PartyCategory), trimPtr(in.ItemCategory), active).Scan(
		&tc.ID, &tc.Code, &tc.Name, &tc.TaxKind, &tc.Treatment, &tc.PriceInclusive, &tc.AccountID, &tc.PartyCategory, &tc.ItemCategory, &tc.Active, &tc.CreatedAt, &tc.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode pajak sudah digunakan.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Akun pajak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membuat kode pajak.", err)
	}
	tc.Rates = []TaxRate{}

	if err := system.WriteAuditTx(ctx, tx, actor, "tax_code_create", "tax_code", &tc.ID, nil, nil, tc, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log kode pajak.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan kode pajak.", err)
	}
	return &tc, nil
}

func (s *Service) UpdateTaxCode(ctx context.Context, actor *auth.Actor, id string, in UpdateTaxCodeInput, meta system.AuditMeta) (*TaxCode, error) {
	if err := auth.AuthorizeAny(actor, []string{"tax:create", "accounting:create"}, ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID kode pajak wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before TaxCode
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, tax_kind, treatment, price_inclusive, account_id, party_category, item_category, active, created_at, updated_at
		FROM tax_code
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(
		&before.ID, &before.Code, &before.Name, &before.TaxKind, &before.Treatment, &before.PriceInclusive, &before.AccountID, &before.PartyCategory, &before.ItemCategory, &before.Active, &before.CreatedAt, &before.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kode pajak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca kode pajak.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama pajak tidak boleh kosong.")
		}
		name = v
	}
	taxKind := before.TaxKind
	if in.TaxKind != nil && strings.TrimSpace(*in.TaxKind) != "" {
		taxKind = strings.TrimSpace(*in.TaxKind)
	}
	treatment := before.Treatment
	if in.Treatment != nil {
		v := strings.TrimSpace(*in.Treatment)
		if !validTaxTreatments[v] {
			return nil, shared.BadRequest("treatment pajak tidak valid.")
		}
		treatment = v
	}
	priceInc := before.PriceInclusive
	if in.PriceInclusive != nil {
		priceInc = *in.PriceInclusive
	}
	accountID := before.AccountID
	if in.AccountID != nil {
		accountID = trimPtr(in.AccountID)
	}
	partyCat := before.PartyCategory
	if in.PartyCategory != nil {
		partyCat = trimPtr(in.PartyCategory)
	}
	itemCat := before.ItemCategory
	if in.ItemCategory != nil {
		itemCat = trimPtr(in.ItemCategory)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	var after TaxCode
	err = tx.QueryRow(ctx, `
		UPDATE tax_code
		SET name = $2, tax_kind = $3, treatment = $4, price_inclusive = $5,
		    account_id = $6, party_category = $7, item_category = $8, active = $9, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, tax_kind, treatment, price_inclusive, account_id, party_category, item_category, active, created_at, updated_at
	`, id, name, taxKind, treatment, priceInc, accountID, partyCat, itemCat, active).Scan(
		&after.ID, &after.Code, &after.Name, &after.TaxKind, &after.Treatment, &after.PriceInclusive, &after.AccountID, &after.PartyCategory, &after.ItemCategory, &after.Active, &after.CreatedAt, &after.UpdatedAt,
	)
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Akun pajak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memperbarui kode pajak.", err)
	}
	after.Rates = []TaxRate{}

	if err := system.WriteAuditTx(ctx, tx, actor, "tax_code_update", "tax_code", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log kode pajak.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan kode pajak.", err)
	}
	return &after, nil
}

func (s *Service) AddTaxRate(ctx context.Context, actor *auth.Actor, taxCodeID string, in AddTaxRateInput, meta system.AuditMeta) (*TaxRate, error) {
	if err := auth.AuthorizeAny(actor, []string{"tax:create", "accounting:create"}, ""); err != nil {
		return nil, err
	}
	taxCodeID = strings.TrimSpace(taxCodeID)
	if taxCodeID == "" {
		return nil, shared.BadRequest("ID kode pajak wajib diisi.")
	}
	rateDec, err := shared.ParseRate(in.RatePercent)
	if err != nil {
		return nil, err
	}
	if rateDec.IsNegative() {
		return nil, shared.BadRequest("Tarif pajak tidak boleh negatif.")
	}
	dppNum := in.DPPNumerator
	dppDen := in.DPPDenominator
	if dppNum == 0 {
		dppNum = 1
	}
	if dppDen == 0 {
		dppDen = 1
	}
	if dppNum <= 0 || dppDen <= 0 {
		return nil, shared.BadRequest("Numerator dan denominator DPP harus lebih dari 0.")
	}
	effFrom, err := parseISODate(in.EffectiveFrom, "effectiveFrom")
	if err != nil {
		return nil, err
	}
	var effToPtr *string
	if in.EffectiveTo != nil && strings.TrimSpace(*in.EffectiveTo) != "" {
		effTo, err := parseISODate(*in.EffectiveTo, "effectiveTo")
		if err != nil {
			return nil, err
		}
		if effTo.Before(effFrom) {
			return nil, shared.BadRequest("effectiveTo tidak boleh sebelum effectiveFrom.")
		}
		s := effTo.Format("2006-01-02")
		effToPtr = &s
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tax_code WHERE id = $1)`, taxCodeID).Scan(&exists); err != nil {
		return nil, shared.Internal("Gagal memeriksa kode pajak.", err)
	}
	if !exists {
		return nil, shared.NotFound("Kode pajak tidak ditemukan.")
	}

	var r TaxRate
	err = tx.QueryRow(ctx, `
		INSERT INTO tax_rate (id, tax_code_id, rate_percent, dpp_numerator, dpp_denominator, effective_from, effective_to, legal_basis, verified, note)
		VALUES ($1, $2, $3::numeric, $4, $5, $6::date, $7::date, $8, $9, $10)
		RETURNING id, tax_code_id, rate_percent::text, dpp_numerator, dpp_denominator, effective_from::text, effective_to::text, legal_basis, verified, note, created_at, updated_at
	`, shared.NewID("txr"), taxCodeID, rateDec.StringFixed(4), dppNum, dppDen, effFrom.Format("2006-01-02"), effToPtr, trimPtr(in.LegalBasis), in.Verified, trimPtr(in.Note)).Scan(
		&r.ID, &r.TaxCodeID, &r.RatePercent, &r.DPPNumerator, &r.DPPDenominator, &r.EffectiveFrom, &r.EffectiveTo, &r.LegalBasis, &r.Verified, &r.Note, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Tarif dengan tanggal efektif yang sama sudah ada untuk kode pajak ini.")
		}
		return nil, shared.Internal("Gagal menambah tarif pajak.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "tax_rate_create", "tax_rate", &r.ID, nil, nil, r, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log tarif pajak.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan tarif pajak.", err)
	}
	return &r, nil
}

func (s *Service) CalculateTax(ctx context.Context, actor *auth.Actor, in CalculateTaxInput) (*TaxCalculationResult, error) {
	if err := auth.AuthorizeAny(actor, []string{"tax:view", "accounting:view", "sales_orders:view", "purchase_orders:view", "invoices_payments:view"}, ""); err != nil {
		return nil, err
	}
	amount, err := shared.ParseMoney(in.Amount)
	if err != nil {
		return nil, err
	}
	effDate, err := parseISODate(in.Date, "tanggal efektif")
	if err != nil {
		return nil, err
	}
	effDateStr := effDate.Format("2006-01-02")

	var tcID, tcCode, treatment string
	var tcPriceInc bool
	if strings.TrimSpace(in.TaxCodeID) != "" {
		err = s.pool.QueryRow(ctx, `
			SELECT id, code, treatment, price_inclusive
			FROM tax_code
			WHERE id = $1
		`, strings.TrimSpace(in.TaxCodeID)).Scan(&tcID, &tcCode, &treatment, &tcPriceInc)
	} else if strings.TrimSpace(in.TaxCode) != "" {
		err = s.pool.QueryRow(ctx, `
			SELECT id, code, treatment, price_inclusive
			FROM tax_code
			WHERE code = $1
		`, strings.TrimSpace(in.TaxCode)).Scan(&tcID, &tcCode, &treatment, &tcPriceInc)
	} else {
		return nil, shared.BadRequest("taxCodeId atau taxCode wajib diisi.")
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kode pajak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca kode pajak.", err)
	}

	priceInc := tcPriceInc
	if in.PriceInclusive != nil {
		priceInc = *in.PriceInclusive
	}

	var rateStr string
	var dppNum, dppDen int
	var verified bool
	err = s.pool.QueryRow(ctx, `
		SELECT rate_percent::text, dpp_numerator, dpp_denominator, verified
		FROM tax_rate
		WHERE tax_code_id = $1
		  AND effective_from <= $2::date
		  AND (effective_to IS NULL OR effective_to >= $2::date)
		ORDER BY effective_from DESC
		LIMIT 1
	`, tcID, effDateStr).Scan(&rateStr, &dppNum, &dppDen, &verified)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if treatment == "taxable" {
				return nil, shared.NotFound("Tidak ada tarif pajak efektif pada tanggal " + effDateStr + ".")
			}
			res := ComputeTaxAmount(amount, decimal.Zero, 1, 1, treatment, priceInc)
			res.TaxCode = tcCode
			res.EffectiveDate = effDateStr
			res.Verified = false
			return &res, nil
		}
		return nil, shared.Internal("Gagal membaca tarif pajak efektif.", err)
	}

	rateDec, err := decimal.NewFromString(rateStr)
	if err != nil {
		return nil, shared.Internal("Format tarif pajak di database tidak valid.", err)
	}
	res := ComputeTaxAmount(amount, rateDec, dppNum, dppDen, treatment, priceInc)
	res.TaxCode = tcCode
	res.EffectiveDate = effDateStr
	res.Verified = verified
	return &res, nil
}
