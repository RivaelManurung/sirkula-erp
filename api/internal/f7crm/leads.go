package f7crm

import (
	"context"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/master"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Lead adalah calon pelanggan (CRM-01).
type Lead struct {
	ID               string `json:"id"`
	BranchID         string `json:"branchId"`
	BranchName       string `json:"branchName"`
	Name             string `json:"name"`
	CompanyName      string `json:"companyName"`
	Phone            string `json:"phone"`
	Email            string `json:"email"`
	NPWP             string `json:"npwp"`
	Source           string `json:"source"`
	OwnerID          string `json:"ownerId"`
	OwnerName        string `json:"ownerName"`
	Status           string `json:"status"`
	DisqualifyReason string `json:"disqualifyReason"`
	Notes            string `json:"notes"`
	PartyID          string `json:"partyId"`
	PartyName        string `json:"partyName"`
	Version          int    `json:"version"`
	CreatedAt        string `json:"createdAt"`
}

// LeadInput dipakai untuk membuat, mengubah, dan memeriksa duplikat lead.
type LeadInput struct {
	BranchID         string `json:"branchId"`
	Name             string `json:"name"`
	CompanyName      string `json:"companyName"`
	Phone            string `json:"phone"`
	Email            string `json:"email"`
	NPWP             string `json:"npwp"`
	Source           string `json:"source"`
	OwnerID          string `json:"ownerId"`
	Status           string `json:"status"`
	DisqualifyReason string `json:"disqualifyReason"`
	Notes            string `json:"notes"`
	AllowDuplicate   bool   `json:"allowDuplicate"`
	Version          int    `json:"version"`
}

// Duplicate adalah lead atau kontak yang mirip.
type Duplicate struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"` // lead | customer
	Name      string   `json:"name"`
	MatchedOn []string `json:"matchedOn"`
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// phoneKey menyamakan 0812..., +62812..., dan 62 812-....
func phoneKey(s string) string {
	d := digits(s)
	if strings.HasPrefix(d, "62") {
		d = d[2:]
	}
	return strings.TrimLeft(d, "0")
}

// nameKey mengabaikan huruf besar, tanda baca, dan bentuk badan usaha.
func nameKey(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := []string{}
	for _, w := range words {
		switch w {
		case "pt", "cv", "ud", "tbk", "persero":
		default:
			out = append(out, w)
		}
	}
	return strings.Join(out, "")
}

type leadKeys struct{ name, phone, email, npwp string }

func keysOf(in LeadInput) leadKeys {
	subject := in.CompanyName
	if strings.TrimSpace(subject) == "" {
		subject = in.Name
	}
	return leadKeys{nameKey(subject), phoneKey(in.Phone), strings.ToLower(strings.TrimSpace(in.Email)), digits(in.NPWP)}
}

func findDuplicates(ctx context.Context, q querier, actor *auth.Actor, k leadKeys, excludeID string) ([]Duplicate, error) {
	out := []Duplicate{}
	match := func(name, phone, email, npwp string) []string {
		m := []string{}
		if k.name != "" && nameKey(name) == k.name {
			m = append(m, "nama")
		}
		if k.phone != "" && phoneKey(phone) == k.phone {
			m = append(m, "telepon")
		}
		if k.email != "" && strings.ToLower(strings.TrimSpace(email)) == k.email {
			m = append(m, "email")
		}
		if k.npwp != "" && digits(npwp) == k.npwp {
			m = append(m, "NPWP")
		}
		return m
	}
	add := func(id, kind, name string, visible bool, matched []string) {
		if !visible {
			id, name = "", "Data milik cabang atau sales lain"
		}
		out = append(out, Duplicate{ID: id, Kind: kind, Name: name, MatchedOn: matched})
	}

	rows, err := q.Query(ctx, `SELECT id, branch_id, owner_id,
		COALESCE(NULLIF(company_name, ''), name), name_key, phone_key, email_key, npwp_key
		FROM crm_lead WHERE id <> $1 AND (
			($2 <> '' AND name_key = $2) OR ($3 <> '' AND phone_key = $3) OR
			($4 <> '' AND email_key = $4) OR ($5 <> '' AND npwp_key = $5))
		ORDER BY created_at LIMIT 20`, excludeID, k.name, k.phone, k.email, k.npwp)
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa duplikat lead.", err)
	}
	type hit struct{ id, branch, owner, name, nk, pk, ek, xk string }
	hits, err := collect(rows, func(r pgx.Rows, h *hit) error {
		return r.Scan(&h.id, &h.branch, &h.owner, &h.name, &h.nk, &h.pk, &h.ek, &h.xk)
	})
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		add(h.id, "lead", h.name, access(actor, h.branch, h.owner) == nil, match(h.nk, h.pk, h.ek, h.xk))
	}

	// Kontak pelanggan: dicocokkan di Go agar normalisasinya sama dengan lead.
	rows, err = q.Query(ctx, `SELECT p.id, p.name, COALESCE(p.branch_id, ''), COALESCE(p.npwp, ''),
		COALESCE(c.phone, ''), COALESCE(c.email, '')
		FROM party p LEFT JOIN party_contact c ON c.party_id = p.id WHERE p.is_customer`)
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa duplikat pelanggan.", err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var id, name, branch, npwp, phone, email string
		if err := rows.Scan(&id, &name, &branch, &npwp, &phone, &email); err != nil {
			return nil, shared.Internal("Gagal memeriksa duplikat pelanggan.", err)
		}
		if m := match(name, phone, email, npwp); len(m) > 0 && !seen[id] && len(seen) < 20 {
			seen[id] = true
			add(id, "customer", name, branch == "" || actor.HasBranch(branch), m)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal memeriksa duplikat pelanggan.", err)
	}
	return out, nil
}

