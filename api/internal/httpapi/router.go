package httpapi

import (
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/cashbank"
	"sirkula/api/internal/catalog"
	"sirkula/api/internal/collaboration"
	"sirkula/api/internal/collections"
	"sirkula/api/internal/config"
	"sirkula/api/internal/fulfillment"
	"sirkula/api/internal/imports"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/jobs"
	"sirkula/api/internal/master"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/pos"
	"sirkula/api/internal/procurement"
	"sirkula/api/internal/purchasing"
	"sirkula/api/internal/sales"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/signing"
	"sirkula/api/internal/system"
	"sirkula/api/internal/tax"
)

const ctxActorKey = "sirkula_actor"
const ctxReqIDKey = "sirkula_request_id"

type Server struct {
	cfg           *config.Config
	pool          *pgxpool.Pool
	authSvc       *auth.Service
	sysSvc        *system.Service
	jobSvc        *jobs.Service
	master        *master.Service
	acct          *accounting.Service
	inv           *inventory.Service
	platform      *platform.Service
	imp           *imports.Service
	purchasing    *purchasing.Service
	sales         *sales.Service
	cashbank      *cashbank.Service
	tax           *tax.Service
	collaboration *collaboration.Service
	procurement   *procurement.Service
	catalog       *catalog.Service
	fulfillment   *fulfillment.Service
	pos           *pos.Service
	collections   *collections.Service
}

