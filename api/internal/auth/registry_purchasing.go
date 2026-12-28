package auth

func init() {
	const mod, modLabel = "purchasing", "Pembelian"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "purchase_orders", "Permintaan & PO", std,
		map[string]bool{ActionApprove: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat daftar dan rincian permintaan pembelian serta PO.",
			ActionCreate:  "Membuat atau mengubah permintaan pembelian, RFQ, dan PO.",
			ActionPost:    "Memposting pesanan pembelian.",
			ActionApprove: "Menyetujui pengajuan permintaan pembelian dan pesanan pembelian (PO).",
			ActionCancel:  "Membatalkan permintaan pembelian atau PO.",
			ActionExport:  "Mengekspor data permintaan pembelian dan PO.",
		},
	)
	if def, ok := LookupPermission("purchase_orders:view"); ok {
		def.SupportsConstraints = []string{ConstraintBranches, ConstraintHideCost}
		RegisterPermission(def)
	}
	if def, ok := LookupPermission("purchase_orders:approve"); ok {
		def.SupportsConstraints = []string{ConstraintBranches, ConstraintMaxAmount}
		RegisterPermission(def)
	}
	registerStandardResource(mod, modLabel, "goods_receipts", "Penerimaan & retur beli", std,
		map[string]bool{ActionCancel: true},
		nil,
		map[string]string{
			ActionView:   "Melihat penerimaan barang dan retur pembelian.",
			ActionCreate: "Membuat atau mengubah penerimaan barang dan retur pembelian.",
			ActionPost:   "Memposting penerimaan barang ke persediaan.",
			ActionCancel: "Membatalkan penerimaan barang atau retur pembelian.",
		},
	)
}
