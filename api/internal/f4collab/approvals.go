package f4collab

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

var validTriggerKinds = map[string]bool{
	"amount":               true,
	"discount_percent":     true,
	"credit_limit":         true,
	"match_variance":       true,
	"stock_count_variance": true,
	"manual":               true,
}

var strictThresholdRe = regexp.MustCompile(`^-?\d{1,16}(\.\d{1,4})?$`)

func parseThresholdValue(raw string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, shared.BadRequest("nilai ambang batas tidak boleh kosong")
	}
	if !strictThresholdRe.MatchString(trimmed) {
		return decimal.Zero, shared.BadRequest("format nilai ambang batas tidak valid")
	}
	d, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, shared.BadRequest("format nilai ambang batas tidak valid")
	}
	return d, nil
}

// ApprovalRule represents a multi-level conditional approval rule (APR-03, APR-04).
type ApprovalRule struct {
	ID             string    `json:"id"`
	DocType        string    `json:"docType"`
	BranchID       *string   `json:"branchId"`
	MinAmount      string    `json:"minAmount"`
	Level          int       `json:"level"`
	TriggerKind    string    `json:"triggerKind"`
	ThresholdValue *string   `json:"thresholdValue"`
	RoleID         string    `json:"roleId"`
	RoleName       string    `json:"roleName,omitempty"`
	Active         bool      `json:"active"`
	CreatedBy      *string   `json:"createdBy,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// UpsertRuleInput creates or updates an approval rule.
type UpsertRuleInput struct {
	ID             string `json:"id"`
	DocType        string `json:"docType"`
	BranchID       string `json:"branchId"`
	MinAmount      string `json:"minAmount"`
	Level          int    `json:"level"`
	TriggerKind    string `json:"triggerKind"`
	ThresholdValue string `json:"thresholdValue"`
	RoleID         string `json:"roleId"`
	Active         *bool  `json:"active"`
}

// ApprovalStep represents one level in a multi-level approval workflow.
type ApprovalStep struct {
	ID            string     `json:"id"`
	RequestID     string     `json:"requestId"`
	Level         int        `json:"level"`
	RuleID        *string    `json:"ruleId"`
	RoleID        string     `json:"roleId"`
	RoleName      string     `json:"roleName,omitempty"`
	Status        string     `json:"status"`
	DecidedBy     *string    `json:"decidedBy"`
	DecidedByName *string    `json:"decidedByName,omitempty"`
	DecidedAt     *time.Time `json:"decidedAt"`
	Reason        *string    `json:"reason"`
}

// ApprovalRequestWithSteps represents an approval_request along with its ordered steps.
type ApprovalRequestWithSteps struct {
	ID               string          `json:"id"`
	DocType          string          `json:"docType"`
	DocID            string          `json:"docId"`
	DocNumber        *string         `json:"docNumber"`
	BranchID         string          `json:"branchId"`
	Amount           string          `json:"amount"`
	RuleID           *string         `json:"ruleId"`
	RequiredRoleID   string          `json:"requiredRoleId"`
	RequiredRoleName string          `json:"requiredRoleName,omitempty"`
	OnApproveStatus  string          `json:"onApproveStatus"`
	Status           string          `json:"status"`
	CurrentLevel     int             `json:"currentLevel"`
	MaxLevel         int             `json:"maxLevel"`
	TriggerKind      string          `json:"triggerKind"`
	RequestedBy      string          `json:"requestedBy"`
	RequestedByName  string          `json:"requestedByName,omitempty"`
	RequestedAt      time.Time       `json:"requestedAt"`
	DecidedBy        *string         `json:"decidedBy"`
	DecidedAt        *time.Time      `json:"decidedAt"`
	Reason           *string         `json:"reason"`
	Snapshot         json.RawMessage `json:"snapshot"`
	Payload          json.RawMessage `json:"payload"`
	Version          int             `json:"version"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
	Steps            []ApprovalStep  `json:"steps"`
}

