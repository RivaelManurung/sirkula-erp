package httpapi

import (
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
)

type dashboardSalesSummary struct {
	Current            string  `json:"current"`
	Previous           string  `json:"previous"`
	Returns            string  `json:"returns"`
	GrossSales         string  `json:"grossSales"`
	GrossProfit        *string `json:"grossProfit,omitempty"`
	GrossMarginPercent *string `json:"grossMarginPercent,omitempty"`
}

type dashboardCashBank struct {
	Total string `json:"total"`
	Cash  string `json:"cash"`
	Bank  string `json:"bank"`
}

type dashboardDueSummary struct {
	Total   string `json:"total"`
	Overdue string `json:"overdue"`
}

type dashboardMonthlyPoint struct {
	Month     string  `json:"month"`
	Sales     *string `json:"sales,omitempty"`
	Purchases *string `json:"purchases,omitempty"`
}

type dashboardARAging struct {
	Current    string `json:"current"`
	Days1To30  string `json:"days1To30"`
	Days31To60 string `json:"days31To60"`
	Days61To90 string `json:"days61To90"`
	Over90     string `json:"over90"`
	Total      string `json:"total"`
}

type dashboardTopEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	NetSales string `json:"netSales"`
}

type dashboardSummaryResponse struct {
	From            string                  `json:"from"`
	To              string                  `json:"to"`
	PreviousFrom    string                  `json:"previousFrom"`
	PreviousTo      string                  `json:"previousTo"`
	BranchID        string                  `json:"branchId"`
	Sales           *dashboardSalesSummary  `json:"sales,omitempty"`
	CashBankBalance *dashboardCashBank      `json:"cashBankBalance,omitempty"`
	Receivables     *dashboardDueSummary    `json:"receivables,omitempty"`
	Payables        *dashboardDueSummary    `json:"payables,omitempty"`
	MonthlyTrend    []dashboardMonthlyPoint `json:"monthlyTrend,omitempty"`
	ARAging         *dashboardARAging       `json:"arAging,omitempty"`
	TopItems        []dashboardTopEntry     `json:"topItems,omitempty"`
	TopCustomers    []dashboardTopEntry     `json:"topCustomers,omitempty"`
}

func dashboardPreviousPeriod(fromT, toT time.Time) (time.Time, time.Time) {
	if fromT.Day() == 1 {
		monthsDiff := (toT.Year()-fromT.Year())*12 + int(toT.Month()-fromT.Month()) + 1
		prevFromT := time.Date(fromT.Year(), fromT.Month()-time.Month(monthsDiff), 1, 0, 0, 0, 0, time.UTC)
		prevToMonth := time.Date(toT.Year(), toT.Month()-time.Month(monthsDiff), 1, 0, 0, 0, 0, time.UTC)
		lastDay := prevToMonth.AddDate(0, 1, -1).Day()
		endDay := toT.Day()
		if endDay > lastDay {
			endDay = lastDay
		}
		prevToT := time.Date(prevToMonth.Year(), prevToMonth.Month(), endDay, 0, 0, 0, 0, time.UTC)
		return prevFromT, prevToT
	}
	days := int(toT.Sub(fromT).Hours()/24) + 1
	prevToT := fromT.AddDate(0, 0, -1)
	prevFromT := prevToT.AddDate(0, 0, -(days - 1))
	return prevFromT, prevToT
}

func decFromStr(s string) decimal.Decimal {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	if err != nil {
		return decimal.Zero
	}
	return d
}

