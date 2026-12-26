// Package delegation menentukan apakah seseorang boleh memutuskan persetujuan
// atas nama orang lain (APR-05). Paket daun: dipakai jalur keputusan approval.
package delegation

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// TodaySQL adalah tanggal hari ini menurut zona waktu aplikasi.
const TodaySQL = `(now() AT TIME ZONE COALESCE((SELECT value #>> '{}' FROM system_setting WHERE key = 'timezone'), 'Asia/Jakarta'))::date`

// Querier dipenuhi pgx.Tx dan pgxpool.Pool.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Grant adalah delegasi yang memberi wewenang untuk satu keputusan.
type Grant struct {
	DelegationID string
	DelegatorID  string
}

// Find mencari delegasi aktif hari ini untuk delegate. Delegator harus masih aktif,
// masih memegang peran dan cabang yang diminta, dan bukan pembuat permintaan (AC-10),
// sehingga wewenang penerima tidak pernah melebihi wewenang pemberi. Delegasi tidak
// berantai: hanya peran milik delegator sendiri yang dihitung. Mengembalikan nil bila
// tidak ada.
func Find(ctx context.Context, q Querier, delegateID, roleID, branchID, requesterID string) (*Grant, error) {
	var g Grant
	err := q.QueryRow(ctx, `
		SELECT d.id, d.delegator_id
		FROM approval_delegation d
		JOIN app_user u ON u.id = d.delegator_id AND u.active
		JOIN user_role ur ON ur.user_id = d.delegator_id AND ur.role_id = $2
		JOIN user_branch ub ON ub.user_id = d.delegator_id AND ub.branch_id = $3
		WHERE d.delegate_id = $1 AND d.active AND d.delegator_id <> $4
		  AND `+TodaySQL+` BETWEEN d.start_date AND d.end_date
		ORDER BY d.end_date, d.id
		LIMIT 1
		FOR SHARE OF d
	`, delegateID, roleID, branchID, requesterID).Scan(&g.DelegationID, &g.DelegatorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}
