package auth

func init() {
	const mod, modLabel = "production", "Produksi"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "production", "Produksi", std,
		map[string]bool{ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat BoM, work order, jadwal kerja, dan hasil produksi.",
			ActionCreate:  "Membuat atau mengubah BoM dan work order.",
			ActionPost:    "Memposting pemakaian bahan dan hasil produksi.",
			ActionApprove: "Menyetujui perintah produksi atau hasil inspeksi mutu.",
			ActionCancel:  "Membatalkan work order atau transaksi produksi.",
			ActionExport:  "Mengekspor data produksi.",
		},
	)
	registerStandardResource(mod, modLabel, "mfg_subcontract", "Subkontrak produksi",
		[]string{ActionView, ActionCreate, ActionPost, ActionCancel},
		map[string]bool{ActionCancel: true},
		nil,
		map[string]string{
			ActionView:   "Melihat pesanan subkontrak produksi.",
			ActionCreate: "Membuat pesanan subkontrak produksi.",
			ActionPost:   "Memposting pengiriman bahan atau penerimaan hasil subkontrak.",
			ActionCancel: "Membatalkan transaksi subkontrak produksi.",
		},
	)
}
