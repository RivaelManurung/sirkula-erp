// Command seed-demo fills a running Sirkula API with fictional demo data.
//
// Everything goes through the public HTTP API, so permissions, numbering,
// stock ledger and journals behave exactly as they do for real users.
// It is safe to run repeatedly: master data is matched by code and documents
// by a "[seed:...]" marker in their notes.
//
//	SEED_ADMIN_EMAIL=... SEED_ADMIN_PASSWORD=... SEED_DEMO_PASSWORD=... go run ./cmd/seed-demo
//
// Transactions are entered by one demo account per role (purchasing, warehouse,
// finance, owner) because the administrator may not post stock by design. Those
// accounts share SEED_DEMO_PASSWORD and can be used to try each role.
//
// Never run this against a real company database: posted ledger entries cannot
// be deleted. Non-loopback targets are refused unless -allow-remote is given.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"
)

type obj = map[string]any

type client struct {
	base    string
	origin  string
	http    *http.Client
	created *int
	docs    map[string]map[string]obj // endpoint -> marker -> detail
}

func main() {
	log.SetFlags(0)
	base := flag.String("api", "http://127.0.0.1:4600", "base URL of the running API")
	origin := flag.String("origin", "http://127.0.0.1:4500", "trusted web origin sent with requests")
	allowRemote := flag.Bool("allow-remote", false, "allow a non-loopback API (writes permanent demo ledger entries there)")
	flag.Parse()

	u, err := url.Parse(*base)
	if err != nil || u.Host == "" {
		log.Fatalf("invalid -api URL %q", *base)
	}
	if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) && !*allowRemote {
		log.Fatalf("refusing to seed %s: not a local address (use -allow-remote if this is really a demo server)", u.Host)
	}
	email, password := os.Getenv("SEED_ADMIN_EMAIL"), os.Getenv("SEED_ADMIN_PASSWORD")
	if email == "" || password == "" {
		log.Fatal("SEED_ADMIN_EMAIL and SEED_ADMIN_PASSWORD must be set")
	}
	demoPassword := os.Getenv("SEED_DEMO_PASSWORD")
	if demoPassword == "" {
		log.Fatal("SEED_DEMO_PASSWORD must be set (password for the demo role accounts)")
	}

	created := 0
	c := newClient(strings.TrimRight(*base, "/"), *origin, &created, map[string]map[string]obj{})
	defer func() {
		// Domain helpers panic on the first failed request so no step runs on bad input.
		if r := recover(); r != nil {
			log.Fatalf("seed stopped: %v", r)
		}
	}()

	c.login(email, password)
	c.seedPeriods()
	staff := c.seedStaff(demoPassword)
	m := c.seedMasters()
	c.seedFinance(m)
	staff.warehouse.seedOpeningStock(m)
	seedPurchasing(staff, m)
	staff.warehouse.seedWarehouseOps(m)
	seedPendingApproval(c, staff.buyer, m)
	c.verifyInvariants()
	log.Printf("done: %d records created (0 means everything already existed)", created)
}

func newClient(base, origin string, created *int, docs map[string]map[string]obj) *client {
	jar, _ := cookiejar.New(nil)
	return &client{base: base, origin: origin, http: &http.Client{Jar: jar, Timeout: 60 * time.Second}, created: created, docs: docs}
}

func (c *client) login(email, password string) {
	c.send("POST", "/api/auth/login", obj{"email": email, "password": password}, "")
}

// ---- demo staff ----

type team struct{ buyer, warehouse, finance *client }

func (c *client) seedStaff(password string) team {
	log.Print("demo staff accounts")
	var branches []string
	for _, b := range c.list("/api/branches") {
		branches = append(branches, str(b, "id"))
	}
	signIn := func(name, email, role string) *client {
		c.ensure("/api/users", "email", email, obj{
			"name": name, "password": password, "roleIds": []string{role}, "branchIds": branches, "reason": "data contoh",
		})
		session := newClient(c.base, c.origin, c.created, c.docs)
		session.login(email, password)
		return session
	}
	signIn("Pemilik (Contoh)", "owner@demo.sirkula.local", "role-pemilik")
	return team{
		buyer:     signIn("Staf Pembelian (Contoh)", "buyer@demo.sirkula.local", "role-pembelian"),
		warehouse: signIn("Staf Gudang (Contoh)", "warehouse@demo.sirkula.local", "role-gudang"),
		finance:   signIn("Staf Keuangan (Contoh)", "finance@demo.sirkula.local", "role-finance"),
	}
}

