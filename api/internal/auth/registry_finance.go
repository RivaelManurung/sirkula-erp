package auth

func init() {
	const mod, modLabel = "finance", "Keuangan & Akuntansi"
	std := []string{ActionView, ActionCreate, ActionPost, ActionApprove, ActionCancel, ActionExport}

	registerStandardResource(mod, modLabel, "invoices_payments", "Faktur, tagihan, pembayaran", std,
		map[string]bool{ActionApprove: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat faktur penjualan, tagihan pemasok, dan riwayat pembayaran.",
			ActionCreate:  "Membuat atau mengubah draf faktur, tagihan, dan pembayaran.",
			ActionPost:    "Memposting faktur, tagihan, penerimaan, atau pembayaran.",
			ActionApprove: "Menyetujui pembayaran atau kompensasi bernilai besar.",
			ActionCancel:  "Membatalkan faktur, tagihan, atau pembayaran.",
			ActionExport:  "Mengekspor data faktur, tagihan, dan pembayaran.",
		},
	)
	registerStandardResource(mod, modLabel, "accounting", "Jurnal, COA, periode",
		append(std, "delete"),
		map[string]bool{ActionPost: true, ActionApprove: true, ActionCancel: true, "delete": true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat bagan akun (COA), jurnal, rekonsiliasi, dan periode akuntansi.",
			ActionCreate:  "Membuat atau mengubah draf jurnal, akun, aset tetap, dan anggaran.",
			ActionPost:    "Memposting jurnal umum, penyusutan, atau tutup periode.",
			ActionApprove: "Menyetujui jurnal atau pembukaan kembali periode.",
			ActionCancel:  "Membatalkan atau membalik jurnal yang sudah diposting.",
			ActionExport:  "Mengekspor data jurnal dan buku besar.",
			"delete":      "Menghapus draf jurnal atau templat akuntansi.",
		},
	)
	registerStandardResource(mod, modLabel, "tax", "Pajak", std,
		map[string]bool{ActionPost: true, ActionCancel: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:    "Melihat konfigurasi pajak, PPN, dan faktur pajak.",
			ActionCreate:  "Membuat atau mengubah data perpajakan.",
			ActionPost:    "Memposting pencatatan atau pelaporan pajak.",
			ActionApprove: "Menyetujui pelaporan pajak.",
			ActionCancel:  "Membatalkan pencatatan pajak.",
			ActionExport:  "Mengekspor berkas pelaporan pajak.",
		},
	)
	registerStandardResource(mod, modLabel, "costing", "Harga pokok & margin", std,
		map[string]bool{ActionView: true, ActionExport: true},
		nil,
		map[string]string{
			ActionView:   "Melihat harga pokok penjualan (HPP), harga modal, dan margin keuntungan.",
			ActionExport: "Mengekspor data harga pokok dan margin.",
		},
	)
	if def, ok := LookupPermission("costing:view"); ok {
		def.SupportsConstraints = []string{ConstraintHideCost}
		RegisterPermission(def)
	}
	registerStandardResource(mod, modLabel, "financial_reports", "Laporan keuangan", std,
		map[string]bool{ActionExport: true},
		nil,
		map[string]string{
			ActionView:   "Melihat laba rugi, neraca, arus kas, dan laporan keuangan lainnya.",
			ActionExport: "Mengekspor laporan keuangan.",
		},
	)
}
