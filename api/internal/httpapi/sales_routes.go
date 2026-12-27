package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/inventory"
	"sirkula/api/internal/sales"
	"sirkula/api/internal/shared"
)

func salesPrintHTML(c *gin.Context, fn func() (string, error)) {
	htmlOut, err := fn()
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(htmlOut))
}

func (s *Server) registerSalesRoutes(prot *gin.RouterGroup) {
	sl := s.sales
	inv := s.inv

	// --- 20.1 Sales settings, customer settings & price lists ---
	prot.GET("/sales-settings", func(c *gin.Context) {
		data, err := sl.GetSalesSetting(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/sales-settings", func(c *gin.Context) {
		var in sales.SalesSettingInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateSalesSetting(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/parties/:id/customer-setting", func(c *gin.Context) {
		data, err := sl.GetCustomerSetting(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/parties/:id/customer-setting", func(c *gin.Context) {
		var in sales.CustomerSettingInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateCustomerSetting(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/price-lists", func(c *gin.Context) {
		var active *bool
		if a := c.Query("active"); a == "true" || a == "false" {
			v := a == "true"
			active = &v
		}
		data, total, err := sl.ListPriceLists(c.Request.Context(), currentActor(c), sales.PriceListFilter{
			PartyID:      c.Query("partyId"),
			PartyGroupID: c.Query("partyGroupId"),
			Active:       active,
			Search:       c.Query("q"),
			Limit:        purchasingQuery(c, "limit", 50),
			Offset:       purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/price-lists/resolve", func(c *gin.Context) {
		data, err := sl.ResolvePrice(
			c.Request.Context(), currentActor(c),
			c.Query("customerId"), c.Query("itemId"), c.Query("uomId"),
			c.Query("qty"), c.Query("date"),
		)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/price-lists/:id", func(c *gin.Context) {
		data, err := sl.GetPriceList(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/price-lists", func(c *gin.Context) {
		var in sales.PriceListInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreatePriceList(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/price-lists/:id", func(c *gin.Context) {
		var in sales.PriceListInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdatePriceList(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/price-lists/:id/items", func(c *gin.Context) {
		var body struct {
			Items []sales.PriceListItemInput `json:"items"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.ReplacePriceListItems(c.Request.Context(), currentActor(c), c.Param("id"), body.Items, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	prot.GET("/salespeople", func(c *gin.Context) {
		data, err := sl.ListSalespeople(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 20.2 Quotations (SAL-01) ---
	prot.GET("/quotations", func(c *gin.Context) {
		data, total, err := sl.ListQuotations(c.Request.Context(), currentActor(c), sales.QuotationFilter{
			BranchID:   c.Query("branchId"),
			CustomerID: c.Query("customerId"),
			Status:     c.Query("status"),
			Outcome:    c.Query("outcome"),
			Search:     c.Query("q"),
			Limit:      purchasingQuery(c, "limit", 50),
			Offset:     purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/quotations/:id", func(c *gin.Context) {
		data, err := sl.GetQuotation(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/quotations", func(c *gin.Context) {
		var in sales.QuotationInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateQuotation(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/quotations/:id", func(c *gin.Context) {
		var in sales.QuotationInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateQuotation(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/quotations/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitQuotation(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/quotations/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.PostQuotation(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, strings.TrimSpace(c.GetHeader("Idempotency-Key")), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/quotations/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelQuotation(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/quotations/:id/status", func(c *gin.Context) {
		var in sales.QuotationOutcomeInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateQuotationOutcome(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/quotations/:id/to-order", func(c *gin.Context) {
		data, err := sl.ConvertQuotationToOrder(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.GET("/quotations/:id/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintQuotation(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})

	// --- 20.2 Sales Orders (SAL-02, 04, 05, 10, 11, 12, 22, 26..29) ---
	prot.GET("/customers/:id/credit-exposure", func(c *gin.Context) {
		data, err := sl.GetCreditExposure(c.Request.Context(), currentActor(c), c.Param("id"), c.Query("excludeOrderId"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/sales-orders", func(c *gin.Context) {
		qp, ok := parseListQuery(c)
		if !ok {
			return
		}
		data, total, err := sl.ListSalesOrders(c.Request.Context(), currentActor(c), sales.SalesOrderFilter{
			BranchID:   c.Query("branchId"),
			CustomerID: c.Query("customerId"),
			Status:     c.Query("status"),
			Search:     c.Query("q"),
			Limit:      purchasingQuery(c, "limit", 50),
			Offset:     purchasingQuery(c, "offset", 0),
			Filters:    qp.Filters,
			SortBy:     qp.SortBy,
			SortDir:    qp.SortDir,
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/sales-orders/:id", func(c *gin.Context) {
		data, err := sl.GetSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders", func(c *gin.Context) {
		var in sales.SalesOrderInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateSalesOrder(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/sales-orders/:id", func(c *gin.Context) {
		var in sales.SalesOrderInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/post", func(c *gin.Context) {
		var in sales.SalesOrderPostInput
		_ = c.ShouldBindJSON(&in)
		data, err := sl.PostSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), in, strings.TrimSpace(c.GetHeader("Idempotency-Key")), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/hold", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Hold    bool   `json:"hold"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.HoldSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Hold, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/short-close", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.ShortCloseSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/reopen", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.ReopenSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/revise-lines", func(c *gin.Context) {
		var in sales.ReviseSalesOrderLinesInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.ReviseSalesOrderLines(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/release-reservations", func(c *gin.Context) {
		var in sales.ReleaseReservationInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.ReleaseSalesOrderReservations(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-orders/:id/copy", func(c *gin.Context) {
		data, err := sl.CopySalesOrder(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.GET("/sales-orders/:id/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintSalesOrder(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})
	prot.GET("/sales-orders/:id/proforma", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintSalesOrderProforma(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})

	// --- 20.3 Delivery Notes & Reservations (SAL-06, INV-26) ---
	prot.GET("/stock-reservations", func(c *gin.Context) {
		data, total, err := sl.ListStockReservations(c.Request.Context(), currentActor(c), sales.StockReservationFilter{
			SalesOrderID: c.Query("salesOrderId"),
			ItemID:       c.Query("itemId"),
			WarehouseID:  c.Query("warehouseId"),
			Status:       c.Query("status"),
			Limit:        purchasingQuery(c, "limit", 50),
			Offset:       purchasingQuery(c, "offset", 0),
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/delivery-notes/suggest-batches", func(c *gin.Context) {
		data, err := sl.SuggestBatches(
			c.Request.Context(), currentActor(c),
			c.Query("itemId"), c.Query("warehouseId"), c.Query("qty"),
			c.Query("postingDate"), c.Query("customerId"),
		)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/delivery-notes", func(c *gin.Context) {
		qp, ok := parseListQuery(c)
		if !ok {
			return
		}
		data, total, err := sl.ListDeliveryNotes(c.Request.Context(), currentActor(c), sales.DeliveryNoteFilter{
			BranchID:     c.Query("branchId"),
			CustomerID:   c.Query("customerId"),
			SalesOrderID: c.Query("salesOrderId"),
			Status:       c.Query("status"),
			Search:       c.Query("q"),
			Limit:        purchasingQuery(c, "limit", 50),
			Offset:       purchasingQuery(c, "offset", 0),
			Filters:      qp.Filters,
			SortBy:       qp.SortBy,
			SortDir:      qp.SortDir,
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/delivery-notes/:id", func(c *gin.Context) {
		data, err := sl.GetDeliveryNote(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/delivery-notes", func(c *gin.Context) {
		var in sales.DeliveryNoteInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateDeliveryNote(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/delivery-notes/:id", func(c *gin.Context) {
		var in sales.DeliveryNoteInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateDeliveryNote(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/delivery-notes/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitDeliveryNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/delivery-notes/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.PostDeliveryNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, strings.TrimSpace(c.GetHeader("Idempotency-Key")), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/delivery-notes/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelDeliveryNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/delivery-notes/:id/mark-received", func(c *gin.Context) {
		var in sales.MarkReceivedInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.MarkDeliveryNoteReceived(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/delivery-notes/:id/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintDeliveryNote(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})

	// --- 20.4 Sales Invoices (SAL-07, SAL-24) ---
	prot.GET("/sales-invoices", func(c *gin.Context) {
		qp, ok := parseListQuery(c)
		if !ok {
			return
		}
		data, total, err := sl.ListSalesInvoices(c.Request.Context(), currentActor(c), sales.SalesInvoiceFilter{
			BranchID:   c.Query("branchId"),
			CustomerID: c.Query("customerId"),
			Status:     c.Query("status"),
			Query:      c.Query("q"),
			Limit:      purchasingQuery(c, "limit", 50),
			Offset:     purchasingQuery(c, "offset", 0),
			Filters:    qp.Filters,
			SortBy:     qp.SortBy,
			SortDir:    qp.SortDir,
		})
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/sales-invoices/:id", func(c *gin.Context) {
		data, err := sl.GetSalesInvoice(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-invoices", func(c *gin.Context) {
		var in sales.SalesInvoiceInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateSalesInvoice(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/sales-invoices/:id", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
			sales.SalesInvoiceInput
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateSalesInvoice(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.SalesInvoiceInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-invoices/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitSalesInvoice(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-invoices/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.PostSalesInvoice(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, strings.TrimSpace(c.GetHeader("Idempotency-Key")), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-invoices/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelSalesInvoice(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, strings.TrimSpace(c.GetHeader("Idempotency-Key")), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-invoices/:id/hold", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Hold    bool   `json:"hold"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.HoldSalesInvoice(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Hold, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/sales-invoices/:id/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintSalesInvoice(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})

	// --- 20.4 Customer Receipts & Withholding Slips (SAL-08, FIN-06, TAX-04) ---
	prot.GET("/customer-receipts", func(c *gin.Context) {
		data, total, err := sl.ListCustomerReceipts(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("customerId"), c.Query("status"), c.Query("kind"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/customer-receipts/:id", func(c *gin.Context) {
		data, err := sl.GetCustomerReceipt(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/customer-receipts", func(c *gin.Context) {
		var in sales.CustomerReceiptInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateCustomerReceipt(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/customer-receipts/:id", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
			sales.CustomerReceiptInput
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateCustomerReceipt(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.CustomerReceiptInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/customer-receipts/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitCustomerReceipt(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/customer-receipts/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.PostCustomerReceipt(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, strings.TrimSpace(c.GetHeader("Idempotency-Key")), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/customer-receipts/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelCustomerReceipt(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/customer-receipts/:id/allocate", func(c *gin.Context) {
		var body struct {
			Version     int                            `json:"version"`
			Allocations []sales.ReceiptAllocationInput `json:"allocations"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.AllocateCustomerReceipt(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Allocations, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/customer-receipt-allocations/:id/release", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.ReleaseCustomerReceiptAllocation(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/customer-receipts/:id/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintCustomerReceipt(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})
	prot.GET("/tax-withholding-slips", func(c *gin.Context) {
		data, total, err := sl.ListTaxWithholdingSlips(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("partyId"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.POST("/tax-withholding-slips", func(c *gin.Context) {
		var in sales.TaxWithholdingSlipInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateTaxWithholdingSlip(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})

	// --- 20.5 Sales Returns, Credit/Debit Notes & AR/AP Offsets (SAL-09, SAL-25, FIN-24) ---
	prot.GET("/sales-returns", func(c *gin.Context) {
		data, total, err := sl.ListSalesReturns(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("customerId"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/sales-returns/:id", func(c *gin.Context) {
		data, err := sl.GetSalesReturn(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-returns", func(c *gin.Context) {
		var in sales.SalesReturnInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateSalesReturn(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/sales-returns/:id", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
			sales.SalesReturnInput
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateSalesReturn(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.SalesReturnInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-returns/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitSalesReturn(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-returns/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.PostSalesReturn(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-returns/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelSalesReturn(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/sales-returns/:id/create-credit-note", func(c *gin.Context) {
		data, err := sl.CreateCreditNoteFromSalesReturn(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.GET("/sales-returns/:id/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintSalesReturn(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})

	prot.GET("/credit-notes", func(c *gin.Context) {
		data, total, err := sl.ListCreditNotes(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("customerId"), c.Query("direction"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/credit-notes/:id", func(c *gin.Context) {
		data, err := sl.GetCreditNote(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/credit-notes", func(c *gin.Context) {
		var in sales.CreditNoteInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateCreditNote(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/credit-notes/:id", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
			sales.CreditNoteInput
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateCreditNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.CreditNoteInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/credit-notes/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitCreditNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/credit-notes/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.PostCreditNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/credit-notes/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelCreditNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/credit-notes/:id/allocate", func(c *gin.Context) {
		var body struct {
			Version     int                            `json:"version"`
			Allocations []sales.ReceiptAllocationInput `json:"allocations"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.AllocateCreditNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Allocations, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/credit-notes/:id/refund", func(c *gin.Context) {
		var body struct {
			Version       int    `json:"version"`
			BankAccountID string `json:"bankAccountId"`
			PostingDate   string `json:"postingDate"`
			Amount        string `json:"amount"`
			Reason        string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.RefundCreditNote(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.BankAccountID, body.PostingDate, body.Amount, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/credit-notes/:id/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintCreditNote(c.Request.Context(), currentActor(c), c.Param("id"))
		})
	})

	prot.GET("/ar-ap-offsets", func(c *gin.Context) {
		data, total, err := sl.ListArApOffsets(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("partyId"), c.Query("kind"), c.Query("status"), purchasingQuery(c, "limit", 50), purchasingQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.GET("/ar-ap-offsets/:id", func(c *gin.Context) {
		data, err := sl.GetArApOffset(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/ar-ap-offsets", func(c *gin.Context) {
		var in sales.ArApOffsetInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CreateArApOffset(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/ar-ap-offsets/:id", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
			sales.ArApOffsetInput
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.UpdateArApOffset(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.ArApOffsetInput, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/ar-ap-offsets/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.SubmitArApOffset(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/ar-ap-offsets/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := sl.PostArApOffset(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/ar-ap-offsets/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := sl.CancelArApOffset(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 20.6 Traceability, Recall Hold & Stock Disposals (INV-24, INV-25) ---
	prot.GET("/inventory/trace/batch/:batchId", func(c *gin.Context) {
		data, err := inv.TraceBatch(c.Request.Context(), currentActor(c), c.Param("batchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/inventory/trace/serial/:serialId", func(c *gin.Context) {
		data, err := inv.TraceSerial(c.Request.Context(), currentActor(c), c.Param("serialId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/inventory/batches/:id/recall-hold", func(c *gin.Context) {
		var body struct {
			Reason string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := inv.RecallHoldBatch(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/stock-disposals", func(c *gin.Context) {
		data, total, err := inv.ListStockDisposals(c.Request.Context(), currentActor(c), inventory.DocFilter{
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
	prot.GET("/stock-disposals/:id", func(c *gin.Context) {
		data, err := inv.GetStockDisposal(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/stock-disposals", func(c *gin.Context) {
		var in inventory.StockDisposalInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := inv.CreateStockDisposal(c.Request.Context(), currentActor(c), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/stock-disposals/:id", func(c *gin.Context) {
		var in inventory.StockDisposalInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := inv.UpdateStockDisposal(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/stock-disposals/:id/submit", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := inv.SubmitStockDisposal(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/stock-disposals/:id/post", func(c *gin.Context) {
		var body struct {
			Version int `json:"version"`
		}
		_ = c.ShouldBindJSON(&body)
		data, err := inv.PostStockDisposal(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, strings.TrimSpace(c.GetHeader("Idempotency-Key")), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/stock-disposals/:id/cancel", func(c *gin.Context) {
		var body struct {
			Version int    `json:"version"`
			Reason  string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := inv.CancelStockDisposal(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// --- 20.7 Reports & Dashboard (FIN-08, RPT-10, RPT-02, RPT-11, RPT-01) ---
	prot.GET("/reports/ar-aging", func(c *gin.Context) {
		data, err := sl.GetARAging(c.Request.Context(), currentActor(c), c.Query("asOf"), c.Query("branchId"), c.Query("customerId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/customer-statement", func(c *gin.Context) {
		data, err := sl.GetCustomerStatement(c.Request.Context(), currentActor(c), c.Query("customerId"), c.Query("from"), c.Query("to"), c.Query("branchId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/customer-statement/print", func(c *gin.Context) {
		salesPrintHTML(c, func() (string, error) {
			return sl.PrintCustomerStatement(c.Request.Context(), currentActor(c), c.Query("customerId"), c.Query("from"), c.Query("to"), c.Query("branchId"))
		})
	})
	prot.GET("/reports/sales", func(c *gin.Context) {
		data, err := sl.GetSalesReport(c.Request.Context(), currentActor(c), c.Query("from"), c.Query("to"), c.Query("branchId"), c.Query("groupBy"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/reports/delivered-not-invoiced", func(c *gin.Context) {
		data, err := sl.GetDeliveredNotInvoiced(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("customerId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/dashboard/queues", func(c *gin.Context) {
		data, err := sl.GetDashboardQueues(c.Request.Context(), currentActor(c), c.Query("branchId"), c.Query("from"), c.Query("to"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
}
