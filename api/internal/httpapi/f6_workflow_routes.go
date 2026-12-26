package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/f6workflow"
	"sirkula/api/internal/shared"
)

// registerF6Workflow memasang rute F6 bagian workflow (APR-05..07, DOC-05..06, RPT-07).
// Hak akses dan cabang diperiksa di dalam f6workflow.
func (s *Server) registerF6Workflow(prot *gin.RouterGroup) {
	svc := f6workflow.NewService(s.pool, s.purchasing)

	respond := func(c *gin.Context, status int, data any, err error) {
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(status, gin.H{"data": data})
	}
	bind := func(c *gin.Context, in any) bool {
		if err := c.ShouldBindJSON(in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return false
		}
		return true
	}

	// APR-05
	prot.GET("/approval-delegations", func(c *gin.Context) {
		data, err := svc.ListDelegations(c.Request.Context(), currentActor(c))
		respond(c, http.StatusOK, data, err)
	})
	prot.GET("/approval-delegations/user-options", func(c *gin.Context) {
		data, err := svc.UserOptions(c.Request.Context(), currentActor(c))
		respond(c, http.StatusOK, data, err)
	})
	prot.POST("/approval-delegations", func(c *gin.Context) {
		var in f6workflow.DelegationInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.CreateDelegation(c.Request.Context(), currentActor(c), in, auditMeta(c))
		respond(c, http.StatusCreated, data, err)
	})
	prot.PUT("/approval-delegations/:id", func(c *gin.Context) {
		var in f6workflow.DelegationInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.UpdateDelegation(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		respond(c, http.StatusOK, data, err)
	})

	// APR-06, APR-07
	prot.POST("/approvals/bulk-decide", func(c *gin.Context) {
		var in f6workflow.BulkInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.BulkDecide(c.Request.Context(), currentActor(c), in, auditMeta(c))
		respond(c, http.StatusOK, data, err)
	})
	prot.GET("/approvals/overdue", func(c *gin.Context) {
		hours, err := strconv.Atoi(c.DefaultQuery("hours", "24"))
		if err != nil {
			writeErr(c, shared.BadRequest("Batas jam harus berupa angka."))
			return
		}
		data, err := svc.ListOverdue(c.Request.Context(), currentActor(c), hours)
		respond(c, http.StatusOK, data, err)
	})
	prot.POST("/approvals/escalate", func(c *gin.Context) {
		var in f6workflow.EscalateInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.Escalate(c.Request.Context(), currentActor(c), in)
		respond(c, http.StatusOK, data, err)
	})

	// DOC-05
	prot.GET("/print-templates", func(c *gin.Context) {
		data, err := svc.ListTemplates(c.Request.Context(), currentActor(c))
		respond(c, http.StatusOK, data, err)
	})
	prot.GET("/print-templates/:id", func(c *gin.Context) {
		data, err := svc.GetTemplate(c.Request.Context(), currentActor(c), c.Param("id"))
		respond(c, http.StatusOK, data, err)
	})
	save := func(status int) gin.HandlerFunc {
		return func(c *gin.Context) {
			var in f6workflow.PrintTemplateInput
			if !bind(c, &in) {
				return
			}
			data, err := svc.SaveTemplate(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
			respond(c, status, data, err)
		}
	}
	prot.POST("/print-templates", save(http.StatusCreated))
	prot.PUT("/print-templates/:id", save(http.StatusOK))

	// DOC-06
	archiveFilter := func(c *gin.Context) f6workflow.ArchiveFilter {
		limit := f2Query(c, "limit", 20)
		if limit < 1 || limit > 200 {
			limit = 20
		}
		return f6workflow.ArchiveFilter{
			Q: c.Query("q"), DocType: c.Query("docType"), BranchID: c.Query("branchId"),
			FromDate: c.Query("fromDate"), ToDate: c.Query("toDate"), Limit: limit, Offset: f2Query(c, "offset", 0),
		}
	}
	prot.GET("/archive/search", func(c *gin.Context) {
		data, total, err := svc.SearchArchive(c.Request.Context(), currentActor(c), archiveFilter(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/archive/export", func(c *gin.Context) {
		format := c.DefaultQuery("format", "csv")
		out, err := svc.ExportArchive(c.Request.Context(), currentActor(c), archiveFilter(c), format, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		contentType := "text/csv; charset=utf-8"
		if format == "json" {
			contentType = "application/json; charset=utf-8"
		}
		c.Header("Content-Disposition", `attachment; filename="arsip-dokumen.`+format+`"`)
		c.Data(http.StatusOK, contentType, out)
	})

	// RPT-07
	prot.GET("/reports/pivot", func(c *gin.Context) {
		data, err := svc.Pivot(c.Request.Context(), currentActor(c), f6workflow.PivotQuery{
			Source: c.DefaultQuery("source", "sales"), RowDim: c.DefaultQuery("rowDim", "branch"),
			ColDim: c.DefaultQuery("colDim", "month"), Metric: c.DefaultQuery("metric", "amount"),
			From: c.Query("from"), To: c.Query("to"), BranchID: c.Query("branchId"),
		})
		respond(c, http.StatusOK, data, err)
	})
}
