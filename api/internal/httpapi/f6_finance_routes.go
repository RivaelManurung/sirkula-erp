package httpapi

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/f6finance"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// f6fGet membungkus handler baca: hak akses dan cabang diperiksa di service.
func f6fGet[T any](fn func(*gin.Context, context.Context, *auth.Actor) (T, error)) gin.HandlerFunc {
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
func f6fSend[In, Out any](status int, fn func(*gin.Context, context.Context, *auth.Actor, In, system.AuditMeta) (Out, error)) gin.HandlerFunc {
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

type f6fVersion struct {
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

// registerF6Finance memasang rute F6 bagian finance (docs/api.md 23.2 dan 23.3).
func (s *Server) registerF6Finance(prot *gin.RouterGroup) {
	svc := f6finance.NewService(s.pool)

	// FIN-15
	prot.GET("/recurring-journals", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.RecurringTemplate, error) {
		return svc.ListRecurringTemplates(ctx, a, c.Query("branchId"), c.Query("active") == "true")
	}))
	prot.GET("/recurring-journals/:id", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*f6finance.RecurringTemplate, error) {
		return svc.GetRecurringTemplate(ctx, a, c.Param("id"))
	}))
	prot.POST("/recurring-journals", f6fSend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.CreateRecurringTemplateInput, m system.AuditMeta) (*f6finance.RecurringTemplate, error) {
		return svc.CreateRecurringTemplate(ctx, a, in, m)
	}))
	prot.PUT("/recurring-journals/:id", f6fSend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.UpdateRecurringTemplateInput, m system.AuditMeta) (*f6finance.RecurringTemplate, error) {
		return svc.UpdateRecurringTemplate(ctx, a, c.Param("id"), in, m)
	}))
	type runInput struct {
		AsOfDate string `json:"asOfDate"`
		BranchID string `json:"branchId"`
	}
	prot.POST("/recurring-journals/run", f6fSend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in runInput, m system.AuditMeta) ([]f6finance.RecurringJournalRun, error) {
		return svc.RunRecurringTemplates(ctx, a, in.AsOfDate, in.BranchID, m)
	}))

	// FIN-27
	prot.GET("/deferred-schedules", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.DeferredSchedule, error) {
		return svc.ListDeferredSchedules(ctx, a, c.Query("branchId"), c.Query("kind"), c.Query("status"))
	}))
	prot.GET("/deferred-schedules/:id", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*f6finance.DeferredSchedule, error) {
		return svc.GetDeferredSchedule(ctx, a, c.Param("id"))
	}))
	prot.POST("/deferred-schedules", f6fSend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.CreateDeferredScheduleInput, m system.AuditMeta) (*f6finance.DeferredSchedule, error) {
		return svc.CreateDeferredSchedule(ctx, a, in, m)
	}))
	type recognizeInput struct {
		Period      string `json:"period"`
		BranchID    string `json:"branchId"`
		PostingDate string `json:"postingDate"`
	}
	prot.POST("/deferred-schedules/recognize", f6fSend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in recognizeInput, m system.AuditMeta) ([]f6finance.DeferredScheduleRun, error) {
		return svc.RecognizeDeferred(ctx, a, in.Period, in.BranchID, in.PostingDate, m)
	}))

	// FIN-16
	budgetFilter := func(c *gin.Context) f6finance.BudgetFilter {
		return f6finance.BudgetFilter{FiscalYearID: c.Query("fiscalYearId"), BranchID: c.Query("branchId"),
			AccountID: c.Query("accountId"), DepartmentID: c.Query("departmentId"), ProjectID: c.Query("projectId")}
	}
	prot.GET("/budgets", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.Budget, error) {
		return svc.ListBudgets(ctx, a, budgetFilter(c))
	}))
	prot.GET("/budgets/vs-actual", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.BudgetVsActualRow, error) {
		return svc.BudgetVsActual(ctx, a, budgetFilter(c))
	}))
	prot.GET("/budgets/:id", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*f6finance.Budget, error) {
		return svc.GetBudget(ctx, a, c.Param("id"))
	}))
	prot.POST("/budgets", f6fSend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.CreateBudgetInput, m system.AuditMeta) (*f6finance.Budget, error) {
		return svc.CreateBudget(ctx, a, in, m)
	}))
	prot.PUT("/budgets/:id", f6fSend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.UpdateBudgetInput, m system.AuditMeta) (*f6finance.Budget, error) {
		return svc.UpdateBudget(ctx, a, c.Param("id"), in, m)
	}))

	// FIN-19
	prot.GET("/bad-debt-writeoffs", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.Writeoff, error) {
		return svc.ListWriteoffs(ctx, a, c.Query("branchId"), c.Query("status"))
	}))
	prot.GET("/bad-debt-writeoffs/:id", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*f6finance.Writeoff, error) {
		return svc.GetWriteoff(ctx, a, c.Param("id"))
	}))
	prot.POST("/bad-debt-writeoffs", f6fSend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.WriteoffInput, m system.AuditMeta) (*f6finance.Writeoff, error) {
		return svc.CreateWriteoff(ctx, a, in, m)
	}))
	prot.POST("/bad-debt-writeoffs/:id/approve", f6fSend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in f6fVersion, m system.AuditMeta) (*f6finance.Writeoff, error) {
		return svc.ApproveWriteoff(ctx, a, c.Param("id"), in.Version, m)
	}))
	prot.POST("/bad-debt-writeoffs/:id/post", f6fSend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in f6fVersion, m system.AuditMeta) (*f6finance.Writeoff, error) {
		return svc.PostWriteoff(ctx, a, c.Param("id"), in.Version, m)
	}))
	prot.POST("/bad-debt-writeoffs/:id/cancel", f6fSend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in f6fVersion, m system.AuditMeta) (*f6finance.Writeoff, error) {
		return svc.CancelWriteoff(ctx, a, c.Param("id"), in.Version, in.Reason, m)
	}))

	// FIN-20
	prot.GET("/post-dated-cheques", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.Cheque, error) {
		return svc.ListCheques(ctx, a, c.Query("branchId"), c.Query("status"), c.Query("direction"))
	}))
	prot.GET("/post-dated-cheques/:id", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*f6finance.Cheque, error) {
		return svc.GetCheque(ctx, a, c.Param("id"))
	}))
	prot.POST("/post-dated-cheques", f6fSend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.ChequeInput, m system.AuditMeta) (*f6finance.Cheque, error) {
		return svc.CreateCheque(ctx, a, in, m)
	}))
	for _, action := range []string{"deposit", "clear", "bounce"} {
		prot.POST("/post-dated-cheques/:id/"+action, f6fSend(http.StatusOK, func(c *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.ChequeAction, m system.AuditMeta) (*f6finance.Cheque, error) {
			return svc.MoveCheque(ctx, a, c.Param("id"), action, in, m)
		}))
	}

	// FIN-21
	prot.GET("/reports/cash-projection", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*f6finance.CashProjection, error) {
		return svc.CashProjectionReport(ctx, a, c.Query("branchId"), c.Query("asOf"), f2Query(c, "horizonDays", 90))
	}))

	// FIN-17 / FIN-18
	prot.GET("/currencies", f6fGet(func(_ *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.Currency, error) {
		return svc.ListCurrencies(ctx, a)
	}))
	prot.POST("/currencies", f6fSend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.CurrencyInput, m system.AuditMeta) (*f6finance.Currency, error) {
		return svc.CreateCurrency(ctx, a, in, m)
	}))
	prot.GET("/exchange-rates", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.ExchangeRate, error) {
		return svc.ListRates(ctx, a, c.Query("currency"))
	}))
	prot.GET("/exchange-rates/latest", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) (*f6finance.ExchangeRate, error) {
		return svc.LatestRate(ctx, a, c.Query("currency"), c.Query("date"))
	}))
	prot.POST("/exchange-rates", f6fSend(http.StatusCreated, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.ExchangeRate, m system.AuditMeta) (*f6finance.ExchangeRate, error) {
		return svc.CreateRate(ctx, a, in, m)
	}))
	prot.POST("/fx/realized-diff", f6fSend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.RealizedDiffInput, m system.AuditMeta) (*f6finance.RealizedDiffResult, error) {
		return svc.RealizedDiff(ctx, a, in, m)
	}))
	prot.GET("/fx/revaluations", f6fGet(func(c *gin.Context, ctx context.Context, a *auth.Actor) ([]f6finance.Revaluation, error) {
		return svc.ListRevaluations(ctx, a, c.Query("branchId"))
	}))
	prot.POST("/fx/revaluations/run", f6fSend(http.StatusOK, func(_ *gin.Context, ctx context.Context, a *auth.Actor, in f6finance.RevaluationInput, m system.AuditMeta) (*f6finance.Revaluation, error) {
		return svc.RunRevaluation(ctx, a, in, m)
	}))
}
