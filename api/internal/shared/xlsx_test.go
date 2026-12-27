package shared

import (
	"bytes"
	"strings"
	"testing"
)

func TestBuildAndParseSafeXLSX(t *testing.T) {
	headers := []string{"SKU", "Nama", "Formula"}
	rows := [][]string{
		{"BRG-01", "Widget & Co <A>", "=SUM(A1:A10)"},
		{"BRG-02", "+1+1", "-2+3"},
		{"BRG-03", "@cmd", "Normal"},
	}
	data, err := BuildSafeXLSX("Barang: [Test]/1234567890123456789012345", headers, rows)
	if err != nil {
		t.Fatalf("BuildSafeXLSX: %v", err)
	}
	if len(data) < 4 || string(data[:2]) != "PK" {
		t.Fatalf("expected zip/xlsx magic bytes")
	}
	// Ensure no formula tag <f> was emitted anywhere in the archive bytes.
	if bytes.Contains(data, []byte("<f>")) {
		t.Fatalf("unexpected formula element <f> in xlsx output")
	}

	parsed, err := ParseXLSX(data)
	if err != nil {
		t.Fatalf("ParseXLSX: %v", err)
	}
	if len(parsed) != 4 {
		t.Fatalf("want 4 rows (1 header + 3 data), got %d", len(parsed))
	}
	if parsed[0][0] != "SKU" || parsed[0][1] != "Nama" || parsed[0][2] != "Formula" {
		t.Fatalf("unexpected header: %#v", parsed[0])
	}
	if parsed[1][1] != "Widget & Co <A>" {
		t.Fatalf("XML escaping roundtrip failed: got %q", parsed[1][1])
	}
	if !strings.HasPrefix(parsed[1][2], "'=") {
		t.Fatalf("formula injection not neutralized: got %q", parsed[1][2])
	}
	if !strings.HasPrefix(parsed[2][1], "'+") || !strings.HasPrefix(parsed[2][2], "'-") {
		t.Fatalf("leading +/- not neutralized: got %#v", parsed[2])
	}
	if !strings.HasPrefix(parsed[3][1], "'@") {
		t.Fatalf("leading @ not neutralized: got %q", parsed[3][1])
	}
}
