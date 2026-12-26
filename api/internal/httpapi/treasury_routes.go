package httpapi

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
	"sirkula/api/internal/treasury"
)

// f6fGet membungkus handler baca: hak akses dan cabang diperiksa di service.
func treasuryGet[T any](fn func(*gin.Context, context.Context, *auth.Actor) (T, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		data, err := fn(c, c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	}
}

// f6fSend membungkus handler tulis dengan badan JSON bertipe In.
func treasurySend[In, Out any](status int, fn func(*gin.Context, context.Context, *auth.Actor, In, system.AuditMeta) (Out, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in In
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := fn(c, c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(status, gin.H{"data": data})
	}
}

type treasuryVersion struct {
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

// registerF6Finance memasang rute F6 bagian finance (docs/api.md 23.2 dan 23.3).
func (s *Server) registerTreasuryRoutes(prot *gin.RouterGroup) {
	svc := treasury.NewService(s.pool)

	// FIN-15
	prot.GET("/recurring-journals", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.RecurringTemplate, error) {
		return svc.ListRecurringTemplates(ctx, a, c.Query("branchId"), c.Query("active") == "true")
	}))
	prot.GET("/recurring-journals/:id", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*treasury.RecurringTemplate, error) {
		return svc.GetRecurringTemplate(ctx, a, c.Param("id"))
	}))
	prot.POST("/recurring-journals", treasurySend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.CreateRecurringTemplateInput, m system.AuditMeta) (*treasury.RecurringTemplate, error) {
		return svc.CreateRecurringTemplate(ctx, a, in, m)
	}))
	prot.PUT("/recurring-journals/:id", treasurySend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in treasury.UpdateRecurringTemplateInput, m system.AuditMeta) (*treasury.RecurringTemplate, error) {
		return svc.UpdateRecurringTemplate(ctx, a, c.Param("id"), in, m)
	}))
	type runInput struct {
		AsOfDate string `json:"asOfDate"`
		BranchID string `json:"branchId"`
	}
	prot.POST("/recurring-journals/run", treasurySend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in runInput, m system.AuditMeta) ([]treasury.RecurringJournalRun, error) {
		return svc.RunRecurringTemplates(ctx, a, in.AsOfDate, in.BranchID, m)
	}))

	// FIN-27
	prot.GET("/deferred-schedules", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.DeferredSchedule, error) {
		return svc.ListDeferredSchedules(ctx, a, c.Query("branchId"), c.Query("kind"), c.Query("status"))
	}))
	prot.GET("/deferred-schedules/:id", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*treasury.DeferredSchedule, error) {
		return svc.GetDeferredSchedule(ctx, a, c.Param("id"))
	}))
	prot.POST("/deferred-schedules", treasurySend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.CreateDeferredScheduleInput, m system.AuditMeta) (*treasury.DeferredSchedule, error) {
		return svc.CreateDeferredSchedule(ctx, a, in, m)
	}))
	type recognizeInput struct {
		Period      string `json:"period"`
		BranchID    string `json:"branchId"`
		PostingDate string `json:"postingDate"`
	}
	prot.POST("/deferred-schedules/recognize", treasurySend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in recognizeInput, m system.AuditMeta) ([]treasury.DeferredScheduleRun, error) {
		return svc.RecognizeDeferred(ctx, a, in.Period, in.BranchID, in.PostingDate, m)
	}))

	// FIN-16
	budgetFilter := func(c *gin.Context) treasury.BudgetFilter {
		return treasury.BudgetFilter{FiscalYearID: c.Query("fiscalYearId"), BranchID: c.Query("branchId"),
			AccountID: c.Query("accountId"), DepartmentID: c.Query("departmentId"), ProjectID: c.Query("projectId")}
	}
	prot.GET("/budgets", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.Budget, error) {
		return svc.ListBudgets(ctx, a, budgetFilter(c))
	}))
	prot.GET("/budgets/vs-actual", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.BudgetVsActualRow, error) {
		return svc.BudgetVsActual(ctx, a, budgetFilter(c))
	}))
	prot.GET("/budgets/:id", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*treasury.Budget, error) {
		return svc.GetBudget(ctx, a, c.Param("id"))
	}))
	prot.POST("/budgets", treasurySend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.CreateBudgetInput, m system.AuditMeta) (*treasury.Budget, error) {
		return svc.CreateBudget(ctx, a, in, m)
	}))
	prot.PUT("/budgets/:id", treasurySend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in treasury.UpdateBudgetInput, m system.AuditMeta) (*treasury.Budget, error) {
		return svc.UpdateBudget(ctx, a, c.Param("id"), in, m)
	}))

	// FIN-19
	prot.GET("/bad-debt-writeoffs", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.Writeoff, error) {
		return svc.ListWriteoffs(ctx, a, c.Query("branchId"), c.Query("status"))
	}))
	prot.GET("/bad-debt-writeoffs/:id", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*treasury.Writeoff, error) {
		return svc.GetWriteoff(ctx, a, c.Param("id"))
	}))
	prot.POST("/bad-debt-writeoffs", treasurySend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.WriteoffInput, m system.AuditMeta) (*treasury.Writeoff, error) {
		return svc.CreateWriteoff(ctx, a, in, m)
	}))
	prot.POST("/bad-debt-writeoffs/:id/approve", treasurySend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in treasuryVersion, m system.AuditMeta) (*treasury.Writeoff, error) {
		return svc.ApproveWriteoff(ctx, a, c.Param("id"), in.Version, m)
	}))
	prot.POST("/bad-debt-writeoffs/:id/post", treasurySend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in treasuryVersion, m system.AuditMeta) (*treasury.Writeoff, error) {
		return svc.PostWriteoff(ctx, a, c.Param("id"), in.Version, m)
	}))
	prot.POST("/bad-debt-writeoffs/:id/cancel", treasurySend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in treasuryVersion, m system.AuditMeta) (*treasury.Writeoff, error) {
		return svc.CancelWriteoff(ctx, a, c.Param("id"), in.Version, in.Reason, m)
	}))

	// FIN-20
	prot.GET("/post-dated-cheques", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.Cheque, error) {
		return svc.ListCheques(ctx, a, c.Query("branchId"), c.Query("status"), c.Query("direction"))
	}))
	prot.GET("/post-dated-cheques/:id", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*treasury.Cheque, error) {
		return svc.GetCheque(ctx, a, c.Param("id"))
	}))
	prot.POST("/post-dated-cheques", treasurySend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.ChequeInput, m system.AuditMeta) (*treasury.Cheque, error) {
		return svc.CreateCheque(ctx, a, in, m)
	}))
	for _, action := range []string{"deposit", "clear", "bounce"} {
		prot.POST("/post-dated-cheques/:id/"+action, treasurySend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in treasury.ChequeAction, m system.AuditMeta) (*treasury.Cheque, error) {
			return svc.MoveCheque(ctx, a, c.Param("id"), action, in, m)
		}))
	}

	// FIN-21
	prot.GET("/reports/cash-projection", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*treasury.CashProjection, error) {
		return svc.CashProjectionReport(ctx, a, c.Query("branchId"), c.Query("asOf"), purchasingQuery(c, "horizonDays", 90))
	}))

	// FIN-17 / FIN-18
	prot.GET("/currencies", treasuryGet(func(_ *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.Currency, error) {
		return svc.ListCurrencies(ctx, a)
	}))
	prot.POST("/currencies", treasurySend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.CurrencyInput, m system.AuditMeta) (*treasury.Currency, error) {
		return svc.CreateCurrency(ctx, a, in, m)
	}))
	prot.GET("/exchange-rates", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.ExchangeRate, error) {
		return svc.ListRates(ctx, a, c.Query("currency"))
	}))
	prot.GET("/exchange-rates/latest", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*treasury.ExchangeRate, error) {
		return svc.LatestRate(ctx, a, c.Query("currency"), c.Query("date"))
	}))
	prot.POST("/exchange-rates", treasurySend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.ExchangeRate, m system.AuditMeta) (*treasury.ExchangeRate, error) {
		return svc.CreateRate(ctx, a, in, m)
	}))
	prot.POST("/fx/realized-diff", treasurySend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.RealizedDiffInput, m system.AuditMeta) (*treasury.RealizedDiffResult, error) {
		return svc.RealizedDiff(ctx, a, in, m)
	}))
	prot.GET("/fx/revaluations", treasuryGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]treasury.Revaluation, error) {
		return svc.ListRevaluations(ctx, a, c.Query("branchId"))
	}))
	prot.POST("/fx/revaluations/run", treasurySend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in treasury.RevaluationInput, m system.AuditMeta) (*treasury.Revaluation, error) {
		return svc.RunRevaluation(ctx, a, in, m)
	}))
}
