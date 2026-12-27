package shared_test

import (
	"encoding/json"
	"strings"
	"testing"

	"sirkula/api/internal/shared"
)

func TestParseAndBuildListQuery(t *testing.T) {
	specs := map[string]shared.FilterFieldSpec{
		"name":       {Column: "name", Type: shared.FieldText},
		"status":     {Column: "status", Type: shared.FieldText},
		"active":     {Column: "active", Type: shared.FieldBool},
		"docDate":    {Column: "doc_date", Type: shared.FieldDate},
		"grandTotal": {Column: "grand_total", Type: shared.FieldNumeric},
		"dueDate":    {Column: "due_date", Type: shared.FieldDate},
	}
	sortCols := map[string]string{
		"name":    "name",
		"docDate": "doc_date",
	}

	raw, _ := json.Marshal([]shared.ListFilter{
		{Field: "status", Op: "eq", Value: "posted"},
		{Field: "name", Op: "contains", Value: "kopi"},
		{Field: "docDate", Op: "between", Value: "2026-12-01", ValueTo: "2026-12-31"},
		{Field: "dueDate", Op: "is_empty"},
		{Field: "active", Op: "eq", Value: true},
		{Field: "grandTotal", Op: "gte", Value: "100000"},
	})
	filters, err := shared.ParseListFilters(string(raw))
	if err != nil {
		t.Fatalf("ParseListFilters failed: %v", err)
	}
	where, args, nextIdx, err := shared.BuildFilterSQL(filters, specs, 2)
	if err != nil {
		t.Fatalf("BuildFilterSQL failed: %v", err)
	}
	if !strings.Contains(where, "status = $2") ||
		!strings.Contains(where, "name ILIKE $3") ||
		!strings.Contains(where, "doc_date >= $4::date AND doc_date <= $5::date") ||
		!strings.Contains(where, "due_date IS NULL") ||
		!strings.Contains(where, "active = $6") ||
		!strings.Contains(where, "grand_total >= $7::numeric") {
		t.Fatalf("unexpected where clause: %s", where)
	}
	if len(args) != 6 || nextIdx != 8 {
		t.Fatalf("unexpected args=%#v nextIdx=%d", args, nextIdx)
	}

	// Unknown field -> error
	if _, _, _, err := shared.BuildFilterSQL([]shared.ListFilter{{Field: "password_hash", Op: "eq", Value: "x"}}, specs, 1); err == nil {
		t.Fatal("expected error for unknown field")
	}
	// Unknown operator -> error
	if _, _, _, err := shared.BuildFilterSQL([]shared.ListFilter{{Field: "name", Op: "sql_inject", Value: "x"}}, specs, 1); err == nil {
		t.Fatal("expected error for unknown operator")
	}

	// Sort validation
	orderSQL, err := shared.BuildSortSQL("docDate", "desc", sortCols, "name ASC")
	if err != nil || orderSQL != "doc_date DESC" {
		t.Fatalf("unexpected orderSQL=%q err=%v", orderSQL, err)
	}
	if _, err := shared.BuildSortSQL("secret_col", "asc", sortCols, "name ASC"); err == nil {
		t.Fatal("expected error for unknown sortBy")
	}
	if _, err := shared.BuildSortSQL("name", "sideways", sortCols, "name ASC"); err == nil {
		t.Fatal("expected error for invalid sortDir")
	}
}

func TestRedactJSONAndComputeAuditChanges(t *testing.T) {
	before := json.RawMessage(`{"name":"Lama","password_hash":"$2a$old","nik_enc":"secret1","bank_account_enc":"123","active":true}`)
	after := json.RawMessage(`{"name":"Baru","password_hash":"$2a$new","nik_enc":"secret2","bank_account_enc":"456","active":true}`)

	redAfter := string(shared.RedactJSON(after))
	for _, secret := range []string{"$2a$new", "secret2", "456"} {
		if strings.Contains(redAfter, secret) {
			t.Fatalf("secret %q leaked in RedactJSON: %s", secret, redAfter)
		}
	}
	if !strings.Contains(redAfter, `"Baru"`) {
		t.Fatalf("non-secret field lost in RedactJSON: %s", redAfter)
	}

	changes := shared.ComputeAuditChanges(before, after)
	if len(changes) != 1 || changes[0].Field != "name" || changes[0].From != "Lama" || changes[0].To != "Baru" {
		t.Fatalf("expected only non-secret name change, got %#v", changes)
	}
}
