package main

import (
	"fmt"
	"strings"
)

// seedOpeningStock posts initial stock on Jan 5 so transactions across the whole
// year never go negative and never trip backdated-ledger checks.
func (c *client) seedOpeningStock(m masters) {
	c.module("inventory-opening")
	openDate := monthDay(1, 5)
	for bi, branch := range m.branches {
		var rows []obj
		for i, p := range products {
			if p.itemType != "stock" || p.isTemplate {
				continue
			}
			qty := 120 + (i*23+bi*37)%240
			if p.serial {
				qty = 8
			}
			// Keep one item intentionally below minStock in SBY so Min Stock / Restock screens have data.
			if bi == 1 && p.sku == "PRW-003" {
				qty = 12
			}
			line := obj{
				"itemId":      m.items[p.sku],
				"warehouseId": m.warehouses[branch],
				"uomId":       p.baseUom,
				"qty":         fmt.Sprint(qty),
				"unitCost":    fmt.Sprint(p.cost),
			}
			switch {
			case p.serial:
				var alloc []obj
				for n := 1; n <= qty; n++ {
					alloc = append(alloc, obj{"serialNo": fmt.Sprintf("%s-%d%03d", p.sku, bi+1, n), "baseQty": "1"})
				}
				line["allocations"] = alloc
			case p.batch:
				// Some batches expire soon so expiry/FEFO screens have rich data.
				expiry := 180 + (i*31)%360
				if i%5 == 0 {
					expiry = 28 + i
				}
				line["allocations"] = []obj{{
					"batchNo":    fmt.Sprintf("%s-A%d", p.sku, bi+1),
					"expiryDate": later(expiry),
					"baseQty":    fmt.Sprint(qty),
				}}
			}
			rows = append(rows, line)
		}
		// Include stock for the two variant items.
		for vi, vid := range m.variants {
			rows = append(rows, obj{
				"itemId":      vid,
				"warehouseId": m.warehouses[branch],
				"uomId":       "uom-pcs",
				"qty":         fmt.Sprint(40 + bi*10 + vi*5),
				"unitCost":    "35000",
			})
		}
		c.post("/api/stock-openings", fmt.Sprintf("opening-%d", bi), "notes", datedStr(openDate, obj{
			"branchId": branch,
			"lines":    rows,
		}))
	}
}

