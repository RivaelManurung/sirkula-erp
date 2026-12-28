package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sirkula/api/internal/auth"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/manufacturing"
	"sirkula/api/internal/mrp"
	"sirkula/api/internal/quality"
	"sirkula/api/internal/shared"
)

// mfgCostKeys lists JSON keys stripped from /api/mfg/* responses when the actor lacks costing:view (D-06).
var mfgCostKeys = map[string]struct{}{
	"stdMaterialCost": {}, "stdLaborCost": {}, "stdOverheadCost": {}, "stdTotalCost": {}, "stdUnitCost": {},
	"actualMaterialCost": {}, "actualLaborCost": {}, "actualOverheadCost": {}, "actualTotalCost": {},
	"finishedGoodsCost": {}, "wipBalance": {}, "varianceCost": {}, "totalWipWorkOrders": {}, "wipAccountBalance": {},
	"laborRatePerHour": {}, "overheadRatePerHour": {}, "laborCost": {}, "overheadCost": {}, "totalCost": {},
	"unitCost": {}, "serviceFee": {}, "materialCostSent": {}, "totalReceivedCost": {}, "sentCost": {},
}

func stripCostKeysValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if _, drop := mfgCostKeys[k]; drop {
				continue
			}
			out[k] = stripCostKeysValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = stripCostKeysValue(val)
		}
		return out
	default:
		return v
	}
}

type costStripWriter struct {
	gin.ResponseWriter
	buf *bytes.Buffer
}

func (w *costStripWriter) Write(b []byte) (int, error) {
	return w.buf.Write(b)
}

func mfgCostStripMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		actor := currentActor(c)
		if auth.Authorize(actor, "costing:view", "") == nil {
			c.Next()
			return
		}
		w := &costStripWriter{ResponseWriter: c.Writer, buf: &bytes.Buffer{}}
		c.Writer = w
		c.Next()
		body := w.buf.Bytes()
		ct := w.Header().Get("Content-Type")
		if strings.Contains(ct, "application/json") && len(body) > 0 {
			var parsed any
			if err := json.Unmarshal(body, &parsed); err == nil {
				if stripped, err := json.Marshal(stripCostKeysValue(parsed)); err == nil {
					body = stripped
					w.Header().Set("Content-Length", strconv.Itoa(len(body)))
				}
			}
		}
		_, _ = w.ResponseWriter.Write(body)
	}
}

