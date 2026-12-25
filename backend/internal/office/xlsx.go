// Package office writes the files people print, sign and open in Excel or Word: XLSX tables, DOCX documents and
// printable HTML pages. It uses only the standard library: the formats are ZIP archives with a few XML parts.
package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Column types: how a value is shown.
const (
	Text     = "text"
	Int      = "int"
	Qty      = "qty"      // up to three decimals
	Sum      = "sum"      // money, whole sum with thousands separators
	Date     = "date"     // time.Time
	DateTime = "datetime" // time.Time
)

type Column struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// Sheet is one table of a workbook.
type Sheet struct {
	Name    string
	Title   []string // lines above the table
	Columns []Column
	Rows    [][]any
	Totals  []any // the last row in bold; nil: none
	Note    string
}

// style indexes of styles.xml below
const (
	stDefault = iota
	stTitle
	stHeader
	stText
	stInt
	stQty
	stDate
	stDateTime
	stTotalText
	stTotalInt
	stTotalQty
	stNote
)

const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<numFmts count="2"><numFmt numFmtId="164" formatCode="dd\.mm\.yyyy"/><numFmt numFmtId="165" formatCode="dd\.mm\.yyyy\ hh:mm"/></numFmts>
<fonts count="4"><font><sz val="10"/><name val="Arial"/></font><font><b/><sz val="13"/><name val="Arial"/></font><font><b/><sz val="10"/><name val="Arial"/></font><font><i/><sz val="9"/><color rgb="FF666666"/><name val="Arial"/></font></fonts>
<fills count="4"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFE8EEF5"/><bgColor indexed="64"/></patternFill></fill><fill><patternFill patternType="solid"><fgColor rgb="FFF5F5F5"/><bgColor indexed="64"/></patternFill></fill></fills>
<borders count="2"><border><left/><right/><top/><bottom/><diagonal/></border><border><left style="thin"><color rgb="FFBFC5CC"/></left><right style="thin"><color rgb="FFBFC5CC"/></right><top style="thin"><color rgb="FFBFC5CC"/></top><bottom style="thin"><color rgb="FFBFC5CC"/></bottom><diagonal/></border></borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="12">
<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>
<xf numFmtId="0" fontId="2" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>
<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="top" wrapText="1"/></xf>
<xf numFmtId="3" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment vertical="top"/></xf>
<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="top"/></xf>
<xf numFmtId="164" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="left" vertical="top"/></xf>
<xf numFmtId="165" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1" applyAlignment="1"><alignment horizontal="left" vertical="top"/></xf>
<xf numFmtId="0" fontId="2" fillId="3" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1"/>
<xf numFmtId="3" fontId="2" fillId="3" borderId="1" xfId="0" applyNumberFormat="1" applyFont="1" applyFill="1" applyBorder="1"/>
<xf numFmtId="0" fontId="2" fillId="3" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1"/>
<xf numFmtId="0" fontId="3" fillId="0" borderId="0" xfId="0" applyFont="1"/>
</cellXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// XLSX builds a workbook, one worksheet per table. Dates are written in loc.
func XLSX(sheets []Sheet, loc *time.Location) ([]byte, error) {
	parts := [][2]string{
		{"_rels/.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/styles.xml", stylesXML},
	}
	var types, book, rels strings.Builder
	used := map[string]bool{}
	for i, sh := range sheets {
		n := i + 1
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		fmt.Fprintf(&book, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, esc(sheetName(sh.Name, n, used)), n, n)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, n, n)
		parts = append(parts, [2]string{fmt.Sprintf("xl/worksheets/sheet%d.xml", n), sheetXML(sh, loc)})
	}
	fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, len(sheets)+1)
	parts = append([][2]string{{"[Content_Types].xml", xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` + types.String() + `</Types>`}}, parts...)
	parts = append(parts,
		[2]string{"xl/workbook.xml", xmlHead + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + book.String() + `</sheets></workbook>`},
		[2]string{"xl/_rels/workbook.xml.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() + `</Relationships>`})
	return zipParts(parts)
}

func zipParts(parts [][2]string) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, p := range parts {
		w, err := z.Create(p[0])
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(p[1])); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sheetName fits Excel's rules: at most 31 characters, none of []:*?/\, unique within the workbook.
func sheetName(s string, n int, used map[string]bool) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\'`, r) {
			return ' '
		}
		return r
	}, s)
	r := []rune(strings.TrimSpace(s))
	if len(r) > 28 {
		r = r[:28]
	}
	name := strings.TrimSpace(string(r))
	if name == "" {
		name = "Лист"
	}
	if key := strings.ToLower(name); used[key] {
		name = fmt.Sprintf("%s %d", name, n)
	}
	used[strings.ToLower(name)] = true
	return name
}