// ---- HTTP helpers ----

func (c *client) send(method, path string, body any, idempotencyKey string) obj {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			panic(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		panic(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.origin)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		panic(fmt.Sprintf("%s %s: %v", method, path, err))
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		panic(fmt.Sprintf("%s %s: %v", method, path, err))
	}
	if res.StatusCode >= 300 {
		panic(fmt.Sprintf("%s %s: %d %s", method, path, res.StatusCode, raw))
	}
	out := obj{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			panic(fmt.Sprintf("%s %s: invalid JSON: %v", method, path, err))
		}
	}
	return out
}

// record unwraps the optional {"data": {...}} envelope.
func record(o obj) obj {
	if data, ok := o["data"].(obj); ok {
		return data
	}
	return o
}

func (c *client) list(path string) []obj {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	raw, _ := c.send("GET", path+sep+"limit=200", nil, "")["data"].([]any)
	out := make([]obj, 0, len(raw))
	for _, item := range raw {
		out = append(out, item.(obj))
	}
	return out
}

func str(o obj, key string) string {
	s, _ := o[key].(string)
	return s
}

// ensure returns the id of the record whose key field equals value, creating it if missing.
func (c *client) ensure(path, key, value string, body obj) string {
	for _, row := range c.list(path) {
		if strings.EqualFold(str(row, key), value) {
			return str(row, "id")
		}
	}
	body[key] = value
	created := record(c.send("POST", path, body, ""))
	(*c.created)++
	return str(created, "id")
}

// ---- document helpers ----

// document creates a draft once, identified by a marker stored in field.
func (c *client) document(path, marker, field string, body obj) obj {
	tag := "[seed:" + marker + "]"
	index, ok := c.docs[path]
	if !ok {
		index = map[string]obj{}
		for _, row := range c.list(path) {
			detail := record(c.send("GET", path+"/"+str(row, "id"), nil, ""))
			for _, f := range []string{"notes", "memo", "reason", "description"} {
				text := str(detail, f)
				if start := strings.Index(text, "[seed:"); start >= 0 {
					if end := strings.Index(text[start:], "]"); end >= 0 {
						index[text[start:start+end+1]] = detail
					}
				}
			}
		}
		c.docs[path] = index
	}
	if found, ok := index[tag]; ok {
		return record(c.send("GET", path+"/"+str(found, "id"), nil, ""))
	}
	body[field] = strings.TrimSpace(str(body, field) + " " + tag)
	created := record(c.send("POST", path, body, ""))
	index[tag] = created
	(*c.created)++
	return record(c.send("GET", path+"/"+str(created, "id"), nil, ""))
}

// transition runs verb (post, dispatch, submit) when the document is still in status from.
func (c *client) transition(path string, doc obj, from, verb string) obj {
	if str(doc, "status") != from {
		return doc
	}
	id := str(doc, "id")
	c.send("POST", path+"/"+id+"/"+verb, obj{"version": doc["version"]}, "seed-"+verb+"-"+id)
	return record(c.send("GET", path+"/"+id, nil, ""))
}

func (c *client) post(path, marker, field string, body obj) obj {
	return c.transition(path, c.document(path, marker, field, body), "draft", "post")
}

func lines(doc obj) []obj {
	raw, _ := doc["lines"].([]any)
	out := make([]obj, 0, len(raw))
	for _, l := range raw {
		out = append(out, l.(obj))
	}
	return out
}

// day returns a date n days ago, never earlier than the seeded fiscal year.
func day(n int) string {
	now := time.Now()
	d := now.AddDate(0, 0, -n)
	if d.Year() < now.Year() {
		d = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, d.Location())
	}
	return d.Format("2006-01-02")
}

func later(days int) string { return time.Now().AddDate(0, 0, days).Format("2006-01-02") }

func dated(n int, body obj) obj {
	body["docDate"], body["postingDate"] = day(n), day(n)
	return body
}

// ---- accounting periods ----

// seedPeriods opens the monthly periods covering every backdated document.
func (c *client) seedPeriods() {
	now := time.Now()
	first, err := time.Parse("2006-01-02", day(60))
	if err != nil {
		panic(err)
	}
	for m := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC); m.Format("2006-01") <= now.Format("2006-01"); m = m.AddDate(0, 1, 0) {
		c.ensure("/api/periods", "code", m.Format("2006-01"), obj{
			"name":      "Periode " + m.Format("2006-01"),
			"startDate": m.Format("2006-01-02"),
			"endDate":   m.AddDate(0, 1, -1).Format("2006-01-02"),
		})
	}
}

