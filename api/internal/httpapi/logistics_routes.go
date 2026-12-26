package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/logistics"
	"sirkula/api/internal/shared"
)

// registerF6Ops memasang rute F6 bagian ops (SAL-15, SAL-20, TAX-11, TAX-12, INV-12).
func (s *Server) registerLogisticsRoutes(prot *gin.RouterGroup) {
	svc := logistics.NewService(s.pool)

	// handle memeriksa hak akses, menjalankan fn, lalu membungkus hasilnya sebagai {"data": ...}.
	handle := func(status int, perms []string, fn func(c *gin.Context, actor *auth.Actor) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			actor := currentActor(c)
			if !requireAnyPerm(c, actor, perms...) {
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
	bind := func(c *gin.Context, in any) error {
		if err := c.ShouldBindJSON(in); err != nil {
			return shared.BadRequest("Format JSON tidak valid.")
		}
		return nil
	}

	// Drop-ship (SAL-15)
	dsView := []string{"sales_orders:view", "purchase_orders:view"}
	dsCreate := []string{"sales_orders:create", "purchase_orders:create"}
	prot.GET("/drop-ships", handle(http.StatusOK, dsView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListDropShips(c.Request.Context(), a, c.Query("branchId"), c.Query("status"))
	}))
	prot.GET("/drop-ships/:id", handle(http.StatusOK, dsView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetDropShip(c.Request.Context(), a, c.Param("id"))
	}))
	save := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in logistics.DropShipInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveDropShip(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	prot.POST("/drop-ships", handle(http.StatusCreated, dsCreate, save))
	prot.PUT("/drop-ships/:id", handle(http.StatusOK, dsCreate, save))
	for action, perms := range map[string][]string{
		"dispatch": {"sales_orders:create", "purchase_orders:create", "sales_orders:post", "purchase_orders:post"},
		"deliver":  {"sales_orders:create", "purchase_orders:create", "sales_orders:post", "purchase_orders:post"},
		"cancel":   {"sales_orders:cancel", "purchase_orders:cancel"},
	} {
		prot.POST("/drop-ships/:id/"+action, handle(http.StatusOK, perms, func(c *gin.Context, a *auth.Actor) (any, error) {
			var in logistics.DropShipAction
			if err := bind(c, &in); err != nil {
				return nil, err
			}
			return svc.TransitionDropShip(c.Request.Context(), a, c.Param("id"), action, in, auditMeta(c))
		}))
	}

	// Settlement marketplace (SAL-20)
	mpView := []string{"invoices_payments:view", "sales_orders:view"}
	prot.GET("/marketplace-settlements", handle(http.StatusOK, mpView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListSettlements(c.Request.Context(), a, c.Query("branchId"))
	}))
	prot.GET("/marketplace-settlements/:id", handle(http.StatusOK, mpView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetSettlement(c.Request.Context(), a, c.Param("id"))
	}))
	prot.POST("/marketplace-settlements", handle(http.StatusCreated, []string{"invoices_payments:create"}, func(c *gin.Context, a *auth.Actor) (any, error) {
		var in logistics.SettlementInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateSettlement(c.Request.Context(), a, in, auditMeta(c))
	}))
	prot.POST("/marketplace-settlements/:id/reconcile", handle(http.StatusOK, []string{"invoices_payments:post"}, func(c *gin.Context, a *auth.Actor) (any, error) {
		var in struct {
			Version int `json:"version"`
		}
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.ReconcileSettlement(c.Request.Context(), a, c.Param("id"), in.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	}))

	// PPh final UMKM (TAX-11) dan PPh 22 marketplace (TAX-12)
	taxView := []string{"tax:view", "accounting:view"}
	prot.GET("/tax/umkm-summary", handle(http.StatusOK, taxView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.UmkmSummary(c.Request.Context(), a, c.Query("year"), c.Query("branchId"))
	}))
	prot.GET("/tax/pph22-marketplace", handle(http.StatusOK, taxView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.Pph22Report(c.Request.Context(), a, c.Query("period"), c.Query("branchId"))
	}))

	// Bin/rak (INV-12)
	binView := []string{"inventory:view"}
	binWrite := []string{"inventory:create"}
	prot.GET("/warehouse-bins", handle(http.StatusOK, binView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListBins(c.Request.Context(), a, c.Query("warehouseId"))
	}))
	prot.GET("/warehouse-bins/suggest-pick", handle(http.StatusOK, binView, func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.SuggestPick(c.Request.Context(), a, c.Query("warehouseId"), c.Query("itemId"), c.Query("qty"))
	}))
	saveBin := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in logistics.BinInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveBin(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	prot.POST("/warehouse-bins", handle(http.StatusCreated, binWrite, saveBin))
	prot.PUT("/warehouse-bins/:id", handle(http.StatusOK, binWrite, saveBin))
	for _, direction := range []string{"putaway", "pick"} {
		prot.POST("/warehouse-bins/"+direction, handle(http.StatusOK, binWrite, func(c *gin.Context, a *auth.Actor) (any, error) {
			var in logistics.BinMoveInput
			if err := bind(c, &in); err != nil {
				return nil, err
			}
			return svc.MoveBin(c.Request.Context(), a, direction, in, c.GetHeader("Idempotency-Key"), auditMeta(c))
		}))
	}
}
