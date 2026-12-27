package shared

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxXLSXEntrySize = 32 * 1024 * 1024 // 32 MiB guard against zip bombs

// BuildSafeXLSX builds a single-sheet OOXML (.xlsx) workbook using Go stdlib.
// Every cell is stored as inlineStr (never as a formula <f>) and neutralized
// with NeutralizeCSVCell to prevent spreadsheet formula injection.
func BuildSafeXLSX(sheetName string, headers []string, rows [][]string) ([]byte, error) {
	if strings.TrimSpace(sheetName) == "" {
		sheetName = "Sheet1"
	}
	// Excel limits sheet names to 31 chars and forbids []:*?/\
	sheetName = sanitizeSheetName(sheetName)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addFile := func(name string, content []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}

	if err := addFile("[Content_Types].xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`)); err != nil {
		return nil, err
	}

	if err := addFile("_rels/.rels", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`)); err != nil {
		return nil, err
	}

	if err := addFile("xl/_rels/workbook.xml.rels", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`)); err != nil {
		return nil, err
	}

	wbXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="%s" sheetId="1" r:id="rId1"/>
  </sheets>
</workbook>`, escapeXMLAttr(sheetName))
	if err := addFile("xl/workbook.xml", []byte(wbXML)); err != nil {
		return nil, err
	}

	// Minimal valid styles (font 0 = regular, font 1 = bold; xf 0 = normal, xf 1 = bold header).
	if err := addFile("xl/styles.xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <fonts count="2">
    <font><sz val="11"/><name val="Calibri"/></font>
    <font><b/><sz val="11"/><name val="Calibri"/></font>
  </fonts>
  <fills count="2">
    <fill><patternFill patternType="none"/></fill>
    <fill><patternFill patternType="gray125"/></fill>
  </fills>
  <borders count="1">
    <border><left/><right/><top/><bottom/><diagonal/></border>
  </borders>
  <cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
  <cellXfs count="2">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
    <xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>
  </cellXfs>
</styleSheet>`)); err != nil {
		return nil, err
	}

	var sheet bytes.Buffer
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)

	writeRow := func(rowNum int, cells []string, styleID int) {
		sheet.WriteString(`<row r="` + strconv.Itoa(rowNum) + `">`)
		for colIdx, raw := range cells {
			ref := colIndexToName(colIdx) + strconv.Itoa(rowNum)
			safe := NeutralizeCSVCell(raw)
			if styleID > 0 {
				sheet.WriteString(`<c r="` + ref + `" t="inlineStr" s="` + strconv.Itoa(styleID) + `"><is><t xml:space="preserve">`)
			} else {
				sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t xml:space="preserve">`)
			}
			_ = xml.EscapeText(&sheet, []byte(safe))
			sheet.WriteString(`</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}

	if len(headers) > 0 {
		writeRow(1, headers, 1)
	}
	for i, row := range rows {
		writeRow(i+2, row, 0)
	}

	sheet.WriteString(`</sheetData></worksheet>`)
	if err := addFile("xl/worksheets/sheet1.xml", sheet.Bytes()); err != nil {
		return nil, err
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ParseXLSX reads the first worksheet of an .xlsx file into a slice of string rows.
// Supports sharedStrings, inlineStr, string formulas, numeric, and boolean cells.
func ParseXLSX(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("berkas xlsx tidak valid: %w", err)
	}

	var sharedStrings []string
	var sheetBytes []byte

	readEntry := func(f *zip.File) ([]byte, error) {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, maxXLSXEntrySize+1))
		if err != nil {
			return nil, err
		}
		if len(b) > maxXLSXEntrySize {
			return nil, errors.New("ukuran berkas xml di dalam xlsx terlalu besar")
		}
		return b, nil
	}

	for _, f := range zr.File {
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		switch name {
		case "xl/sharedStrings.xml":
			b, err := readEntry(f)
			if err != nil {
				return nil, err
			}
			ss, err := parseSharedStrings(b)
			if err != nil {
				return nil, err
			}
			sharedStrings = ss
		case "xl/worksheets/sheet1.xml":
			b, err := readEntry(f)
			if err != nil {
				return nil, err
			}
			sheetBytes = b
		}
	}

	if sheetBytes == nil {
		// Fallback: pick first xl/worksheets/*.xml
		for _, f := range zr.File {
			name := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
			if strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(name, ".xml") {
				b, err := readEntry(f)
				if err != nil {
					return nil, err
				}
				sheetBytes = b
				break
			}
		}
	}
	if sheetBytes == nil {
		return nil, errors.New("worksheet tidak ditemukan dalam berkas xlsx")
	}

	return parseSheetXML(sheetBytes, sharedStrings)
}

