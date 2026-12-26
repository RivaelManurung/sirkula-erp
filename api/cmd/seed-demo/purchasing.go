package main

import (
	"fmt"
	"strings"
)

type buyLine struct {
	sku   string
	qty   int
	taxed bool
}

type poScenario struct {
	key      string
	supplier int
	month    int
	dom      int
	branch   int
	buys     []buyLine
	received int // 0..100
	billed   bool
	paid     int // 0..100
	returned int // qty of first line
	cancelPO bool
	draftPO  bool
}

var poScenarios = []poScenario{
	// Q1
	{"jan-paid", 0, 1, 12, 0, []buyLine{{"MKN-001", 240, true}, {"MKN-002", 240, true}}, 100, true, 100, 0, false, false},
	{"feb-paid", 1, 2, 10, 0, []buyLine{{"MNM-003", 960, true}, {"MNM-001", 480, true}}, 100, true, 100, 0, false, false},
	{"mar-sby", 2, 3, 14, 1, []buyLine{{"KBR-001", 120, true}, {"KBR-002", 120, true}}, 100, true, 100, 0, false, false},
	// Q2
	{"apr-paid", 3, 4, 11, 0, []buyLine{{"PRW-001", 96, true}, {"PRW-002", 144, true}}, 100, true, 100, 0, false, false},
	{"may-raw", 6, 5, 16, 0, []buyLine{{"BHP-001", 60, false}, {"BHP-002", 50, false}, {"BHP-003", 300, false}}, 100, true, 100, 0, false, false},
	{"jun-ret", 5, 6, 12, 0, []buyLine{{"ATK-001", 200, false}, {"ATK-002", 400, false}}, 100, true, 50, 20, false, false},
	// Q3
	{"jul-overdue", 4, 7, 15, 0, []buyLine{{"ELK-001", 4, true}, {"ELK-002", 2, true}}, 100, true, 0, 0, false, false},
	{"aug-partial", 1, 5, 18, 0, []buyLine{{"MNM-002", 120, true}, {"MNM-004", 180, true}}, 60, true, 50, 0, false, false},
	{"sep-sby", 0, 9, 10, 1, []buyLine{{"MKN-003", 600, true}, {"MKN-004", 80, true}}, 100, true, 0, 0, false, false},
	// Q4
	{"oct-unbilled", 2, 10, 14, 0, []buyLine{{"KBR-003", 120, true}, {"KBR-004", 100, true}}, 100, false, 0, 0, false, false},
	{"nov-open", 3, 11, 20, 0, []buyLine{{"PRW-003", 96, true}, {"PRW-002", 120, true}}, 0, false, 0, 0, false, false},
	{"dec-cancel", 5, 12, 5, 0, []buyLine{{"ATK-001", 50, false}}, 0, false, 0, 0, true, false},
	{"dec-draft", 1, 12, 18, 0, []buyLine{{"MNM-001", 240, true}}, 0, false, 0, 0, false, true},
}

