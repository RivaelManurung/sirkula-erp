package f5pos

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Service implements Point of Sale domain operations (POS-01..POS-07).
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a new f5pos Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func nullIfEmpty(s string) *string {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

func trimPtr(p *string) *string {
	if p == nil {
		return nil
	}
	return nullIfEmpty(*p)
}

func todayUTC() string {
	return shared.TodayDate(shared.DefaultTimezone)
}

func hashRequest(parts ...string) string {
	h := sha256.New()
	for i, p := range parts {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) requireOpenPeriodTx(ctx context.Context, tx pgx.Tx, postingDate string) (string, error) {
	return system.RequireOpenPeriodTx(ctx, tx, postingDate)
}

func (s *Service) nextDocNumberTx(ctx context.Context, tx pgx.Tx, docType, branchID, postingDate, defaultPrefix string) (string, error) {
	return accounting.NextDocNumberTx(ctx, tx, docType, branchID, postingDate, defaultPrefix)
}

type idempotencyRecord struct {
	RequestHash  string
	Status       string
	ResponseCode int
	ResponseBody json.RawMessage
}

func (s *Service) checkIdempotencyTx(ctx context.Context, tx pgx.Tx, key, scope, requestHash string) (*idempotencyRecord, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	var rec idempotencyRecord
	err := tx.QueryRow(ctx, `
		SELECT request_hash, status, COALESCE(response_code, 0), response_body
		FROM idempotency_key
		WHERE key = $1 AND scope = $2
		FOR UPDATE
	`, key, scope).Scan(&rec.RequestHash, &rec.Status, &rec.ResponseCode, &rec.ResponseBody)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, shared.Internal("Gagal memeriksa idempotency key.", err)
	}
	if rec.RequestHash != requestHash {
		return nil, shared.Conflict("Idempotency-Key sudah digunakan dengan parameter berbeda.")
	}
	return &rec, nil
}

func (s *Service) saveIdempotencyTx(ctx context.Context, tx pgx.Tx, key, scope, actorID, requestHash string, responseCode int, body any) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	b, err := json.Marshal(body)
	if err != nil {
		return shared.Internal("Gagal menyimpan respons idempotency.", err)
	}
	var actorPtr *string
	if strings.TrimSpace(actorID) != "" {
		a := strings.TrimSpace(actorID)
		actorPtr = &a
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO idempotency_key (key, scope, actor_id, request_hash, status, response_code, response_body, expires_at)
		VALUES ($1, $2, $3, $4, 'completed', $5, $6::jsonb, now() + interval '7 days')
		ON CONFLICT (key) DO UPDATE SET
			status = 'completed',
			response_code = EXCLUDED.response_code,
			response_body = EXCLUDED.response_body
	`, key, scope, actorPtr, requestHash, responseCode, string(b))
	if err != nil {
		return shared.Internal("Gagal mencatat idempotency key.", err)
	}
	return nil
}

func resolveMappedAccountTx(ctx context.Context, tx pgx.Tx, scopeKeys []string, mappingKeys []string, fallbackTypes []string, label string) (string, error) {
	if len(scopeKeys) > 0 && len(mappingKeys) > 0 {
		var acctID string
		err := tx.QueryRow(ctx, `
			SELECT account_id
			FROM account_mapping
			WHERE scope_type = 'transaction'
			  AND scope_key = ANY($1)
			  AND mapping_key = ANY($2)
			LIMIT 1
		`, scopeKeys, mappingKeys).Scan(&acctID)
		if err == nil && acctID != "" {
			return acctID, nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal membaca pemetaan akun "+label+".", err)
		}
	}
	for _, t := range fallbackTypes {
		var acctID string
		err := tx.QueryRow(ctx, `
			SELECT id FROM account
			WHERE account_type = $1 AND is_group = false AND active = true AND frozen = false
			ORDER BY code ASC
			LIMIT 1
		`, t).Scan(&acctID)
		if err == nil && acctID != "" {
			return acctID, nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal mencari akun "+label+".", err)
		}
	}
	return "", shared.BadRequest("Akun " + label + " belum dikonfigurasi.")
}

func resolveSalesRevenueAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	return resolveMappedAccountTx(ctx, tx,
		[]string{"pos", "sales"},
		[]string{"sales_revenue", "revenue", "sales_account"},
		[]string{"income", "revenue"},
		"pendapatan penjualan",
	)
}

func resolveCOGSAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	return resolveMappedAccountTx(ctx, tx,
		[]string{"pos", "sales", "inventory"},
		[]string{"cogs", "cogs_account", "hpp"},
		[]string{"cogs", "expense"},
		"HPP",
	)
}

func resolveMDRExpenseAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	return resolveMappedAccountTx(ctx, tx,
		[]string{"pos", "sales"},
		[]string{"mdr_expense", "bank_fee", "payment_fee"},
		[]string{"expense"},
		"biaya MDR",
	)
}

func resolveCashVarianceAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	return resolveMappedAccountTx(ctx, tx,
		[]string{"pos", "inventory"},
		[]string{"cash_variance", "variance_account", "adjustment_account"},
		[]string{"rounding", "expense"},
		"selisih kas",
	)
}

func resolveTaxAccountTx(ctx context.Context, tx pgx.Tx, taxCodeID string) (string, error) {
	var acctID *string
	err := tx.QueryRow(ctx, `SELECT account_id FROM tax_code WHERE id = $1`, taxCodeID).Scan(&acctID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", shared.NotFound("Kode pajak tidak ditemukan.")
		}
		return "", shared.Internal("Gagal membaca akun pajak.", err)
	}
	if acctID != nil && *acctID != "" {
		return *acctID, nil
	}
	return resolveMappedAccountTx(ctx, tx,
		[]string{"tax", "sales"},
		[]string{"output_ppn", "tax_payable", "ppn_keluaran"},
		[]string{"tax_output", "liability"},
		"pajak keluaran",
	)
}

func resolveBankGLAccountTx(ctx context.Context, tx pgx.Tx, bankAccountID *string, branchID string) (string, error) {
	if bankAccountID != nil && strings.TrimSpace(*bankAccountID) != "" {
		var acctID string
		var baBranch string
		var active bool
		err := tx.QueryRow(ctx, `
			SELECT account_id, branch_id, active
			FROM bank_account
			WHERE id = $1
		`, strings.TrimSpace(*bankAccountID)).Scan(&acctID, &baBranch, &active)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", shared.NotFound("Akun bank tidak ditemukan.")
			}
			return "", shared.Internal("Gagal membaca akun bank.", err)
		}
		if !active {
			return "", shared.BadRequest("Akun bank tidak aktif.")
		}
		if baBranch != branchID {
			return "", shared.BadRequest("Akun bank bukan milik cabang transaksi.")
		}
		return acctID, nil
	}
	// Fallback to first active bank account in branch.
	var acctID string
	err := tx.QueryRow(ctx, `
		SELECT account_id
		FROM bank_account
		WHERE branch_id = $1 AND active = true
		ORDER BY code ASC
		LIMIT 1
	`, branchID).Scan(&acctID)
	if err == nil && acctID != "" {
		return acctID, nil
	}
	return resolveMappedAccountTx(ctx, tx,
		[]string{"pos", "cash_bank"},
		[]string{"bank_account", "default_bank"},
		[]string{"bank", "cash"},
		"bank penerimaan POS",
	)
}

func resolveUOMFactorTx(ctx context.Context, tx pgx.Tx, itemID, uomID string) (decimal.Decimal, error) {
	var baseUOMID string
	err := tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1`, itemID).Scan(&baseUOMID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.NotFound("Barang tidak ditemukan.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca satuan dasar barang.", err)
	}
	if uomID == "" || uomID == baseUOMID {
		return decimal.NewFromInt(1), nil
	}
	var factorStr string
	err = tx.QueryRow(ctx, `
		SELECT conversion_factor::text
		FROM item_uom
		WHERE item_id = $1 AND uom_id = $2
	`, itemID, uomID).Scan(&factorStr)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return decimal.Zero, shared.BadRequest("Konversi satuan belum diatur untuk barang ini.")
		}
		return decimal.Zero, shared.Internal("Gagal membaca konversi satuan.", err)
	}
	f, err := decimal.NewFromString(factorStr)
	if err != nil || !f.IsPositive() {
		return decimal.Zero, shared.BadRequest("Faktor konversi satuan tidak valid.")
	}
	return f, nil
}

