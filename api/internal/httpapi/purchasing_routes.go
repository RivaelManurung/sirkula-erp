package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/purchasing"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type purchasingActionFn func(ctx context.Context, actor *auth.Actor, id string, version int, key string, meta system.AuditMeta) (any, error)

func purchasingAction(c *gin.Context, fn purchasingActionFn) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	data, err := fn(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, key, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func purchasingVersionOnly(fn func(ctx context.Context, actor *auth.Actor, id string, version int, meta system.AuditMeta) (any, error)) purchasingActionFn {
	return func(ctx context.Context, actor *auth.Actor, id string, version int, key string, meta system.AuditMeta) (any, error) {
		return fn(ctx, actor, id, version, meta)
	}
}

func purchasingReasonOnly(fn func(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (any, error)) purchasingActionFn {
	return func(ctx context.Context, actor *auth.Actor, id string, version int, key string, meta system.AuditMeta) (any, error) {
		// reason is read by the caller wrapper; handled separately below
		return fn(ctx, actor, id, version, "", meta)
	}
}

func (s *Server) purchasingCancel(c *gin.Context, fn func(ctx context.Context, actor *auth.Actor, id string, version int, reason string, meta system.AuditMeta) (any, error)) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := fn(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func purchasingQuery(c *gin.Context, key string, fallback int) int {
	v, err := strconv.Atoi(c.Query(key))
	if err != nil || v < 0 {
		return fallback
	}
	return v
}

func (s *Server) registerPurchasingRoutes(prot *gin.RouterGroup) {
	p := s.purchasing
	// --- Approval & master sensitif (APR-01, APR-02, APR-08, MD-16) ---
	prot.GET("/approval-rules", func(c *gin.Context) {
		data, err := p.ListApprovalRules(c.Request.Context(), currentActor(c), c.Query("docType"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/approval-rules", func(c *gin.Context) {
		var in purchasing.ApprovalRuleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateApprovalRule(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/approval-rules/:id", func(c *gin.Context) {
		var in purchasing.ApprovalRuleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateApprovalRule(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/approvals", func(c *gin.Context) {
		data, total, err := p.ListApprovals(c.Request.Context(), currentActor(c), purchasing.ApprovalFilter{Status: c.Query("status"), DocType: c.Query("docType"), BranchID: c.Query("branchId")})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/approvals/:id", func(c *gin.Context) {
		data, err := p.GetApproval(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/approvals/:id/decide", func(c *gin.Context) {
		var body struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.DecideApproval(c.Request.Context(), currentActor(c), c.Param("id"), body.Decision, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	prot.GET("/parties/:id/bank-accounts", func(c *gin.Context) {
		data, err := p.ListPartyBankAccounts(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/parties/:id/bank-accounts", func(c *gin.Context) {
		var in purchasing.PartyBankAccountInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.RequestPartyBankAccountChange(c.Request.Context(), currentActor(c), c.Param("id"), "", in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/parties/:id/bank-accounts/:bankAccountId", func(c *gin.Context) {
		var in purchasing.PartyBankAccountInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.RequestPartyBankAccountChange(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("bankAccountId"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/parties/:id/bank-accounts/:bankAccountId/deactivate", func(c *gin.Context) {
		data, err := p.RequestDeactivatePartyBankAccount(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("bankAccountId"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/parties/:id/supplier-setting", func(c *gin.Context) {
		data, err := p.GetSupplierSetting(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/parties/:id/supplier-setting", func(c *gin.Context) {
		var in purchasing.SupplierSettingInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateSupplierSetting(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/terms-templates", func(c *gin.Context) {
		data, err := p.ListTermsTemplates(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/terms-templates", func(c *gin.Context) {
		var in purchasing.TermsTemplateInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateTermsTemplate(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/terms-templates/:id", func(c *gin.Context) {
		var in purchasing.TermsTemplateInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateTermsTemplate(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- Purchase requests ---
	prot.GET("/purchase-requests", func(c *gin.Context) {
		data, total, err := p.ListPurchaseRequests(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("status"), c.Query("q"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/purchase-requests/:id", func(c *gin.Context) {
		data, err := p.GetPurchaseRequest(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-requests", func(c *gin.Context) {
		var in purchasing.PRInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreatePurchaseRequest(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/purchase-requests/:id", func(c *gin.Context) {
		var in purchasing.PRInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdatePurchaseRequest(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-requests/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitPurchaseRequest(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/purchase-requests/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostPurchaseRequest(ctx, actor, id, v, meta)
		})
	})
	prot.POST("/purchase-requests/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelPurchaseRequest(ctx, actor, id, v, reason, meta)
		})
	})

	// --- Purchase orders ---
	prot.GET("/purchase-orders", func(c *gin.Context) {
		qp, ok := parseListQuery(c)
		if !ok {
			return
		}
		data, total, err := p.ListPurchaseOrders(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"), c.Query("status"), c.Query("q"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0), qp)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/purchase-orders/last-price", func(c *gin.Context) {
		data, err := p.LastPurchasePrice(c.Request.Context(), currentActor(c), c.Query("vendorId"), c.Query("itemId"), c.Query("uomId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/purchase-orders/quote-lines/:quoteId", func(c *gin.Context) {
		data, err := p.GetQuoteLinesForPO(c.Request.Context(), currentActor(c), c.Param("quoteId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/purchase-orders/:id", func(c *gin.Context) {
		data, err := p.GetPurchaseOrder(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-orders", func(c *gin.Context) {
		var in purchasing.POInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreatePurchaseOrder(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/purchase-orders/:id", func(c *gin.Context) {
		var in purchasing.POInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdatePurchaseOrder(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-orders/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitPurchaseOrder(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/purchase-orders/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostPurchaseOrder(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/purchase-orders/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelPurchaseOrder(ctx, actor, id, v, reason, meta)
		})
	})
	prot.POST("/purchase-orders/:id/short-close", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.ShortClosePurchaseOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-orders/:id/reopen", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := p.ReopenPurchaseOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-orders/:id/revise-lines", func(c *gin.Context) {
		var body struct {
			Version int                        `json:"version"`
			Reason  string                     `json:"reason"`
			Lines   []purchasing.POLineInput   `json:"lines"`
			Charges []purchasing.POChargeInput `json:"charges"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.RevisePurchaseOrderLines(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Lines, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-orders/:id/copy", func(c *gin.Context) {
		data, err := p.CopyPurchaseOrder(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.POST("/purchase-orders/:id/vendor-confirmation", func(c *gin.Context) {
		var in purchasing.POVendorConfirmationInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.SetPurchaseOrderVendorConfirmation(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-orders/:id/hold", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.HoldPurchaseOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-orders/:id/release", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.ReleasePurchaseOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- Goods receipts ---
	prot.GET("/goods-receipts", func(c *gin.Context) {
		qp, ok := parseListQuery(c)
		if !ok {
			return
		}
		data, total, err := p.ListGoodsReceipts(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"), c.Query("poId"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0), qp)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/goods-receipts/:id", func(c *gin.Context) {
		data, err := p.GetGoodsReceipt(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/goods-receipts", func(c *gin.Context) {
		var in purchasing.GRInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateGoodsReceipt(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/goods-receipts/:id", func(c *gin.Context) {
		var in purchasing.GRInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateGoodsReceipt(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/goods-receipts/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitGoodsReceipt(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/goods-receipts/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostGoodsReceipt(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/goods-receipts/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelGoodsReceipt(ctx, actor, id, v, reason, meta)
		})
	})
	prot.POST("/goods-receipts/:id/inspect", func(c *gin.Context) {
		var in purchasing.InspectInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.InspectGoodsReceipt(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- Vendor bills ---
	prot.GET("/vendor-bills", func(c *gin.Context) {
		qp, ok := parseListQuery(c)
		if !ok {
			return
		}
		data, total, err := p.ListVendorBills(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"), c.Query("status"), c.Query("q"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0), qp)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/vendor-bills/:id", func(c *gin.Context) {
		data, err := p.GetVendorBill(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/vendor-bills", func(c *gin.Context) {
		var in purchasing.BillInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateVendorBill(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/vendor-bills/:id", func(c *gin.Context) {
		var in purchasing.BillInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateVendorBill(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/vendor-bills/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitVendorBill(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/vendor-bills/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostVendorBill(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/vendor-bills/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelVendorBill(ctx, actor, id, v, reason, meta)
		})
	})
	prot.POST("/vendor-bills/:id/hold", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Hold    bool   `json:"hold"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.SetVendorBillHold(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Hold, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- Bank accounts, cash transfers, cash transactions, withholding ---
	prot.GET("/bank-accounts", func(c *gin.Context) {
		data, err := p.ListBankAccounts(c.Request.Context(), currentActor(c), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/bank-accounts", func(c *gin.Context) {
		var in purchasing.BankAccountInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateBankAccount(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/bank-accounts/:id", func(c *gin.Context) {
		var in purchasing.BankAccountInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateBankAccount(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	prot.GET("/cash-transfers", func(c *gin.Context) {
		data, total, err := p.ListCashTransfers(c.Request.Context(), currentActor(c), c.Query("branchId"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/cash-transfers/:id", func(c *gin.Context) {
		data, err := p.GetCashTransfer(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/cash-transfers", func(c *gin.Context) {
		var in purchasing.CashTransferInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateCashTransfer(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/cash-transfers/:id", func(c *gin.Context) {
		var in purchasing.CashTransferInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateCashTransfer(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/cash-transfers/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitCashTransfer(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/cash-transfers/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostCashTransfer(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/cash-transfers/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelCashTransfer(ctx, actor, id, v, reason, meta)
		})
	})

	prot.GET("/cash-transactions", func(c *gin.Context) {
		data, total, err := p.ListCashTransactions(c.Request.Context(), currentActor(c), c.Query("branchId"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/cash-transactions/:id", func(c *gin.Context) {
		data, err := p.GetCashTransaction(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/cash-transactions", func(c *gin.Context) {
		var in purchasing.CashTransactionInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateCashTransaction(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/cash-transactions/:id", func(c *gin.Context) {
		var in purchasing.CashTransactionInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateCashTransaction(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/cash-transactions/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitCashTransaction(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/cash-transactions/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostCashTransaction(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/cash-transactions/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelCashTransaction(ctx, actor, id, v, reason, meta)
		})
	})

	prot.GET("/withholding-types", func(c *gin.Context) {
		data, err := p.ListWithholdingTypes(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/withholding-types", func(c *gin.Context) {
		var in purchasing.WithholdingTypeInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateWithholdingType(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})

	// --- Payments & advances ---
	prot.GET("/payments", func(c *gin.Context) {
		data, total, err := p.ListPayments(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/payments/:id", func(c *gin.Context) {
		data, err := p.GetPayment(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payments", func(c *gin.Context) {
		var in purchasing.PaymentInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreatePayment(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/payments/:id", func(c *gin.Context) {
		var in struct {
			Version int `json:"version"`
			purchasing.PaymentInput
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdatePayment(c.Request.Context(), currentActor(c), c.Param("id"), in.Version, in.PaymentInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payments/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitPayment(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/payments/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostPayment(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/payments/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelPayment(ctx, actor, id, v, reason, meta)
		})
	})
	prot.POST("/payments/:id/allocate", func(c *gin.Context) {
		var body struct {
			Version     int                                 `json:"version"`
			Allocations []purchasing.PaymentAllocationInput `json:"allocations"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.AllocatePayment(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Allocations, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/payment-allocations/:id/release", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.ReleaseAllocation(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- Purchase returns ---
	prot.GET("/purchase-returns", func(c *gin.Context) {
		data, total, err := p.ListPurchaseReturns(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/purchase-returns/:id", func(c *gin.Context) {
		data, err := p.GetPurchaseReturn(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-returns", func(c *gin.Context) {
		var in purchasing.ReturnInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreatePurchaseReturn(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/purchase-returns/:id", func(c *gin.Context) {
		var in struct {
			Version int `json:"version"`
			purchasing.ReturnInput
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdatePurchaseReturn(c.Request.Context(), currentActor(c), c.Param("id"), in.Version, in.ReturnInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/purchase-returns/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitPurchaseReturn(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/purchase-returns/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostPurchaseReturn(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/purchase-returns/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelPurchaseReturn(ctx, actor, id, v, reason, meta)
		})
	})

	// --- Debit notes ---
	prot.GET("/debit-notes", func(c *gin.Context) {
		data, total, err := p.ListDebitNotes(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/debit-notes/:id", func(c *gin.Context) {
		data, err := p.GetDebitNote(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/debit-notes", func(c *gin.Context) {
		var in purchasing.DebitNoteInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateDebitNote(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/debit-notes/:id", func(c *gin.Context) {
		var in struct {
			Version int `json:"version"`
			purchasing.DebitNoteInput
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateDebitNote(c.Request.Context(), currentActor(c), c.Param("id"), in.Version, in.DebitNoteInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/debit-notes/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitDebitNote(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/debit-notes/:id/post", func(c *gin.Context) {
		purchasingAction(c, func(ctx context.Context, actor *auth.Actor, id string, v int, key string, meta system.AuditMeta) (any, error) {
			return p.PostDebitNote(ctx, actor, id, v, key, meta)
		})
	})
	prot.POST("/debit-notes/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelDebitNote(ctx, actor, id, v, reason, meta)
		})
	})

	// --- Transfer requests ---
	prot.GET("/transfer-requests", func(c *gin.Context) {
		data, total, err := p.ListTransferRequests(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "meta": gin.H{"total": total}})
	})
	prot.GET("/transfer-requests/:id", func(c *gin.Context) {
		data, err := p.GetTransferRequest(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/transfer-requests", func(c *gin.Context) {
		var in purchasing.TransferRequestInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.CreateTransferRequest(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/transfer-requests/:id", func(c *gin.Context) {
		var in struct {
			Version int `json:"version"`
			purchasing.TransferRequestInput
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := p.UpdateTransferRequest(c.Request.Context(), currentActor(c), c.Param("id"), in.Version, in.TransferRequestInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/transfer-requests/:id/submit", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.SubmitTransferRequest(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/transfer-requests/:id/post", func(c *gin.Context) {
		purchasingAction(c, purchasingVersionOnly(func(ctx context.Context, actor *auth.Actor, id string, v int, meta system.AuditMeta) (any, error) {
			return p.PostTransferRequest(ctx, actor, id, v, meta)
		}))
	})
	prot.POST("/transfer-requests/:id/cancel", func(c *gin.Context) {
		s.purchasingCancel(c, func(ctx context.Context, actor *auth.Actor, id string, v int, reason string, meta system.AuditMeta) (any, error) {
			return p.CancelTransferRequest(ctx, actor, id, v, reason, meta)
		})
	})
	prot.POST("/transfer-requests/:id/create-transfer", func(c *gin.Context) {
		data, err := p.CreateTransferFromRequest(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})

	// --- Reports ---
	prot.GET("/reports/ap-aging", func(c *gin.Context) {
		data, err := p.APAgingReport(c.Request.Context(), currentActor(c), c.Query("asOf"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/purchasing", func(c *gin.Context) {
		data, err := p.PurchasingReport(c.Request.Context(), currentActor(c), c.Query("from"), c.Query("to"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/received-not-billed", func(c *gin.Context) {
		data, err := p.ReceivedNotBilledRegister(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/ordered-not-received", func(c *gin.Context) {
		data, err := p.OrderedNotReceivedRegister(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("vendorId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- Print & document chain (DOC-02, DOC-03, DOC-10) ---
	printRoute := func(path, docType string, fn func(ctx context.Context, actor *auth.Actor, id string) (string, error)) {
		prot.GET(path, func(c *gin.Context) {
			out, err := fn(c.Request.Context(), currentActor(c), c.Param("id"))
			if err != nil {
				writeErr(c, err)
				return
			}
			c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
			c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(out))
		})
	}
	printRoute("/purchase-orders/:id/print", "purchase_order", p.PrintPurchaseOrder)
	printRoute("/goods-receipts/:id/print", "goods_receipt", p.PrintGoodsReceipt)
	printRoute("/vendor-bills/:id/print", "vendor_bill", p.PrintVendorBill)
	printRoute("/payments/:id/print", "payment", p.PrintPayment)
	printRoute("/purchase-returns/:id/print", "purchase_return", p.PrintPurchaseReturn)
	printRoute("/debit-notes/:id/print", "debit_note", p.PrintDebitNote)
	prot.GET("/document-chain/:type/:id", func(c *gin.Context) {
		docType := c.Param("type")
		switch docType {
		case "quotation", "sales_order", "delivery_note", "sales_invoice", "customer_receipt", "sales_return", "credit_note", "stock_disposal":
			data, err := s.sales.GetSalesDocumentChain(c.Request.Context(), currentActor(c), docType, c.Param("id"))
			if err != nil {
				writeErr(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"data": data})
			return
		}
		data, err := p.DocumentChain(c.Request.Context(), currentActor(c), docType, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
}
