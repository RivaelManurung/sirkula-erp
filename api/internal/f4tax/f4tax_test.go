package f4tax

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestParsePeriodAndDate(t *testing.T) {
	start, end, norm, err := parsePeriod("2026-12")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if norm != "2026-12" || start.Format("2006-01-02") != "2026-12-01" || end.Format("2006-01-02") != "2027-01-01" {
		t.Fatalf("unexpected range: norm=%s start=%s end=%s", norm, start, end)
	}
	for _, bad := range []string{"", "2026-13", "2026-00", "26-12", "2026/12"} {
		if _, _, _, err := parsePeriod(bad); err == nil {
			t.Fatalf("expected error for invalid period %q", bad)
		}
	}
	if _, d, err := parseDate("2026-02-28"); err != nil || d != "2026-02-28" {
		t.Fatalf("unexpected date parse result: d=%q err=%v", d, err)
	}
	if _, _, err := parseDate("28-02-2026"); err == nil {
		t.Fatalf("expected error for invalid date format")
	}
}

func TestRenderCoretaxXMLEscapingAndComment(t *testing.T) {
	in := []coretaxTaxInvoice{
		{
			TaxInvoiceDate: "2026-12-15",
			TaxInvoiceOpt:  "Normal",
			TrxCode:        "04",
			RefDesc:        "INV-001",
			BuyerTIN:       "0123456789012345",
			BuyerName:      "PT Maju & Mundur <Test>",
			BuyerIDOpt:     "TIN",
			DPP:            formatDecimalFixed2(decimal.RequireFromString("1000000.5")),
			VAT:            formatDecimalFixed2(decimal.RequireFromString("110000.055")),
			GoodServiceList: []coretaxLineItemXML{
				{
					Code:      "SKU-1",
					Name:      `Barang "A" & 'B'`,
					Price:     "1000000.50",
					Qty:       "1.00",
					TotalDisc: "0.00",
					TaxBase:   "1000000.50",
					VATRate:   "11.00",
					VAT:       "110000.06",
				},
			},
		},
	}

	b, err := renderCoretaxXML(in)
	if err != nil {
		t.Fatalf("renderCoretaxXML failed: %v", err)
	}
	s := string(b)
	if !strings.Contains(s, "VERIFIED=false (Lampiran A V-07: skema XML Coretax resmi belum diambil/diverifikasi)") {
		t.Fatalf("missing unverified V-07 comment in XML:\n%s", s)
	}
	if !strings.Contains(s, "PT Maju &amp; Mundur &lt;Test&gt;") {
		t.Fatalf("buyer name was not properly XML escaped:\n%s", s)
	}
	if !strings.Contains(s, "<DPP>1000000.50</DPP>") || !strings.Contains(s, "<VAT>110000.06</VAT>") {
		t.Fatalf("expected 2-decimal dot-formatted numbers in XML:\n%s", s)
	}

	// Ensure XML parses back cleanly.
	var decoded coretaxTaxInvoiceBulk
	if err := xml.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("generated XML failed to unmarshal: %v", err)
	}
	if len(decoded.ListOfFactor) != 1 || decoded.ListOfFactor[0].BuyerName != "PT Maju & Mundur <Test>" {
		t.Fatalf("unexpected decoded XML: %+v", decoded)
	}
}

func TestRollForwardToBusinessDay(t *testing.T) {
	holidays := map[string]bool{
		"2026-12-21": true, // Monday holiday
	}
	// Saturday 2026-12-19 -> Sunday 20 -> Monday 21 (holiday) -> Tuesday 22.
	sat := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	got := rollForwardToBusinessDay(sat, holidays)
	if got.Format("2006-01-02") != "2026-12-22" {
		t.Fatalf("expected 2026-12-22, got %s", got.Format("2006-01-02"))
	}
	// Weekday not in holidays stays unchanged.
	wed := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	if got := rollForwardToBusinessDay(wed, holidays); got.Format("2006-01-02") != "2026-12-23" {
		t.Fatalf("expected 2026-12-23, got %s", got.Format("2006-01-02"))
	}
}

func TestBuildUnificationCSVNeutralizesFormula(t *testing.T) {
	csvBytes, err := buildUnificationCSV([]UnificationSlip{
		{
			Source:          "tax_withholding_slip",
			ID:              "slip-1",
			BranchID:        "br-1",
			DocDate:         "2026-12-10",
			ReferenceNumber: "=CMD|' /C calc'!A0",
			PartyID:         "p-1",
			PartyName:       "+PT Bahaya",
			PartyNPWP:       "0123",
			BaseAmount:      "1000000.00",
			TaxAmount:       "20000.00",
			Notes:           "@formula",
		},
	})
	if err != nil {
		t.Fatalf("buildUnificationCSV failed: %v", err)
	}
	out := string(csvBytes)
	for _, needle := range []string{"'=CMD", "'+PT Bahaya", "'@formula"} {
		if !strings.Contains(out, needle) {
			t.Fatalf("expected formula neutralization %q in CSV:\n%s", needle, out)
		}
	}
}
