package f6assets

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// CapitalizeInput is the capitalization payload (AST-02).
type CapitalizeInput struct {
	Version         int    `json:"version"`
	PostingDate     string `json:"postingDate"`
	SourceType      string `json:"sourceType"`
	SourceID        string `json:"sourceId"`
	OffsetAccountID string `json:"offsetAccountId"`
}

// TransferInput is the transfer payload (AST-05). Empty target fields keep the current value,
// except department, location and custodian which are set as sent.
type TransferInput struct {
	Version         int    `json:"version"`
	TransferDate    string `json:"transferDate"`
	ToBranchID      string `json:"toBranchId"`
	ToDepartmentID  string `json:"toDepartmentId"`
	ToLocation      string `json:"toLocation"`
	ToCustodianName string `json:"toCustodianName"`
	Reason          string `json:"reason"`
}

// DisposeInput is the disposal payload (AST-06).
type DisposeInput struct {
	Version           int    `json:"version"`
	DisposalDate      string `json:"disposalDate"`
	DisposalType      string `json:"disposalType"`
	ProceedsAmount    string `json:"proceedsAmount"`
	BankAccountID     string `json:"bankAccountId"`
	GainLossAccountID string `json:"gainLossAccountId"`
	Reason            string `json:"reason"`
}

type journalLines []accounting.JournalLineInput

// add appends a signed line: positive amounts debit, negative credit, zero is skipped.
func (l *journalLines) add(accountID, branchID, departmentID, memo string, amount decimal.Decimal) {
	if amount.IsZero() {
		return
	}
	line := accounting.JournalLineInput{AccountID: accountID, BranchID: branchID, DepartmentID: departmentID, Memo: memo}
	if amount.IsPositive() {
		line.Debit = amount
	} else {
		line.Credit = amount.Neg()
	}
	*l = append(*l, line)
}

func post(ctx context.Context, tx pgx.Tx, actor *auth.Actor, branchID, date, sourceType, sourceID, memo string, lines journalLines, meta system.AuditMeta) (string, error) {
	id, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "JE", DefaultPrefix: "JE", BranchID: branchID, PostingDate: date,
		SourceType: sourceType, SourceID: sourceID, Purpose: "post", Memo: memo, Lines: lines,
	}, meta)
	return id, err
}

