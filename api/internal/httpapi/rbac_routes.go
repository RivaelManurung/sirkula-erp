package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

func (s *Server) registerRBACRoutes(prot *gin.RouterGroup) {
	prot.GET("/rbac/registry", s.handleGetRBACRegistry)
	prot.GET("/rbac/who-can", s.handleWhoCan)
	prot.POST("/roles/:id/copy", s.handleCopyRole)
	prot.POST("/roles/preview-diff", s.handlePreviewRoleDiff)
	prot.GET("/roles/:id/audit", s.handleListRoleAudit)
	prot.GET("/users/:id/effective-permissions", s.handleGetUserEffectivePermissions)
}

func (s *Server) handleGetRBACRegistry(c *gin.Context) {
	if err := auth.Authorize(currentActor(c), "admin_settings:view", ""); err != nil {
		writeErr(c, err)
		return
	}
	modules, permissions := auth.SearchRegistry(c.Query("q"), c.Query("module"))
	c.JSON(http.StatusOK, gin.H{
		"modules":     modules,
		"permissions": permissions,
		"actions":     auth.AllActionDefs,
		"riskyPairs":  auth.RiskyPermissionPairs,
	})
}

func (s *Server) handleWhoCan(c *gin.Context) {
	res, err := s.sysSvc.WhoCan(
		c.Request.Context(),
		currentActor(c),
		c.Query("permission"),
		c.Query("branchId"),
		c.Query("q"),
	)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) handleCopyRole(c *gin.Context) {
	var body system.CopyRoleInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON salin peran tidak valid."))
		return
	}
	data, warnings, err := s.sysSvc.CopyRole(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data, "warnings": warnings})
}

func (s *Server) handlePreviewRoleDiff(c *gin.Context) {
	var body system.RoleDiffInput
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON pratinjau perubahan peran tidak valid."))
		return
	}
	res, err := s.sysSvc.PreviewRoleDiff(c.Request.Context(), currentActor(c), body)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) handleListRoleAudit(c *gin.Context) {
	data, err := s.sysSvc.ListRoleAudit(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGetUserEffectivePermissions(c *gin.Context) {
	res, err := s.sysSvc.GetUserEffectivePermissions(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
