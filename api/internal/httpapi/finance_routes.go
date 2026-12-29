package httpapi

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/cashbank"
	"sirkula/api/internal/collaboration"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/tax"
)

func requireAnyPerm(c *gin.Context, actor *auth.Actor, perms ...string) bool {
	if actor == nil {
		writeErr(c, shared.Unauthenticated("Silakan login terlebih dahulu."))
		return false
	}
	if actor.HasAnyPermission(perms...) {
		return true
	}
	writeErr(c, shared.Forbidden("Anda tidak memiliki izin untuk aksi ini."))
	return false
}

func requireBranchAccessIfSet(c *gin.Context, actor *auth.Actor, branchID string) bool {
	branchID = strings.TrimSpace(branchID)
	if branchID == "" {
		return true
	}
	if !actor.HasBranchFor("inventory:view", branchID) {
		writeErr(c, shared.Forbidden("Anda tidak memiliki akses ke cabang ini."))
		return false
	}
	return true
}

func (s *Server) registerFinanceRoutes(prot *gin.RouterGroup) {
	ops := s.cashbank
	taxSvc := s.tax
	col := s.collaboration

	// --- 21.1 Beban, Kas Kecil & Reimbursement (FIN-09) ---
	prot.GET("/petty-cash-funds/custodian-options", func(c *gin.Context) {
		data, err := ops.ListPettyCashCustodianOptions(c.Request.Context(), currentActor(c), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/petty-cash-funds", func(c *gin.Context) {
		data, err := ops.ListPettyCashFunds(c.Request.Context(), currentActor(c), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/petty-cash-funds/:id", func(c *gin.Context) {
		data, err := ops.GetPettyCashFund(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/petty-cash-funds", func(c *gin.Context) {
		var in cashbank.PettyCashFundInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.CreatePettyCashFund(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/petty-cash-funds/:id", func(c *gin.Context) {
		var in cashbank.PettyCashFundInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.UpdatePettyCashFund(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	prot.GET("/expense-claims", func(c *gin.Context) {
		data, total, err := ops.ListExpenseClaims(c.Request.Context(), currentActor(c), cashbank.ExpenseClaimFilter{
			BranchID: c.Query("branchId"),
			Kind:     c.Query("kind"),
			Status:   c.Query("status"),
			FundID:   c.Query("fundId"),
			Limit:    purchasingQuery(c, "limit", 50),
			Offset:   purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/expense-claims/:id", func(c *gin.Context) {
		data, err := ops.GetExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/expense-claims", func(c *gin.Context) {
		var in cashbank.ExpenseClaimInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.CreateExpenseClaim(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/expense-claims/:id", func(c *gin.Context) {
		var in cashbank.ExpenseClaimInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.UpdateExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/expense-claims/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.SubmitExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/expense-claims/:id/approve", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.ApproveExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/expense-claims/:id/reject", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.RejectExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/expense-claims/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.PostExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/expense-claims/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.CancelExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.DELETE("/expense-claims/:id", func(c *gin.Context) {
		if err := ops.DeleteExpenseClaim(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"id": c.Param("id"), "deleted": true}})
	})

	// --- 21.2 Rekonsiliasi Bank (FIN-10) ---
	prot.GET("/bank-statements", func(c *gin.Context) {
		data, total, err := ops.ListBankStatements(c.Request.Context(), currentActor(c), cashbank.BankStatementFilter{
			BankAccountID: c.Query("bankAccountId"),
			BranchID:      c.Query("branchId"),
			Status:        c.Query("status"),
			Limit:         purchasingQuery(c, "limit", 50),
			Offset:        purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/bank-statements/:id", func(c *gin.Context) {
		data, err := ops.GetBankStatement(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.DELETE("/bank-statements/:id", func(c *gin.Context) {
		if err := ops.DeleteBankStatement(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"deleted": true, "id": c.Param("id")}})
	})
	prot.POST("/bank-statements", func(c *gin.Context) {
		var in cashbank.BankStatementInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.CreateBankStatement(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.POST("/bank-statements/import", func(c *gin.Context) {
		var in cashbank.BankStatementInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.ImportBankStatement(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.GET("/bank-statements/:id/candidates", func(c *gin.Context) {
		data, err := ops.ListMatchCandidates(c.Request.Context(), currentActor(c), c.Param("id"), c.Query("lineId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/bank-statements/:id/match", func(c *gin.Context) {
		var in cashbank.MatchStatementLineInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.MatchStatementLine(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/bank-statements/:id/unmatch", func(c *gin.Context) {
		var in cashbank.UnmatchStatementLineInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.UnmatchStatementLine(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/bank-statements/:id/finalize", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.FinalizeBankStatement(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/bank-statements/:id/report", func(c *gin.Context) {
		data, err := ops.GetBankReconciliationReport(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/bank-statements/:id/print", func(c *gin.Context) {
		htmlOut, err := ops.RenderBankReconciliationHTML(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", htmlOut)
	})

	// --- 21.3 Batch Pembayaran Pemasok (FIN-26) ---
	prot.GET("/payment-batches", func(c *gin.Context) {
		data, total, err := ops.ListPaymentBatches(c.Request.Context(), currentActor(c), cashbank.PaymentBatchFilter{
			BranchID: c.Query("branchId"),
			Status:   c.Query("status"),
			Limit:    purchasingQuery(c, "limit", 50),
			Offset:   purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/payment-batches/:id", func(c *gin.Context) {
		data, err := ops.GetPaymentBatch(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payment-batches", func(c *gin.Context) {
		var in cashbank.PaymentBatchInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.CreatePaymentBatch(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/payment-batches/:id", func(c *gin.Context) {
		var in cashbank.PaymentBatchInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.UpdatePaymentBatch(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payment-batches/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.SubmitPaymentBatch(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payment-batches/:id/approve", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.ApprovePaymentBatch(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payment-batches/:id/reject", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.RejectPaymentBatch(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payment-batches/:id/generate-drafts", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.GeneratePaymentBatchDrafts(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payment-batches/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ops.CancelPaymentBatch(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 21.4 Laporan Keuangan (FIN-11, FIN-12) ---
	prot.GET("/reports/balance-sheet", func(c *gin.Context) {
		data, err := ops.GetBalanceSheet(c.Request.Context(), currentActor(c), c.Query("asOf"), c.Query("compareAsOf"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/balance-sheet/export", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "financial_reports:export", "accounting:export", "financial_reports:view", "accounting:view") {
			return
		}
		rep, err := ops.GetBalanceSheet(c.Request.Context(), actor, c.Query("asOf"), c.Query("compareAsOf"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		csvOut, err := cashbank.BalanceSheetToCSV(rep)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="neraca.csv"`)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", csvOut)
	})
	prot.GET("/reports/balance-sheet/print", func(c *gin.Context) {
		rep, err := ops.GetBalanceSheet(c.Request.Context(), currentActor(c), c.Query("asOf"), c.Query("compareAsOf"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", cashbank.BalanceSheetToHTML(rep, "Sirkula ERP"))
	})

	prot.GET("/reports/income-statement", func(c *gin.Context) {
		data, err := ops.GetIncomeStatement(c.Request.Context(), currentActor(c), c.Query("from"), c.Query("to"), c.Query("compareFrom"), c.Query("compareTo"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/income-statement/export", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "financial_reports:export", "accounting:export", "financial_reports:view", "accounting:view") {
			return
		}
		rep, err := ops.GetIncomeStatement(c.Request.Context(), actor, c.Query("from"), c.Query("to"), c.Query("compareFrom"), c.Query("compareTo"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		csvOut, err := cashbank.IncomeStatementToCSV(rep)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="laba-rugi.csv"`)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", csvOut)
	})
	prot.GET("/reports/income-statement/print", func(c *gin.Context) {
		rep, err := ops.GetIncomeStatement(c.Request.Context(), currentActor(c), c.Query("from"), c.Query("to"), c.Query("compareFrom"), c.Query("compareTo"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", cashbank.IncomeStatementToHTML(rep, "Sirkula ERP"))
	})

	prot.GET("/reports/cash-flow", func(c *gin.Context) {
		data, err := ops.GetCashFlow(c.Request.Context(), currentActor(c), c.Query("from"), c.Query("to"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/cash-flow/export", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "financial_reports:export", "accounting:export", "financial_reports:view", "accounting:view") {
			return
		}
		rep, err := ops.GetCashFlow(c.Request.Context(), actor, c.Query("from"), c.Query("to"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		csvOut, err := cashbank.CashFlowToCSV(rep)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="arus-kas.csv"`)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", csvOut)
	})
	prot.GET("/reports/cash-flow/print", func(c *gin.Context) {
		rep, err := ops.GetCashFlow(c.Request.Context(), currentActor(c), c.Query("from"), c.Query("to"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", cashbank.CashFlowToHTML(rep, "Sirkula ERP"))
	})

	// --- 21.5 Tutup Periode & Tahun Buku (FIN-13, AC-12, AC-46) ---
	prot.GET("/closing/period-checklist", func(c *gin.Context) {
		data, err := ops.GetPeriodChecklist(c.Request.Context(), currentActor(c), c.Query("periodId"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/closing/periods/:id/close", func(c *gin.Context) {
		var body struct {
			Force  bool   `json:"force"`
			Reason string `json:"reason"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.ClosePeriod(c.Request.Context(), currentActor(c), c.Param("id"), body.Force, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/closing/year-checklist", func(c *gin.Context) {
		data, err := ops.GetYearChecklist(c.Request.Context(), currentActor(c), c.Query("fiscalYearId"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/closing/years/:id/close", func(c *gin.Context) {
		var body struct {
			BranchID string `json:"branchId"`
			Reason   string `json:"reason"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := ops.CloseFiscalYear(c.Request.Context(), currentActor(c), c.Param("id"), body.BranchID, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/closing/years/:id/reopen", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		if err := ops.ReopenFiscalYear(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// --- 21.6 Pajak: Coretax, e-Faktur, Rekap PPN, Kunci Masa, Unifikasi, Kalender, Bea Meterai ---
	prot.GET("/tax/efaktur", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:view", "invoices_payments:view") {
			return
		}
		branchID := c.Query("branchId")
		if !requireBranchAccessIfSet(c, actor, branchID) {
			return
		}
		data, err := taxSvc.ListEFaktur(c.Request.Context(), tax.EFakturFilter{
			AllowedBranchIDs: ownBranches(actor),
			Period:           c.Query("period"),
			Status:           c.Query("status"),
			BranchID:         branchID,
			CustomerID:       c.Query("customerId"),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tax/efaktur/:invoiceId/status", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:post", "invoices_payments:post") {
			return
		}
		var in tax.UpdateEFakturStatusInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := taxSvc.UpdateEFakturStatus(c.Request.Context(), actor.ID, c.Param("invoiceId"), in, ownBranches(actor))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tax/coretax/export", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:export", "tax:view") {
			return
		}
		var in tax.CoretaxExportInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		if !requireBranchAccessIfSet(c, actor, in.BranchID) {
			return
		}
		in.AllowedBranchIDs = ownBranches(actor)
		res, err := taxSvc.ExportCoretaxXML(c.Request.Context(), actor.ID, in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("X-Export-Count", strconv.Itoa(res.Count))
		c.Header("X-Verified", "false")
		c.Header("Content-Disposition", `attachment; filename="coretax-efaktur.xml"`)
		c.Data(http.StatusOK, "application/xml; charset=utf-8", res.XMLBytes)
	})
	prot.GET("/tax/ppn-summary", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:view", "accounting:view") {
			return
		}
		branchID := c.Query("branchId")
		if !requireBranchAccessIfSet(c, actor, branchID) {
			return
		}
		data, err := taxSvc.GetPPNSummary(c.Request.Context(), c.Query("period"), branchID, ownBranches(actor))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tax/ppn-periods/:period/lock", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:post", "accounting:post") {
			return
		}
		var body struct {
			Reason string `json:"reason"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := taxSvc.LockPPNPeriod(c.Request.Context(), actor.ID, c.Param("period"), body.Reason)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tax/ppn-periods/:period/reopen", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:cancel", "accounting:cancel") {
			return
		}
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := taxSvc.ReopenPPNPeriod(c.Request.Context(), actor.ID, c.Param("period"), body.Reason)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/tax/input-vat-matches", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:view", "tax:create") {
			return
		}
		data, err := taxSvc.ListInputVATMatches(c.Request.Context(), c.Query("period"), c.Query("status"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tax/input-vat-matches/import", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:create", "tax:post") {
			return
		}
		var body struct {
			Period string                  `json:"period"`
			Rows   []tax.InputVATImportRow `json:"rows"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := taxSvc.ImportInputVATMatches(c.Request.Context(), actor.ID, body.Period, body.Rows)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/tax/unification", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:view", "tax:export") {
			return
		}
		branchID := c.Query("branchId")
		if !requireBranchAccessIfSet(c, actor, branchID) {
			return
		}
		data, err := taxSvc.ListUnificationSlips(c.Request.Context(), c.Query("period"), branchID, ownBranches(actor))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/tax/unification/export", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:export", "tax:view") {
			return
		}
		branchID := c.Query("branchId")
		if !requireBranchAccessIfSet(c, actor, branchID) {
			return
		}
		csvOut, err := taxSvc.ExportUnificationCSV(c.Request.Context(), c.Query("period"), branchID, ownBranches(actor))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="bukti-potong-unifikasi.csv"`)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", csvOut)
	})
	prot.GET("/tax/calendar", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:view", "accounting:view") {
			return
		}
		year := purchasingQuery(c, "year", 2026)
		month := purchasingQuery(c, "month", 0)
		data, err := taxSvc.GetTaxCalendar(c.Request.Context(), year, month)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/tax/holidays", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:view", "accounting:view", "admin_settings:view") {
			return
		}
		data, err := taxSvc.ListTaxHolidays(c.Request.Context(), purchasingQuery(c, "year", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tax/holidays", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:create", "admin_settings:create") {
			return
		}
		var body struct {
			Date string `json:"date"`
			Name string `json:"name"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := taxSvc.CreateTaxHoliday(c.Request.Context(), actor.ID, body.Date, body.Name)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.DELETE("/tax/holidays/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:create", "admin_settings:create") {
			return
		}
		if err := taxSvc.DeleteTaxHoliday(c.Request.Context(), actor.ID, c.Param("id")); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	prot.GET("/tax/stamp-duty/check", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "tax:view", "invoices_payments:view", "sales_orders:view") {
			return
		}
		data, err := taxSvc.CheckStampDuty(c.Request.Context(), c.Query("amount"), c.Query("docType"), c.Query("referenceDate"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 21.7 Approval Berjenjang (APR-03, APR-04) ---
	prot.GET("/approval-rules/multi-level", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "admin_settings:view") {
			return
		}
		data, err := col.ListRules(c.Request.Context(), c.Query("docType"), c.Query("triggerKind"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/approval-rules/multi-level", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "admin_settings:create") {
			return
		}
		var in collaboration.UpsertRuleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := col.UpsertRule(c.Request.Context(), actor.ID, in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.GET("/approvals/:id/steps", func(c *gin.Context) {
		data, err := col.GetRequestWithSteps(c.Request.Context(), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		if !requireBranchAccessIfSet(c, currentActor(c), data.BranchID) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/approvals/:id/decide-step", func(c *gin.Context) {
		actor := currentActor(c)
		reqData, err := col.GetRequestWithSteps(c.Request.Context(), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		if !requireBranchAccessIfSet(c, actor, reqData.BranchID) {
			return
		}
		var body struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		// Satu jalur keputusan dengan /decide agar tahap, delegasi, dan status dokumen selalu konsisten.
		if _, err := s.purchasing.DecideApproval(c.Request.Context(), actor, c.Param("id"), body.Decision, body.Reason, auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		data, err := col.GetRequestWithSteps(c.Request.Context(), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 21.8 Notifikasi In-App (ADM-14) ---
	prot.GET("/notifications", func(c *gin.Context) {
		unreadOnly := strings.EqualFold(c.Query("unreadOnly"), "true")
		res, err := col.ListNotifications(c.Request.Context(), currentActor(c).ID, unreadOnly, purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, res)
	})
	prot.POST("/notifications/:id/read", func(c *gin.Context) {
		data, err := col.MarkRead(c.Request.Context(), currentActor(c).ID, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/notifications/read-all", func(c *gin.Context) {
		count, err := col.MarkAllRead(c.Request.Context(), currentActor(c).ID)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "updatedCount": count})
	})
	prot.POST("/notifications/generate", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "admin_settings:create") {
			return
		}
		res, err := col.GenerateNotifications(c.Request.Context(), actor.ID)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": res})
	})

	// --- 21.9 Penugasan Dokumen (ADM-28) ---
	prot.GET("/assignments", func(c *gin.Context) {
		actor := currentActor(c)
		scope := c.DefaultQuery("scope", "mine")
		if scope == "all" && !actor.HasPermission("admin_settings:view") {
			writeErr(c, shared.Forbidden("Anda tidak memiliki izin melihat semua penugasan."))
			return
		}
		data, err := col.ListAssignments(c.Request.Context(), collaboration.AssignmentFilter{
			Scope:     scope,
			UserID:    actor.ID,
			Entity:    c.Query("entity"),
			EntityID:  c.Query("entityId"),
			Status:    c.Query("status"),
			BranchIDs: actor.BranchIDs,
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/assignments", func(c *gin.Context) {
		actor := currentActor(c)
		var in collaboration.CreateAssignmentInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		if !requireBranchAccessIfSet(c, actor, in.BranchID) {
			return
		}
		data, err := col.CreateAssignment(c.Request.Context(), actor.ID, in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/assignments/:id", func(c *gin.Context) {
		var in collaboration.UpdateAssignmentInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := col.UpdateAssignment(c.Request.Context(), currentActor(c), c.Param("id"), in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 21.10 Stok Minimum (INV-08) ---
	prot.GET("/inventory/min-stock", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view") {
			return
		}
		branchID := c.Query("branchId")
		if !requireBranchAccessIfSet(c, actor, branchID) {
			return
		}
		onlyBelow := !strings.EqualFold(c.Query("onlyBelow"), "false")
		data, err := col.ListMinStock(c.Request.Context(), actor.AllowedBranchIDs("inventory:view"), branchID, c.Query("warehouseId"), onlyBelow)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/items/:id/min-stock", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create", "inventory:create") {
			return
		}
		var body struct {
			MinStockQty string `json:"minStockQty"`
			ReorderQty  string `json:"reorderQty"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := col.UpdateItemMinStock(c.Request.Context(), actor.ID, c.Param("id"), body.MinStockQty, body.ReorderQty)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 21.11 Komentar & Aktivitas Dokumen (DOC-04) ---
	prot.GET("/comments", func(c *gin.Context) {
		actor := currentActor(c)
		if _, err := platform.AuthorizeEntity(c.Request.Context(), s.pool, actor, c.Query("entity"), c.Query("entityId"), false); err != nil {
			writeErr(c, err)
			return
		}
		data, err := col.ListTimeline(c.Request.Context(), c.Query("entity"), c.Query("entityId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		if !actor.HasPermission("audit_log:view") {
			for i := range data {
				data[i].Before, data[i].After = nil, nil
			}
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/comments", func(c *gin.Context) {
		actor := currentActor(c)
		var in collaboration.CreateCommentInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		access, err := platform.AuthorizeEntity(c.Request.Context(), s.pool, actor, in.Entity, in.EntityID, false)
		if err != nil {
			writeErr(c, err)
			return
		}
		// The comment inherits the record's branch.
		if in.BranchID != "" && !slices.Contains(access.BranchIDs, in.BranchID) {
			writeErr(c, shared.BadRequest("Cabang tidak sesuai dengan cabang data."))
			return
		}
		if in.BranchID == "" && len(access.BranchIDs) > 0 {
			in.BranchID = access.BranchIDs[0]
		}
		data, err := col.CreateComment(c.Request.Context(), actor.ID, in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})

	// --- 21.12 Cari Entri Terkait (RPT-05) & Tampilan Tersimpan (RPT-06) ---
	prot.GET("/search/related-entries", func(c *gin.Context) {
		data, err := col.SearchRelatedEntries(c.Request.Context(), currentActor(c), c.Query("q"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/saved-views", func(c *gin.Context) {
		data, err := col.ListSavedViews(c.Request.Context(), currentActor(c).ID, c.Query("entity"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/saved-views", func(c *gin.Context) {
		var in collaboration.CreateSavedViewInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := col.CreateSavedView(c.Request.Context(), currentActor(c).ID, in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/saved-views/:id", func(c *gin.Context) {
		var in collaboration.UpdateSavedViewInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := col.UpdateSavedView(c.Request.Context(), currentActor(c).ID, c.Param("id"), in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.DELETE("/saved-views/:id", func(c *gin.Context) {
		if err := col.DeleteSavedView(c.Request.Context(), currentActor(c).ID, c.Param("id")); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// --- 21.13 Staging & Bersih Data Uji (ADM-27) ---
	prot.GET("/system/staging-status", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "admin_settings:view") {
			return
		}
		data, err := col.GetStagingStatus(c.Request.Context(), s.cfg.Env)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
}

// ownBranches is never nil: an actor without branches matches no rows.
func ownBranches(actor *auth.Actor) []string {
	return append([]string{}, actor.BranchIDs...)
}
