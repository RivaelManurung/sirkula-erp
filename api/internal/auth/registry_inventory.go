package auth

func init() {
	const mod, modLabel = "inventory", "Persediaan & Gudang"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "inventory", "Stok, transfer, opname", std,
		map[string]bool{ActionApprove: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat saldo stok, kartu stok, transfer, dan hasil opname.",
			ActionCreate:  "Membuat draf transfer stok, penyesuaian, atau stok opname.",
			ActionPost:    "Memposting pergerakan stok dan penyesuaian persediaan.",
			ActionApprove: "Menyetujui penyesuaian atau pemusnahan stok.",
			ActionCancel:  "Membatalkan dokumen persediaan yang sudah diposting.",
			ActionExport:  "Mengekspor laporan stok dan pergerakan barang.",
		},
	)
	if def, ok := LookupPermission("inventory:view"); ok {
		def.SupportsConstraints = []string{ConstraintBranches, ConstraintHideCost}
		RegisterPermission(def)
	}
}
