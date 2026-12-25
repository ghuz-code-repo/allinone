package office

import (
	"fmt"
	"html"
	"strings"
)

// Doc is a one-page paper document (an act, a waybill) rendered both as DOCX and as a printable page.
type Doc struct {
	Title  []string // centred, bold; the first language first
	Number string   // under the title
	Blocks []Block
}

// Block is one of Para, Fields, Grid, Signs.
type Block interface {
	html(*strings.Builder)
	docx(*strings.Builder)
}

type Para struct {
	Text   string
	Bold   bool
	Small  bool
	Center bool
}

// Fields is a two-column list "label — value".
type Fields [][2]string

type GridColumn struct {
	Title string
	Width int  // percent of the page width
	Right bool // numbers are aligned to the right
}

type Grid struct {
	Columns []GridColumn
	Rows    [][]string
	Foot    [][]string // totals, bold
}

// Signs are the signature lines at the bottom.
type Signs []Sign

type Sign struct{ Role, Name string }

// ---------- printable HTML ----------

const printCSS = `*{box-sizing:border-box}body{font:14px/1.45 "Times New Roman",Times,serif;color:#000;background:#eceff3;margin:0}
.page{width:210mm;max-width:100%;min-height:297mm;margin:16px auto;padding:16mm 15mm;background:#fff;box-shadow:0 1px 6px rgba(0,0,0,.15)}
h1{font-size:17px;text-align:center;margin:0}h2{font-size:14px;font-weight:400;text-align:center;margin:6px 0 16px}
p{margin:8px 0;white-space:pre-wrap;overflow-wrap:anywhere}p.b{font-weight:700;margin-top:14px}p.s{font-size:12px;color:#333}p.c{text-align:center}
table{width:100%;border-collapse:collapse;margin:8px 0}td,th{padding:4px 6px;vertical-align:top;text-align:left;overflow-wrap:anywhere;white-space:pre-wrap}
.g td,.g th{border:1px solid #000}.g th{text-align:center;font-weight:700}.g .r{text-align:right;white-space:nowrap}.g tfoot td{font-weight:700}
.f td:first-child{width:38%;color:#222}.f td{border-bottom:1px solid #bbb}
.sg{margin-top:28px}.sg td{padding:14px 6px 2px}.sg .l{border-bottom:1px solid #000}.sg small{color:#444}
tr{break-inside:avoid}
@media print{body{background:#fff}.page{width:auto;min-height:0;margin:0;padding:0;box-shadow:none}@page{size:A4;margin:14mm 13mm}}`

// PrintPage wraps content into a page ready for printing; the app shows it in a frame with its own "Print" button.
func PrintPage(title, css, body string) []byte {
	return []byte(`<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` +
		html.EscapeString(title) + `</title><style>` + printCSS + css + `</style></head><body>` +
		body + `</body></html>`)
}

// HTML renders the document as a page ready for printing.
func (d Doc) HTML() []byte {
	var b strings.Builder
	b.WriteString(`<div class="page">`)
	for _, t := range d.Title {
		b.WriteString("<h1>" + html.EscapeString(t) + "</h1>")
	}
	if d.Number != "" {
		b.WriteString("<h2>" + html.EscapeString(d.Number) + "</h2>")
	}
	for _, bl := range d.Blocks {
		bl.html(&b)
	}
	b.WriteString("</div>")
	return PrintPage(strings.TrimSpace(strings.Join(d.Title, " / ")+" "+d.Number), "", b.String())
}

func (p Para) html(b *strings.Builder) {
	class := ""
	if p.Bold {
		class += "b "
	}
	if p.Small {
		class += "s "
	}
	if p.Center {
		class += "c"
	}
	fmt.Fprintf(b, `<p class="%s">%s</p>`, strings.TrimSpace(class), html.EscapeString(p.Text))
}

func (f Fields) html(b *strings.Builder) {
	b.WriteString(`<table class="f">`)
	for _, r := range f {
		fmt.Fprintf(b, "<tr><td>%s</td><td>%s</td></tr>", html.EscapeString(r[0]), html.EscapeString(r[1]))
	}
	b.WriteString("</table>")
}