func seedPurchasing(t team, m masters) {
	t.admin.module("purchasing")
	branch0 := m.branches[0]

	// Terms template (DOC-09)
	t.admin.run("terms-templates", func() {
		t.admin.ensure("/api/terms-templates", "code", "TPL-BELI-STD", obj{
			"name":    "Syarat Standar Pembelian",
			"content": "1. Barang dikirim sesuai spesifikasi dan jadwal.\n2. Kemasan wajib utuh.\n3. Pembayaran sesuai termin setelah tagihan lengkap diterima.",
			"active":  true,
		})
	})

	// Purchase requests: posted, submitted, draft
	t.buyer.run("purchase-requests", func() {
		t.buyer.post("/api/purchase-requests", "pr-posted", "notes", obj{
			"branchId": branch0, "docDate": monthDay(10, 5), "neededDate": monthDay(10, 20),
			"notes": "Restok minuman musim ramai",
			"lines": []obj{{"itemId": m.items["MNM-004"], "uomId": "uom-pcs", "qty": "240"}},
		})
		prSub := t.buyer.document("/api/purchase-requests", "pr-submitted", "notes", obj{
			"branchId": m.branches[1], "docDate": monthDay(12, 2), "neededDate": later(10),
			"notes": "Restok perawatan diri cabang Surabaya",
			"lines": []obj{{"itemId": m.items["PRW-003"], "uomId": "uom-pcs", "qty": "60"}},
		})
		t.buyer.transition("/api/purchase-requests", prSub, "draft", "submit")
		t.buyer.document("/api/purchase-requests", "pr-draft", "notes", obj{
			"branchId": branch0, "docDate": day(0), "neededDate": later(14),
			"notes": "Rencana pembelian perlengkapan kemas",
			"lines": []obj{{"itemId": m.items["ATK-002"], "uomId": "uom-pcs", "qty": "300"}},
		})
	})

	// RFQ & comparison (PUR-09)
	t.buyer.run("rfq", func() {
		rfq := t.buyer.document("/api/rfqs", "rfq-biskuit", "notes", obj{
			"branchId": branch0, "docDate": monthDay(11, 10), "dueDate": monthDay(11, 20),
			"notes": "Permintaan penawaran biskuit dan wafer Q1 2027",
			"lines": []obj{
				{"itemId": m.items["MKN-001"], "uomId": "uom-pcs", "qty": "480"},
				{"itemId": m.items["MKN-002"], "uomId": "uom-pcs", "qty": "360"},
			},
			"vendorIds": []string{m.suppliers[0], m.suppliers[1]},
		})
		if str(rfq, "status") == "draft" {
			t.buyer.transition("/api/rfqs", rfq, "draft", "send")
		}
		rfqID := str(rfq, "id")
		if len(lines(rfq)) >= 2 {
			t.buyer.run("rfq-quotes", func() {
				t.buyer.send("POST", "/api/rfqs/"+rfqID+"/quotes", obj{
					"vendorId":     m.suppliers[0],
					"leadTimeDays": 5,
					"notes":        "Harga prinsipal Arunika",
					"lines": []obj{
						{"rfqLineId": str(lines(rfq)[0], "id"), "unitPrice": "7300"},
						{"rfqLineId": str(lines(rfq)[1], "id"), "unitPrice": "6050"},
					},
				}, "")
				t.buyer.send("POST", "/api/rfqs/"+rfqID+"/quotes", obj{
					"vendorId":     m.suppliers[1],
					"leadTimeDays": 7,
					"notes":        "Penawaran pembanding",
					"lines": []obj{
						{"rfqLineId": str(lines(rfq)[0], "id"), "unitPrice": "7550"},
						{"rfqLineId": str(lines(rfq)[1], "id"), "unitPrice": "6200"},
					},
				}, "")
			})
		}
	})

	// Full PO -> GR -> Bill -> Payment -> Return lifecycle across 12 months
	var firstReceiptID string
	var secondBill obj
	for _, s := range poScenarios {
		t.buyer.run("po-"+s.key, func() {
			branch := m.branches[s.branch]
			wh := m.warehouses[branch]
			bank := m.banks[branch+":bank"]
			supplier := m.suppliers[s.supplier]
			poDate := monthDay(s.month, s.dom)

			var orderLines []obj
			for _, b := range s.buys {
				line := obj{
					"itemId":    m.items[b.sku],
					"uomId":     findUom(b.sku),
					"qty":       fmt.Sprint(b.qty),
					"unitPrice": fmt.Sprint(costOf(b.sku)),
				}
				if b.taxed {
					line["taxCodeId"] = "tax-ppn-umum"
				}
				orderLines = append(orderLines, line)
			}
			po := t.buyer.document("/api/purchase-orders", "po-"+s.key, "notes", datedStr(poDate, obj{
				"branchId":      branch,
				"vendorId":      supplier,
				"paymentTermId": "term-net30",
				"warehouseId":   wh,
				"lines":         orderLines,
			}))
			if s.draftPO {
				return
			}
			if s.cancelPO {
				t.buyer.transitionWith("/api/purchase-orders", po, "draft", "cancel", obj{"reason": "Pesanan dibatalkan karena revisi kebutuhan"})
				return
			}
			po = t.buyer.transition("/api/purchase-orders", po, "draft", "post")
			if s.received == 0 {
				return
			}

			grDate := monthDay(s.month, s.dom+2)
			var receiptLines []obj
			for i, l := range lines(po) {
				b := s.buys[i]
				qty := b.qty * s.received / 100
				line := obj{"poLineId": str(l, "id"), "qtyReceived": fmt.Sprint(qty)}
				if alloc := allocationsFor(b.sku, s.key, qty); alloc != nil {
					line["allocations"] = alloc
				}
				receiptLines = append(receiptLines, line)
			}
			receipt := t.warehouse.post("/api/goods-receipts", "gr-"+s.key, "notes", datedStr(grDate, obj{
				"branchId":    branch,
				"vendorId":    supplier,
				"poId":        str(po, "id"),
				"warehouseId": wh,
				"lines":       receiptLines,
			}))
			if firstReceiptID == "" && s.key == "jan-paid" {
				firstReceiptID = str(receipt, "id")
			}
			if !s.billed {
				return
			}

			billDate := monthDay(s.month, s.dom+3)
			var billLines []obj
			for i, l := range lines(receipt) {
				b := s.buys[i]
				line := obj{
					"itemId":        m.items[b.sku],
					"uomId":         findUom(b.sku),
					"qty":           fmt.Sprint(b.qty * s.received / 100),
					"unitPrice":     fmt.Sprint(costOf(b.sku)),
					"poLineId":      str(lines(po)[i], "id"),
					"receiptLineId": str(l, "id"),
				}
				if b.taxed {
					line["taxCodeId"] = "tax-ppn-umum"
				}
				billLines = append(billLines, line)
			}
			bill := t.finance.post("/api/vendor-bills", "bill-"+s.key, "notes", datedStr(billDate, obj{
				"branchId":      branch,
				"vendorId":      supplier,
				"vendorBillNo":  "INV-" + strings.ToUpper(s.key),
				"poId":          str(po, "id"),
				"paymentTermId": "term-net30",
				"lines":         billLines,
			}))
			if s.key == "sep-sby" {
				secondBill = bill
			}

			if s.paid > 0 {
				total := str(bill, "amountPayable")
				if decPos(total) {
					amount := pctOf(total, int64(s.paid))
					payDate := monthDay(s.month, s.dom+5)
					t.finance.post("/api/payments", "pay-"+s.key, "notes", datedStr(payDate, obj{
						"branchId":      branch,
						"vendorId":      supplier,
						"kind":          "payment",
						"bankAccountId": bank,
						"amount":        amount,
						"allocations":   []obj{{"billId": str(bill, "id"), "amount": amount}},
					}))
				}
			}

			if s.returned > 0 {
				retDate := monthDay(s.month, s.dom+6)
				t.finance.post("/api/purchase-returns", "return-"+s.key, "notes", datedStr(retDate, obj{
					"receiptId": str(receipt, "id"),
					"reason":    "Kemasan rusak saat pengiriman",
					"lines":     []obj{{"receiptLineId": str(lines(receipt)[0], "id"), "qty": fmt.Sprint(s.returned)}},
				}))
			}
		})
	}

	// Draft debit note (PUR-19)
	if str(secondBill, "id") != "" {
		t.finance.run("debit-note", func() {
			dn := t.finance.document("/api/debit-notes", "dn-sep-sby", "notes", datedStr(monthDay(9, 20), obj{
				"branchId": m.branches[1],
				"vendorId": m.suppliers[0],
				"billId":   str(secondBill, "id"),
				"reason":   "Koreksi harga diskon volume Q3",
				"lines": []obj{
					{"description": "Potongan harga volume MKN-003", "qty": "1", "unitPrice": "120000", "accountId": m.accounts["5-1000"]},
				},
			}))
			t.finance.transition("/api/debit-notes", dn, "draft", "post")
		})
	}

	// Landed cost (PUR-12)
	if firstReceiptID != "" {
		t.finance.run("landed-cost", func() {
			expAcc := firstExistingAccount(m.accounts, "5-2300", "5-2200", "5-1000")
			lc := t.finance.document("/api/landed-costs", "lc-jan-paid", "notes", datedStr(monthDay(1, 16), obj{
				"branchId":         branch0,
				"allocationMethod": "value",
				"receiptIds":       []string{firstReceiptID},
				"charges": []obj{
					{"description": "Ongkos kirim ekspedisi", "amount": "450000", "expenseAccountId": expAcc},
				},
			}))
			t.finance.transition("/api/landed-costs", lc, "draft", "post")
		})
	}

	// Vendor advance payment (FIN-06)
	t.finance.run("vendor-advance", func() {
		t.finance.post("/api/payments", "pay-advance-sup1", "notes", datedStr(monthDay(12, 1), obj{
			"branchId":      branch0,
			"vendorId":      m.suppliers[0],
			"kind":          "advance",
			"bankAccountId": m.banks[branch0+":bank"],
			"amount":        "5000000",
			"notes":         "Uang muka pesanan awal tahun 2027",
		}))
	})
}

