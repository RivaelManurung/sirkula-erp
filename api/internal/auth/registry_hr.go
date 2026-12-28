package auth

func init() {
	const mod, modLabel = "hr", "SDM & Penggajian"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "hr_payroll", "Karyawan & payroll", std,
		map[string]bool{ActionView: true, ActionCreate: true, ActionPost: true, ActionApprove: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat data karyawan, absensi, lembur, cuti, dan penggajian.",
			ActionCreate:  "Membuat atau mengubah data karyawan, absensi, cuti, dan draf payroll.",
			ActionPost:    "Memproses dan memposting penggajian.",
			ActionApprove: "Menyetujui cuti, lembur, dan proses penggajian.",
			ActionCancel:  "Membatalkan draf atau proses penggajian.",
			ActionExport:  "Mengekspor data karyawan dan penggajian.",
		},
	)
}
