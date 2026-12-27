package render

import (
	"fmt"
	"html"
	"sort"
	"strings"

	"github.com/robotfab/robotfab/internal/model"
)

func pinTypeColor(t string) (bg, fg string) {
	switch t {
	case "power_in":
		return "#FEE2E2", "#991B1B"
	case "power_out":
		return "#FFEDD5", "#9A3412"
	case "input":
		return "#DBEAFE", "#1E40AF"
	case "output":
		return "#CCFBF1", "#115E59"
	case "bidirectional":
		return "#EDE9FE", "#5B21B6"
	case "passive":
		return "#E2E8F0", "#334155"
	case "open_collector", "open_drain":
		return "#FEF3C7", "#92400E"
	case "nc":
		return "#F1F5F9", "#64748B"
	default:
		return "#F1F5F9", "#475569"
	}
}

// RenderPinoutSVG generates a deterministic, self-contained SVG pinout diagram
// for a single Component manifest.
func RenderPinoutSVG(comp *model.Component) string {
	pins := append([]model.PinSpec(nil), comp.Spec.Pins...)
	sort.SliceStable(pins, func(i, j int) bool {
		return pins[i].Number < pins[j].Number
	})

	var leftPins, rightPins []model.PinSpec
	hasExplicitSide := false
	for _, p := range pins {
		if p.Side == "left" || p.Side == "right" || p.Side == "top" || p.Side == "bottom" {
			hasExplicitSide = true
			break
		}
	}

	if hasExplicitSide {
		for _, p := range pins {
			if p.Side == "right" || p.Side == "top" {
				rightPins = append(rightPins, p)
			} else {
				leftPins = append(leftPins, p)
			}
		}
	} else {
		half := (len(pins) + 1) / 2
		leftPins = pins[:half]
		rightPins = pins[half:]
	}

	rows := len(leftPins)
	if len(rightPins) > rows {
		rows = len(rightPins)
	}
	if rows < 1 {
		rows = 1
	}

	const (
		width    = 760
		headerH  = 78
		rowH     = 38
		padY     = 26
		bodyX    = 250
		bodyW    = 260
		leadLen  = 42
		footerH  = 34
	)

	bodyH := rows*rowH + 34
	height := headerH + bodyH + padY + footerH
	bodyY := headerH

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace">`, width, height, width, height)
	b.WriteByte('\n')
	b.WriteString(`<rect x="0" y="0" width="100%" height="100%" fill="#F8FAFC"/>`)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<rect x="12" y="12" width="%d" height="%d" rx="8" fill="#FFFFFF" stroke="#CBD5E1" stroke-width="1.5"/>`, width-24, height-24)
	b.WriteByte('\n')

	// Title header.
	fmt.Fprintf(&b, `<text x="32" y="42" font-size="18" font-weight="700" fill="#0F172A">%s</text>`, html.EscapeString(comp.Metadata.Name))
	b.WriteByte('\n')
	sub := fmt.Sprintf("Category: %s  |  Footprint: %s", comp.Spec.Category, comp.Spec.Footprint.Name)
	if comp.Spec.MPN != "" {
		sub += fmt.Sprintf("  |  MPN: %s", comp.Spec.MPN)
	}
	fmt.Fprintf(&b, `<text x="32" y="62" font-size="12" fill="#475569">%s</text>`, html.EscapeString(sub))
	b.WriteByte('\n')

	// Component body.
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="8" fill="#FFFBEB" stroke="#1E293B" stroke-width="2"/>`, bodyX, bodyY, bodyW, bodyH)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="5" fill="#1E293B"/>`, bodyX+18, bodyY+18)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="13" font-weight="700" fill="#0F172A">%s</text>`, bodyX+bodyW/2, bodyY+bodyH/2-4, html.EscapeString(comp.Spec.Symbol.RefPrefix+"?"))
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="11" fill="#475569">%s</text>`, bodyX+bodyW/2, bodyY+bodyH/2+14, html.EscapeString(comp.Spec.Footprint.Name))
	b.WriteByte('\n')

	// Left pins.
	for i, p := range leftPins {
		py := bodyY + 34 + i*rowH
		bg, fg := pinTypeColor(p.Type)
		fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1E293B" stroke-width="2"/>`, bodyX-leadLen, py, bodyX, py)
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="3" fill="#FFFFFF" stroke="#1E293B" stroke-width="1.5"/>`, bodyX-leadLen, py)
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="end" font-size="11" fill="#64748B">%s</text>`, bodyX-8, py-6, html.EscapeString(p.Number))
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="start" font-size="12" font-weight="600" fill="#0F172A">%s</text>`, bodyX+12, py+4, html.EscapeString(p.Name))
		b.WriteByte('\n')
		// Type pill.
		pillW := len(p.Type)*7 + 14
		pillX := bodyX - leadLen - 10 - pillW
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="20" rx="10" fill="%s"/>`, pillX, py-10, pillW, bg)
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="10" font-weight="600" fill="%s">%s</text>`, pillX+pillW/2, py+3, fg, html.EscapeString(p.Type))
		b.WriteByte('\n')
	}

	// Right pins.
	for i, p := range rightPins {
		py := bodyY + 34 + i*rowH
		bg, fg := pinTypeColor(p.Type)
		x2 := bodyX + bodyW
		fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1E293B" stroke-width="2"/>`, x2, py, x2+leadLen, py)
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="3" fill="#FFFFFF" stroke="#1E293B" stroke-width="1.5"/>`, x2+leadLen, py)
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="start" font-size="11" fill="#64748B">%s</text>`, x2+8, py-6, html.EscapeString(p.Number))
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="end" font-size="12" font-weight="600" fill="#0F172A">%s</text>`, x2-12, py+4, html.EscapeString(p.Name))
		b.WriteByte('\n')
		pillW := len(p.Type)*7 + 14
		pillX := x2 + leadLen + 10
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="20" rx="10" fill="%s"/>`, pillX, py-10, pillW, bg)
		b.WriteByte('\n')
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="10" font-weight="600" fill="%s">%s</text>`, pillX+pillW/2, py+3, fg, html.EscapeString(p.Type))
		b.WriteByte('\n')
	}

	// Footer.
	fmt.Fprintf(&b, `<text x="32" y="%d" font-size="10" fill="#64748B">Generated by robotfab v%s  |  %d pin(s)</text>`, height-22, model.Version, len(pins))
	b.WriteByte('\n')
	b.WriteString(`</svg>`)
	b.WriteByte('\n')
	return b.String()
}
