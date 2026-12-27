package shared

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FilterFieldType identifies how a filter value is cast in PostgreSQL.
type FilterFieldType int

const (
	FieldText FilterFieldType = iota
	FieldBool
	FieldDate
	FieldTimestamp
	FieldNumeric
)

// FilterFieldSpec maps a public API filter field name to a safe SQL column expression and type.
type FilterFieldSpec struct {
	Column string
	Type   FilterFieldType
}

// ListFilter is one structured filter condition from the `filters` query parameter.
type ListFilter struct {
	Field   string `json:"field"`
	Op      string `json:"op"`
	Value   any    `json:"value,omitempty"`
	ValueTo any    `json:"valueTo,omitempty"`
}

// ListQueryParams bundles optional structured filters and sorting for paginated list endpoints.
type ListQueryParams struct {
	Filters []ListFilter
	SortBy  string
	SortDir string
}

// ParseListFilters decodes the JSON array passed via `?filters=...`.
func ParseListFilters(raw string) ([]ListFilter, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var filters []ListFilter
	if err := json.Unmarshal([]byte(raw), &filters); err != nil {
		return nil, BadRequest("Format parameter filters harus berupa JSON array yang valid.")
	}
	if len(filters) > 25 {
		return nil, BadRequest("Maksimal 25 kondisi filter per permintaan.")
	}
	return filters, nil
}

func sqlCast(t FilterFieldType) string {
	switch t {
	case FieldDate:
		return "::date"
	case FieldTimestamp:
		return "::timestamptz"
	case FieldNumeric:
		return "::numeric"
	case FieldBool:
		return "::boolean"
	default:
		return ""
	}
}

