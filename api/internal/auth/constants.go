package auth

// Permission actions aligned with PRD §2 (L, B, P, S, C, E).
const (
	ActionView    = "view"
	ActionCreate  = "create"
	ActionPost    = "post"
	ActionApprove = "approve"
	ActionCancel  = "cancel"
	ActionExport  = "export"
)

var PermissionActions = []string{
	ActionView,
	ActionCreate,
	ActionPost,
	ActionApprove,
	ActionCancel,
	ActionExport,
}

var actionShortMap = map[rune]string{
	'L': ActionView,
	'B': ActionCreate,
	'P': ActionPost,
	'S': ActionApprove,
	'C': ActionCancel,
	'E': ActionExport,
}

type ResourceDef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

var Resources = []ResourceDef{
	{Key: "items", Label: "Master barang"},
	{Key: "contacts", Label: "Kontak"},
	{Key: "pricing", Label: "Harga jual & diskon"},
	{Key: "sales_orders", Label: "Penawaran & pesanan jual"},
	{Key: "deliveries", Label: "Surat jalan & retur jual"},
	{Key: "purchase_orders", Label: "Permintaan & PO"},
	{Key: "goods_receipts", Label: "Penerimaan & retur beli"},
	{Key: "inventory", Label: "Stok, transfer, opname"},
	{Key: "invoices_payments", Label: "Faktur, tagihan, pembayaran"},
	{Key: "pos", Label: "POS"},
	{Key: "accounting", Label: "Jurnal, COA, periode"},
	{Key: "tax", Label: "Pajak"},
	{Key: "costing", Label: "Harga pokok & margin"},
	{Key: "hr_payroll", Label: "Karyawan & payroll"},
	{Key: "production", Label: "Produksi"},
	{Key: "financial_reports", Label: "Laporan keuangan"},
	{Key: "admin_settings", Label: "Pengguna & pengaturan"},
	{Key: "audit_log", Label: "Audit log"},
	{Key: "documents", Label: "Dokumen fondasi (F0)"},
	{Key: "branches", Label: "Cabang"},
}

type DefaultRoleDef struct {
	Code             string
	Name             string
	Description      string
	Permissions      map[string]string
	ExtraPermissions []PermissionPair
}

