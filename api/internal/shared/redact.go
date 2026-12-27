package shared

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/google/uuid"
)

var sensitiveKeys = []string{
	"password",
	"password_hash",
	"passwordhash",
	"token",
	"secret",
	"authorization",
	"cookie",
	"passphrase",
	"api_key",
	"apikey",
	"nik_enc",
	"npwp_enc",
	"bank_account_enc",
	"bank_holder_enc",
	"religion_enc",
	"nik_hash",
}

// IsSensitiveKey reports whether a JSON/map field name holds secret or encrypted PII.
func IsSensitiveKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if strings.HasSuffix(lower, "_enc") {
		return true
	}
	for _, s := range sensitiveKeys {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// RedactValue recursively redacts sensitive fields before writing to or returning from audit_log.
func RedactValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if IsSensitiveKey(k) {
				out[k] = "[REDACTED]"
			} else {
				out[k] = RedactValue(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = RedactValue(item)
		}
		return out
	default:
		return v
	}
}

// RedactJSON parses raw JSON and recursively redacts sensitive keys.
func RedactJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return raw
	}
	redacted := RedactValue(parsed)
	b, err := json.Marshal(redacted)
	if err != nil {
		return raw
	}
	return json.RawMessage(b)
}

// AuditChange describes one changed non-sensitive top-level field between audit before/after JSON objects.
type AuditChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// ComputeAuditChanges compares top-level fields of before/after JSON objects,
// excluding sensitive/encrypted fields.
func ComputeAuditChanges(before, after json.RawMessage) []AuditChange {
	var bMap, aMap map[string]any
	if len(before) > 0 {
		_ = json.Unmarshal(before, &bMap)
	}
	if len(after) > 0 {
		_ = json.Unmarshal(after, &aMap)
	}
	if len(bMap) == 0 && len(aMap) == 0 {
		return nil
	}

	keysSet := make(map[string]struct{}, len(bMap)+len(aMap))
	for k := range bMap {
		keysSet[k] = struct{}{}
	}
	for k := range aMap {
		keysSet[k] = struct{}{}
	}
	keys := make([]string, 0, len(keysSet))
	for k := range keysSet {
		if IsSensitiveKey(k) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	changes := make([]AuditChange, 0)
	for _, k := range keys {
		bv, bOK := bMap[k]
		av, aOK := aMap[k]
		if !bOK && !aOK {
			continue
		}
		bj, _ := json.Marshal(bv)
		aj, _ := json.Marshal(av)
		if string(bj) == string(aj) {
			continue
		}
		changes = append(changes, AuditChange{
			Field: k,
			From:  RedactValue(bv),
			To:    RedactValue(av),
		})
	}
	if len(changes) == 0 {
		return nil
	}
	return changes
}

func NewID(prefix string) string {
	id := uuid.NewString()
	if prefix == "" {
		return id
	}
	return prefix + "-" + id
}
