package inventory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// LedgerJournalLine represents a single debit or credit line posted via JournalPoster.
type LedgerJournalLine struct {
	AccountID string
	BranchID  string
	Debit     decimal.Decimal
	Credit    decimal.Decimal
	Memo      string
}

// JournalPoster decouples inventory from accounting to avoid import cycles.
type JournalPoster interface {
	PostJournalTx(
		ctx context.Context,
		tx pgx.Tx,
		actor *auth.Actor,
		docType, docID, purpose, postingDate, memo string,
		isOpening bool,
		lines []LedgerJournalLine,
		meta system.AuditMeta,
	) (entryID string, err error)
}

// Service implements inventory ledger, stock documents, and valuation reports.
type Service struct {
	pool    *pgxpool.Pool
	journal JournalPoster
}

// NewService constructs a new inventory Service.
func NewService(pool *pgxpool.Pool, journal JournalPoster) *Service {
	return &Service{pool: pool, journal: journal}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514"
}

// StockAllocation represents a batch/serial slice of a document line (INV-19).
type StockAllocation struct {
	ID         string          `json:"id,omitempty"`
	BatchID    *string         `json:"batchId,omitempty"`
	SerialID   *string         `json:"serialId,omitempty"`
	BatchNo    *string         `json:"batchNo,omitempty"`
	SerialNo   *string         `json:"serialNo,omitempty"`
	MfgDate    *string         `json:"mfgDate,omitempty"`
	ExpiryDate *string         `json:"expiryDate,omitempty"`
	BaseQty    decimal.Decimal `json:"-"`
	QtyStr     string          `json:"baseQty,omitempty"`
}

// StockMovementInput describes an atomic movement into or out of a single item+warehouse.
type StockMovementInput struct {
	ItemID           string
	WarehouseID      string
	BranchID         string
	PostingAt        time.Time
	PostingDate      string
	SourceType       string
	SourceID         string
	SourceLineID     string
	QtyDelta         decimal.Decimal  // >0 incoming, <0 outgoing
	UnitCost         decimal.Decimal  // required for incoming unless IsBonusSample
	ValueDelta       *decimal.Decimal // optional explicit value override (e.g. receive transfer / cancel opening)
	IsBonusSample    bool
	BlockExpired     bool   // BR-19: block expired batch on outward movement
	SerialStatusOut  string // default "terkirim"
	SerialStatusIn   string // default "di_gudang"
	SupplierID       *string
	CustomerID       *string
	ReversesID       *string
	AllowHoldQuality bool
	Allocations      []StockAllocation
}

// StockMovementResult returns the computed ledger effect of ApplyStockMovementTx.
type StockMovementResult struct {
	LedgerIDs  []string
	UnitCost   decimal.Decimal
	ValueDelta decimal.Decimal
	NewQty     decimal.Decimal
	NewValue   decimal.Decimal
}

// ComputeMovingAverageIn computes new balance and value delta for an incoming movement (BR-03, BR-21).
func ComputeMovingAverageIn(
	balQty decimal.Decimal,
	balValue decimal.Decimal,
	inQty decimal.Decimal,
	unitCost decimal.Decimal,
	isBonusSample bool,
) (valueDelta decimal.Decimal, newQty decimal.Decimal, newValue decimal.Decimal, err error) {
	if !inQty.IsPositive() {
		return decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Jumlah masuk harus lebih dari 0.")
	}
	if unitCost.IsNegative() {
		return decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Harga pokok masuk tidak boleh negatif.")
	}
	if unitCost.IsZero() && !isBonusSample {
		return decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Harga pokok masuk tidak boleh nol kecuali ditandai bonus/sampel.")
	}
	if isBonusSample && unitCost.IsZero() {
		valueDelta = decimal.Zero
	} else {
		valueDelta = shared.RoundMoney(inQty.Mul(unitCost))
	}
	newQty = balQty.Add(inQty)
	newValue = balValue.Add(valueDelta)
	return valueDelta, newQty, newValue, nil
}

// ComputeMovingAverageOut computes unit cost, value delta, and new balance for an outgoing movement (BR-01, BR-03, AC-02, AC-35).
func ComputeMovingAverageOut(
	balQty decimal.Decimal,
	balValue decimal.Decimal,
	outQty decimal.Decimal,
) (unitCost decimal.Decimal, valueDelta decimal.Decimal, newQty decimal.Decimal, newValue decimal.Decimal, err error) {
	if !outQty.IsPositive() {
		return decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, shared.BadRequest("Jumlah keluar harus lebih dari 0.")
	}
	if balQty.LessThan(outQty) {
		return decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, shared.Conflict(
			fmt.Sprintf("Stok tidak mencukupi: tersedia %s, diminta %s.", balQty.StringFixed(6), outQty.StringFixed(6)),
		)
	}
	newQty = balQty.Sub(outQty)
	if newQty.IsZero() {
		// Drain entire remaining value so zero qty always has zero value (BR-03, AC-02, AC-35).
		valueDelta = balValue.Neg()
		newValue = decimal.Zero
		unitCost = balValue.DivRound(outQty, 6)
		return unitCost, valueDelta, newQty, newValue, nil
	}
	unitCost = balValue.DivRound(balQty, 6)
	rawOutVal := shared.RoundMoney(outQty.Mul(balValue).DivRound(balQty, 12))
	if rawOutVal.GreaterThan(balValue) {
		rawOutVal = balValue
	}
	valueDelta = rawOutVal.Neg()
	newValue = balValue.Add(valueDelta)
	return unitCost, valueDelta, newQty, newValue, nil
}

// ValidateAllocationSum ensures allocation base quantities equal line base quantity (INV-19, AC-33).
func ValidateAllocationSum(baseQty decimal.Decimal, allocs []StockAllocation) error {
	if !baseQty.IsPositive() {
		return shared.BadRequest("Kuantitas dasar harus lebih dari 0.")
	}
	if len(allocs) == 0 {
		return shared.BadRequest("Alokasi batch/serial wajib diisi untuk barang terlacak.")
	}
	sum := decimal.Zero
	for _, a := range allocs {
		if !a.BaseQty.IsPositive() {
			return shared.BadRequest("Kuantitas pada setiap alokasi batch/serial harus lebih dari 0.")
		}
		sum = sum.Add(a.BaseQty)
	}
	if !sum.Equal(baseQty) {
		return shared.BadRequest(
			fmt.Sprintf("Total alokasi (%s) tidak sama dengan kuantitas baris (%s).", sum.StringFixed(6), baseQty.StringFixed(6)),
		)
	}
	return nil
}