func (g Grid) html(b *strings.Builder) {
	b.WriteString(`<table class="g"><thead><tr>`)
	for _, c := range g.Columns {
		fmt.Fprintf(b, `<th style="width:%d%%">%s</th>`, c.Width, html.EscapeString(c.Title))
	}
	b.WriteString("</tr></thead><tbody>")
	row := func(r []string) {
		b.WriteString("<tr>")
		for i, c := range g.Columns {
			class := ""
			if c.Right {
				class = ` class="r"`
			}
			v := ""
			if i < len(r) {
				v = r[i]
			}
			fmt.Fprintf(b, "<td%s>%s</td>", class, html.EscapeString(v))
		}
		b.WriteString("</tr>")
	}
	for _, r := range g.Rows {
		row(r)
	}
	b.WriteString("</tbody>")
	if len(g.Foot) > 0 {
		b.WriteString("<tfoot>")
		for _, r := range g.Foot {
			row(r)
		}
		b.WriteString("</tfoot>")
	}
	b.WriteString("</table>")
}

func (s Signs) html(b *strings.Builder) {
	b.WriteString(`<table class="sg">`)
	for _, x := range s {
		fmt.Fprintf(b, `<tr><td style="width:40%%">%s</td><td class="l" style="width:25%%"></td><td class="l" style="width:35%%">%s</td></tr><tr><td></td><td><small>imzo / подпись</small></td><td><small>F.I.Sh. / ФИО</small></td></tr>`,
			html.EscapeString(x.Role), html.EscapeString(x.Name))
	}
	b.WriteString("</table>")
}

// ---------- DOCX ----------

const (
	pageWidth = 10200 // twentieths of a point: A4 minus the margins
	docxNS    = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
)

// DOCX renders the document as a Word file.
func (d Doc) DOCX() ([]byte, error) {
	var b strings.Builder
	for _, t := range d.Title {
		b.WriteString(paragraph(t, runStyle{bold: true, size: 26}, "center", 0))
	}
	if d.Number != "" {
		b.WriteString(paragraph(d.Number, runStyle{size: 22}, "center", 200))
	}
	for _, bl := range d.Blocks {
		bl.docx(&b)
	}
	return zipParts([][2]string{
		{"[Content_Types].xml", xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`},
		{"_rels/.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/_rels/document.xml.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"word/styles.xml", xmlHead + `<w:styles ` + docxNS + `><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:cs="Times New Roman" w:eastAsia="Times New Roman"/><w:sz w:val="22"/><w:szCs w:val="22"/><w:lang w:val="ru-RU"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="80"/></w:pPr></w:pPrDefault></w:docDefaults><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style></w:styles>`},
		{"word/document.xml", xmlHead + `<w:document ` + docxNS + `><w:body>` + b.String() +
			`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="850" w:right="850" w:bottom="850" w:left="850" w:header="400" w:footer="400" w:gutter="0"/></w:sectPr></w:body></w:document>`},
	})
}

type runStyle struct {
	bold bool
	size int // half-points; 0: default
}

func run(text string, st runStyle) string {
	var b strings.Builder
	props := ""
	if st.bold {
		props += "<w:b/>"
	}
	if st.size > 0 {
		props += fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, st.size, st.size)
	}
	b.WriteString("<w:r>")
	if props != "" {
		b.WriteString("<w:rPr>" + props + "</w:rPr>")
	}
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			b.WriteString("<w:br/>")
		}
		b.WriteString(`<w:t xml:space="preserve">` + esc(strings.TrimRight(line, "\r")) + "</w:t>")
	}
	b.WriteString("</w:r>")
	return b.String()
}

func paragraph(text string, st runStyle, align string, after int) string {
	props := ""
	if after >= 0 {
		props += fmt.Sprintf(`<w:spacing w:after="%d"/>`, after)
	}
	if align != "" {
		props += `<w:jc w:val="` + align + `"/>`
	}
	return "<w:p><w:pPr>" + props + "</w:pPr>" + run(text, st) + "</w:p>"
}

func (p Para) docx(b *strings.Builder) {
	st := runStyle{bold: p.Bold}
	if p.Small {
		st.size = 18
	}
	align := ""
	if p.Center {
		align = "center"
	}
	b.WriteString(paragraph(p.Text, st, align, 80))
}

func docxTable(b *strings.Builder, borders string, widths []int, rows func(cell func(i int, text string, st runStyle, right bool, extra string) string)) {
	b.WriteString(fmt.Sprintf(`<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/>%s<w:tblLayout w:type="fixed"/><w:tblCellMar><w:left w:w="70" w:type="dxa"/><w:right w:w="70" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`, pageWidth, borders))
	for _, w := range widths {
		fmt.Fprintf(b, `<w:gridCol w:w="%d"/>`, w)
	}
	b.WriteString("</w:tblGrid>")
	rows(func(i int, text string, st runStyle, right bool, extra string) string {
		align := ""
		if right {
			align = "right"
		}
		return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>%s</w:tcPr>%s</w:tc>`, widths[i], extra, paragraph(text, st, align, 0))
	})
	b.WriteString("</w:tbl>")
	b.WriteString(paragraph("", runStyle{size: 12}, "", 0)) // Word joins two tables that stand side by side
}