func sheetXML(sh Sheet, loc *time.Location) string {
	var b strings.Builder
	b.WriteString(xmlHead + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	head := len(sh.Title) + 1
	if len(sh.Title) > 0 {
		head++ // an empty line between the title and the table
	}
	b.WriteString(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`)
	fmt.Fprintf(&b, `<sheetViews><sheetView workbookViewId="0"><pane ySplit="%d" topLeftCell="A%d" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`, head, head+1)
	b.WriteString(`<cols>`)
	for i, c := range sh.Columns {
		fmt.Fprintf(&b, `<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, i+1, i+1, columnWidth(sh, i, c))
	}
	b.WriteString(`</cols><sheetData>`)
	row := 0
	for i, t := range sh.Title {
		row++
		st := stDefault
		if i == 0 {
			st = stTitle
		}
		fmt.Fprintf(&b, `<row r="%d">%s</row>`, row, cellXML(0, row, t, Text, st, loc))
	}
	if row > 0 {
		row++
	}
	row++
	fmt.Fprintf(&b, `<row r="%d">`, row)
	for i, c := range sh.Columns {
		b.WriteString(cellXML(i, row, c.Title, Text, stHeader, loc))
	}
	b.WriteString(`</row>`)
	first := row
	for _, r := range sh.Rows {
		row++
		fmt.Fprintf(&b, `<row r="%d">`, row)
		for i, c := range sh.Columns {
			var v any
			if i < len(r) {
				v = r[i]
			}
			b.WriteString(cellXML(i, row, v, c.Type, styleOf(c.Type, false), loc))
		}
		b.WriteString(`</row>`)
	}
	last := row
	if sh.Totals != nil {
		row++
		fmt.Fprintf(&b, `<row r="%d">`, row)
		for i, c := range sh.Columns {
			var v any
			if i < len(sh.Totals) {
				v = sh.Totals[i]
			}
			b.WriteString(cellXML(i, row, v, c.Type, styleOf(c.Type, true), loc))
		}
		b.WriteString(`</row>`)
	}
	if sh.Note != "" {
		row += 2
		fmt.Fprintf(&b, `<row r="%d">%s</row>`, row, cellXML(0, row, sh.Note, Text, stNote, loc))
	}
	b.WriteString(`</sheetData>`)
	if len(sh.Columns) > 0 && last > first {
		fmt.Fprintf(&b, `<autoFilter ref="A%d:%s%d"/>`, first, columnName(len(sh.Columns)-1), last)
	}
	b.WriteString(`<pageMargins left="0.4" right="0.4" top="0.5" bottom="0.5" header="0.3" footer="0.3"/><pageSetup paperSize="9" orientation="landscape" fitToHeight="0"/></worksheet>`)
	return b.String()
}

func styleOf(typ string, total bool) int {
	switch typ {
	case Int, Sum:
		if total {
			return stTotalInt
		}
		return stInt
	case Qty:
		if total {
			return stTotalQty
		}
		return stQty
	case Date:
		if !total {
			return stDate
		}
	case DateTime:
		if !total {
			return stDateTime
		}
	}
	if total {
		return stTotalText
	}
	return stText
}