// DefaultRoles matches the PRD section 2 permission matrix.
var DefaultRoles = []DefaultRoleDef{
	{
		Code:        "admin_sistem",
		Name:        "Admin Sistem",
		Description: "Pengguna, peran, pengaturan, backup. Tidak otomatis boleh posting transaksi.",
		Permissions: map[string]string{
			"items":           "LBE",
			"contacts":        "LBE",
			"pricing":         "L",
			"sales_orders":    "L",
			"deliveries":      "L",
			"purchase_orders": "L",
			"goods_receipts":  "L",
			"inventory":       "L",
			"pos":             "L",
			"production":      "L",
			"admin_settings":  "LBPC",
			"audit_log":       "L",
			"branches":        "LBPC",
			"documents":       "LB",
		},
	},
	{
		Code:        "pemilik",
		Name:        "Pemilik/Direktur",
		Description: "Lihat semua, menyetujui nilai besar.",
		Permissions: map[string]string{
			"items":             "LE",
			"contacts":          "LE",
			"pricing":           "LS",
			"sales_orders":      "LSE",
			"deliveries":        "L",
			"purchase_orders":   "LSE",
			"goods_receipts":    "L",
			"inventory":         "LSCE",
			"invoices_payments": "LSE",
			"pos":               "L",
			"accounting":        "LE",
			"tax":               "LE",
			"costing":           "LE",
			"hr_payroll":        "LS",
			"production":        "LE",
			"financial_reports": "LE",
			"admin_settings":    "L",
			"audit_log":         "L",
			"branches":          "L",
			"documents":         "LBSPCE",
		},
		ExtraPermissions: []PermissionPair{
			{Resource: "sales", Action: "override_price"},
			{Resource: "pos", Action: "override_price"},
		},
	},
	{
		Code:        "manajer_penjualan",
		Name:        "Manajer Penjualan",
		Description: "Menyetujui order, diskon, limit kredit.",
		Permissions: map[string]string{
			"items":             "L",
			"contacts":          "LBE",
			"pricing":           "LBPS",
			"sales_orders":      "LBPSCE",
			"deliveries":        "L",
			"purchase_orders":   "L",
			"inventory":         "L",
			"invoices_payments": "L",
			"pos":               "L",
			"costing":           "L",
			"branches":          "L",
			"documents":         "LBPSCE",
		},
		ExtraPermissions: []PermissionPair{
			{Resource: "sales", Action: "override_price"},
			{Resource: "pos", Action: "override_price"},
		},
	},
	{
		Code:        "sales",
		Name:        "Sales",
		Description: "Prospek, penawaran, pesanan.",
		Permissions: map[string]string{
			"items":             "L",
			"contacts":          "LB",
			"pricing":           "L",
			"sales_orders":      "LBPE",
			"deliveries":        "L",
			"inventory":         "L",
			"invoices_payments": "L",
			"branches":          "L",
			"documents":         "LB",
		},
	},
	{
		Code:        "pembelian",
		Name:        "Pembelian",
		Description: "Permintaan, RFQ, PO.",
		Permissions: map[string]string{
			"items":             "LB",
			"contacts":          "LB",
			"sales_orders":      "L",
			"purchase_orders":   "LBPCE",
			"goods_receipts":    "L",
			"inventory":         "L",
			"invoices_payments": "L",
			"costing":           "L",
			"production":        "L",
			"branches":          "L",
			"documents":         "LB",
		},
	},
	{
		Code:        "gudang",
		Name:        "Gudang",
		Description: "Terima, kirim, transfer, opname.",
		Permissions: map[string]string{
			"items":           "LB",
			"contacts":        "L",
			"sales_orders":    "L",
			"deliveries":      "LBPC",
			"purchase_orders": "L",
			"goods_receipts":  "LBPC",
			"inventory":       "LBPCE",
			"production":      "LB",
			"branches":        "L",
		},
	},
	{
		Code:        "kasir",
		Name:        "Kasir",
		Description: "POS, setoran kas.",
		Permissions: map[string]string{
			"items":     "L",
			"contacts":  "LB",
			"pricing":   "L",
			"inventory": "L",
			"pos":       "LBP",
			"branches":  "L",
		},
	},
	{
		Code:        "finance",
		Name:        "Finance",
		Description: "Tagihan, faktur, pembayaran, rekonsiliasi.",
		Permissions: map[string]string{
			"items":             "L",
			"contacts":          "LBE",
			"pricing":           "L",
			"sales_orders":      "L",
			"deliveries":        "L",
			"purchase_orders":   "L",
			"goods_receipts":    "L",
			"inventory":         "L",
			"invoices_payments": "LBPCE",
			"pos":               "LS",
			"accounting":        "L",
			"tax":               "LB",
			"costing":           "LE",
			"hr_payroll":        "L",
			"production":        "L",
			"financial_reports": "LE",
			"branches":          "L",
			"documents":         "LBPCE",
		},
	},
	{
		Code:        "akuntan",
		Name:        "Akuntan",
		Description: "COA, jurnal, pajak, tutup periode.",
		Permissions: map[string]string{
			"items":             "L",
			"contacts":          "L",
			"pricing":           "L",
			"sales_orders":      "L",
			"deliveries":        "L",
			"purchase_orders":   "L",
			"goods_receipts":    "L",
			"inventory":         "L",
			"invoices_payments": "LBPCE",
			"pos":               "L",
			"accounting":        "LBPCE",
			"tax":               "LBPE",
			"costing":           "LE",
			"hr_payroll":        "L",
			"production":        "L",
			"financial_reports": "LE",
			"branches":          "L",
			"documents":         "LBPSCE",
		},
	},
	{
		Code:        "hr",
		Name:        "HR",
		Description: "Karyawan, absensi, payroll.",
		Permissions: map[string]string{
			"hr_payroll": "LBPCE",
			"branches":   "L",
		},
	},
	{
		Code:        "produksi",
		Name:        "Produksi",
		Description: "BoM, work order, hasil produksi.",
		Permissions: map[string]string{
			"items":           "L",
			"contacts":        "L",
			"sales_orders":    "L",
			"purchase_orders": "LB",
			"inventory":       "LB",
			"costing":         "L",
			"production":      "LBPCE",
			"branches":        "L",
		},
	},
	{
		Code:        "auditor",
		Name:        "Auditor",
		Description: "Baca saja termasuk audit log.",
		Permissions: map[string]string{
			"items":             "L",
			"contacts":          "L",
			"pricing":           "L",
			"sales_orders":      "L",
			"deliveries":        "L",
			"purchase_orders":   "L",
			"goods_receipts":    "L",
			"inventory":         "L",
			"invoices_payments": "L",
			"pos":               "L",
			"accounting":        "L",
			"tax":               "L",
			"costing":           "L",
			"production":        "L",
			"financial_reports": "LE",
			"admin_settings":    "L",
			"audit_log":         "LE",
			"branches":          "L",
			"documents":         "LE",
		},
	},
}

type PermissionPair struct {
	Resource string `json:"resource"`
	Action   string `json:"action"`
}

type RiskyPermissionPair struct {
	ID    string         `json:"id"`
	Label string         `json:"label"`
	Left  PermissionPair `json:"left"`
	Right PermissionPair `json:"right"`
}

// RiskyPermissionPairs per PRD section 2 (SoD warnings).
var RiskyPermissionPairs = []RiskyPermissionPair{
	{
		ID:    "vendor_create_pay",
		Label: "Membuat kontak pemasok dan membayar tagihan",
		Left:  PermissionPair{Resource: "contacts", Action: ActionCreate},
		Right: PermissionPair{Resource: "invoices_payments", Action: ActionPost},
	},
	{
		ID:    "po_create_receive",
		Label: "Membuat PO dan menerima barang",
		Left:  PermissionPair{Resource: "purchase_orders", Action: ActionCreate},
		Right: PermissionPair{Resource: "goods_receipts", Action: ActionPost},
	},
}

func ExpandPermissionCodes(codes string) []string {
	var out []string
	for _, ch := range codes {
		if action, ok := actionShortMap[ch]; ok {
			out = append(out, action)
		}
	}
	return out
}

func DetectRiskyPairs(perms []PermissionPair) []RiskyPermissionPair {
	set := make(map[string]bool, len(perms))
	for _, p := range perms {
		set[p.Resource+":"+p.Action] = true
	}
	var out []RiskyPermissionPair
	for _, pair := range RiskyPermissionPairs {
		if set[pair.Left.Resource+":"+pair.Left.Action] && set[pair.Right.Resource+":"+pair.Right.Action] {
			out = append(out, pair)
		}
	}
	return out
}
