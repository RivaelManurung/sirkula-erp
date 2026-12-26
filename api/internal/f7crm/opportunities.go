package f7crm

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/sales"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Stage adalah tahap pipeline yang bisa diatur (CRM-02).
type Stage struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SortOrder   int    `json:"sortOrder"`
	Probability string `json:"probability"`
	Kind        string `json:"kind"` // open | won | lost
	Active      bool   `json:"active"`
	Version     int    `json:"version"`
}

// StageInput membuat atau mengubah tahap.
type StageInput struct {
	Name        string `json:"name"`
	SortOrder   int    `json:"sortOrder"`
	Probability string `json:"probability"`
	Active      *bool  `json:"active"`
	Version     int    `json:"version"`
}

const stageSelect = `SELECT id, name, sort_order, probability::text, kind, active, version FROM crm_stage`

func scanStage(r pgx.Row, st *Stage) error {
	return r.Scan(&st.ID, &st.Name, &st.SortOrder, &st.Probability, &st.Kind, &st.Active, &st.Version)
}

// ListStages mengembalikan tahap berurutan.
func (s *Service) ListStages(ctx context.Context, actor *auth.Actor) ([]Stage, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, stageSelect+` ORDER BY sort_order, name`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca tahap.", err)
	}
	return collect(rows, func(r pgx.Rows, st *Stage) error { return scanStage(r, st) })
}

