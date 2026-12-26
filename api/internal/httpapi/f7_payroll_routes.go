package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/f7hr"
	"sirkula/api/internal/f7payroll"
	"sirkula/api/internal/shared"
)

// registerF7Payroll memasang rute F7 bagian payroll. Hak akses dan cabang dicek di paket f7payroll.
func (s *Server) registerF7Payroll(prot *gin.RouterGroup) {
	svc := f7payroll.NewService(s.pool, f7hr.NewService(s.pool, s.cfg.SessionSecret, s.cfg.BackupPassphrase), s.purchasing)

	handle := func(status int, fn func(c *gin.Context, a *auth.Actor) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			data, err := fn(c, currentActor(c))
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
	get := func(path string, fn func(c *gin.Context, a *auth.Actor) (any, error)) {
		prot.GET("/payroll"+path, handle(http.StatusOK, fn))
	}
	post := func(status int, path string, fn func(c *gin.Context, a *auth.Actor) (any, error)) {
		prot.POST("/payroll"+path, handle(status, fn))
	}
	put := func(path string, fn func(c *gin.Context, a *auth.Actor) (any, error)) {
		prot.PUT("/payroll"+path, handle(http.StatusOK, fn))
	}
	printHTML := func(c *gin.Context, body string) {
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
	}

	get("/configs", func(c *gin.Context, a *auth.Actor) (any, error) { return svc.ListConfigs(c.Request.Context(), a) })
	post(http.StatusCreated, "/configs", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.ConfigInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.AddConfig(c.Request.Context(), a, in, auditMeta(c))
	})

	get("/components", func(c *gin.Context, a *auth.Actor) (any, error) { return svc.ListComponents(c.Request.Context(), a) })
	saveComponent := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.Component
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveComponent(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	post(http.StatusCreated, "/components", saveComponent)
	put("/components/:id", saveComponent)

	get("/employees", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListEmployeeSetups(c.Request.Context(), a, c.Query("branchId"))
	})
	put("/employees/:id/profile", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.ProfileInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveProfile(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})
	get("/employees/:id/salaries", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListSalaries(c.Request.Context(), a, c.Param("id"))
	})
	post(http.StatusCreated, "/employees/:id/salaries", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.SalaryInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.AddSalary(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})
	put("/employees/:id/opening", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.OpeningInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveOpening(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})
	get("/branch-settings", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListBranchSettings(c.Request.Context(), a)
	})
	put("/branch-settings/:id", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.BranchSetting
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveBranchSetting(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})

	get("/runs", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListRuns(c.Request.Context(), a, c.Query("branchId"))
	})
	get("/runs/:id", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetRun(c.Request.Context(), a, c.Param("id"))
	})
	post(http.StatusCreated, "/runs", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.RunInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateRun(c.Request.Context(), a, in, auditMeta(c))
	})
	post(http.StatusOK, "/runs/:id/adjustments", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.AdjustmentInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.AddAdjustment(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})
	post(http.StatusOK, "/runs/:id/calculate", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.Calculate(c.Request.Context(), a, c.Param("id"), auditMeta(c))
	})
	for _, action := range []string{"approve", "lock", "reopen", "cancel", "post", "pay", "reverse"} {
		post(http.StatusOK, "/runs/:id/"+action, func(c *gin.Context, a *auth.Actor) (any, error) {
			var in f7payroll.ActionInput
			if c.Request.ContentLength > 0 {
				if err := bind(c, &in); err != nil {
					return nil, err
				}
			}
			return svc.Act(c.Request.Context(), a, c.Param("id"), action, in, auditMeta(c))
		})
	}

	get("/my/payslips", func(c *gin.Context, a *auth.Actor) (any, error) { return svc.MySlips(c.Request.Context(), a) })
	get("/payslips/:id", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetSlip(c.Request.Context(), a, c.Param("id"))
	})
	prot.GET("/payroll/payslips/:id/print", func(c *gin.Context) {
		slip, err := svc.GetSlip(c.Request.Context(), currentActor(c), c.Param("id"))
		if err != nil {
			writeErr(c, err)
			return
		}
		printHTML(c, slip.HTML())
	})
	taxSlip := func(c *gin.Context, a *auth.Actor) (*f7payroll.TaxSlip, error) {
		year := time.Now().Year()
		if raw := c.Query("year"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 2000 || n > 2200 {
				return nil, shared.BadRequest("Tahun tidak valid.")
			}
			year = n
		}
		return svc.TaxSlip(c.Request.Context(), a, c.Query("employeeId"), year)
	}
	get("/tax-slip", func(c *gin.Context, a *auth.Actor) (any, error) { return taxSlip(c, a) })
	prot.GET("/payroll/tax-slip/print", func(c *gin.Context) {
		slip, err := taxSlip(c, currentActor(c))
		if err != nil {
			writeErr(c, err)
			return
		}
		printHTML(c, slip.HTML())
	})

	get("/loans", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListLoans(c.Request.Context(), a, c.Query("branchId"))
	})
	post(http.StatusCreated, "/loans", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.LoanInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateLoan(c.Request.Context(), a, in, auditMeta(c))
	})
	for _, action := range []string{"approve", "reject", "cancel"} {
		post(http.StatusOK, "/loans/:id/"+action, func(c *gin.Context, a *auth.Actor) (any, error) {
			return svc.DecideLoan(c.Request.Context(), a, c.Param("id"), action, auditMeta(c))
		})
	}
	post(http.StatusOK, "/loans/:id/disburse", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.DisburseInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.DisburseLoan(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})

	get("/thr/holidays", func(c *gin.Context, a *auth.Actor) (any, error) { return svc.ListTHRHolidays(c.Request.Context(), a) })
	post(http.StatusCreated, "/thr/holidays", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.THRHoliday
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.AddTHRHoliday(c.Request.Context(), a, in, auditMeta(c))
	})
	get("/thr/reminders", func(c *gin.Context, a *auth.Actor) (any, error) { return svc.THRReminders(c.Request.Context(), a) })

	get("/exits", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListExits(c.Request.Context(), a, c.Query("branchId"))
	})
	post(http.StatusCreated, "/exits", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.ExitInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateExit(c.Request.Context(), a, in, auditMeta(c))
	})
	post(http.StatusOK, "/exits/:id/handover", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in struct {
			Note string `json:"note"`
		}
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.ConfirmHandover(c.Request.Context(), a, c.Param("id"), in.Note, auditMeta(c))
	})
	post(http.StatusOK, "/severance/calculate", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.SeveranceInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.Severance(c.Request.Context(), a, in)
	})
	get("/severance/accruals", func(c *gin.Context, a *auth.Actor) (any, error) { return svc.ListAccruals(c.Request.Context(), a) })
	post(http.StatusCreated, "/severance/accruals", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7payroll.AccrualInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.PostAccrual(c.Request.Context(), a, in, auditMeta(c))
	})
}