type xlsxSST struct {
	SI []struct {
		T string `xml:"t"`
		R []struct {
			T string `xml:"t"`
		} `xml:"r"`
	} `xml:"si"`
}

func parseSharedStrings(data []byte) ([]string, error) {
	var sst xlsxSST
	if err := xml.Unmarshal(data, &sst); err != nil {
		return nil, fmt.Errorf("gagal membaca sharedStrings.xml: %w", err)
	}
	out := make([]string, len(sst.SI))
	for i, si := range sst.SI {
		if len(si.R) > 0 {
			var sb strings.Builder
			for _, r := range si.R {
				sb.WriteString(r.T)
			}
			out[i] = sb.String()
		} else {
			out[i] = si.T
		}
	}
	return out, nil
}

type xlsxWorksheet struct {
	Rows []struct {
		R     int `xml:"r,attr"`
		Cells []struct {
			Ref  string `xml:"r,attr"`
			Type string `xml:"t,attr"`
			V    string `xml:"v"`
			IS   struct {
				T string `xml:"t"`
				R []struct {
					T string `xml:"t"`
				} `xml:"r"`
			} `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

func parseSheetXML(data []byte, sharedStrings []string) ([][]string, error) {
	var ws xlsxWorksheet
	if err := xml.Unmarshal(data, &ws); err != nil {
		return nil, fmt.Errorf("gagal membaca worksheet xml: %w", err)
	}
	if len(ws.Rows) == 0 {
		return nil, nil
	}
	var out [][]string
	maxCols := 0
	for _, row := range ws.Rows {
		rowMap := map[int]string{}
		rowMax := 0
		for colSeq, c := range row.Cells {
			colIdx := colSeq
			if c.Ref != "" {
				if parsed, ok := cellRefToColIndex(c.Ref); ok {
					colIdx = parsed
				}
			}
			val := ""
			switch c.Type {
			case "s":
				if idx, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && idx >= 0 && idx < len(sharedStrings) {
					val = sharedStrings[idx]
				}
			case "inlineStr":
				if len(c.IS.R) > 0 {
					var sb strings.Builder
					for _, r := range c.IS.R {
						sb.WriteString(r.T)
					}
					val = sb.String()
				} else {
					val = c.IS.T
				}
			case "b":
				if strings.TrimSpace(c.V) == "1" {
					val = "true"
				} else {
					val = "false"
				}
			default:
				val = c.V
			}
			rowMap[colIdx] = val
			if colIdx+1 > rowMax {
				rowMax = colIdx + 1
			}
		}
		if rowMax > maxCols {
			maxCols = rowMax
		}
		rec := make([]string, maxCols)
		for idx, val := range rowMap {
			rec[idx] = val
		}
		out = append(out, rec)
	}
	// Normalize all rows to maxCols length
	for i := range out {
		if len(out[i]) < maxCols {
			padded := make([]string, maxCols)
			copy(padded, out[i])
			out[i] = padded
		}
	}
	return out, nil
}

func colIndexToName(idx int) string {
	var res []byte
	for idx >= 0 {
		res = append([]byte{byte('A' + (idx % 26))}, res...)
		idx = idx/26 - 1
	}
	return string(res)
}

func cellRefToColIndex(ref string) (int, bool) {
	col := 0
	digits := false
	hasLetter := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'A' && ch <= 'Z' {
			if digits {
				return 0, false
			}
			col = col*26 + int(ch-'A'+1)
			hasLetter = true
		} else if ch >= 'a' && ch <= 'z' {
			if digits {
				return 0, false
			}
			col = col*26 + int(ch-'a'+1)
			hasLetter = true
		} else if ch >= '0' && ch <= '9' {
			digits = true
		} else {
			break
		}
	}
	if !hasLetter || col <= 0 {
		return 0, false
	}
	return col - 1, true
}

func sanitizeSheetName(name string) string {
	replacer := strings.NewReplacer("[", "", "]", "", ":", "", "*", "", "?", "", "/", "", `\`, "")
	s := strings.TrimSpace(replacer.Replace(name))
	if s == "" {
		return "Sheet1"
	}
	runes := []rune(s)
	if len(runes) > 31 {
		return string(runes[:31])
	}
	return s
}

func escapeXMLAttr(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}