// ---- master data ----

type product struct {
	sku, name, category string
	cost                int
	batch, serial, dus  bool
}

var products = []product{
	{"MKN-001", "Biskuit Gandum Arunika 200 g", "MKN", 7500, true, false, true},
	{"MKN-002", "Wafer Cokelat Arunika 130 g", "MKN", 6200, true, false, true},
	{"MKN-003", "Mi Instan Kaldu Sapta 85 g", "MKN", 2400, true, false, true},
	{"MKN-004", "Sereal Jagung Sapta 300 g", "MKN", 21500, true, false, false},
	{"MNM-001", "Teh Melati Lembayung 350 ml", "MNM", 3100, true, false, true},
	{"MNM-002", "Jus Jambu Lembayung 1 L", "MNM", 14800, true, false, false},
	{"MNM-003", "Air Mineral Tirta Kencana 600 ml", "MNM", 1900, true, false, true},
	{"MNM-004", "Susu UHT Padang Rumput 1 L", "MNM", 16200, true, false, true},
	{"KBR-001", "Sabun Cuci Piring Bening 750 ml", "KBR", 11800, true, false, false},
	{"KBR-002", "Deterjen Bubuk Bening 1 kg", "KBR", 19400, true, false, false},
	{"KBR-003", "Pembersih Lantai Segara 800 ml", "KBR", 12600, true, false, false},
	{"KBR-004", "Tisu Gulung Awan isi 6", "KBR", 17900, false, false, false},
	{"PRW-001", "Sampo Daun Teduh 340 ml", "PRW", 24500, true, false, false},
	{"PRW-002", "Pasta Gigi Daun Teduh 160 g", "PRW", 9800, true, false, true},
	{"PRW-003", "Losion Tangan Daun Teduh 200 ml", "PRW", 15700, true, false, false},
	{"ELK-001", "Pemindai Barcode Nusa S1", "ELK", 385000, false, true, false},
	{"ELK-002", "Printer Struk Nusa P58", "ELK", 540000, false, true, false},
	{"ELK-003", "Timbangan Digital Nusa 30 kg", "ELK", 465000, false, true, false},
	{"ATK-001", "Lakban Bening 48 mm", "ATK", 8300, false, false, false},
	{"ATK-002", "Kardus Kemas Sedang", "ATK", 4100, false, false, false},
}

type masters struct {
	branches   []string
	warehouses map[string]string // branch id -> regular warehouse id
	items      map[string]string // sku -> id
	suppliers  []string
}

func (c *client) seedMasters() masters {
	log.Print("master data")
	m := masters{warehouses: map[string]string{}, items: map[string]string{}}
	for _, b := range c.list("/api/branches") {
		m.branches = append(m.branches, str(b, "id"))
		m.warehouses[str(b, "id")] = str(b, "defaultWarehouseId")
	}
	if len(m.branches) < 2 {
		panic("expected the two seeded branches")
	}

	categories := map[string]string{}
	for _, k := range [][2]string{{"MKN", "Makanan"}, {"MNM", "Minuman"}, {"KBR", "Kebersihan"}, {"PRW", "Perawatan Diri"}, {"ELK", "Perangkat Toko"}, {"ATK", "Perlengkapan Kemas"}} {
		categories[k[0]] = c.ensure("/api/item-categories", "code", k[0], obj{"name": k[1]})
	}
	for _, p := range products {
		before := *c.created
		body := obj{
			"name": p.name, "categoryId": categories[p.category], "itemType": "stock", "baseUomId": "uom-pcs",
			"hasBatch": p.batch, "hasExpiry": p.batch, "hasSerial": p.serial,
		}
		if p.batch {
			body["shelfLifeDays"], body["minShelfLifeDays"] = 365, 60
		}
		m.items[p.sku] = c.ensure("/api/items", "sku", p.sku, body)
		if p.dus && *c.created > before {
			c.send("PUT", "/api/items/"+m.items[p.sku]+"/uoms", obj{"uoms": []obj{{"uomId": "uom-dus", "conversionFactor": "24"}}}, "")
		}
	}

	for i, name := range []string{"PT Sumber Pangan Arunika", "PT Tirta Kencana Sejahtera", "CV Bening Bersih Mandiri", "PT Daun Teduh Lestari", "PT Nusa Perangkat Niaga", "CV Kemas Karya Bersama"} {
		id := c.ensure("/api/parties", "code", fmt.Sprintf("SUP-%03d", i+1), obj{
			"name": name, "isSupplier": true, "paymentTermId": "term-net30",
			"addresses": []obj{{"label": "Kantor", "addressType": "billing", "address": fmt.Sprintf("Jl. Contoh Industri No. %d", 10+i), "city": "Bekasi", "isDefault": true}},
			"contacts":  []obj{{"name": "Bagian Penjualan", "isPrimary": true, "email": fmt.Sprintf("sales%d@pemasok.example", i+1)}},
		})
		m.suppliers = append(m.suppliers, id)
	}
	for i, name := range []string{"Toko Maju Bersama", "Swalayan Cahaya Timur", "Minimarket Sinar Pagi", "Toko Berkah Jaya", "UD Rejeki Lancar", "Swalayan Pelangi", "Toko Sumber Rasa", "Koperasi Karya Mandiri", "Kios Harapan Baru", "Toserba Anugerah"} {
		city, branch := "Jakarta", m.branches[0]
		if i%2 == 1 {
			city, branch = "Surabaya", m.branches[1]
		}
		c.ensure("/api/parties", "code", fmt.Sprintf("CUS-%03d", i+1), obj{
			"name": name, "isCustomer": true, "branchId": branch, "paymentTermId": "term-net30", "creditLimit": "25000000",
			"addresses": []obj{{"label": "Toko", "addressType": "shipping", "address": fmt.Sprintf("Jl. Contoh Niaga No. %d", 20+i), "city": city, "isDefault": true}},
		})
	}
	return m
}

