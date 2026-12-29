package main

import (
	"fmt"
	"strings"
	"time"
)

type product struct {
	sku, name, category string
	cost, price         int
	itemType            string // stock | service | bundle
	baseUom             string
	batch, serial       bool
	dusFactor           int
	minStock, maxStock  int
	leadTime            int
	barcode             string
	isTemplate          bool
}

var products = []product{
	{"MKN-001", "Biskuit Gandum Arunika 200 g", "MKN", 7500, 10500, "stock", "uom-pcs", true, false, 24, 60, 400, 5, "8991001000011", false},
	{"MKN-002", "Wafer Cokelat Arunika 130 g", "MKN", 6200, 8800, "stock", "uom-pcs", true, false, 24, 60, 400, 5, "8991001000028", false},
	{"MKN-003", "Mi Instan Kaldu Sapta 85 g", "MKN", 2400, 3400, "stock", "uom-pcs", true, false, 40, 200, 1500, 3, "8991001000035", false},
	{"MKN-004", "Sereal Jagung Sapta 300 g", "MKN", 21500, 29500, "stock", "uom-pcs", true, false, 12, 40, 250, 7, "8991001000042", false},
	{"MNM-001", "Teh Melati Lembayung 350 ml", "MNM", 3100, 4600, "stock", "uom-pcs", true, false, 24, 120, 900, 4, "8991002000018", false},
	{"MNM-002", "Jus Jambu Lembayung 1 L", "MNM", 14800, 20500, "stock", "uom-pcs", true, false, 12, 50, 300, 5, "8991002000025", false},
	{"MNM-003", "Air Mineral Tirta Kencana 600 ml", "MNM", 1900, 3000, "stock", "uom-pcs", true, false, 24, 300, 2000, 2, "8991002000032", false},
	{"MNM-004", "Susu UHT Padang Rumput 1 L", "MNM", 16200, 22500, "stock", "uom-pcs", true, false, 12, 80, 500, 6, "8991002000049", false},
	{"KBR-001", "Sabun Cuci Piring Bening 750 ml", "KBR", 11800, 16500, "stock", "uom-pcs", true, false, 12, 50, 350, 5, "8991003000015", false},
	{"KBR-002", "Deterjen Bubuk Bening 1 kg", "KBR", 19400, 26500, "stock", "uom-pcs", true, false, 12, 50, 300, 5, "8991003000022", false},
	{"KBR-003", "Pembersih Lantai Segara 800 ml", "KBR", 12600, 17800, "stock", "uom-pcs", true, false, 12, 40, 260, 5, "8991003000039", false},
	{"KBR-004", "Tisu Gulung Awan isi 6", "KBR", 17900, 24500, "stock", "uom-pcs", false, false, 10, 60, 400, 4, "8991003000046", false},
	{"PRW-001", "Sampo Daun Teduh 340 ml", "PRW", 24500, 34000, "stock", "uom-pcs", true, false, 12, 40, 240, 7, "8991004000012", false},
	{"PRW-002", "Pasta Gigi Daun Teduh 160 g", "PRW", 9800, 14200, "stock", "uom-pcs", true, false, 24, 60, 360, 5, "8991004000029", false},
	{"PRW-003", "Losion Tangan Daun Teduh 200 ml", "PRW", 15700, 22500, "stock", "uom-pcs", true, false, 12, 30, 200, 7, "8991004000036", false},
	{"ELK-001", "Pemindai Barcode Nusa S1", "ELK", 385000, 520000, "stock", "uom-pcs", false, true, 0, 4, 20, 14, "8991005000019", false},
	{"ELK-002", "Printer Struk Nusa P58", "ELK", 540000, 725000, "stock", "uom-pcs", false, true, 0, 3, 15, 14, "8991005000026", false},
	{"ELK-003", "Timbangan Digital Nusa 30 kg", "ELK", 465000, 635000, "stock", "uom-pcs", false, true, 0, 3, 15, 14, "8991005000033", false},
	{"ATK-001", "Lakban Bening 48 mm", "ATK", 8300, 12500, "stock", "uom-pcs", false, false, 24, 80, 500, 3, "8991006000016", false},
	{"ATK-002", "Kardus Kemas Sedang", "ATK", 4100, 6500, "stock", "uom-pcs", false, false, 50, 120, 800, 3, "8991006000023", false},
	// Raw materials & finished goods for production/repack
	{"BHP-001", "Kopi Bubuk Robusta Temanggung", "BHP", 65000, 85000, "stock", "uom-kg", false, false, 0, 50, 300, 7, "8991007000013", false},
	{"BHP-002", "Gula Aren Organik", "BHP", 28000, 38000, "stock", "uom-kg", false, false, 0, 40, 250, 5, "8991007000020", false},
	{"BHP-003", "Pouch Aluminium Foil 250 g", "BHP", 1800, 2800, "stock", "uom-pcs", false, false, 100, 200, 2000, 7, "8991007000037", false},
	{"PRD-001", "Kopi Sachet Gula Aren 250 g", "MKN", 24000, 36000, "stock", "uom-pcs", true, false, 20, 60, 400, 3, "8991008000010", false},
	// Template item for variants
	{"TPL-001", "Botol Minum Olahraga Sirkula", "MNM", 35000, 55000, "stock", "uom-pcs", false, false, 0, 0, 0, 7, "", true},
	// Bundle (non-stock, expands components on sale)
	{"PKT-001", "Paket Hemat Sarapan Keluarga", "PKT", 0, 52000, "service", "uom-pcs", false, false, 0, 0, 0, 0, "8991009000017", false},
	// Service item
	{"JSA-001", "Jasa Pengiriman Ekspedisi Lokal", "JSA", 0, 75000, "service", "uom-pcs", false, false, 0, 0, 0, 0, "", false},
}