// ApplyStockMovementTx locks stock rows in strict order (stock_balance -> stock_batch_balance -> serial),
// validates all inventory business rules, updates balances, and appends stock_ledger rows.
func ApplyStockMovementTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, in StockMovementInput) (*StockMovementResult, error) {
	if in.QtyDelta.IsZero() {
		return nil, shared.BadRequest("Perubahan kuantitas tidak boleh nol.")
	}
	if in.PostingAt.IsZero() {
		in.PostingAt = time.Now().UTC()
	}
	if in.PostingDate == "" {
		in.PostingDate = in.PostingAt.UTC().Format("2006-01-02")
	}

	var hasBatch, hasSerial, hasExpiry bool
	var itemType, itemSKU string
	err := tx.QueryRow(ctx, `
		SELECT sku, item_type, has_batch, has_serial, has_expiry
		FROM item
		WHERE id = $1
	`, in.ItemID).Scan(&itemSKU, &itemType, &hasBatch, &hasSerial, &hasExpiry)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca data barang.", err)
	}
	if itemType != "stock" {
		return nil, shared.BadRequest("Barang jasa tidak dapat memiliki pergerakan stok: " + itemSKU)
	}

	isIncoming := in.QtyDelta.IsPositive()
	absQty := in.QtyDelta.Abs()

	// Quarantine stock is not yet (or no longer) fit to sell or consume. It only
	// leaves through inspection, transfer, adjustment, or a return to the supplier.
	if !isIncoming {
		switch in.SourceType {
		case "delivery_note", "sales_invoice", "pos_sale", "repack", "mfg_material_issue", "mfg_subcontract_send":
			var quarantine bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM warehouse WHERE id = $1 AND type = 'quarantine')`, in.WarehouseID).Scan(&quarantine); err != nil {
				return nil, shared.Internal("Gagal membaca gudang.", err)
			}
			if quarantine {
				return nil, shared.Conflict("Barang di gudang karantina tidak dapat dijual atau dipakai.")
			}
		}
	}

	if hasBatch || hasSerial {
		if err := ValidateAllocationSum(absQty, in.Allocations); err != nil {
			return nil, err
		}
	}
	if hasSerial {
		if !absQty.Equal(absQty.Truncate(0)) {
			return nil, shared.BadRequest("Kuantitas barang berserial harus berupa bilangan bulat.")
		}
		if int64(len(in.Allocations)) != absQty.IntPart() {
			return nil, shared.BadRequest(
				fmt.Sprintf("Jumlah nomor seri (%d) harus sama dengan kuantitas dasar (%s).", len(in.Allocations), absQty.StringFixed(0)),
			)
		}
		seenSerial := make(map[string]bool, len(in.Allocations))
		for _, a := range in.Allocations {
			if !a.BaseQty.Equal(decimal.NewFromInt(1)) {
				return nil, shared.BadRequest("Setiap baris alokasi serial harus memiliki kuantitas 1.")
			}
			sn := ""
			if a.SerialNo != nil {
				sn = strings.TrimSpace(*a.SerialNo)
			}
			sid := ""
			if a.SerialID != nil {
				sid = strings.TrimSpace(*a.SerialID)
			}
			if sn == "" && sid == "" {
				return nil, shared.BadRequest("Nomor seri wajib diisi pada setiap alokasi.")
			}
			key := sid
			if sn != "" {
				key = "no:" + strings.ToLower(sn)
			}
			if seenSerial[key] {
				return nil, shared.Conflict("Nomor seri duplikat dalam satu baris: " + sn)
			}
			seenSerial[key] = true
		}
	}

	// 1. Lock stock_balance (upsert zero row if missing, then SELECT ... FOR UPDATE).
	if _, err := tx.Exec(ctx, `
		INSERT INTO stock_balance (item_id, warehouse_id, qty, value, reserved_qty)
		VALUES ($1, $2, 0.000000, 0.00, 0.000000)
		ON CONFLICT (item_id, warehouse_id) DO NOTHING
	`, in.ItemID, in.WarehouseID); err != nil {
		return nil, shared.Internal("Gagal menyiapkan saldo stok.", err)
	}

	var balQtyStr, balValStr string
	var lastPostingAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT qty::text, value::text, last_posting_at
		FROM stock_balance
		WHERE item_id = $1 AND warehouse_id = $2
		FOR UPDATE
	`, in.ItemID, in.WarehouseID).Scan(&balQtyStr, &balValStr, &lastPostingAt)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci saldo stok.", err)
	}
	balQty, _ := decimal.NewFromString(balQtyStr)
	balVal, _ := decimal.NewFromString(balValStr)

	// BR-02: reject backdating earlier than last_posting_at for item-warehouse.
	if lastPostingAt != nil && in.PostingAt.Before(*lastPostingAt) {
		return nil, shared.Conflict(
			fmt.Sprintf("Posting mundur ditolak untuk barang %s di gudang ini. Posting terakhir: %s.", itemSKU, shared.FormatWIB(*lastPostingAt)),
		)
	}

	// Compute valuation using moving average (BR-03, BR-21, AC-02, AC-35).
	var unitCost, valueDelta, newQty, newVal decimal.Decimal
	if isIncoming {
		if in.ValueDelta != nil {
			vd := shared.RoundMoney(*in.ValueDelta)
			if vd.IsNegative() {
				return nil, shared.BadRequest("Nilai masuk tidak boleh negatif.")
			}
			if vd.IsZero() && !in.IsBonusSample {
				return nil, shared.BadRequest("Nilai masuk tidak boleh nol kecuali bonus/sampel.")
			}
			valueDelta = vd
			newQty = balQty.Add(absQty)
			newVal = balVal.Add(valueDelta)
			unitCost = valueDelta.DivRound(absQty, 6)
		} else {
			valueDelta, newQty, newVal, err = ComputeMovingAverageIn(balQty, balVal, absQty, in.UnitCost, in.IsBonusSample)
			if err != nil {
				return nil, err
			}
			unitCost = in.UnitCost.Round(6)
		}
	} else {
		if in.ValueDelta != nil {
			if balQty.LessThan(absQty) {
				return nil, shared.Conflict(
					fmt.Sprintf("Stok tidak mencukupi: tersedia %s, diminta %s.", balQty.StringFixed(6), absQty.StringFixed(6)),
				)
			}
			vd := shared.RoundMoney(*in.ValueDelta)
			if vd.IsPositive() {
				vd = vd.Neg()
			}
			newQty = balQty.Sub(absQty)
			if newQty.IsZero() {
				valueDelta = balVal.Neg()
				newVal = decimal.Zero
			} else {
				if vd.Abs().GreaterThan(balVal) {
					vd = balVal.Neg()
				}
				valueDelta = vd
				newVal = balVal.Add(valueDelta)
			}
			unitCost = valueDelta.Abs().DivRound(absQty, 6)
		} else {
			unitCost, valueDelta, newQty, newVal, err = ComputeMovingAverageOut(balQty, balVal, absQty)
			if err != nil {
				return nil, err
			}
		}
	}

	// 2. Resolve and lock batches in sorted batch_id order (BR-15, BR-19, INV-19).
	resolvedAllocs := make([]StockAllocation, len(in.Allocations))
	copy(resolvedAllocs, in.Allocations)
	batchExpiryMap := map[string]*string{}

	if hasBatch {
		// First resolve batch IDs (create on incoming if needed).
		batchDeltaByID := map[string]decimal.Decimal{}
		for i := range resolvedAllocs {
			a := &resolvedAllocs[i]
			batchID, expiryDate, err := resolveOrCreateBatchTx(ctx, tx, in.ItemID, hasExpiry, isIncoming, a, in.SupplierID, in.SourceID)
			if err != nil {
				return nil, err
			}
			a.BatchID = &batchID
			batchExpiryMap[batchID] = expiryDate
			if isIncoming {
				batchDeltaByID[batchID] = batchDeltaByID[batchID].Add(a.BaseQty)
			} else {
				batchDeltaByID[batchID] = batchDeltaByID[batchID].Sub(a.BaseQty)
			}
		}

		// Sort batch IDs to prevent deadlocks.
		sortedBatchIDs := make([]string, 0, len(batchDeltaByID))
		for bid := range batchDeltaByID {
			sortedBatchIDs = append(sortedBatchIDs, bid)
		}
		sort.Strings(sortedBatchIDs)

		for _, bid := range sortedBatchIDs {
			var qualityStatus string
			var expiryStr *string
			if err := tx.QueryRow(ctx, `
				SELECT quality_status, expiry_date::text
				FROM batch
				WHERE id = $1
				FOR SHARE
			`, bid).Scan(&qualityStatus, &expiryStr); err != nil {
				return nil, shared.Internal("Gagal membaca batch.", err)
			}

			if !isIncoming {
				if !in.AllowHoldQuality && qualityStatus != "tersedia" {
					return nil, shared.Conflict("Batch berstatus " + qualityStatus + " dan tidak dapat dikeluarkan.")
				}
				if in.BlockExpired && expiryStr != nil && *expiryStr < in.PostingDate {
					return nil, shared.Conflict("Batch sudah kedaluwarsa (" + *expiryStr + ") dan diblokir untuk pengeluaran.")
				}
			}

			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_batch_balance (item_id, warehouse_id, batch_id, qty)
				VALUES ($1, $2, $3, 0.000000)
				ON CONFLICT (item_id, warehouse_id, batch_id) DO NOTHING
			`, in.ItemID, in.WarehouseID, bid); err != nil {
				return nil, shared.Internal("Gagal menyiapkan saldo batch.", err)
			}
			var bqStr string
			if err := tx.QueryRow(ctx, `
				SELECT qty::text
				FROM stock_batch_balance
				WHERE item_id = $1 AND warehouse_id = $2 AND batch_id = $3
				FOR UPDATE
			`, in.ItemID, in.WarehouseID, bid).Scan(&bqStr); err != nil {
				return nil, shared.Internal("Gagal mengunci saldo batch.", err)
			}
			bq, _ := decimal.NewFromString(bqStr)
			newBQ := bq.Add(batchDeltaByID[bid])
			if newBQ.IsNegative() {
				return nil, shared.Conflict(
					fmt.Sprintf("Stok batch tidak mencukupi: tersedia %s, perubahan %s.", bq.StringFixed(6), batchDeltaByID[bid].StringFixed(6)),
				)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE stock_batch_balance
				SET qty = $4::numeric, updated_at = now()
				WHERE item_id = $1 AND warehouse_id = $2 AND batch_id = $3
			`, in.ItemID, in.WarehouseID, bid, shared.FormatQty(newBQ)); err != nil {
				return nil, shared.Internal("Gagal memperbarui saldo batch.", err)
			}
		}
	}

	// 3. Resolve and lock serials in sorted id order (INV-11, AC-32).
	if hasSerial {
		statusOut := in.SerialStatusOut
		if statusOut == "" {
			statusOut = "terkirim"
		}
		statusIn := in.SerialStatusIn
		if statusIn == "" {
			statusIn = "di_gudang"
		}

		if isIncoming {
			for i := range resolvedAllocs {
				a := &resolvedAllocs[i]
				sn := ""
				if a.SerialNo != nil {
					sn = strings.TrimSpace(*a.SerialNo)
				}
				var existingID, existingStatus string
				var existingWH *string
				err := tx.QueryRow(ctx, `
					SELECT id, status, warehouse_id
					FROM serial
					WHERE item_id = $1 AND serial_no = $2
					FOR UPDATE
				`, in.ItemID, sn).Scan(&existingID, &existingStatus, &existingWH)
				if err == nil {
					// Existing serial: only allow moving in if currently in transit (two-step transfer) or explicit SerialID match.
					if existingStatus == "dalam_perjalanan" || (a.SerialID != nil && *a.SerialID == existingID && existingStatus != "di_gudang") {
						if _, err := tx.Exec(ctx, `
							UPDATE serial
							SET warehouse_id = $2, status = $3, updated_at = now()
							WHERE id = $1
						`, existingID, in.WarehouseID, statusIn); err != nil {
							return nil, shared.Internal("Gagal memperbarui status serial.", err)
						}
						a.SerialID = &existingID
						continue
					}
					return nil, shared.Conflict("Nomor seri sudah ada: " + sn + ".")
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return nil, shared.Internal("Gagal memeriksa nomor seri.", err)
				}

				sid := shared.NewID("ser")
				var inheritedExpiry *string
				if a.BatchID != nil {
					inheritedExpiry = batchExpiryMap[*a.BatchID]
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO serial (id, item_id, serial_no, batch_id, warehouse_id, status, quality_status, unit_cost_in, supplier_id, warranty_until)
					VALUES ($1, $2, $3, $4, $5, $6, 'tersedia', $7::numeric, $8, $9::date)
				`, sid, in.ItemID, sn, a.BatchID, in.WarehouseID, statusIn, unitCost.StringFixed(6), in.SupplierID, inheritedExpiry); err != nil {
					if isUniqueViolation(err) {
						return nil, shared.Conflict("Nomor seri sudah ada: " + sn + ".")
					}
					return nil, shared.Internal("Gagal membuat nomor seri.", err)
				}
				a.SerialID = &sid
			}
		} else {
			// Resolve IDs first, sort by id to lock deterministically.
			type serRef struct {
				idx int
				id  string
			}
			refs := make([]serRef, 0, len(resolvedAllocs))
			for i := range resolvedAllocs {
				a := &resolvedAllocs[i]
				var sid string
				if a.SerialID != nil && *a.SerialID != "" {
					sid = *a.SerialID
				} else if a.SerialNo != nil && strings.TrimSpace(*a.SerialNo) != "" {
					if err := tx.QueryRow(ctx, `
						SELECT id FROM serial WHERE item_id = $1 AND serial_no = $2
					`, in.ItemID, strings.TrimSpace(*a.SerialNo)).Scan(&sid); err != nil {
						if errors.Is(err, pgx.ErrNoRows) {
							return nil, shared.NotFound("Nomor seri tidak ditemukan: " + strings.TrimSpace(*a.SerialNo))
						}
						return nil, shared.Internal("Gagal mencari nomor seri.", err)
					}
				} else {
					return nil, shared.BadRequest("Nomor seri wajib diisi.")
				}
				resolvedAllocs[i].SerialID = &sid
				refs = append(refs, serRef{idx: i, id: sid})
			}
			sort.Slice(refs, func(i, j int) bool { return refs[i].id < refs[j].id })
			for _, r := range refs {
				var curWH *string
				var curStatus, curQuality, curSerialNo string
				if err := tx.QueryRow(ctx, `
					SELECT serial_no, warehouse_id, status, quality_status
					FROM serial
					WHERE id = $1
					FOR UPDATE
				`, r.id).Scan(&curSerialNo, &curWH, &curStatus, &curQuality); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return nil, shared.NotFound("Nomor seri tidak ditemukan.")
					}
					return nil, shared.Internal("Gagal mengunci nomor seri.", err)
				}
				if curWH == nil || *curWH != in.WarehouseID {
					return nil, shared.Conflict("Nomor seri " + curSerialNo + " tidak berada di gudang ini.")
				}
				if curStatus != "di_gudang" && curStatus != "dalam_perjalanan" {
					return nil, shared.Conflict("Nomor seri " + curSerialNo + " berstatus " + curStatus + " dan tidak dapat dikeluarkan.")
				}
				if !in.AllowHoldQuality && curQuality != "tersedia" {
					return nil, shared.Conflict("Nomor seri " + curSerialNo + " berstatus mutu " + curQuality + ".")
				}
				var nextWH *string
				if statusOut == "dalam_perjalanan" {
					nextWH = curWH
				}
				if _, err := tx.Exec(ctx, `
					UPDATE serial
					SET status = $2, warehouse_id = $3, customer_id = COALESCE($4, customer_id), updated_at = now()
					WHERE id = $1
				`, r.id, statusOut, nextWH, in.CustomerID); err != nil {
					return nil, shared.Internal("Gagal memperbarui status serial.", err)
				}
			}
		}
	}

	// 4. Update stock_balance.
	if _, err := tx.Exec(ctx, `
		UPDATE stock_balance
		SET qty = $3::numeric, value = $4::numeric, last_posting_at = $5, updated_at = now()
		WHERE item_id = $1 AND warehouse_id = $2
	`, in.ItemID, in.WarehouseID, shared.FormatQty(newQty), shared.FormatMoney(newVal), in.PostingAt); err != nil {
		if isCheckViolation(err) {
			return nil, shared.Conflict("Perubahan stok melanggar batas saldo minimum.")
		}
		return nil, shared.Internal("Gagal memperbarui saldo stok.", err)
	}

	// 5. Append stock_ledger entries (exact total valueDelta distributed across allocations with remainder on last row).
	actorID := "system"
	if actor != nil && actor.ID != "" {
		actorID = actor.ID
	}
	var ledgerIDs []string
	if len(resolvedAllocs) == 0 {
		lid := shared.NewID("slg")
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_ledger (
				id, item_id, warehouse_id, branch_id, posting_at, posting_date,
				source_type, source_id, source_line_id, qty_delta, unit_cost, value_delta,
				batch_id, serial_id, is_bonus_sample, reverses_id, created_by
			) VALUES (
				$1, $2, $3, $4, $5, $6::date,
				$7, $8, $9, $10::numeric, $11::numeric, $12::numeric,
				NULL, NULL, $13, $14, $15
			)
		`, lid, in.ItemID, in.WarehouseID, in.BranchID, in.PostingAt, in.PostingDate,
			in.SourceType, in.SourceID, in.SourceLineID,
			shared.FormatQty(in.QtyDelta), unitCost.StringFixed(6), shared.FormatMoney(valueDelta),
			in.IsBonusSample, in.ReversesID, actorID); err != nil {
			return nil, shared.Internal("Gagal menulis buku stok.", err)
		}
		ledgerIDs = append(ledgerIDs, lid)
	} else {
		remainingVal := valueDelta
		for i, a := range resolvedAllocs {
			qd := a.BaseQty
			if !isIncoming {
				qd = qd.Neg()
			}
			var vd decimal.Decimal
			if i == len(resolvedAllocs)-1 {
				vd = remainingVal
			} else {
				vd = shared.RoundMoney(valueDelta.Mul(a.BaseQty).DivRound(absQty, 12))
				remainingVal = remainingVal.Sub(vd)
			}
			lid := shared.NewID("slg")
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_ledger (
					id, item_id, warehouse_id, branch_id, posting_at, posting_date,
					source_type, source_id, source_line_id, qty_delta, unit_cost, value_delta,
					batch_id, serial_id, is_bonus_sample, reverses_id, created_by
				) VALUES (
					$1, $2, $3, $4, $5, $6::date,
					$7, $8, $9, $10::numeric, $11::numeric, $12::numeric,
					$13, $14, $15, $16, $17
				)
			`, lid, in.ItemID, in.WarehouseID, in.BranchID, in.PostingAt, in.PostingDate,
				in.SourceType, in.SourceID, in.SourceLineID,
				shared.FormatQty(qd), unitCost.StringFixed(6), shared.FormatMoney(vd),
				a.BatchID, a.SerialID, in.IsBonusSample, in.ReversesID, actorID); err != nil {
				return nil, shared.Internal("Gagal menulis buku stok.", err)
			}
			ledgerIDs = append(ledgerIDs, lid)
		}
	}

	return &StockMovementResult{
		LedgerIDs:  ledgerIDs,
		UnitCost:   unitCost,
		ValueDelta: valueDelta,
		NewQty:     newQty,
		NewValue:   newVal,
	}, nil
}

func resolveOrCreateBatchTx(
	ctx context.Context,
	tx pgx.Tx,
	itemID string,
	hasExpiry bool,
	isIncoming bool,
	a *StockAllocation,
	supplierID *string,
	sourceReceiptID string,
) (batchID string, expiryDate *string, err error) {
	if a.BatchID != nil && strings.TrimSpace(*a.BatchID) != "" {
		err = tx.QueryRow(ctx, `
			SELECT id, expiry_date::text FROM batch WHERE id = $1 AND item_id = $2
		`, strings.TrimSpace(*a.BatchID), itemID).Scan(&batchID, &expiryDate)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", nil, shared.NotFound("Batch tidak ditemukan.")
			}
			return "", nil, shared.Internal("Gagal membaca batch.", err)
		}
		return batchID, expiryDate, nil
	}
	batchNo := ""
	if a.BatchNo != nil {
		batchNo = strings.TrimSpace(*a.BatchNo)
	}
	if batchNo == "" {
		return "", nil, shared.BadRequest("Nomor batch wajib diisi untuk barang berbatch.")
	}
	err = tx.QueryRow(ctx, `
		SELECT id, expiry_date::text FROM batch WHERE item_id = $1 AND batch_no = $2
	`, itemID, batchNo).Scan(&batchID, &expiryDate)
	if err == nil {
		return batchID, expiryDate, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", nil, shared.Internal("Gagal mencari batch.", err)
	}
	if !isIncoming {
		return "", nil, shared.NotFound("Batch tidak ditemukan: " + batchNo)
	}
	if hasExpiry && (a.ExpiryDate == nil || strings.TrimSpace(*a.ExpiryDate) == "") {
		return "", nil, shared.BadRequest("Tanggal kedaluwarsa wajib diisi untuk batch baru barang berkedaluwarsa.")
	}
	bid := shared.NewID("bat")
	var srcPtr *string
	if sourceReceiptID != "" {
		srcPtr = &sourceReceiptID
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO batch (id, item_id, batch_no, mfg_date, expiry_date, supplier_id, source_receipt_id, quality_status)
		VALUES ($1, $2, $3, $4::date, $5::date, $6, $7, 'tersedia')
		RETURNING id, expiry_date::text
	`, bid, itemID, batchNo, nullIfEmptyPtr(a.MfgDate), nullIfEmptyPtr(a.ExpiryDate), supplierID, srcPtr).Scan(&batchID, &expiryDate)
	if err != nil {
		if isUniqueViolation(err) {
			if err2 := tx.QueryRow(ctx, `SELECT id, expiry_date::text FROM batch WHERE item_id = $1 AND batch_no = $2`, itemID, batchNo).Scan(&batchID, &expiryDate); err2 == nil {
				return batchID, expiryDate, nil
			}
		}
		return "", nil, shared.Internal("Gagal membuat batch baru.", err)
	}
	return batchID, expiryDate, nil
}

func nullIfEmptyPtr(p *string) *string {
	if p == nil {
		return nil
	}
	t := strings.TrimSpace(*p)
	if t == "" {
		return nil
	}
	return &t
}

// ResolveStockAccountTx resolves the GL stock account for a warehouse.
func ResolveStockAccountTx(ctx context.Context, tx pgx.Tx, warehouseID string) (string, error) {
	var acctID *string
	err := tx.QueryRow(ctx, `SELECT stock_account_id FROM warehouse WHERE id = $1`, warehouseID).Scan(&acctID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", shared.NotFound("Gudang tidak ditemukan.")
		}
		return "", shared.Internal("Gagal membaca akun stok gudang.", err)
	}
	if acctID != nil && *acctID != "" {
		return *acctID, nil
	}
	var mappedID string
	err = tx.QueryRow(ctx, `
		SELECT account_id FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = 'inventory' AND mapping_key = 'stock_account'
		LIMIT 1
	`).Scan(&mappedID)
	if err == nil && mappedID != "" {
		return mappedID, nil
	}
	return ResolveAccountByTypeTx(ctx, tx, "stock")
}

// ResolveAccountByTypeTx finds the first active non-group account matching accountType.
func ResolveAccountByTypeTx(ctx context.Context, tx pgx.Tx, accountType string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT id FROM account
		WHERE account_type = $1 AND is_group = false AND active = true AND frozen = false
		ORDER BY code ASC
		LIMIT 1
	`, accountType).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", shared.BadRequest("Akun dengan tipe '" + accountType + "' belum dikonfigurasi.")
		}
		return "", shared.Internal("Gagal mencari akun.", err)
	}
	return id, nil
}

// ResolveVarianceAccountTx resolves the inventory variance/adjustment account.
func ResolveVarianceAccountTx(ctx context.Context, tx pgx.Tx) (string, error) {
	var mappedID string
	err := tx.QueryRow(ctx, `
		SELECT account_id FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = 'inventory' AND mapping_key IN ('variance_account', 'adjustment_account')
		ORDER BY CASE WHEN mapping_key = 'variance_account' THEN 0 ELSE 1 END
		LIMIT 1
	`).Scan(&mappedID)
	if err == nil && mappedID != "" {
		return mappedID, nil
	}
	var fallbackID string
	if err := tx.QueryRow(ctx, `SELECT id FROM account WHERE code = '5-2900' AND is_group = false AND active = true LIMIT 1`).Scan(&fallbackID); err == nil && fallbackID != "" {
		return fallbackID, nil
	}
	if id, err := ResolveAccountByTypeTx(ctx, tx, "rounding"); err == nil {
		return id, nil
	}
	return ResolveAccountByTypeTx(ctx, tx, "expense")
}

// =========================================================================
// Queries & Reports (RPT-04, INV-07, AC-47, INV-20)
// =========================================================================

type BalanceFilter struct {
	BranchID    string
	WarehouseID string
	ItemID      string
	Query       string
	IncludeCost bool
}

type StockBalanceRow struct {
	ItemID        string  `json:"itemId"`
	SKU           string  `json:"sku"`
	ItemName      string  `json:"itemName"`
	UOMCode       string  `json:"uomCode"`
	WarehouseID   string  `json:"warehouseId"`
	WarehouseCode string  `json:"warehouseCode"`
	WarehouseName string  `json:"warehouseName"`
	BranchID      string  `json:"branchId"`
	Qty           string  `json:"qty"`
	ReservedQty   string  `json:"reservedQty"`
	AvailableQty  string  `json:"availableQty"`
	AvgCost       *string `json:"avgCost,omitempty"`
	Value         *string `json:"value,omitempty"`
}

func (s *Service) ListBalances(ctx context.Context, actor *auth.Actor, f BalanceFilter) ([]StockBalanceRow, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, err
	}
	where := `WHERE w.branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND w.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.WarehouseID != "" {
		where += fmt.Sprintf(" AND sb.warehouse_id = $%d", idx)
		args = append(args, f.WarehouseID)
		idx++
	}
	if f.ItemID != "" {
		where += fmt.Sprintf(" AND sb.item_id = $%d", idx)
		args = append(args, f.ItemID)
		idx++
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where += fmt.Sprintf(" AND (i.sku ILIKE $%d OR i.name ILIKE $%d OR w.code ILIKE $%d)", idx, idx, idx)
		args = append(args, "%"+q+"%")
		idx++
	}

	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT
			sb.item_id, i.sku, i.name, u.code,
			sb.warehouse_id, w.code, w.name, w.branch_id,
			sb.qty::text, sb.reserved_qty::text, sb.value::text
		FROM stock_balance sb
		JOIN item i ON i.id = sb.item_id
		JOIN uom u ON u.id = i.base_uom_id
		JOIN warehouse w ON w.id = sb.warehouse_id
		%s
		ORDER BY i.sku ASC, w.code ASC
	`, where), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca saldo stok.", err)
	}
	defer rows.Close()

	out := []StockBalanceRow{}
	for rows.Next() {
		var r StockBalanceRow
		var valStr string
		if err := rows.Scan(
			&r.ItemID, &r.SKU, &r.ItemName, &r.UOMCode,
			&r.WarehouseID, &r.WarehouseCode, &r.WarehouseName, &r.BranchID,
			&r.Qty, &r.ReservedQty, &valStr,
		); err != nil {
			return nil, shared.Internal("Gagal memindai saldo stok.", err)
		}
		q, _ := decimal.NewFromString(r.Qty)
		res, _ := decimal.NewFromString(r.ReservedQty)
		r.AvailableQty = shared.FormatQty(q.Sub(res))
		if f.IncludeCost {
			v, _ := decimal.NewFromString(valStr)
			avg := decimal.Zero
			if q.IsPositive() {
				avg = v.DivRound(q, 6)
			}
			avgStr := avg.StringFixed(6)
			vs := shared.FormatMoney(v)
			r.AvgCost = &avgStr
			r.Value = &vs
		}
		out = append(out, r)
	}
	return out, nil
}

type StockCardFilter struct {
	ItemID      string
	WarehouseID string
	BranchID    string
	FromDate    string
	ToDate      string
	IncludeCost bool
	Limit       int
	Offset      int
}

type StockCardRow struct {
	ID            string    `json:"id"`
	ItemID        string    `json:"itemId"`
	WarehouseID   string    `json:"warehouseId"`
	BranchID      string    `json:"branchId"`
	PostingAt     time.Time `json:"postingAt"`
	PostingDate   string    `json:"postingDate"`
	Seq           int64     `json:"seq"`
	SourceType    string    `json:"sourceType"`
	SourceID      string    `json:"sourceId"`
	SourceLineID  string    `json:"sourceLineId"`
	DocNumber     string    `json:"docNumber"`
	ItemSKU       string    `json:"itemSku"`
	WarehouseCode string    `json:"warehouseCode"`
	QtyDelta      string    `json:"qtyDelta"`
	RunningQty    string    `json:"runningQty"`
	UnitCost      *string   `json:"unitCost,omitempty"`
	ValueDelta    *string   `json:"valueDelta,omitempty"`
	BatchID       *string   `json:"batchId,omitempty"`
	BatchNo       *string   `json:"batchNo,omitempty"`
	SerialID      *string   `json:"serialId,omitempty"`
	SerialNo      *string   `json:"serialNo,omitempty"`
	CreatedBy     string    `json:"createdBy"`
}

// stockDocNumbersSQL memetakan stock_ledger.source_id ke nomor dokumennya (id unik lintas tabel).
const stockDocNumbersSQL = `
	SELECT id, number FROM goods_receipt UNION ALL SELECT id, number FROM purchase_return
	UNION ALL SELECT id, number FROM vendor_bill UNION ALL SELECT id, number FROM debit_note
	UNION ALL SELECT id, number FROM landed_cost UNION ALL SELECT id, number FROM stock_opening
	UNION ALL SELECT id, number FROM stock_adjustment UNION ALL SELECT id, number FROM stock_value_adjustment
	UNION ALL SELECT id, number FROM stock_transfer UNION ALL SELECT id, number FROM stock_count
	UNION ALL SELECT id, doc_number FROM stock_disposal UNION ALL SELECT id, number FROM repack_order
	UNION ALL SELECT id, number FROM pos_sale UNION ALL SELECT id, doc_number FROM delivery_note
	UNION ALL SELECT id, doc_number FROM sales_invoice UNION ALL SELECT id, doc_number FROM sales_return
	UNION ALL SELECT id, doc_no FROM mfg_material_issue UNION ALL SELECT id, doc_no FROM mfg_production_output
`

func (s *Service) GetStockCard(ctx context.Context, actor *auth.Actor, f StockCardFilter) ([]StockCardRow, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, err
	}
	innerWhere := `WHERE sl.branch_id = ANY($1)`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
	idx := 2
	if f.BranchID != "" {
		innerWhere += fmt.Sprintf(" AND sl.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.ItemID != "" {
		innerWhere += fmt.Sprintf(" AND sl.item_id = $%d", idx)
		args = append(args, f.ItemID)
		idx++
	}
	if f.WarehouseID != "" {
		innerWhere += fmt.Sprintf(" AND sl.warehouse_id = $%d", idx)
		args = append(args, f.WarehouseID)
		idx++
	}
	if f.ToDate != "" {
		innerWhere += fmt.Sprintf(" AND sl.posting_date <= $%d::date", idx)
		args = append(args, f.ToDate)
		idx++
	}

	outerWhere := ""
	if f.FromDate != "" {
		outerWhere = fmt.Sprintf("WHERE c.posting_date >= $%d::date", idx)
		args = append(args, f.FromDate)
		idx++
	}

	pagination := ""
	if f.Limit > 0 {
		pagination += fmt.Sprintf(" LIMIT $%d", idx)
		args = append(args, f.Limit)
		idx++
	}
	if f.Offset > 0 {
		pagination += fmt.Sprintf(" OFFSET $%d", idx)
		args = append(args, f.Offset)
		idx++
	}

	// Hitung running_qty per (item_id, warehouse_id) di dalam CTE sebelum filter fromDate dan paging,
	// agar saldo awal sebelum fromDate dan saldo berjalan antar halaman tetap akurat.
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		WITH card AS (
			SELECT
				sl.id, sl.item_id, sl.warehouse_id, sl.branch_id,
				sl.posting_at, sl.posting_date, sl.seq,
				sl.source_type, sl.source_id, sl.source_line_id,
				sl.qty_delta, sl.unit_cost, sl.value_delta,
				sl.batch_id, sl.serial_id, sl.created_by,
				sum(sl.qty_delta) OVER (
					PARTITION BY sl.item_id, sl.warehouse_id
					ORDER BY sl.posting_date ASC, sl.posting_at ASC, sl.seq ASC
					ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW
				) AS running_qty
			FROM stock_ledger sl
			%s
		)
		SELECT
			c.id, c.item_id, c.warehouse_id, c.branch_id,
			c.posting_at, c.posting_date::text, c.seq,
			c.source_type, c.source_id, c.source_line_id,
			c.qty_delta::text, c.running_qty::text, c.unit_cost::text, c.value_delta::text,
			c.batch_id, b.batch_no, c.serial_id, sr.serial_no, c.created_by,
			COALESCE(d.number, ''), i.sku, w.code
		FROM card c
		JOIN item i ON i.id = c.item_id
		JOIN warehouse w ON w.id = c.warehouse_id
		LEFT JOIN (`+stockDocNumbersSQL+`) d ON d.id = c.source_id
		LEFT JOIN batch b ON b.id = c.batch_id
		LEFT JOIN serial sr ON sr.id = c.serial_id
		%s
		ORDER BY c.posting_date ASC, c.posting_at ASC, c.seq ASC%s
	`, innerWhere, outerWhere, pagination), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca kartu stok.", err)
	}
	defer rows.Close()

	out := []StockCardRow{}
	for rows.Next() {
		var r StockCardRow
		var runningStr, ucStr, vdStr string
		if err := rows.Scan(
			&r.ID, &r.ItemID, &r.WarehouseID, &r.BranchID,
			&r.PostingAt, &r.PostingDate, &r.Seq,
			&r.SourceType, &r.SourceID, &r.SourceLineID,
			&r.QtyDelta, &runningStr, &ucStr, &vdStr,
			&r.BatchID, &r.BatchNo, &r.SerialID, &r.SerialNo, &r.CreatedBy,
			&r.DocNumber, &r.ItemSKU, &r.WarehouseCode,
		); err != nil {
			return nil, shared.Internal("Gagal memindai kartu stok.", err)
		}
		running, err := decimal.NewFromString(runningStr)
		if err != nil {
			return nil, shared.Internal("Gagal memindai saldo kartu stok.", err)
		}
		r.RunningQty = shared.FormatQty(running)
		if f.IncludeCost {
			uc := ucStr
			vd := vdStr
			r.UnitCost = &uc
			r.ValueDelta = &vd
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca kartu stok.", err)
	}
	return out, nil
}

