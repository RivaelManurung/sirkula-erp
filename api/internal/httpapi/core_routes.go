package httpapi

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/imports"
	"sirkula/api/internal/inventory"
	"sirkula/api/internal/master"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type acctJournalPoster struct {
	acct *accounting.Service
}

func (p *acctJournalPoster) PostJournalTx(
	ctx context.Context,
	tx pgx.Tx,
	actor *auth.Actor,
	docType, docID, purpose, postingDate, memo string,
	isOpening bool,
	lines []inventory.LedgerJournalLine,
	meta system.AuditMeta,
) (string, error) {
	jLines := make([]accounting.JournalLineInput, 0, len(lines))
	branchID := ""
	for _, l := range lines {
		if branchID == "" {
			branchID = l.BranchID
		}
		jLines = append(jLines, accounting.JournalLineInput{
			AccountID: l.AccountID,
			BranchID:  l.BranchID,
			Debit:     l.Debit,
			Credit:    l.Credit,
			Memo:      l.Memo,
		})
	}
	entryID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType:       "JV",
		DefaultPrefix: "JV",
		BranchID:      branchID,
		PostingDate:   postingDate,
		SourceType:    docType,
		SourceID:      docID,
		Purpose:       purpose,
		IsOpening:     isOpening,
		IsManual:      false,
		Memo:          memo,
		Lines:         jLines,
	}, meta)
	return entryID, err
}

