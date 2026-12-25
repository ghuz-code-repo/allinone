package domain

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// ScannedCode is what a camera or a hand scanner read from goods, tools or our own labels.
type ScannedCode struct {
	Raw    string // as scanned, trimmed
	Key    string // for comparison: "G:<GTIN-14>" for goods, "S:<letters and digits>" for everything else
	Kind   string // barcode | gs1 | label | text
	GTIN   string // 14 digits, for barcode and gs1
	Serial string // serial number inside a GS1 code
	Label  string // our own label: "material" or "tool"
	ID     int64  // our own label: the id
}

// Label prefixes of the QR codes printed by the CRM: AIO:M:<material id>, AIO:T:<tool id>.
const (
	LabelMaterial = "AIO:M:"
	LabelTool     = "AIO:T:"
)

var (
	labelRe    = regexp.MustCompile(`^AIO:([MT]):(\d{1,18})$`)
	gs1Paren   = regexp.MustCompile(`\((\d{2,4})\)([^(]+)`)
	gs1LinkRe  = regexp.MustCompile(`(?i)^https?://[^/]+/(?:.*/)?01/(\d{8,14})(?:/.*?21/([^/?#]+))?`)
	symbologyR = regexp.MustCompile(`^\][A-Za-z]\d`)
)

// ParseCode recognizes our own labels, EAN-8/UPC-A/EAN-13/ITF-14 bar codes and GS1 codes (DataMatrix, Code 128, GS1 links);
// anything else is kept as text: a serial number or an article.
func ParseCode(raw string) ScannedCode {
	s := strings.TrimSpace(raw)
	c := ScannedCode{Raw: s, Kind: "text"}
	if s == "" {
		return c
	}
	if m := labelRe.FindStringSubmatch(strings.ToUpper(s)); m != nil {
		id, _ := strconv.ParseInt(m[2], 10, 64)
		c.Kind, c.ID, c.Label = "label", id, map[string]string{"M": "material", "T": "tool"}[m[1]]
		c.Key = "L:" + m[1] + ":" + m[2]
		return c
	}
	if gtin := normalizeGTIN(s); gtin != "" {
		c.Kind, c.GTIN, c.Key = "barcode", gtin, "G:"+gtin
		return c
	}
	if gtin, serial := parseGS1(s); gtin != "" {
		c.Kind, c.GTIN, c.Serial, c.Key = "gs1", gtin, serial, "G:"+gtin
		return c
	}
	c.Key = "S:" + CodeText(s)
	return c
}

// CodeText is the comparable form of a serial number or an article: letters and digits in upper case (zeros are kept).
func CodeText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, s)
}

// normalizeGTIN returns the 14-digit form of a bar code with a correct check digit, otherwise "".
func normalizeGTIN(s string) string {
	switch len(s) {
	case 8, 12, 13, 14:
	default:
		return ""
	}
	if strings.Trim(s, "0123456789") != "" || strings.Trim(s, "0") == "" {
		return ""
	}
	g := strings.Repeat("0", 14-len(s)) + s
	sum := 0
	for i := 0; i < 13; i++ {
		d := int(g[i] - '0')
		if i%2 == 0 {
			d *= 3
		}
		sum += d
	}
	if (10-sum%10)%10 != int(g[13]-'0') {
		return ""
	}
	return g
}

// parseGS1 takes the GTIN (01) and the serial number (21) out of a GS1 code.
func parseGS1(s string) (gtin, serial string) {
	if m := gs1LinkRe.FindStringSubmatch(s); m != nil {
		return normalizeGTIN(m[1]), m[2]
	}
	if strings.HasPrefix(s, "(") {
		for _, m := range gs1Paren.FindAllStringSubmatch(s, -1) {
			switch m[1] {
			case "01", "02":
				gtin = normalizeGTIN(strings.TrimSpace(m[2]))
			case "21":
				serial = strings.TrimSpace(m[2])
			}
		}
		return gtin, serial
	}
	s = symbologyR.ReplaceAllString(s, "")
	s = strings.TrimLeft(s, "\x1d")
	if len(s) < 16 || !strings.HasPrefix(s, "01") {
		return "", ""
	}
	if gtin = normalizeGTIN(s[2:16]); gtin == "" {
		return "", ""
	}
	// element strings after the GTIN: fixed-length dates may stand before the serial number
	rest := s[16:]
	for rest != "" {
		rest = strings.TrimLeft(rest, "\x1d")
		switch {
		case strings.HasPrefix(rest, "21"):
			serial, _, _ = strings.Cut(rest[2:], "\x1d")
			return gtin, serial
		case len(rest) >= 8 && (strings.HasPrefix(rest, "11") || strings.HasPrefix(rest, "13") || strings.HasPrefix(rest, "15") || strings.HasPrefix(rest, "17")):
			rest = rest[8:]
		default: // a variable-length element (batch and so on) ends with a separator
			_, after, ok := strings.Cut(rest, "\x1d")
			if !ok {
				return gtin, ""
			}
			rest = after
		}
	}
	return gtin, ""
}

// MakerPrefix is the part of a GTIN shared by goods of one manufacturer. The real length of a company prefix varies
// (GS1 gives 7 to 10 digits), so this is a hint for a person, not a fact. In-store codes (prefix 2) have no maker.
func MakerPrefix(gtin string) string {
	if len(gtin) != 14 || gtin[1] == '2' || strings.HasPrefix(gtin, "000000") {
		return ""
	}
	return gtin[1:9]
}