func NewRouter(cfg *config.Config, pool *pgxpool.Pool, authSvc *auth.Service, sysSvc *system.Service, jobSvc *jobs.Service) *gin.Engine {
	if cfg.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}
	acctSvc := accounting.NewService(pool)
	s := &Server{
		cfg:           cfg,
		pool:          pool,
		authSvc:       authSvc,
		sysSvc:        sysSvc,
		jobSvc:        jobSvc,
		master:        master.NewService(pool),
		acct:          acctSvc,
		inv:           inventory.NewService(pool, &acctJournalPoster{acct: acctSvc}),
		platform:      platform.NewService(pool, cfg.UploadDir),
		imp:           imports.NewService(pool),
		purchasing:    purchasing.NewService(pool),
		sales:         sales.NewService(pool),
		cashbank:      cashbank.NewService(pool),
		tax:           tax.NewService(pool),
		collaboration: collaboration.NewService(pool),
		procurement:   procurement.NewService(pool),
		catalog:       catalog.NewService(pool),
		fulfillment:   fulfillment.NewService(pool),
		pos:           pos.NewService(pool),
		collections:   collections.NewService(pool),
	}

	baseURL := cfg.PublicBaseURL
	if baseURL == "" && len(cfg.TrustedOrigins) > 0 {
		baseURL = cfg.TrustedOrigins[0]
	}
	signing.Configure(pool, cfg.SigningKey, baseURL)

	r := gin.New()
	if len(cfg.TrustedProxies) > 0 {
		if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
			log.Printf("peringatan: TRUSTED_PROXIES tidak valid (%v), fallback ke tanpa trusted proxy", err)
			_ = r.SetTrustedProxies(nil)
		}
	} else {
		_ = r.SetTrustedProxies(nil)
	}
	r.Use(gin.Recovery())
	r.Use(s.requestIDMiddleware())
	r.Use(s.securityHeadersMiddleware())

	api := r.Group("/api")
	api.Use(s.originGuard())

	// Public endpoints
	api.GET("/health", s.handleHealth)
	api.POST("/auth/login", s.handleLogin)
	api.POST("/auth/sign-in/email", s.handleLogin) // Alias guarded with the exact same handler!
	api.POST("/auth/logout", s.handleLogout)

	s.registerPublicSigningRoutes(api)

	// Protected endpoints: ALL require valid session cookie
	prot := api.Group("")
	prot.Use(s.requireAuth())

	// Auth
	prot.GET("/auth/me", s.handleMe)
	s.registerSigningRoutes(prot)

	// Company (ADM-05)
	prot.GET("/company", s.handleGetCompany)
	prot.PUT("/company", s.handleUpdateCompany)

	// Branches (MD-01, AC-11)
	prot.GET("/branches", s.handleListBranches)
	prot.GET("/branches/:id", s.handleGetBranch)
	prot.POST("/branches", s.handleCreateBranch)
	prot.PUT("/branches/:id", s.handleUpdateBranch)
	prot.GET("/branches/:id/export", s.handleExportBranchCSV)
	prot.GET("/branches/:id/pdf", s.handlePrintBranchHTML)

	// Roles & Users (ADM-02, ADM-03)
	prot.GET("/roles", s.handleListRoles)
	prot.POST("/roles", s.handleCreateRole)
	prot.PUT("/roles/:id", s.handleUpdateRole)
	prot.GET("/roles/resources", s.handleListRoleResources)
	prot.GET("/users", s.handleListUsers)
	prot.POST("/users", s.handleCreateUser)
	prot.PUT("/users/:id/access", s.handleUpdateUserAccess)
	prot.POST("/users/:id/revoke-sessions", s.handleRevokeUserSessions)
	prot.POST("/users/:id/unlock", s.handleUnlockUser)

	// Numbering (ADM-06)
	prot.GET("/numbering", s.handleListNumbering)
	prot.PUT("/numbering", s.handleUpsertNumbering)

	// Accounting periods (ADM-08)
	prot.GET("/periods", s.handleListPeriods)
	prot.POST("/periods", s.handleCreatePeriod)
	prot.POST("/periods/:id/lock", s.handleLockPeriod)
	prot.POST("/periods/:id/reopen", s.handleReopenPeriod)

	// Documents lifecycle (ADM-07)
	prot.GET("/documents", s.handleListDocuments)
	prot.GET("/documents/:id", s.handleGetDocument)
	prot.POST("/documents", s.handleCreateDocument)
	prot.PUT("/documents/:id", s.handleUpdateDocument)
	prot.POST("/documents/:id/submit", s.handleSubmitDocument)
	prot.POST("/documents/:id/approve", s.handleApproveDocument)
	prot.POST("/documents/:id/reject", s.handleRejectDocument)
	prot.POST("/documents/:id/post", s.handlePostDocument)
	prot.POST("/documents/:id/cancel", s.handleCancelDocument)
	prot.POST("/documents/:id/amend", s.handleAmendDocument)

	// Audit log (ADM-04)
	prot.GET("/audit", s.handleListAudit)
	prot.GET("/audit/export", s.handleExportAudit)

	// System (ADM-09, ADM-10, Lampiran A)
	prot.GET("/system/config", s.handleListSystemConfig)
	prot.GET("/system/invariants", s.handleRunInvariants)
	prot.GET("/system/backups", s.handleListBackups)
	prot.POST("/system/backups", s.handleCreateBackup)
	prot.GET("/system/jobs", s.handleListJobs)
	prot.POST("/system/jobs/invariant-check", s.handleEnqueueInvariantJob)
	prot.POST("/system/jobs/:id/retry", s.handleRetryJob)

	// Phase F1 routes
	s.registerCoreRoutes(prot)

	// Phase F2 routes
	s.registerPurchasingRoutes(prot)
	s.registerSalesRoutes(prot)
	s.registerFinanceRoutes(prot)
	s.registerCommerceRoutes(prot)
	s.registerAssetsRoutes(prot)
	s.registerTreasuryRoutes(prot)
	s.registerLogisticsRoutes(prot)
	s.registerIntegrationRoutes(prot)
	s.registerWorkflowRoutes(prot)
	s.registerRound3Routes(prot)
	s.registerRound7Routes(prot)
	s.registerCRMRoutes(prot)
	s.registerHRRoutes(prot)
	s.registerPayrollRoutes(prot)
	s.registerManufacturingRoutes(prot)
	s.registerRBACRoutes(prot)

	return r
}

func (s *Server) requestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqID := strings.TrimSpace(c.GetHeader("X-Request-Id"))
		if reqID == "" {
			reqID = shared.NewID("req")
		}
		c.Set(ctxReqIDKey, reqID)
		c.Header("X-Request-Id", reqID)
		c.Next()
	}
}

func (s *Server) securityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "same-origin")
		c.Next()
	}
}

// originGuard blocks cross-site state-changing requests that would ride on the
// session cookie. Bearer requests carry no ambient credential and are exempt;
// requests without Origin and Referer do not come from a browser form or fetch.
func (s *Server) originGuard() gin.HandlerFunc {
	trusted := map[string]bool{}
	for _, o := range s.cfg.TrustedOrigins {
		if origin := originOf(o); origin != "" {
			trusted[origin] = true
		}
	}
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return
		}
		if _, ok := bearerToken(c); ok {
			return
		}
		source := c.GetHeader("Origin")
		if source == "" {
			source = c.GetHeader("Referer")
		}
		if source == "" {
			return
		}
		origin := originOf(source)
		if origin != "" {
			u, _ := url.Parse(origin)
			if trusted[origin] || strings.EqualFold(u.Host, c.Request.Host) {
				return
			}
		}
		writeErr(c, shared.Forbidden("Asal permintaan tidak dipercaya."))
		c.Abort()
	}
}

