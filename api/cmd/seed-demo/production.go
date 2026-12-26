package main

func seedProduction(t team, m masters) {
	p := t.production
	p.module("production")

	// Work centers (MFG-03)
	var wcID string
	p.run("work-centers", func() {
		wcID = p.ensure("/api/mfg/work-centers", "code", "WC-ROAST-01", obj{
			"name":             "Mesin Pengaduk & Pengemas Kopi",
			"branchId":         m.branches[0],
			"laborRatePerHour": "125000",
			"active":           true,
		})
		p.ensure("/api/mfg/work-centers", "code", "WC-PACK-01", obj{
			"name":             "Lini Pengemasan & Segel Foil",
			"branchId":         m.branches[0],
			"laborRatePerHour": "85000",
			"active":           true,
		})
	})

	// Routing (MFG-03)
	var routingID string
	p.run("routings", func() {
		if wcID == "" {
			return
		}
		routingID = p.ensure("/api/mfg/routings", "code", "RT-KOPI-250", obj{
			"name":     "Proses Racik & Kemas Kopi Sachet 250 g",
			"branchId": m.branches[0],
			"operations": []obj{
				{"sequence": 10, "operationName": "Pencampuran kopi & gula aren", "workCenterId": wcID, "stdHours": "0.5"},
				{"sequence": 20, "operationName": "Pengisian & segel pouch", "workCenterId": wcID, "stdHours": "0.5"},
			},
		})
	})

	// BOM (MFG-01)
	var bomID string
	p.run("boms", func() {
		bomID = p.ensure("/api/mfg/boms", "code", "BOM-PRD-001", obj{
			"branchId":  m.branches[0],
			"itemId":    m.items["PRD-001"],
			"uomId":     "uom-pcs",
			"outputQty": "20",
			"isDefault": true,
			"routingId": routingID, // operasi perintah kerja disalin dari rute di BOM
			"lines": []obj{
				{"itemId": m.items["BHP-001"], "uomId": "uom-kg", "qty": "3", "scrapPct": "0"},
				{"itemId": m.items["BHP-002"], "uomId": "uom-kg", "qty": "2", "scrapPct": "0"},
				{"itemId": m.items["BHP-003"], "uomId": "uom-pcs", "qty": "20", "scrapPct": "2"},
			},
		})
	})

	// Demand forecast (INV-17)
	p.run("demand-forecasts", func() {
		p.ensureBy("/api/mfg/demand-forecasts", func(row obj) bool {
			return str(row, "itemId") == m.items["PRD-001"] && str(row, "period") == "2027-01"
		}, obj{
			"branchId":    m.branches[0],
			"itemId":      m.items["PRD-001"],
			"uomId":       "uom-pcs",
			"period":      "2027-01",
			"forecastQty": "200",
			"notes":       "Proyeksi permintaan awal tahun 2027",
		})
	})

	// Work orders (MFG-02, MFG-04)
	var woID string
	p.run("work-orders", func() {
		if bomID == "" {
			return
		}
		wo := p.document("/api/mfg/work-orders", "wo-kopi-1", "notes", obj{
			"branchId":          m.branches[0],
			"itemId":            m.items["PRD-001"],
			"bomId":             bomID,
			"routingId":         routingID,
			"sourceWarehouseId": m.warehouses[m.branches[0]],
			"targetWarehouseId": m.warehouses[m.branches[0]],
			"plannedQty":        "20",
			"plannedStartDate":  monthDay(7, 10),
			"plannedEndDate":    monthDay(7, 12),
			"notes":             "Produksi batch kopi sachet Q3",
		})
		woID = str(wo, "id")
		if str(wo, "status") == "draft" {
			p.transition("/api/mfg/work-orders", wo, "draft", "release")
		}

		// Second WO left in draft for UI testing
		p.document("/api/mfg/work-orders", "wo-kopi-draft", "notes", obj{
			"branchId":          m.branches[0],
			"itemId":            m.items["PRD-001"],
			"bomId":             bomID,
			"sourceWarehouseId": m.warehouses[m.branches[0]],
			"targetWarehouseId": m.warehouses[m.branches[0]],
			"plannedQty":        "40",
			"plannedStartDate":  later(5),
			"plannedEndDate":    later(8),
			"notes":             "Rencana produksi Januari 2027",
		})
	})

	// Job card (MFG-11), production output, and quality inspection (MFG-09, INV-16)
	if woID != "" {
		var woDetail obj
		if _, res, err := p.trySend("GET", "/api/mfg/work-orders/"+woID, nil, ""); err == nil {
			woDetail = record(res)
		}

		var opID string
		if ops, ok := woDetail["operations"].([]any); ok && len(ops) > 0 {
			if op, ok := ops[0].(map[string]any); ok {
				opID = str(op, "id")
			}
		}

		{
			if opID == "" {
				p.run("job-cards", func() { panic("perintah kerja tidak punya operasi") })
			}
			p.run("job-cards", func() {
				p.ensureBy("/api/mfg/job-cards", func(row obj) bool {
					return str(row, "workOrderId") == woID
				}, obj{
					"workOrderId":  woID,
					"operationId":  opID,
					"employeeName": "Darmawan Putra",
					"hours":        "1.5",
					"completedQty": "20",
					"scrapQty":     "0",
					"pendingQty":   "0",
					"postingDate":  monthDay(7, 11),
					"notes":        "Berjalan lancar sesuai standar",
				})
			})
		}

		var outputID string
		if outs, ok := woDetail["outputs"].([]any); ok && len(outs) > 0 {
			if out, ok := outs[0].(map[string]any); ok {
				outputID = str(out, "id")
			}
		}

		if outputID == "" {
			hasIssues := false
			if issues, ok := woDetail["issues"].([]any); ok && len(issues) > 0 {
				hasIssues = true
			}
			if !hasIssues {
				p.run("work-order-issues", func() {
					p.send("POST", "/api/mfg/work-orders/"+woID+"/issues", obj{
						"postingDate": monthDay(7, 10),
						"lines": []obj{
							{"itemId": m.items["BHP-001"], "qty": "3"},
							{"itemId": m.items["BHP-002"], "qty": "2"},
							{"itemId": m.items["BHP-003"], "qty": "20"},
						},
					}, "seed-wo-issue-"+woID)
				})
			}
			p.run("work-order-outputs", func() {
				res := record(p.send("POST", "/api/mfg/work-orders/"+woID+"/outputs", obj{
					"postingDate": monthDay(7, 12),
					"qty":         "20",
					"allocations": []obj{
						{
							"batchNo":    "PRD-001-WO1",
							"mfgDate":    monthDay(7, 12),
							"expiryDate": later(270),
							"baseQty":    "20",
						},
					},
				}, "seed-wo-output-"+woID))
				if len(res) > 0 {
					if outs, ok := res["outputs"].([]any); ok && len(outs) > 0 {
						if out, ok := outs[0].(map[string]any); ok {
							outputID = str(out, "id")
						}
					} else if id := str(res, "id"); id != "" && id != woID {
						outputID = id
					}
				}
			})
			if outputID == "" {
				if _, res, err := p.trySend("GET", "/api/mfg/work-orders/"+woID, nil, ""); err == nil {
					if outs, ok := record(res)["outputs"].([]any); ok && len(outs) > 0 {
						if out, ok := outs[0].(map[string]any); ok {
							outputID = str(out, "id")
						}
					}
				}
			}
		}

		if outputID != "" {
			p.run("quality-inspections", func() {
				p.ensureBy("/api/mfg/quality-inspections", func(row obj) bool {
					return str(row, "sourceType") == "production_output" && str(row, "sourceId") == outputID
				}, obj{
					"branchId":   m.branches[0],
					"itemId":     m.items["PRD-001"],
					"sourceType": "production_output",
					"sourceId":   outputID,
					"qty":        "20",
					"notes":      "Uji aroma, segel pouch, dan berat bersih lulus",
				})
			})
		}
	}

	// Subcontract order (MFG-08)
	p.run("subcontract-orders", func() {
		vwh := m.transitWH[m.branches[0]]
		if vwh == "" {
			vwh = m.warehouses[m.branches[0]]
		}
		p.document("/api/mfg/subcontract-orders", "subcon-1", "notes", obj{
			"branchId":          m.branches[0],
			"vendorId":          m.suppliers[5],
			"outputItemId":      m.items["PRD-001"],
			"outputUomId":       "uom-pcs",
			"plannedOutputQty":  "40",
			"serviceFee":        "350000",
			"sourceWarehouseId": m.warehouses[m.branches[0]],
			"vendorWarehouseId": vwh,
			"targetWarehouseId": m.warehouses[m.branches[0]],
			"docDate":           day(5),
			"notes":             "Maklon pengemasan karton display",
			"materials": []obj{
				{"itemId": m.items["BHP-003"], "uomId": "uom-pcs", "plannedQty": "40"},
			},
		})
	})
}