// ---- finance ----

func (c *client) seedFinance(m masters) {
	log.Print("cash and bank")
	accounts := map[string]string{}
	for _, a := range c.list("/api/accounts") {
		accounts[str(a, "code")] = str(a, "id")
	}
	for i, branch := range m.branches {
		banks := map[string]string{}
		for _, b := range c.list("/api/bank-accounts?branchId=" + branch) {
			code := str(b, "code")
			switch {
			case strings.HasPrefix(code, "BANK"):
				banks["bank"] = str(b, "id")
			default:
				banks["cash"] = str(b, "id")
			}
		}
		c.post("/api/cash-transactions", fmt.Sprintf("capital-%d", i), "description", dated(60, obj{
			"branchId": branch, "bankAccountId": banks["bank"], "direction": "masuk", "amount": "750000000",
			"offsetAccountId": accounts["3-1000"], "description": "Setoran modal awal",
		}))
		c.post("/api/cash-transfers", fmt.Sprintf("petty-%d", i), "description", dated(55, obj{
			"branchId": branch, "fromBankAccountId": banks["bank"], "toBankAccountId": banks["cash"],
			"amount": "10000000", "description": "Isi kas kecil",
		}))
	}
}

// ---- opening stock ----

func (c *client) seedOpeningStock(m masters) {
	log.Print("opening stock")
	for b, branch := range m.branches {
		var rows []obj
		for i, p := range products {
			qty := 48 + (i*17+b*29)%180
			if p.serial {
				qty = 3
			}
			line := obj{
				"itemId": m.items[p.sku], "warehouseId": m.warehouses[branch], "uomId": "uom-pcs",
				"qty": fmt.Sprint(qty), "unitCost": fmt.Sprint(p.cost),
			}
			switch {
			case p.serial:
				var alloc []obj
				for n := 1; n <= qty; n++ {
					alloc = append(alloc, obj{"serialNo": fmt.Sprintf("%s-%d%03d", p.sku, b+1, n), "baseQty": "1"})
				}
				line["allocations"] = alloc
			case p.batch:
				// Some batches expire soon so expiry screens have something to show.
				expiry := 120 + (i*31)%420
				if i%6 == 0 {
					expiry = 25 + i
				}
				line["allocations"] = []obj{{"batchNo": fmt.Sprintf("%s-A%d", p.sku, b+1), "expiryDate": later(expiry), "baseQty": fmt.Sprint(qty)}}
			}
			rows = append(rows, line)
		}
		c.post("/api/stock-openings", fmt.Sprintf("opening-%d", b), "notes", dated(50, obj{"branchId": branch, "lines": rows}))
	}
}

// ---- purchasing ----

type buy struct {
	sku   string
	qty   int
	taxed bool
}