// CheckDuplicates memeriksa lead dan pelanggan yang mirip tanpa menyimpan apa pun.
func (s *Service) CheckDuplicates(ctx context.Context, actor *auth.Actor, in LeadInput, excludeID string) ([]Duplicate, error) {
	if err := need(actor, "contacts:view", "sales_orders:view"); err != nil {
		return nil, err
	}
	return findDuplicates(ctx, s.pool, actor, keysOf(in), excludeID)
}

const leadSelect = `SELECT l.id, l.branch_id, b.name, l.name, l.company_name, l.phone, l.email, l.npwp, l.source,
	l.owner_id, u.name, l.status, l.disqualify_reason, l.notes, COALESCE(l.party_id, ''), COALESCE(p.name, ''),
	l.version, to_char(l.created_at, 'YYYY-MM-DD')
	FROM crm_lead l JOIN branch b ON b.id = l.branch_id JOIN app_user u ON u.id = l.owner_id
	LEFT JOIN party p ON p.id = l.party_id`

func scanLead(r pgx.Row, l *Lead) error {
	return r.Scan(&l.ID, &l.BranchID, &l.BranchName, &l.Name, &l.CompanyName, &l.Phone, &l.Email, &l.NPWP, &l.Source,
		&l.OwnerID, &l.OwnerName, &l.Status, &l.DisqualifyReason, &l.Notes, &l.PartyID, &l.PartyName,
		&l.Version, &l.CreatedAt)
}

// loadLead membaca dan memeriksa akses; lock mengunci baris lead.
func loadLead(ctx context.Context, q querier, actor *auth.Actor, id string, lock bool) (*Lead, error) {
	sql := leadSelect + ` WHERE l.id = $1`
	if lock {
		sql += ` FOR UPDATE OF l`
	}
	var l Lead
	if err := scanLead(q.QueryRow(ctx, sql, id), &l); err != nil {
		return nil, loadErr(err, "Lead")
	}
	if err := access(actor, l.BranchID, l.OwnerID); err != nil {
		return nil, err
	}
	return &l, nil
}

// ListLeads mengembalikan lead dalam cakupan actor.
func (s *Service) ListLeads(ctx context.Context, actor *auth.Actor, branchID, status, search string) ([]Lead, error) {
	if err := need(actor, "contacts:view", "sales_orders:view"); err != nil {
		return nil, err
	}
	f, err := scope(actor, branchID, "l.branch_id", "l.owner_id")
	if err != nil {
		return nil, err
	}
	if status != "" {
		f.add("l.status = ?", status)
	}
	if q := strings.TrimSpace(search); q != "" {
		f.add("(l.name ILIKE ? OR l.company_name ILIKE ? OR l.phone ILIKE ? OR l.email ILIKE ?)", "%"+q+"%")
	}
	rows, err := s.pool.Query(ctx, leadSelect+` WHERE `+f.sql()+` ORDER BY l.created_at DESC`, f.args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca lead.", err)
	}
	return collect(rows, func(r pgx.Rows, l *Lead) error { return scanLead(r, l) })
}

