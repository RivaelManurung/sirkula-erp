package shared

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultTimezone adalah zona waktu bawaan aplikasi bila pengaturan belum disetel.
const DefaultTimezone = "Asia/Jakarta"

// TodaySQL adalah ekspresi SQL tanggal hari ini menurut zona waktu aplikasi.
const TodaySQL = `(now() AT TIME ZONE COALESCE((SELECT value #>> '{}' FROM system_setting WHERE key = 'timezone'), 'Asia/Jakarta'))::date`

// NowFunc dapat diganti dalam pengujian untuk mematok jam saat ini.
var NowFunc = time.Now

var fallbackJakarta = time.FixedZone("WIB", 7*3600)

// LoadLocation memuat lokasi zona waktu, jatuh kembali ke UTC+7 (WIB) bila kosong atau tidak tersedia.
func LoadLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = DefaultTimezone
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return fallbackJakarta
}

// LookupTimezoneTx membaca pengaturan timezone perusahaan dari database bila tersedia.
func LookupTimezoneTx(ctx context.Context, tx pgx.Tx) string {
	if tx == nil {
		return DefaultTimezone
	}
	var tz string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(value #>> '{}', $1) FROM system_setting WHERE key = 'timezone'`, DefaultTimezone).Scan(&tz); err != nil {
		return DefaultTimezone
	}
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return DefaultTimezone
	}
	return tz
}

// TodayDate mengembalikan tanggal hari ini (YYYY-MM-DD) menurut zona waktu yang diberikan.
func TodayDate(tz string) string {
	loc := LoadLocation(tz)
	return NowFunc().In(loc).Format("2006-01-02")
}

// FormatWIB memformat waktu ke tampilan Indonesia zona WIB.
func FormatWIB(t time.Time) string {
	return t.In(LoadLocation(DefaultTimezone)).Format("02-01-2006 15:04") + " WIB"
}

var idMonthsShort = [...]string{
	"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
	"Jul", "Agu", "Sep", "Okt", "Nov", "Des",
}

// FormatDateID mengubah tanggal ISO (YYYY-MM-DD) ke format "DD MMM YYYY" berbahasa Indonesia.
func FormatDateID(isoDate string) string {
	s := strings.TrimSpace(isoDate)
	if len(s) >= 10 {
		s = s[:10]
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return isoDate
	}
	return t.Format("02") + " " + idMonthsShort[int(t.Month())] + " " + t.Format("2006")
}

// ResolvePostingAt menggabungkan tanggal posting lokal dengan jam saat ini dan mengonversinya ke UTC.
//   - Tanggal hari ini lokal -> sekarang (UTC), selalu <= now()
//   - Tanggal lampau -> akhir hari lokal (23:59:59.999999), selalu < awal hari ini lokal
//   - Tanggal masa depan -> error 400
func ResolvePostingAt(postingDate, tz string) (time.Time, error) {
	loc := LoadLocation(tz)
	nowLocal := NowFunc().In(loc)
	postingDate = strings.TrimSpace(postingDate)
	if postingDate == "" {
		return nowLocal.UTC(), nil
	}
	d, err := time.ParseInLocation("2006-01-02", postingDate, loc)
	if err != nil {
		return time.Time{}, BadRequest("Tanggal posting tidak valid. Gunakan format YYYY-MM-DD.")
	}
	today := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	target := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
	if target.After(today) {
		return time.Time{}, BadRequest("Tanggal posting tidak boleh di masa depan (" + FormatDateID(postingDate) + ").")
	}
	if target.Equal(today) {
		return nowLocal.UTC(), nil
	}
	// Tanggal lampau: akhir hari lokal, dibatasi nowLocal (pasti lebih awal karena target < today).
	return time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 999000000, loc).UTC(), nil
}
