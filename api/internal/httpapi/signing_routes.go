package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/shared"
	"sirkula/api/internal/signing"
)

// canViewSigned memakai pembacaan dokumen yang sudah ada, sehingga hak lihat,
// cabang, dan batasan "milik sendiri" berlaku sama.
func (s *Server) canViewSigned(c *gin.Context, docType, id string) error {
	ctx, actor := c.Request.Context(), currentActor(c)
	var err error
	switch docType {
	case "quotation":
		_, err = s.sales.GetQuotation(ctx, actor, id)
	case "sales_order":
		_, err = s.sales.GetSalesOrder(ctx, actor, id)
	case "sales_invoice":
		_, err = s.sales.GetSalesInvoice(ctx, actor, id)
	case "purchase_order":
		_, err = s.purchasing.GetPurchaseOrder(ctx, actor, id)
	default:
		err = shared.BadRequest("Jenis dokumen ini tidak bisa ditandatangani.")
	}
	return err
}

func (s *Server) registerPublicSigningRoutes(api *gin.RouterGroup) {
	api.GET("/verify/:token", func(c *gin.Context) {
		page, found := signing.Current().VerifyPage(c.Request.Context(), c.Param("token"))
		status := http.StatusOK
		if !found {
			status = http.StatusNotFound
		}
		c.Header("Cache-Control", "no-store")
		c.Header("X-Robots-Tag", "noindex")
		c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		c.Data(status, "text/html; charset=utf-8", []byte(page))
	})
}

func (s *Server) registerSigningRoutes(prot *gin.RouterGroup) {
	type credentials struct {
		Password string `json:"password"`
		Code     string `json:"code"`
		Reason   string `json:"reason"`
		Hash     string `json:"documentHash"`
	}
	done := func(c *gin.Context, data any, err error) {
		c.Header("Cache-Control", "no-store")
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	}
	prot.GET("/signing/status", func(c *gin.Context) {
		out, err := signing.Current().Status(c.Request.Context(), currentActor(c))
		done(c, out, err)
	})
	prot.POST("/signing/enroll", func(c *gin.Context) {
		var body credentials
		_ = c.ShouldBindJSON(&body)
		out, err := signing.Current().Enroll(c.Request.Context(), currentActor(c), body.Password, auditMeta(c))
		done(c, out, err)
	})
	prot.POST("/signing/confirm", func(c *gin.Context) {
		var body credentials
		_ = c.ShouldBindJSON(&body)
		done(c, gin.H{"ok": true}, signing.Current().Confirm(c.Request.Context(), currentActor(c), body.Code, auditMeta(c)))
	})
	prot.POST("/users/:id/signing/reset", func(c *gin.Context) {
		var body credentials
		_ = c.ShouldBindJSON(&body)
		done(c, gin.H{"ok": true}, signing.Current().Reset(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c)))
	})
	prot.GET("/signatures/:docType/:id", func(c *gin.Context) {
		if err := s.canViewSigned(c, c.Param("docType"), c.Param("id")); err != nil {
			writeErr(c, err)
			return
		}
		out, err := signing.Current().List(c.Request.Context(), s.pool, c.Param("docType"), c.Param("id"))
		for i := range out {
			out[i].Mine = out[i].SignedBy(currentActor(c).ID)
		}
		if err != nil {
			writeErr(c, err)
			return
		}
		hash, err := signing.Current().Fingerprint(c.Request.Context(), s.pool, c.Param("docType"), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"data": out, "documentHash": hash})
	})
	prot.POST("/signatures/:docType/:id", func(c *gin.Context) {
		var body credentials
		_ = c.ShouldBindJSON(&body)
		if err := s.canViewSigned(c, c.Param("docType"), c.Param("id")); err != nil {
			writeErr(c, err)
			return
		}
		done(c, gin.H{"ok": true}, signing.Current().Sign(c.Request.Context(), currentActor(c), c.Param("docType"), c.Param("id"), body.Password, body.Code, body.Hash, auditMeta(c)))
	})
}
