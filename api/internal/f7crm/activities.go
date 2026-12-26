package f7crm

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Activity adalah telepon, kunjungan, tugas, atau pesan (CRM-03).
type Activity struct {
	ID            string `json:"id"`
	BranchID      string `json:"branchId"`
	BranchName    string `json:"branchName"`
	Type          string `json:"type"`
	Subject       string `json:"subject"`
	Notes         string `json:"notes"`
	DueDate       string `json:"dueDate"`
	RemindDate    string `json:"remindDate"`
	Done          bool   `json:"done"`
	LeadID        string `json:"leadId"`
	OpportunityID string `json:"opportunityId"`
	PartyID       string `json:"partyId"`
	RelatedName   string `json:"relatedName"`
	OwnerID       string `json:"ownerId"`
	OwnerName     string `json:"ownerName"`
	Version       int    `json:"version"`
}

// ActivityInput membuat atau mengubah aktivitas. Tautan hanya dibaca saat membuat.
type ActivityInput struct {
	BranchID      string `json:"branchId"`
	Type          string `json:"type"`
	Subject       string `json:"subject"`
	Notes         string `json:"notes"`
	DueDate       string `json:"dueDate"`
	RemindDate    string `json:"remindDate"`
	Done          bool   `json:"done"`
	LeadID        string `json:"leadId"`
	OpportunityID string `json:"opportunityId"`
	PartyID       string `json:"partyId"`
	OwnerID       string `json:"ownerId"`
	Version       int    `json:"version"`
}

const activitySelect = `SELECT a.id, a.branch_id, b.name, a.type, a.subject, a.notes, COALESCE(a.due_date::text, ''),
	COALESCE(a.remind_date::text, ''), a.done_at IS NOT NULL, COALESCE(a.lead_id, ''), COALESCE(a.opportunity_id, ''),
	COALESCE(a.party_id, ''), COALESCE(o.title, p.name, NULLIF(l.company_name, ''), l.name, ''), a.owner_id, u.name, a.version
	FROM crm_activity a JOIN branch b ON b.id = a.branch_id JOIN app_user u ON u.id = a.owner_id
	LEFT JOIN party p ON p.id = a.party_id LEFT JOIN crm_lead l ON l.id = a.lead_id
	LEFT JOIN crm_opportunity o ON o.id = a.opportunity_id`

func scanActivity(r pgx.Row, a *Activity) error {
	return r.Scan(&a.ID, &a.BranchID, &a.BranchName, &a.Type, &a.Subject, &a.Notes, &a.DueDate, &a.RemindDate, &a.Done,
		&a.LeadID, &a.OpportunityID, &a.PartyID, &a.RelatedName, &a.OwnerID, &a.OwnerName, &a.Version)
}

// ListActivities mengembalikan aktivitas; due = overdue | reminder untuk pengingat.
func (s *Service) ListActivities(ctx context.Context, actor *auth.Actor, branchID, due, today string) ([]Activity, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	f, err := scope(actor, branchID, "a.branch_id", "a.owner_id")
	if err != nil {
		return nil, err
	}
	day, err := optDate(today, "Tanggal")
	if err != nil {
		return nil, err
	}
	now := shared.TodaySQL
	switch due {
	case "":
	case "overdue", "reminder":
		col, op := "a.due_date", " < "
		if due == "reminder" {
			col, op = "a.remind_date", " <= "
		}
		f.where = append(f.where, "a.done_at IS NULL")
		if day != nil {
			f.add(col+op+"?::date", *day)
		} else {
			f.where = append(f.where, col+op+now)
		}
	default:
		return nil, shared.BadRequest("Filter due harus overdue atau reminder.")
	}
	rows, err := s.pool.Query(ctx, activitySelect+` WHERE `+f.sql()+` ORDER BY (a.done_at IS NOT NULL), a.due_date NULLS LAST, a.created_at DESC`, f.args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca aktivitas.", err)
	}
	return collect(rows, func(r pgx.Rows, a *Activity) error { return scanActivity(r, a) })
}