func stringifyFilterVal(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return strings.TrimSpace(x.String())
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// BuildFilterSQL converts allow-listed ListFilter conditions into parameterized SQL fragments
// starting with " AND ..." (empty string if no filters). startIdx is the next $N placeholder index.
func BuildFilterSQL(filters []ListFilter, specs map[string]FilterFieldSpec, startIdx int) (string, []any, int, error) {
	if len(filters) == 0 {
		return "", nil, startIdx, nil
	}
	var b strings.Builder
	args := make([]any, 0, len(filters)*2)
	idx := startIdx

	for _, f := range filters {
		field := strings.TrimSpace(f.Field)
		spec, ok := specs[field]
		if !ok {
			return "", nil, idx, BadRequest(fmt.Sprintf("Kolom filter tidak diizinkan: %s", field))
		}
		op := strings.ToLower(strings.TrimSpace(f.Op))
		col := spec.Column
		cast := sqlCast(spec.Type)

		switch op {
		case "is_empty":
			if spec.Type == FieldText {
				b.WriteString(fmt.Sprintf(" AND (%s IS NULL OR btrim(%s) = '')", col, col))
			} else {
				b.WriteString(fmt.Sprintf(" AND %s IS NULL", col))
			}
		case "not_empty":
			if spec.Type == FieldText {
				b.WriteString(fmt.Sprintf(" AND (%s IS NOT NULL AND btrim(%s) <> '')", col, col))
			} else {
				b.WriteString(fmt.Sprintf(" AND %s IS NOT NULL", col))
			}
		case "eq":
			if spec.Type == FieldBool {
				bv, err := parseFilterBool(f.Value)
				if err != nil {
					return "", nil, idx, BadRequest(fmt.Sprintf("Nilai filter boolean tidak valid untuk %s.", field))
				}
				b.WriteString(fmt.Sprintf(" AND %s = $%d", col, idx))
				args = append(args, bv)
				idx++
			} else {
				b.WriteString(fmt.Sprintf(" AND %s = $%d%s", col, idx, cast))
				args = append(args, stringifyFilterVal(f.Value))
				idx++
			}
		case "neq":
			if spec.Type == FieldBool {
				bv, err := parseFilterBool(f.Value)
				if err != nil {
					return "", nil, idx, BadRequest(fmt.Sprintf("Nilai filter boolean tidak valid untuk %s.", field))
				}
				b.WriteString(fmt.Sprintf(" AND %s <> $%d", col, idx))
				args = append(args, bv)
				idx++
			} else {
				b.WriteString(fmt.Sprintf(" AND %s IS DISTINCT FROM $%d%s", col, idx, cast))
				args = append(args, stringifyFilterVal(f.Value))
				idx++
			}
		case "contains":
			if spec.Type != FieldText {
				return "", nil, idx, BadRequest(fmt.Sprintf("Operator contains hanya berlaku untuk kolom teks (%s).", field))
			}
			b.WriteString(fmt.Sprintf(" AND %s ILIKE $%d", col, idx))
			args = append(args, "%"+stringifyFilterVal(f.Value)+"%")
			idx++
		case "in":
			vals, err := parseFilterSlice(f.Value)
			if err != nil || len(vals) == 0 {
				return "", nil, idx, BadRequest(fmt.Sprintf("Operator in memerlukan array nilai untuk %s.", field))
			}
			arrayCast := "::text[]"
			if cast != "" {
				arrayCast = cast + "[]"
			}
			b.WriteString(fmt.Sprintf(" AND %s = ANY($%d%s)", col, idx, arrayCast))
			args = append(args, vals)
			idx++
		case "between":
			v1 := stringifyFilterVal(f.Value)
			v2 := stringifyFilterVal(f.ValueTo)
			if v1 == "" || v2 == "" {
				return "", nil, idx, BadRequest(fmt.Sprintf("Operator between memerlukan value dan valueTo untuk %s.", field))
			}
			b.WriteString(fmt.Sprintf(" AND (%s >= $%d%s AND %s <= $%d%s)", col, idx, cast, col, idx+1, cast))
			args = append(args, v1, v2)
			idx += 2
		case "gt":
			b.WriteString(fmt.Sprintf(" AND %s > $%d%s", col, idx, cast))
			args = append(args, stringifyFilterVal(f.Value))
			idx++
		case "gte":
			b.WriteString(fmt.Sprintf(" AND %s >= $%d%s", col, idx, cast))
			args = append(args, stringifyFilterVal(f.Value))
			idx++
		case "lt":
			b.WriteString(fmt.Sprintf(" AND %s < $%d%s", col, idx, cast))
			args = append(args, stringifyFilterVal(f.Value))
			idx++
		case "lte":
			b.WriteString(fmt.Sprintf(" AND %s <= $%d%s", col, idx, cast))
			args = append(args, stringifyFilterVal(f.Value))
			idx++
		default:
			return "", nil, idx, BadRequest(fmt.Sprintf("Operator filter tidak dikenal: %s", op))
		}
	}
	return b.String(), args, idx, nil
}

func parseFilterBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "ya", "yes":
			return true, nil
		case "false", "0", "tidak", "no":
			return false, nil
		}
	}
	return false, fmt.Errorf("invalid bool")
}

func parseFilterSlice(v any) ([]string, error) {
	switch x := v.(type) {
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s := stringifyFilterVal(item)
			if s != "" {
				out = append(out, s)
			}
		}
		return out, nil
	case []string:
		return x, nil
	case string:
		parts := strings.Split(x, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, p)
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("invalid slice")
}

// BuildSortSQL returns a safe SQL ORDER BY expression (without the "ORDER BY " prefix)
// using an allow-listed map of field names to SQL column expressions.
func BuildSortSQL(sortBy, sortDir string, allowed map[string]string, fallback string) (string, error) {
	sortBy = strings.TrimSpace(sortBy)
	sortDir = strings.ToLower(strings.TrimSpace(sortDir))
	if sortDir != "" && sortDir != "asc" && sortDir != "desc" {
		return "", BadRequest("Parameter sortDir harus asc atau desc.")
	}
	if sortBy == "" {
		return fallback, nil
	}
	col, ok := allowed[sortBy]
	if !ok {
		return "", BadRequest(fmt.Sprintf("Kolom urutan tidak diizinkan: %s", sortBy))
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	return col + " " + strings.ToUpper(sortDir), nil
}
