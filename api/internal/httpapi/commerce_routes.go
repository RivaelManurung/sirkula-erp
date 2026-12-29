package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/catalog"
	"sirkula/api/internal/collections"
	"sirkula/api/internal/fulfillment"
	"sirkula/api/internal/pos"
	"sirkula/api/internal/procurement"
	"sirkula/api/internal/shared"
)

func (s *Server) registerCommerceRoutes(prot *gin.RouterGroup) {
	proc := s.procurement
	cat := s.catalog
	ful := s.fulfillment
	posSvc := s.pos
	comm := s.collections

	// =========================================================================
	// 22.1 Saran Restock, RFQ, Daftar Harga Pemasok & Landed Cost
	// =========================================================================
	prot.GET("/inventory/restock-suggestions", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "purchase_orders:view") {
			return
		}
		data, err := proc.GetRestockSuggestions(c.Request.Context(), actor, c.Query("branchId"), c.Query("warehouseId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/inventory/restock-suggestions/generate-pr", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create") {
			return
		}
		var in procurement.GeneratePRInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.GeneratePRFromSuggestions(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})

	// RFQ (PUR-09)
	prot.GET("/rfqs", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:view") {
			return
		}
		data, total, err := proc.ListRFQs(c.Request.Context(), actor, procurement.RFQFilter{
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
	prot.GET("/rfqs/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:view") {
			return
		}
		data, err := proc.GetRFQ(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/rfqs", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create") {
			return
		}
		var in procurement.RFQInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.CreateRFQ(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/rfqs/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create") {
			return
		}
		var in procurement.RFQInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.UpdateRFQ(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/rfqs/:id/send", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create", "purchase_orders:post") {
			return
		}
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := proc.SendRFQ(c.Request.Context(), actor, c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/rfqs/:id/quotes", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create") {
			return
		}
		var in procurement.RFQQuoteInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.RecordQuote(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.GET("/rfqs/:id/compare", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:view") {
			return
		}
		data, err := proc.CompareRFQ(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/rfqs/:id/award", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create", "purchase_orders:approve") {
			return
		}
		var in procurement.RFQAwardInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.AwardRFQ(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/rfqs/:id/cancel", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:cancel") {
			return
		}
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.CancelRFQ(c.Request.Context(), actor, c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Vendor Price Lists (PUR-10)
	prot.GET("/vendor-price-lists", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:view", "contacts:view") {
			return
		}
		var activePtr *bool
		if raw := strings.TrimSpace(c.Query("active")); raw != "" {
			v := raw == "true" || raw == "1"
			activePtr = &v
		}
		data, total, err := proc.ListVendorPriceLists(c.Request.Context(), actor, procurement.VendorPriceListFilter{
			VendorID: c.Query("vendorId"),
			Active:   activePtr,
			Limit:    purchasingQuery(c, "limit", 50),
			Offset:   purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/vendor-price-lists/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:view", "contacts:view") {
			return
		}
		data, err := proc.GetVendorPriceList(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/vendor-price-lists", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create", "contacts:create") {
			return
		}
		var in procurement.VendorPriceListInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.CreateVendorPriceList(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/vendor-price-lists/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create", "contacts:create") {
			return
		}
		var in procurement.VendorPriceListInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.UpdateVendorPriceList(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/vendor-price-lists/import", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "purchase_orders:create", "contacts:create") {
			return
		}
		var body struct {
			Items []procurement.VendorPriceListInput `json:"items"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.ImportVendorPriceLists(c.Request.Context(), actor, body.Items, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Landed Cost (PUR-12)
	prot.GET("/landed-costs", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "invoices_payments:view") {
			return
		}
		data, total, err := proc.ListLandedCosts(c.Request.Context(), actor, procurement.LandedCostFilter{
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
	prot.GET("/landed-costs/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "invoices_payments:view") {
			return
		}
		data, err := proc.GetLandedCost(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/landed-costs", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:create", "invoices_payments:create") {
			return
		}
		var in procurement.LandedCostInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.CreateLandedCost(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/landed-costs/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:create", "invoices_payments:create") {
			return
		}
		var in procurement.LandedCostInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.UpdateLandedCost(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/landed-costs/:id/post", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:post", "invoices_payments:post") {
			return
		}
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := proc.PostLandedCost(c.Request.Context(), actor, c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/landed-costs/:id/cancel", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:cancel", "invoices_payments:cancel") {
			return
		}
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := proc.CancelLandedCost(c.Request.Context(), actor, c.Param("id"), body.Version, body.Reason, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// =========================================================================
	// 22.2 Varian, Paket Jual, Pengganti, Kode Pihak Lain, Promo & Repack
	// =========================================================================
	prot.GET("/items/:id/variants", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:view") {
			return
		}
		data, err := cat.ListVariants(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/items/:id/variants", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create") {
			return
		}
		var in catalog.CreateVariantInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.CreateVariant(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})

	// Bundles (MD-17)
	prot.GET("/bundles", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:view") {
			return
		}
		data, err := cat.ListBundles(c.Request.Context(), actor, c.Query("q"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/bundles/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:view") {
			return
		}
		data, err := cat.GetBundle(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/bundles", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create") {
			return
		}
		var in catalog.CreateBundleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.CreateBundle(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/bundles/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create") {
			return
		}
		var in catalog.UpdateBundleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.UpdateBundle(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/bundles/:id/expand", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:view") {
			return
		}
		qty := c.DefaultQuery("qty", "1")
		data, err := cat.ExpandBundle(c.Request.Context(), actor, c.Param("id"), qty)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Substitutes (MD-18)
	prot.GET("/items/:id/substitutes", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:view") {
			return
		}
		data, err := cat.ListSubstitutes(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/items/:id/substitutes", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create") {
			return
		}
		var in catalog.AddSubstituteInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.AddSubstitute(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.DELETE("/items/:id/substitutes/:subId", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create") {
			return
		}
		if err := cat.DeleteSubstitute(c.Request.Context(), actor, c.Param("id"), c.Param("subId"), auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// Partner Item Codes (MD-19)
	prot.GET("/partner-item-codes", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:view", "contacts:view") {
			return
		}
		data, err := cat.ListPartnerItemCodes(c.Request.Context(), actor, catalog.PartnerItemCodeFilter{
			PartyID: c.Query("partyId"),
			ItemID:  c.Query("itemId"),
			Kind:    c.Query("kind"),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/partner-item-codes", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create", "contacts:create") {
			return
		}
		var in catalog.CreatePartnerItemCodeInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.CreatePartnerItemCode(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/partner-item-codes/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create", "contacts:create") {
			return
		}
		var in catalog.UpdatePartnerItemCodeInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.UpdatePartnerItemCode(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.DELETE("/partner-item-codes/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "items:create", "contacts:create") {
			return
		}
		if err := cat.DeletePartnerItemCode(c.Request.Context(), actor, c.Param("id"), auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// Promos (SAL-13)
	prot.GET("/promos", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "sales_orders:view", "pricing:view") {
			return
		}
		var activePtr *bool
		if raw := strings.TrimSpace(c.Query("active")); raw != "" {
			v := raw == "true" || raw == "1"
			activePtr = &v
		}
		data, err := cat.ListPromos(c.Request.Context(), actor, catalog.PromoFilter{
			BranchID: c.Query("branchId"),
			ItemID:   c.Query("itemId"),
			Active:   activePtr,
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/promos/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "sales_orders:view", "pricing:view") {
			return
		}
		data, err := cat.GetPromo(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/promos", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "sales_orders:create", "pricing:create") {
			return
		}
		var in catalog.CreatePromoInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.CreatePromo(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/promos/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "sales_orders:create", "pricing:create") {
			return
		}
		var in catalog.UpdatePromoInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.UpdatePromo(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/promos/evaluate", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "sales_orders:view", "pricing:view", "invoices_payments:view") {
			return
		}
		var in catalog.EvaluatePromosInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.EvaluatePromos(c.Request.Context(), actor, in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Repack (MFG-07)
	prot.GET("/repacks", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view") {
			return
		}
		data, err := cat.ListRepacks(c.Request.Context(), actor, catalog.RepackFilter{
			BranchID: c.Query("branchId"),
			Status:   c.Query("status"),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/repacks/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view") {
			return
		}
		data, err := cat.GetRepack(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/repacks", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:create") {
			return
		}
		var in catalog.CreateRepackInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.CreateRepack(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/repacks/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:create") {
			return
		}
		var in catalog.UpdateRepackInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.UpdateRepack(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/repacks/:id/post", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:post") {
			return
		}
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := cat.PostRepack(c.Request.Context(), actor, c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/repacks/:id/cancel", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:cancel") {
			return
		}
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := cat.CancelRepack(c.Request.Context(), actor, c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// =========================================================================
	// 22.3 ATP, Picking/Packing, Pengiriman, Gudang Mobile & Label
	// =========================================================================
	prot.GET("/inventory/atp", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "sales_orders:view") {
			return
		}
		data, err := ful.GetATP(c.Request.Context(), actor, c.Query("itemId"), c.Query("warehouseId"), c.Query("branchId"), c.DefaultQuery("requiredQty", "1"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Pick Lists (SAL-17)
	prot.GET("/pick-lists", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "delivery_notes:view") {
			return
		}
		data, total, err := ful.ListPickLists(c.Request.Context(), actor, fulfillment.PickListFilter{
			BranchID:    c.Query("branchId"),
			WarehouseID: c.Query("warehouseId"),
			Status:      c.Query("status"),
			Limit:       purchasingQuery(c, "limit", 50),
			Offset:      purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/pick-lists/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "delivery_notes:view") {
			return
		}
		data, err := ful.GetPickList(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/pick-lists", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:create", "delivery_notes:create") {
			return
		}
		var in fulfillment.PickListInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.CreatePickList(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/pick-lists/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:create", "delivery_notes:create") {
			return
		}
		var in fulfillment.PickListInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.UpdatePickList(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/pick-lists/:id/confirm", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:post", "delivery_notes:post") {
			return
		}
		data, err := ful.ConfirmPickList(c.Request.Context(), actor, c.Param("id"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/pick-lists/:id/pack", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:post", "delivery_notes:post") {
			return
		}
		var body struct {
			Packages []fulfillment.PackageInput `json:"packages"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.PackPickList(c.Request.Context(), actor, c.Param("id"), body.Packages, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/pick-lists/:id/label", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "delivery_notes:view") {
			return
		}
		htmlBytes, err := ful.PrintPickListLabelsHTML(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", htmlBytes)
	})

	// Shipments (SAL-18)
	prot.GET("/shipments", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "delivery_notes:view") {
			return
		}
		data, total, err := ful.ListShipments(c.Request.Context(), actor, fulfillment.ShipmentFilter{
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
	prot.GET("/shipments/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "delivery_notes:view") {
			return
		}
		data, err := ful.GetShipment(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/shipments", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "delivery_notes:create") {
			return
		}
		var in fulfillment.ShipmentInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.CreateShipment(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/shipments/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "delivery_notes:create") {
			return
		}
		var in fulfillment.ShipmentInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.UpdateShipment(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/shipments/:id/dispatch", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "delivery_notes:post") {
			return
		}
		data, err := ful.DispatchShipment(c.Request.Context(), actor, c.Param("id"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/shipments/:id/deliver", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "delivery_notes:post") {
			return
		}
		var in fulfillment.DeliverShipmentInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.DeliverShipment(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/shipments/:id/events", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "delivery_notes:post", "delivery_notes:create") {
			return
		}
		var in fulfillment.ShipmentEventInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.AddShipmentEvent(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Mobile Warehouse Ops (INV-13)
	prot.GET("/warehouse/mobile/lookup", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view") {
			return
		}
		data, err := ful.MobileLookup(c.Request.Context(), actor, c.Query("code"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/warehouse/mobile/action", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:post") {
			return
		}
		var in fulfillment.MobileActionInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := ful.MobileAction(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Barcode Labels (INV-14)
	prot.GET("/labels/items", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view", "items:view") {
			return
		}
		var ids []string
		for _, part := range strings.Split(c.Query("ids"), ",") {
			if t := strings.TrimSpace(part); t != "" {
				ids = append(ids, t)
			}
		}
		copies, _ := strconv.Atoi(c.DefaultQuery("copies", "1"))
		if copies <= 0 {
			copies = 1
		}
		htmlBytes, err := ful.PrintItemLabelsHTML(c.Request.Context(), actor, ids, copies)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", htmlBytes)
	})
	prot.GET("/labels/locations", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "inventory:view") {
			return
		}
		htmlBytes, err := ful.PrintLocationLabelsHTML(c.Request.Context(), actor, c.Query("warehouseId"), c.Query("rack"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", htmlBytes)
	})

	// =========================================================================
	// 22.4 Kasir / Point of Sale (POS-01..POS-07)
	// =========================================================================
	prot.GET("/pos/catalog", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:view", "items:view") {
			return
		}
		data, err := posSvc.SearchCatalog(c.Request.Context(), actor, c.Query("q"), c.Query("barcode"), c.Query("branchId"), c.Query("warehouseId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	prot.GET("/pos/sessions", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:view") {
			return
		}
		data, err := posSvc.ListSessions(c.Request.Context(), actor, pos.SessionFilter{
			BranchID: c.Query("branchId"),
			Status:   c.Query("status"),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/pos/sessions/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:view") {
			return
		}
		data, err := posSvc.GetSession(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/pos/sessions/:id/report", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:view") {
			return
		}
		report, err := posSvc.SessionReportHTML(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(report))
	})
	prot.POST("/pos/sessions", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:create", "pos:post") {
			return
		}
		var in pos.OpenSessionInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := posSvc.OpenSession(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.POST("/pos/sessions/:id/cash-movement", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:create", "pos:post") {
			return
		}
		var in pos.AddCashMovementInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := posSvc.AddCashMovement(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.POST("/pos/sessions/:id/close", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:post") {
			return
		}
		var in pos.CloseSessionInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := posSvc.CloseSession(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	prot.GET("/pos/sales", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:view") {
			return
		}
		data, err := posSvc.ListSales(c.Request.Context(), actor, pos.SaleFilter{
			SessionID: c.Query("sessionId"),
			BranchID:  c.Query("branchId"),
			Status:    c.Query("status"),
			Kind:      c.Query("kind"),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/pos/sales/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:view") {
			return
		}
		data, err := posSvc.GetSale(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/pos/bank-accounts", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:create", "pos:post") {
			return
		}
		data, err := posSvc.ListBankOptions(c.Request.Context(), actor, c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/pos/quote", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:create", "pos:post") {
			return
		}
		var in pos.CreateSaleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := posSvc.Quote(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/pos/checkout", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:post") {
			return
		}
		var in pos.CreateSaleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		in.IdempotencyKey = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		data, err := posSvc.Checkout(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.POST("/pos/sales/:id/discard", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:create") {
			return
		}
		if err := posSvc.DiscardDraft(c.Request.Context(), actor, c.Param("id"), auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"status": "voided"}})
	})
	prot.POST("/pos/sales", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:create", "pos:post") {
			return
		}
		var in pos.CreateSaleInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		if hdr := strings.TrimSpace(c.GetHeader("Idempotency-Key")); hdr != "" && strings.TrimSpace(in.IdempotencyKey) == "" {
			in.IdempotencyKey = hdr
		}
		data, err := posSvc.CreateSale(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.POST("/pos/sales/:id/post", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:post") {
			return
		}
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := posSvc.PostSale(c.Request.Context(), actor, c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/pos/sales/:id/return", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:create", "pos:post") {
			return
		}
		var in pos.CreateReturnInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := posSvc.CreateReturn(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.POST("/pos/sales/:id/void", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:approve", "pos:cancel") {
			return
		}
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := posSvc.VoidSale(c.Request.Context(), actor, c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/pos/sales/:id/receipt", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "pos:view") {
			return
		}
		htmlStr, err := posSvc.PrintReceiptHTML(c.Request.Context(), actor, c.Param("id"), c.DefaultQuery("width", "80mm"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(htmlStr))
	})

	// =========================================================================
	// 22.5 Penagihan Piutang & Email Dokumen (SAL-19, ADM-15, DOC-07)
	// =========================================================================
	prot.GET("/collections/overdue", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "invoices_payments:view", "financial_reports:view") {
			return
		}
		minDays, _ := strconv.Atoi(c.DefaultQuery("minDays", "0"))
		data, err := comm.ListOverdueInvoices(c.Request.Context(), actor, c.Query("branchId"), c.Query("customerId"), minDays)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/collections/reminders", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "invoices_payments:view") {
			return
		}
		data, err := comm.ListReminders(c.Request.Context(), actor, c.Query("branchId"), c.Query("invoiceId"), c.Query("customerId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/collections/reminders", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "invoices_payments:create") {
			return
		}
		var in collections.CreateReminderInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := comm.CreateReminder(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.GET("/collections/promises", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "invoices_payments:view") {
			return
		}
		data, err := comm.ListPromises(c.Request.Context(), actor, c.Query("branchId"), c.Query("invoiceId"), c.Query("customerId"), c.Query("status"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/collections/promises", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "invoices_payments:create") {
			return
		}
		var in collections.CreatePromiseInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := comm.CreatePromise(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/collections/promises/:id", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "invoices_payments:create") {
			return
		}
		var in collections.UpdatePromiseInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := comm.UpdatePromise(c.Request.Context(), actor, c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	prot.GET("/settings/email", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "admin_settings:view") {
			return
		}
		data, err := comm.GetEmailSettings(c.Request.Context(), actor)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/settings/email", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "admin_settings:create") {
			return
		}
		var in collections.UpdateEmailSettingsInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := comm.UpdateEmailSettings(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/email/outbox", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "admin_settings:view", "documents:view") {
			return
		}
		data, err := comm.ListOutbox(c.Request.Context(), actor, c.Query("status"), c.Query("entity"), c.Query("entityId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/email/send-document", func(c *gin.Context) {
		actor := currentActor(c)
		if !requireAnyPerm(c, actor, "documents:view", "invoices_payments:view", "sales_orders:view", "purchase_orders:view", "deliveries:view") {
			return
		}
		var in collections.SendDocumentEmailInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := comm.SendDocumentEmail(c.Request.Context(), actor, in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
}
