package service

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"

	"rsc.io/qr"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/office"
)

// ---------- QR labels ----------

type LabelInput struct {
	Materials []int64 `json:"materials"`
	Tools     []int64 `json:"tools"`
	Copies    int     `json:"copies"`
}

const labelsCSS = `.sheet{display:grid;grid-template-columns:repeat(3,62mm);gap:3mm;justify-content:center;width:210mm;max-width:100%;margin:16px auto;padding:10mm 0;background:#fff}
.lb{width:62mm;height:32mm;border:1px dashed #aaa;border-radius:2mm;padding:2mm;display:flex;gap:2mm;align-items:center;font-family:Arial,sans-serif;overflow:hidden;break-inside:avoid}
.lb svg{width:27mm;height:27mm;flex:none}.lb div{min-width:0;font-size:8.5pt;line-height:1.2;overflow-wrap:anywhere}.lb b{display:-webkit-box;-webkit-line-clamp:4;-webkit-box-orient:vertical;overflow:hidden}.lb span{display:block;margin-top:1mm;font-size:7.5pt;color:#333}
@media print{.sheet{margin:0;padding:0;width:auto}}`

// qrSVG draws the code as one path, with the quiet zone of four modules scanners need.
func qrSVG(text string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><path d="%s"/></svg>`, c.Size+8, c.Size+8, b.String()), nil
}

// LabelsPage makes a printable A4 sheet of QR labels for materials and tools.
func (s *Service) LabelsPage(ctx context.Context, in LabelInput, sc Scope) ([]byte, error) {
	copies := max(in.Copies, 1)
	if n := (len(in.Materials) + len(in.Tools)) * copies; n == 0 || n > 600 {
		return nil, invalid("Выберите, для чего печатать этикетки (не больше 600 штук за раз)")
	}
	var b strings.Builder
	label := func(code, title string, lines ...string) error {
		svg, err := qrSVG(code)
		if err != nil {
			return err
		}
		one := `<div class="lb">` + svg + `<div><b>` + html.EscapeString(title) + `</b>`
		for _, l := range lines {
			if l != "" {
				one += `<span>` + html.EscapeString(l) + `</span>`
			}
		}
		b.WriteString(strings.Repeat(one+`</div></div>`, copies))
		return nil
	}
	if len(in.Materials) > 0 {
		list, err := s.Materials(ctx, sc)
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			if !slices.Contains(in.Materials, m.ID) {
				continue
			}
			article := ""
			if m.Article != "" {
				article = "арт. " + m.Article
			}
			if err := label(fmt.Sprintf("%s%d", domain.LabelMaterial, m.ID), m.NameRu, m.Brand, article); err != nil {
				return nil, err
			}
		}
	}
	if len(in.Tools) > 0 {
		list, err := s.Tools(ctx, 0, false, sc)
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			if !slices.Contains(in.Tools, t.ID) {
				continue
			}
			serial := ""
			if t.Serial != "" {
				serial = "S/N " + t.Serial
			}
			if err := label(fmt.Sprintf("%s%d", domain.LabelTool, t.ID), t.Name, t.InvNumber, serial); err != nil {
				return nil, err
			}
		}
	}
	if b.Len() == 0 {
		return nil, ErrNotFound
	}
	return office.PrintPage("QR-этикетки", labelsCSS, `<div class="sheet">`+b.String()+`</div>`), nil
}
