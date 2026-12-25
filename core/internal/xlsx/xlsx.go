// Package xlsx reads and writes the small Excel workbooks VNVR exchanges
// with people: the vehicle log export and the vehicle list. Only the standard library: a workbook is a zip of XML.
//
// Write makes one sheet with a bold, frozen header row and an auto filter;
// text goes in inline strings, so no shared-string table is needed. Read
// returns the cells of the first sheet as text, whichever spreadsheet saved
// it (Excel, Numbers, LibreOffice, Google Sheets).
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Cell is text, or a number when Num is set.
type Cell struct {
	Text string
	Num  *float64
}

// T is a text cell.
func T(s string) Cell { return Cell{Text: s} }

// N is a number cell.
func N(f float64) Cell { return Cell{Num: &f} }

// Limits for Read: a vehicle list is small; anything bigger is a mistake
// or a zip bomb.
const (
	MaxFile    = 8 << 20
	MaxRows    = 20000
	MaxCols    = 64
	maxXMLPart = 64 << 20
)

var (
	// ErrNotWorkbook: not an .xlsx file (for example an old .xls).
	ErrNotWorkbook = errors.New("not an xlsx workbook")
	// ErrTooBig: over MaxFile, MaxRows or the uncompressed limit.
	ErrTooBig = errors.New("workbook too big")
)

// Write writes a workbook with one sheet; rows[0] is the header.
func Write(w io.Writer, sheet string, rows [][]Cell) error {
	if sheet == "" {
		sheet = "Sheet1"
	}
	sheet = sheetName(sheet)
	z := zip.NewWriter(w)
	add := func(name, body string) error {
		f, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, body)
		return err
	}
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="` + esc(sheet) + `" sheetId="1" r:id="rId1"/></sheets>` +
			definedFilter(sheet, rows) + `</workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFE8EEF8"/></patternFill></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="2"><xf/><xf fontId="1" fillId="2" applyFont="1" applyFill="1"/></cellXfs></styleSheet>`},
	}
	for _, p := range parts {
		if err := add(p.name, p.body); err != nil {
			return err
		}
	}
	f, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return err
	}
	if err := writeSheet(f, rows); err != nil {
		return err
	}
	return z.Close()
}

func writeSheet(w io.Writer, rows [][]Cell) error {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	if len(rows) > 1 {
		b.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	}
	// Column widths from the longest text, capped.
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if cols > 0 {
		b.WriteString("<cols>")
		for c := 0; c < cols; c++ {
			wd := 8
			for _, r := range rows {
				if c < len(r) {
					n := utf8.RuneCountInString(r[c].Text)
					if r[c].Num != nil {
						n = len(strconv.FormatFloat(*r[c].Num, 'f', -1, 64))
					}
					wd = max(wd, n+2)
				}
			}
			fmt.Fprintf(&b, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, c+1, c+1, min(wd, 60))
		}
		b.WriteString("</cols>")
	}
	b.WriteString("<sheetData>")
	for i, r := range rows {
		fmt.Fprintf(&b, `<row r="%d">`, i+1)
		for c, cell := range r {
			ref := ColName(c) + strconv.Itoa(i+1)
			style := ""
			if i == 0 {
				style = ` s="1"`
			}
			if cell.Num != nil {
				fmt.Fprintf(&b, `<c r="%s"%s><v>%s</v></c>`, ref, style, strconv.FormatFloat(*cell.Num, 'f', -1, 64))
			} else if cell.Text != "" {
				fmt.Fprintf(&b, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, esc(cell.Text))
			}
		}
		b.WriteString("</row>")
		if b.Len() > 1<<20 {
			if _, err := io.WriteString(w, b.String()); err != nil {
				return err
			}
			b.Reset()
		}
	}
	b.WriteString("</sheetData>")
	if len(rows) > 1 && cols > 0 {
		fmt.Fprintf(&b, `<autoFilter ref="A1:%s%d"/>`, ColName(cols-1), len(rows))
	}
	b.WriteString("</worksheet>")
	_, err := io.WriteString(w, b.String())
	return err
}

func definedFilter(sheet string, rows [][]Cell) string {
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if len(rows) < 2 || cols == 0 {
		return ""
	}
	return fmt.Sprintf(`<definedNames><definedName name="_xlnm._FilterDatabase" localSheetId="0" hidden="1">'%s'!$A$1:$%s$%d</definedName></definedNames>`,
		esc(strings.ReplaceAll(sheet, "'", "''")), ColName(cols-1), len(rows))
}

// ColName is the column letter of a 0-based index: 0 → A, 26 → AA.
func ColName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