type taxRateInfo struct {
	Treatment      string
	PriceInclusive bool
	RatePercent    decimal.Decimal
	DPPNum         int64
	DPPDen         int64
}

func resolveTaxRateTx(ctx context.Context, tx pgx.Tx, taxCodeID, docDate string) (*taxRateInfo, error) {
	var info taxRateInfo
	err := tx.QueryRow(ctx, `
		SELECT treatment, price_inclusive
		FROM tax_code
		WHERE id = $1 AND active = true
	`, taxCodeID).Scan(&info.Treatment, &info.PriceInclusive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kode pajak tidak ditemukan atau tidak aktif.")
		}
		return nil, shared.Internal("Gagal membaca kode pajak.", err)
	}
	if info.Treatment != "taxable" {
		info.RatePercent = decimal.Zero
		info.DPPNum = 1
		info.DPPDen = 1
		return &info, nil
	}
	var rateStr string
	err = tx.QueryRow(ctx, `
		SELECT rate_percent::text, dpp_numerator, dpp_denominator
		FROM tax_rate
		WHERE tax_code_id = $1
		  AND effective_from <= $2::date
		  AND (effective_to IS NULL OR effective_to >= $2::date)
		ORDER BY effective_from DESC
		LIMIT 1
	`, taxCodeID, docDate).Scan(&rateStr, &info.DPPNum, &info.DPPDen)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.BadRequest("Tarif pajak efektif tidak ditemukan untuk tanggal " + docDate + ".")
		}
		return nil, shared.Internal("Gagal membaca tarif pajak.", err)
	}
	rate, err := decimal.NewFromString(rateStr)
	if err != nil {
		return nil, shared.Internal("Format tarif pajak tidak valid.", err)
	}
	info.RatePercent = rate
	return &info, nil
}

