package auth

func init() {
	const mod, modLabel = "master", "Data Master"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "items", "Master barang", std,
		map[string]bool{ActionExport: true},
		nil,
		map[string]string{
			ActionView:   "Melihat daftar, kategori, satuan, dan rincian master barang.",
			ActionCreate: "Menambah atau mengubah data master barang.",
			ActionExport: "Mengekspor data master barang ke berkas.",
		},
	)
	if def, ok := LookupPermission("items:view"); ok {
		def.SupportsConstraints = []string{ConstraintHideCost}
		RegisterPermission(def)
	}
	registerStandardResource(mod, modLabel, "contacts", "Kontak",
		append(std, "update"),
		map[string]bool{ActionExport: true},
		nil,
		map[string]string{
			ActionView:   "Melihat daftar dan rincian pelanggan maupun pemasok.",
			ActionCreate: "Menambah data pelanggan atau pemasok baru.",
			"update":     "Memperbarui informasi kontak pelanggan atau pemasok.",
			ActionExport: "Mengekspor data kontak pelanggan dan pemasok.",
		},
	)
	registerStandardResource(mod, modLabel, "branches", "Cabang", std,
		map[string]bool{ActionCreate: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:   "Melihat daftar dan rincian cabang perusahaan.",
			ActionCreate: "Menambah atau mengubah data cabang.",
			ActionPost:   "Mengaktifkan atau memproses perubahan cabang.",
			ActionCancel: "Menonaktifkan cabang.",
			ActionExport: "Mengekspor data cabang.",
		},
	)
}