// seedPendingApproval leaves one large PO waiting in the approval inbox (APR-01, APR-02).
func seedPendingApproval(t team, m masters) {
	t.admin.module("approvals")
	t.admin.run("approval-rule", func() {
		hasRule := false
		for _, r := range t.admin.list("/api/approval-rules?docType=purchase_order") {
			hasRule = hasRule || str(r, "docType") == "purchase_order"
		}
		if !hasRule {
			t.admin.send("POST", "/api/approval-rules", obj{
				"docType":   "purchase_order",
				"minAmount": "50000000",
				"roleId":    "role-pemilik",
			}, "")
			t.admin.bump(1)
		}
	})
	t.buyer.run("po-pending-approval", func() {
		po := t.buyer.document("/api/purchase-orders", "po-approval", "notes", dated(0, obj{
			"branchId":      m.branches[0],
			"vendorId":      m.suppliers[4],
			"paymentTermId": "term-net30",
			"warehouseId":   m.warehouses[m.branches[0]],
			"lines":         []obj{{"itemId": m.items["ELK-002"], "uomId": "uom-pcs", "qty": "120", "unitPrice": "540000", "taxCodeId": "tax-ppn-umum"}},
		}))
		t.buyer.transition("/api/purchase-orders", po, "draft", "submit")
	})

	// Approval delegation (APR-05)
	t.owner.run("approval-delegation", func() {
		var fromUserID, toUserID string
		for _, u := range t.owner.list("/api/approval-delegations/user-options") {
			em := str(u, "email")
			nm := str(u, "name")
			if strings.Contains(em, "owner") || strings.Contains(nm, "Hendra") {
				fromUserID = str(u, "id")
			}
			if strings.Contains(em, "sales.manager") || strings.Contains(nm, "Tono") {
				toUserID = str(u, "id")
			}
		}
		if fromUserID != "" && toUserID != "" {
			t.owner.ensureBy("/api/approval-delegations", func(row obj) bool {
				return str(row, "delegatorId") == fromUserID && str(row, "delegateId") == toUserID
			}, obj{
				"delegatorId": fromUserID,
				"delegateId":  toUserID,
				"startDate":   day(0),
				"endDate":     later(7),
				"reason":      "Perjalanan dinas akhir tahun",
			})
		}
	})
}