// originOf reduces a URL to scheme://host, or "" when it has neither.
func originOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

func (s *Server) requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if raw, ok := bearerToken(c); ok {
			s.authenticateToken(c, raw)
			return
		}
		token, err := c.Cookie(auth.SessionCookieName)
		if err != nil || strings.TrimSpace(token) == "" {
			writeErr(c, shared.Unauthenticated("Silakan login terlebih dahulu."))
			c.Abort()
			return
		}
		actor, err := s.authSvc.LoadActorBySessionToken(c.Request.Context(), token)
		if err != nil {
			writeErr(c, err)
			c.Abort()
			return
		}
		if actor == nil {
			writeErr(c, shared.Unauthenticated("Sesi tidak valid atau sudah berakhir."))
			c.Abort()
			return
		}
		c.Set(ctxActorKey, actor)
		s.withCustomFields(c, actor)
	}
}

func currentActor(c *gin.Context) *auth.Actor {
	v, ok := c.Get(ctxActorKey)
	if !ok {
		return nil
	}
	a, _ := v.(*auth.Actor)
	return a
}

func auditMeta(c *gin.Context) system.AuditMeta {
	reqID, _ := c.Get(ctxReqIDKey)
	idStr, _ := reqID.(string)
	return system.AuditMeta{
		RequestID: idStr,
		IP:        c.ClientIP(),
	}
}

func writeErr(c *gin.Context, err error) {
	if appErr := shared.AsAppError(err); appErr != nil {
		c.JSON(appErr.HTTPStatus, gin.H{
			"error": gin.H{
				"code":    appErr.Code,
				"message": shared.PublicMessage(appErr.Message),
			},
		})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{
		"error": gin.H{
			"code":    shared.CodeInternalError,
			"message": "Terjadi kesalahan internal server.",
		},
	})
}