// SaveStage menambah tahap terbuka (id kosong) atau mengubah tahap.
func (s *Service) SaveStage(ctx context.Context, actor *auth.Actor, id string, in StageInput, meta system.AuditMeta) (*Stage, error) {
	if err := need(actor, "sales_orders:approve"); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, shared.BadRequest("Nama tahap wajib diisi.")
	}
	prob, err := percent(in.Probability, "Probabilitas")
	if err != nil {
		return nil, err
	}
	var out Stage
	err = s.tx(ctx, func(tx pgx.Tx) error {
		action, rowID := "crm_stage_create", id
		var before *Stage
		if id == "" {
			rowID = shared.NewID("crmstg")
			if _, err := tx.Exec(ctx, `INSERT INTO crm_stage (id, code, name, sort_order, probability) VALUES ($1,$1,$2,$3,$4::numeric)`,
				rowID, name, in.SortOrder, prob.StringFixed(2)); err != nil {
				return shared.Internal("Gagal menambah tahap.", err)
			}
		} else {
			action = "crm_stage_update"
			var st Stage
			if err := scanStage(tx.QueryRow(ctx, stageSelect+` WHERE id = $1 FOR UPDATE`, id), &st); err != nil {
				return loadErr(err, "Tahap")
			}
			before = &st
			if err := versionOK(in.Version, st.Version); err != nil {
				return err
			}
			active := st.Active
			if in.Active != nil {
				active = *in.Active
			}
			if st.Kind != "open" {
				// Arti menang/kalah tetap: probabilitas 100/0 dan selalu aktif.
				prob, active = dec(st.Probability), true
			} else if !active {
				var used bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM crm_opportunity WHERE stage_id = $1)`, id).Scan(&used); err != nil {
					return shared.Internal("Gagal memeriksa tahap.", err)
				}
				if used {
					return shared.Conflict("Tahap masih dipakai peluang; pindahkan dulu.")
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE crm_stage SET name=$2, sort_order=$3, probability=$4::numeric, active=$5, version=version+1, updated_at=now() WHERE id=$1`,
				id, name, in.SortOrder, prob.StringFixed(2), active); err != nil {
				return shared.Internal("Gagal mengubah tahap.", err)
			}
		}
		if err := scanStage(tx.QueryRow(ctx, stageSelect+` WHERE id = $1`, rowID), &out); err != nil {
			return loadErr(err, "Tahap")
		}
		return audit(ctx, tx, actor, action, "crm_stage", rowID, "", before, out, meta)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Opportunity adalah peluang penjualan.
type Opportunity struct {
	ID                string `json:"id"`
	BranchID          string `json:"branchId"`
	BranchName        string `json:"branchName"`
	Title             string `json:"title"`
	LeadID            string `json:"leadId"`
	PartyID           string `json:"partyId"`
	SubjectName       string `json:"subjectName"`
	StageID           string `json:"stageId"`
	StageName         string `json:"stageName"`
	StageKind         string `json:"stageKind"`
	Value             string `json:"value"`
	Probability       string `json:"probability"`
	WeightedValue     string `json:"weightedValue"`
	ExpectedCloseDate string `json:"expectedCloseDate"`
	OwnerID           string `json:"ownerId"`
	OwnerName         string `json:"ownerName"`
	LossReason        string `json:"lossReason"`
	QuotationID       string `json:"quotationId"`
	QuotationNumber   string `json:"quotationNumber"`
	Version           int    `json:"version"`
}

// OpportunityInput membuat atau mengubah peluang; kolom kosong diambil dari lead.
type OpportunityInput struct {
	BranchID          string `json:"branchId"`
	Title             string `json:"title"`
	LeadID            string `json:"leadId"`
	PartyID           string `json:"partyId"`
	StageID           string `json:"stageId"`
	Value             string `json:"value"`
	Probability       string `json:"probability"`
	ExpectedCloseDate string `json:"expectedCloseDate"`
	OwnerID           string `json:"ownerId"`
	Version           int    `json:"version"`
}

// MoveInput memindahkan peluang ke tahap lain.
type MoveInput struct {
	StageID    string `json:"stageId"`
	LossReason string `json:"lossReason"`
	Version    int    `json:"version"`
}

func weighted(value, probability string) decimal.Decimal {
	return shared.RoundMoney(dec(value).Mul(dec(probability)).Shift(-2))
}

const oppSelect = `SELECT o.id, o.branch_id, b.name, o.title, COALESCE(o.lead_id, ''), COALESCE(o.party_id, ''),
	COALESCE(p.name, NULLIF(l.company_name, ''), l.name, ''), o.stage_id, st.name, st.kind, o.value::text,
	o.probability::text, COALESCE(o.expected_close_date::text, ''), o.owner_id, u.name, o.loss_reason,
	COALESCE(o.quotation_id, ''), COALESCE(q.doc_number, CASE WHEN q.id IS NULL THEN '' ELSE 'Draft' END), o.version
	FROM crm_opportunity o JOIN branch b ON b.id = o.branch_id JOIN crm_stage st ON st.id = o.stage_id
	JOIN app_user u ON u.id = o.owner_id LEFT JOIN party p ON p.id = o.party_id
	LEFT JOIN crm_lead l ON l.id = o.lead_id LEFT JOIN quotation q ON q.id = o.quotation_id`

func scanOpp(r pgx.Row, o *Opportunity) error {
	if err := r.Scan(&o.ID, &o.BranchID, &o.BranchName, &o.Title, &o.LeadID, &o.PartyID, &o.SubjectName, &o.StageID,
		&o.StageName, &o.StageKind, &o.Value, &o.Probability, &o.ExpectedCloseDate, &o.OwnerID, &o.OwnerName,
		&o.LossReason, &o.QuotationID, &o.QuotationNumber, &o.Version); err != nil {
		return err
	}
	o.WeightedValue = weighted(o.Value, o.Probability).StringFixed(2)
	return nil
}

func loadOpp(ctx context.Context, q querier, actor *auth.Actor, id string, lock bool) (*Opportunity, error) {
	sql := oppSelect + ` WHERE o.id = $1`
	if lock {
		sql += ` FOR UPDATE OF o`
	}
	var o Opportunity
	if err := scanOpp(q.QueryRow(ctx, sql, id), &o); err != nil {
		return nil, loadErr(err, "Peluang")
	}
	if err := access(actor, o.BranchID, o.OwnerID); err != nil {
		return nil, err
	}
	return &o, nil
}

// GetOpportunity mengembalikan satu peluang.
func (s *Service) GetOpportunity(ctx context.Context, actor *auth.Actor, id string) (*Opportunity, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	return loadOpp(ctx, s.pool, actor, id, false)
}

// ListOpportunities mengembalikan peluang untuk papan kanban dan daftar.
func (s *Service) ListOpportunities(ctx context.Context, actor *auth.Actor, branchID, ownerID string) ([]Opportunity, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	f, err := scope(actor, branchID, "o.branch_id", "o.owner_id")
	if err != nil {
		return nil, err
	}
	if ownerID != "" {
		f.add("o.owner_id = ?", ownerID)
	}
	rows, err := s.pool.Query(ctx, oppSelect+` WHERE `+f.sql()+` ORDER BY o.expected_close_date NULLS LAST, o.created_at`, f.args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca peluang.", err)
	}
	return collect(rows, func(r pgx.Rows, o *Opportunity) error { return scanOpp(r, o) })
}

func loadStage(ctx context.Context, q querier, id string) (*Stage, error) {
	var st Stage
	sql := stageSelect + ` WHERE id = $1 AND active`
	args := []any{id}
	if id == "" {
		sql, args = stageSelect+` WHERE active AND kind = 'open' ORDER BY sort_order LIMIT 1`, nil
	}
	if err := scanStage(q.QueryRow(ctx, sql, args...), &st); err != nil {
		return nil, loadErr(err, "Tahap")
	}
	return &st, nil
}

// SaveOpportunity membuat (id kosong) atau mengubah peluang. Tahap hanya berubah lewat Move.
func (s *Service) SaveOpportunity(ctx context.Context, actor *auth.Actor, id string, in OpportunityInput, meta system.AuditMeta) (*Opportunity, error) {
	if err := need(actor, "sales_orders:create"); err != nil {
		return nil, err
	}
	closeDate, err := optDate(in.ExpectedCloseDate, "Perkiraan tutup")
	if err != nil {
		return nil, err
	}
	var out *Opportunity
	err = s.tx(ctx, func(tx pgx.Tx) error {
		var before *Opportunity
		var lead *Lead
		branch, partyID, title, ownerID := in.BranchID, strings.TrimSpace(in.PartyID), strings.TrimSpace(in.Title), strings.TrimSpace(in.OwnerID)
		value, prob := in.Value, strings.TrimSpace(in.Probability)
		if id != "" {
			o, err := loadOpp(ctx, tx, actor, id, true)
			if err != nil {
				return err
			}
			if err := versionOK(in.Version, o.Version); err != nil {
				return err
			}
			before, branch = o, o.BranchID
			if title == "" {
				title = o.Title
			}
			if ownerID == "" {
				ownerID = o.OwnerID
			}
			if value == "" {
				value = o.Value
			}
			if prob == "" || o.StageKind != "open" {
				prob = o.Probability
			}
		} else if in.LeadID != "" {
			l, err := loadLead(ctx, tx, actor, in.LeadID, true)
			if err != nil {
				return err
			}
			if l.Status == "disqualified" {
				return shared.Conflict("Lead yang tidak lolos tidak bisa dibuatkan peluang.")
			}
			// CRM-05: data lead diturunkan ke peluang.
			lead, branch, partyID = l, l.BranchID, l.PartyID
			if ownerID == "" {
				ownerID = l.OwnerID
			}
			if title == "" {
				title = l.CompanyName
				if title == "" {
					title = l.Name
				}
			}
		} else {
			if branch == "" {
				return shared.BadRequest("Cabang wajib dipilih bila peluang dibuat dari pelanggan.")
			}
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM party WHERE id = $1 AND is_customer AND active
				AND (branch_id IS NULL OR branch_id = ANY($2)))`, partyID, actor.BranchIDs).Scan(&ok); err != nil {
				return shared.Internal("Gagal memeriksa pelanggan.", err)
			}
			if !ok {
				return shared.BadRequest("Pilih lead atau pelanggan yang bisa Anda akses.")
			}
		}
		if !actor.HasBranch(branch) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		if title == "" {
			return shared.BadRequest("Judul peluang wajib diisi.")
		}
		amount, err := money(value, "Nilai peluang")
		if err != nil {
			return err
		}
		if before == nil || ownerID != before.OwnerID {
			if ownerID, err = resolveOwner(ctx, tx, actor, ownerID, branch); err != nil {
				return err
			}
		}
		var st *Stage
		if before == nil {
			if st, err = loadStage(ctx, tx, in.StageID); err != nil {
				return err
			}
			if st.Kind != "open" {
				return shared.BadRequest("Peluang baru harus di tahap terbuka.")
			}
			if prob == "" {
				prob = st.Probability
			}
		}
		p, err := percent(prob, "Probabilitas")
		if err != nil {
			return err
		}
		action, rowID := "crm_opportunity_update", id
		if before == nil {
			action, rowID = "crm_opportunity_create", shared.NewID("cro")
			_, err = tx.Exec(ctx, `INSERT INTO crm_opportunity (id, branch_id, title, lead_id, party_id, stage_id, value,
				probability, expected_close_date, owner_id, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9::date,$10,$11)`,
				rowID, branch, title, nilIfEmpty(in.LeadID), nilIfEmpty(partyID), st.ID, amount.StringFixed(2), p.StringFixed(2), closeDate, ownerID, actor.ID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE crm_opportunity SET title=$2, value=$3::numeric, probability=$4::numeric,
				expected_close_date=$5::date, owner_id=$6, version=version+1, updated_at=now() WHERE id=$1`,
				rowID, title, amount.StringFixed(2), p.StringFixed(2), closeDate, ownerID)
		}
		if err != nil {
			return shared.Internal("Gagal menyimpan peluang.", err)
		}
		if lead != nil && lead.Status != "converted" && lead.Status != "qualified" {
			if _, err := tx.Exec(ctx, `UPDATE crm_lead SET status='qualified', version=version+1, updated_at=now() WHERE id=$1`, lead.ID); err != nil {
				return shared.Internal("Gagal memperbarui lead.", err)
			}
		}
		if out, err = loadOpp(ctx, tx, actor, rowID, false); err != nil {
			return err
		}
		return audit(ctx, tx, actor, action, "crm_opportunity", rowID, branch, before, out, meta)
	})
	return out, err
}