func columnWidth(sh Sheet, i int, c Column) float64 {
	switch c.Type {
	case Date:
		return 12
	case DateTime:
		return 17
	}
	longest := 0
	for _, w := range strings.Fields(c.Title) {
		longest = max(longest, utf8.RuneCountInString(w))
	}
	for n, r := range sh.Rows {
		if n > 300 {
			break
		}
		if i < len(r) {
			longest = max(longest, utf8.RuneCountInString(plain(r[i])))
		}
	}
	return math.Min(math.Max(float64(longest)+3, 7), 48)
}

func columnName(i int) string {
	name := ""
	for i++; i > 0; i = (i - 1) / 26 {
		name = string(rune('A'+(i-1)%26)) + name
	}
	return name
}

func cellXML(col, row int, v any, typ string, style int, loc *time.Location) string {
	ref := columnName(col) + strconv.Itoa(row)
	switch x := deref(v).(type) {
	case nil:
		return fmt.Sprintf(`<c r="%s" s="%d"/>`, ref, style)
	case time.Time:
		if x.IsZero() {
			return fmt.Sprintf(`<c r="%s" s="%d"/>`, ref, style)
		}
		return fmt.Sprintf(`<c r="%s" s="%d"><v>%s</v></c>`, ref, style, strconv.FormatFloat(excelDate(x.In(loc), typ == Date), 'f', -1, 64))
	case int:
		return fmt.Sprintf(`<c r="%s" s="%d"><v>%d</v></c>`, ref, style, x)
	case int32:
		return fmt.Sprintf(`<c r="%s" s="%d"><v>%d</v></c>`, ref, style, x)
	case int64:
		return fmt.Sprintf(`<c r="%s" s="%d"><v>%d</v></c>`, ref, style, x)
	case float64:
		return fmt.Sprintf(`<c r="%s" s="%d"><v>%s</v></c>`, ref, style, strconv.FormatFloat(math.Round(x*1000)/1000, 'f', -1, 64))
	default:
		// text is always an inline string: a value like "=1+1" typed by a resident never becomes a formula
		s := fmt.Sprint(x)
		if s == "" {
			return fmt.Sprintf(`<c r="%s" s="%d"/>`, ref, style)
		}
		return fmt.Sprintf(`<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, esc(s))
	}
}

// excelDate counts days from 1899-12-30, the way Excel stores dates.
func excelDate(t time.Time, dateOnly bool) float64 {
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	days := math.Round(day.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	if dateOnly {
		return days
	}
	return math.Round((days+float64(t.Hour()*3600+t.Minute()*60+t.Second())/86400)*1e6) / 1e6
}

// deref turns typed pointers of scanned columns into values; nil pointers become nil.
func deref(v any) any {
	switch x := v.(type) {
	case *string:
		if x == nil {
			return nil
		}
		return *x
	case *int64:
		if x == nil {
			return nil
		}
		return *x
	case *int32:
		if x == nil {
			return nil
		}
		return *x
	case *float64:
		if x == nil {
			return nil
		}
		return *x
	case *time.Time:
		if x == nil {
			return nil
		}
		return *x
	}
	return v
}

func plain(v any) string {
	if v = deref(v); v == nil {
		return ""
	}
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(math.Round(f*1000)/1000, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// esc escapes text for XML and drops characters XML 1.0 forbids (a pasted control character would break the file).
func esc(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || (r >= 0x20 && r != 0xFFFE && r != 0xFFFF && r != utf8.RuneError) {
			return r
		}
		return -1
	}, s)
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return strings.ReplaceAll(b.String(), "&#xA;", "\n")
}

// Money formats a whole sum with spaces between thousands: 1 250 000.
func Money(v int64) string {
	s := strconv.FormatInt(v, 10)
	sign := ""
	if v < 0 {
		sign, s = "−", s[1:]
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune('\u00a0')
		}
		b.WriteRune(r)
	}
	return sign + b.String()
}
