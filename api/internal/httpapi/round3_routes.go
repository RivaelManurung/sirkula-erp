package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/collaboration"
	"sirkula/api/internal/shared"
)

func (s *Server) registerRound3Routes(prot *gin.RouterGroup) {
	col := collaboration.NewService(s.pool)

	// Related documents per entity
	prot.GET("/related-documents", func(c *gin.Context) {
		data, err := col.GetRelatedDocuments(c.Request.Context(), currentActor(c), c.Query("entity"), c.Query("entityId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Cross-entity global search (Cmd+K)
	prot.GET("/search", func(c *gin.Context) {
		limit := 5
		if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				limit = n
			}
		}
		data, err := col.GlobalSearch(c.Request.Context(), currentActor(c), c.Query("q"), c.Query("types"), limit)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// Tags
	prot.GET("/tags", func(c *gin.Context) {
		data, err := col.ListTags(c.Request.Context(), currentActor(c), c.Query("q"), c.Query("entity"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tags", func(c *gin.Context) {
		var in collaboration.CreateTagInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		tag, created, err := col.CreateOrGetTag(c.Request.Context(), currentActor(c), in)
		if err != nil {
			writeErr(c, err)
			return
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		c.JSON(status, gin.H{"data": tag})
	})
	prot.GET("/tags/assignments", func(c *gin.Context) {
		data, err := col.ListTagAssignments(c.Request.Context(), currentActor(c), c.Query("entity"), c.Query("entityId"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/tags/assign", func(c *gin.Context) {
		var in collaboration.AssignTagInput
		if err := c.ShouldBindJSON(&in); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		res, err := col.AssignTag(c.Request.Context(), currentActor(c), in)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": res})
	})
	prot.DELETE("/tags/assign", func(c *gin.Context) {
		if err := col.UnassignTag(c.Request.Context(), currentActor(c), c.Query("entity"), c.Query("entityId"), c.Query("tagId")); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"deleted": true}})
	})

	// Batch list-row metadata (comments, attachments, assignments, tags, updatedAt)
	prot.GET("/doc-meta", func(c *gin.Context) {
		var ids []string
		if raw := strings.TrimSpace(c.Query("ids")); raw != "" {
			ids = strings.Split(raw, ",")
		}
		data, err := col.GetDocMeta(c.Request.Context(), currentActor(c), c.Query("entity"), ids)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/doc-meta", func(c *gin.Context) {
		var body struct {
			Entity string   `json:"entity"`
			IDs    []string `json:"ids"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON tidak valid."))
			return
		}
		data, err := col.GetDocMeta(c.Request.Context(), currentActor(c), body.Entity, body.IDs)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
}

func parseListQuery(c *gin.Context) (shared.ListQueryParams, bool) {
	filters, err := shared.ParseListFilters(c.Query("filters"))
	if err != nil {
		writeErr(c, err)
		return shared.ListQueryParams{}, false
	}
	return shared.ListQueryParams{
		Filters: filters,
		SortBy:  c.Query("sortBy"),
		SortDir: c.Query("sortDir"),
	}, true
}
