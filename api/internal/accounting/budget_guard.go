package accounting

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

// enforceBudgetsTx menolak posting yang membuat realisasi akun beban/aset melewati
// anggaran bermode "block" (FIN-16). Pembalikan, saldo awal, dan jurnal penutup dilewati.
// Baris anggaran dikunci agar posting bersamaan tidak sama-sama lolos.
func enforceBudgetsTx(ctx context.Context, tx pgx.Tx, in PostJournalInput) error {
	if in.IsClosing || in.IsOpening || in.ReversesID != "" || in.Purpose == "reverse" {
		return nil
	}
	accountIDs := []string{}
	for _, l := range in.Lines {
		if l.Debit.IsPositive() {
			accountIDs = append(accountIDs, strings.TrimSpace(l.AccountID))
		}
	}
	if len(accountIDs) == 0 {
		return nil
	}
	sort.Strings(accountIDs)

	type guard struct {
		code, name, accountID, start, end, annual string
		branchID, deptID, projectID               string
		monthly                                   *string
	}
	rows, err := tx.Query(ctx, `
		SELECT b.code, b.name, b.account_id, fy.start_date::text, fy.end_date::text, b.annual_amount::text,
		       COALESCE(b.branch_id, ''), COALESCE(b.department_id, ''), COALESCE(b.project_id, ''),
		       b.monthly_amounts ->> to_char($2::date, 'YYYY-MM')
		FROM budget b
		JOIN fiscal_year fy ON fy.id = b.fiscal_year_id
		JOIN account a ON a.id = b.account_id
		WHERE b.active AND b.control_mode = 'block' AND b.account_id = ANY($1)
		  AND a.root_type IN ('expense', 'asset')
		  AND $2::date BETWEEN fy.start_date AND fy.end_date
		ORDER BY b.id
		FOR UPDATE OF b
	`, accountIDs, in.PostingDate)
	if err != nil {
		return shared.Internal("Gagal memeriksa anggaran.", err)
	}
	guards := []guard{}
	for rows.Next() {
		var g guard
		if err := rows.Scan(&g.code, &g.name, &g.accountID, &g.start, &g.end, &g.annual,
			&g.branchID, &g.deptID, &g.projectID, &g.monthly); err != nil {
			rows.Close()
			return shared.Internal("Gagal membaca anggaran.", err)
		}
		guards = append(guards, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return shared.Internal("Gagal membaca anggaran.", err)
	}

	for _, g := range guards {
		added := decimal.Zero
		for _, l := range in.Lines {
			if strings.TrimSpace(l.AccountID) != g.accountID ||
				(g.branchID != "" && strings.TrimSpace(l.BranchID) != g.branchID) ||
				(g.deptID != "" && strings.TrimSpace(l.DepartmentID) != g.deptID) ||
				(g.projectID != "" && strings.TrimSpace(l.ProjectID) != g.projectID) {
				continue
			}
			added = added.Add(l.Debit).Sub(l.Credit)
		}
		if !added.IsPositive() {
			continue
		}
		var yearStr, monthStr string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text,
			       COALESCE(sum(jl.debit - jl.credit) FILTER (
			           WHERE to_char(je.posting_date, 'YYYY-MM') = to_char($7::date, 'YYYY-MM')), 0)::text
			FROM journal_line jl
			JOIN journal_entry je ON je.id = jl.entry_id
			WHERE jl.account_id = $1 AND je.posting_date BETWEEN $2::date AND $3::date
			  AND NOT je.is_closing AND NOT je.is_opening
			  AND ($4 = '' OR jl.branch_id = $4)
			  AND ($5 = '' OR jl.department_id = $5)
			  AND ($6 = '' OR jl.project_id = $6)
		`, g.accountID, g.start, g.end, g.branchID, g.deptID, g.projectID, in.PostingDate).Scan(&yearStr, &monthStr); err != nil {
			return shared.Internal("Gagal menghitung realisasi anggaran.", err)
		}
		check := func(actualStr, limitStr, scope string) error {
			actual, err := decimal.NewFromString(actualStr)
			if err != nil {
				return shared.Internal("Realisasi anggaran tidak valid.", err)
			}
			limit, err := decimal.NewFromString(limitStr)
			if err != nil {
				return shared.Internal("Nilai anggaran tidak valid.", err)
			}
			if actual.Add(added).GreaterThan(limit) {
				return shared.Conflict(fmt.Sprintf(
					"Melebihi anggaran %s %s (%s): anggaran %s, realisasi %s, tambahan %s.",
					scope, g.code, g.name, shared.FormatMoney(limit), shared.FormatMoney(actual), shared.FormatMoney(added)))
			}
			return nil
		}
		if err := check(yearStr, g.annual, "tahunan"); err != nil {
			return err
		}
		if g.monthly != nil {
			if err := check(monthStr, *g.monthly, "bulanan"); err != nil {
				return err
			}
		}
	}
	return nil
}