func border(names []string, color string) string {
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, `<w:%s w:val="single" w:sz="4" w:space="0" w:color="%s"/>`, n, color)
	}
	return b.String()
}

func (f Fields) docx(b *strings.Builder) {
	docxTable(b, "<w:tblBorders>"+border([]string{"bottom", "insideH"}, "BBBBBB")+"</w:tblBorders>", []int{3800, pageWidth - 3800},
		func(cell func(int, string, runStyle, bool, string) string) {
			for _, r := range f {
				b.WriteString("<w:tr>" + cell(0, r[0], runStyle{}, false, "") + cell(1, r[1], runStyle{}, false, "") + "</w:tr>")
			}
		})
}

func (g Grid) docx(b *strings.Builder) {
	widths := make([]int, len(g.Columns))
	for i, c := range g.Columns {
		widths[i] = pageWidth * c.Width / 100
	}
	docxTable(b, "<w:tblBorders>"+border([]string{"top", "left", "bottom", "right", "insideH", "insideV"}, "000000")+"</w:tblBorders>", widths,
		func(cell func(int, string, runStyle, bool, string) string) {
			row := func(r []string, st runStyle, header bool) {
				b.WriteString("<w:tr>")
				if header {
					b.WriteString("<w:trPr><w:cantSplit/><w:tblHeader/></w:trPr>") // the header repeats on every page
				} else {
					b.WriteString("<w:trPr><w:cantSplit/></w:trPr>")
				}
				for i, c := range g.Columns {
					v := ""
					if i < len(r) {
						v = r[i]
					}
					b.WriteString(cell(i, v, st, c.Right && !header, ""))
				}
				b.WriteString("</w:tr>")
			}
			titles := make([]string, len(g.Columns))
			for i, c := range g.Columns {
				titles[i] = c.Title
			}
			row(titles, runStyle{bold: true, size: 20}, true)
			for _, r := range g.Rows {
				row(r, runStyle{size: 20}, false)
			}
			for _, r := range g.Foot {
				row(r, runStyle{bold: true, size: 20}, false)
			}
		})
}

func (s Signs) docx(b *strings.Builder) {
	b.WriteString(paragraph("", runStyle{}, "", 160))
	line := "<w:tcBorders>" + border([]string{"bottom"}, "000000") + "</w:tcBorders>"
	docxTable(b, "", []int{4100, 2500, pageWidth - 6600}, func(cell func(int, string, runStyle, bool, string) string) {
		small := runStyle{size: 16}
		for _, x := range s {
			b.WriteString("<w:tr>" + cell(0, x.Role, runStyle{}, false, "") + cell(1, "", runStyle{}, false, line) + cell(2, x.Name, runStyle{}, false, line) + "</w:tr>")
			b.WriteString("<w:tr>" + cell(0, "", small, false, "") + cell(1, "imzo / подпись", small, false, "") + cell(2, "F.I.Sh. / ФИО", small, false, "") + "</w:tr>")
		}
	})
}