// SaveLead membuat (id kosong) atau mengubah lead.
func (s *Service) SaveLead(ctx context.Context, actor *auth.Actor, id string, in LeadInput, meta system.AuditMeta) (*Lead, error) {
	if err := need(actor, "contacts:create", "sales_orders:create"); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, shared.BadRequest("Nama lead wajib diisi.")
	}
	// D-31: validasi dasar format email & telepon bila diisi.
	if em := strings.TrimSpace(in.Email); em != "" {
		if !strings.Contains(em, "@") || !strings.Contains(em[strings.Index(em, "@")+1:], ".") {
			return nil, shared.BadRequest("Format email lead tidak valid.")
		}
	}
	if ph := strings.TrimSpace(in.Phone); ph != "" {
		digits := 0
		for _, r := range ph {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits < 6 {
			return nil, shared.BadRequest("Nomor telepon lead harus memuat minimal 6 digit angka.")
		}
	}
	if in.Status == "" {
		in.Status = "new"
	}
	switch in.Status {
	case "new", "contacted", "qualified", "converted":
		in.DisqualifyReason = ""
	case "disqualified":
		if strings.TrimSpace(in.DisqualifyReason) == "" {
			return nil, shared.BadRequest("Alasan tidak lolos wajib diisi.")
		}
	default:
		return nil, shared.BadRequest("Status lead tidak dikenal.")
	}
	var out *Lead
	err := s.tx(ctx, func(tx pgx.Tx) error {
		// Serialkan cek duplikat agar dua input bersamaan tidak sama-sama lolos.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('crm_lead'))`); err != nil {
			return shared.Internal("Gagal mengunci data lead.", err)
		}
		var before *Lead
		branch := in.BranchID
		if id != "" {
			l, err := loadLead(ctx, tx, actor, id, true)
			if err != nil {
				return err
			}
			if err := versionOK(in.Version, l.Version); err != nil {
				return err
			}
			before, branch = l, l.BranchID
			if (in.Status == "converted") != (l.Status == "converted") {
				return shared.Conflict("Status konversi diatur lewat aksi Jadikan pelanggan.")
			}
		} else if in.Status == "converted" {
			return shared.BadRequest("Lead baru tidak bisa langsung berstatus terkonversi.")
		}
		if !actor.HasBranch(branch) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		ownerID := in.OwnerID
		if ownerID == "" && before != nil {
			ownerID = before.OwnerID
		}
		if before == nil || ownerID != before.OwnerID {
			var err error
			if ownerID, err = resolveOwner(ctx, tx, actor, ownerID, branch); err != nil {
				return err
			}
		}
		k := keysOf(in)
		changed := before == nil || k != keysOf(LeadInput{Name: before.Name, CompanyName: before.CompanyName, Phone: before.Phone, Email: before.Email, NPWP: before.NPWP})
		if changed && !in.AllowDuplicate {
			dups, err := findDuplicates(ctx, tx, actor, k, id)
			if err != nil {
				return err
			}
			if len(dups) > 0 {
				return shared.Conflict("Kemungkinan duplikat: " + dups[0].Name + " (" + strings.Join(dups[0].MatchedOn, ", ") + "). Simpan lagi dengan persetujuan duplikat bila memang berbeda.")
			}
		}
		args := []any{in.Name, strings.TrimSpace(in.CompanyName), strings.TrimSpace(in.Phone), strings.TrimSpace(in.Email),
			strings.TrimSpace(in.NPWP), k.name, k.phone, k.email, k.npwp, strings.TrimSpace(in.Source), ownerID,
			in.Status, strings.TrimSpace(in.DisqualifyReason), strings.TrimSpace(in.Notes)}
		action, rowID := "crm_lead_update", id
		var err error
		if before == nil {
			action, rowID = "crm_lead_create", shared.NewID("crl")
			_, err = tx.Exec(ctx, `INSERT INTO crm_lead (name, company_name, phone, email, npwp, name_key, phone_key,
				email_key, npwp_key, source, owner_id, status, disqualify_reason, notes, id, branch_id, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`, append(args, rowID, branch, actor.ID)...)
		} else {
			_, err = tx.Exec(ctx, `UPDATE crm_lead SET name=$1, company_name=$2, phone=$3, email=$4, npwp=$5, name_key=$6,
				phone_key=$7, email_key=$8, npwp_key=$9, source=$10, owner_id=$11, status=$12, disqualify_reason=$13,
				notes=$14, version=version+1, updated_at=now() WHERE id=$15`, append(args, rowID)...)
		}
		if err != nil {
			return shared.Internal("Gagal menyimpan lead.", err)
		}
		if out, err = loadLead(ctx, tx, actor, rowID, false); err != nil {
			return err
		}
		return audit(ctx, tx, actor, action, "crm_lead", rowID, branch, before, out, meta)
	})
	return out, err
}