// MoveOpportunity memindahkan tahap; probabilitas mengikuti tahap tujuan.
func (s *Service) MoveOpportunity(ctx context.Context, actor *auth.Actor, id string, in MoveInput, meta system.AuditMeta) (*Opportunity, error) {
	if err := need(actor, "sales_orders:create"); err != nil {
		return nil, err
	}
	var out *Opportunity
	err := s.tx(ctx, func(tx pgx.Tx) error {
		before, err := loadOpp(ctx, tx, actor, id, true)
		if err != nil {
			return err
		}
		if err := versionOK(in.Version, before.Version); err != nil {
			return err
		}
		if in.StageID == "" {
			return shared.BadRequest("Tahap tujuan wajib dipilih.")
		}
		st, err := loadStage(ctx, tx, in.StageID)
		if err != nil {
			return err
		}
		reason := ""
		if st.Kind == "lost" {
			if reason = strings.TrimSpace(in.LossReason); reason == "" {
				return shared.BadRequest("Alasan kalah wajib diisi.")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_opportunity SET stage_id=$2, probability=$3::numeric, loss_reason=$4,
			closed_at = CASE WHEN $5 THEN now() END, version=version+1, updated_at=now() WHERE id=$1`,
			id, st.ID, st.Probability, reason, st.Kind != "open"); err != nil {
			return shared.Internal("Gagal memindahkan peluang.", err)
		}
		if out, err = loadOpp(ctx, tx, actor, id, false); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "crm_opportunity_move", "crm_opportunity", id, before.BranchID, before, out, meta)
	})
	return out, err
}

// QuoteInput hanya berisi hal yang belum diketahui: tanggal dan baris barang.
type QuoteInput struct {
	DocDate    string                 `json:"docDate"`
	ValidUntil string                 `json:"validUntil"`
	Notes      string                 `json:"notes"`
	Lines      []sales.SalesLineInput `json:"lines"`
}

// CreateQuotation membuat penawaran draft dari peluang (CRM-05). Pelanggan diambil dari peluang;
// bila masih lead, pelanggan dibuat dari data lead karena penawaran wajib punya pelanggan.
func (s *Service) CreateQuotation(ctx context.Context, actor *auth.Actor, id string, in QuoteInput, meta system.AuditMeta) (*sales.Quotation, error) {
	if err := need(actor, "sales_orders:create"); err != nil {
		return nil, err
	}
	o, err := loadOpp(ctx, s.pool, actor, id, false)
	if err != nil {
		return nil, err
	}
	if o.StageKind == "lost" {
		return nil, shared.Conflict("Peluang yang kalah tidak bisa dibuatkan penawaran.")
	}
	if o.QuotationID != "" {
		return nil, shared.Conflict("Peluang ini sudah punya penawaran.")
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal harus ada satu baris barang.")
	}
	// D-23: validasi semua barang pada baris penawaran ada sebelum mengonversi lead menjadi pelanggan.
	for _, li := range in.Lines {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM item WHERE id = $1)`, strings.TrimSpace(li.ItemID)).Scan(&exists); err != nil {
			return nil, shared.Internal("Gagal memeriksa barang penawaran.", err)
		}
		if !exists {
			return nil, shared.NotFound("Barang pada baris penawaran tidak ditemukan.")
		}
	}
	if o.PartyID == "" {
		if err := need(actor, "contacts:create"); err != nil {
			return nil, err
		}
		if _, err := s.ensureCustomer(ctx, actor, o.LeadID, "", meta); err != nil {
			return nil, err
		}
	}
	var quote *sales.Quotation
	err = s.tx(ctx, func(tx pgx.Tx) error {
		// Kunci peluang agar klik ganda tidak membuat dua penawaran.
		o, err := loadOpp(ctx, tx, actor, id, true)
		if err != nil {
			return err
		}
		if o.QuotationID != "" {
			return shared.Conflict("Peluang ini sudah punya penawaran.")
		}
		notes := strings.TrimSpace(in.Notes)
		if notes == "" {
			notes = "Peluang: " + o.Title
		}
		quote, err = s.sales.CreateQuotation(ctx, actor, sales.QuotationInput{
			BranchID: o.BranchID, CustomerID: o.PartyID, DocDate: in.DocDate, ValidUntil: in.ValidUntil,
			SalespersonID: o.OwnerID, Notes: notes, Lines: in.Lines,
		}, meta)
		if err != nil {
			return err
		}
		// Majukan ke tahap Penawaran bila peluang masih di tahap sebelumnya.
		if _, err := tx.Exec(ctx, `UPDATE crm_opportunity o SET quotation_id = $2, version = o.version+1, updated_at = now(),
			stage_id = COALESCE(t.id, o.stage_id), probability = COALESCE(t.probability, o.probability)
			FROM crm_opportunity cur JOIN crm_stage c ON c.id = cur.stage_id
			LEFT JOIN crm_stage t ON t.code = 'quotation' AND t.active AND c.kind = 'open' AND t.sort_order > c.sort_order
			WHERE o.id = $1 AND cur.id = o.id`, id, quote.ID); err != nil {
			return shared.Internal("Gagal menautkan penawaran.", err)
		}
		return audit(ctx, tx, actor, "crm_opportunity_quote", "crm_opportunity", id, o.BranchID, nil, map[string]string{"quotationId": quote.ID}, meta)
	})
	if err != nil {
		return nil, err
	}
	return quote, nil
}

// ForecastStage adalah ringkasan peluang terbuka per tahap (CRM-08).
type ForecastStage struct {
	StageID       string `json:"stageId"`
	StageName     string `json:"stageName"`
	Count         int    `json:"count"`
	TotalValue    string `json:"totalValue"`
	WeightedValue string `json:"weightedValue"`
}

// Forecast adalah nilai tertimbang peluang terbuka.
type Forecast struct {
	Stages        []ForecastStage `json:"stages"`
	Count         int             `json:"count"`
	TotalValue    string          `json:"totalValue"`
	WeightedValue string          `json:"weightedValue"`
}

// GetForecast menjumlahkan nilai × probabilitas (dibulatkan per peluang) menurut tahap.
func (s *Service) GetForecast(ctx context.Context, actor *auth.Actor, branchID, ownerID, from, to string) (*Forecast, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	f, err := scope(actor, branchID, "o.branch_id", "o.owner_id")
	if err != nil {
		return nil, err
	}
	if ownerID != "" {
		f.add("o.owner_id = ?", ownerID)
	}
	for _, r := range []struct{ raw, cond, label string }{
		{from, "o.expected_close_date >= ?::date", "Dari tanggal"},
		{to, "o.expected_close_date <= ?::date", "Sampai tanggal"},
	} {
		d, err := optDate(r.raw, r.label)
		if err != nil {
			return nil, err
		}
		if d != nil {
			f.add(r.cond, *d)
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT st.id, st.name, count(o.id), COALESCE(sum(o.value), 0)::numeric(30,2)::text,
		COALESCE(sum(round(o.value * o.probability / 100, 2)), 0)::numeric(30,2)::text
		FROM crm_stage st JOIN crm_opportunity o ON o.stage_id = st.id
		WHERE st.kind = 'open' AND `+f.sql()+` GROUP BY st.id ORDER BY st.sort_order, st.name`, f.args...)
	if err != nil {
		return nil, shared.Internal("Gagal menghitung forecast.", err)
	}
	stages, err := collect(rows, func(r pgx.Rows, v *ForecastStage) error {
		return r.Scan(&v.StageID, &v.StageName, &v.Count, &v.TotalValue, &v.WeightedValue)
	})
	if err != nil {
		return nil, err
	}
	out := &Forecast{Stages: stages}
	total, w := decimal.Zero, decimal.Zero
	for _, st := range stages {
		out.Count += st.Count
		total = total.Add(dec(st.TotalValue))
		w = w.Add(dec(st.WeightedValue))
	}
	out.TotalValue, out.WeightedValue = total.StringFixed(2), w.StringFixed(2)
	return out, nil
}
