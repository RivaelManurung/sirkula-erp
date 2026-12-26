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
				"offsetAccountId": account(m.accounts, "3-1000"),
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
	expAcc := account(m.accounts, "5-2200")  // sewa & utilitas
	utilAcc := account(m.accounts, "5-2200") // sewa & utilitas
	{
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
		debitAcc := account(m.accounts, "5-2200")
		creditAcc := t.accountant.accrualAccount(m.accounts)
		{
			t.accountant.ensure("/api/journal-templates", "code", "JT-AKRUAL-LISTRIK", obj{
				"name": "Akrual Beban Utilitas Bulanan",
				"memo": "Template pencatatan akrual listrik & air akhir bulan",
				"lines": []obj{
					{"accountId": debitAcc, "side": "debit", "memo": "Beban utilitas bulan berjalan"},
					{"accountId": creditAcc, "side": "credit", "memo": "Utang akrual utilitas"},
				},
			})
		}
	})

	// Manual journal (FIN-02)
	t.accountant.run("manual-journal", func() {
		debitAcc := account(m.accounts, "5-2300")
		creditAcc := t.accountant.accrualAccount(m.accounts)
		{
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
		if fundID != "" {
			claim := t.finance.document("/api/expense-claims", "exp-claim-jkt-1", "notes", datedStr(monthDay(11, 22), obj{
				"kind":     "expense",
				"branchId": m.branches[0],
				"fundId":   fundID,
				"notes":    "Pembelian ATK, galon air, dan parkir kurir",
				"lines": []obj{
					{"expenseAccountId": expAcc, "description": "ATK kantor & kertas HVS", "amount": "325000"},
					{"expenseAccountId": expAcc, "description": "Air galon & konsumsi rapat", "amount": "185000"},
				},
			}))
			claim = t.finance.transition("/api/expense-claims", claim, "draft", "submit")
			// Pembuat klaim tidak boleh menyetujui sendiri.
			claim = t.owner.transition("/api/expense-claims", claim, "pending_approval", "approve")
			t.finance.transition("/api/expense-claims", claim, "approved", "post")
		}
	})

	// Budgets (FIN-16)
	t.accountant.run("budgets", func() {
		t.accountant.ensure("/api/budgets", "code", "BDG-2026-OPS", obj{
			"name":         "Anggaran Sewa & Utilitas 2026",
			"branchId":     m.branches[0],
			"fiscalYearId": "fy-2026",
			"accountId":    expAcc,
			"annualAmount": "180000000",
		})
		t.accountant.ensure("/api/budgets", "code", "BDG-2026-KIRIM", obj{
			"name":         "Anggaran Pengiriman 2026",
			"branchId":     m.branches[0],
			"fiscalYearId": "fy-2026",
			"accountId":    account(m.accounts, "5-2300"),
			"annualAmount": "60000000",
		})
	})

	// Recurring journal template (FIN-15)
	t.accountant.run("recurring-journals", func() {
		debitAcc := account(m.accounts, "5-2200")
		creditAcc := t.accountant.accrualAccount(m.accounts)
		{
			t.accountant.ensure("/api/recurring-journals", "code", "RJ-SEWA-BLN", obj{
				"name":        "Akrual Sewa Gudang Bulanan",
				"branchId":    m.branches[0],
				"frequency":   "monthly",
				"kind":        "recurring",
				"nextRunDate": later(5),
				"active":      true,
				"lines": []obj{
					{"accountId": debitAcc, "debit": "8000000", "credit": "0", "memo": "Beban sewa bulanan"},
					{"accountId": creditAcc, "debit": "0", "credit": "8000000", "memo": "Akrual sewa"},
				},
			})
		}
	})

	// Deferred schedule (FIN-27)
	t.accountant.run("deferred-schedules", func() {
		// Bagan akun awal belum punya akun beban dibayar dimuka.
		srcAcc := t.accountant.ensure("/api/accounts", "code", "1-1800", obj{
			"parentId":    account(m.accounts, "1-1000"),
			"name":        "Beban Dibayar Dimuka",
			"rootType":    "asset",
			"accountType": "other",
		})
		dstAcc := account(m.accounts, "5-2200")
		{
			t.accountant.ensureBy("/api/deferred-schedules", func(row obj) bool {
				return strings.Contains(str(row, "name"), "Asuransi Gudang 2026")
			}, obj{
				"name":              "Beban Dibayar Dimuka Asuransi Gudang 2026",
				"kind":              "expense",
				"branchId":          m.branches[0],
				"deferredAccountId": srcAcc,
				"targetAccountId":   dstAcc,
				"totalAmount":       "12000000",
				"totalPeriods":      12,
				"startDate":         monthDay(1, 1),
				"endDate":           monthDay(12, 31),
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
		assetAcc := account(m.accounts, "1-2100")
		accumAcc := account(m.accounts, "1-2190")
		deprAcc := account(m.accounts, "5-2410")
		catVeh := t.accountant.ensure("/api/asset-categories", "code", "AST-KEND", obj{
			"name":                    "Kendaraan Operasional",
			"assetAccountId":          assetAcc,
			"accumDepAccountId":       accumAcc,
			"depExpenseAccountId":     deprAcc,
			"defaultMethod":           "straight_line",
			"defaultUsefulLifeMonths": 96,
			"fiscalGroup":             "kelompok_2",
		})
		catIT := t.accountant.ensure("/api/asset-categories", "code", "AST-IT", obj{
			"name":                    "Perangkat IT & Kantor",
			"assetAccountId":          assetAcc,
			"accumDepAccountId":       accumAcc,
			"depExpenseAccountId":     deprAcc,
			"defaultMethod":           "straight_line",
			"defaultUsefulLifeMonths": 48,
			"fiscalGroup":             "kelompok_1",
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

// accrualAccount menyediakan akun akrual: bagan akun awal hanya punya utang usaha,
// dan akun kontrol itu tidak boleh dijurnal manual.
func (c *client) accrualAccount(accounts map[string]string) string {
	return c.ensure("/api/accounts", "code", "2-1600", obj{
		"parentId":    account(accounts, "2-1000"),
		"name":        "Biaya yang Masih Harus Dibayar",
		"rootType":    "liability",
		"accountType": "other",
	})
}

// account mengembalikan id akun. Kode yang tidak ada menghentikan langkah dengan pesan,
// supaya data contoh tidak terlewat diam-diam.
func account(accounts map[string]string, code string) string {
	id := accounts[code]
	if id == "" {
		panic("akun " + code + " tidak ada di bagan akun")
	}
	return id
}