// CreateMultiLevelRequestInput contains parameters for creating a multi-level approval request.
type CreateMultiLevelRequestInput struct {
	DocType         string          `json:"docType"`
	DocID           string          `json:"docId"`
	DocNumber       string          `json:"docNumber"`
	BranchID        string          `json:"branchId"`
	Amount          string          `json:"amount"`
	TriggerKind     string          `json:"triggerKind"`
	TriggerValue    string          `json:"triggerValue"`
	OnApproveStatus string          `json:"onApproveStatus"`
	RequestedBy     string          `json:"requestedBy"`
	Snapshot        json.RawMessage `json:"snapshot"`
	Payload         json.RawMessage `json:"payload"`
}

// ListRules lists approval rules filtered optionally by docType and triggerKind.
func (s *Service) ListRules(ctx context.Context, docType, triggerKind string) ([]ApprovalRule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.doc_type, r.branch_id, r.min_amount::text, r.level, r.trigger_kind,
		       r.threshold_value::text, r.role_id, COALESCE(ro.name, r.role_id), r.active,
		       r.created_by, r.created_at, r.updated_at
		FROM approval_rule r
		LEFT JOIN role ro ON ro.id = r.role_id
		WHERE ($1 = '' OR r.doc_type = $1)
		  AND ($2 = '' OR r.trigger_kind = $2)
		ORDER BY r.doc_type, r.trigger_kind, r.level ASC, r.min_amount ASC, r.id
	`, strings.TrimSpace(docType), strings.TrimSpace(triggerKind))
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	defer rows.Close()

	out := []ApprovalRule{}
	for rows.Next() {
		var r ApprovalRule
		if err := rows.Scan(
			&r.ID, &r.DocType, &r.BranchID, &r.MinAmount, &r.Level, &r.TriggerKind,
			&r.ThresholdValue, &r.RoleID, &r.RoleName, &r.Active,
			&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai aturan persetujuan.", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertRule creates a new approval rule or updates an existing one by ID.
func (s *Service) UpsertRule(ctx context.Context, actorID string, input UpsertRuleInput) (*ApprovalRule, error) {
	docType := strings.TrimSpace(input.DocType)
	if docType == "" {
		return nil, shared.BadRequest("docType wajib diisi.")
	}
	roleID := strings.TrimSpace(input.RoleID)
	if roleID == "" {
		return nil, shared.BadRequest("roleId wajib diisi.")
	}
	level := input.Level
	if level == 0 {
		level = 1
	}
	if level < 1 {
		return nil, shared.BadRequest("level minimal 1.")
	}
	triggerKind := strings.TrimSpace(input.TriggerKind)
	if triggerKind == "" {
		triggerKind = "amount"
	}
	if !validTriggerKinds[triggerKind] {
		return nil, shared.BadRequest("triggerKind tidak valid.")
	}

	minAmtStr := strings.TrimSpace(input.MinAmount)
	if minAmtStr == "" {
		minAmtStr = "0.00"
	}
	minAmt, err := shared.ParseMoney(minAmtStr)
	if err != nil || minAmt.IsNegative() {
		return nil, shared.BadRequest("minAmount tidak valid.")
	}

	var thresholdPtr *string
	if strings.TrimSpace(input.ThresholdValue) != "" {
		tv, err := parseThresholdValue(input.ThresholdValue)
		if err != nil || tv.IsNegative() {
			return nil, shared.BadRequest("thresholdValue tidak valid.")
		}
		formatted := tv.StringFixed(4)
		thresholdPtr = &formatted
	}

	active := true
	if input.Active != nil {
		active = *input.Active
	}
	branchID := strPtr(input.BranchID)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM role WHERE id = $1)`, roleID).Scan(&exists); err != nil {
		return nil, shared.Internal("Gagal memeriksa peran.", err)
	}
	if !exists {
		return nil, shared.BadRequest("Peran penyetuju tidak ditemukan.")
	}
	if branchID != nil {
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM branch WHERE id = $1)`, *branchID).Scan(&exists); err != nil {
			return nil, shared.Internal("Gagal memeriksa cabang.", err)
		}
		if !exists {
			return nil, shared.BadRequest("Cabang tidak ditemukan.")
		}
	}

	id := strings.TrimSpace(input.ID)
	var before *ApprovalRule
	action := "create"
	if id == "" {
		id = shared.NewID("arule")
		_, err = tx.Exec(ctx, `
			INSERT INTO approval_rule (id, doc_type, branch_id, min_amount, level, trigger_kind, threshold_value, role_id, active, created_by)
			VALUES ($1, $2, $3, $4::numeric, $5, $6, $7::numeric, $8, $9, $10)
		`, id, docType, branchID, shared.FormatMoney(minAmt), level, triggerKind, thresholdPtr, roleID, active, strPtr(actorID))
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan aturan persetujuan.", err)
		}
	} else {
		action = "update"
		old, qErr := scanRuleTx(ctx, tx, id)
		if qErr != nil {
			if errors.Is(qErr, pgx.ErrNoRows) {
				return nil, shared.NotFound("Aturan persetujuan tidak ditemukan.")
			}
			return nil, shared.Internal("Gagal membaca aturan persetujuan.", qErr)
		}
		before = old
		_, err = tx.Exec(ctx, `
			UPDATE approval_rule
			SET doc_type = $2, branch_id = $3, min_amount = $4::numeric, level = $5,
			    trigger_kind = $6, threshold_value = $7::numeric, role_id = $8, active = $9, updated_at = now()
			WHERE id = $1
		`, id, docType, branchID, shared.FormatMoney(minAmt), level, triggerKind, thresholdPtr, roleID, active)
		if err != nil {
			return nil, shared.Internal("Gagal memperbarui aturan persetujuan.", err)
		}
	}

	out, err := scanRuleTx(ctx, tx, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	if err := writeAuditTx(ctx, tx, actorID, action, "approval_rule", &id, branchID, before, out, ""); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return out, nil
}

func scanRuleTx(ctx context.Context, tx pgx.Tx, id string) (*ApprovalRule, error) {
	var r ApprovalRule
	err := tx.QueryRow(ctx, `
		SELECT r.id, r.doc_type, r.branch_id, r.min_amount::text, r.level, r.trigger_kind,
		       r.threshold_value::text, r.role_id, COALESCE(ro.name, r.role_id), r.active,
		       r.created_by, r.created_at, r.updated_at
		FROM approval_rule r
		LEFT JOIN role ro ON ro.id = r.role_id
		WHERE r.id = $1
	`, id).Scan(
		&r.ID, &r.DocType, &r.BranchID, &r.MinAmount, &r.Level, &r.TriggerKind,
		&r.ThresholdValue, &r.RoleID, &r.RoleName, &r.Active,
		&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// CreateMultiLevelRequest matches active rules ordered by level ASC for doc_type + branch_id + trigger_kind
// and creates an approval_request plus approval_step rows for each matched level inside tx.
func (s *Service) CreateMultiLevelRequest(ctx context.Context, tx pgx.Tx, input CreateMultiLevelRequestInput) (*ApprovalRequestWithSteps, error) {
	docType := strings.TrimSpace(input.DocType)
	docID := strings.TrimSpace(input.DocID)
	branchID := strings.TrimSpace(input.BranchID)
	requestedBy := strings.TrimSpace(input.RequestedBy)
	if docType == "" || docID == "" || branchID == "" || requestedBy == "" {
		return nil, shared.BadRequest("docType, docId, branchId, dan requestedBy wajib diisi.")
	}
	triggerKind := strings.TrimSpace(input.TriggerKind)
	if triggerKind == "" {
		triggerKind = "amount"
	}
	if !validTriggerKinds[triggerKind] {
		return nil, shared.BadRequest("triggerKind tidak valid.")
	}
	amtStr := strings.TrimSpace(input.Amount)
	if amtStr == "" {
		amtStr = "0.00"
	}
	amt, err := shared.ParseMoney(amtStr)
	if err != nil || amt.IsNegative() {
		return nil, shared.BadRequest("amount tidak valid.")
	}

	triggerVal := amt
	if strings.TrimSpace(input.TriggerValue) != "" {
		tv, tErr := parseThresholdValue(input.TriggerValue)
		if tErr != nil || tv.IsNegative() {
			return nil, shared.BadRequest("triggerValue tidak valid.")
		}
		triggerVal = tv
	}

	onApproveStatus := strings.TrimSpace(input.OnApproveStatus)
	if onApproveStatus == "" {
		onApproveStatus = "approved"
	}
	snapshot := input.Snapshot
	if len(snapshot) == 0 {
		snapshot = json.RawMessage(`{}`)
	}
	payload := input.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}

	rows, err := tx.Query(ctx, `
		SELECT id, level, role_id, min_amount::text, threshold_value::text, branch_id
		FROM approval_rule
		WHERE active = true
		  AND doc_type = $1
		  AND trigger_kind = $2
		  AND (branch_id IS NULL OR branch_id = $3)
		ORDER BY level ASC, (branch_id IS NULL) ASC, min_amount DESC, id ASC
	`, docType, triggerKind, branchID)
	if err != nil {
		return nil, shared.Internal("Gagal mencari aturan persetujuan.", err)
	}
	defer rows.Close()

	type matchedRule struct {
		ID       string
		Level    int
		RoleID   string
		BranchID *string
	}
	selectedByLevel := map[int]matchedRule{}
	var levels []int

	for rows.Next() {
		var id, roleID, minAmtText string
		var level int
		var thresholdText, ruleBranchID *string
		if err := rows.Scan(&id, &level, &roleID, &minAmtText, &thresholdText, &ruleBranchID); err != nil {
			return nil, shared.Internal("Gagal memindai aturan persetujuan.", err)
		}
		// Match condition: for 'manual', always matches. Otherwise check threshold_value (if set) or min_amount.
		matches := triggerKind == "manual"
		if !matches {
			if thresholdText != nil && *thresholdText != "" {
				th, pErr := decimal.NewFromString(*thresholdText)
				if pErr == nil && triggerVal.GreaterThanOrEqual(th) {
					matches = true
				}
			} else {
				ma, pErr := decimal.NewFromString(minAmtText)
				if pErr == nil && amt.GreaterThanOrEqual(ma) {
					matches = true
				}
			}
		}
		if !matches {
			continue
		}
		// Pick the most specific rule per level (branch-specific beats global, highest min_amount first due to ORDER BY).
		if _, exists := selectedByLevel[level]; !exists {
			selectedByLevel[level] = matchedRule{ID: id, Level: level, RoleID: roleID, BranchID: ruleBranchID}
			levels = append(levels, level)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca aturan persetujuan.", err)
	}
	if len(levels) == 0 {
		return nil, shared.NotFound("Tidak ada aturan persetujuan aktif yang cocok.")
	}

	firstRule := selectedByLevel[levels[0]]
	maxLevel := levels[len(levels)-1]
	reqID := shared.NewID("areq")

	_, err = tx.Exec(ctx, `
		INSERT INTO approval_request (
			id, doc_type, doc_id, doc_number, branch_id, amount,
			rule_id, required_role_id, on_approve_status, status,
			current_level, max_level, trigger_kind,
			requested_by, snapshot, payload
		) VALUES (
			$1, $2, $3, $4, $5, $6::numeric,
			$7, $8, $9, 'menunggu',
			$10, $11, $12,
			$13, $14, $15
		)
	`, reqID, docType, docID, strPtr(input.DocNumber), branchID, shared.FormatMoney(amt),
		firstRule.ID, firstRule.RoleID, onApproveStatus,
		firstRule.Level, maxLevel, triggerKind,
		requestedBy, snapshot, payload)
	if err != nil {
		return nil, shared.Conflict("Permintaan persetujuan untuk dokumen ini sudah menunggu atau gagal dibuat.")
	}

	for _, lvl := range levels {
		mr := selectedByLevel[lvl]
		stepID := shared.NewID("astep")
		if _, err := tx.Exec(ctx, `
			INSERT INTO approval_step (id, request_id, level, rule_id, role_id, status)
			VALUES ($1, $2, $3, $4, $5, 'menunggu')
		`, stepID, reqID, mr.Level, mr.ID, mr.RoleID); err != nil {
			return nil, shared.Internal("Gagal membuat tahapan persetujuan.", err)
		}
	}

	if err := writeAuditTx(ctx, tx, requestedBy, "create_approval_request", "approval_request", &reqID, &branchID, nil, map[string]any{
		"docType":      docType,
		"docId":        docID,
		"triggerKind":  triggerKind,
		"currentLevel": firstRule.Level,
		"maxLevel":     maxLevel,
		"stepCount":    len(levels),
	}, ""); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log.", err)
	}

	return getRequestWithStepsTx(ctx, tx, reqID)
}

// GetRequestWithSteps loads an approval request and all its ordered approval steps.
func (s *Service) GetRequestWithSteps(ctx context.Context, requestID string) (*ApprovalRequestWithSteps, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return getRequestWithStepsTx(ctx, tx, requestID)
}

func getRequestWithStepsTx(ctx context.Context, tx pgx.Tx, requestID string) (*ApprovalRequestWithSteps, error) {
	var req ApprovalRequestWithSteps
	err := tx.QueryRow(ctx, `
		SELECT ar.id, ar.doc_type, ar.doc_id, ar.doc_number, ar.branch_id, ar.amount::text,
		       ar.rule_id, ar.required_role_id, COALESCE(ro.name, ar.required_role_id),
		       ar.on_approve_status, ar.status, ar.current_level, ar.max_level, ar.trigger_kind,
		       ar.requested_by, COALESCE(u.name, ar.requested_by), ar.requested_at,
		       ar.decided_by, ar.decided_at, ar.reason, ar.snapshot, ar.payload,
		       ar.version, ar.created_at, ar.updated_at
		FROM approval_request ar
		LEFT JOIN role ro ON ro.id = ar.required_role_id
		LEFT JOIN app_user u ON u.id = ar.requested_by
		WHERE ar.id = $1
	`, strings.TrimSpace(requestID)).Scan(
		&req.ID, &req.DocType, &req.DocID, &req.DocNumber, &req.BranchID, &req.Amount,
		&req.RuleID, &req.RequiredRoleID, &req.RequiredRoleName,
		&req.OnApproveStatus, &req.Status, &req.CurrentLevel, &req.MaxLevel, &req.TriggerKind,
		&req.RequestedBy, &req.RequestedByName, &req.RequestedAt,
		&req.DecidedBy, &req.DecidedAt, &req.Reason, &req.Snapshot, &req.Payload,
		&req.Version, &req.CreatedAt, &req.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Permintaan persetujuan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca permintaan persetujuan.", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT st.id, st.request_id, st.level, st.rule_id, st.role_id,
		       COALESCE(ro.name, st.role_id), st.status, st.decided_by,
		       u.name, st.decided_at, st.reason
		FROM approval_step st
		LEFT JOIN role ro ON ro.id = st.role_id
		LEFT JOIN app_user u ON u.id = st.decided_by
		WHERE st.request_id = $1
		ORDER BY st.level ASC
	`, req.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca tahapan persetujuan.", err)
	}
	defer rows.Close()

	req.Steps = []ApprovalStep{}
	for rows.Next() {
		var st ApprovalStep
		if err := rows.Scan(
			&st.ID, &st.RequestID, &st.Level, &st.RuleID, &st.RoleID,
			&st.RoleName, &st.Status, &st.DecidedBy,
			&st.DecidedByName, &st.DecidedAt, &st.Reason,
		); err != nil {
			return nil, shared.Internal("Gagal memindai tahapan persetujuan.", err)
		}
		req.Steps = append(req.Steps, st)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca tahapan persetujuan.", err)
	}
	return &req, nil
}

