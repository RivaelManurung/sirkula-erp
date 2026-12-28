package auth

func init() {
	const mod, modLabel = "pos", "Kasir (POS)"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "pos", "POS", std,
		map[string]bool{ActionApprove: true, ActionCancel: true},
		nil,
		map[string]string{
			ActionView:    "Melihat sesi kasir dan transaksi penjualan POS.",
			ActionCreate:  "Membuka sesi kasir dan membuat transaksi POS.",
			ActionPost:    "Menyelesaikan pembayaran dan memposting transaksi POS.",
			ActionApprove: "Menyetujui penutupan sesi kasir dan selisih kas.",
			ActionCancel:  "Membatalkan transaksi POS.",
		},
	)
	RegisterPermission(PermissionDef{
		Key:           "pos:override_price",
		Module:        mod,
		ModuleLabel:   modLabel,
		Resource:      "pos",
		ResourceLabel: "Pengecualian harga POS",
		Action:        "override_price",
		ActionLabel:   ActionLabels["override_price"],
		Label:         "Mengubah harga di layar kasir (POS)",
		Description:   "Mengizinkan kasir atau penyelia mengubah harga barang di luar harga standar pada transaksi POS.",
		Sensitive:     true,
	})
}
