package main

import (
	"fmt"
	"math/big"
)

type sellLine struct {
	sku   string
	qty   int
	taxed bool
}

type soScenario struct {
	key       string
	customer  int
	month     int
	dom       int
	sells     []sellLine
	delivered int // 0..100
	invoiced  bool
	paid      int // 0..100
	returned  int // qty of first line returned
	cancelSO  bool
	draftSO   bool
}

var soScenarios = []soScenario{
	// Q1
	{"feb-paid", 0, 2, 14, []sellLine{{"MKN-001", 48, true}, {"MKN-002", 48, true}}, 100, true, 100, 0, false, false},
	{"mar-sby", 1, 3, 18, []sellLine{{"MNM-003", 120, true}, {"MNM-001", 60, true}}, 100, true, 100, 0, false, false},
	// Q2
	{"apr-paid", 2, 4, 15, []sellLine{{"KBR-001", 24, true}, {"KBR-002", 24, true}}, 100, true, 100, 0, false, false},
	{"may-partial-pay", 3, 5, 20, []sellLine{{"PRW-001", 18, true}, {"PRW-002", 36, true}}, 100, true, 50, 0, false, false},
	{"jun-overdue", 4, 6, 15, []sellLine{{"MKN-003", 100, true}, {"MNM-002", 24, true}}, 100, true, 0, 0, false, false},
	// Q3
	{"jul-ret", 5, 7, 16, []sellLine{{"KBR-004", 20, false}, {"ATK-001", 30, false}}, 100, true, 100, 2, false, false},
	{"aug-partial-dlv", 6, 8, 22, []sellLine{{"MNM-004", 40, true}, {"MKN-004", 20, true}}, 50, true, 0, 0, false, false},
	{"sep-uninv", 7, 9, 14, []sellLine{{"KBR-003", 24, true}, {"PRW-003", 10, true}}, 100, false, 0, 0, false, false},
	// Q4
	{"oct-overdue", 8, 10, 12, []sellLine{{"MKN-001", 36, true}, {"MNM-003", 96, true}}, 100, true, 0, 0, false, false},
	{"nov-open", 9, 11, 18, []sellLine{{"MNM-001", 48, true}, {"MKN-002", 36, true}}, 0, false, 0, 0, false, false},
	{"dec-cancel", 10, 12, 6, []sellLine{{"ATK-002", 40, false}}, 0, false, 0, 0, true, false},
	{"dec-draft", 11, 12, 16, []sellLine{{"MKN-001", 24, true}, {"MKN-003", 80, true}}, 0, false, 0, 0, false, true},
}

