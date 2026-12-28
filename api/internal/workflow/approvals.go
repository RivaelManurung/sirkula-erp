package workflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
	"sirkula/api/internal/workflow/delegation"
)

const maxBulk = 100

type BulkInput struct {
	DocType  string   `json:"docType"`
	IDs      []string `json:"ids"`
	Decision string   `json:"decision"`
	Reason   string   `json:"reason"`
}

type BulkItem struct {
	ID        string  `json:"id"`
	DocNumber *string `json:"docNumber"`
	Amount    string  `json:"amount,omitempty"`
	OK        bool    `json:"ok"`
	Message   string  `json:"message"`
}

type BulkResult struct {
	DocType      string     `json:"docType"`
	Decision     string     `json:"decision"`
	TotalAmount  string     `json:"totalAmount,omitempty"`
	SuccessCount int        `json:"successCount"`
	FailedCount  int        `json:"failedCount"`
	Results      []BulkItem `json:"results"`
}

// BulkDecide memutuskan beberapa permintaan berjenis sama. Tiap permintaan lewat
// jalur keputusan tunggal (transaksi sendiri) sehingga AC-10, peran, cabang, dan
// delegasi diperiksa per item. totalAmount hanya menjumlah yang berhasil.
func (s *Service) BulkDecide(ctx context.Context, actor *auth.Actor, in BulkInput, meta system.AuditMeta) (*BulkResult, error) {
	if err := requireUser(actor); err != nil {
		return nil, err
	}
	in.DocType = strings.TrimSpace(in.DocType)
	if in.Decision != "setujui" && in.Decision != "tolak" {
		return nil, shared.BadRequest("Keputusan massal hanya setujui atau tolak.")
	}
	if in.Decision == "tolak" && strings.TrimSpace(in.Reason) == "" {
		return nil, shared.BadRequest("Alasan wajib diisi untuk menolak.")
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range in.IDs {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if in.DocType == "" || len(ids) == 0 {
		return nil, shared.BadRequest("Jenis dokumen dan pilihan persetujuan wajib diisi.")
	}
	if len(ids) > maxBulk {
		return nil, shared.BadRequest(fmt.Sprintf("Maksimal %d persetujuan sekali proses.", maxBulk))
	}

	type target struct {
		item     BulkItem
		docType  string
		branchID string
		maxLevel int
	}
	targets := map[string]target{}
	rows, err := s.pool.Query(ctx, `SELECT id, doc_type, doc_number, amount::text, branch_id, max_level FROM approval_request WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
	}
	defer rows.Close()
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.item.ID, &t.docType, &t.item.DocNumber, &t.item.Amount, &t.branchID, &t.maxLevel); err != nil {
			return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
		}
		targets[t.item.ID] = t
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
	}
	// Periksa seluruh pilihan dulu: campuran jenis ditolak sebelum ada yang diputuskan.
	for _, id := range ids {
		t, ok := targets[id]
		if !ok {
			return nil, shared.BadRequest("Salah satu permintaan persetujuan tidak ditemukan.")
		}
		if t.docType != in.DocType {
			return nil, shared.BadRequest("Persetujuan massal hanya untuk satu jenis dokumen.")
		}
	}

	out := &BulkResult{DocType: in.DocType, Decision: in.Decision, Results: []BulkItem{}}
	total := decimal.Zero
	purchase := in.DocType == "purchase_order" || in.DocType == "purchase_request"
	hidePurchaseCost := purchase && actor.ShouldHideCost("purchase_orders:view")
	for _, id := range ids {
		t := targets[id]
		item := t.item
		canRead := !purchase || actor.HasBranchFor("purchase_orders:view", t.branchID)
		if !actor.HasBranch(t.branchID) {
			item.DocNumber, item.Amount = nil, "0.00"
			item.Message = "Anda tidak memiliki akses ke cabang ini."
		} else if t.maxLevel > 1 {
			item.Message = "Persetujuan berjenjang diputuskan satu per satu."
		} else if _, err := s.purchasing.DecideApproval(ctx, actor, id, in.Decision, in.Reason, meta); err != nil {
			item.Message = "Gagal diproses."
			if app := shared.AsAppError(err); app != nil {
				item.Message = app.Message
			}
		} else {
			item.OK = true
			item.Message = "Berhasil"
		}
		if item.OK {
			out.SuccessCount++
			amount, err := decimal.NewFromString(item.Amount)
			if err != nil {
				return nil, shared.Internal("Nilai persetujuan tidak valid.", err)
			}
			if canRead {
				total = total.Add(amount)
			}
		} else {
			out.FailedCount++
		}
		if !canRead {
			item.DocNumber = nil
		}
		if hidePurchaseCost || !canRead {
			item.Amount = ""
		}
		out.Results = append(out.Results, item)
	}
	if !hidePurchaseCost {
		out.TotalAmount = shared.FormatMoney(total)
	}
	return out, nil
}

// Overdue adalah permintaan persetujuan yang melewati batas waktu tunggu.
type Overdue struct {
	ID            string  `json:"id"`
	DocType       string  `json:"docType"`
	DocNumber     *string `json:"docNumber"`
	BranchName    string  `json:"branchName"`
	Amount        string  `json:"amount,omitempty"`
	RequiredRole  string  `json:"requiredRole"`
	RequesterName string  `json:"requesterName"`
	RequestedAt   string  `json:"requestedAt"`
	HoursWaiting  int     `json:"hoursWaiting"`

	branchID, roleID, requestedBy string
}

func authorizeOverdue(actor *auth.Actor) error {
	return auth.AuthorizeAny(actor, []string{"admin_settings:view", "admin_settings:create", "purchase_orders:view"}, "")
}

// ListOverdue hanya menampilkan cabang yang boleh diakses actor.
func (s *Service) ListOverdue(ctx context.Context, actor *auth.Actor, hours int) ([]Overdue, error) {
	if err := authorizeOverdue(actor); err != nil {
		return nil, err
	}
	if hours < 1 || hours > 8760 {
		return nil, shared.BadRequest("Batas jam harus antara 1 dan 8760.")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.doc_type, r.doc_number, COALESCE(b.name, ''), r.amount::text, COALESCE(ro.name, ''),
		       COALESCE(u.name, ''), to_char(r.requested_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		       floor(extract(epoch FROM now() - r.requested_at) / 3600)::int, r.branch_id, r.required_role_id, r.requested_by
		FROM approval_request r
		LEFT JOIN branch b ON b.id = r.branch_id
		LEFT JOIN role ro ON ro.id = r.required_role_id
		LEFT JOIN app_user u ON u.id = r.requested_by
		WHERE r.status = 'menunggu' AND r.requested_at <= now() - make_interval(hours => $1) AND r.branch_id = ANY($2)
		  AND (r.doc_type NOT IN ('purchase_order', 'purchase_request') OR r.branch_id = ANY($3::text[]))
		ORDER BY r.requested_at, r.id
	`, hours, actor.BranchIDs, actor.AllowedBranchIDs("purchase_orders:view"))
	if err != nil {
		return nil, shared.Internal("Gagal membaca persetujuan terlambat.", err)
	}
	defer rows.Close()
	out := []Overdue{}
	for rows.Next() {
		var o Overdue
		if err := rows.Scan(&o.ID, &o.DocType, &o.DocNumber, &o.BranchName, &o.Amount, &o.RequiredRole, &o.RequesterName, &o.RequestedAt, &o.HoursWaiting, &o.branchID, &o.roleID, &o.requestedBy); err != nil {
			return nil, shared.Internal("Gagal membaca persetujuan terlambat.", err)
		}
		if (o.DocType == "purchase_order" || o.DocType == "purchase_request") && actor.ShouldHideCost("purchase_orders:view") {
			o.Amount = ""
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

type EscalateInput struct {
	Hours         int `json:"hours"`
	EscalateHours int `json:"escalateHours"`
}

type EscalateResult struct {
	Overdue     int `json:"overdue"`
	Reminders   int `json:"reminders"`
	Escalations int `json:"escalations"`
}

// Escalate mengirim pengingat ke penyetuju (dan penerima delegasinya); yang menunggu
// melewati escalateHours juga diteruskan ke peran Pemilik/Direktur. Paling banyak satu
// notifikasi per orang per permintaan per hari.
func (s *Service) Escalate(ctx context.Context, actor *auth.Actor, in EscalateInput) (*EscalateResult, error) {
	if in.Hours == 0 {
		in.Hours = 24
	}
	if in.EscalateHours == 0 {
		in.EscalateHours = in.Hours * 2
	}
	if in.EscalateHours < in.Hours {
		return nil, shared.BadRequest("Batas eskalasi tidak boleh lebih kecil dari batas pengingat.")
	}
	items, err := s.ListOverdue(ctx, actor, in.Hours)
	if err != nil {
		return nil, err
	}
	day := shared.TodayDate(shared.DefaultTimezone)
	out := &EscalateResult{Overdue: len(items)}
	for _, o := range items {
		number := "tanpa nomor"
		if o.DocNumber != nil && *o.DocNumber != "" {
			number = *o.DocNumber
		}
		body := fmt.Sprintf("Dokumen %s sudah menunggu persetujuan %d jam.", number, o.HoursWaiting)
		n, err := s.notify(ctx, o, "approval_reminder", "Pengingat persetujuan", body, "apr-reminder:"+o.ID+":"+day, `
			WITH approver AS (
				SELECT ur.user_id FROM user_role ur WHERE ur.role_id = $7
				  AND EXISTS (SELECT 1 FROM user_branch ub WHERE ub.user_id = ur.user_id AND ub.branch_id = $2)
			)
			SELECT user_id FROM approver
			UNION
			SELECT d.delegate_id FROM approval_delegation d
			JOIN approver a ON a.user_id = d.delegator_id
			JOIN app_user du ON du.id = d.delegator_id AND du.active
			WHERE d.active AND d.delegator_id <> $8 AND `+delegation.TodaySQL+` BETWEEN d.start_date AND d.end_date
			  AND EXISTS (SELECT 1 FROM user_branch ub WHERE ub.user_id = d.delegate_id AND ub.branch_id = $2)`, o.roleID)
		if err != nil {
			return nil, err
		}
		out.Reminders += n
		if o.HoursWaiting < in.EscalateHours {
			continue
		}
		n, err = s.notify(ctx, o, "approval_escalation", "Eskalasi persetujuan terlambat", body, "apr-escalation:"+o.ID+":"+day, `
			SELECT ur.user_id FROM user_role ur JOIN role ro ON ro.id = ur.role_id AND ro.code = $7
			JOIN user_branch ub ON ub.user_id = ur.user_id AND ub.branch_id = $2
			WHERE ur.user_id <> $8`, "pemilik")
		if err != nil {
			return nil, err
		}
		out.Escalations += n
	}
	return out, nil
}

// notify menyisipkan notifikasi untuk penerima hasil recipients ($2 cabang, $7 arg, $8 pemohon).
func (s *Service) notify(ctx context.Context, o Overdue, kind, title, body, dedup, recipients, arg string) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO app_notification (id, user_id, branch_id, kind, title, body, entity, entity_id, dedup_key)
		SELECT $1 || '-' || row_number() OVER (), u.id, $2, $3, $4, $5, 'approval_request', $6, $9
		FROM (`+recipients+`) x(user_id)
		JOIN app_user u ON u.id = x.user_id AND u.active
		WHERE u.id <> $8
		ON CONFLICT (user_id, dedup_key) WHERE dedup_key IS NOT NULL DO NOTHING`,
		shared.NewID("ntf"), o.branchID, kind, title, body, o.ID, arg, o.requestedBy, dedup)
	if err != nil {
		return 0, shared.Internal("Gagal membuat notifikasi.", err)
	}
	return int(tag.RowsAffected()), nil
}
