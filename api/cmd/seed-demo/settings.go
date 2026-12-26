package main

import (
	"encoding/json"
	"log"
)

func seedSettings(t team, m masters) {
	t.admin.module("settings")

	// Print template (DOC-05)
	t.admin.run("print-templates", func() {
		t.admin.ensure("/api/print-templates", "name", "Kop Standar Sirkula ERP", obj{
			"docType":    "sales_invoice",
			"headerText": "PT Sirkula Distribusi Nusantara — Contoh Data Demo",
			"footerText": "Terima kasih atas kerja sama Anda. Pembayaran harap mencantumkan nomor faktur.",
			"isDefault":  true,
		})
	})

	// Custom field definition (ADM-16)
	t.admin.run("custom-fields", func() {
		t.admin.ensureBy("/api/custom-fields", func(row obj) bool {
			return str(row, "entity") == "item" && str(row, "key") == "shelf_zone"
		}, obj{
			"entity":   "item",
			"key":      "shelf_zone",
			"label":    "Zona Rak",
			"type":     "text",
			"required": false,
		})
	})
}

func (c *client) verifyInvariants() {
	c.module("verification")
	report := c.send("GET", "/api/system/invariants", nil, "")
	if ok, _ := report["ok"].(bool); !ok {
		raw, _ := json.Marshal(report)
		c.recordIssue("system-invariants", string(raw))
		return
	}
	log.Print("ledger invariants OK")
}
