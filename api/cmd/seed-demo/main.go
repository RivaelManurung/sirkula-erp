// Command seed-demo fills a running Sirkula API with fictional demo data
// representing a distributor company running for roughly 12 months.
//
// Everything goes through the public HTTP API, so permissions, numbering,
// stock ledger, and journals behave exactly as they do for real users.
// It is safe to run repeatedly: master data is matched by code/key and
// documents by idempotency markers stored in /api/system/seed-markers.
//
//	SEED_ADMIN_EMAIL=... SEED_ADMIN_PASSWORD=... SEED_DEMO_PASSWORD=... go run ./cmd/seed-demo
//
// Never run this against a real company database: posted ledger entries cannot
// be deleted. Non-loopback targets are refused unless -allow-remote is given.
package main

import (
	"flag"
	"log"
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
)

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

	stats := newStats()
	admin := newClient(strings.TrimRight(*base, "/"), *origin, stats)
	stats.admin = admin
	defer func() {
		if r := recover(); r != nil {
			log.Fatalf("seed stopped: %v", r)
		}
	}()

	admin.login(email, password)
	admin.seedPeriods()
	staff := admin.seedStaff(demoPassword)
	m := admin.seedMasters(staff)
	seedFinance(staff, m)
	staff.warehouse.seedOpeningStock(m)
	seedPurchasing(staff, m)
	seedProduction(staff, m)
	seedSales(staff, m)
	staff.warehouse.seedWarehouseOps(staff, m)
	seedPendingApproval(staff, m)
	seedCRM(staff, m)
	seedHR(staff, m)
	seedSettings(staff, m)
	seedExtras(staff, m)
	seedChannels(staff, m)
	admin.verifyInvariants()

	// Print summary
	log.Print("")
	log.Print("=== SUMMARY (records created) ===")
	mods := make([]string, 0, len(stats.created))
	total := 0
	for k, v := range stats.created {
		mods = append(mods, k)
		total += v
	}
	sort.Strings(mods)
	for _, k := range mods {
		log.Printf("  %-22s %d", k, stats.created[k])
	}
	log.Printf("  %-22s %d", "TOTAL", total)

	if len(stats.issues) > 0 {
		log.Printf("")
		log.Printf("=== ISSUES (%d) ===", len(stats.issues))
		for _, is := range stats.issues {
			log.Printf("  [%s] %s: %s", is.module, is.step, is.err)
		}
	}
	log.Printf("done: %d records created (0 means everything already existed)", total)
}
