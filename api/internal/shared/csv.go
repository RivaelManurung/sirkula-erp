package shared

import (
	"bytes"
	"encoding/csv"
	"strings"
)

// NeutralizeCSVCell prevents spreadsheet formula injection (=, +, -, @, \t, \r).
func NeutralizeCSVCell(val string) string {
	if val == "" {
		return val
	}
	switch val[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + val
	}
	trimmed := strings.TrimLeft(val, " ")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + val
		}
	}
	return val
}

// BuildSafeCSV renders a UTF-8 CSV document with formula injection neutralization.
func BuildSafeCSV(headers []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)

	safeHeaders := make([]string, len(headers))
	for i, h := range headers {
		safeHeaders[i] = NeutralizeCSVCell(h)
	}
	if err := w.Write(safeHeaders); err != nil {
		return nil, err
	}

	for _, row := range rows {
		safeRow := make([]string, len(row))
		for i, cell := range row {
			safeRow[i] = NeutralizeCSVCell(cell)
		}
		if err := w.Write(safeRow); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