// DecideStep approves, rejects, or returns the current pending step of an approval request.
// Enforces no self-approval and verifies actorRoleIDs contains the role required for current_level.
func (s *Service) DecideStep(ctx context.Context, actorID string, actorRoleIDs []string, requestID, decision, reason string) (*ApprovalRequestWithSteps, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return nil, shared.Unauthenticated("Pengguna tidak terautentikasi.")
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, shared.BadRequest("requestID wajib diisi.")
	}

	var stepStatus string
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "setujui", "disetujui", "approve":
		stepStatus = "disetujui"
	case "tolak", "ditolak", "reject":
		stepStatus = "ditolak"
	case "kembalikan", "dikembalikan", "return":
		stepStatus = "dikembalikan"
	default:
		return nil, shared.BadRequest("Keputusan harus salah satu dari: setujui, tolak, kembalikan.")
	}
	reason = strings.TrimSpace(reason)
	if (stepStatus == "ditolak" || stepStatus == "dikembalikan") && reason == "" {
		return nil, shared.BadRequest("Alasan wajib diisi untuk penolakan atau pengembalian.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, requestedBy, branchID, requiredRoleID string
	var currentLevel, maxLevel int
	err = tx.QueryRow(ctx, `
		SELECT status, requested_by, branch_id, required_role_id, current_level, max_level
		FROM approval_request
		WHERE id = $1
		FOR UPDATE
	`, requestID).Scan(&status, &requestedBy, &branchID, &requiredRoleID, &currentLevel, &maxLevel)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Permintaan persetujuan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci permintaan persetujuan.", err)
	}
	if status != "menunggu" {
		return nil, shared.Conflict("Permintaan persetujuan sudah diputuskan sebelumnya.")
	}
	if requestedBy == actorID {
		return nil, shared.Forbidden("Pembuat permintaan tidak boleh menyetujui permintaannya sendiri.")
	}

	var stepID, stepRoleID, curStepStatus string
	err = tx.QueryRow(ctx, `
		SELECT id, role_id, status
		FROM approval_step
		WHERE request_id = $1 AND level = $2
		FOR UPDATE
	`, requestID, currentLevel).Scan(&stepID, &stepRoleID, &curStepStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Conflict("Tahap persetujuan aktif tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci tahap persetujuan.", err)
	}
	if curStepStatus != "menunggu" {
		return nil, shared.Conflict("Tahap persetujuan ini sudah diputuskan.")
	}
	if !containsStr(actorRoleIDs, stepRoleID) {
		return nil, shared.Forbidden("Anda tidak memiliki peran yang diwajibkan untuk menyetujui tahap ini.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE approval_step
		SET status = $2, decided_by = $3, decided_at = now(), reason = $4
		WHERE id = $1
	`, stepID, stepStatus, actorID, strPtr(reason)); err != nil {
		return nil, shared.Internal("Gagal memperbarui tahap persetujuan.", err)
	}

	before := map[string]any{
		"status":         status,
		"currentLevel":   currentLevel,
		"requiredRoleId": requiredRoleID,
	}
	var after map[string]any

	if stepStatus == "disetujui" {
		var nextLevel int
		var nextRoleID string
		var nextRuleID *string
		nextErr := tx.QueryRow(ctx, `
			SELECT level, role_id, rule_id
			FROM approval_step
			WHERE request_id = $1 AND level > $2 AND status = 'menunggu'
			ORDER BY level ASC
			LIMIT 1
		`, requestID, currentLevel).Scan(&nextLevel, &nextRoleID, &nextRuleID)
		if nextErr == nil {
			if _, err := tx.Exec(ctx, `
				UPDATE approval_request
				SET current_level = $2, required_role_id = $3, rule_id = $4, version = version + 1, updated_at = now()
				WHERE id = $1
			`, requestID, nextLevel, nextRoleID, nextRuleID); err != nil {
				return nil, shared.Internal("Gagal memajukan level persetujuan.", err)
			}
			after = map[string]any{
				"status":         "menunggu",
				"decidedLevel":   currentLevel,
				"stepStatus":     stepStatus,
				"currentLevel":   nextLevel,
				"requiredRoleId": nextRoleID,
			}
		} else if errors.Is(nextErr, pgx.ErrNoRows) {
			if _, err := tx.Exec(ctx, `
				UPDATE approval_request
				SET status = 'disetujui', decided_by = $2, decided_at = now(), reason = $3, version = version + 1, updated_at = now()
				WHERE id = $1
			`, requestID, actorID, strPtr(reason)); err != nil {
				return nil, shared.Internal("Gagal menyelesaikan persetujuan.", err)
			}
			after = map[string]any{
				"status":       "disetujui",
				"decidedLevel": currentLevel,
				"stepStatus":   stepStatus,
				"maxLevel":     maxLevel,
			}
		} else {
			return nil, shared.Internal("Gagal mencari tahap persetujuan berikutnya.", nextErr)
		}
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE approval_request
			SET status = $2, decided_by = $3, decided_at = now(), reason = $4, version = version + 1, updated_at = now()
			WHERE id = $1
		`, requestID, stepStatus, actorID, strPtr(reason)); err != nil {
			return nil, shared.Internal("Gagal memperbarui status permintaan persetujuan.", err)
		}
		after = map[string]any{
			"status":       stepStatus,
			"decidedLevel": currentLevel,
			"stepStatus":   stepStatus,
		}
	}

	if err := writeAuditTx(ctx, tx, actorID, "decide_approval_step", "approval_request", &requestID, &branchID, before, after, reason); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log.", err)
	}

	out, err := getRequestWithStepsTx(ctx, tx, requestID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return out, nil
}
