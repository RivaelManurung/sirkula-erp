package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/integration"
	"sirkula/api/internal/shared"
)

const (
	maxEntityBody  = 8 << 20
	webhookPollGap = 15 * time.Second
)

func (s *Server) integrationSvc() *integration.Service {
	return integration.NewService(s.pool, s.cfg.SessionSecret, s.cfg.BackupPassphrase)
}

// bearerToken returns the API token of the request, if it uses one.
func bearerToken(c *gin.Context) (string, bool) {
	scheme, token, _ := strings.Cut(strings.TrimSpace(c.GetHeader("Authorization")), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return strings.TrimSpace(token), true
}

// authenticateToken is the Bearer branch of requireAuth (ADM-17). A request with
// a Bearer header never falls back to the session cookie.
func (s *Server) authenticateToken(c *gin.Context, raw string) {
	actor, prefix, err := s.integrationSvc().Authenticate(c.Request.Context(), s.authSvc, raw)
	if err == nil {
		err = tokenRouteAllowed(actor, c.Request.Method, c.FullPath())
	}
	if err != nil {
		writeErr(c, err)
		c.Abort()
		return
	}
	// The audit log records the token prefix next to the request id.
	reqID, _ := c.Get(ctxReqIDKey)
	id, _ := reqID.(string)
	c.Set(ctxReqIDKey, "token:"+prefix+" "+id)
	c.Set(ctxActorKey, actor)
	s.withCustomFields(c, actor)
}

// tokenRouteAllowed blocks what a token may never do, whatever its scopes:
// personal and account management, and decisions that are granted by role rather
// than by permission.
func tokenRouteAllowed(actor *auth.Actor, method, route string) error {
	denied := shared.Forbidden("Token API tidak boleh dipakai untuk aksi ini.")
	read := method == http.MethodGet || method == http.MethodHead
	under := func(prefixes ...string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return route == p || strings.HasPrefix(route, p+"/") })
	}
	if under("/api/api-tokens", "/api/notifications") || (under("/api/auth") && !(read && route == "/api/auth/me")) {
		return denied
	}
	if read {
		return nil
	}
	if !slices.ContainsFunc(actor.Permissions, func(p string) bool {
		return !strings.HasSuffix(p, ":view") && !strings.HasSuffix(p, ":export")
	}) {
		return shared.Forbidden("Token API ini hanya boleh membaca.")
	}
	if under("/api/signing", "/api/signatures", "/api/users", "/api/roles", "/api/webhooks", "/api/system", "/api/user", "/api/saved-views") {
		return denied
	}
	for _, word := range []string{"approv", "reject", "decide", "escalat"} {
		if strings.Contains(route, word) {
			return denied
		}
	}
	// Posting or revising a sales order can override credit, discount and price
	// controls by role, so it needs the approval scope when the owner has such a role.
	if (route == "/api/sales-orders/:id/post" || route == "/api/sales-orders/:id/revise-lines") && !actor.HasPermission("sales_orders:approve") {
		for _, r := range actor.Roles {
			if r.Code == "pemilik" || r.Code == "manajer_penjualan" || r.Code == "admin_sistem" {
				return shared.Forbidden("Token API memerlukan izin sales_orders:approve untuk aksi ini.")
			}
		}
	}
	return nil
}

var customFieldRoutes = map[string]string{
	"/api/items":               "item",
	"/api/items/:id":           "item",
	"/api/parties":             "party",
	"/api/parties/:id":         "party",
	"/api/sales-orders":        "sales_order",
	"/api/sales-orders/:id":    "sales_order",
	"/api/purchase-orders":     "purchase_order",
	"/api/purchase-orders/:id": "purchase_order",
}

type bufferedWriter struct {
	gin.ResponseWriter
	body   bytes.Buffer
	status int
}

func (w *bufferedWriter) WriteHeader(code int)              { w.status = code }
func (w *bufferedWriter) WriteHeaderNow()                   {}
func (w *bufferedWriter) Write(b []byte) (int, error)       { return w.body.Write(b) }
func (w *bufferedWriter) WriteString(v string) (int, error) { return w.body.WriteString(v) }
func (w *bufferedWriter) Status() int                       { return w.status }