// sheetName drops the characters Excel refuses and keeps 31 runes.
func sheetName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/?*[]:`, r) {
			return '-'
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 31 {
		s = string(r[:31])
	}
	return s
}

// esc escapes text for XML and drops the control characters XML 1.0 forbids.
func esc(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			continue
		}
		if r == 0xFFFE || r == 0xFFFF {
			continue
		}
		b.WriteRune(r)
	}
	var out bytes.Buffer
	_ = xml.EscapeText(&out, b.Bytes())
	return out.String()
}

// ---- Reading ----

// Read returns the first sheet's rows as text. Empty trailing cells are
// dropped; a gap in a row becomes "".
func Read(data []byte) ([][]string, error) {
	if len(data) > MaxFile {
		return nil, ErrTooBig
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrNotWorkbook
	}
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[strings.TrimPrefix(f.Name, "/")] = f
	}
	part := func(name string) ([]byte, error) {
		f := files[name]
		if f == nil {
			return nil, fmt.Errorf("%w: missing %s", ErrNotWorkbook, name)
		}
		if f.UncompressedSize64 > maxXMLPart {
			return nil, ErrTooBig
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, maxXMLPart+1))
		if err != nil {
			return nil, err
		}
		if len(b) > maxXMLPart {
			return nil, ErrTooBig
		}
		return b, nil
	}
	sheet, err := firstSheet(part)
	if err != nil {
		return nil, err
	}
	var shared []string
	if files["xl/sharedStrings.xml"] != nil {
		b, err := part("xl/sharedStrings.xml")
		if err != nil {
			return nil, err
		}
		if shared, err = sharedStrings(b); err != nil {
			return nil, err
		}
	}
	b, err := part(sheet)
	if err != nil {
		return nil, err
	}
	return sheetRows(b, shared)
}

// firstSheet follows workbook.xml to the first sheet's part.
func firstSheet(part func(string) ([]byte, error)) (string, error) {
	wb, err := part("xl/workbook.xml")
	if err != nil {
		return "", err
	}
	var w struct {
		Sheets []struct {
			RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(wb, &w); err != nil || len(w.Sheets) == 0 {
		return "", ErrNotWorkbook
	}
	rels, err := part("xl/_rels/workbook.xml.rels")
	if err != nil {
		return "xl/worksheets/sheet1.xml", nil
	}
	var r struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(rels, &r); err != nil {
		return "", ErrNotWorkbook
	}
	for _, x := range r.Rel {
		if x.ID == w.Sheets[0].RID {
			t := x.Target
			if strings.HasPrefix(t, "/") {
				return strings.TrimPrefix(t, "/"), nil
			}
			return path.Clean(path.Join("xl", t)), nil
		}
	}
	return "xl/worksheets/sheet1.xml", nil
}

// richText is <si> or <is>: plain <t>, or runs <r><t>.
type richText struct {
	T    string `xml:"t"`
	Runs []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (r richText) text() string {
	if len(r.Runs) == 0 {
		return r.T
	}
	var b strings.Builder
	b.WriteString(r.T)
	for _, x := range r.Runs {
		b.WriteString(x.T)
	}
	return b.String()
}

func sharedStrings(b []byte) ([]string, error) {
	var s struct {
		SI []richText `xml:"si"`
	}
	if err := xml.Unmarshal(b, &s); err != nil {
		return nil, ErrNotWorkbook
	}
	out := make([]string, len(s.SI))
	for i, x := range s.SI {
		out[i] = x.text()
	}
	return out, nil
}

func sheetRows(b []byte, shared []string) ([][]string, error) {
	var s struct {
		Rows []struct {
			R     int `xml:"r,attr"`
			Cells []struct {
				R  string   `xml:"r,attr"`
				T  string   `xml:"t,attr"`
				V  string   `xml:"v"`
				IS richText `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(b, &s); err != nil {
		return nil, ErrNotWorkbook
	}
	var out [][]string
	for ri, row := range s.Rows {
		n := row.R
		if n <= 0 {
			n = ri + 1
		}
		if n > MaxRows {
			return nil, ErrTooBig
		}
		for len(out) < n {
			out = append(out, nil)
		}
		var cells []string
		for ci, c := range row.Cells {
			col := ci
			if c.R != "" {
				if x, ok := colIndex(c.R); ok {
					col = x
				}
			}
			if col >= MaxCols {
				continue
			}
			var v string
			switch c.T {
			case "s":
				i, err := strconv.Atoi(strings.TrimSpace(c.V))
				if err == nil && i >= 0 && i < len(shared) {
					v = shared[i]
				}
			case "inlineStr":
				v = c.IS.text()
			case "b":
				if c.V == "1" {
					v = "TRUE"
				} else {
					v = "FALSE"
				}
			case "", "n":
				v = number(c.V)
			default: // str, e (formula text or error)
				v = c.V
			}
			for len(cells) < col {
				cells = append(cells, "")
			}
			if col < len(cells) {
				cells[col] = v
			} else {
				cells = append(cells, v)
			}
		}
		for len(cells) > 0 && strings.TrimSpace(cells[len(cells)-1]) == "" {
			cells = cells[:len(cells)-1]
		}
		out[n-1] = cells
	}
	for len(out) > 0 && len(out[len(out)-1]) == 0 {
		out = out[:len(out)-1]
	}
	return out, nil
}

// number writes a stored number the way a person typed it: 12 not 12.0,
// and no float noise such as 0.30000000000000004.
func number(v string) string {
	v = strings.TrimSpace(v)
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return v
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// colIndex reads the column of a reference such as "AB12".
func colIndex(ref string) (int, bool) {
	n := 0
	i := 0
	for ; i < len(ref); i++ {
		c := ref[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c < 'A' || c > 'Z' {
			break
		}
		n = n*26 + int(c-'A'+1)
		if n > 16384 {
			return 0, false
		}
	}
	if i == 0 {
		return 0, false
	}
	return n - 1, true
}