// action runs fn on a locked asset in one idempotent transaction.
func (s *Service) action(ctx context.Context, actor *auth.Actor, id, scope, key string, request any, meta system.AuditMeta,
	fn func(tx pgx.Tx, a Asset) (reason string, err error)) (Asset, error) {
	var none Asset
	if err := auth.Authorize(actor, permPost, ""); err != nil {
		return none, err
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return none, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	cached, err := claimIdempotency(ctx, tx, actor, strings.TrimSpace(key), scope, []any{id, request})
	if err != nil {
		return none, err
	}
	if cached != nil {
		var out Asset
		if err := json.Unmarshal(cached, &out); err != nil {
			return none, shared.Internal("Data respons idempotency rusak.", err)
		}
		return out, auth.Authorize(actor, permPost, out.BranchID)
	}
	before, err := lockAsset(ctx, tx, actor, id, permPost)
	if err != nil {
		return none, err
	}
	reason, err := fn(tx, before)
	if err != nil {
		return none, err
	}
	// The actor may move the asset only into a branch they can access, so this stays readable.
	after, err := loadAsset(ctx, tx, actor, id, permPost)
	if err != nil {
		return none, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, scope, "fixed_asset", &id, &after.BranchID, before, after, reason, meta); err != nil {
		return none, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := completeIdempotency(ctx, tx, strings.TrimSpace(key), after); err != nil {
		return none, err
	}
	return after, commit(ctx, tx)
}

// checkSource verifies that the vendor bill or journal actually debited the offset
// account and that this debit has not already been capitalized. Returns the stored source id.
func checkSource(ctx context.Context, tx pgx.Tx, a Asset, sourceType, sourceID, offsetID string, cost decimal.Decimal) (string, error) {
	var entryID, stored string
	var err error
	switch sourceType {
	case "direct":
		return "", nil
	case "vendor_bill":
		err = tx.QueryRow(ctx, `
			SELECT je.id, v.id FROM vendor_bill v
			JOIN journal_entry je ON je.source_type = 'vendor_bill' AND je.source_id = v.id AND je.purpose = 'post'
			WHERE v.id = $1 AND v.status <> 'cancelled'`, sourceID).Scan(&entryID, &stored)
	case "journal":
		err = tx.QueryRow(ctx, `
			SELECT je.id, je.id FROM journal_entry je
			WHERE (je.id = $1 OR je.id = (SELECT journal_entry_id FROM journal_draft WHERE id = $1))
			  AND NOT EXISTS (SELECT 1 FROM journal_entry r WHERE r.reverses_id = je.id)`, sourceID).Scan(&entryID, &stored)
	default:
		return "", shared.BadRequest("Sumber kapitalisasi harus vendor_bill, journal, atau direct.")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.BadRequest("Dokumen sumber tidak ditemukan, belum terposting, atau sudah dibatalkan.")
	}
	if err != nil {
		return "", shared.Internal("Gagal memeriksa dokumen sumber.", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "asset-source:"+entryID); err != nil {
		return "", shared.Internal("Gagal mengunci dokumen sumber.", err)
	}
	var debit, used string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(debit), 0)::text FROM journal_line
		WHERE entry_id = $1 AND account_id = $2 AND branch_id = $3`, entryID, offsetID, a.BranchID).Scan(&debit); err != nil {
		return "", shared.Internal("Gagal membaca jurnal sumber.", err)
	}
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(jl.credit), 0)::text FROM fixed_asset f
		JOIN journal_line jl ON jl.entry_id = f.capitalization_journal_id AND jl.account_id = $3
		WHERE f.capitalization_source_type = $1 AND f.capitalization_source_id = $2`, sourceType, stored, offsetID).Scan(&used); err != nil {
		return "", shared.Internal("Gagal memeriksa kapitalisasi sebelumnya.", err)
	}
	if free := dec(debit).Sub(dec(used)); cost.GreaterThan(free) {
		return "", shared.Conflict("Nilai aset melebihi debit dokumen sumber pada akun lawan yang belum dikapitalisasi (tersisa " + shared.FormatMoney(free) + ").")
	}
	return stored, nil
}

// Capitalize posts Dr fixed asset / Cr source account and activates the asset (AST-02).
func (s *Service) Capitalize(ctx context.Context, actor *auth.Actor, id string, in CapitalizeInput, key string, meta system.AuditMeta) (Asset, error) {
	return s.action(ctx, actor, id, "fixed_asset_capitalize", key, in, meta, func(tx pgx.Tx, a Asset) (string, error) {
		if a.Status != "draft" {
			return "", shared.Conflict("Aset sudah dikapitalisasi.")
		}
		if err := checkVersion(in.Version, a.Version); err != nil {
			return "", err
		}
		date, err := parseDate(in.PostingDate, "Tanggal posting")
		if err != nil {
			return "", err
		}
		if in.PostingDate < a.AcquisitionDate {
			return "", shared.BadRequest("Tanggal posting tidak boleh sebelum tanggal perolehan.")
		}
		cat, err := getCategory(ctx, tx, a.CategoryID)
		if err != nil {
			return "", err
		}
		offset, err := leafAccount(ctx, tx, in.OffsetAccountID, "Akun lawan")
		if err != nil {
			return "", err
		}
		if offset.id == cat.AssetAccountID || accounting.IsPartyRequiredAccountType(offset.accountType) ||
			offset.accountType == "stock" || offset.accountType == "accumulated_depreciation" {
			return "", shared.BadRequest("Akun lawan tidak boleh akun aset itu sendiri, piutang/utang, persediaan, atau akumulasi.")
		}
		sourceType := strings.TrimSpace(in.SourceType)
		if sourceType == "" {
			sourceType = "direct"
		}
		cost := dec(a.AcquisitionCost)
		sourceID, err := checkSource(ctx, tx, a, sourceType, strings.TrimSpace(in.SourceID), offset.id, cost)
		if err != nil {
			return "", err
		}
		memo := "Kapitalisasi aset " + a.Code + " " + a.Name
		lines := journalLines{}
		lines.add(cat.AssetAccountID, a.BranchID, a.DepartmentID, memo, cost)
		lines.add(offset.id, a.BranchID, a.DepartmentID, memo, cost.Neg())
		journalID, err := post(ctx, tx, actor, a.BranchID, in.PostingDate, "fixed_asset_capitalization", a.ID, memo, lines, meta)
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE fixed_asset SET status='active', capitalized_at=($2::date)::timestamp AT TIME ZONE 'UTC',
				capitalization_source_type=$3, capitalization_source_id=$4, capitalization_journal_id=$5,
				version=version+1, updated_at=now()
			WHERE id=$1`, a.ID, date, sourceType, nilIfEmpty(sourceID), journalID); err != nil {
			return "", shared.Internal("Gagal mengaktifkan aset.", err)
		}
		return memo, nil
	})
}

// notBeforeLastDepreciation keeps transfers and disposals chronological with the depreciation book.
func notBeforeLastDepreciation(ctx context.Context, tx pgx.Tx, a Asset, date string) error {
	var last string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(period), '') FROM asset_depreciation_entry WHERE asset_id = $1 AND book = 'commercial'`, a.ID).Scan(&last); err != nil {
		return shared.Internal("Gagal membaca riwayat penyusutan.", err)
	}
	if date < a.CapitalizationDate || date[:7] < last {
		return shared.BadRequest("Tanggal tidak boleh sebelum kapitalisasi atau periode penyusutan terakhir.")
	}
	return nil
}

// Transfer moves an asset. A branch change posts both sides through the inter-branch account (AST-05).
func (s *Service) Transfer(ctx context.Context, actor *auth.Actor, id string, in TransferInput, key string, meta system.AuditMeta) (Asset, error) {
	return s.action(ctx, actor, id, "fixed_asset_transfer", key, in, meta, func(tx pgx.Tx, a Asset) (string, error) {
		if a.Status != "active" {
			return "", shared.Conflict("Hanya aset aktif yang dapat ditransfer.")
		}
		if err := checkVersion(in.Version, a.Version); err != nil {
			return "", err
		}
		date, err := parseDate(in.TransferDate, "Tanggal transfer")
		if err != nil {
			return "", err
		}
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			return "", shared.BadRequest("Alasan transfer wajib diisi.")
		}
		to := strings.TrimSpace(in.ToBranchID)
		if to == "" {
			to = a.BranchID
		}
		if err := auth.Authorize(actor, permPost, to); err != nil {
			return "", err
		}
		dept := strings.TrimSpace(in.ToDepartmentID)
		if err := checkDepartment(ctx, tx, dept); err != nil {
			return "", err
		}
		location, custodian := strings.TrimSpace(in.ToLocation), strings.TrimSpace(in.ToCustodianName)
		if to == a.BranchID && dept == a.DepartmentID && location == a.Location && custodian == a.CustodianName {
			return "", shared.BadRequest("Tidak ada perubahan untuk ditransfer.")
		}
		if err := notBeforeLastDepreciation(ctx, tx, a, in.TransferDate); err != nil {
			return "", err
		}
		// Even without a journal, a transfer may not be dated into a locked period.
		if _, err := system.RequireOpenPeriodTx(ctx, tx, in.TransferDate); err != nil {
			return "", err
		}
		transferID := shared.NewID("atr")
		if _, err := tx.Exec(ctx, `
			INSERT INTO asset_transfer (id, asset_id, transfer_date, from_branch_id, to_branch_id, from_department_id, to_department_id,
				from_location, to_location, from_custodian, to_custodian, reason, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			transferID, a.ID, date, a.BranchID, to, nilIfEmpty(a.DepartmentID), nilIfEmpty(dept),
			a.Location, location, a.CustodianName, custodian, reason, actor.ID); err != nil {
			return "", shared.Internal("Gagal menyimpan transfer aset.", err)
		}
		if to != a.BranchID {
			cat, err := getCategory(ctx, tx, a.CategoryID)
			if err != nil {
				return "", err
			}
			var interbranch string
			err = tx.QueryRow(ctx, `SELECT id FROM account WHERE account_type='interbranch' AND active AND NOT frozen AND NOT is_group ORDER BY code LIMIT 1`).Scan(&interbranch)
			if errors.Is(err, pgx.ErrNoRows) {
				return "", shared.Conflict("Akun Rekening Antar Cabang belum tersedia di daftar akun.")
			}
			if err != nil {
				return "", shared.Internal("Gagal membaca akun antar cabang.", err)
			}
			cost, accum := dec(a.AcquisitionCost), dec(a.AccumulatedDepreciation)
			memo := "Transfer aset " + a.Code + " antar cabang"
			lines := journalLines{}
			lines.add(cat.AssetAccountID, a.BranchID, a.DepartmentID, memo, cost.Neg())
			lines.add(cat.AccumDepAccountID, a.BranchID, a.DepartmentID, memo, accum)
			lines.add(interbranch, a.BranchID, "", memo, cost.Sub(accum))
			lines.add(cat.AssetAccountID, to, dept, memo, cost)
			lines.add(cat.AccumDepAccountID, to, dept, memo, accum.Neg())
			lines.add(interbranch, to, "", memo, accum.Sub(cost))
			if _, err := post(ctx, tx, actor, a.BranchID, in.TransferDate, "fixed_asset_transfer", transferID, memo, lines, meta); err != nil {
				return "", err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE fixed_asset SET branch_id=$2, department_id=$3, location=$4, custodian_name=$5, version=version+1, updated_at=now()
			WHERE id=$1`, a.ID, to, nilIfEmpty(dept), location, custodian); err != nil {
			return "", shared.Internal("Gagal memindahkan aset.", err)
		}
		return reason, nil
	})
}

// Dispose removes cost and accumulated depreciation and books proceeds plus gain or loss (AST-06).
func (s *Service) Dispose(ctx context.Context, actor *auth.Actor, id string, in DisposeInput, key string, meta system.AuditMeta) (Asset, error) {
	return s.action(ctx, actor, id, "fixed_asset_dispose", key, in, meta, func(tx pgx.Tx, a Asset) (string, error) {
		if a.Status != "active" {
			return "", shared.Conflict("Hanya aset aktif yang dapat dilepas.")
		}
		if err := checkVersion(in.Version, a.Version); err != nil {
			return "", err
		}
		date, err := parseDate(in.DisposalDate, "Tanggal pelepasan")
		if err != nil {
			return "", err
		}
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			return "", shared.BadRequest("Alasan pelepasan wajib diisi.")
		}
		proceeds := decimal.Zero
		if strings.TrimSpace(in.ProceedsAmount) != "" {
			if proceeds, err = shared.ParseMoney(in.ProceedsAmount); err != nil {
				return "", err
			}
		}
		switch {
		case in.DisposalType != "sale" && in.DisposalType != "scrap":
			return "", shared.BadRequest("Jenis pelepasan harus sale atau scrap.")
		case in.DisposalType == "sale" && !proceeds.IsPositive():
			return "", shared.BadRequest("Hasil penjualan harus lebih dari 0.")
		case in.DisposalType == "scrap" && !proceeds.IsZero():
			return "", shared.BadRequest("Aset yang dibuang tidak boleh punya hasil penjualan.")
		}
		if err := notBeforeLastDepreciation(ctx, tx, a, in.DisposalDate); err != nil {
			return "", err
		}
		cat, err := getCategory(ctx, tx, a.CategoryID)
		if err != nil {
			return "", err
		}
		cost, accum := dec(a.AcquisitionCost), dec(a.AccumulatedDepreciation)
		gain := proceeds.Sub(cost.Sub(accum))
		memo := "Pelepasan aset " + a.Code + " " + a.Name
		lines := journalLines{}
		lines.add(cat.AccumDepAccountID, a.BranchID, a.DepartmentID, memo, accum)
		if proceeds.IsPositive() {
			var cashAccount, bankBranch string
			err := tx.QueryRow(ctx, `SELECT account_id, branch_id FROM bank_account WHERE id = $1 AND active`, strings.TrimSpace(in.BankAccountID)).
				Scan(&cashAccount, &bankBranch)
			if errors.Is(err, pgx.ErrNoRows) {
				return "", shared.BadRequest("Rekening kas/bank penerima wajib dipilih.")
			}
			if err != nil {
				return "", shared.Internal("Gagal membaca rekening kas/bank.", err)
			}
			if bankBranch != a.BranchID {
				return "", shared.BadRequest("Rekening kas/bank harus milik cabang aset.")
			}
			lines.add(cashAccount, a.BranchID, "", memo, proceeds)
		}
		if !gain.IsZero() {
			accountID := strings.TrimSpace(in.GainLossAccountID)
			if accountID == "" {
				_ = tx.QueryRow(ctx, `SELECT account_id FROM account_mapping WHERE scope_type='transaction' AND scope_key='assets' AND mapping_key='gain_loss_disposal'`).Scan(&accountID)
			}
			acc, err := leafAccount(ctx, tx, accountID, "Akun laba/rugi pelepasan")
			if err != nil {
				return "", err
			}
			if acc.rootType != "income" && acc.rootType != "expense" {
				return "", shared.BadRequest("Akun laba/rugi pelepasan harus akun pendapatan atau beban.")
			}
			lines.add(acc.id, a.BranchID, a.DepartmentID, memo, gain.Neg())
		}
		lines.add(cat.AssetAccountID, a.BranchID, a.DepartmentID, memo, cost.Neg())
		journalID, err := post(ctx, tx, actor, a.BranchID, in.DisposalDate, "fixed_asset_disposal", a.ID, memo, lines, meta)
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE fixed_asset SET status='disposed', disposed_at=$2, disposal_type=$3, disposal_proceeds=$4::numeric,
				disposal_gain_loss=$5::numeric, disposal_journal_id=$6, version=version+1, updated_at=now()
			WHERE id=$1`, a.ID, date, in.DisposalType, shared.FormatMoney(proceeds), shared.FormatMoney(gain), journalID); err != nil {
			return "", shared.Internal("Gagal menandai aset dilepas.", err)
		}
		return reason, nil
	})
}
