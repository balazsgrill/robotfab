package render

import (
	"fmt"
	"html"
	"math"
	"strings"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

// RenderPCBSVG renders a deterministic layer-by-layer 2D PCB preview SVG with
// cleared GND copper pours, M3 corner mounting holes, HV isolation fences,
// board name/date silkscreen, orientation marks, and connector pin names.
func RenderPCBSVG(rb *model.RoutedBoard, drcDiags []diag.Diagnostic, layerFilter string) string {
	if rb == nil {
		return `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="100"><text x="20" y="55" font-family="monospace" font-size="13">No PCB layout</text></svg>` + "\n"
	}
	if layerFilter == "" {
		layerFilter = "all"
	}
	showTop := layerFilter == "all" || layerFilter == "F.Cu"
	showBot := layerFilter == "all" || layerFilter == "B.Cu"

	bw, bh := rb.Outline.Width, rb.Outline.Height
	scale := 18.0
	if bw > 50 {
		scale = 12.0
	}
	if bw > 100 {
		scale = 7.0
	}

	const (
		marginX = 64.0
		headerH = 60.0
		footerH = 82.0
	)
	svgBoardW := bw * scale
	svgBoardH := bh * scale
	canvasW := math.Max(780, svgBoardW+marginX*2)
	canvasH := headerH + svgBoardH + footerH
	ox := (canvasW - svgBoardW) / 2
	oy := headerH

	tx := func(xMM float64) float64 { return ox + xMM*scale }
	ty := func(yMM float64) float64 { return oy + (bh-yMM)*scale }

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace">`, canvasW, canvasH, canvasW, canvasH)
	b.WriteByte('\n')
	b.WriteString(`<rect x="0" y="0" width="100%" height="100%" fill="#FFFFFF"/>`)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<rect x="10" y="10" width="%.0f" height="%.0f" rx="8" fill="#F8FAFC" stroke="#CBD5E1" stroke-width="1.2"/>`, canvasW-20, canvasH-20)
	b.WriteByte('\n')

	title := fmt.Sprintf("PCB Layout: %s (%s)", rb.Metadata.Name, layerFilter)
	if layerFilter == "all" {
		title = fmt.Sprintf("PCB Layout: %s (Composite F.Cu + B.Cu)", rb.Metadata.Name)
	}
	fmt.Fprintf(&b, `<text x="26" y="34" font-size="15" font-weight="700" fill="#0F172A">%s</text>`, html.EscapeString(title))
	meta := fmt.Sprintf("%.1f × %.1f mm  |  %d layers  |  %.1f mm thick", bw, bh, rb.Layers, rb.ThicknessMM)
	if rb.DesignDate != "" {
		meta += "  |  " + rb.DesignDate
	}
	fmt.Fprintf(&b, `<text x="26" y="50" font-size="11" fill="#475569">%s</text>`, html.EscapeString(meta))
	b.WriteByte('\n')

	// Board substrate.
	rx := 0.0
	if rb.Outline.CornerRadiusMM != nil {
		rx = *rb.Outline.CornerRadiusMM * scale
	}
	fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" fill="#0F3D2E" stroke="#FACC15" stroke-width="2.2"/>`, ox, oy, svgBoardW, svgBoardH, rx)
	b.WriteByte('\n')

	// Cleared copper pours (shows actual cutouts around non-GND pads, vias, holes, and HV moats).
	for _, r := range rb.CopperPours {
		if (r.Layer == "F.Cu" && !showTop) || (r.Layer == "B.Cu" && !showBot) {
			continue
		}
		color := "#3B82F6"
		if r.Layer == "F.Cu" {
			color = "#EF4444"
		}
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s" fill-opacity="0.20"/>`,
			tx(r.X1MM), ty(r.Y2MM), (r.X2MM-r.X1MM)*scale, (r.Y2MM-r.Y1MM)*scale, color)
	}
	b.WriteByte('\n')

	// Keepouts.
	for _, ko := range rb.Keepouts {
		kx := tx(ko.XMM)
		ky := ty(ko.YMM + ko.HeightMM)
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#EF4444" fill-opacity="0.16" stroke="#EF4444" stroke-width="1.2" stroke-dasharray="4,3"/>`,
			kx, ky, ko.WidthMM*scale, ko.HeightMM*scale)
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-size="8.5" fill="#FCA5A5">%s</text>`, kx+3, ky+11, html.EscapeString(ko.Name))
		b.WriteByte('\n')
	}

	// Bottom copper tracks (blue).
	if showBot {
		for _, t := range rb.Tracks {
			if t.Layer != "B.Cu" {
				continue
			}
			fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#3B82F6" stroke-width="%.2f" stroke-linecap="round" opacity="0.90"/>`,
				tx(t.X1MM), ty(t.Y1MM), tx(t.X2MM), ty(t.Y2MM), math.Max(1.5, t.WidthMM*scale))
			b.WriteByte('\n')
		}
	}

	// Top copper tracks (red).
	if showTop {
		for _, t := range rb.Tracks {
			if t.Layer != "F.Cu" {
				continue
			}
			fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#EF4444" stroke-width="%.2f" stroke-linecap="round" opacity="0.92"/>`,
				tx(t.X1MM), ty(t.Y1MM), tx(t.X2MM), ty(t.Y2MM), math.Max(1.5, t.WidthMM*scale))
			b.WriteByte('\n')
		}
	}

	// Vias.
	for _, v := range rb.Vias {
		vx, vy := tx(v.XMM), ty(v.YMM)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="#EAB308" stroke="#0F172A" stroke-width="0.6"/>`, vx, vy, v.DiameterMM*scale/2)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="#0F172A"/>`, vx, vy, v.DrillMM*scale/2)
		b.WriteByte('\n')
	}

	// M3 corner mounting holes (drill + clearance ring).
	for _, mh := range rb.MountingHoles {
		mx, my := tx(mh.XMM), ty(mh.YMM)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="none" stroke="#E2E8F0" stroke-width="0.9" stroke-dasharray="3,2"/>`, mx, my, mh.ClearanceMM*scale/2)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="#0F172A" stroke="#CBD5E1" stroke-width="1.0"/>`, mx, my, mh.DrillMM*scale/2)
		b.WriteByte('\n')
	}

	// Footprints, pads, orientation marks, and connector pin names.
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if !p.ThroughHole && ((p.Layer == "F.Cu" && !showTop) || (p.Layer == "B.Cu" && !showBot)) {
				continue
			}
			px, py := tx(p.XMM), ty(p.YMM)
			pw, ph := p.WidthMM*scale, p.HeightMM*scale
			fill := "#F59E0B"
			if p.ThroughHole {
				fill = "#FBBF24"
			} else if p.Layer == "B.Cu" {
				fill = "#60A5FA"
			}
			if p.Shape == "round" {
				r := math.Max(pw, ph) / 2
				fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="%s" stroke="#78350F" stroke-width="0.6"/>`, px, py, r, fill)
			} else {
				fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="1.5" fill="%s" stroke="#78350F" stroke-width="0.6"/>`, px-pw/2, py-ph/2, pw, ph, fill)
			}
			if p.ThroughHole && p.DrillMM != nil {
				fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="#0F172A"/>`, px, py, (*p.DrillMM)*scale/2)
			}
			b.WriteByte('\n')
		}

		if (fp.Side == "top" && showTop) || (fp.Side == "bottom" && showBot) {
			cx := tx(fp.XMM - fp.CourtyardMM.Width/2)
			cy := ty(fp.YMM + fp.CourtyardMM.Height/2)
			cw := fp.CourtyardMM.Width * scale
			ch := fp.CourtyardMM.Height * scale
			fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="none" stroke="#F8FAFC" stroke-width="1" stroke-dasharray="3,2" opacity="0.85"/>`, cx, cy, cw, ch)
			fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-size="9.5" font-weight="700" fill="#FFFFFF">%s</text>`,
				tx(fp.XMM), ty(fp.YMM)+3, html.EscapeString(fp.Ref))

			// Orientation markings.
			switch fp.SymbolKind {
			case "ic", "connector":
				fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="2.6" fill="#FFFFFF"/>`, cx+5, cy+5)
			case "capacitor_polarized":
				fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-size="11" font-weight="700" fill="#FDE047">+</text>`, cx-9, cy+10)
			case "diode", "led":
				fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#FDE047" stroke-width="2.2"/>`, cx+cw+3, cy, cx+cw+3, cy+ch)
			}

			// External connector pin names/nets on silkscreen.
			if fp.Category == "connector" || fp.SymbolKind == "connector" {
				for _, p := range fp.Pads {
					lbl := fp.PinNames[p.Number]
					if lbl == "" {
						lbl = p.Net
					}
					if lbl == "" {
						continue
					}
					anchor := "start"
					lx := tx(p.XMM+p.WidthMM/2) + 4
					if fp.XMM > bw/2 {
						anchor = "end"
						lx = tx(p.XMM-p.WidthMM/2) - 4
					}
					fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="%s" font-size="8" font-weight="700" fill="#F8FAFC">%s</text>`,
						lx, ty(p.YMM)+3, anchor, html.EscapeString(lbl))
				}
			}
			b.WriteByte('\n')
		}
	}

	// Silkscreen board name, revision & design date (top edge center).
	if showTop {
		silkHeader := rb.Metadata.Name
		if rb.Metadata.Revision != "" {
			silkHeader += " " + rb.Metadata.Revision
		}
		if rb.DesignDate != "" {
			silkHeader += "  " + rb.DesignDate
		}
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-size="10" font-weight="700" fill="#FFFFFF" letter-spacing="0.4">%s</text>`,
			tx(bw/2), ty(bh-1.6), html.EscapeString(silkHeader))
		b.WriteByte('\n')
	}

	// High-voltage isolation fences & HV warnings on silkscreen.
	for _, hv := range rb.HVIsolationBoxes {
		hx := tx(hv.X1MM)
		hy := ty(hv.Y2MM)
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="none" stroke="#FACC15" stroke-width="1.8" stroke-dasharray="6,3"/>`,
			hx, hy, (hv.X2MM-hv.X1MM)*scale, (hv.Y2MM-hv.Y1MM)*scale)
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-size="9" font-weight="700" fill="#FACC15">HV %.0fV (%.1fmm)</text>`,
			hx+3, hy-4, math.Abs(hv.VoltageV), hv.ClearanceMM)
		b.WriteByte('\n')
	}

	// Footer legend + DRC status badge.
	fy := oy + svgBoardH + 28
	fmt.Fprintf(&b, `<line x1="26" y1="%.0f" x2="44" y2="%.0f" stroke="#EF4444" stroke-width="3"/><text x="50" y="%.0f" font-size="10" fill="#334155">F.Cu</text>`, fy, fy, fy+3)
	fmt.Fprintf(&b, `<line x1="92" y1="%.0f" x2="110" y2="%.0f" stroke="#3B82F6" stroke-width="3"/><text x="116" y="%.0f" font-size="10" fill="#334155">B.Cu/Pour</text>`, fy, fy, fy+3)
	fmt.Fprintf(&b, `<rect x="184" y="%.0f" width="10" height="10" fill="#F59E0B"/><text x="199" y="%.0f" font-size="10" fill="#334155">Pad/Via</text>`, fy-5, fy+3)
	fmt.Fprintf(&b, `<circle cx="262" cy="%.0f" r="5" fill="#0F172A" stroke="#64748B"/><text x="272" y="%.0f" font-size="10" fill="#334155">M3 Hole</text>`, fy, fy+3)

	errs, warns, _ := diag.Counts(drcDiags)
	drcLabel := fmt.Sprintf("DRC: PASS (%dW)", warns)
	drcBG, drcFG := "#DCFCE7", "#166534"
	if errs > 0 {
		drcLabel = fmt.Sprintf("DRC: FAIL (%dE/%dW)", errs, warns)
		drcBG, drcFG = "#FEE2E2", "#991B1B"
	}
	fmt.Fprintf(&b, `<rect x="%.0f" y="%.0f" width="155" height="22" rx="4" fill="%s"/>`, canvasW-180, fy-11, drcBG)
	fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" text-anchor="middle" font-size="10" font-weight="700" fill="%s">%s</text>`, canvasW-102, fy+3, drcFG, html.EscapeString(drcLabel))
	b.WriteByte('\n')

	statsLine := fmt.Sprintf("Parts: %d  |  Tracks: %d (%.1f mm)  |  Vias: %d  |  Holes: %d  |  Util: %.1f%%  |  v%s",
		rb.Stats.FootprintCount, rb.Stats.TrackCount, rb.Stats.TotalTraceLengthMM, rb.Stats.ViaCount, len(rb.MountingHoles), rb.Stats.UtilizationPct, model.Version)
	fmt.Fprintf(&b, `<text x="26" y="%.0f" font-size="9.5" fill="#64748B">%s</text>`, fy+30, html.EscapeString(statsLine))
	b.WriteByte('\n')

	b.WriteString(`</svg>`)
	b.WriteByte('\n')
	return b.String()
}
