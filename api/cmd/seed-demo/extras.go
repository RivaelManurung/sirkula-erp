package main

import (
	"fmt"
	"math/big"
)

// seedExtras mengisi layar yang tidak tersentuh alur utama: rekonsiliasi bank, pajak,
// reservasi, MRP, karyawan keluar, dan sebagainya. Dokumen keuangan yang akan mengubah
// buku besar sengaja dibiarkan draft supaya bisa dicoba dari layar.
func seedExtras(t team, m masters) {
	t.admin.module("extras")
	jkt := m.branches[0]
	bank := m.banks[jkt+":bank"]
	wh := m.warehouses[jkt]

	// Hari libur bertanggal tetap (HR-07). Cuti bersama tidak diisi: tanggalnya ditetapkan tiap tahun.
	t.hr.run("holidays", func() {
		for _, h := range [][2]string{
			{"-01-01", "Tahun Baru Masehi"}, {"-05-01", "Hari Buruh"}, {"-06-01", "Hari Lahir Pancasila"},
			{"-08-17", "Hari Kemerdekaan"}, {"-12-25", "Hari Raya Natal"},
		} {
			date := monthDay(1, 1)[:4] + h[0]
			t.hr.ensureBy("/api/hr/holidays", func(row obj) bool { return str(row, "holidayDate") == date },
				obj{"holidayDate": date, "name": h[1], "kind": "national"})
		}
	})

	// Karyawan keluar (HR-13)
	t.hr.run("exit", func() {
		id := t.hr.ensure("/api/hr/employees", "employeeNumber", "EMP-013", obj{
			"fullName": "Rudi Hartono", "branchId": jkt, "position": "Staf Gudang",
			"joinDate": "2024-03-01", "endDate": day(1), "ptkpStatus": "TK/0", "workDaysPerWeek": 5,
		})
		t.hr.ensureBy("/api/payroll/exits", func(row obj) bool { return str(row, "employeeId") == id },
			obj{"employeeId": id, "exitType": "resign", "reason": "Pindah domisili ke luar kota"})
	})

	// Stok minimum yang sengaja di atas stok, supaya muncul saran restock (INV-09)
	t.warehouse.run("min-stock", func() {
		for _, sku := range []string{"ELK-001", "ELK-002", "BHP-002"} {
			t.admin.send("PUT", "/api/items/"+m.items[sku]+"/min-stock", obj{"minStockQty": "500", "reorderQty": "200"}, "")
		}
	})

	// Barang pengganti (INV-13)
	t.admin.run("substitutes", func() {
		path := "/api/items/" + m.items["MNM-001"] + "/substitutes"
		t.admin.ensureBy(path, func(row obj) bool { return str(row, "substituteItemId") == m.items["MNM-002"] },
			obj{"substituteItemId": m.items["MNM-002"], "isBidirectional": true, "priority": 1, "notes": "Rasa setara, ukuran berbeda"})
	})

	// Pesanan bulan berjalan: satu menunggu kirim (reservasi), satu sudah difakturkan (e-Faktur masa ini).
	line := func(sku, qty string) obj {
		return obj{"itemId": m.items[sku], "warehouseId": wh, "uomId": "uom-pcs", "qty": qty,
			"unitPrice": fmt.Sprint(priceOf(sku)), "taxCodeId": "tax-ppn-umum"}
	}
	order := func(key string, customer int, sku, qty string) obj {
		so := t.sales.document("/api/sales-orders", key, "notes", datedStr(day(0), obj{
			"branchId": m.customerBranch[m.customers[customer]], "customerId": m.customers[customer],
			"paymentTermId": "term-net30", "warehouseId": wh, "lines": []obj{line(sku, qty)},
		}))
		return t.salesManager.transition("/api/sales-orders", so, "draft", "post")
	}
	customer := -1
	for i, id := range m.customers {
		if m.customerBranch[id] == jkt {
			customer = i
			break
		}
	}
	t.sales.run("reservation", func() { order("so-reserved", customer, "ATK-001", "24") })
	t.sales.run("december-invoice", func() {
		so := order("so-december", customer, "ATK-002", "30")
		dn := t.warehouse.post("/api/delivery-notes", "dn-december", "notes", datedStr(day(0), obj{
			"branchId": jkt, "customerId": m.customers[customer], "salesOrderId": str(so, "id"), "warehouseId": wh,
			"lines": []obj{{"salesOrderLineId": str(lines(so)[0], "id"), "itemId": m.items["ATK-002"], "warehouseId": wh, "uomId": "uom-pcs", "qty": "30"}},
		}))
		inv := line("ATK-002", "30")
		inv["salesOrderLineId"], inv["deliveryNoteLineId"] = str(lines(so)[0], "id"), str(lines(dn)[0], "id")
		t.finance.post("/api/sales-invoices", "si-december", "notes", datedStr(day(0), obj{
			"branchId": jkt, "customerId": m.customers[customer], "salesOrderId": str(so, "id"), "deliveryNoteId": str(dn, "id"),
			"paymentTermId": "term-net30", "lines": []obj{inv},
		}))
	})

	// Kompensasi selisih kecil, draft (FIN-07)
	open := func(path string) []obj {
		var out []obj
		for _, row := range t.finance.list(path) {
			amount, ok := new(big.Rat).SetString(str(row, "outstandingAmount"))
			if str(row, "status") == "posted" && str(row, "branchId") == jkt && ok && amount.Cmp(big.NewRat(100000, 1)) > 0 {
				out = append(out, row)
			}
		}
		return out
	}
	t.finance.run("offset", func() {
		inv := open("/api/sales-invoices")[0]
		t.finance.ensureBy("/api/ar-ap-offsets", func(row obj) bool { return str(row, "arDocId") == str(inv, "id") }, obj{
			"branchId": jkt, "partyId": str(inv, "customerId"), "kind": "small_diff", "postingDate": day(0),
			"arDocType": "sales_invoice", "arDocId": str(inv, "id"), "amount": "100",
			"writeOffAccountId": account(m.accounts, "5-9000"), "reason": "Selisih pembulatan transfer pelanggan",
		})
	})

	// Penghapusan piutang, draft (FIN-19)
	t.accountant.run("bad-debt", func() {
		invoices := open("/api/sales-invoices")
		inv := invoices[len(invoices)-1]
		t.accountant.ensureBy("/api/bad-debt-writeoffs", func(row obj) bool { return str(row, "salesInvoiceId") == str(inv, "id") }, obj{
			"salesInvoiceId": str(inv, "id"), "postingDate": day(0), "amount": "50000",
			"expenseAccountId": account(m.accounts, "5-2800"), "reason": "Sisa tagihan tidak tertagih setelah tiga kali penagihan",
		})
	})

	// Batch pembayaran pemasok, diajukan (FIN-18)
	t.finance.run("payment-batch", func() {
		if len(t.finance.list("/api/payment-batches")) > 0 {
			return
		}
		var items []obj
		for _, b := range open("/api/vendor-bills") {
			items = append(items, obj{"billId": str(b, "id"), "vendorId": str(b, "vendorId"), "amount": "100000"})
			if len(items) == 2 {
				break
			}
		}
		created := record(t.finance.send("POST", "/api/payment-batches", obj{
			"branchId": jkt, "bankAccountId": bank, "paymentDate": day(0), "notes": "Pembayaran termin minggu ini", "items": items,
		}, ""))
		t.finance.transition("/api/payment-batches", created, "draft", "submit")
	})

	// Bayar jasa dengan potongan PPh 23, sumber bukti potong unifikasi (TAX-08)
	t.finance.run("pph-payment", func() {
		bill := open("/api/vendor-bills")[0]
		t.finance.post("/api/payments", "pay-pph23", "notes", datedStr(day(0), obj{
			"branchId": jkt, "vendorId": str(bill, "vendorId"), "kind": "payment", "bankAccountId": bank, "amount": "100000", // bruto; PPh dipotong dari dana bank
			"allocations": []obj{{"billId": str(bill, "id"), "amount": "100000"}},
			"deductions":  []obj{{"type": "pph", "withholdingTypeId": m.withholding["PPH23-JASA"], "amount": "2000", "description": "PPh 23 jasa"}},
		}))
	})

	// Rekening koran (FIN-10)
	t.finance.run("bank-statement", func() {
		t.finance.ensureBy("/api/bank-statements", func(row obj) bool { return str(row, "bankAccountId") == bank }, obj{
			"bankAccountId": bank, "branchId": jkt, "periodStart": day(20), "periodEnd": day(0),
			"openingBalance": "250000000", "closingBalance": "252235000", "fileName": "rekening-koran-desember.csv",
			"lines": []obj{
				{"txDate": day(12), "description": "Setoran pelanggan", "reference": "TRF-8812", "amount": "3500000", "direction": "in"},
				{"txDate": day(8), "description": "Pembayaran listrik", "reference": "PLN-1220", "amount": "1250000", "direction": "out"},
				{"txDate": day(2), "description": "Biaya administrasi bank", "reference": "ADM-12", "amount": "15000", "direction": "out"},
			},
		})
	})

	// Saldo awal keuangan, draft (FIN-21)
	t.accountant.run("finance-opening", func() {
		t.accountant.document("/api/finance-openings", "finance-opening", "notes", datedStr(day(0), obj{
			"branchId": jkt,
			"lines": []obj{
				{"kind": "gl", "accountId": account(m.accounts, "1-1100"), "debit": "1000000", "credit": "0", "memo": "Sisa kas laci"},
			},
		}))
	})

	// Usulan MRP dari prakiraan permintaan (MFG-07)
	t.production.run("mrp", func() {
		if len(t.production.list("/api/mfg/mrp/proposals")) == 0 {
			t.production.send("POST", "/api/mfg/mrp/run", obj{"branchId": jkt, "period": "2027-01"}, "")
		}
	})

	// Dokumen umum (PLT-03)
	t.admin.run("documents", func() {
		for i, note := range []string{"Berita acara serah terima arsip", "Memo penyesuaian jam operasional gudang"} {
			t.admin.document("/api/documents", fmt.Sprintf("doc-%d", i), "notes", datedStr(day(i), obj{
				"docType": "MEMO", "branchId": jkt, "totalAmount": "0", "notes": note,
			}))
		}
	})
}

