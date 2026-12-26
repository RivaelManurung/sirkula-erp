package main

import (
	"fmt"
	"strings"
)

func seedFinance(t team, m masters) {
	t.finance.module("finance")

	// Capital deposit & initial cash transfers on Jan 2
	for bi, branch := range m.branches {
		bank := m.banks[branch+":bank"]
		cash := m.banks[branch+":cash"]
		t.finance.run(fmt.Sprintf("capital-%d", bi), func() {
			t.finance.post("/api/cash-transactions", fmt.Sprintf("capital-%d", bi), "description", datedStr(monthDay(1, 2), obj{
				"branchId":        branch,
				"bankAccountId":   bank,
				"direction":       "masuk",
				"amount":          "1000000000",
				"offsetAccountId": m.accounts["3-1000"],
				"description":     "Setoran modal awal perusahaan",
			}))
		})
		t.finance.run(fmt.Sprintf("petty-transfer-%d", bi), func() {
			t.finance.post("/api/cash-transfers", fmt.Sprintf("petty-%d", bi), "description", datedStr(monthDay(1, 3), obj{
				"branchId":          branch,
				"fromBankAccountId": bank,
				"toBankAccountId":   cash,
				"amount":            "15000000",
				"description":       "Pengisian dana kas kecil awal tahun",
			}))
		})
	}

	// Monthly operating expenses (rent, utilities, internet) across 12 months
	expAcc := firstExistingAccount(m.accounts, "6-1200", "6-1100", "6-1000", "6-9000")
	utilAcc := firstExistingAccount(m.accounts, "6-1300", "6-1200", "6-1000")
	if expAcc != "" && utilAcc != "" {
		for mo := 1; mo <= 12; mo++ {
			t.finance.run(fmt.Sprintf("ops-exp-%02d", mo), func() {
				branch := m.branches[0]
				bank := m.banks[branch+":bank"]
				t.finance.post("/api/cash-transactions", fmt.Sprintf("util-jkt-%02d", mo), "description", datedStr(monthDay(mo, 20), obj{
					"branchId":        branch,
					"bankAccountId":   bank,
					"direction":       "keluar",
					"amount":          "4500000",
					"offsetAccountId": utilAcc,
					"description":     fmt.Sprintf("Listrik, air, dan internet bulan %02d/2026", mo),
				}))
				if mo%3 == 1 {
					t.finance.post("/api/cash-transactions", fmt.Sprintf("rent-jkt-q%d", (mo+2)/3), "description", datedStr(monthDay(mo, 5), obj{
						"branchId":        branch,
						"bankAccountId":   bank,
						"direction":       "keluar",
						"amount":          "24000000",
						"offsetAccountId": expAcc,
						"description":     fmt.Sprintf("Sewa gudang Jakarta triwulan %d/2026", (mo+2)/3),
					}))
				}
			})
		}
	}

	// Journal template (FIN-23)
	t.accountant.run("journal-template", func() {
		debitAcc := firstExistingAccount(m.accounts, "6-1300", "6-1000")
		creditAcc := firstExistingAccount(m.accounts, "2-1200", "2-1100", "1-1100")
		if debitAcc != "" && creditAcc != "" {
			t.accountant.ensure("/api/journal-templates", "code", "JT-AKRUAL-LISTRIK", obj{
				"name":        "Akrual Beban Utilitas Bulanan",
				"description": "Template pencatatan akrual listrik & air akhir bulan",
				"lines": []obj{
					{"accountId": debitAcc, "description": "Beban utilitas bulan berjalan"},
					{"accountId": creditAcc, "description": "Hutang akrual utilitas"},
				},
			})
		}
	})

	// Manual journal (FIN-02)
	t.accountant.run("manual-journal", func() {
		debitAcc := firstExistingAccount(m.accounts, "6-1100", "6-1000")
		creditAcc := firstExistingAccount(m.accounts, "2-1200", "2-1100", "1-1100")
		if debitAcc != "" && creditAcc != "" {
			t.accountant.post("/api/journals", "jrn-accrual-dec", "memo", obj{
				"branchId":    m.branches[0],
				"docDate":     day(2),
				"postingDate": day(2),
				"memo":        "Akrual biaya perawatan armada bulan Desember",
				"lines": []obj{
					{"accountId": debitAcc, "debit": "1850000", "credit": "0", "description": "Beban perawatan armada"},
					{"accountId": creditAcc, "debit": "0", "credit": "1850000", "description": "Akrual biaya perawatan"},
				},
			})
		}
	})

	// Exchange rates (FIN-17)
	t.accountant.run("exchange-rates", func() {
		rates := []struct {
			currency, date, rate string
		}{
			{"USD", monthDay(1, 2), "15850"},
			{"USD", monthDay(6, 1), "16120"},
			{"USD", monthDay(12, 1), "16040"},
			{"SGD", monthDay(12, 1), "11950"},
			{"EUR", monthDay(12, 1), "17250"},
		}
		for _, r := range rates {
			t.accountant.ensureBy("/api/exchange-rates", func(row obj) bool {
				return str(row, "currencyCode") == r.currency && strings.HasPrefix(str(row, "rateDate"), r.date)
			}, obj{
				"currencyCode": r.currency,
				"rateDate":     r.date,
				"rate":         r.rate,
				"source":       "manual",
			})
		}
	})

	// Petty cash funds & expense claim (FIN-09)
	t.finance.run("petty-cash", func() {
		fundID := t.finance.ensure("/api/petty-cash-funds", "code", "PCF-JKT-01", obj{
			"name":          "Kas Kecil Kantor Jakarta",
			"branchId":      m.branches[0],
			"bankAccountId": m.banks[m.branches[0]+":cash"],
			"imprestAmount": "5000000",
			"active":        true,
		})
		if fundID != "" && expAcc != "" {
			claim := t.finance.document("/api/expense-claims", "exp-claim-jkt-1", "notes", datedStr(monthDay(11, 22), obj{
				"branchId": m.branches[0],
				"fundId":   fundID,
				"kind":     "petty_cash",
				"notes":    "Pembelian ATK, galon air, dan parkir kurir",
				"lines": []obj{
					{"accountId": expAcc, "description": "ATK kantor & kertas HVS", "amount": "325000"},
					{"accountId": expAcc, "description": "Air galon & konsumsi rapat", "amount": "185000"},
				},
			}))
			t.finance.transition("/api/expense-claims", claim, "draft", "post")
		}
	})

	// Budgets (FIN-16)
	t.accountant.run("budgets", func() {
		if expAcc == "" {
			return
		}
		t.accountant.ensure("/api/budgets", "code", "BDG-2026-OPS", obj{
			"name":         "Anggaran Operasional 2026",
			"branchId":     m.branches[0],
			"fiscalYearId": "fy-2026",
			"lines": []obj{
				{"accountId": expAcc, "period": "2026-01", "amount": "30000000"},
				{"accountId": expAcc, "period": "2026-06", "amount": "30000000"},
				{"accountId": expAcc, "period": "2026-12", "amount": "30000000"},
			},
		})
	})

	// Recurring journal template (FIN-15)
	t.accountant.run("recurring-journals", func() {
		debitAcc := firstExistingAccount(m.accounts, "6-1200", "6-1000")
		creditAcc := firstExistingAccount(m.accounts, "2-1200", "2-1100", "1-1100")
		if debitAcc != "" && creditAcc != "" {
			t.accountant.ensure("/api/recurring-journals", "code", "RJ-SEWA-BLN", obj{
				"name":      "Akrual Sewa Gudang Bulanan",
				"branchId":  m.branches[0],
				"frequency": "monthly",
				"startDate": monthDay(1, 1),
				"nextDate":  later(5),
				"active":    true,
				"lines": []obj{
					{"accountId": debitAcc, "debit": "8000000", "credit": "0", "description": "Beban sewa bulanan"},
					{"accountId": creditAcc, "debit": "0", "credit": "8000000", "description": "Akrual sewa"},
				},
			})
		}
	})

	// Deferred schedule (FIN-27)
	t.accountant.run("deferred-schedules", func() {
		srcAcc := firstExistingAccount(m.accounts, "1-1600", "1-1700", "1-1100")
		dstAcc := firstExistingAccount(m.accounts, "6-1200", "6-1000")
		if srcAcc != "" && dstAcc != "" {
			t.accountant.ensureBy("/api/deferred-schedules", func(row obj) bool {
				return strings.Contains(str(row, "name"), "Asuransi Gudang 2026")
			}, obj{
				"name":            "Beban Dibayar Dimuka Asuransi Gudang 2026",
				"kind":            "expense",
				"branchId":        m.branches[0],
				"sourceAccountId": srcAcc,
				"targetAccountId": dstAcc,
				"totalAmount":     "12000000",
				"months":          12,
				"startDate":       monthDay(1, 1),
			})
		}
	})

	// Post-dated cheque (FIN-20)
	t.finance.run("post-dated-cheques", func() {
		t.finance.ensure("/api/post-dated-cheques", "number", "BG-2026-88412", obj{
			"branchId":      m.branches[0],
			"direction":     "incoming",
			"partyId":       m.customers[4],
			"bankAccountId": m.banks[m.branches[0]+":bank"],
			"bankName":      "Bank Mandiri",
			"amount":        "7500000",
			"chequeDate":    day(5),
			"dueDate":       later(25),
			"notes":         "Bilyet giro pelunasan faktur Q4",
		})
	})

	// Fixed asset categories & assets (AST-01..06)
	t.accountant.run("fixed-assets", func() {
		assetAcc := firstExistingAccount(m.accounts, "1-2100", "1-2000")
		accumAcc := firstExistingAccount(m.accounts, "1-2110", "1-2200", "1-2100")
		deprAcc := firstExistingAccount(m.accounts, "6-1500", "6-1400", "6-1000")
		if assetAcc == "" || accumAcc == "" || deprAcc == "" {
			return
		}
		catVeh := t.accountant.ensure("/api/asset-categories", "code", "AST-KEND", obj{
			"name":                 "Kendaraan Operasional",
			"assetAccountId":       assetAcc,
			"accumDeprAccountId":   accumAcc,
			"deprExpenseAccountId": deprAcc,
			"method":               "straight_line",
			"usefulLifeMonths":     96,
			"fiscalGroup":          "Kelompok 2",
		})
		catIT := t.accountant.ensure("/api/asset-categories", "code", "AST-IT", obj{
			"name":                 "Perangkat IT & Kantor",
			"assetAccountId":       assetAcc,
			"accumDeprAccountId":   accumAcc,
			"deprExpenseAccountId": deprAcc,
			"method":               "straight_line",
			"usefulLifeMonths":     48,
			"fiscalGroup":          "Kelompok 1",
		})
		assets := []obj{
			{"code": "FA-001", "name": "Mobil Box Blind Van B 9123 SRK", "categoryId": catVeh, "branchId": m.branches[0], "acquisitionDate": monthDay(1, 10), "acquisitionCost": "240000000", "residualValue": "24000000"},
			{"code": "FA-002", "name": "Forklift Listrik Gudang Jakarta", "categoryId": catVeh, "branchId": m.branches[0], "acquisitionDate": monthDay(2, 15), "acquisitionCost": "180000000", "residualValue": "18000000"},
			{"code": "FA-003", "name": "Server & Rack Jaringan Kantor Pusat", "categoryId": catIT, "branchId": m.branches[0], "acquisitionDate": monthDay(3, 5), "acquisitionCost": "48000000", "residualValue": "0"},
		}
		for _, a := range assets {
			code := str(a, "code")
			t.accountant.ensure("/api/fixed-assets", "code", code, a)
		}
	})
}

func firstExistingAccount(accounts map[string]string, codes ...string) string {
	for _, code := range codes {
		if id, ok := accounts[code]; ok && id != "" {
			return id
		}
	}
	return ""
}