type scenario struct {
	key      string
	supplier int
	age      int
	buys     []buy
	received int // percent of ordered quantity, 0 = goods not yet received
	billed   bool
	paid     int // percent of the bill
	returned int // quantity of the first line sent back
}

var scenarios = []scenario{
	{"paid", 0, 40, []buy{{"MKN-001", 240, true}, {"MKN-002", 240, true}}, 100, true, 100, 0},
	{"partial", 1, 25, []buy{{"MNM-003", 960, true}, {"MNM-001", 480, true}}, 60, true, 0, 0},
	{"unbilled", 2, 8, []buy{{"KBR-001", 120, true}, {"KBR-002", 100, true}}, 100, false, 0, 0},
	{"open", 3, 3, []buy{{"PRW-001", 96, true}, {"PRW-002", 144, true}}, 0, false, 0, 0},
	{"returned", 5, 18, []buy{{"ATK-001", 200, false}, {"ATK-002", 500, false}}, 100, true, 50, 20},
	{"devices", 4, 14, []buy{{"ELK-001", 4, true}, {"ELK-002", 2, true}}, 100, true, 0, 0},
}

func cost(sku string) int {
	for _, p := range products {
		if p.sku == sku {
			return p.cost
		}
	}
	panic("unknown sku " + sku)
}

func allocations(sku, key string, qty int) []obj {
	for _, p := range products {
		if p.sku != sku {
			continue
		}
		if p.serial {
			var out []obj
			for n := 1; n <= qty; n++ {
				out = append(out, obj{"serialNo": fmt.Sprintf("%s-%s-%02d", sku, strings.ToUpper(key), n), "baseQty": "1"})
			}
			return out
		}
		if p.batch {
			return []obj{{"batchNo": sku + "-" + strings.ToUpper(key), "expiryDate": later(300), "baseQty": fmt.Sprint(qty)}}
		}
	}
	return nil
}

func seedPurchasing(staff team, m masters) {
	log.Print("purchasing")
	branch := m.branches[0]
	warehouse := m.warehouses[branch]
	bank := ""
	for _, b := range staff.finance.list("/api/bank-accounts?branchId=" + branch) {
		if strings.HasPrefix(str(b, "code"), "BANK") {
			bank = str(b, "id")
		}
	}

	staff.buyer.post("/api/purchase-requests", "request", "notes", obj{
		"branchId": branch, "docDate": day(2), "neededDate": later(10), "notes": "Restok minuman",
		"lines": []obj{{"itemId": m.items["MNM-004"], "uomId": "uom-pcs", "qty": "240"}},
	})

	for _, s := range scenarios {
		supplier := m.suppliers[s.supplier]
		var orderLines []obj
		for _, b := range s.buys {
			line := obj{"itemId": m.items[b.sku], "uomId": "uom-pcs", "qty": fmt.Sprint(b.qty), "unitPrice": fmt.Sprint(cost(b.sku))}
			if b.taxed {
				line["taxCodeId"] = "tax-ppn-umum"
			}
			orderLines = append(orderLines, line)
		}
		po := staff.buyer.post("/api/purchase-orders", "po-"+s.key, "notes", dated(s.age, obj{
			"branchId": branch, "vendorId": supplier, "paymentTermId": "term-net30", "warehouseId": warehouse, "lines": orderLines,
		}))
		if s.received == 0 {
			continue
		}

		var receiptLines []obj
		for i, l := range lines(po) {
			b := s.buys[i]
			qty := b.qty * s.received / 100
			line := obj{"poLineId": str(l, "id"), "qtyReceived": fmt.Sprint(qty)}
			if alloc := allocations(b.sku, s.key, qty); alloc != nil {
				line["allocations"] = alloc
			}
			receiptLines = append(receiptLines, line)
		}
		receipt := staff.warehouse.post("/api/goods-receipts", "gr-"+s.key, "notes", dated(s.age-1, obj{
			"branchId": branch, "vendorId": supplier, "poId": str(po, "id"), "warehouseId": warehouse, "lines": receiptLines,
		}))
		if !s.billed {
			continue
		}

		var billLines []obj
		for i, l := range lines(receipt) {
			b := s.buys[i]
			line := obj{
				"itemId": m.items[b.sku], "uomId": "uom-pcs", "qty": fmt.Sprint(b.qty * s.received / 100),
				"unitPrice": fmt.Sprint(cost(b.sku)), "poLineId": str(lines(po)[i], "id"), "receiptLineId": str(l, "id"),
			}
			if b.taxed {
				line["taxCodeId"] = "tax-ppn-umum"
			}
			billLines = append(billLines, line)
		}
		bill := staff.finance.post("/api/vendor-bills", "bill-"+s.key, "notes", dated(s.age-2, obj{
			"branchId": branch, "vendorId": supplier, "vendorBillNo": "INV-" + strings.ToUpper(s.key),
			"poId": str(po, "id"), "paymentTermId": "term-net30", "lines": billLines,
		}))

		if s.paid > 0 {
			var total float64 // whole rupiah demo amounts only; never used for accounting
			if _, err := fmt.Sscan(str(bill, "amountPayable"), &total); err != nil {
				panic("bill without amountPayable: " + s.key)
			}
			amount := fmt.Sprintf("%.0f", total*float64(s.paid)/100)
			staff.finance.post("/api/payments", "pay-"+s.key, "notes", dated(s.age-3, obj{
				"branchId": branch, "vendorId": supplier, "kind": "payment", "bankAccountId": bank, "amount": amount,
				"allocations": []obj{{"billId": str(bill, "id"), "amount": amount}},
			}))
		}
		if s.returned > 0 {
			staff.finance.post("/api/purchase-returns", "return-"+s.key, "notes", dated(s.age-4, obj{
				"receiptId": str(receipt, "id"), "reason": "Kemasan rusak",
				"lines": []obj{{"receiptLineId": str(lines(receipt)[0], "id"), "qty": fmt.Sprint(s.returned)}},
			}))
		}
	}
}