func parseIntQuery(c *gin.Context, key string, fallback int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

// --- Handlers ---

func (s *Server) handleHealth(c *gin.Context) {
	dbStatus := "ok"
	ok := true
	if err := s.pool.Ping(c.Request.Context()); err != nil {
		dbStatus = "error"
		ok = false
	}
	code := http.StatusOK
	status := "ok"
	if !ok {
		code = http.StatusServiceUnavailable
		status = "degraded"
	}
	c.JSON(code, gin.H{
		"ok":        ok,
		"status":    status,
		"database":  dbStatus,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleLogin(c *gin.Context) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON login tidak valid."))
		return
	}
	reqID, _ := c.Get(ctxReqIDKey)
	idStr, _ := reqID.(string)
	res, err := s.authSvc.Login(c.Request.Context(), body.Email, body.Password, auth.LoginMeta{
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		RequestID: idStr,
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	maxAge := int(time.Until(res.ExpiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(auth.SessionCookieName, res.Token, maxAge, "/", "", s.cfg.SessionCookieSecure, true)
	c.JSON(http.StatusOK, gin.H{"user": res.Actor})
}

func (s *Server) handleLogout(c *gin.Context) {
	token, _ := c.Cookie(auth.SessionCookieName)
	reqID, _ := c.Get(ctxReqIDKey)
	idStr, _ := reqID.(string)
	if err := s.authSvc.Logout(c.Request.Context(), token, auth.LoginMeta{
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		RequestID: idStr,
	}); err != nil {
		writeErr(c, err)
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(auth.SessionCookieName, "", -1, "/", "", s.cfg.SessionCookieSecure, true)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleMe(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"user": currentActor(c)})
}

func (s *Server) handleGetCompany(c *gin.Context) {
	data, err := s.sysSvc.GetCompany(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUpdateCompany(c *gin.Context) {
	var body system.UpdateCompanyInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON profil perusahaan tidak valid."))
		return
	}
	data, err := s.sysSvc.UpdateCompany(c.Request.Context(), currentActor(c), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListBranches(c *gin.Context) {
	data, err := s.sysSvc.ListBranches(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGetBranch(c *gin.Context) {
	data, err := s.sysSvc.GetBranchByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateBranch(c *gin.Context) {
	var body system.BranchInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON cabang tidak valid."))
		return
	}
	data, err := s.sysSvc.CreateBranch(c.Request.Context(), currentActor(c), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateBranch(c *gin.Context) {
	var body system.UpdateBranchInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON cabang tidak valid."))
		return
	}
	data, err := s.sysSvc.UpdateBranch(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleExportBranchCSV(c *gin.Context) {
	csvBytes, err := s.sysSvc.ExportBranchCSV(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="cabang-`+c.Param("id")+`.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", csvBytes)
}

func (s *Server) handlePrintBranchHTML(c *gin.Context) {
	htmlDoc, err := s.sysSvc.RenderBranchPrintHTML(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(htmlDoc))
}

func (s *Server) handleListRoles(c *gin.Context) {
	data, err := s.sysSvc.ListRoles(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateRole(c *gin.Context) {
	var body system.RoleInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON peran tidak valid."))
		return
	}
	data, warnings, err := s.sysSvc.CreateRole(c.Request.Context(), currentActor(c), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data, "warnings": warnings})
}

func (s *Server) handleUpdateRole(c *gin.Context) {
	var body system.RoleInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON peran tidak valid."))
		return
	}
	data, warnings, err := s.sysSvc.UpdateRole(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "warnings": warnings})
}

func (s *Server) handleListRoleResources(c *gin.Context) {
	if err := auth.Authorize(currentActor(c), "admin_settings:view", ""); err != nil {
		writeErr(c, err)
		return
	}
	modules, permissions := auth.SearchRegistry(c.Query("q"), c.Query("module"))
	c.JSON(http.StatusOK, gin.H{
		"resources":   auth.Resources,
		"actions":     auth.PermissionActions,
		"actionDefs":  auth.AllActionDefs,
		"riskyPairs":  auth.RiskyPermissionPairs,
		"modules":     modules,
		"permissions": permissions,
	})
}

func (s *Server) handleListUsers(c *gin.Context) {
	data, err := s.sysSvc.ListUsers(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateUser(c *gin.Context) {
	var body system.CreateUserInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON pengguna tidak valid."))
		return
	}
	data, warnings, err := s.sysSvc.CreateUser(c.Request.Context(), currentActor(c), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data, "warnings": warnings})
}

func (s *Server) handleUpdateUserAccess(c *gin.Context) {
	var body system.UpdateUserAccessInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON akses pengguna tidak valid."))
		return
	}
	data, warnings, err := s.sysSvc.UpdateUserAccess(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "warnings": warnings})
}

func (s *Server) handleRevokeUserSessions(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	count, err := s.sysSvc.RevokeUserSessions(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "revokedCount": count})
}

func (s *Server) handleUnlockUser(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	if err := s.sysSvc.UnlockUser(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c)); err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleListNumbering(c *gin.Context) {
	data, err := s.sysSvc.ListNumbering(c.Request.Context(), currentActor(c), c.Query("branchId"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUpsertNumbering(c *gin.Context) {
	var body system.UpsertNumberingInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON penomoran tidak valid."))
		return
	}
	data, err := s.sysSvc.UpsertNumbering(c.Request.Context(), currentActor(c), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListPeriods(c *gin.Context) {
	data, err := s.sysSvc.ListPeriods(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreatePeriod(c *gin.Context) {
	var body system.CreatePeriodInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON periode tidak valid."))
		return
	}
	data, err := s.sysSvc.CreatePeriod(c.Request.Context(), currentActor(c), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleLockPeriod(c *gin.Context) {
	var body struct {
		Reason         string `json:"reason"`
		CheckChecklist bool   `json:"checkChecklist"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.CheckChecklist || c.Query("checkChecklist") == "true" {
		if s.cashbank != nil {
			cl, err := s.cashbank.GetPeriodChecklist(c.Request.Context(), currentActor(c), c.Param("id"), "")
			if err != nil {
				writeErr(c, err)
				return
			}
			if !cl.AllPassed {
				c.JSON(http.StatusConflict, gin.H{
					"error": gin.H{
						"code":    "CONFLICT",
						"message": "Periode belum siap dikunci. Selesaikan daftar periksa terlebih dahulu.",
						"details": cl,
					},
				})
				return
			}
		}
	}
	data, err := s.sysSvc.LockPeriod(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleReopenPeriod(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.sysSvc.ReopenPeriod(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListDocuments(c *gin.Context) {
	data, total, err := s.sysSvc.ListDocuments(c.Request.Context(), currentActor(c), system.DocFilter{
		BranchID: c.Query("branchId"),
		Status:   c.Query("status"),
		DocType:  c.Query("docType"),
		Query:    c.Query("q"),
		Limit:    parseIntQuery(c, "limit", 50),
		Offset:   parseIntQuery(c, "offset", 0),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}

func (s *Server) handleGetDocument(c *gin.Context) {
	data, err := s.sysSvc.GetDocumentByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateDocument(c *gin.Context) {
	var body system.CreateDocInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON dokumen tidak valid."))
		return
	}
	data, err := s.sysSvc.CreateDraftDocument(c.Request.Context(), currentActor(c), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateDocument(c *gin.Context) {
	var body system.UpdateDocInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON dokumen tidak valid."))
		return
	}
	data, err := s.sysSvc.UpdateDraftDocument(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleSubmitDocument(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("version wajib diisi."))
		return
	}
	data, err := s.sysSvc.SubmitDocument(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleApproveDocument(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("version wajib diisi."))
		return
	}
	data, err := s.sysSvc.ApproveDocument(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleRejectDocument(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("version dan reason wajib diisi."))
		return
	}
	data, err := s.sysSvc.RejectDocument(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handlePostDocument(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("version wajib diisi."))
		return
	}
	idemKey := c.GetHeader("Idempotency-Key")
	data, err := s.sysSvc.PostDocument(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, idemKey, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCancelDocument(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("version dan reason wajib diisi."))
		return
	}
	idemKey := c.GetHeader("Idempotency-Key")
	data, err := s.sysSvc.CancelDocument(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, idemKey, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleAmendDocument(c *gin.Context) {
	data, err := s.sysSvc.AmendDocument(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleListAudit(c *gin.Context) {
	data, total, err := s.sysSvc.ListAuditLogs(c.Request.Context(), currentActor(c), system.AuditFilter{
		Entity:   c.Query("entity"),
		EntityID: c.Query("entityId"),
		Action:   c.Query("action"),
		BranchID: c.Query("branchId"),
		ActorID:  c.Query("actorId"),
		Limit:    parseIntQuery(c, "limit", 50),
		Offset:   parseIntQuery(c, "offset", 0),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}

func (s *Server) handleExportAudit(c *gin.Context) {
	headersSent := false
	_, err := s.sysSvc.StreamAuditCSV(c.Request.Context(), currentActor(c), system.AuditFilter{
		Entity:   c.Query("entity"),
		EntityID: c.Query("entityId"),
		Action:   c.Query("action"),
		BranchID: c.Query("branchId"),
		ActorID:  c.Query("actorId"),
	}, auditMeta(c), c.Writer, func(total int) {
		headersSent = true
		c.Header("X-Export-Count", strconv.Itoa(total))
		c.Header("Content-Disposition", `attachment; filename="audit-log.csv"`)
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Status(http.StatusOK)
	})
	if err != nil && !headersSent {
		writeErr(c, err)
	}
}

func (s *Server) handleListSystemConfig(c *gin.Context) {
	data, err := s.sysSvc.ListAppConfig(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleRunInvariants(c *gin.Context) {
	if err := auth.AuthorizeAny(currentActor(c), []string{"admin_settings:view", "audit_log:view"}, ""); err != nil {
		writeErr(c, err)
		return
	}
	report, err := system.RunCoreInvariants(c.Request.Context(), s.pool)
	if err != nil {
		writeErr(c, shared.Internal("Gagal menjalankan pemeriksaan invariant.", err))
		return
	}
	c.JSON(http.StatusOK, report)
}

func (s *Server) handleListBackups(c *gin.Context) {
	data, err := s.sysSvc.ListBackups(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateBackup(c *gin.Context) {
	b, _, err := s.sysSvc.CreateEncryptedBackup(c.Request.Context(), currentActor(c), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": b})
}

func (s *Server) handleListJobs(c *gin.Context) {
	if s.jobSvc == nil {
		writeErr(c, shared.Internal("Layanan job belum aktif.", nil))
		return
	}
	data, err := s.jobSvc.ListJobs(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleEnqueueInvariantJob(c *gin.Context) {
	if s.jobSvc == nil {
		writeErr(c, shared.Internal("Layanan job belum aktif.", nil))
		return
	}
	data, err := s.jobSvc.EnqueueInvariantCheck(c.Request.Context(), currentActor(c), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"data": data})
}

func (s *Server) handleRetryJob(c *gin.Context) {
	if s.jobSvc == nil {
		writeErr(c, shared.Internal("Layanan job belum aktif.", nil))
		return
	}
	data, err := s.jobSvc.RetryJob(c.Request.Context(), currentActor(c), c.Param("id"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
