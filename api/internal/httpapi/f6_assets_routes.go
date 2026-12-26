package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/f6assets"
	"sirkula/api/internal/shared"
)

// registerF6Assets memasang rute F6 bagian assets (AST-01..AST-06).
func (s *Server) registerF6Assets(prot *gin.RouterGroup) {
	svc := f6assets.NewService(s.pool)
	send := func(c *gin.Context, status int, data any, err error) {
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

	prot.GET("/asset-categories", func(c *gin.Context) {
		data, err := svc.ListCategories(c.Request.Context(), currentActor(c))
		send(c, http.StatusOK, data, err)
	})
	prot.GET("/asset-categories/:id", func(c *gin.Context) {
		data, err := svc.GetCategory(c.Request.Context(), currentActor(c), c.Param("id"))
		send(c, http.StatusOK, data, err)
	})
	saveCategory := func(status int) gin.HandlerFunc {
		return func(c *gin.Context) {
			var in f6assets.CategoryInput
			if !bind(c, &in) {
				return
			}
			data, err := svc.SaveCategory(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
			send(c, status, data, err)
		}
	}
	prot.POST("/asset-categories", saveCategory(http.StatusCreated))
	prot.PUT("/asset-categories/:id", saveCategory(http.StatusOK))

	prot.GET("/fixed-assets", func(c *gin.Context) {
		data, err := svc.ListAssets(c.Request.Context(), currentActor(c), f6assets.AssetFilter{
			BranchID: c.Query("branchId"), Status: c.Query("status"), CategoryID: c.Query("categoryId"), Query: c.Query("q"),
		})
		send(c, http.StatusOK, data, err)
	})
	prot.GET("/fixed-assets/fiscal-groups", func(c *gin.Context) {
		data, verified, err := svc.FiscalGroups(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "verified": verified})
	})
	prot.GET("/fixed-assets/:id", func(c *gin.Context) {
		data, err := svc.GetAsset(c.Request.Context(), currentActor(c), c.Param("id"))
		send(c, http.StatusOK, data, err)
	})
	saveAsset := func(status int) gin.HandlerFunc {
		return func(c *gin.Context) {
			var in f6assets.AssetInput
			if !bind(c, &in) {
				return
			}
			data, err := svc.SaveAsset(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
			send(c, status, data, err)
		}
	}
	prot.POST("/fixed-assets", saveAsset(http.StatusCreated))
	prot.PUT("/fixed-assets/:id", saveAsset(http.StatusOK))

	prot.GET("/fixed-assets/:id/depreciation", func(c *gin.Context) {
		data, err := svc.History(c.Request.Context(), currentActor(c), c.Param("id"))
		send(c, http.StatusOK, data, err)
	})
	prot.POST("/fixed-assets/depreciation/run", func(c *gin.Context) {
		var in f6assets.RunInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.RunDepreciation(c.Request.Context(), currentActor(c), in, auditMeta(c))
		send(c, http.StatusOK, data, err)
	})
	prot.POST("/fixed-assets/:id/capitalize", func(c *gin.Context) {
		var in f6assets.CapitalizeInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.Capitalize(c.Request.Context(), currentActor(c), c.Param("id"), in, c.GetHeader("Idempotency-Key"), auditMeta(c))
		send(c, http.StatusOK, data, err)
	})
	prot.POST("/fixed-assets/:id/transfer", func(c *gin.Context) {
		var in f6assets.TransferInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.Transfer(c.Request.Context(), currentActor(c), c.Param("id"), in, c.GetHeader("Idempotency-Key"), auditMeta(c))
		send(c, http.StatusOK, data, err)
	})
	prot.POST("/fixed-assets/:id/dispose", func(c *gin.Context) {
		var in f6assets.DisposeInput
		if !bind(c, &in) {
			return
		}
		data, err := svc.Dispose(c.Request.Context(), currentActor(c), c.Param("id"), in, c.GetHeader("Idempotency-Key"), auditMeta(c))
		send(c, http.StatusOK, data, err)
	})
}