// seedChannels menambah pencairan marketplace yang memuat PPh 22, sumber rekap pajaknya.
func seedChannels(t team, m masters) {
	t.admin.module("channels")
	jkt := m.branches[0]

	// Pencairan marketplace (SAL-12), sumber rekap PPh 22 marketplace.
	// Gunakan pelanggan & faktur khusus Shopee agar tidak mengurangi piutang pelanggan ritel biasa.
	t.finance.run("marketplace", func() {
		shopeeCust := t.admin.ensureBy("/api/parties", func(row obj) bool {
			return str(row, "name") == "Pelanggan Shopee"
		}, obj{
			"code":          "CUS-SHOPEE",
			"name":          "Pelanggan Shopee",
			"isCustomer":    true,
			"branchId":      jkt,
			"paymentTermId": "term-net30",
			"creditLimit":   "50000000",
		})
		shopeeItem := t.admin.ensureBy("/api/items", func(row obj) bool {
			return str(row, "sku") == "SVC-SHOPEE"
		}, obj{
			"sku":       "SVC-SHOPEE",
			"name":      "Penjualan Kanal Shopee",
			"itemType":  "service",
			"baseUomId": "uom-pcs",
		})
		var invoice obj
		for _, row := range t.finance.list("/api/sales-invoices") {
			outstanding, ok := new(big.Rat).SetString(str(row, "outstandingAmount"))
			if str(row, "status") == "posted" && str(row, "branchId") == jkt && str(row, "customerId") == shopeeCust && ok && outstanding.Cmp(big.NewRat(500000, 1)) >= 0 {
				invoice = row
				break
			}
		}
		if invoice == nil {
			invDoc := t.finance.document("/api/sales-invoices", "shopee-inv-1", "notes", obj{
				"branchId":    jkt,
				"customerId":  shopeeCust,
				"docDate":     day(1),
				"postingDate": day(1),
				"dueDate":     day(1),
				"lines": []obj{{
					"itemId":      shopeeItem,
					"description": "Penjualan melalui kanal Shopee",
					"uomId":       "uom-pcs",
					"qty":         "1",
					"unitPrice":   "500000",
				}},
			})
			invID := str(invDoc, "id")
			for _, row := range t.finance.list("/api/sales-invoices") {
				if str(row, "id") == invID {
					if str(row, "status") == "draft" {
						t.finance.send("POST", "/api/sales-invoices/"+invID+"/post", obj{"version": row["version"]}, "seed-post-shopee-inv-"+invID)
						for _, r2 := range t.finance.list("/api/sales-invoices") {
							if str(r2, "id") == invID {
								invoice = r2
								break
							}
						}
					} else {
						invoice = row
					}
					break
				}
			}
		}
		if invoice == nil {
			return
		}
		amounts := obj{"grossAmount": "500000", "feeAmount": "25000", "shippingAmount": "0", "taxAmount": "0", "pph22Amount": "2500"}
		line := obj{"orderRef": str(invoice, "docNumber"), "orderDate": day(1), "netAmount": "472500"}
		body := obj{"branchId": jkt, "customerId": shopeeCust, "platform": "Shopee", "period": day(0)[:7],
			"payoutDate": day(0), "bankAccountId": m.banks[jkt+":bank"], "netPayout": "472500", "notes": "Pencairan minggu ini"}
		for key, value := range amounts {
			body[key], line[key] = value, value
		}
		body["lines"] = []obj{line}
		id := t.finance.ensureBy("/api/marketplace-settlements", func(row obj) bool { return str(row, "platform") == "Shopee" }, body)
		for _, row := range t.finance.list("/api/marketplace-settlements") {
			if str(row, "id") == id && str(row, "status") == "draft" {
				t.finance.send("POST", "/api/marketplace-settlements/"+id+"/reconcile", obj{"version": row["version"]}, "seed-reconcile-"+id)
			}
		}
	})

}
