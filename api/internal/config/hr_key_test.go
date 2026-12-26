package config

import (
	"slices"
	"testing"
)

// Data karyawan tidak boleh ikut hilang saat rahasia sesi atau cadangan diganti.
func TestHRSecrets(t *testing.T) {
	c := &Config{SessionSecret: "sesi", BackupPassphrase: "cadangan"}
	if got := c.HRSecrets(); !slices.Equal(got, []string{"sesi", "cadangan"}) {
		t.Fatalf("tanpa HR_DATA_KEY: %v", got)
	}
	c.HRDataKey = "kunci-sdm"
	if got := c.HRSecrets(); !slices.Equal(got, []string{"kunci-sdm"}) {
		t.Fatalf("dengan HR_DATA_KEY: %v", got)
	}
}
