package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/f7crm"
	"sirkula/api/internal/master"
	"sirkula/api/internal/sales"
	"sirkula/api/internal/shared"
)

// registerF7CRM memasang rute F7 bagian crm (CRM-01..05, CRM-07, CRM-08).
func (s *Server) registerF7CRM(prot *gin.RouterGroup) {
	svc := f7crm.NewService(s.pool, master.NewService(s.pool), sales.NewService(s.pool))

	// Hak akses dan cabang diperiksa di f7crm; di sini hanya gerbang dasar.
	handle := func(status int, perm string, fn func(c *gin.Context, a *auth.Actor) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			actor := currentActor(c)
			if !requireAnyPerm(c, actor, perm) {
				return
			}
			data, err := fn(c, actor)
			if err != nil {
				writeErr(c, err)
				return
			}
			c.JSON(status, gin.H{"data": data})
		}
	}
	const view, create, approve = "sales_orders:view", "sales_orders:create", "sales_orders:approve"
	g := prot.Group("/crm")

	g.GET("/owners", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListOwners(c.Request.Context(), a, c.Query("branchId"))
	}))

	g.GET("/leads", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListLeads(c.Request.Context(), a, c.Query("branchId"), c.Query("status"), c.Query("search"))
	}))
	g.POST("/leads/check-duplicates", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.LeadInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.CheckDuplicates(c.Request.Context(), a, in, c.Query("excludeId"))
	}))
	saveLead := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.LeadInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveLead(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	g.POST("/leads", handle(http.StatusCreated, create, saveLead))
	g.PUT("/leads/:id", handle(http.StatusOK, create, saveLead))
	g.POST("/leads/:id/customer", handle(http.StatusOK, create, func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.ConvertInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.ConvertLead(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}))

	g.GET("/stages", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListStages(c.Request.Context(), a)
	}))
	saveStage := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.StageInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveStage(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	g.POST("/stages", handle(http.StatusCreated, approve, saveStage))
	g.PUT("/stages/:id", handle(http.StatusOK, approve, saveStage))

	g.GET("/opportunities", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListOpportunities(c.Request.Context(), a, c.Query("branchId"), c.Query("ownerId"))
	}))
	g.GET("/opportunities/:id", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetOpportunity(c.Request.Context(), a, c.Param("id"))
	}))
	saveOpp := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.OpportunityInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveOpportunity(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	g.POST("/opportunities", handle(http.StatusCreated, create, saveOpp))
	g.PUT("/opportunities/:id", handle(http.StatusOK, create, saveOpp))
	g.POST("/opportunities/:id/move", handle(http.StatusOK, create, func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.MoveInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.MoveOpportunity(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}))
	g.POST("/opportunities/:id/quotation", handle(http.StatusCreated, create, func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.QuoteInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateQuotation(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}))

	g.GET("/activities", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListActivities(c.Request.Context(), a, c.Query("branchId"), c.Query("due"), c.Query("today"))
	}))
	saveActivity := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.ActivityInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveActivity(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	g.POST("/activities", handle(http.StatusCreated, create, saveActivity))
	g.PUT("/activities/:id", handle(http.StatusOK, create, saveActivity))

	g.GET("/customers/:id", handle(http.StatusOK, "contacts:view", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetCustomer360(c.Request.Context(), a, c.Param("id"))
	}))

	g.GET("/targets", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListTargets(c.Request.Context(), a, c.Query("branchId"))
	}))
	g.GET("/targets/:id/invoices", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.TargetInvoices(c.Request.Context(), a, c.Param("id"))
	}))
	saveTarget := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7crm.TargetInput
		if err := crmBind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveTarget(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	g.POST("/targets", handle(http.StatusCreated, approve, saveTarget))
	g.PUT("/targets/:id", handle(http.StatusOK, approve, saveTarget))

	g.GET("/forecast", handle(http.StatusOK, view, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetForecast(c.Request.Context(), a, c.Query("branchId"), c.Query("ownerId"), c.Query("from"), c.Query("to"))
	}))
}

func crmBind(c *gin.Context, in any) error {
	if err := c.ShouldBindJSON(in); err != nil {
		return shared.BadRequest("Format JSON tidak valid.")
	}
	return nil
}
