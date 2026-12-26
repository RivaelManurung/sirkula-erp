package main

import "strings"

func seedCRM(t team, m masters) {
	t.sales.module("crm")

	// Leads (CRM-01)
	var leadID string
	t.sales.run("leads", func() {
		leads := []obj{
			{"name": "Andi Pratama", "companyName": "Minimarket Andalan Jaya", "phone": "081311110001", "email": "andi@andalan.example", "source": "referral", "branchId": m.branches[0], "notes": "Rekomendasi Toko Maju Bersama"},
			{"name": "Rini Kusuma", "companyName": "Toko Sembako Sejahtera", "phone": "081311110002", "email": "rini@sembakosejahtera.example", "source": "website", "branchId": m.branches[1], "notes": "Minta katalog grosir"},
			{"name": "Doni Setiawan", "companyName": "Cafe Kopi Senja", "phone": "081311110003", "email": "doni@kopisenja.example", "source": "instagram", "branchId": m.branches[0], "notes": "Tertarik kopi sachet gula aren"},
			{"name": "Maya Sari", "companyName": "Koperasi Pegawai Nusantara", "phone": "081311110004", "email": "maya@kopnus.example", "source": "pameran", "branchId": m.branches[1], "notes": "Kebutuhan rutin bulanan"},
			{"name": "Reza Mahendra", "companyName": "Grosir Pangan Makmur", "phone": "081311110005", "email": "reza@panganmakmur.example", "source": "canvassing", "branchId": m.branches[0], "notes": "Rencana buka cabang baru"},
		}
		for i, l := range leads {
			email := str(l, "email")
			id := t.sales.ensure("/api/crm/leads", "email", email, l)
			if i == 0 {
				leadID = id
			}
		}
	})

	// Opportunities / Pipeline (CRM-02, CRM-08)
	var oppID string
	t.sales.run("opportunities", func() {
		opps := []obj{
			{"title": "Pasokan Bulanan Minimarket Andalan", "value": "45000000", "probability": "60", "expectedCloseDate": later(20), "branchId": m.branches[0], "leadId": leadID},
			{"title": "Kontrak Tahunan Swalayan Cahaya Timur", "value": "180000000", "probability": "80", "expectedCloseDate": later(15), "branchId": m.branches[1], "partyId": m.customers[1]},
			{"title": "Paket Perangkat Kasir Koperasi Karya", "value": "28000000", "probability": "40", "expectedCloseDate": later(35), "branchId": m.branches[1], "partyId": m.customers[7]},
			{"title": "Suplai Minuman Kemasan Toserba Anugerah", "value": "72000000", "probability": "100", "expectedCloseDate": day(12), "branchId": m.branches[1], "partyId": m.customers[9]},
			{"title": "Penawaran Biskuit & Wafer Modern Trade", "value": "35000000", "probability": "20", "expectedCloseDate": later(45), "branchId": m.branches[0], "partyId": m.customers[13]},
		}
		for i, o := range opps {
			title := str(o, "title")
			id := t.sales.ensure("/api/crm/opportunities", "title", title, o)
			if i == 0 {
				oppID = id
			}
		}
	})

	// Activities (CRM-03)
	t.sales.run("activities", func() {
		acts := []obj{
			{"type": "call", "subject": "Follow-up penawaran harga grosir", "dueDate": later(2), "branchId": m.branches[0], "opportunityId": oppID, "notes": "Konfirmasi termin pembayaran Net 30"},
			{"type": "visit", "subject": "Kunjungan toko Swalayan Cahaya Timur", "dueDate": later(5), "branchId": m.branches[1], "partyId": m.customers[1], "notes": "Presentasi promo akhir tahun"},
			{"type": "task", "subject": "Kirim sampel Kopi Sachet Gula Aren", "dueDate": day(3), "branchId": m.branches[0], "leadId": leadID, "notes": "Kirim 3 pouch via kurir"},
			{"type": "message", "subject": "Evaluasi kontrak distribusi Q1 2027", "dueDate": later(10), "branchId": m.branches[0], "partyId": m.customers[10], "notes": "Diskusi target volume dan rabat"},
		}
		for _, a := range acts {
			subj := str(a, "subject")
			t.sales.ensure("/api/crm/activities", "subject", subj, a)
		}
	})

	// Sales targets (CRM-07)
	t.salesManager.run("sales-targets", func() {
		if len(m.salespersonIDs) == 0 {
			return
		}
		for _, mo := range []int{10, 11, 12} {
			pStart := monthDay(mo, 1)
			pEnd := monthDay(mo, 28)
			t.salesManager.ensureBy("/api/crm/targets", func(row obj) bool {
				return str(row, "userId") == m.salespersonIDs[0] && strings.HasPrefix(str(row, "periodStart"), pStart)
			}, obj{
				"userId":            m.salespersonIDs[0],
				"branchId":          m.branches[0],
				"periodStart":       pStart,
				"periodEnd":         pEnd,
				"targetAmount":      "120000000",
				"commissionPercent": "1.5",
			})
		}
	})
}
