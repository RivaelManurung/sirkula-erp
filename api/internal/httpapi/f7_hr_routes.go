package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/f7hr"
	"sirkula/api/internal/shared"
)

// registerF7HR memasang rute F7 bagian hr (HR-01..HR-06). Hak akses dan cabang dicek di paket f7hr.
func (s *Server) registerF7HR(prot *gin.RouterGroup) {
	svc := f7hr.NewService(s.pool, s.cfg.SessionSecret, s.cfg.BackupPassphrase)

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
		prot.GET(path, handle(http.StatusOK, fn))
	}
	post := func(status int, path string, fn func(c *gin.Context, a *auth.Actor) (any, error)) {
		prot.POST(path, handle(status, fn))
	}
	put := func(path string, fn func(c *gin.Context, a *auth.Actor) (any, error)) {
		prot.PUT(path, handle(http.StatusOK, fn))
	}

	get("/hr/departments", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListDepartments(c.Request.Context(), a)
	})
	saveDepartment := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.DepartmentInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveDepartment(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	post(http.StatusCreated, "/hr/departments", saveDepartment)
	put("/hr/departments/:id", saveDepartment)

	get("/hr/employees", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListEmployees(c.Request.Context(), a, c.Query("branchId"))
	})
	get("/hr/employees/:id", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.GetEmployee(c.Request.Context(), a, c.Param("id"))
	})
	saveEmployee := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.EmployeeInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveEmployee(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	post(http.StatusCreated, "/hr/employees", saveEmployee)
	put("/hr/employees/:id", saveEmployee)
	get("/hr/employees/:id/changes", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListChanges(c.Request.Context(), a, c.Param("id"))
	})
	post(http.StatusCreated, "/hr/employees/:id/changes", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.ChangeInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.RecordChange(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})

	get("/hr/contracts", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListContracts(c.Request.Context(), a, c.Query("branchId"), c.Query("employeeId"), c.Query("endingWithinDays"))
	})
	post(http.StatusCreated, "/hr/contracts", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.ContractInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateContract(c.Request.Context(), a, in, auditMeta(c))
	})
	post(http.StatusCreated, "/hr/contracts/:id/extensions", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.ExtensionInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.ExtendContract(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	})
	for _, action := range []string{"register", "end"} {
		post(http.StatusOK, "/hr/contracts/:id/"+action, func(c *gin.Context, a *auth.Actor) (any, error) {
			var in f7hr.ContractActionInput
			if err := bind(c, &in); err != nil {
				return nil, err
			}
			return svc.MarkContract(c.Request.Context(), a, c.Param("id"), action, in, auditMeta(c))
		})
	}
	post(http.StatusOK, "/hr/contracts/:id/compensation", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.CompensationInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.Compensation(c.Request.Context(), a, c.Param("id"), in)
	})

	get("/hr/holidays", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListHolidays(c.Request.Context(), a)
	})
	post(http.StatusCreated, "/hr/holidays", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.Holiday
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.AddHoliday(c.Request.Context(), a, in, auditMeta(c))
	})
	get("/hr/shifts", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListShifts(c.Request.Context(), a, c.Query("branchId"))
	})
	saveShift := func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.Shift
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.SaveShift(c.Request.Context(), a, c.Param("id"), in, auditMeta(c))
	}
	post(http.StatusCreated, "/hr/shifts", saveShift)
	put("/hr/shifts/:id", saveShift)

	get("/hr/attendance", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListAttendance(c.Request.Context(), a, c.Query("branchId"), c.Query("from"), c.Query("to"))
	})
	post(http.StatusCreated, "/hr/attendance", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.AttendanceInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateAttendance(c.Request.Context(), a, in, auditMeta(c))
	})
	post(http.StatusOK, "/hr/attendance/import", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.ImportInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.ImportAttendance(c.Request.Context(), a, in, auditMeta(c))
	})
	get("/hr/attendance/corrections", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListCorrections(c.Request.Context(), a, c.Query("branchId"))
	})
	post(http.StatusCreated, "/hr/attendance/corrections", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.CorrectionInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.RequestCorrection(c.Request.Context(), a, in, auditMeta(c))
	})
	for _, action := range []string{"approve", "reject"} {
		post(http.StatusOK, "/hr/attendance/corrections/:id/"+action, func(c *gin.Context, a *auth.Actor) (any, error) {
			return svc.DecideCorrection(c.Request.Context(), a, c.Param("id"), action, auditMeta(c))
		})
	}
	get("/hr/attendance/periods", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListPeriods(c.Request.Context(), a, c.Query("branchId"))
	})
	post(http.StatusCreated, "/hr/attendance/periods", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.Period
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.LockPeriod(c.Request.Context(), a, in, auditMeta(c))
	})
	post(http.StatusOK, "/hr/attendance/periods/:id/reopen", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.ReopenPeriod(c.Request.Context(), a, c.Param("id"), in.Reason, auditMeta(c))
	})

	get("/hr/leave/types", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.LeaveTypes(c.Request.Context(), a)
	})
	get("/hr/leave/balances", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.Balances(c.Request.Context(), a, c.Query("branchId"))
	})
	get("/hr/leave/ledger", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.Ledger(c.Request.Context(), a, c.Query("employeeId"))
	})
	post(http.StatusOK, "/hr/leave/accrue", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.AccrueInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.Accrue(c.Request.Context(), a, in, auditMeta(c))
	})
	post(http.StatusCreated, "/hr/leave/adjustments", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.AdjustInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.Adjust(c.Request.Context(), a, in, auditMeta(c))
	})
	get("/hr/leave/requests", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListLeave(c.Request.Context(), a, c.Query("branchId"), c.Query("status"))
	})
	post(http.StatusCreated, "/hr/leave/requests", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.LeaveInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateLeave(c.Request.Context(), a, in, auditMeta(c))
	})
	for _, action := range []string{"approve", "reject", "cancel"} {
		post(http.StatusOK, "/hr/leave/requests/:id/"+action, func(c *gin.Context, a *auth.Actor) (any, error) {
			return svc.DecideLeave(c.Request.Context(), a, c.Param("id"), action, auditMeta(c))
		})
	}

	get("/hr/overtime", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListOvertime(c.Request.Context(), a, c.Query("branchId"), c.Query("status"))
	})
	get("/hr/my/overtime", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.MyOvertime(c.Request.Context(), a)
	})
	post(http.StatusCreated, "/hr/overtime", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.OvertimeInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.CreateOvertime(c.Request.Context(), a, in, auditMeta(c))
	})
	post(http.StatusOK, "/hr/overtime/calculate", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.CalculateInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.Calculate(c.Request.Context(), a, in)
	})
	for _, action := range []string{"consent", "approve", "reject", "cancel"} {
		post(http.StatusOK, "/hr/overtime/:id/"+action, func(c *gin.Context, a *auth.Actor) (any, error) {
			var in f7hr.OvertimeAction
			if c.Request.ContentLength > 0 {
				if err := bind(c, &in); err != nil {
					return nil, err
				}
			}
			return svc.DecideOvertime(c.Request.Context(), a, c.Param("id"), action, in, auditMeta(c))
		})
	}

	get("/hr/parameters", func(c *gin.Context, a *auth.Actor) (any, error) {
		return svc.ListParameters(c.Request.Context(), a)
	})
	post(http.StatusCreated, "/hr/parameters", func(c *gin.Context, a *auth.Actor) (any, error) {
		var in f7hr.ParameterInput
		if err := bind(c, &in); err != nil {
			return nil, err
		}
		return svc.AddParameter(c.Request.Context(), a, in, auditMeta(c))
	})
}