func (c *client) seedWarehouseOps(t team, m masters) {
	c.module("inventory-ops")
	from := m.warehouses[m.branches[0]]
	to := m.warehouses[m.branches[1]]

	// Transfers: received, in-transit (dispatched), draft
	c.run("stock-transfers", func() {
		transfer := func(marker, sku string, qty int, d string) obj {
			doc := c.document("/api/stock-transfers", marker, "notes", datedStr(d, obj{
				"sourceWarehouseId": from,
				"destWarehouseId":   to,
				"lines":             []obj{{"itemId": m.items[sku], "uomId": findUom(sku), "qty": fmt.Sprint(qty)}},
			}))
			return doc
		}
		done := transfer("transfer-received", "KBR-004", 24, day(0))
		done = c.transition("/api/stock-transfers", done, "draft", "dispatch")
		if str(done, "status") == "dispatched" {
			c.send("POST", "/api/stock-transfers/"+str(done, "id")+"/receive", obj{
				"version":     done["version"],
				"postingDate": day(0),
				"lines":       []obj{{"lineId": str(lines(done)[0], "id"), "receivedBaseQty": "24"}},
			}, "seed-receive-"+str(done, "id"))
		}

		transit := transfer("transfer-transit", "ATK-002", 30, day(0))
		c.transition("/api/stock-transfers", transit, "draft", "dispatch")

		transfer("transfer-draft", "ATK-001", 12, day(0))
	})

	// Stock adjustments (posted + draft)
	c.run("stock-adjustments", func() {
		c.post("/api/stock-adjustments", "adjustment-damage", "notes", dated(0, obj{
			"branchId": m.branches[0],
			"reason":   "Barang rusak saat bongkar muat",
			"lines":    []obj{{"itemId": m.items["KBR-004"], "warehouseId": from, "uomId": "uom-pcs", "qtyDelta": "-3"}},
		}))
		c.document("/api/stock-adjustments", "adjustment-draft", "notes", dated(0, obj{
			"branchId": m.branches[1],
			"reason":   "Koreksi selisih hitung rak B",
			"lines":    []obj{{"itemId": m.items["ATK-001"], "warehouseId": to, "uomId": "uom-pcs", "qtyDelta": "2"}},
		}))
	})

	// Stock count / opname (INV-06)
	c.run("stock-counts", func() {
		balRows := c.list("/api/inventory/balances?warehouseId=" + from)
		var countQty string
		for _, b := range balRows {
			if str(b, "itemId") == m.items["ATK-002"] {
				countQty = str(b, "qty")
			}
		}
		if countQty == "" {
			countQty = "100"
		}
		sc := c.document("/api/stock-counts", "opname-jkt-1", "notes", dated(0, obj{
			"branchId":    m.branches[0],
			"warehouseId": from,
			"cutoffDate":  day(0),
			"lines": []obj{
				{"itemId": m.items["ATK-002"], "uomId": "uom-pcs", "countedQty": countQty},
			},
		}))
		c.transition("/api/stock-counts", sc, "draft", "post")
	})

	// Repack (MFG-07)
	c.run("repacks", func() {
		doc := c.document("/api/repacks", "repack-kopi-1", "notes", dated(0, obj{
			"branchId": m.branches[0],
			"notes":    "Pengemasan ulang kopi bubuk & gula aren menjadi paket sachet",
			"lines": []obj{
				{"direction": "in", "itemId": m.items["BHP-001"], "warehouseId": from, "uomId": "uom-kg", "qty": "2"},
				{"direction": "in", "itemId": m.items["BHP-002"], "warehouseId": from, "uomId": "uom-kg", "qty": "1"},
				{"direction": "in", "itemId": m.items["BHP-003"], "warehouseId": from, "uomId": "uom-pcs", "qty": "10"},
				{"direction": "out", "itemId": m.items["PRD-001"], "warehouseId": from, "uomId": "uom-pcs", "qty": "10", "batchNo": "PRD-001-RPK1", "expiryDate": later(270)},
			},
		}))
		c.transition("/api/repacks", doc, "draft", "post")
	})

	// Transfer request (INV-23)
	c.run("transfer-requests", func() {
		tr := c.document("/api/transfer-requests", "treq-sby-1", "notes", dated(0, obj{
			"requesterBranchId": m.branches[1],
			"sourceBranchId":    m.branches[0],
			"fromWarehouseId":   from,
			"toWarehouseId":     to,
			"neededDate":        later(7),
			"lines":             []obj{{"itemId": m.items["PRW-003"], "uomId": "uom-pcs", "qty": "36"}},
		}))
		c.transition("/api/transfer-requests", tr, "draft", "submit")
	})

	// Stock disposal (INV-25)
	c.run("stock-disposals", func() {
		qwh := m.quarantineWH[m.branches[0]]
		if qwh == "" {
			qwh = from
		}
		d := t.warehouse.document("/api/stock-disposals", "disposal-1", "notes", dated(0, obj{
			"branchId":    m.branches[0],
			"warehouseId": qwh,
			"reason":      "Kemasan bocor tidak layak jual",
			"lines":       []obj{{"itemId": m.items["ATK-001"], "warehouseId": qwh, "uomId": "uom-pcs", "qty": "1"}},
		}))
		t.warehouse.transition("/api/stock-disposals", d, "draft", "submit")
	})
}

func allocationsFor(sku, key string, qty int) []obj {
	p, ok := findProduct(sku)
	if !ok {
		return nil
	}
	if p.serial {
		var out []obj
		for n := 1; n <= qty; n++ {
			out = append(out, obj{"serialNo": fmt.Sprintf("%s-%s-%02d", sku, strings.ToUpper(key), n), "baseQty": "1"})
		}
		return out
	}
	if p.batch {
		return []obj{{
			"batchNo":    sku + "-" + strings.ToUpper(key),
			"expiryDate": later(300),
			"baseQty":    fmt.Sprint(qty),
		}}
	}
	return nil
}
