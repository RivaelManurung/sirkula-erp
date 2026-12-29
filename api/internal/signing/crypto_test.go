package signing

import (
	"testing"
	"time"
)

// Vektor uji RFC 6238 (SHA-1), dipotong menjadi 6 digit.
func TestTOTPRFCVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := totpAt(secret, unix/totpPeriod); got != want {
			t.Errorf("t=%d: %s, want %s", unix, got, want)
		}
	}
}

func TestMatchTOTPRejectsReuse(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1234567890, 0)
	step, ok := matchTOTP(secret, "005924", now, 0)
	if !ok {
		t.Fatal("kode yang benar ditolak")
	}
	if _, ok := matchTOTP(secret, "005924", now, step); ok {
		t.Fatal("kode bekas diterima")
	}
	if _, ok := matchTOTP(secret, "005924", now.Add(5*time.Minute), 0); ok {
		t.Fatal("kode kedaluwarsa diterima")
	}
}

func TestSealBoundToUserAndMACSensitive(t *testing.T) {
	key := []byte("kunci-uji-kunci-uji-kunci-uji-32")
	sealed, err := seal(key, []byte("rahasia"), "user-a")
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := open(key, sealed, "user-a"); err != nil || string(plain) != "rahasia" {
		t.Fatalf("buka: %q %v", plain, err)
	}
	if _, err := open(key, sealed, "user-b"); err == nil {
		t.Fatal("rahasia pengguna lain bisa dibuka")
	}
	if recordMAC(key, "ab", "c") == recordMAC(key, "a", "bc") {
		t.Fatal("batas antar bagian tidak dikunci")
	}
}
