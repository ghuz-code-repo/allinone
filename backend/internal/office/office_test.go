package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

// parts unpacks an OOXML file and checks that every part is well-formed XML.
func parts(t *testing.T, data []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		d := xml.NewDecoder(bytes.NewReader(b))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestXLSX(t *testing.T) {
	loc := time.FixedZone("UZT", 5*3600)
	when := time.Date(2026, 12, 24, 20, 30, 0, 0, time.UTC) // 25.12 01:30 in Tashkent
	name := "=HYPERLINK(1)"
	data, err := XLSX([]Sheet{
		{Name: "Отчёт: заявки/2026", Title: []string{"Заявки", "за декабрь"}, Columns: []Column{{"a", "№", Int}, {"b", "Имя", Text}, {"c", "Когда", DateTime}, {"d", "День", Date}, {"e", "Кол-во", Qty}},
			Rows: [][]any{{int64(1), &name, when, when, 1.25}, {2, (*string)(nil), (*time.Time)(nil), nil, 3.0}, {3, "a\x01<b>&", nil, nil, nil}}, Totals: []any{"Итого", nil, nil, nil, 4.25}},
		{Name: "Отчёт: заявки/2026", Columns: []Column{{"a", "Пусто", Text}}},
	}, loc)
	if err != nil {
		t.Fatal(err)
	}
	p := parts(t, data)
	sheet := p["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="B5" s="3" t="inlineStr"><is><t xml:space="preserve">=HYPERLINK(1)</t></is></c>`, // text, not a formula
		`<v>46381.0625</v>`, `<v>46381</v>`, `<v>1.25</v>`, `<autoFilter ref="A4:E7"/>`, `a&lt;b&gt;&amp;`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet1 lacks %s\n%s", want, sheet)
		}
	}
	if !strings.Contains(p["xl/workbook.xml"], `name="Отчёт  заявки 2026"`) || !strings.Contains(p["xl/workbook.xml"], `name="Отчёт  заявки 2026 2"`) {
		t.Errorf("sheet names: %s", p["xl/workbook.xml"])
	}
}

func TestColumnName(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 51: "AZ", 52: "BA", 702: "AAA"} {
		if got := columnName(i); got != want {
			t.Errorf("columnName(%d) = %s, want %s", i, got, want)
		}
	}
}

func TestDoc(t *testing.T) {
	d := Doc{Title: []string{"DALOLATNOMA", "АКТ"}, Number: "№ 1", Blocks: []Block{
		Para{Text: "Строка 1\nСтрока <2>", Bold: true}, Fields{{"Адрес", "ул. «Навои» & Ко"}},
		Grid{Columns: []GridColumn{{"№", 10, false}, {"Сумма", 90, true}}, Rows: [][]string{{"1", "100"}}, Foot: [][]string{{"", "100"}}},
		Signs{{"Исполнитель", "Иванов"}}}}
	data, err := d.DOCX()
	if err != nil {
		t.Fatal(err)
	}
	doc := parts(t, data)["word/document.xml"]
	for _, want := range []string{"DALOLATNOMA", "<w:br/>", "Строка &lt;2&gt;", "ул. «Навои» &amp; Ко", "w:tblHeader", "Иванов"} {
		if !strings.Contains(doc, want) {
			t.Errorf("document lacks %q", want)
		}
	}
	page := string(d.HTML())
	if !strings.Contains(page, "Строка &lt;2&gt;") || !strings.Contains(page, "@media print") {
		t.Error("printable page")
	}
}