func (s *Service) ExportBalancesCSV(ctx context.Context, actor *auth.Actor, f BalanceFilter) ([]byte, error) {
	if err := auth.Authorize(actor, "inventory:export", f.BranchID); err != nil {
		return nil, err
	}
	rows, err := s.ListBalances(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	headers := []string{"SKU", "Nama Barang", "Satuan", "Kode Gudang", "Nama Gudang", "Qty", "Direservasi", "Tersedia"}
	if f.IncludeCost {
		headers = append(headers, "Harga Rata-Rata", "Nilai Persediaan")
	}
	data := make([][]string, 0, len(rows))
	for _, r := range rows {
		line := []string{r.SKU, r.ItemName, r.UOMCode, r.WarehouseCode, r.WarehouseName, r.Qty, r.ReservedQty, r.AvailableQty}
		if f.IncludeCost {
			avg, val := "", ""
			if r.AvgCost != nil {
				avg = *r.AvgCost
			}
			if r.Value != nil {
				val = *r.Value
			}
			line = append(line, avg, val)
		}
		data = append(data, line)
	}
	return shared.BuildSafeCSV(headers, data)
}

func (s *Service) PrintStockValuationHTML(ctx context.Context, actor *auth.Actor, f BalanceFilter) ([]byte, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, err
	}
	rows, err := s.ListBalances(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>Laporan Valuasi Stok</title>`)
	buf.WriteString(`<style>body{font-family:Inter,Arial,sans-serif;color:#111;margin:24px}h1{font-size:18px;margin-bottom:4px}table{border-collapse:collapse;width:100%;font-size:12px}th,td{border:1px solid #d1d5db;padding:6px 8px;text-align:left}th{background:#f3f4f6}.num{text-align:right;font-variant-numeric:tabular-nums}</style></head><body>`)
	buf.WriteString(`<h1>Laporan Valuasi Stok</h1><table><thead><tr><th>SKU</th><th>Barang</th><th>Gudang</th><th class="num">Qty</th><th class="num">Tersedia</th>`)
	if f.IncludeCost {
		buf.WriteString(`<th class="num">HPP Rata-rata</th><th class="num">Nilai</th>`)
	}
	buf.WriteString(`</tr></thead><tbody>`)
	totalVal := decimal.Zero
	for _, r := range rows {
		buf.WriteString(`<tr>`)
		buf.WriteString(`<td>` + html.EscapeString(r.SKU) + `</td>`)
		buf.WriteString(`<td>` + html.EscapeString(r.ItemName) + `</td>`)
		buf.WriteString(`<td>` + html.EscapeString(r.WarehouseCode+" - "+r.WarehouseName) + `</td>`)
		buf.WriteString(`<td class="num">` + html.EscapeString(r.Qty) + `</td>`)
		buf.WriteString(`<td class="num">` + html.EscapeString(r.AvailableQty) + `</td>`)
		if f.IncludeCost {
			avg, val := "0.000000", "0.00"
			if r.AvgCost != nil {
				avg = *r.AvgCost
			}
			if r.Value != nil {
				val = *r.Value
				if d, err := decimal.NewFromString(val); err == nil {
					totalVal = totalVal.Add(d)
				}
			}
			buf.WriteString(`<td class="num">` + html.EscapeString(avg) + `</td>`)
			buf.WriteString(`<td class="num">` + html.EscapeString(val) + `</td>`)
		}
		buf.WriteString(`</tr>`)
	}
	buf.WriteString(`</tbody>`)
	if f.IncludeCost {
		buf.WriteString(`<tfoot><tr><th colspan="6" class="num">Total Nilai Persediaan</th><th class="num">` + html.EscapeString(shared.FormatMoney(totalVal)) + `</th></tr></tfoot>`)
	}
	buf.WriteString(`</table></body></html>`)
	return buf.Bytes(), nil
}

type BatchFilter struct {
	ItemID      string
	WarehouseID string
	BranchID    string
	Quality     string
	FEFO        bool
}

type BatchRow struct {
	ID            string  `json:"id"`
	ItemID        string  `json:"itemId"`
	SKU           string  `json:"sku"`
	ItemName      string  `json:"itemName"`
	BatchNo       string  `json:"batchNo"`
	MfgDate       *string `json:"mfgDate"`
	ExpiryDate    *string `json:"expiryDate"`
	QualityStatus string  `json:"qualityStatus"`
	WarehouseID   *string `json:"warehouseId,omitempty"`
	Qty           string  `json:"qty"`
}

func (s *Service) ListBatches(ctx context.Context, actor *auth.Actor, f BatchFilter) ([]BatchRow, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, err
	}
	where := `WHERE 1=1`
	args := []any{}
	idx := 1
	if f.ItemID != "" {
		where += fmt.Sprintf(" AND b.item_id = $%d", idx)
		args = append(args, f.ItemID)
		idx++
	}
	if f.Quality != "" {
		where += fmt.Sprintf(" AND b.quality_status = $%d", idx)
		args = append(args, f.Quality)
		idx++
	}
	if f.WarehouseID != "" {
		where += fmt.Sprintf(" AND sbb.warehouse_id = $%d", idx)
		args = append(args, f.WarehouseID)
		idx++
	}
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND w.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	} else {
		where += fmt.Sprintf(` AND (w.branch_id = ANY($%[1]d) OR (w.branch_id IS NULL AND EXISTS (
			SELECT 1 FROM stock_ledger sl WHERE sl.batch_id = b.id AND sl.branch_id = ANY($%[1]d)
		)))`, idx)
		args = append(args, actor.AllowedBranchIDs("inventory:view"))
		idx++
	}

	orderBy := "ORDER BY b.created_at DESC"
	if f.FEFO {
		orderBy = "ORDER BY b.expiry_date ASC NULLS LAST, b.created_at ASC"
	}

	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT
			b.id, b.item_id, i.sku, i.name, b.batch_no,
			b.mfg_date::text, b.expiry_date::text, b.quality_status,
			sbb.warehouse_id, COALESCE(sbb.qty, 0)::text
		FROM batch b
		JOIN item i ON i.id = b.item_id
		LEFT JOIN stock_batch_balance sbb ON sbb.batch_id = b.id
		LEFT JOIN warehouse w ON w.id = sbb.warehouse_id
		%s
		%s
	`, where, orderBy), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar batch.", err)
	}
	defer rows.Close()

	out := []BatchRow{}
	for rows.Next() {
		var r BatchRow
		if err := rows.Scan(
			&r.ID, &r.ItemID, &r.SKU, &r.ItemName, &r.BatchNo,
			&r.MfgDate, &r.ExpiryDate, &r.QualityStatus,
			&r.WarehouseID, &r.Qty,
		); err != nil {
			return nil, shared.Internal("Gagal memindai batch.", err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Service) UpdateBatchQuality(ctx context.Context, actor *auth.Actor, batchID, qualityStatus, reason string, meta system.AuditMeta) (*BatchRow, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	qualityStatus = strings.TrimSpace(qualityStatus)
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan perubahan status mutu wajib diisi.")
	}
	if qualityStatus != "tersedia" && qualityStatus != "ditahan" && qualityStatus != "ditolak" {
		return nil, shared.BadRequest("Status mutu tidak valid. Pilih: tersedia, ditahan, atau ditolak.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevQuality, itemID, batchNo string
	if err := tx.QueryRow(ctx, `SELECT item_id, batch_no, quality_status FROM batch WHERE id = $1 FOR UPDATE`, batchID).Scan(&itemID, &batchNo, &prevQuality); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Batch tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci batch.", err)
	}
	// D-03: ensure actor has branch access to every warehouse currently holding this batch.
	bRows, err := tx.Query(ctx, `
		SELECT DISTINCT w.branch_id
		FROM stock_batch_balance sbb
		JOIN warehouse w ON w.id = sbb.warehouse_id
		WHERE sbb.batch_id = $1 AND sbb.qty > 0
	`, batchID)
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa cabang batch.", err)
	}
	var batchBranches []string
	for bRows.Next() {
		var bid string
		if err := bRows.Scan(&bid); err != nil {
			bRows.Close()
			return nil, shared.Internal("Gagal membaca cabang batch.", err)
		}
		batchBranches = append(batchBranches, bid)
	}
	bRows.Close()
	for _, bid := range batchBranches {
		if !actor.HasBranchFor("inventory:view", bid) {
			return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang yang menyimpan batch ini.")
		}
	}
	// D-03: a batch rejected by inspection cannot be released directly from inventory.
	if prevQuality == "ditolak" && qualityStatus != "ditolak" {
		return nil, shared.Conflict("Batch yang ditolak inspeksi hanya dapat diubah melalui keputusan inspeksi mutu baru.")
	}
	if _, err := tx.Exec(ctx, `UPDATE batch SET quality_status = $2, updated_at = now() WHERE id = $1`, batchID, qualityStatus); err != nil {
		return nil, shared.Internal("Gagal memperbarui mutu batch.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "batch_quality_update", "batch", &batchID, nil,
		map[string]any{"qualityStatus": prevQuality},
		map[string]any{"qualityStatus": qualityStatus, "batchNo": batchNo},
		reason, meta,
	); err != nil {
		return nil, shared.Internal("Gagal mencatat audit mutu batch.", err)
	}
	var out BatchRow
	if err := tx.QueryRow(ctx, `
		SELECT b.id, b.item_id, i.sku, i.name, b.batch_no, b.mfg_date::text, b.expiry_date::text, b.quality_status, '0.000000'
		FROM batch b JOIN item i ON i.id = b.item_id
		WHERE b.id = $1
	`, batchID).Scan(&out.ID, &out.ItemID, &out.SKU, &out.ItemName, &out.BatchNo, &out.MfgDate, &out.ExpiryDate, &out.QualityStatus, &out.Qty); err != nil {
		return nil, shared.Internal("Gagal membaca batch.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan mutu batch.", err)
	}
	return &out, nil
}

type SerialFilter struct {
	ItemID      string
	WarehouseID string
	BranchID    string
	Status      string
	Quality     string
}

type SerialRow struct {
	ID            string  `json:"id"`
	ItemID        string  `json:"itemId"`
	SKU           string  `json:"sku"`
	ItemName      string  `json:"itemName"`
	SerialNo      string  `json:"serialNo"`
	BatchID       *string `json:"batchId"`
	WarehouseID   *string `json:"warehouseId"`
	Status        string  `json:"status"`
	QualityStatus string  `json:"qualityStatus"`
	WarrantyUntil *string `json:"warrantyUntil"`
}

func (s *Service) ListSerials(ctx context.Context, actor *auth.Actor, f SerialFilter) ([]SerialRow, error) {
	if err := auth.Authorize(actor, "inventory:view", f.BranchID); err != nil {
		return nil, err
	}
	where := `WHERE (w.branch_id = ANY($1) OR (sr.warehouse_id IS NULL AND EXISTS (
		SELECT 1 FROM stock_ledger sl WHERE sl.serial_id = sr.id AND sl.branch_id = ANY($1)
	)))`
	args := []any{actor.AllowedBranchIDs("inventory:view")}
	idx := 2
	if f.BranchID != "" {
		where += fmt.Sprintf(" AND w.branch_id = $%d", idx)
		args = append(args, f.BranchID)
		idx++
	}
	if f.ItemID != "" {
		where += fmt.Sprintf(" AND sr.item_id = $%d", idx)
		args = append(args, f.ItemID)
		idx++
	}
	if f.WarehouseID != "" {
		where += fmt.Sprintf(" AND sr.warehouse_id = $%d", idx)
		args = append(args, f.WarehouseID)
		idx++
	}
	if f.Status != "" {
		where += fmt.Sprintf(" AND sr.status = $%d", idx)
		args = append(args, f.Status)
		idx++
	}
	if f.Quality != "" {
		where += fmt.Sprintf(" AND sr.quality_status = $%d", idx)
		args = append(args, f.Quality)
		idx++
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT sr.id, sr.item_id, i.sku, i.name, sr.serial_no, sr.batch_id, sr.warehouse_id, sr.status, sr.quality_status, sr.warranty_until::text
		FROM serial sr
		JOIN item i ON i.id = sr.item_id
		LEFT JOIN warehouse w ON w.id = sr.warehouse_id
		%s
		ORDER BY sr.created_at DESC
	`, where), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar serial.", err)
	}
	defer rows.Close()

	out := []SerialRow{}
	for rows.Next() {
		var r SerialRow
		if err := rows.Scan(&r.ID, &r.ItemID, &r.SKU, &r.ItemName, &r.SerialNo, &r.BatchID, &r.WarehouseID, &r.Status, &r.QualityStatus, &r.WarrantyUntil); err != nil {
			return nil, shared.Internal("Gagal memindai serial.", err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Service) UpdateSerialQuality(ctx context.Context, actor *auth.Actor, serialID, qualityStatus, reason string, meta system.AuditMeta) (*SerialRow, error) {
	if err := auth.Authorize(actor, "inventory:post", ""); err != nil {
		return nil, err
	}
	qualityStatus = strings.TrimSpace(qualityStatus)
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan perubahan status mutu wajib diisi.")
	}
	if qualityStatus != "tersedia" && qualityStatus != "ditahan" && qualityStatus != "ditolak" {
		return nil, shared.BadRequest("Status mutu tidak valid. Pilih: tersedia, ditahan, atau ditolak.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevQuality, serialNo string
	if err := tx.QueryRow(ctx, `SELECT serial_no, quality_status FROM serial WHERE id = $1 FOR UPDATE`, serialID).Scan(&serialNo, &prevQuality); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Nomor seri tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mengunci nomor seri.", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE serial SET quality_status = $2, updated_at = now() WHERE id = $1`, serialID, qualityStatus); err != nil {
		return nil, shared.Internal("Gagal memperbarui mutu serial.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "serial_quality_update", "serial", &serialID, nil,
		map[string]any{"qualityStatus": prevQuality},
		map[string]any{"qualityStatus": qualityStatus, "serialNo": serialNo},
		reason, meta,
	); err != nil {
		return nil, shared.Internal("Gagal mencatat audit mutu serial.", err)
	}
	var out SerialRow
	if err := tx.QueryRow(ctx, `
		SELECT sr.id, sr.item_id, i.sku, i.name, sr.serial_no, sr.batch_id, sr.warehouse_id, sr.status, sr.quality_status, sr.warranty_until::text
		FROM serial sr JOIN item i ON i.id = sr.item_id
		WHERE sr.id = $1
	`, serialID).Scan(&out.ID, &out.ItemID, &out.SKU, &out.ItemName, &out.SerialNo, &out.BatchID, &out.WarehouseID, &out.Status, &out.QualityStatus, &out.WarrantyUntil); err != nil {
		return nil, shared.Internal("Gagal membaca serial.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan mutu serial.", err)
	}
	return &out, nil
}