func (s *Server) registerCoreRoutes(prot *gin.RouterGroup) {
	// 11. Platform F1 (ADM-20..25, DOC-08, DOC-01)
	prot.POST("/auth/change-password", s.handleChangeOwnPassword)
	prot.POST("/users/:id/reset-password", s.handleAdminResetPassword)
	prot.GET("/users/:id/effective-access", s.handleGetEffectiveAccess)
	prot.GET("/user/defaults", s.handleGetUserDefaults)
	prot.PUT("/user/defaults", s.handleUpdateUserDefaults)
	prot.GET("/settings", s.handleGetSystemSettings)
	prot.PUT("/settings", s.handleUpdateSystemSettings)
	prot.GET("/history/:entity/:entityId", s.handleGetEntityHistory)
	prot.GET("/numbering/preview", s.handlePreviewNumbering)
	prot.POST("/numbering/migrate", s.handleMigrateNumbering)

	prot.GET("/attachments", s.handleListAttachments)
	prot.POST("/attachments", s.handleUploadAttachment)
	prot.GET("/attachments/:id/download", s.handleDownloadAttachment)
	prot.DELETE("/attachments/:id", s.handleDeleteAttachment)

	// 12. Master Akuntansi & Pajak (MD-13, MD-08, MD-11, MD-09, MD-10, TAX-01, MD-07)
	prot.GET("/fiscal-years", s.handleListFiscalYears)
	prot.POST("/fiscal-years", s.handleCreateFiscalYear)
	prot.PUT("/fiscal-years/:id", s.handleUpdateFiscalYear)

	prot.GET("/accounts", s.handleListAccounts)
	prot.GET("/accounts/tree", s.handleGetAccountTree)
	prot.GET("/accounts/template", s.handleGetAccountTemplate)
	prot.POST("/accounts", s.handleCreateAccount)
	prot.PUT("/accounts/:id", s.handleUpdateAccount)
	prot.POST("/accounts/preview-import", s.handlePreviewImportAccounts)
	prot.POST("/accounts/import", s.handleImportAccounts)

	prot.GET("/dimensions", s.handleListDimensions)
	prot.POST("/dimensions", s.handleCreateDimension)
	prot.PUT("/dimensions/:id", s.handleUpdateDimension)

	prot.GET("/account-mappings", s.handleListAccountMappings)
	prot.PUT("/account-mappings", s.handleUpsertAccountMapping)

	prot.GET("/tax-codes", s.handleListTaxCodes)
	prot.POST("/tax-codes", s.handleCreateTaxCode)
	prot.PUT("/tax-codes/:id", s.handleUpdateTaxCode)
	prot.POST("/tax-codes/:id/rates", s.handleAddTaxRate)
	prot.POST("/tax/calculate", s.handleCalculateTax)

	prot.GET("/payment-terms", s.handleListPaymentTerms)
	prot.POST("/payment-terms", s.handleCreatePaymentTerm)
	prot.PUT("/payment-terms/:id", s.handleUpdatePaymentTerm)
	prot.POST("/payment-terms/:id/schedule", s.handleGeneratePaymentSchedule)

	// 13. Master Dagang (MD-02..06, MD-14, MD-15)
	prot.GET("/warehouses", s.handleListWarehouses)
	prot.POST("/warehouses", s.handleCreateWarehouse)
	prot.PUT("/warehouses/:id", s.handleUpdateWarehouse)

	prot.GET("/item-categories", s.handleListItemCategories)
	prot.POST("/item-categories", s.handleCreateItemCategory)
	prot.PUT("/item-categories/:id", s.handleUpdateItemCategory)

	prot.GET("/uoms", s.handleListUOMs)
	prot.POST("/uoms", s.handleCreateUOM)
	prot.PUT("/uoms/:id", s.handleUpdateUOM)

	prot.GET("/items", s.handleListItems)
	prot.GET("/items/lookup-barcode", s.handleLookupBarcode)
	prot.GET("/items/:id", s.handleGetItem)
	prot.POST("/items", s.handleCreateItem)
	prot.PUT("/items/:id", s.handleUpdateItem)
	prot.PUT("/items/:id/uoms", s.handleReplaceItemUOMs)
	prot.POST("/items/:id/barcodes", s.handleAddItemBarcode)
	prot.DELETE("/items/:id/barcodes/:barcodeId", s.handleDeleteItemBarcode)

	prot.GET("/party-groups", s.handleListPartyGroups)
	prot.POST("/party-groups", s.handleCreatePartyGroup)
	prot.PUT("/party-groups/:id", s.handleUpdatePartyGroup)

	prot.GET("/territories", s.handleListTerritories)
	prot.POST("/territories", s.handleCreateTerritory)
	prot.PUT("/territories/:id", s.handleUpdateTerritory)

	prot.GET("/parties", s.handleListParties)
	prot.GET("/parties/export", s.handleExportPartiesCSV)
	prot.GET("/parties/:id", s.handleGetParty)
	prot.POST("/parties", s.handleCreateParty)
	prot.PUT("/parties/:id", s.handleUpdateParty)
	// A-13: Party addresses & contacts CRUD
	prot.GET("/parties/:id/addresses", func(c *gin.Context) {
		data, err := s.master.ListPartyAddresses(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/parties/:id/addresses", func(c *gin.Context) {
		var body master.PartyAddressInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON alamat kontak tidak valid."))
			return
		}
		data, err := s.master.CreatePartyAddress(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/parties/:id/addresses/:addressId", func(c *gin.Context) {
		var body master.PartyAddressInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON alamat kontak tidak valid."))
			return
		}
		data, err := s.master.UpdatePartyAddress(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("addressId"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.DELETE("/parties/:id/addresses/:addressId", func(c *gin.Context) {
		if err := s.master.DeletePartyAddress(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("addressId"), auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"deleted": true}})
	})
	prot.GET("/parties/:id/contacts", func(c *gin.Context) {
		data, err := s.master.ListPartyContacts(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/parties/:id/contacts", func(c *gin.Context) {
		var body master.PartyContactInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON narahubung tidak valid."))
			return
		}
		data, err := s.master.CreatePartyContact(c.Request.Context(), currentActor(c), c.Param("id"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusCreated, gin.H{"data": data})
	})
	prot.PUT("/parties/:id/contacts/:contactId", func(c *gin.Context) {
		var body master.PartyContactInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON narahubung tidak valid."))
			return
		}
		data, err := s.master.UpdatePartyContact(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("contactId"), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.DELETE("/parties/:id/contacts/:contactId", func(c *gin.Context) {
		if err := s.master.DeletePartyContact(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("contactId"), auditMeta(c)); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"deleted": true}})
	})

	// 14. Inventory Ledger, Batch, Serial & Quality
	prot.GET("/inventory/balances", s.handleListBalances)
	prot.GET("/inventory/balances/export", s.handleExportBalancesCSV)
	prot.GET("/inventory/card", s.handleGetStockCard)
	prot.GET("/inventory/batches", s.handleListBatches)
	prot.POST("/inventory/batches/:id/quality", s.handleUpdateBatchQuality)
	prot.GET("/inventory/serials", s.handleListSerials)
	prot.POST("/inventory/serials/:id/quality", s.handleUpdateSerialQuality)

	// 15. Stock Documents (INV-03..06, INV-21, INV-22)
	prot.GET("/stock-openings", s.handleListStockOpenings)
	prot.GET("/stock-openings/:id", s.handleGetStockOpening)
	prot.POST("/stock-openings", s.handleCreateStockOpening)
	prot.PUT("/stock-openings/:id", s.handleUpdateStockOpening)
	prot.POST("/stock-openings/:id/post", s.handlePostStockOpening)
	prot.POST("/stock-openings/:id/cancel", s.handleCancelStockOpening)

	prot.GET("/stock-adjustments", s.handleListStockAdjustments)
	prot.GET("/stock-adjustments/:id", s.handleGetStockAdjustment)
	prot.POST("/stock-adjustments", s.handleCreateStockAdjustment)
	prot.PUT("/stock-adjustments/:id", s.handleUpdateStockAdjustment)
	prot.POST("/stock-adjustments/:id/post", s.handlePostStockAdjustment)
	prot.POST("/stock-adjustments/:id/cancel", s.handleCancelStockAdjustment)

	prot.GET("/stock-value-adjustments", s.handleListStockValueAdjustments)
	prot.GET("/stock-value-adjustments/:id", s.handleGetStockValueAdjustment)
	prot.POST("/stock-value-adjustments", s.handleCreateStockValueAdjustment)
	prot.PUT("/stock-value-adjustments/:id", s.handleUpdateStockValueAdjustment)
	prot.POST("/stock-value-adjustments/:id/post", s.handlePostStockValueAdjustment)
	prot.POST("/stock-value-adjustments/:id/cancel", s.handleCancelStockValueAdjustment)

	prot.GET("/stock-transfers", s.handleListStockTransfers)
	prot.GET("/stock-transfers/:id", s.handleGetStockTransfer)
	prot.POST("/stock-transfers", s.handleCreateStockTransfer)
	prot.PUT("/stock-transfers/:id", s.handleUpdateStockTransfer)
	prot.POST("/stock-transfers/:id/dispatch", s.handleDispatchStockTransfer)
	prot.POST("/stock-transfers/:id/receive", s.handleReceiveStockTransfer)
	prot.POST("/stock-transfers/:id/resolve-variance", s.handleResolveTransferVariance)
	prot.POST("/stock-transfers/:id/cancel", s.handleCancelStockTransfer)

	prot.GET("/stock-counts", s.handleListStockCounts)
	prot.GET("/stock-counts/:id", s.handleGetStockCount)
	prot.POST("/stock-counts", s.handleCreateStockCount)
	prot.PUT("/stock-counts/:id", s.handleUpdateStockCount)
	prot.POST("/stock-counts/:id/post", s.handlePostStockCount)
	prot.POST("/stock-counts/:id/cancel", s.handleCancelStockCount)

	// 16. Accounting & Reports (FIN-02..04, FIN-14, FIN-22, FIN-23, RPT-04, RPT-09, RPT-12)
	prot.GET("/journals", s.handleListJournals)
	prot.GET("/journals/:id", s.handleGetJournal)
	prot.POST("/journals", s.handleCreateJournal)
	prot.PUT("/journals/:id", s.handleUpdateJournal)
	prot.POST("/journals/:id/post", s.handlePostJournal)
	prot.POST("/journals/:id/reverse", s.handleReverseJournal)

	prot.GET("/journal-templates", s.handleListJournalTemplates)
	prot.POST("/journal-templates", s.handleCreateJournalTemplate)
	prot.PUT("/journal-templates/:id", s.handleUpdateJournalTemplate)
	prot.POST("/journal-templates/:id/create-draft", s.handleCreateDraftFromTemplate)

	prot.GET("/finance-openings", s.handleListFinanceOpenings)
	prot.GET("/finance-openings/:id", s.handleGetFinanceOpening)
	prot.POST("/finance-openings", s.handleCreateFinanceOpening)
	prot.PUT("/finance-openings/:id", s.handleUpdateFinanceOpening)
	prot.POST("/finance-openings/:id/post", s.handlePostFinanceOpening)
	prot.POST("/finance-openings/:id/cancel", s.handleCancelFinanceOpening)

	prot.GET("/open-items", s.handleListOpenItems)

	prot.GET("/reports/general-ledger", s.handleReportGL)
	prot.GET("/reports/general-ledger/export", s.handleExportGLCSV)
	prot.GET("/reports/general-ledger/print", s.handlePrintGLHTML)
	prot.GET("/reports/trial-balance", s.handleReportTB)
	prot.GET("/reports/trial-balance/export", s.handleExportTBCSV)
	prot.GET("/reports/trial-balance/print", s.handlePrintTBHTML)
	prot.GET("/reports/stock-valuation", s.handleReportStockValuation)
	prot.GET("/reports/stock-valuation/export", s.handleExportBalancesCSV)
	prot.GET("/reports/stock-valuation/print", s.handlePrintStockValuationHTML)

	// 17. Imports & Exports (ADM-11, ADM-12, AC-16)
	prot.GET("/imports", s.handleListImports)
	prot.GET("/imports/kinds", s.handleListImportKinds)
	prot.GET("/imports/templates/:kind", s.handleGetImportTemplate)
	prot.POST("/imports/preview", s.handlePreviewImport)
	prot.POST("/imports/:batchId/commit", s.handleCommitImport)
	prot.GET("/imports/:batchId", s.handleGetImportBatch)
	prot.GET("/exports/:entity/columns", s.handleGetExportColumns)
	prot.GET("/exports/:entity", s.handleExportEntityCSV)
}

func parseBoolPtr(raw string) *bool {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return nil
	}
	v := raw == "true" || raw == "1"
	return &v
}

func invDocFilter(c *gin.Context) inventory.DocFilter {
	return inventory.DocFilter{
		BranchID: c.Query("branchId"),
		Status:   c.Query("status"),
		Limit:    parseIntQuery(c, "limit", 50),
		Offset:   parseIntQuery(c, "offset", 0),
	}
}

// =========================================================================
// Platform Handlers
// =========================================================================
func (s *Server) handleChangeOwnPassword(c *gin.Context) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	if err := s.platform.ChangeOwnPassword(c.Request.Context(), currentActor(c), body.CurrentPassword, body.NewPassword, auditMeta(c)); err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleAdminResetPassword(c *gin.Context) {
	var body struct {
		NewPassword string `json:"newPassword"`
		Reason      string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	if err := s.platform.AdminResetPassword(c.Request.Context(), currentActor(c), c.Param("id"), body.NewPassword, body.Reason, auditMeta(c)); err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleGetEffectiveAccess(c *gin.Context) {
	data, err := s.platform.GetEffectiveAccess(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGetUserDefaults(c *gin.Context) {
	data, err := s.platform.GetUserDefaults(c.Request.Context(), currentActor(c),
		c.Query("sourceBranchId"), c.Query("sourceWarehouseId"),
		c.Query("sessionBranchId"), c.Query("sessionWarehouseId"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUpdateUserDefaults(c *gin.Context) {
	var body struct {
		DefaultBranchID    *string `json:"defaultBranchId"`
		DefaultWarehouseID *string `json:"defaultWarehouseId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.platform.UpdateUserDefaults(c.Request.Context(), currentActor(c), body.DefaultBranchID, body.DefaultWarehouseID, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGetSystemSettings(c *gin.Context) {
	data, err := s.platform.GetSystemSettings(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUpdateSystemSettings(c *gin.Context) {
	var in platform.SystemSettingsInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.platform.UpdateSystemSettings(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGetEntityHistory(c *gin.Context) {
	limit := 50
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	data, err := s.platform.GetEntityHistory(c.Request.Context(), currentActor(c), c.Param("entity"), c.Param("entityId"), limit)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handlePreviewNumbering(c *gin.Context) {
	lastNum := 0
	if raw := strings.TrimSpace(c.Query("lastNumber")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			writeErr(c, shared.BadRequest("Nomor terakhir harus angka non-negatif."))
			return
		}
		lastNum = v
	}
	data, err := s.platform.PreviewNumbering(c.Request.Context(), currentActor(c), c.Query("docType"), c.Query("branchId"), c.Query("period"), lastNum)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleMigrateNumbering(c *gin.Context) {
	var in platform.MigrateNumberingInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.platform.MigrateNumbering(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListAttachments(c *gin.Context) {
	data, err := s.platform.ListAttachments(c.Request.Context(), currentActor(c), c.Query("entity"), c.Query("entityId"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUploadAttachment(c *gin.Context) {
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		writeErr(c, shared.BadRequest("File lampiran wajib diunggah."))
		return
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, 25*1024*1024))
	if err != nil {
		writeErr(c, shared.BadRequest("Gagal membaca file lampiran."))
		return
	}
	mimeType := header.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = http.DetectContentType(content)
	}
	data, err := s.platform.UploadAttachment(c.Request.Context(), currentActor(c),
		c.PostForm("entity"), c.PostForm("entityId"), c.PostForm("branchId"),
		header.Filename, mimeType, content, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleDownloadAttachment(c *gin.Context) {
	att, content, err := s.platform.DownloadAttachment(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(att.FileName, `"`, "")+`"`)
	c.Data(http.StatusOK, att.MimeType, content)
}

func (s *Server) handleDeleteAttachment(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	if err := s.platform.DeleteAttachment(c.Request.Context(), currentActor(c), c.Param("id"), body.Reason, auditMeta(c)); err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// =========================================================================
// Master Handlers
// =========================================================================
func (s *Server) handleListFiscalYears(c *gin.Context) {
	data, err := s.master.ListFiscalYears(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateFiscalYear(c *gin.Context) {
	var in master.CreateFiscalYearInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateFiscalYear(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateFiscalYear(c *gin.Context) {
	var in master.UpdateFiscalYearInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateFiscalYear(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListAccounts(c *gin.Context) {
	qp, ok := parseListQuery(c)
	if !ok {
		return
	}
	data, err := s.master.ListAccounts(c.Request.Context(), currentActor(c), master.AccountFilter{
		RootType:    c.Query("rootType"),
		AccountType: c.Query("accountType"),
		IsGroup:     parseBoolPtr(c.Query("isGroup")),
		Active:      parseBoolPtr(c.Query("active")),
		Q:           c.Query("q"),
		Filters:     qp.Filters,
		SortBy:      qp.SortBy,
		SortDir:     qp.SortDir,
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGetAccountTree(c *gin.Context) {
	data, err := s.master.GetAccountTree(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGetAccountTemplate(c *gin.Context) {
	if err := auth.Authorize(currentActor(c), "accounting:view", ""); err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": master.DefaultCOATemplate()})
}

func (s *Server) handleCreateAccount(c *gin.Context) {
	var in master.CreateAccountInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateAccount(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateAccount(c *gin.Context) {
	var in master.UpdateAccountInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateAccount(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handlePreviewImportAccounts(c *gin.Context) {
	var body struct {
		Accounts []master.COATemplateRow `json:"accounts"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.PreviewImportAccounts(c.Request.Context(), currentActor(c), body.Accounts)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleImportAccounts(c *gin.Context) {
	var body struct {
		Accounts []master.COATemplateRow `json:"accounts"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.ImportAccounts(c.Request.Context(), currentActor(c), body.Accounts, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleListDimensions(c *gin.Context) {
	data, err := s.master.ListDimensions(c.Request.Context(), currentActor(c), c.Query("kind"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateDimension(c *gin.Context) {
	var in master.CreateDimensionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateDimension(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateDimension(c *gin.Context) {
	var in master.UpdateDimensionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateDimension(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListAccountMappings(c *gin.Context) {
	data, err := s.master.ListAccountMappings(c.Request.Context(), currentActor(c), c.Query("scopeType"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUpsertAccountMapping(c *gin.Context) {
	var in master.UpsertAccountMappingInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpsertAccountMapping(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListTaxCodes(c *gin.Context) {
	data, err := s.master.ListTaxCodes(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateTaxCode(c *gin.Context) {
	var in master.CreateTaxCodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateTaxCode(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateTaxCode(c *gin.Context) {
	var in master.UpdateTaxCodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateTaxCode(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleAddTaxRate(c *gin.Context) {
	var in master.AddTaxRateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.AddTaxRate(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleCalculateTax(c *gin.Context) {
	var body struct {
		master.CalculateTaxInput
		ReferenceDate string `json:"referenceDate"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	if strings.TrimSpace(body.Date) == "" {
		body.Date = body.ReferenceDate
	}
	data, err := s.master.CalculateTax(c.Request.Context(), currentActor(c), body.CalculateTaxInput)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListPaymentTerms(c *gin.Context) {
	data, err := s.master.ListPaymentTerms(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreatePaymentTerm(c *gin.Context) {
	var in master.CreatePaymentTermInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreatePaymentTerm(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdatePaymentTerm(c *gin.Context) {
	var in master.UpdatePaymentTermInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdatePaymentTerm(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleGeneratePaymentSchedule(c *gin.Context) {
	var body struct {
		InvoiceDate string `json:"invoiceDate"`
		TotalAmount string `json:"totalAmount"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.GenerateSchedule(c.Request.Context(), currentActor(c), c.Param("id"), body.InvoiceDate, body.TotalAmount)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListWarehouses(c *gin.Context) {
	qp, ok := parseListQuery(c)
	if !ok {
		return
	}
	data, err := s.master.ListWarehouses(c.Request.Context(), currentActor(c), master.WarehouseFilter{
		BranchID: c.Query("branchId"),
		Type:     c.Query("type"),
		Active:   parseBoolPtr(c.Query("active")),
		Filters:  qp.Filters,
		SortBy:   qp.SortBy,
		SortDir:  qp.SortDir,
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateWarehouse(c *gin.Context) {
	var in master.CreateWarehouseInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateWarehouse(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateWarehouse(c *gin.Context) {
	var in master.UpdateWarehouseInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateWarehouse(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListItemCategories(c *gin.Context) {
	data, err := s.master.ListItemCategories(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateItemCategory(c *gin.Context) {
	var in master.CreateItemCategoryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateItemCategory(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateItemCategory(c *gin.Context) {
	var in master.UpdateItemCategoryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateItemCategory(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListUOMs(c *gin.Context) {
	data, err := s.master.ListUOMs(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateUOM(c *gin.Context) {
	var in master.CreateUOMInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateUOM(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateUOM(c *gin.Context) {
	var in master.UpdateUOMInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateUOM(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListItems(c *gin.Context) {
	qp, ok := parseListQuery(c)
	if !ok {
		return
	}
	data, total, err := s.master.ListItems(c.Request.Context(), currentActor(c), master.ItemFilter{
		Q:          c.Query("q"),
		CategoryID: c.Query("categoryId"),
		ItemType:   c.Query("itemType"),
		Active:     parseBoolPtr(c.Query("active")),
		Limit:      parseIntQuery(c, "limit", 50),
		Offset:     parseIntQuery(c, "offset", 0),
		Filters:    qp.Filters,
		SortBy:     qp.SortBy,
		SortDir:    qp.SortDir,
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}

func (s *Server) handleGetItem(c *gin.Context) {
	data, err := s.master.GetItemByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateItem(c *gin.Context) {
	var in master.CreateItemInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateItem(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateItem(c *gin.Context) {
	var in master.UpdateItemInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateItem(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleReplaceItemUOMs(c *gin.Context) {
	var body struct {
		UOMs []master.ItemUOMInput `json:"uoms"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.ReplaceItemUOMs(c.Request.Context(), currentActor(c), c.Param("id"), body.UOMs, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleAddItemBarcode(c *gin.Context) {
	var in master.AddItemBarcodeInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.AddItemBarcode(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleDeleteItemBarcode(c *gin.Context) {
	if err := s.master.DeleteItemBarcode(c.Request.Context(), currentActor(c), c.Param("id"), c.Param("barcodeId"), auditMeta(c)); err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleLookupBarcode(c *gin.Context) {
	data, err := s.master.LookupItemByBarcode(c.Request.Context(), currentActor(c), c.Query("code"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListPartyGroups(c *gin.Context) {
	data, err := s.master.ListPartyGroups(c.Request.Context(), currentActor(c), c.Query("kind"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreatePartyGroup(c *gin.Context) {
	var in master.CreatePartyGroupInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreatePartyGroup(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdatePartyGroup(c *gin.Context) {
	var in master.UpdatePartyGroupInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdatePartyGroup(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListTerritories(c *gin.Context) {
	data, err := s.master.ListTerritories(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateTerritory(c *gin.Context) {
	var in master.CreateTerritoryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateTerritory(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateTerritory(c *gin.Context) {
	var in master.UpdateTerritoryInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateTerritory(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) ownerScope(actor *auth.Actor) string {
	if platform.IsOwnerScoped(actor) {
		return actor.ID
	}
	return ""
}

func (s *Server) handleListParties(c *gin.Context) {
	qp, ok := parseListQuery(c)
	if !ok {
		return
	}
	actor := currentActor(c)
	data, total, err := s.master.ListParties(c.Request.Context(), actor, master.PartyFilter{
		Kind:         c.Query("kind"),
		GroupID:      c.Query("groupId"),
		TerritoryID:  c.Query("territoryId"),
		Q:            c.Query("q"),
		Active:       parseBoolPtr(c.Query("active")),
		OwnerScopeID: s.ownerScope(actor),
		Limit:        parseIntQuery(c, "limit", 50),
		Offset:       parseIntQuery(c, "offset", 0),
		Filters:      qp.Filters,
		SortBy:       qp.SortBy,
		SortDir:      qp.SortDir,
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}

func (s *Server) handleGetParty(c *gin.Context) {
	actor := currentActor(c)
	data, err := s.master.GetPartyByID(c.Request.Context(), actor, c.Param("id"), s.ownerScope(actor))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleCreateParty(c *gin.Context) {
	var in master.CreatePartyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.CreateParty(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleUpdateParty(c *gin.Context) {
	var in master.UpdatePartyInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.master.UpdateParty(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleExportPartiesCSV(c *gin.Context) {
	actor := currentActor(c)
	b, err := s.master.ExportPartiesCSV(c.Request.Context(), actor, master.PartyFilter{
		Kind:         c.Query("kind"),
		GroupID:      c.Query("groupId"),
		TerritoryID:  c.Query("territoryId"),
		Q:            c.Query("q"),
		Active:       parseBoolPtr(c.Query("active")),
		OwnerScopeID: s.ownerScope(actor),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="kontak.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", b)
}

// =========================================================================
// Inventory Ledger & Document Handlers
// =========================================================================
func (s *Server) handleListBalances(c *gin.Context) {
	actor := currentActor(c)
	data, err := s.inv.ListBalances(c.Request.Context(), actor, inventory.BalanceFilter{
		BranchID:    c.Query("branchId"),
		WarehouseID: c.Query("warehouseId"),
		ItemID:      c.Query("itemId"),
		Query:       c.Query("q"),
		IncludeCost: platform.HasCostingAccess(actor) && !actor.ShouldHideCost("inventory:view"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleReportStockValuation(c *gin.Context) {
	s.handleListBalances(c)
}

func (s *Server) handleExportBalancesCSV(c *gin.Context) {
	actor := currentActor(c)
	b, err := s.inv.ExportBalancesCSV(c.Request.Context(), actor, inventory.BalanceFilter{
		BranchID:    c.Query("branchId"),
		WarehouseID: c.Query("warehouseId"),
		ItemID:      c.Query("itemId"),
		Query:       c.Query("q"),
		IncludeCost: platform.HasCostingAccess(actor) && !actor.ShouldHideCost("inventory:view"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="saldo-stok.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", b)
}

func (s *Server) handlePrintStockValuationHTML(c *gin.Context) {
	actor := currentActor(c)
	b, err := s.inv.PrintStockValuationHTML(c.Request.Context(), actor, inventory.BalanceFilter{
		BranchID:    c.Query("branchId"),
		WarehouseID: c.Query("warehouseId"),
		ItemID:      c.Query("itemId"),
		Query:       c.Query("q"),
		IncludeCost: platform.HasCostingAccess(actor) && !actor.ShouldHideCost("inventory:view"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", b)
}

func (s *Server) handleGetStockCard(c *gin.Context) {
	actor := currentActor(c)
	limit, offset := 0, 0
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if raw := strings.TrimSpace(c.Query("offset")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}
	data, err := s.inv.GetStockCard(c.Request.Context(), actor, inventory.StockCardFilter{
		ItemID:      c.Query("itemId"),
		WarehouseID: c.Query("warehouseId"),
		BranchID:    c.Query("branchId"),
		FromDate:    c.Query("fromDate"),
		ToDate:      c.Query("toDate"),
		IncludeCost: platform.HasCostingAccess(actor) && !actor.ShouldHideCost("inventory:view"),
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListBatches(c *gin.Context) {
	data, err := s.inv.ListBatches(c.Request.Context(), currentActor(c), inventory.BatchFilter{
		ItemID:      c.Query("itemId"),
		WarehouseID: c.Query("warehouseId"),
		BranchID:    c.Query("branchId"),
		Quality:     c.Query("qualityStatus"),
		FEFO:        c.Query("fefo") == "true",
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUpdateBatchQuality(c *gin.Context) {
	var body struct {
		QualityStatus string `json:"qualityStatus"`
		Reason        string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.UpdateBatchQuality(c.Request.Context(), currentActor(c), c.Param("id"), body.QualityStatus, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListSerials(c *gin.Context) {
	data, err := s.inv.ListSerials(c.Request.Context(), currentActor(c), inventory.SerialFilter{
		ItemID:      c.Query("itemId"),
		WarehouseID: c.Query("warehouseId"),
		BranchID:    c.Query("branchId"),
		Status:      c.Query("status"),
		Quality:     c.Query("qualityStatus"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleUpdateSerialQuality(c *gin.Context) {
	var body struct {
		QualityStatus string `json:"qualityStatus"`
		Reason        string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.UpdateSerialQuality(c.Request.Context(), currentActor(c), c.Param("id"), body.QualityStatus, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

// Stock Opening
func (s *Server) handleListStockOpenings(c *gin.Context) {
	data, total, err := s.inv.ListStockOpenings(c.Request.Context(), currentActor(c), invDocFilter(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}
func (s *Server) handleGetStockOpening(c *gin.Context) {
	data, err := s.inv.GetStockOpeningByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateStockOpening(c *gin.Context) {
	var in inventory.StockOpeningInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CreateStockOpening(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateStockOpening(c *gin.Context) {
	var in inventory.StockOpeningInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.UpdateStockOpening(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handlePostStockOpening(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.PostStockOpening(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCancelStockOpening(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CancelStockOpening(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

// Stock Adjustment
func (s *Server) handleListStockAdjustments(c *gin.Context) {
	data, total, err := s.inv.ListStockAdjustments(c.Request.Context(), currentActor(c), invDocFilter(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}
func (s *Server) handleGetStockAdjustment(c *gin.Context) {
	data, err := s.inv.GetStockAdjustmentByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateStockAdjustment(c *gin.Context) {
	var in inventory.StockAdjustmentInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CreateStockAdjustment(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateStockAdjustment(c *gin.Context) {
	var in inventory.StockAdjustmentInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.UpdateStockAdjustment(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handlePostStockAdjustment(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.PostStockAdjustment(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCancelStockAdjustment(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CancelStockAdjustment(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

// Stock Value Adjustment
func (s *Server) handleListStockValueAdjustments(c *gin.Context) {
	data, total, err := s.inv.ListStockValueAdjustments(c.Request.Context(), currentActor(c), invDocFilter(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}
func (s *Server) handleGetStockValueAdjustment(c *gin.Context) {
	data, err := s.inv.GetStockValueAdjustmentByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateStockValueAdjustment(c *gin.Context) {
	var in inventory.StockValueAdjustmentInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CreateStockValueAdjustment(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateStockValueAdjustment(c *gin.Context) {
	var in inventory.StockValueAdjustmentInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.UpdateStockValueAdjustment(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handlePostStockValueAdjustment(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.PostStockValueAdjustment(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCancelStockValueAdjustment(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CancelStockValueAdjustment(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

// Stock Transfer
func (s *Server) handleListStockTransfers(c *gin.Context) {
	data, total, err := s.inv.ListStockTransfers(c.Request.Context(), currentActor(c), invDocFilter(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}
func (s *Server) handleGetStockTransfer(c *gin.Context) {
	data, err := s.inv.GetStockTransferByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateStockTransfer(c *gin.Context) {
	var in inventory.StockTransferInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CreateStockTransfer(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateStockTransfer(c *gin.Context) {
	var in inventory.StockTransferInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.UpdateStockTransfer(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleDispatchStockTransfer(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.DispatchStockTransfer(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleReceiveStockTransfer(c *gin.Context) {
	var in inventory.ReceiveTransferInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.ReceiveStockTransfer(c.Request.Context(), currentActor(c), c.Param("id"), in, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleResolveTransferVariance(c *gin.Context) {
	var in inventory.ResolveTransferVarianceInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.ResolveTransferVariance(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCancelStockTransfer(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CancelStockTransfer(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

// Stock Count
func (s *Server) handleListStockCounts(c *gin.Context) {
	data, total, err := s.inv.ListStockCounts(c.Request.Context(), currentActor(c), invDocFilter(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}
func (s *Server) handleGetStockCount(c *gin.Context) {
	data, err := s.inv.GetStockCountByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateStockCount(c *gin.Context) {
	var in inventory.StockCountInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CreateStockCount(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateStockCount(c *gin.Context) {
	var in inventory.StockCountInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.UpdateStockCount(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handlePostStockCount(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.PostStockCount(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCancelStockCount(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.inv.CancelStockCount(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

// =========================================================================
// Accounting & Report Handlers
// =========================================================================
func (s *Server) handleListJournals(c *gin.Context) {
	data, total, err := s.acct.ListJournals(c.Request.Context(), currentActor(c), accounting.JournalFilter{
		BranchID: c.Query("branchId"),
		Status:   c.Query("status"),
		FromDate: c.Query("fromDate"),
		ToDate:   c.Query("toDate"),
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
func (s *Server) handleGetJournal(c *gin.Context) {
	data, err := s.acct.GetJournalByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateJournal(c *gin.Context) {
	var in accounting.JournalDraftInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.CreateJournalDraft(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateJournal(c *gin.Context) {
	var in accounting.UpdateJournalDraftInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.UpdateJournalDraft(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handlePostJournal(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.PostJournalDraft(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleReverseJournal(c *gin.Context) {
	var body struct {
		PostingDate string `json:"postingDate"`
		Reason      string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.ReverseJournal(c.Request.Context(), currentActor(c), c.Param("id"), body.PostingDate, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListJournalTemplates(c *gin.Context) {
	data, err := s.acct.ListJournalTemplates(c.Request.Context(), currentActor(c), c.Query("active") == "true")
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateJournalTemplate(c *gin.Context) {
	var in accounting.JournalTemplateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.CreateJournalTemplate(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateJournalTemplate(c *gin.Context) {
	var in accounting.JournalTemplateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.UpdateJournalTemplate(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateDraftFromTemplate(c *gin.Context) {
	var body struct {
		BranchID    string   `json:"branchId"`
		PostingDate string   `json:"postingDate"`
		Amounts     []string `json:"amounts"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.CreateDraftFromTemplate(c.Request.Context(), currentActor(c), c.Param("id"), body.BranchID, body.PostingDate, body.Amounts, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}

func (s *Server) handleListFinanceOpenings(c *gin.Context) {
	data, total, err := s.acct.ListFinanceOpenings(c.Request.Context(), currentActor(c), accounting.FinanceOpeningFilter{
		BranchID: c.Query("branchId"),
		Status:   c.Query("status"),
		Limit:    parseIntQuery(c, "limit", 50),
		Offset:   parseIntQuery(c, "offset", 0),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}
func (s *Server) handleGetFinanceOpening(c *gin.Context) {
	data, err := s.acct.GetFinanceOpeningByID(c.Request.Context(), currentActor(c), c.Param("id"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCreateFinanceOpening(c *gin.Context) {
	var in accounting.FinanceOpeningInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.CreateFinanceOpening(c.Request.Context(), currentActor(c), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": data})
}
func (s *Server) handleUpdateFinanceOpening(c *gin.Context) {
	var in accounting.UpdateFinanceOpeningInput
	if err := c.ShouldBindJSON(&in); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.UpdateFinanceOpening(c.Request.Context(), currentActor(c), c.Param("id"), in, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handlePostFinanceOpening(c *gin.Context) {
	var body struct {
		Version int `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.PostFinanceOpening(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, c.GetHeader("Idempotency-Key"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCancelFinanceOpening(c *gin.Context) {
	var body struct {
		Version int    `json:"version"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeErr(c, shared.BadRequest("Format JSON tidak valid."))
		return
	}
	data, err := s.acct.CancelFinanceOpening(c.Request.Context(), currentActor(c), c.Param("id"), body.Version, body.Reason, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (s *Server) handleListOpenItems(c *gin.Context) {
	data, total, err := s.acct.ListOpenItems(c.Request.Context(), currentActor(c), accounting.OpenItemFilter{
		Kind:     c.Query("kind"),
		PartyID:  c.Query("partyId"),
		BranchID: c.Query("branchId"),
		ToDate:   c.Query("asOfDate"),
		Limit:    parseIntQuery(c, "limit", 50),
		Offset:   parseIntQuery(c, "offset", 0),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data, "total": total})
}

func (s *Server) handleReportGL(c *gin.Context) {
	data, err := s.acct.GetGeneralLedger(c.Request.Context(), currentActor(c), accounting.GeneralLedgerFilter{
		AccountID: c.Query("accountId"),
		PartyID:   c.Query("partyId"),
		BranchID:  c.Query("branchId"),
		FromDate:  c.Query("fromDate"),
		ToDate:    c.Query("toDate"),
		PeriodID:  c.Query("periodId"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleExportGLCSV(c *gin.Context) {
	b, err := s.acct.ExportGeneralLedgerCSV(c.Request.Context(), currentActor(c), accounting.GeneralLedgerFilter{
		AccountID: c.Query("accountId"),
		PartyID:   c.Query("partyId"),
		BranchID:  c.Query("branchId"),
		FromDate:  c.Query("fromDate"),
		ToDate:    c.Query("toDate"),
		PeriodID:  c.Query("periodId"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="buku-besar.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", b)
}
func (s *Server) handlePrintGLHTML(c *gin.Context) {
	b, err := s.acct.PrintGeneralLedgerHTML(c.Request.Context(), currentActor(c), accounting.GeneralLedgerFilter{
		AccountID: c.Query("accountId"),
		PartyID:   c.Query("partyId"),
		BranchID:  c.Query("branchId"),
		FromDate:  c.Query("fromDate"),
		ToDate:    c.Query("toDate"),
		PeriodID:  c.Query("periodId"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", b)
}
func (s *Server) handleReportTB(c *gin.Context) {
	data, err := s.acct.GetTrialBalance(c.Request.Context(), currentActor(c), accounting.TrialBalanceFilter{
		AsOfDate: c.Query("asOfDate"),
		BranchID: c.Query("branchId"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleExportTBCSV(c *gin.Context) {
	b, err := s.acct.ExportTrialBalanceCSV(c.Request.Context(), currentActor(c), accounting.TrialBalanceFilter{
		AsOfDate: c.Query("asOfDate"),
		BranchID: c.Query("branchId"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="neraca-saldo.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", b)
}
func (s *Server) handlePrintTBHTML(c *gin.Context) {
	b, err := s.acct.PrintTrialBalanceHTML(c.Request.Context(), currentActor(c), accounting.TrialBalanceFilter{
		AsOfDate: c.Query("asOfDate"),
		BranchID: c.Query("branchId"),
	})
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", b)
}

// =========================================================================
// Imports & Exports Handlers
// =========================================================================
func (s *Server) handleListImports(c *gin.Context) {
	data, err := s.imp.ListImportBatches(c.Request.Context(), currentActor(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleGetImportBatch(c *gin.Context) {
	data, err := s.imp.GetImportBatch(c.Request.Context(), currentActor(c), c.Param("batchId"))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleListImportKinds(c *gin.Context) {
	if err := auth.Authorize(currentActor(c), "admin_settings:view", ""); err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": imports.ListImportKinds()})
}
func (s *Server) handleGetImportTemplate(c *gin.Context) {
	format := c.Query("format")
	var cols []string
	if raw := strings.TrimSpace(c.Query("columns")); raw != "" {
		cols = strings.Split(raw, ",")
	}
	fname, contentType, data, err := imports.GetTemplate(c.Param("kind"), format, cols)
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+fname+`"`)
	c.Data(http.StatusOK, contentType, data)
}
func (s *Server) handlePreviewImport(c *gin.Context) {
	kind := c.PostForm("kind")
	mode := c.PostForm("mode")
	fileName := ""
	var content []byte

	if file, header, err := c.Request.FormFile("file"); err == nil {
		defer file.Close()
		fileName = header.Filename
		content, err = io.ReadAll(io.LimitReader(file, 10*1024*1024))
		if err != nil {
			writeErr(c, shared.BadRequest("Gagal membaca file impor."))
			return
		}
	} else {
		var body struct {
			Kind     string `json:"kind"`
			Mode     string `json:"mode"`
			FileName string `json:"fileName"`
			CSV      string `json:"csv"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Unggah file CSV/XLSX atau kirim JSON {kind, fileName, csv, mode}."))
			return
		}
		kind = body.Kind
		mode = body.Mode
		fileName = body.FileName
		content = []byte(body.CSV)
	}
	data, err := s.imp.PreviewImport(c.Request.Context(), currentActor(c), kind, mode, fileName, content, auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleCommitImport(c *gin.Context) {
	data, err := s.imp.CommitImportBatch(c.Request.Context(), currentActor(c), c.Param("batchId"), auditMeta(c))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}
func (s *Server) handleGetExportColumns(c *gin.Context) {
	actor := currentActor(c)
	meta, err := imports.GetExportColumns(actor, c.Param("entity"), platform.HasCostingAccess(actor))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": meta})
}
func (s *Server) handleExportEntityCSV(c *gin.Context) {
	actor := currentActor(c)
	params := map[string]string{}
	for k, vals := range c.Request.URL.Query() {
		if len(vals) > 0 {
			params[k] = vals[0]
		}
	}
	fname, contentType, data, err := s.imp.ExportEntity(c.Request.Context(), actor, c.Param("entity"), params, platform.HasCostingAccess(actor))
	if err != nil {
		writeErr(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+fname+`"`)
	c.Data(http.StatusOK, contentType, data)
}