func seedSales(t team, m masters) {
	t.sales.module("sales")

	// Quotations (SAL-01)
	t.sales.run("quotations", func() {
		q1 := t.sales.document("/api/quotations", "qt-converted", "notes", obj{
			"branchId":   m.branches[0],
			"customerId": m.customers[0],
			"docDate":    monthDay(1, 28),
			"validUntil": monthDay(2, 28),
			"lines": []obj{
				{"itemId": m.items["MKN-001"], "uomId": "uom-pcs", "qty": "48", "unitPrice": fmt.Sprint(priceOf("MKN-001")), "taxCodeId": "tax-ppn-umum"},
				{"itemId": m.items["MKN-002"], "uomId": "uom-pcs", "qty": "48", "unitPrice": fmt.Sprint(priceOf("MKN-002")), "taxCodeId": "tax-ppn-umum"},
			},
		})
		t.sales.transition("/api/quotations", q1, "draft", "post")

		t.sales.document("/api/quotations", "qt-draft", "notes", obj{
			"branchId":   m.branches[1],
			"customerId": m.customers[1],
			"docDate":    day(3),
			"validUntil": later(27),
			"lines": []obj{
				{"itemId": m.items["MNM-003"], "uomId": "uom-pcs", "qty": "240", "unitPrice": fmt.Sprint(priceOf("MNM-003")), "taxCodeId": "tax-ppn-umum"},
			},
		})
	})

	// Full SO -> Delivery -> Invoice -> Receipt -> Return lifecycle
	var overdueInvoice obj
	var deliveredDN obj
	var firstCustomerInv obj
	for _, s := range soScenarios {
		t.sales.run("so-"+s.key, func() {
			cust := m.customers[s.customer]
			branch := m.customerBranch[cust]
			wh := m.warehouses[branch]
			bank := m.banks[branch+":bank"]
			soDate := monthDay(s.month, s.dom)

			var orderLines []obj
			for _, l := range s.sells {
				line := obj{
					"itemId": m.items[l.sku],
					// Tanpa gudang per baris, pesanan tidak mereservasi stok.
					"warehouseId": wh,
					"uomId":       findUom(l.sku),
					"qty":         fmt.Sprint(l.qty),
					"unitPrice":   fmt.Sprint(priceOf(l.sku)),
				}
				if l.taxed {
					line["taxCodeId"] = "tax-ppn-umum"
				}
				orderLines = append(orderLines, line)
			}
			so := t.sales.document("/api/sales-orders", "so-"+s.key, "notes", datedStr(soDate, obj{
				"branchId":      branch,
				"customerId":    cust,
				"paymentTermId": "term-net30",
				"warehouseId":   wh,
				"lines":         orderLines,
			}))
			if s.draftSO {
				return
			}
			if s.cancelSO {
				t.salesManager.transitionWith("/api/sales-orders", so, "draft", "cancel", obj{"reason": "Dibatalkan atas permintaan pelanggan"})
				return
			}
			so = t.salesManager.transition("/api/sales-orders", so, "draft", "post")
			if s.delivered == 0 {
				return
			}

			dnDate := monthDay(s.month, s.dom+2)
			var dnLines []obj
			for i, l := range lines(so) {
				sl := s.sells[i]
				qty := sl.qty * s.delivered / 100
				dl := obj{
					"salesOrderLineId": str(l, "id"),
					"itemId":           m.items[sl.sku],
					"warehouseId":      wh,
					"uomId":            findUom(sl.sku),
					"qty":              fmt.Sprint(qty),
				}
				if p, ok := findProduct(sl.sku); ok && p.batch {
					if bi := pickBatch(t.warehouse, m.items[sl.sku], wh, qty); bi != "" {
						dl["allocations"] = []obj{{"batchId": bi, "baseQty": fmt.Sprint(qty)}}
					}
				}
				dnLines = append(dnLines, dl)
			}
			dn := t.warehouse.post("/api/delivery-notes", "dn-"+s.key, "notes", datedStr(dnDate, obj{
				"branchId":     branch,
				"customerId":   cust,
				"salesOrderId": str(so, "id"),
				"warehouseId":  wh,
				"lines":        dnLines,
			}))
			if s.key == "sep-uninv" {
				deliveredDN = dn
			}
			if !s.invoiced {
				return
			}

			invDate := monthDay(s.month, s.dom+3)
			var invLines []obj
			for i, l := range lines(dn) {
				sl := s.sells[i]
				qty := sl.qty * s.delivered / 100
				line := obj{
					"itemId":             m.items[sl.sku],
					"uomId":              findUom(sl.sku),
					"qty":                fmt.Sprint(qty),
					"unitPrice":          fmt.Sprint(priceOf(sl.sku)),
					"salesOrderLineId":   str(lines(so)[i], "id"),
					"deliveryNoteLineId": str(l, "id"),
				}
				if sl.taxed {
					line["taxCodeId"] = "tax-ppn-umum"
				}
				invLines = append(invLines, line)
			}
			inv := t.finance.post("/api/sales-invoices", "si-"+s.key, "notes", datedStr(invDate, obj{
				"branchId":       branch,
				"customerId":     cust,
				"salesOrderId":   str(so, "id"),
				"deliveryNoteId": str(dn, "id"),
				"paymentTermId":  "term-net30",
				"lines":          invLines,
			}))
			if s.key == "jun-overdue" {
				overdueInvoice = inv
			}
			if s.key == "feb-paid" {
				firstCustomerInv = inv
			}

			if s.paid > 0 {
				total := str(inv, "grandTotal")
				if total == "" {
					total = str(inv, "amountDue")
				}
				if decPos(total) {
					amount := pctOf(total, int64(s.paid))
					rcptDate := monthDay(s.month, s.dom+5)
					t.finance.post("/api/customer-receipts", "rcpt-"+s.key, "notes", datedStr(rcptDate, obj{
						"branchId":      branch,
						"customerId":    cust,
						"kind":          "receipt",
						"bankAccountId": bank,
						"amount":        amount,
						"allocations":   []obj{{"invoiceId": str(inv, "id"), "amount": amount}},
					}))
				}
			}

			if s.returned > 0 {
				retDate := monthDay(s.month, s.dom+6)
				t.warehouse.post("/api/sales-returns", "sret-"+s.key, "notes", datedStr(retDate, obj{
					"branchId":       branch,
					"customerId":     cust,
					"deliveryNoteId": str(dn, "id"),
					"warehouseId":    m.quarantineWH[branch],
					"reason":         "Barang penyok saat diterima pelanggan",
					"lines":          []obj{{"deliveryNoteLineId": str(lines(dn)[0], "id"), "qty": fmt.Sprint(s.returned)}},
				}))
			}
		})
	}

	// Customer advance receipt (FIN-06)
	t.finance.run("customer-advance", func() {
		cust := m.customers[10]
		branch := m.customerBranch[cust]
		t.finance.post("/api/customer-receipts", "rcpt-advance-cus11", "notes", datedStr(monthDay(12, 3), obj{
			"branchId":      branch,
			"customerId":    cust,
			"kind":          "advance",
			"bankAccountId": m.banks[branch+":bank"],
			"amount":        "3000000",
			"notes":         "Uang muka pesanan grosir Januari 2027",
		}))
	})

	// Credit note (SAL-25)
	if str(overdueInvoice, "id") != "" {
		t.finance.run("credit-note", func() {
			cn := t.finance.document("/api/credit-notes", "cn-jun-disc", "notes", datedStr(monthDay(6, 28), obj{
				"branchId":   m.customerBranch[m.customers[4]],
				"customerId": m.customers[4],
				"invoiceId":  str(overdueInvoice, "id"),
				"direction":  "credit",
				"kind":       "price_adjustment",
				"reason":     "Koreksi harga promo grosir",
				"lines": []obj{
					{"description": "Potongan harga MKN-003", "qty": "1", "unitPrice": "80000", "accountId": account(m.accounts, "4-1000")},
				},
			}))
			wasDraft := str(cn, "status") == "draft"
			cn = t.finance.transition("/api/credit-notes", cn, "draft", "post")
			if wasDraft {
				// Allocate credit note to the overdue invoice so open-item stays non-negative (INV-T16).
				t.finance.run("credit-note-allocate", func() {
					t.finance.send("POST", "/api/credit-notes/"+str(cn, "id")+"/allocate", obj{
						"version":     cn["version"],
						"postingDate": monthDay(6, 29),
						"allocations": []obj{{"invoiceId": str(overdueInvoice, "id"), "amount": "80000"}},
					}, "seed-cn-alloc-"+str(cn, "id"))
				})
			}
		})
	}

	// Collections: reminder & promise to pay (SAL-19)
	if str(overdueInvoice, "id") != "" {
		t.finance.run("collections", func() {
			invID := str(overdueInvoice, "id")
			t.finance.ensureBy("/api/collections/reminders", func(row obj) bool {
				return str(row, "invoiceId") == invID
			}, obj{
				"invoiceId": invID,
				"channel":   "email",
				"stage":     1,
				"notes":     "Pengingat jatuh tempo tahap 1",
			})
			promAmt := str(overdueInvoice, "amountDue")
			if !decPos(promAmt) {
				promAmt = str(overdueInvoice, "grandTotal")
			}
			if !decPos(promAmt) {
				promAmt = "250000"
			}
			t.finance.ensureBy("/api/collections/promises", func(row obj) bool {
				return str(row, "invoiceId") == invID
			}, obj{
				"invoiceId":      invID,
				"promisedDate":   later(5),
				"promisedAmount": promAmt,
				"notes":          "Janji bayar awal bulan depan",
			})
		})
	}

	// Pick list & shipment (SAL-17, SAL-18)
	if str(deliveredDN, "id") != "" {
		t.warehouse.run("pick-list-and-shipment", func() {
			dnID := str(deliveredDN, "id")
			var plLines []obj
			for _, dl := range lines(deliveredDN) {
				plLines = append(plLines, obj{
					"itemId":       str(dl, "itemId"),
					"uomId":        str(dl, "uomId"),
					"requestedQty": str(dl, "qty"),
				})
			}
			// Respons daftar ambil tidak memuat surat jalan, jadi dicocokkan lewat cabang dan catatan.
			t.warehouse.ensureBy("/api/pick-lists", func(row obj) bool {
				return str(row, "branchId") == m.branches[1] && str(row, "notes") == "Daftar ambil pesanan koperasi"
			}, obj{
				"branchId":       m.branches[1],
				"deliveryNoteId": dnID,
				"warehouseId":    m.warehouses[m.branches[1]],
				"notes":          "Daftar ambil pesanan koperasi",
				"lines":          plLines,
			})
			sh := t.warehouse.ensureBy("/api/shipments", func(row obj) bool {
				return str(row, "deliveryNoteId") == dnID
			}, obj{
				"branchId":       m.branches[1],
				"deliveryNoteId": dnID,
				"carrier":        "Armada Internal",
				"driverName":     "Slamet Riyadi",
				"vehicleNo":      "L 8821 AB",
				"trackingNo":     "SRK-SBY-20260914",
				"notes":          "Pengiriman ke Malang",
			})
			if sh != "" {
				// Leave shipment ready for tracking view
				_ = sh
			}
		})
	}

	// Withholding tax slip from customer (TAX-04)
	if str(firstCustomerInv, "id") != "" {
		t.finance.run("withholding-slip", func() {
			invID := str(firstCustomerInv, "id")
			t.finance.ensureBy("/api/tax-withholding-slips", func(row obj) bool {
				return str(row, "slipNumber") == "BP-PPH23-2026-001"
			}, obj{
				"branchId":   m.branches[0],
				"partyId":    m.customers[0],
				"invoiceId":  invID,
				"slipNumber": "BP-PPH23-2026-001",
				"slipDate":   monthDay(2, 25),
				"baseAmount": "1250000",
				"taxAmount":  "25000",
				"notes":      "Bukti potong PPh 23 pelanggan",
			})
		})
	}

	// Drop-ship (SAL-15)
	t.sales.run("drop-ship", func() {
		t.sales.document("/api/drop-ships", "ds-1", "notes", obj{
			"branchId":    m.branches[0],
			"customerId":  m.customers[13],
			"vendorId":    m.suppliers[4],
			"docDate":     day(4),
			"shipAddress": "Jl. Dago No. 88, Bandung",
			"lines": []obj{
				{"itemId": m.items["ELK-003"], "uomId": "uom-pcs", "qty": "2", "costPrice": "465000", "salePrice": "635000"},
			},
		})
	})

	// Marketplace settlement (SAL-20)
	if str(firstCustomerInv, "id") != "" {
		t.finance.run("marketplace-settlement", func() {
			invAmt := str(firstCustomerInv, "grandTotal")
			if !decPos(invAmt) {
				invAmt = str(firstCustomerInv, "totalAmount")
			}
			if !decPos(invAmt) {
				return
			}
			t.finance.ensureBy("/api/marketplace-settlements", func(row obj) bool {
				return str(row, "platform") == "Tokopedia" && str(row, "period") == "2026-11"
			}, obj{
				"branchId":        m.branches[0],
				"customerId":      m.customers[0],
				"platform":        "Tokopedia",
				"period":          "2026-11",
				"payoutDate":      monthDay(11, 28),
				"bankAccountId":   m.banks[m.branches[0]+":bank"],
				"grossAmount":     invAmt,
				"feeAmount":       "0",
				"shippingAmount":  "0",
				"taxAmount":       "0",
				"pph22Amount":     "0",
				"pph22BaseAmount": "0",
				"netPayout":       invAmt,
				"notes":           "Pencairan penjualan marketplace bulan November",
				"lines": []obj{{
					"invoiceId":   str(firstCustomerInv, "id"),
					"orderRef":    "TKPD-2026-1101",
					"orderDate":   monthDay(11, 15),
					"grossAmount": invAmt,
					"feeAmount":   "0",
					"netAmount":   invAmt,
				}},
			})
		})
	}

	// POS sessions & sales (POS-01..07)
	t.cashier.run("pos", func() {
		sess := t.cashier.document("/api/pos/sessions", "pos-sess-1", "notes", obj{
			"branchId":      m.branches[0],
			"warehouseId":   m.warehouses[m.branches[0]],
			"cashAccountId": account(m.accounts, "1-1100"),
			"openingFloat":  "500000",
			"notes":         "Shift pagi kasir Jakarta",
		})
		sessID := str(sess, "id")
		if sessID != "" {
			sale := t.cashier.document("/api/pos/sales", "pos-sale-1", "notes", obj{
				"sessionId":   sessID,
				"branchId":    m.branches[0],
				"warehouseId": m.warehouses[m.branches[0]],
				"customerId":  m.customers[0],
				"lines": []obj{
					{"itemId": m.items["KBR-004"], "uomId": "uom-pcs", "qty": "2", "unitPrice": fmt.Sprint(priceOf("KBR-004"))},
					{"itemId": m.items["ATK-001"], "uomId": "uom-pcs", "qty": "1", "unitPrice": fmt.Sprint(priceOf("ATK-001"))},
				},
				"payments": []obj{
					{"method": "cash", "amount": "61500"},
				},
				"notes": "Transaksi tunai kasir pagi",
			})
			t.cashier.transition("/api/pos/sales", sale, "draft", "post")
		}
	})
}

func pickBatch(c *client, itemID, warehouseID string, needed int) string {
	rows, err := c.tryList("/api/inventory/batches?itemId=" + itemID + "&warehouseId=" + warehouseID)
	if err != nil {
		return ""
	}
	for _, b := range rows {
		if str(b, "qualityStatus") != "tersedia" {
			continue
		}
		q, ok := new(big.Rat).SetString(str(b, "qty"))
		if ok && q.Cmp(big.NewRat(int64(needed), 1)) >= 0 {
			return str(b, "id")
		}
	}
	return ""
}