func findProduct(sku string) (product, bool) {
	for _, p := range products {
		if p.sku == sku {
			return p, true
		}
	}
	return product{}, false
}

func costOf(sku string) int {
	p, ok := findProduct(sku)
	if !ok {
		panic("unknown sku " + sku)
	}
	return p.cost
}

func priceOf(sku string) int {
	p, ok := findProduct(sku)
	if !ok {
		panic("unknown sku " + sku)
	}
	return p.price
}

type masters struct {
	branches       []string
	warehouses     map[string]string // branch id -> regular warehouse id
	transitWH      map[string]string // branch id -> transit warehouse id
	quarantineWH   map[string]string // branch id -> quarantine warehouse id
	bins           map[string]string // "branchIndex:code" -> bin id
	uoms           map[string]string // code -> id
	categories     map[string]string // code -> id
	items          map[string]string // sku -> id
	variants       []string
	bundleID       string
	suppliers      []string
	customers      []string
	customerBranch map[string]string // customer id -> branch id
	terms          map[string]string // code -> id
	partyGroups    map[string]string // code -> id
	territories    map[string]string // code -> id
	dimensions     map[string]string // code -> id
	priceLists     map[string]string // code -> id
	accounts       map[string]string // code -> id
	banks          map[string]string // "branchId:bank" or "branchId:cash" -> bank account id
	withholding    map[string]string // code -> id
	salespersonIDs []string
}

// seedPeriods ensures monthly accounting periods cover all 12 months of the current year.
func (c *client) seedPeriods() {
	c.module("periods")
	now := time.Now()
	for m := 1; m <= 12; m++ {
		start := time.Date(now.Year(), time.Month(m), 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 1, -1)
		code := start.Format("2006-01")
		c.ensure("/api/periods", "code", code, obj{
			"name":      "Periode " + code,
			"startDate": start.Format("2006-01-02"),
			"endDate":   end.Format("2006-01-02"),
		})
	}
}