func maxPOSDiscountPercentTx(ctx context.Context, tx pgx.Tx, asOfDate string) (*decimal.Decimal, error) {
	// C-09: baca pos.defaults JSON (maxDiscountPercent) atau kunci lama max_discount_percent.
	var raw []byte
	err := tx.QueryRow(ctx, `
		SELECT value
		FROM app_config
		WHERE category = 'pos'
		  AND key IN ('pos.defaults', 'max_discount_percent')
		  AND effective_from <= $1::date
		  AND (effective_to IS NULL OR effective_to >= $1::date)
		ORDER BY CASE WHEN key = 'pos.defaults' THEN 0 ELSE 1 END, effective_from DESC
		LIMIT 1
	`, asOfDate).Scan(&raw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, shared.Internal("Gagal membaca konfigurasi diskon maksimum POS.", err)
	}
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") {
		var cfg map[string]any
		if err := json.Unmarshal(raw, &cfg); err == nil {
			if v, ok := cfg["maxDiscountPercent"]; ok && v != nil {
				valStr := strings.TrimSpace(fmt.Sprintf("%v", v))
				if valStr != "" && valStr != "null" {
					d, err := decimal.NewFromString(valStr)
					if err != nil {
						return nil, shared.Internal("Nilai konfigurasi pos.defaults.maxDiscountPercent tidak valid.", err)
					}
					return &d, nil
				}
			}
		}
		return nil, nil
	}
	valStr := strings.Trim(trimmed, `"`)
	if valStr == "" || valStr == "null" {
		return nil, nil
	}
	d, err := decimal.NewFromString(valStr)
	if err != nil {
		return nil, shared.Internal("Nilai konfigurasi max_discount_percent tidak valid.", err)
	}
	return &d, nil
}

func computeLineTax(netAmount decimal.Decimal, info *taxRateInfo) (taxAmount, lineTotal decimal.Decimal) {
	if info == nil || info.Treatment != "taxable" || info.RatePercent.IsZero() {
		return decimal.Zero, shared.RoundMoney(netAmount)
	}
	hundred := decimal.NewFromInt(100)
	effRate := info.RatePercent.Mul(decimal.NewFromInt(info.DPPNum)).DivRound(decimal.NewFromInt(info.DPPDen).Mul(hundred), 10)
	if info.PriceInclusive {
		dpp := netAmount.DivRound(decimal.NewFromInt(1).Add(effRate), 10)
		tax := shared.RoundMoney(netAmount.Sub(dpp))
		return tax, shared.RoundMoney(netAmount)
	}
	tax := shared.RoundMoney(netAmount.Mul(effRate))
	return tax, shared.RoundMoney(netAmount.Add(tax))
}