func (s *Server) registerManufacturingRoutes(prot *gin.RouterGroup) {
	mfg := manufacturing.NewService(s.pool)
	qc := quality.NewService(s.pool)
	plan := mrp.NewService(s.pool)

	g := prot.Group("/mfg")
	g.Use(mfgCostStripMiddleware())

	// Work Centers (MFG-03)
	g.GET("/work-centers", func(c *gin.Context) {
		data, total, err := mfg.ListWorkCenters(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("q"), c.Query("active") == "true", parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.GET("/work-centers/:id", func(c *gin.Context) {
		data, err := mfg.GetWorkCenter(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/work-centers", func(c *gin.Context) {
		var body manufacturing.WorkCenterInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON pusat kerja tidak valid."))
			return
		}
		data, err := mfg.CreateWorkCenter(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	g.PUT("/work-centers/:id", func(c *gin.Context) {
		var body manufacturing.WorkCenterInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON pusat kerja tidak valid."))
			return
		}
		data, err := mfg.UpdateWorkCenter(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Routings (MFG-03)
	g.GET("/routings", func(c *gin.Context) {
		data, total, err := mfg.ListRoutings(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("q"), c.Query("active") == "true", parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.GET("/routings/:id", func(c *gin.Context) {
		data, err := mfg.GetRouting(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/routings", func(c *gin.Context) {
		var body manufacturing.RoutingInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON routing tidak valid."))
			return
		}
		data, err := mfg.CreateRouting(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	g.PUT("/routings/:id", func(c *gin.Context) {
		var body manufacturing.RoutingInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON routing tidak valid."))
			return
		}
		data, err := mfg.UpdateRouting(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// BOMs (MFG-01)
	g.GET("/boms", func(c *gin.Context) {
		data, total, err := mfg.ListBOMs(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("itemId"), c.Query("status"), c.Query("q"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.GET("/boms/:id", func(c *gin.Context) {
		data, err := mfg.GetBOM(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/boms", func(c *gin.Context) {
		var body manufacturing.BOMInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON BOM tidak valid."))
			return
		}
		data, err := mfg.CreateBOM(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	g.PUT("/boms/:id", func(c *gin.Context) {
		var body manufacturing.BOMInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON BOM tidak valid."))
			return
		}
		data, err := mfg.UpdateBOM(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/boms/:id/new-version", func(c *gin.Context) {
		var body manufacturing.BOMInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON versi BOM tidak valid."))
			return
		}
		data, err := mfg.NewBOMVersion(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})

	// Work Orders (MFG-02, MFG-04, MFG-05)
	g.GET("/work-orders", func(c *gin.Context) {
		data, total, err := mfg.ListWorkOrders(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("status"), c.Query("itemId"), c.Query("bomId"), c.Query("q"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.GET("/work-orders/:id", func(c *gin.Context) {
		data, err := mfg.GetWorkOrder(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/work-orders", func(c *gin.Context) {
		var body manufacturing.WorkOrderInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON work order tidak valid."))
			return
		}
		data, err := mfg.CreateWorkOrder(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	g.PUT("/work-orders/:id", func(c *gin.Context) {
		var body manufacturing.WorkOrderInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON work order tidak valid."))
			return
		}
		data, err := mfg.UpdateWorkOrder(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/work-orders/:id/release", func(c *gin.Context) {
		var body struct {
			Version     *int   `json:"version"`
			PostingDate string `json:"postingDate"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := mfg.ReleaseWorkOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.PostingDate, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/work-orders/:id/issues", func(c *gin.Context) {
		var body manufacturing.IssueInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON pemakaian bahan tidak valid."))
			return
		}
		res, err := mfg.IssueMaterial(c.Request.Context(), currentActor(c), c.Param("id"), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, res)
	})
	g.POST("/work-orders/:id/issues/:issueId/cancel", func(c *gin.Context) {
		var body struct {
			PostingDate string `json:"postingDate"`
			Reason      string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON pembatalan tidak valid."))
			return
		}
		res, err := mfg.CancelIssue(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("issueId"), body.PostingDate, body.Reason, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, res)
	})
	g.POST("/work-orders/:id/outputs", func(c *gin.Context) {
		var body manufacturing.OutputInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON hasil produksi tidak valid."))
			return
		}
		res, err := mfg.RecordOutput(c.Request.Context(), currentActor(c), c.Param("id"), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, res)
	})
	g.POST("/work-orders/:id/outputs/:outputId/cancel", func(c *gin.Context) {
		var body struct {
			PostingDate string `json:"postingDate"`
			Reason      string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON pembatalan tidak valid."))
			return
		}
		res, err := mfg.CancelOutput(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("outputId"), body.PostingDate, body.Reason, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, res)
	})
	g.POST("/work-orders/:id/close", func(c *gin.Context) {
		var body struct {
			PostingDate string `json:"postingDate"`
			Reason      string `json:"reason"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := mfg.CloseWorkOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.PostingDate, body.Reason, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/work-orders/:id/cancel", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Alasan pembatalan wajib diisi."))
			return
		}
		data, err := mfg.CancelWorkOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Job Cards (MFG-11)
	g.GET("/job-cards", func(c *gin.Context) {
		data, total, err := mfg.ListJobCards(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("workOrderId"), c.Query("workCenterId"), c.Query("status"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.GET("/job-cards/:id", func(c *gin.Context) {
		data, err := mfg.GetJobCard(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/job-cards", func(c *gin.Context) {
		var body manufacturing.JobCardInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON job card tidak valid."))
			return
		}
		res, err := mfg.CreateJobCard(c.Request.Context(), currentActor(c), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, res)
	})
	g.POST("/job-cards/:id/cancel", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Alasan pembatalan wajib diisi."))
			return
		}
		data, err := mfg.CancelJobCard(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// WIP Summary & Traceability (MFG-05, AC-F8-08)
	g.GET("/wip-summary", func(c *gin.Context) {
		data, err := mfg.GetWIPSummary(c.Request.Context(), currentActor(c), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.GET("/traceability", func(c *gin.Context) {
		data, err := mfg.TraceBatch(c.Request.Context(), currentActor(c), c.Query("batchId"), c.Query("batchNo"), c.Query("itemId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Quality Inspections (MFG-09, INV-16)
	g.GET("/quality-inspections", func(c *gin.Context) {
		data, total, err := qc.ListInspections(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("sourceType"), c.Query("status"), c.Query("batchId"), c.Query("itemId"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.GET("/quality-inspections/:id", func(c *gin.Context) {
		data, err := qc.GetInspection(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/quality-inspections", func(c *gin.Context) {
		var body quality.CreateQIInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON inspeksi mutu tidak valid."))
			return
		}
		data, err := qc.CreateInspection(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	g.POST("/quality-inspections/:id/decide", func(c *gin.Context) {
		var body quality.DecideQIInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON keputusan inspeksi tidak valid."))
			return
		}
		data, err := qc.DecideInspection(c.Request.Context(), currentActor(c), c.Param("id"), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/quality-inspections/:id/return", func(c *gin.Context) {
		var body struct {
			PostingDate string `json:"postingDate"`
			Reason      string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Alasan retur wajib diisi."))
			return
		}
		data, err := qc.ReturnRejectedInspection(c.Request.Context(), currentActor(c), c.Param("id"), body.PostingDate, body.Reason, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Subcontract Orders (MFG-08)
	g.GET("/subcontract-orders", func(c *gin.Context) {
		data, total, err := qc.ListSubcontractOrders(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"), c.Query("status"), c.Query("q"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.GET("/subcontract-orders/:id", func(c *gin.Context) {
		data, err := qc.GetSubcontractOrder(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/subcontract-orders", func(c *gin.Context) {
		var body quality.CreateSubcontractInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON order subkontrak tidak valid."))
			return
		}
		data, err := qc.CreateSubcontractOrder(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	g.POST("/subcontract-orders/:id/send", func(c *gin.Context) {
		var body quality.SendSubcontractInput
		_ = c.ShouldBindJSON(&body)
		data, err := qc.SendSubcontractMaterials(c.Request.Context(), currentActor(c), c.Param("id"), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/subcontract-orders/:id/receive", func(c *gin.Context) {
		var body quality.ReceiveSubcontractInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON penerimaan subkontrak tidak valid."))
			return
		}
		data, err := qc.ReceiveSubcontractOutput(c.Request.Context(), currentActor(c), c.Param("id"), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/subcontract-orders/:id/cancel", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Alasan pembatalan wajib diisi."))
			return
		}
		data, err := qc.CancelSubcontractOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/subcontract-orders/:id/return-materials", func(c *gin.Context) {
		var body quality.ReturnSubcontractInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON pengembalian bahan tidak valid."))
			return
		}
		data, err := qc.ReturnSubcontractMaterials(c.Request.Context(), currentActor(c), c.Param("id"), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/subcontract-orders/:id/cancel-receipt", func(c *gin.Context) {
		var body quality.CancelSubcontractReceiptInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON pembatalan penerimaan tidak valid."))
			return
		}
		data, err := qc.CancelSubcontractReceipt(c.Request.Context(), currentActor(c), c.Param("id"), body, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Demand Forecasts (INV-17)
	g.GET("/demand-forecasts", func(c *gin.Context) {
		data, total, err := plan.ListForecasts(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("itemId"), c.Query("period"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.POST("/demand-forecasts", func(c *gin.Context) {
		var body mrp.ForecastInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON demand forecast tidak valid."))
			return
		}
		data, err := plan.UpsertForecast(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.POST("/demand-forecasts/import", func(c *gin.Context) {
		var body mrp.ImportForecastInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON impor forecast tidak valid."))
			return
		}
		data, err := plan.ImportForecasts(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// MRP (MFG-06)
	g.POST("/mrp/run", func(c *gin.Context) {
		var body mrp.RunMRPInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON MRP tidak valid."))
			return
		}
		data, err := plan.RunMRP(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	g.GET("/mrp/proposals", func(c *gin.Context) {
		data, total, err := plan.ListMRPProposals(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("period"), c.Query("proposalType"), c.Query("status"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	g.POST("/mrp/proposals/:id/dismiss", func(c *gin.Context) {
		data, err := plan.DismissMRPProposal(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
}