// ---- warehouse operations ----

func (c *client) seedWarehouseOps(m masters) {
	log.Print("transfers and adjustments")
	from, to := m.warehouses[m.branches[0]], m.warehouses[m.branches[1]]
	// Stock movements here are dated today: the ledger refuses to post an item
	// earlier than its latest movement (BR-02).
	transfer := func(marker string, sku string, qty int) obj {
		doc := c.document("/api/stock-transfers", marker, "notes", dated(0, obj{
			"sourceWarehouseId": from, "destWarehouseId": to,
			"lines": []obj{{"itemId": m.items[sku], "uomId": "uom-pcs", "qty": fmt.Sprint(qty)}},
		}))
		return c.transition("/api/stock-transfers", doc, "draft", "dispatch")
	}

	done := transfer("transfer-received", "KBR-004", 24)
	if str(done, "status") == "dispatched" {
		c.send("POST", "/api/stock-transfers/"+str(done, "id")+"/receive", obj{
			"version": done["version"], "postingDate": day(0),
			"lines": []obj{{"lineId": str(lines(done)[0], "id"), "receivedBaseQty": "24"}},
		}, "seed-receive-"+str(done, "id"))
	}
	transfer("transfer-transit", "ATK-002", 30)

	c.post("/api/stock-adjustments", "adjustment", "notes", dated(0, obj{
		"branchId": m.branches[0], "reason": "Barang rusak saat bongkar muat",
		"lines": []obj{{"itemId": m.items["KBR-004"], "warehouseId": from, "uomId": "uom-pcs", "qtyDelta": "-3"}},
	}))
}

// seedPendingApproval leaves one large order waiting in the approval inbox.
func seedPendingApproval(admin, buyer *client, m masters) {
	log.Print("approval inbox")
	hasRule := false
	for _, r := range admin.list("/api/approval-rules?docType=purchase_order") {
		hasRule = hasRule || str(r, "docType") == "purchase_order"
	}
	if !hasRule {
		admin.send("POST", "/api/approval-rules", obj{"docType": "purchase_order", "minAmount": "50000000", "roleId": "role-pemilik"}, "")
		(*admin.created)++
	}
	po := buyer.document("/api/purchase-orders", "po-approval", "notes", dated(0, obj{
		"branchId": m.branches[0], "vendorId": m.suppliers[4], "paymentTermId": "term-net30", "warehouseId": m.warehouses[m.branches[0]],
		"lines": []obj{{"itemId": m.items["ELK-002"], "uomId": "uom-pcs", "qty": "120", "unitPrice": "540000", "taxCodeId": "tax-ppn-umum"}},
	}))
	buyer.transition("/api/purchase-orders", po, "draft", "submit")
}

func (c *client) verifyInvariants() {
	report := c.send("GET", "/api/system/invariants", nil, "")
	if ok, _ := report["ok"].(bool); !ok {
		raw, _ := json.Marshal(report)
		panic("ledger invariants failed after seeding: " + string(raw))
	}
	log.Print("ledger invariants OK")
}
