package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	rows := [][]Cell{
		{T("Biển số"), T("Tên xe"), T("Nhóm"), T("Phút")},
		{T("51F-123.45"), T("Xe 05 <tải>"), T("Tải nặng & nhẹ"), N(30)},
		{T("=1+1"), {}, T("gap"), N(0.5)},
		{T("30A-999.99")},
	}
	var buf bytes.Buffer
	if err := Write(&buf, "Sổ xe: 21/12", rows); err != nil {
		t.Fatal(err)
	}
	got, err := Read(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"Biển số", "Tên xe", "Nhóm", "Phút"},
		{"51F-123.45", "Xe 05 <tải>", "Tải nặng & nhẹ", "30"},
		{"=1+1", "", "gap", "0.5"},
		{"30A-999.99"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	// The formula-looking text is stored as text, never as a formula.
	if strings.Contains(buf.String(), "<f>") {
		t.Fatal("formula written")
	}
}

// A workbook as Excel saves it: shared strings, rich text runs, numbers,
// gaps between cells, a sheet that is not sheet1.xml.
func TestReadExcelStyle(t *testing.T) {
	parts := map[string]string{
		"[Content_Types].xml":        `<Types/>`,
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Xe" sheetId="3" r:id="rId7"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId7" Type="x" Target="worksheets/xe.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>Biển số</t></si><si><r><t>Xe </t></r><r><t>07</t></r></si><si><t>51C-678.90</t></si></sst>`,
		"xl/worksheets/xe.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
<row r="1"><c r="A1" t="s"><v>0</v></c></row>
<row r="3"><c r="A3" t="s"><v>2</v></c><c r="C3" t="s"><v>1</v></c><c r="D3"><v>0901234567</v></c><c r="E3" t="b"><v>1</v></c></row>
</sheetData></worksheet>`,
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for n, b := range parts {
		f, _ := z.Create(n)
		f.Write([]byte(b))
	}
	z.Close()
	got, err := Read(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Biển số"}, nil, {"51C-678.90", "", "Xe 07", "901234567", "TRUE"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestReadRefuses(t *testing.T) {
	if _, err := Read([]byte("id,plate\n1,51F12345\n")); !errors.Is(err, ErrNotWorkbook) {
		t.Fatalf("csv: %v", err)
	}
	if _, err := Read(make([]byte, MaxFile+1)); !errors.Is(err, ErrTooBig) {
		t.Fatalf("big: %v", err)
	}
	var buf bytes.Buffer
	rows := [][]Cell{{T("a")}}
	_ = Write(&buf, "x", rows)
	// A row number past MaxRows.
	z, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, f := range z.File {
		dst, _ := w.Create(f.Name)
		if f.Name == "xl/worksheets/sheet1.xml" {
			dst.Write([]byte(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="999999"><c r="A999999"><v>1</v></c></row></sheetData></worksheet>`))
			continue
		}
		rc, _ := f.Open()
		var b bytes.Buffer
		b.ReadFrom(rc)
		rc.Close()
		dst.Write(b.Bytes())
	}
	w.Close()
	if _, err := Read(out.Bytes()); !errors.Is(err, ErrTooBig) {
		t.Fatalf("rows: %v", err)
	}
}

func TestColName(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ", 702: "AAA"} {
		if got := ColName(i); got != want {
			t.Errorf("%d: %s", i, got)
		}
		if got, ok := colIndex(want + "12"); !ok || got != i {
			t.Errorf("%s: %d", want, got)
		}
	}
}