// ConvertInput mengonversi lead menjadi pelanggan; PartyID menautkan pelanggan yang sudah ada.
type ConvertInput struct {
	PartyID string `json:"partyId"`
}

// ensureCustomer membuat pelanggan dari data lead (CRM-05) atau memakai yang sudah tertaut.
// Baris lead dikunci selama pembuatan sehingga dua permintaan tidak membuat dua pelanggan.
func (s *Service) ensureCustomer(ctx context.Context, actor *auth.Actor, leadID, existingPartyID string, meta system.AuditMeta) (string, error) {
	partyID := ""
	err := s.tx(ctx, func(tx pgx.Tx) error {
		l, err := loadLead(ctx, tx, actor, leadID, true)
		if err != nil {
			return err
		}
		if l.PartyID != "" {
			partyID = l.PartyID
			return nil
		}
		if l.Status == "disqualified" {
			return shared.Conflict("Lead yang tidak lolos tidak bisa dijadikan pelanggan.")
		}
		if existingPartyID != "" {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM party WHERE id = $1 AND is_customer AND active
				AND (branch_id IS NULL OR branch_id = ANY($2)))`, existingPartyID, actor.BranchIDs).Scan(&ok); err != nil {
				return shared.Internal("Gagal memeriksa pelanggan.", err)
			}
			if !ok {
				return shared.BadRequest("Pelanggan tidak ditemukan atau tidak bisa diakses.")
			}
			partyID = existingPartyID
		} else {
			name := l.CompanyName
			if name == "" {
				name = l.Name
			}
			id := shared.NewID("")
			in := master.CreatePartyInput{
				Code: "PLG-" + strings.ToUpper(id[:8]), Name: name, IsCustomer: true,
				NPWP: nilIfEmpty(l.NPWP), OwnerID: &l.OwnerID, BranchID: &l.BranchID,
			}
			if l.Phone != "" || l.Email != "" || l.CompanyName != "" {
				in.Contacts = []master.PartyContactInput{{Name: l.Name, Phone: nilIfEmpty(l.Phone), Email: nilIfEmpty(l.Email), IsPrimary: true}}
			}
			p, err := s.parties.CreateParty(ctx, actor, in, meta)
			if err != nil {
				return err
			}
			partyID = p.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_lead SET party_id = $2, status = 'converted', version = version+1, updated_at = now() WHERE id = $1`, leadID, partyID); err != nil {
			return shared.Internal("Gagal menautkan pelanggan.", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_opportunity SET party_id = $2, version = version+1, updated_at = now() WHERE lead_id = $1 AND party_id IS NULL`, leadID, partyID); err != nil {
			return shared.Internal("Gagal menautkan peluang.", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_activity SET party_id = $2 WHERE party_id IS NULL AND (lead_id = $1
			OR opportunity_id IN (SELECT id FROM crm_opportunity WHERE lead_id = $1))`, leadID, partyID); err != nil {
			return shared.Internal("Gagal menautkan aktivitas.", err)
		}
		return audit(ctx, tx, actor, "crm_lead_convert", "crm_lead", leadID, l.BranchID, l, map[string]string{"partyId": partyID}, meta)
	})
	return partyID, err
}

// ConvertLead menjadikan lead pelanggan.
func (s *Service) ConvertLead(ctx context.Context, actor *auth.Actor, id string, in ConvertInput, meta system.AuditMeta) (*Lead, error) {
	if err := need(actor, "contacts:create", "sales_orders:create"); err != nil {
		return nil, err
	}
	if _, err := s.ensureCustomer(ctx, actor, id, strings.TrimSpace(in.PartyID), meta); err != nil {
		return nil, err
	}
	return loadLead(ctx, s.pool, actor, id, false)
}
