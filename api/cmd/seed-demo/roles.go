package main

// team holds one authenticated HTTP client per system role so every document is
// created and posted by an account that owns that workflow (and never by the
// administrator when separation of duties applies).
type team struct {
	admin        *client
	owner        *client
	buyer        *client
	warehouse    *client
	finance      *client
	accountant   *client
	sales        *client
	salesManager *client
	cashier      *client
	hr           *client
	production   *client
	auditor      *client
}

type roleSpec struct {
	name  string
	email string
	role  string
	slot  func(*team, *client)
}

func (c *client) seedStaff(password string) team {
	c.module("users-and-roles")
	var branches []string
	for _, b := range c.list("/api/branches") {
		branches = append(branches, str(b, "id"))
	}

	t := team{admin: c}
	specs := []roleSpec{
		{"Hendra Wijaya (Pemilik)", "owner@demo.sirkula.local", "role-pemilik", func(t *team, s *client) { t.owner = s }},
		{"Rina Kartika (Admin Sistem)", "sysadmin@demo.sirkula.local", "role-admin_sistem", nil},
		{"Budi Santoso (Pembelian)", "buyer@demo.sirkula.local", "role-pembelian", func(t *team, s *client) { t.buyer = s }},
		{"Agus Prasetyo (Gudang)", "warehouse@demo.sirkula.local", "role-gudang", func(t *team, s *client) { t.warehouse = s }},
		{"Siti Rahmawati (Keuangan)", "finance@demo.sirkula.local", "role-finance", func(t *team, s *client) { t.finance = s }},
		{"Dewi Lestari (Akuntan)", "accountant@demo.sirkula.local", "role-akuntan", func(t *team, s *client) { t.accountant = s }},
		{"Fajar Nugroho (Sales)", "sales@demo.sirkula.local", "role-sales", func(t *team, s *client) { t.sales = s }},
		{"Tono Gunawan (Manajer Penjualan)", "sales.manager@demo.sirkula.local", "role-manajer_penjualan", func(t *team, s *client) { t.salesManager = s }},
		{"Lina Marlina (Kasir)", "cashier@demo.sirkula.local", "role-kasir", func(t *team, s *client) { t.cashier = s }},
		{"Nadia Putri (SDM)", "hr@demo.sirkula.local", "role-hr", func(t *team, s *client) { t.hr = s }},
		{"Darmawan Putra (Produksi)", "production@demo.sirkula.local", "role-produksi", func(t *team, s *client) { t.production = s }},
		{"Wahyu Hidayat (Auditor)", "auditor@demo.sirkula.local", "role-auditor", func(t *team, s *client) { t.auditor = s }},
	}

	existingRoles := map[string]bool{}
	for _, r := range c.list("/api/roles") {
		existingRoles[str(r, "id")] = true
	}

	for _, sp := range specs {
		if !existingRoles[sp.role] {
			c.recordIssue("role "+sp.role, "role not found")
			continue
		}
		c.ensure("/api/users", "email", sp.email, obj{
			"name":      sp.name,
			"password":  password,
			"roleIds":   []string{sp.role},
			"branchIds": branches,
			"reason":    "data contoh",
		})
		s := newClient(c.base, c.origin, c.stats)
		s.login(sp.email, password)
		if sp.slot != nil {
			sp.slot(&t, s)
		}
	}
	return t
}