// withCustomFields runs the rest of the chain, validating and storing the
// "custom" object on entity create and update requests (ADM-16, AC-20, AC-21).
func (s *Server) withCustomFields(c *gin.Context, actor *auth.Actor) {
	entity, ok := customFieldRoutes[c.FullPath()]
	id := c.Param("id")
	create := c.Request.Method == http.MethodPost && id == ""
	if !ok || !(create || (c.Request.Method == http.MethodPut && id != "")) {
		c.Next()
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxEntityBody))
	if err != nil {
		writeErr(c, shared.BadRequest("Isi permintaan terlalu besar atau tidak terbaca."))
		c.Abort()
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	var parsed struct {
		Custom json.RawMessage `json:"custom"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		c.Next() // the handler reports the malformed body
		return
	}
	svc := s.integrationSvc()
	pending, err := svc.Prepare(c.Request.Context(), actor, entity, id, parsed.Custom)
	if err != nil {
		writeErr(c, err)
		c.Abort()
		return
	}
	if pending == nil {
		c.Next()
		return
	}
	original := c.Writer
	buffered := &bufferedWriter{ResponseWriter: original, status: http.StatusOK}
	c.Writer = buffered
	c.Next()
	c.Writer = original
	if buffered.status >= 200 && buffered.status < 300 {
		if create {
			var res struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			_ = json.Unmarshal(buffered.body.Bytes(), &res)
			id = res.Data.ID
		}
		if err := svc.Apply(c.Request.Context(), actor, pending, id, auditMeta(c)); err != nil {
			log.Printf("custom field %s gagal disimpan: %v", entity, err)
			writeErr(c, shared.Conflict("Data utama tersimpan, tetapi isian tambahan gagal disimpan. Buka data tersebut lalu simpan ulang."))
			return
		}
	}
	original.WriteHeader(buffered.status)
	_, _ = original.Write(buffered.body.Bytes())
}

func integrationJSON(c *gin.Context, status int, data any, err error) {
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(status, gin.H{"data": data})
}

func integrationBind(c *gin.Context, into any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	dec := json.NewDecoder(c.Request.Body)
	dec.UseNumber()
	if err := dec.Decode(into); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return false
	}
	return true
}

// registerF6Platform memasang rute F6 bagian platform.
func (s *Server) registerIntegrationRoutes(prot *gin.RouterGroup) {
	svc := s.integrationSvc()

	// Custom field (ADM-16)
	prot.GET("/custom-fields", func(c *gin.Context) {
		data, err := svc.ListDefinitions(c.Request.Context(), currentActor(c), c.Query("entity"), c.Query("includeInactive") == "true")
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.POST("/custom-fields", func(c *gin.Context) {
		var in integration.DefinitionInput
		if !integrationBind(c, &in) {
			return
		}
		data, err := svc.CreateDefinition(c.Request.Context(), currentActor(c), in, auditMeta(c))
		integrationJSON(c, http.StatusCreated, data, err)
	})
	prot.PUT("/custom-fields/:id", func(c *gin.Context) {
		var in integration.DefinitionInput
		if !integrationBind(c, &in) {
			return
		}
		data, err := svc.UpdateDefinition(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.GET("/custom-links/:entity", func(c *gin.Context) {
		data, err := svc.LinkOptions(c.Request.Context(), currentActor(c), c.Param("entity"), c.Query("q"))
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.GET("/custom-values/:entity", func(c *gin.Context) {
		var ids []string
		if raw := c.Query("ids"); raw != "" {
			ids = strings.Split(raw, ",")
		}
		data, err := svc.ListValues(c.Request.Context(), currentActor(c), c.Param("entity"), ids)
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.GET("/custom-values/:entity/:entityId", func(c *gin.Context) {
		data, err := svc.GetValues(c.Request.Context(), currentActor(c), c.Param("entity"), c.Param("entityId"))
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.PUT("/custom-values/:entity/:entityId", func(c *gin.Context) {
		var in struct {
			Custom map[string]any `json:"custom"`
		}
		if !integrationBind(c, &in) {
			return
		}
		data, err := svc.SetValues(c.Request.Context(), currentActor(c), c.Param("entity"), c.Param("entityId"), in.Custom, auditMeta(c))
		integrationJSON(c, http.StatusOK, data, err)
	})
	export := func(c *gin.Context) {
		data, err := svc.ExportCSV(c.Request.Context(), currentActor(c), c.Param("entity"), c.Param("entityId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="isian-tambahan.csv"`)
		c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
	}
	prot.GET("/custom-values/:entity/:entityId/export", export)
	prot.GET("/custom-export/:entity", export)

	// API token (ADM-17)
	prot.GET("/api-tokens", func(c *gin.Context) {
		data, err := svc.ListTokens(c.Request.Context(), currentActor(c))
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.POST("/api-tokens", func(c *gin.Context) {
		var in integration.TokenInput
		if !integrationBind(c, &in) {
			return
		}
		data, err := svc.CreateToken(c.Request.Context(), currentActor(c), in, auditMeta(c))
		c.Header("Cache-Control", "no-store")
		integrationJSON(c, http.StatusCreated, data, err)
	})
	prot.POST("/api-tokens/:id/revoke", func(c *gin.Context) {
		data, err := svc.RevokeToken(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
		integrationJSON(c, http.StatusOK, data, err)
	})

	// Webhook (ADM-18)
	prot.GET("/webhooks", func(c *gin.Context) {
		data, err := svc.ListWebhooks(c.Request.Context(), currentActor(c))
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.GET("/webhooks/events", func(c *gin.Context) {
		if err := auth.Authorize(currentActor(c), "admin_settings:view", ""); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": integration.Events})
	})
	prot.POST("/webhooks", func(c *gin.Context) {
		var in integration.WebhookInput
		if !integrationBind(c, &in) {
			return
		}
		data, err := svc.CreateWebhook(c.Request.Context(), currentActor(c), in, auditMeta(c))
		c.Header("Cache-Control", "no-store")
		integrationJSON(c, http.StatusCreated, data, err)
	})
	prot.PUT("/webhooks/:id", func(c *gin.Context) {
		var in integration.WebhookInput
		if !integrationBind(c, &in) {
			return
		}
		data, err := svc.UpdateWebhook(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
		integrationJSON(c, http.StatusOK, data, err)
	})
	prot.GET("/webhooks/:id/deliveries", func(c *gin.Context) {
		data, total, err := svc.ListDeliveries(c.Request.Context(), currentActor(c), c.Param("id"), parseIntQuery(c, "limit", 50), parseIntQuery(c, "offset", 0))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
	})
	prot.POST("/webhooks/dispatch-test", func(c *gin.Context) {
		var in struct {
			WebhookID string `json:"webhookId"`
		}
		if !integrationBind(c, &in) {
			return
		}
		data, err := svc.SendTest(c.Request.Context(), currentActor(c), in.WebhookID)
		integrationJSON(c, http.StatusOK, data, err)
	})

	// Tests drive Process directly so that delivery stays deterministic.
	if s.cfg.Env != "test" {
		go func() {
			tick := time.NewTicker(webhookPollGap)
			defer tick.Stop()
			for range tick.C {
				if err := svc.Process(context.Background()); err != nil {
					log.Printf("webhook: %v", err)
				}
			}
		}()
	}
}