// SaveActivity membuat (id kosong) atau mengubah aktivitas.
func (s *Service) SaveActivity(ctx context.Context, actor *auth.Actor, id string, in ActivityInput, meta system.AuditMeta) (*Activity, error) {
	if err := need(actor, "sales_orders:create"); err != nil {
		return nil, err
	}
	switch in.Type {
	case "call", "visit", "task", "message":
	default:
		return nil, shared.BadRequest("Jenis aktivitas tidak dikenal.")
	}
	subject := strings.TrimSpace(in.Subject)
	if subject == "" {
		return nil, shared.BadRequest("Judul aktivitas wajib diisi.")
	}
	due, err := optDate(in.DueDate, "Tenggat")
	if err != nil {
		return nil, err
	}
	remind, err := optDate(in.RemindDate, "Tanggal pengingat")
	if err != nil {
		return nil, err
	}
	var out Activity
	err = s.tx(ctx, func(tx pgx.Tx) error {
		var before *Activity
		branch, ownerID := in.BranchID, strings.TrimSpace(in.OwnerID)
		leadID, oppID, partyID := strings.TrimSpace(in.LeadID), strings.TrimSpace(in.OpportunityID), strings.TrimSpace(in.PartyID)
		if id != "" {
			var a Activity
			if err := scanActivity(tx.QueryRow(ctx, activitySelect+` WHERE a.id = $1 FOR UPDATE OF a`, id), &a); err != nil {
				return loadErr(err, "Aktivitas")
			}
			if err := access(actor, a.BranchID, a.OwnerID); err != nil {
				return err
			}
			if err := versionOK(in.Version, a.Version); err != nil {
				return err
			}
			before, branch = &a, a.BranchID
			if ownerID == "" {
				ownerID = a.OwnerID
			}
		} else {
			// Cabang dan pelanggan diturunkan dari data yang ditautkan.
			switch {
			case oppID != "":
				o, err := loadOpp(ctx, tx, actor, oppID, false)
				if err != nil {
					return err
				}
				branch, leadID, partyID = o.BranchID, o.LeadID, o.PartyID
			case leadID != "":
				l, err := loadLead(ctx, tx, actor, leadID, false)
				if err != nil {
					return err
				}
				branch, partyID = l.BranchID, l.PartyID
			case partyID != "":
				var ok bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM party WHERE id = $1 AND is_customer
					AND (branch_id IS NULL OR branch_id = ANY($2)))`, partyID, actor.BranchIDs).Scan(&ok); err != nil {
					return shared.Internal("Gagal memeriksa pelanggan.", err)
				}
				if !ok {
					return shared.BadRequest("Pelanggan tidak ditemukan atau tidak bisa diakses.")
				}
			}
		}
		if !actor.HasBranch(branch) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		if before == nil || ownerID != before.OwnerID {
			var err error
			if ownerID, err = resolveOwner(ctx, tx, actor, ownerID, branch); err != nil {
				return err
			}
		}
		action, rowID := "crm_activity_update", id
		var err error
		if before == nil {
			action, rowID = "crm_activity_create", shared.NewID("cra")
			_, err = tx.Exec(ctx, `INSERT INTO crm_activity (id, branch_id, type, subject, notes, due_date, remind_date,
				done_at, lead_id, opportunity_id, party_id, owner_id, created_by)
				VALUES ($1,$2,$3,$4,$5,$6::date,$7::date, CASE WHEN $8 THEN now() END,$9,$10,$11,$12,$13)`,
				rowID, branch, in.Type, subject, strings.TrimSpace(in.Notes), due, remind, in.Done,
				nilIfEmpty(leadID), nilIfEmpty(oppID), nilIfEmpty(partyID), ownerID, actor.ID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE crm_activity SET type=$2, subject=$3, notes=$4, due_date=$5::date, remind_date=$6::date,
				done_at = CASE WHEN $7 THEN COALESCE(done_at, now()) END, owner_id=$8, version=version+1, updated_at=now() WHERE id=$1`,
				rowID, in.Type, subject, strings.TrimSpace(in.Notes), due, remind, in.Done, ownerID)
		}
		if err != nil {
			return shared.Internal("Gagal menyimpan aktivitas.", err)
		}
		if err := scanActivity(tx.QueryRow(ctx, activitySelect+` WHERE a.id = $1`, rowID), &out); err != nil {
			return loadErr(err, "Aktivitas")
		}
		return audit(ctx, tx, actor, action, "crm_activity", rowID, branch, before, out, meta)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