func (c *client) seedMasters(t team) masters {
	c.module("masters")
	m := masters{
		warehouses:     map[string]string{},
		transitWH:      map[string]string{},
		quarantineWH:   map[string]string{},
		bins:           map[string]string{},
		uoms:           map[string]string{},
		categories:     map[string]string{},
		items:          map[string]string{},
		customerBranch: map[string]string{},
		terms:          map[string]string{},
		partyGroups:    map[string]string{},
		territories:    map[string]string{},
		dimensions:     map[string]string{},
		priceLists:     map[string]string{},
		accounts:       map[string]string{},
		banks:          map[string]string{},
		withholding:    map[string]string{},
	}

	// Branches & warehouses
	for _, b := range c.list("/api/branches") {
		bid := str(b, "id")
		m.branches = append(m.branches, bid)
		m.warehouses[bid] = str(b, "defaultWarehouseId")
	}
	if len(m.branches) < 2 {
		panic("expected at least two seeded branches")
	}
	for _, wh := range c.list("/api/warehouses") {
		bid := str(wh, "branchId")
		switch str(wh, "type") {
		case "transit":
			m.transitWH[bid] = str(wh, "id")
		case "quarantine":
			m.quarantineWH[bid] = str(wh, "id")
		case "regular":
			if m.warehouses[bid] == "" {
				m.warehouses[bid] = str(wh, "id")
			}
		}
	}

	// Extra satellite warehouse in Jakarta for richer stock screens
	c.run("extra-warehouse", func() {
		stockAcc := ""
		for _, a := range c.list("/api/accounts") {
			if str(a, "code") == "1-1500" {
				stockAcc = str(a, "id")
			}
		}
		if stockAcc != "" {
			c.ensure("/api/warehouses", "code", "WH-JKT-TIMUR", obj{
				"branchId":       m.branches[0],
				"name":           "Gudang Cabang Jakarta Timur",
				"type":           "regular",
				"stockAccountId": stockAcc,
			})
		}
	})

	// Warehouse bins/racks (INV-12)
	c.run("warehouse-bins", func() {
		for bi, bid := range m.branches {
			whID := m.warehouses[bid]
			for _, spec := range []struct{ code, zone, aisle, rack, level, cap string }{
				{"A-01-01", "A", "01", "01", "1", "500"},
				{"A-01-02", "A", "01", "01", "2", "500"},
				{"B-01-01", "B", "01", "01", "1", "400"},
				{"C-01-01", "C", "01", "01", "1", "300"},
			} {
				code := fmt.Sprintf("%s-%s", strings.ToUpper(str(c.branchByID(bid), "code")), spec.code)
				id := t.warehouse.ensureBy("/api/warehouse-bins?warehouseId="+whID, func(row obj) bool {
					return strings.EqualFold(str(row, "code"), code) && str(row, "warehouseId") == whID
				}, obj{
					"warehouseId": whID,
					"code":        code,
					"zone":        spec.zone,
					"aisle":       spec.aisle,
					"rack":        spec.rack,
					"level":       spec.level,
					"capacityQty": spec.cap,
				})
				m.bins[fmt.Sprintf("%d:%s", bi, spec.code)] = id
			}
		}
	})

	// Accounts index
	for _, a := range c.list("/api/accounts") {
		m.accounts[str(a, "code")] = str(a, "id")
	}

	// Units (UOM)
	for _, u := range c.list("/api/uoms") {
		m.uoms[str(u, "code")] = str(u, "id")
	}
	for _, u := range []struct {
		code, name string
		intOnly    bool
	}{
		{"PAK", "Pak", true},
		{"BTL", "Botol", true},
		{"KRT", "Karton", true},
		{"SET", "Set", true},
		{"LTR", "Liter", false},
	} {
		m.uoms[u.code] = c.ensure("/api/uoms", "code", u.code, obj{"name": u.name, "isIntegerOnly": u.intOnly})
	}

	// Item categories
	for _, k := range [][2]string{
		{"MKN", "Makanan"},
		{"MNM", "Minuman"},
		{"KBR", "Kebersihan"},
		{"PRW", "Perawatan Diri"},
		{"ELK", "Perangkat Toko"},
		{"ATK", "Perlengkapan Kemas"},
		{"BHP", "Bahan Baku Produksi"},
		{"PKT", "Paket Jual"},
		{"JSA", "Jasa"},
	} {
		m.categories[k[0]] = c.ensure("/api/item-categories", "code", k[0], obj{"name": k[1]})
	}

	// Items with barcode, batch, expiry, serial, UOM conversion, min/max stock
	for _, p := range products {
		before := c.stats.created[c.stats.currentMod]
		body := obj{
			"name":              p.name,
			"categoryId":        m.categories[p.category],
			"itemType":          p.itemType,
			"baseUomId":         p.baseUom,
			"hasBatch":          p.batch,
			"hasExpiry":         p.batch,
			"hasSerial":         p.serial,
			"defaultSalesPrice": fmt.Sprint(p.price),
			"minStockQty":       fmt.Sprint(p.minStock),
			"maxStockQty":       fmt.Sprint(p.maxStock),
			"leadTimeDays":      p.leadTime,
		}
		if p.batch {
			body["shelfLifeDays"], body["minShelfLifeDays"] = 365, 60
		}
		if p.isTemplate {
			body["isTemplate"] = true
		}
		id := c.ensure("/api/items", "sku", p.sku, body)
		m.items[p.sku] = id
		if c.stats.created[c.stats.currentMod] > before {
			if p.dusFactor > 0 {
				c.run("uom-"+p.sku, func() {
					c.send("PUT", "/api/items/"+id+"/uoms", obj{
						"uoms": []obj{{"uomId": "uom-dus", "conversionFactor": fmt.Sprint(p.dusFactor)}},
					}, "")
				})
			}
			if p.barcode != "" {
				c.run("barcode-"+p.sku, func() {
					c.send("POST", "/api/items/"+id+"/barcodes", obj{
						"barcode": p.barcode,
						"uomId":   p.baseUom,
					}, "")
				})
			}
		}
	}

	// Item Variants (MD-12)
	c.run("item-variants", func() {
		parentID := m.items["TPL-001"]
		for _, v := range []struct {
			sku, name, color, price string
		}{
			{"TPL-001-MRH", "Botol Minum Olahraga Sirkula Merah 750 ml", "Merah", "55000"},
			{"TPL-001-BRU", "Botol Minum Olahraga Sirkula Biru 750 ml", "Biru", "55000"},
		} {
			id := c.ensureBy("/api/items/"+parentID+"/variants", func(row obj) bool {
				return strings.EqualFold(str(row, "sku"), v.sku)
			}, obj{
				"sku":               v.sku,
				"name":              v.name,
				"defaultSalesPrice": v.price,
				"variantAttributes": obj{"warna": v.color, "ukuran": "750 ml"},
			})
			m.variants = append(m.variants, id)
		}
	})

	// Item Bundle (MD-17)
	c.run("item-bundle", func() {
		pktID := m.items["PKT-001"]
		m.bundleID = c.ensureBy("/api/bundles", func(row obj) bool {
			return str(row, "itemId") == pktID
		}, obj{
			"itemId": pktID,
			"name":   "Paket Hemat Sarapan Keluarga",
			"notes":  "Berisi sereal, susu UHT, dan teh melati",
			"components": []obj{
				{"componentItemId": m.items["MKN-004"], "uomId": "uom-pcs", "qty": "1"},
				{"componentItemId": m.items["MNM-004"], "uomId": "uom-pcs", "qty": "1"},
				{"componentItemId": m.items["MNM-001"], "uomId": "uom-pcs", "qty": "1"},
			},
		})
	})

	// Item Substitutes (MD-18)
	c.run("item-substitutes", func() {
		pairs := [][3]string{
			{"MKN-001", "MKN-002", "Alternatif camilan biskuit/wafer"},
			{"MNM-001", "MNM-003", "Alternatif minuman siap minum"},
			{"KBR-001", "KBR-003", "Alternatif pembersih rumah tangga"},
		}
		for _, pair := range pairs {
			src := m.items[pair[0]]
			dst := m.items[pair[1]]
			c.ensureBy("/api/items/"+src+"/substitutes", func(row obj) bool {
				return str(row, "substituteItemId") == dst
			}, obj{
				"substituteItemId": dst,
				"isBidirectional":  true,
				"priority":         1,
				"notes":            pair[2],
			})
		}
	})

	// Payment terms
	for _, pt := range c.list("/api/payment-terms") {
		m.terms[str(pt, "code")] = str(pt, "id")
	}
	for _, pt := range []struct {
		code, name string
		lines      []obj
	}{
		{"NET14", "Net 14 Hari", []obj{{"days": 14, "portionPercent": "100", "base": "invoice_date"}}},
		{"NET45", "Net 45 Hari", []obj{{"days": 45, "portionPercent": "100", "base": "invoice_date"}}},
		{"NET60", "Net 60 Hari", []obj{{"days": 60, "portionPercent": "100", "base": "invoice_date"}}},
		{"DP30", "DP 30% + Net 30", []obj{{"days": 0, "portionPercent": "30", "base": "invoice_date"}, {"days": 30, "portionPercent": "70", "base": "invoice_date"}}},
	} {
		c.run("payment-term-"+pt.code, func() {
			m.terms[pt.code] = c.ensure("/api/payment-terms", "code", pt.code, obj{
				"name":  pt.name,
				"lines": pt.lines,
			})
		})
	}

	// Party groups & territories (MD-14)
	c.run("party-groups", func() {
		for _, g := range []struct{ code, name, kind string }{
			{"GR-RITEL", "Ritel & Minimarket", "customer"},
			{"GR-GROSIR", "Grosir & Agen", "customer"},
			{"GR-MT", "Modern Trade", "customer"},
			{"GR-PABRIK", "Pemasok Prinsipal", "supplier"},
			{"GR-LOKAL", "Pemasok Lokal", "supplier"},
		} {
			m.partyGroups[g.code] = c.ensure("/api/party-groups", "code", g.code, obj{
				"name": g.name,
				"kind": g.kind,
			})
		}
	})
	c.run("territories", func() {
		for _, tr := range []struct{ code, name string }{
			{"JABODETABEK", "Jabodetabek"},
			{"JATIM", "Jawa Timur"},
			{"JABAR", "Jawa Barat"},
			{"JATENG", "Jawa Tengah & DIY"},
		} {
			m.territories[tr.code] = c.ensure("/api/territories", "code", tr.code, obj{
				"name": tr.name,
			})
		}
	})

	// Dimensions (MD-11)
	c.run("dimensions", func() {
		for _, d := range []struct{ code, name, kind string }{
			{"DEPT-OPS", "Operasional & Gudang", "department"},
			{"DEPT-SLS", "Penjualan & Pemasaran", "department"},
			{"DEPT-FIN", "Keuangan & Akuntansi", "department"},
			{"DEPT-PRD", "Produksi & QC", "department"},
			{"PRJ-EKSP", "Proyek Ekspansi Timur", "project"},
		} {
			m.dimensions[d.code] = c.ensure("/api/dimensions", "code", d.code, obj{
				"name": d.name,
				"kind": d.kind,
			})
		}
	})

	// Suppliers (8)
	supData := []struct {
		name, city, term, group string
	}{
		{"PT Sumber Pangan Arunika", "Bekasi", "term-net30", "GR-PABRIK"},
		{"PT Tirta Kencana Sejahtera", "Bogor", "term-net30", "GR-PABRIK"},
		{"CV Bening Bersih Mandiri", "Tangerang", "term-net30", "GR-LOKAL"},
		{"PT Daun Teduh Lestari", "Jakarta", "term-net30", "GR-PABRIK"},
		{"PT Nusa Perangkat Niaga", "Jakarta", "term-net30", "GR-PABRIK"},
		{"CV Kemas Karya Bersama", "Sidoarjo", "term-net30", "GR-LOKAL"},
		{"PT Kopi Nusantara Mandiri", "Temanggung", "term-net30", "GR-LOKAL"},
		{"PT Logistik Cepat Nusantara", "Surabaya", "term-net30", "GR-LOKAL"},
	}
	for i, s := range supData {
		body := obj{
			"name":          s.name,
			"isSupplier":    true,
			"paymentTermId": s.term,
			"addresses":     []obj{{"label": "Kantor Pusat", "addressType": "billing", "address": fmt.Sprintf("Jl. Industri Raya No. %d", 10+i*2), "city": s.city, "isDefault": true}},
			"contacts":      []obj{{"name": fmt.Sprintf("Bagian Penjualan %d", i+1), "isPrimary": true, "email": fmt.Sprintf("sales%d@pemasok.example", i+1), "phone": fmt.Sprintf("02155501%02d", i+1)}},
		}
		if gid := m.partyGroups[s.group]; gid != "" {
			body["groupId"] = gid
		}
		id := c.ensure("/api/parties", "code", fmt.Sprintf("SUP-%03d", i+1), body)
		m.suppliers = append(m.suppliers, id)
	}

	// Customers (14)
	custData := []struct {
		name, city, territory, group string
		branchIdx                    int
		limit                        string
	}{
		{"Toko Maju Bersama", "Jakarta", "JABODETABEK", "GR-RITEL", 0, "40000000"},
		{"Swalayan Cahaya Timur", "Surabaya", "JATIM", "GR-MT", 1, "80000000"},
		{"Minimarket Sinar Pagi", "Jakarta", "JABODETABEK", "GR-RITEL", 0, "35000000"},
		{"Toko Berkah Jaya", "Surabaya", "JATIM", "GR-GROSIR", 1, "60000000"},
		{"UD Rejeki Lancar", "Bekasi", "JABODETABEK", "GR-GROSIR", 0, "50000000"},
		{"Swalayan Pelangi", "Sidoarjo", "JATIM", "GR-MT", 1, "75000000"},
		{"Toko Sumber Rasa", "Depok", "JABODETABEK", "GR-RITEL", 0, "30000000"},
		{"Koperasi Karya Mandiri", "Malang", "JATIM", "GR-GROSIR", 1, "55000000"},
		{"Kios Harapan Baru", "Tangerang", "JABODETABEK", "GR-RITEL", 0, "20000000"},
		{"Toserba Anugerah", "Gresik", "JATIM", "GR-MT", 1, "90000000"},
		{"CV Sentra Niaga Pangan", "Jakarta", "JABODETABEK", "GR-GROSIR", 0, "100000000"},
		{"Toko Serba Ada Bintang", "Surabaya", "JATIM", "GR-RITEL", 1, "35000000"},
		{"Warung Modern Sejahtera", "Bogor", "JABAR", "GR-RITEL", 0, "25000000"},
		{"Minimarket Kartika", "Bandung", "JABAR", "GR-MT", 0, "65000000"},
	}
	// Lookup sales demo user ID so demo customers are owned by sales (C-07).
	var salesOwnerID string
	if users, err := t.admin.tryList("/api/users"); err == nil {
		for _, u := range users {
			if str(u, "email") == "sales@demo.sirkula.local" {
				salesOwnerID = str(u, "id")
				break
			}
		}
	}
	for i, cu := range custData {
		branch := m.branches[cu.branchIdx]
		body := obj{
			"name":          cu.name,
			"isCustomer":    true,
			"branchId":      branch,
			"paymentTermId": "term-net30",
			"creditLimit":   cu.limit,
			"addresses":     []obj{{"label": "Toko Utama", "addressType": "shipping", "address": fmt.Sprintf("Jl. Niaga Utama No. %d", 20+i*3), "city": cu.city, "isDefault": true}},
			"contacts":      []obj{{"name": fmt.Sprintf("PIC Pembelian %d", i+1), "isPrimary": true, "email": fmt.Sprintf("beli%d@pelanggan.example", i+1), "phone": fmt.Sprintf("08120000%04d", i+1)}},
		}
		if salesOwnerID != "" {
			body["ownerId"] = salesOwnerID
		}
		if gid := m.partyGroups[cu.group]; gid != "" {
			body["groupId"] = gid
		}
		if tid := m.territories[cu.territory]; tid != "" {
			body["territoryId"] = tid
		}
		id := c.ensure("/api/parties", "code", fmt.Sprintf("CUS-%03d", i+1), body)
		m.customers = append(m.customers, id)
		m.customerBranch[id] = branch
	}

	// Partner item codes (MD-19)
	c.run("partner-item-codes", func() {
		entries := []obj{
			{"partyId": m.customers[0], "itemId": m.items["MKN-001"], "kind": "customer", "partnerSku": "TMB-BISK-200", "partnerName": "Biskuit Arunika Gandum"},
			{"partyId": m.customers[1], "itemId": m.items["MNM-003"], "kind": "customer", "partnerSku": "SCT-AM-600", "partnerName": "Tirta Kencana 600ml"},
			{"partyId": m.suppliers[0], "itemId": m.items["MKN-001"], "kind": "supplier", "partnerSku": "ARN-BG-200", "partnerName": "Arunika Wheat Biscuit"},
			{"partyId": m.suppliers[1], "itemId": m.items["MNM-001"], "kind": "supplier", "partnerSku": "TKS-TM-350", "partnerName": "Teh Melati 350"},
		}
		for _, e := range entries {
			t.admin.ensureBy("/api/partner-item-codes", func(row obj) bool {
				return str(row, "partyId") == str(e, "partyId") && str(row, "itemId") == str(e, "itemId") && str(row, "kind") == str(e, "kind")
			}, e)
		}
	})

	// Salespeople list
	c.run("salespeople", func() {
		for _, sp := range t.salesManager.list("/api/salespeople") {
			m.salespersonIDs = append(m.salespersonIDs, str(sp, "id"))
		}
	})

	// Price lists (SAL-03)
	c.run("price-lists", func() {
		specs := []struct {
			code, name string
			discount   int
		}{
			{"PL-UMUM", "Daftar Harga Umum 2026", 0},
			{"PL-GROSIR", "Daftar Harga Grosir 2026", 8},
			{"PL-MT", "Daftar Harga Modern Trade 2026", 5},
		}
		for _, s := range specs {
			id := t.salesManager.ensure("/api/price-lists", "code", s.code, obj{
				"name":          s.name,
				"effectiveFrom": monthDay(1, 1),
				"currency":      "IDR",
				"active":        true,
			})
			m.priceLists[s.code] = id
			var items []obj
			for _, p := range products {
				if p.price <= 0 || p.isTemplate {
					continue
				}
				pr := p.price * (100 - s.discount) / 100
				items = append(items, obj{"itemId": m.items[p.sku], "uomId": p.baseUom, "unitPrice": fmt.Sprint(pr)})
			}
			t.salesManager.send("PUT", "/api/price-lists/"+id+"/items", obj{"items": items}, "")
		}
	})

	// Vendor price lists (PUR-10)
	c.run("vendor-price-lists", func() {
		vpl := []struct {
			code     string
			supIdx   int
			sku      string
			leadTime int
			minQty   string
		}{
			{"VPL-ARN-2026", 0, "MKN-001", 5, "24"},
			{"VPL-TKS-2026", 1, "MNM-001", 4, "48"},
			{"VPL-BBM-2026", 2, "KBR-001", 5, "24"},
			{"VPL-DTL-2026", 3, "PRW-001", 7, "12"},
			{"VPL-NPN-2026", 4, "ELK-001", 14, "2"},
			{"VPL-KNM-2026", 6, "BHP-001", 7, "25"},
		}
		for _, v := range vpl {
			t.buyer.ensure("/api/vendor-price-lists", "code", v.code, obj{
				"vendorId":      m.suppliers[v.supIdx],
				"name":          "Daftar Harga Pemasok " + v.code,
				"currency":      "IDR",
				"effectiveFrom": monthDay(1, 1),
				"active":        true,
				"lines": []obj{{
					"itemId":       m.items[v.sku],
					"uomId":        findUom(v.sku),
					"unitPrice":    fmt.Sprint(costOf(v.sku)),
					"minQty":       v.minQty,
					"leadTimeDays": v.leadTime,
				}},
			})
		}
	})

	// Promos (SAL-13)
	c.run("promos", func() {
		promos := []obj{
			{
				"code": "PRM-GROSIR5", "name": "Diskon 5% Pembelian Grosir Min 100 pcs",
				"promoType": "percent_discount", "itemId": m.items["MKN-003"],
				"minQty": "100", "discountPercent": "5", "priority": 10, "stackable": false,
				"startDate": monthDay(1, 1), "endDate": later(60), "active": true,
				"notes": "Promo reguler mi instan",
			},
			{
				"code": "PRM-HEMAT25K", "name": "Potongan Rp 25.000 Min Belanja Rp 500.000",
				"promoType": "fixed_discount",
				"minAmount": "500000", "discountAmount": "25000", "priority": 20, "stackable": true,
				"startDate": monthDay(3, 1), "endDate": later(90), "active": true,
				"notes": "Promo gabungan pelanggan",
			},
			{
				"code": "PRM-GRATIS-TEH", "name": "Beli 24 Air Mineral Gratis 2 Teh Melati",
				"promoType": "free_item", "itemId": m.items["MNM-003"],
				"minQty": "24", "freeItemId": m.items["MNM-001"], "freeQty": "2",
				"priority": 5, "stackable": false,
				"startDate": monthDay(6, 1), "endDate": later(60), "active": true,
				"notes": "Bundling minuman segar",
			},
		}
		for _, pr := range promos {
			code := str(pr, "code")
			t.salesManager.ensure("/api/promos", "code", code, pr)
		}
	})

	// Bank accounts index
	for _, branch := range m.branches {
		for _, b := range c.list("/api/bank-accounts?branchId=" + branch) {
			code := str(b, "code")
			if strings.HasPrefix(code, "BANK") {
				m.banks[branch+":bank"] = str(b, "id")
			} else {
				m.banks[branch+":cash"] = str(b, "id")
			}
		}
	}

	// Withholding tax types (TAX-03)
	c.run("withholding-types", func() {
		for _, w := range []obj{
			{"code": "PPH23-JASA", "name": "PPh 23 Jasa 2%", "ratePercent": "2", "effectiveFrom": monthDay(1, 1), "accountId": account(m.accounts, "2-1310")},
			{"code": "PPH42-SEWA", "name": "PPh 4(2) Sewa Bangunan 10%", "ratePercent": "10", "effectiveFrom": monthDay(1, 1), "accountId": account(m.accounts, "2-1310")},
		} {
			code := str(w, "code")
			id := c.ensure("/api/withholding-types", "code", code, w)
			m.withholding[code] = id
		}
	})

	// Sales settings (SAL-04, 23, 27)
	c.run("sales-settings", func() {
		t.admin.send("PUT", "/api/sales-settings", obj{
			"creditLimitMode":    "warn",
			"maxDiscountPct":     "15",
			"belowCostMode":      "warn",
			"reserveOnOrder":     true,
			"requireSoForDn":     false,
			"defaultMinShelfPct": 20,
		}, "")
	})

	return m
}

func (c *client) branchByID(id string) obj {
	for _, b := range c.list("/api/branches") {
		if str(b, "id") == id {
			return b
		}
	}
	return obj{}
}

func findUom(sku string) string {
	p, ok := findProduct(sku)
	if !ok {
		return "uom-pcs"
	}
	return p.baseUom
}