func (s *Server) registerRound7Routes(prot *gin.RouterGroup) {
	// A1: Dashboard summary reusing existing report calculations, scoped by permissions & branches.
	prot.GET("/dashboard/summary", s.handleGetDashboardSummary)

	// A2: Company display preferences (accent color & logo)
	prot.GET("/preferences/company", func(c *gin.Context) {
		data, err := s.platform.GetCompanyPreferences(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/preferences/company", func(c *gin.Context) {
		var body platform.CompanyPreferencesInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON preferensi perusahaan tidak valid."))
			return
		}
		data, err := s.platform.UpdateCompanyPreferences(c.Request.Context(), currentActor(c), body, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.POST("/preferences/company/logo", func(c *gin.Context) {
		if err := auth.Authorize(currentActor(c), "admin_settings:create", ""); err != nil {
			writeErr(c, err)
			return
		}
		// Enforce a slightly larger body cap so multipart overhead doesn't cut off valid 1 MB logos.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, platform.MaxCompanyLogoBytes+64*1024)
		file, err := c.FormFile("file")
		if err != nil {
			file, err = c.FormFile("logo")
		}
		if err != nil {
			writeErr(c, shared.BadRequest("File logo wajib diunggah melalui field 'file' atau 'logo'."))
			return
		}
		if file.Size > platform.MaxCompanyLogoBytes {
			writeErr(c, shared.BadRequest("Ukuran logo melebihi batas maksimum 1 MB."))
			return
		}
		f, err := file.Open()
		if err != nil {
			writeErr(c, shared.BadRequest("Gagal membuka file logo."))
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, platform.MaxCompanyLogoBytes+1))
		if err != nil {
			writeErr(c, shared.BadRequest("Gagal membaca isi file logo."))
			return
		}
		data, err := s.platform.UploadCompanyLogo(c.Request.Context(), currentActor(c), raw, auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.GET("/preferences/company/logo", func(c *gin.Context) {
		raw, mimeType, err := s.platform.GetCompanyLogo(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.Header("Cache-Control", "private, max-age=300")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, mimeType, raw)
	})
	prot.DELETE("/preferences/company/logo", func(c *gin.Context) {
		data, err := s.platform.DeleteCompanyLogo(c.Request.Context(), currentActor(c), auditMeta(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// A2: Per-user display preferences
	prot.GET("/preferences/user", func(c *gin.Context) {
		data, err := s.platform.GetUserPreferences(c.Request.Context(), currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/preferences/user", func(c *gin.Context) {
		var body platform.UserPreferencesInput
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON preferensi pengguna tidak valid."))
			return
		}
		data, err := s.platform.UpdateUserPreferences(c.Request.Context(), currentActor(c), body)
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})

	// C8: Admin seed-demo idempotency marker store (keeps document notes clean)
	prot.GET("/system/seed-markers", func(c *gin.Context) {
		data, err := s.platform.ListSeedMarkers(c.Request.Context(), currentActor(c), c.Query("listPath"))
		if err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	})
	prot.PUT("/system/seed-markers", func(c *gin.Context) {
		var body struct {
			ListPath string `json:"listPath"`
			Marker   string `json:"marker"`
			DocID    string `json:"docId"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			writeErr(c, shared.BadRequest("Format JSON penanda seed tidak valid."))
			return
		}
		if err := s.platform.UpsertSeedMarker(c.Request.Context(), currentActor(c), body.ListPath, body.Marker, body.DocID); err != nil {
			writeErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"ok": true}})
	})
}

func (s *Server) handleGetDashboardSummary(c *gin.Context) {
	actor := currentActor(c)
	if actor == nil {
		writeErr(c, shared.Unauthenticated("Silakan login terlebih dahulu."))
		return
	}
	today := shared.TodayDate(shared.DefaultTimezone)
	from := strings.TrimSpace(c.Query("from"))
	to := strings.TrimSpace(c.Query("to"))
	branchID := strings.TrimSpace(c.Query("branchId"))

	if to == "" {
		to = today
	}
	toT, err := time.Parse("2006-01-02", to)
	if err != nil {
		writeErr(c, shared.BadRequest("Format tanggal 'to' tidak valid (YYYY-MM-DD)."))
		return
	}
	if from == "" {
		from = toT.Format("2006-01") + "-01"
	}
	fromT, err := time.Parse("2006-01-02", from)
	if err != nil {
		writeErr(c, shared.BadRequest("Format tanggal 'from' tidak valid (YYYY-MM-DD)."))
		return
	}
	if fromT.After(toT) {
		writeErr(c, shared.BadRequest("Tanggal awal tidak boleh melebihi tanggal akhir."))
		return
	}
	if branchID != "" && !actor.HasBranch(branchID) {
		writeErr(c, shared.Forbidden("Anda tidak memiliki akses ke cabang ini."))
		return
	}

	prevFromT, prevToT := dashboardPreviousPeriod(fromT, toT)
	prevFrom := prevFromT.Format("2006-01-02")
	prevTo := prevToT.Format("2006-01-02")

	resp := dashboardSummaryResponse{
		From:         from,
		To:           to,
		PreviousFrom: prevFrom,
		PreviousTo:   prevTo,
		BranchID:     branchID,
	}

	ctx := c.Request.Context()
	canSales := auth.AuthorizeAny(actor, []string{"financial_reports:view", "sales_orders:view"}, branchID) == nil
	canCost := auth.Authorize(actor, "costing:view", "") == nil
	canCashBank := auth.AuthorizeAny(actor, []string{"financial_reports:view", "accounting:view"}, branchID) == nil
	canAR := auth.AuthorizeAny(actor, []string{"financial_reports:view", "invoices_payments:view"}, branchID) == nil
	canFinReports := auth.Authorize(actor, "financial_reports:view", "") == nil

	// 1. Sales current, previous, gross profit, top items, top customers (reusing sales.GetSalesReport)
	if canSales {
		curRows, err := s.sales.GetSalesReport(ctx, actor, from, to, branchID, "branch")
		if err != nil {
			writeErr(c, err)
			return
		}
		prevRows, err := s.sales.GetSalesReport(ctx, actor, prevFrom, prevTo, branchID, "branch")
		if err != nil {
			writeErr(c, err)
			return
		}
		curNet := decimal.Zero
		curGross := decimal.Zero
		curRet := decimal.Zero
		curProfit := decimal.Zero
		for _, r := range curRows {
			curNet = curNet.Add(decFromStr(r.NetSales))
			curGross = curGross.Add(decFromStr(r.GrossSales))
			curRet = curRet.Add(decFromStr(r.Returns))
			if canCost {
				curProfit = curProfit.Add(decFromStr(r.GrossMargin))
			}
		}
		prevNet := decimal.Zero
		for _, r := range prevRows {
			prevNet = prevNet.Add(decFromStr(r.NetSales))
		}
		ss := &dashboardSalesSummary{
			Current:    shared.FormatMoney(curNet),
			Previous:   shared.FormatMoney(prevNet),
			Returns:    shared.FormatMoney(curRet),
			GrossSales: shared.FormatMoney(curGross),
		}
		if canCost {
			gp := shared.FormatMoney(curProfit)
			marginPct := decimal.Zero
			if curNet.IsPositive() {
				marginPct = curProfit.Mul(decimal.NewFromInt(100)).DivRound(curNet, 2)
			}
			mp := marginPct.StringFixed(2)
			ss.GrossProfit = &gp
			ss.GrossMarginPercent = &mp
		}
		resp.Sales = ss

		// Top 5 items
		itemRows, err := s.sales.GetSalesReport(ctx, actor, from, to, branchID, "item")
		if err != nil {
			writeErr(c, err)
			return
		}
		sort.SliceStable(itemRows, func(i, j int) bool {
			return decFromStr(itemRows[i].NetSales).GreaterThan(decFromStr(itemRows[j].NetSales))
		})
		topItems := []dashboardTopEntry{}
		for i, r := range itemRows {
			if i >= 5 {
				break
			}
			topItems = append(topItems, dashboardTopEntry{ID: r.Key, Name: r.Label, NetSales: r.NetSales})
		}
		resp.TopItems = topItems

		// Top 5 customers
		custRows, err := s.sales.GetSalesReport(ctx, actor, from, to, branchID, "customer")
		if err != nil {
			writeErr(c, err)
			return
		}
		sort.SliceStable(custRows, func(i, j int) bool {
			return decFromStr(custRows[i].NetSales).GreaterThan(decFromStr(custRows[j].NetSales))
		})
		topCustomers := []dashboardTopEntry{}
		for i, r := range custRows {
			if i >= 5 {
				break
			}
			topCustomers = append(topCustomers, dashboardTopEntry{ID: r.Key, Name: r.Label, NetSales: r.NetSales})
		}
		resp.TopCustomers = topCustomers
	}

	// 2. Cash & bank balance (reusing cashbank.GetBalanceSheet)
	if canCashBank {
		bs, err := s.cashbank.GetBalanceSheet(ctx, actor, to, "", branchID)
		if err != nil {
			writeErr(c, err)
			return
		}
		cashBal := decimal.Zero
		bankBal := decimal.Zero
		for _, line := range bs.Assets {
			switch line.AccountType {
			case "cash":
				cashBal = cashBal.Add(decFromStr(line.Amount))
			case "bank":
				bankBal = bankBal.Add(decFromStr(line.Amount))
			}
		}
		resp.CashBankBalance = &dashboardCashBank{
			Total: shared.FormatMoney(cashBal.Add(bankBal)),
			Cash:  shared.FormatMoney(cashBal),
			Bank:  shared.FormatMoney(bankBal),
		}
	}

	// 3. Receivables & AR aging buckets (reusing sales.GetARAging)
	if canAR {
		rows, err := s.sales.GetARAging(ctx, actor, to, branchID, "")
		if err != nil {
			writeErr(c, err)
			return
		}
		cur := decimal.Zero
		d1 := decimal.Zero
		d31 := decimal.Zero
		d61 := decimal.Zero
		d90 := decimal.Zero
		tot := decimal.Zero
		for _, r := range rows {
			cur = cur.Add(decFromStr(r.Current))
			d1 = d1.Add(decFromStr(r.Days1To30))
			d31 = d31.Add(decFromStr(r.Days31To60))
			d61 = d61.Add(decFromStr(r.Days61To90))
			d90 = d90.Add(decFromStr(r.Over90))
			tot = tot.Add(decFromStr(r.Total))
		}
		overdue := d1.Add(d31).Add(d61).Add(d90)
		resp.Receivables = &dashboardDueSummary{
			Total:   shared.FormatMoney(tot),
			Overdue: shared.FormatMoney(overdue),
		}
		resp.ARAging = &dashboardARAging{
			Current:    shared.FormatMoney(cur),
			Days1To30:  shared.FormatMoney(d1),
			Days31To60: shared.FormatMoney(d31),
			Days61To90: shared.FormatMoney(d61),
			Over90:     shared.FormatMoney(d90),
			Total:      shared.FormatMoney(tot),
		}
	}

	// 4. Payables (reusing purchasing.APAgingReport)
	if canFinReports {
		rows, err := s.purchasing.APAgingReport(ctx, actor, to, branchID)
		if err != nil {
			writeErr(c, err)
			return
		}
		overdue := decimal.Zero
		tot := decimal.Zero
		for _, r := range rows {
			overdue = overdue.Add(decFromStr(r.Days1To30)).Add(decFromStr(r.Days31To60)).Add(decFromStr(r.Days61To90)).Add(decFromStr(r.Over90))
			tot = tot.Add(decFromStr(r.Total))
		}
		resp.Payables = &dashboardDueSummary{
			Total:   shared.FormatMoney(tot),
			Overdue: shared.FormatMoney(overdue),
		}
	}

	// 5. 6-month trend (reusing sales.GetSalesReport and purchasing.PurchasingReport)
	if canSales || canFinReports {
		endMonth := time.Date(toT.Year(), toT.Month(), 1, 0, 0, 0, 0, time.UTC)
		trend := make([]dashboardMonthlyPoint, 0, 6)
		for i := 5; i >= 0; i-- {
			mStart := endMonth.AddDate(0, -i, 0)
			mEnd := mStart.AddDate(0, 1, -1)
			pt := dashboardMonthlyPoint{Month: mStart.Format("2006-01")}
			mFrom := mStart.Format("2006-01-02")
			mTo := mEnd.Format("2006-01-02")
			if canSales {
				sRows, err := s.sales.GetSalesReport(ctx, actor, mFrom, mTo, branchID, "branch")
				if err != nil {
					writeErr(c, err)
					return
				}
				sum := decimal.Zero
				for _, r := range sRows {
					sum = sum.Add(decFromStr(r.NetSales))
				}
				val := shared.FormatMoney(sum)
				pt.Sales = &val
			}
			if canFinReports {
				pRows, err := s.purchasing.PurchasingReport(ctx, actor, mFrom, mTo, branchID)
				if err != nil {
					writeErr(c, err)
					return
				}
				sum := decimal.Zero
				for _, r := range pRows {
					sum = sum.Add(decFromStr(r.BillTotal)).Sub(decFromStr(r.ReturnTotal))
				}
				val := shared.FormatMoney(sum)
				pt.Purchases = &val
			}
			trend = append(trend, pt)
		}
		resp.MonthlyTrend = trend
	}

	c.JSON(http.StatusOK, gin.H{"data": resp})
}
