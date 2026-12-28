package auth

func init() {
	const mod, modLabel = "sales", "Penjualan"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "pricing", "Harga jual & diskon", std,
		map[string]bool{ActionApprove: true, ActionCreate: true},
		nil,
		map[string]string{
			ActionView:    "Melihat daftar harga jual, promo, dan aturan diskon.",
			ActionCreate:  "Membuat atau mengubah harga jual dan promo.",
			ActionPost:    "Mengaktifkan daftar harga atau promo.",
			ActionApprove: "Menyetujui harga khusus atau diskon besar.",
		},
	)
	registerStandardResource(mod, modLabel, "price_lists", "Daftar harga", std,
		map[string]bool{ActionApprove: true, ActionPost: true},
		nil,
		map[string]string{
			ActionView:    "Melihat daftar harga jual yang berlaku.",
			ActionCreate:  "Membuat atau mengubah daftar harga jual.",
			ActionPost:    "Memberlakukan daftar harga jual.",
			ActionApprove: "Menyetujui perubahan daftar harga jual.",
		},
	)
	registerStandardResource(mod, modLabel, "sales_orders", "Penawaran & pesanan jual", std,
		map[string]bool{ActionApprove: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat daftar dan rincian penawaran serta pesanan penjualan.",
			ActionCreate:  "Membuat atau mengubah penawaran dan pesanan penjualan.",
			ActionPost:    "Memposting pesanan penjualan.",
			ActionApprove: "Menyetujui pesanan penjualan dan batas kredit.",
			ActionCancel:  "Membatalkan penawaran atau pesanan penjualan.",
			ActionExport:  "Mengekspor data penawaran dan pesanan penjualan.",
		},
	)
	if def, ok := LookupPermission("sales_orders:view"); ok {
		def.SupportsConstraints = []string{ConstraintBranches, ConstraintOwnOnly}
		RegisterPermission(def)
	}
	registerStandardResource(mod, modLabel, "deliveries", "Surat jalan & retur jual", std,
		map[string]bool{ActionCancel: true},
		nil,
		map[string]string{
			ActionView:   "Melihat surat jalan dan retur penjualan.",
			ActionCreate: "Membuat atau mengubah surat jalan dan retur penjualan.",
			ActionPost:   "Memposting pengiriman barang dan retur penjualan.",
			ActionCancel: "Membatalkan surat jalan atau retur penjualan.",
		},
	)
	registerStandardResource(mod, modLabel, "delivery_notes", "Surat jalan", std,
		map[string]bool{ActionCancel: true},
		nil,
		map[string]string{
			ActionView:   "Melihat daftar dan rincian surat jalan.",
			ActionCreate: "Membuat atau mengubah draf surat jalan.",
			ActionPost:   "Memposting surat jalan untuk mengeluarkan stok.",
			ActionCancel: "Membatalkan surat jalan.",
		},
	)
	RegisterPermission(PermissionDef{
		Key:           "sales:override_price",
		Module:        mod,
		ModuleLabel:   modLabel,
		Resource:      "sales",
		ResourceLabel: "Pengecualian harga penjualan",
		Action:        "override_price",
		ActionLabel:   ActionLabels["override_price"],
		Label:         "Mengubah harga jual di luar daftar harga",
		Description:   "Mengizinkan perubahan harga satuan di bawah harga standar atau di luar daftar harga penjualan.",
		Sensitive:     true,
	})
}
