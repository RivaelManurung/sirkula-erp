package auth

func init() {
	const mod, modLabel = "system", "Sistem & Administrasi"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "admin_settings", "Pengguna & pengaturan", std,
		map[string]bool{ActionCreate: true, ActionPost: true, ActionApprove: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:   "Melihat daftar pengguna, peran, pengaturan sistem, dan cadangan.",
			ActionCreate: "Membuat atau mengubah pengguna, peran, dan pengaturan sistem.",
			ActionPost:   "Mengaktifkan perubahan sistem atau membuat cadangan data.",
			ActionCancel: "Menonaktifkan pengguna, mencabut sesi, atau membatalkan pengaturan.",
			ActionExport: "Mengekspor pengaturan atau informasi sistem.",
		},
	)
	RegisterPermission(PermissionDef{
		Key:           "signatures:approve",
		Module:        mod,
		ModuleLabel:   modLabel,
		Resource:      "signatures",
		ResourceLabel: "Tanda tangan elektronik",
		Action:        "approve",
		ActionLabel:   ActionLabels["approve"],
		Label:         "Menandatangani dokumen secara elektronik",
		Description:   "Membubuhkan tanda tangan elektronik atas nama sendiri pada dokumen yang sudah diposting.",
		Sensitive:     true,
	})
	registerStandardResource(mod, modLabel, "audit_log", "Audit log", std,
		map[string]bool{ActionExport: true},
		nil,
		map[string]string{
			ActionView:   "Melihat jejak audit perubahan data dan aktivitas pengguna.",
			ActionExport: "Mengekspor jejak audit.",
		},
	)
	registerStandardResource(mod, modLabel, "documents", "Dokumen fondasi (F0)", std,
		map[string]bool{ActionApprove: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat dokumen fondasi dan alur persetujuannya.",
			ActionCreate:  "Membuat atau mengubah draf dokumen fondasi.",
			ActionPost:    "Memposting dokumen fondasi.",
			ActionApprove: "Menyetujui dokumen fondasi.",
			ActionCancel:  "Membatalkan dokumen fondasi.",
			ActionExport:  "Mengekspor dokumen fondasi.",
		},
	)
	RegisterPermission(PermissionDef{
		Key:           "system:backup_worker",
		Module:        mod,
		ModuleLabel:   modLabel,
		Resource:      "system",
		ResourceLabel: "Tugas latar sistem",
		Action:        "backup_worker",
		ActionLabel:   ActionLabels["backup_worker"],
		Label:         "Menjalankan pekerja pencadangan otomatis",
		Description:   "Izin internal bagi pekerja latar untuk membuat cadangan basis data otomatis.",
		Sensitive:     true,
	})
}
