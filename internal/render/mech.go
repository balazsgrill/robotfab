package render

import (
	"fmt"
	"html"
	"math"
	"strings"

	"github.com/robotfab/robotfab/internal/model"
)

// RenderMechanicalDrawingSVG renders a deterministic orthographic Top + Front
// Elevation engineering drawing with overall dimensions, mounting holes,
// component heights, and highlighted enclosure opening callouts.
func RenderMechanicalDrawingSVG(rb *model.RoutedBoard, sum *model.MechanicalSummary) string {
	if rb == nil || sum == nil {
		return `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="100"><text x="20" y="55" font-family="monospace" font-size="13">No mechanical data</text></svg>` + "\n"
	}

	bw, bh, bt := sum.BoardWidthMM, sum.BoardHeightMM, sum.BoardThickMM
	scale := 14.0
	if bw > 55 {
		scale = 9.0
	}
	if bw > 100 {
		scale = 6.0
	}

	topW := bw * scale
	topH := bh * scale
	frontH := math.Max(90.0, sum.TotalHeightMM*scale*0.9)

	canvasW := math.Max(820.0, topW+220.0)
	canvasH := 70.0 + topH + 78.0 + frontH + 76.0
	ox := (canvasW - topW) / 2
	oyTop := 72.0
	oyFrontBase := oyTop + topH + 72.0 + sum.MaxTopHeightMM*scale*0.85

	tx := func(x float64) float64 { return ox + x*scale }
	tyTop := func(y float64) float64 { return oyTop + (bh-y)*scale }
	tzFront := func(z float64) float64 { return oyFrontBase - z*scale*0.85 }

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace">`, canvasW, canvasH, canvasW, canvasH)
	b.WriteByte('\n')
	b.WriteString(`<rect x="0" y="0" width="100%" height="100%" fill="#FFFFFF"/>`)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<rect x="10" y="10" width="%.0f" height="%.0f" rx="8" fill="#F8FAFC" stroke="#CBD5E1" stroke-width="1.2"/>`, canvasW-20, canvasH-20)
	b.WriteByte('\n')

	fmt.Fprintf(&b, `<text x="26" y="34" font-size="15" font-weight="700" fill="#0F172A">Mechanical Drawing: %s</text>`, html.EscapeString(sum.BoardName))
	meta := fmt.Sprintf("Envelope: %.1f × %.1f × %.1f mm  |  Units: mm", bw, bh, sum.TotalHeightMM)
	if sum.DesignDate != "" {
		meta += "  |  " + sum.DesignDate
	}
	fmt.Fprintf(&b, `<text x="26" y="50" font-size="11" fill="#475569">%s</text>`, html.EscapeString(meta))
	b.WriteByte('\n')

	// --- TOP VIEW ---
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="10.5" font-weight="700" fill="#334155">TOP VIEW (X–Y)</text>`, ox, oyTop-10)
	fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#E2E8F0" stroke="#0F172A" stroke-width="1.8"/>`, ox, oyTop, topW, topH)
	b.WriteByte('\n')

	// Width dimension line above top view.
	fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#2563EB" stroke-width="1.2"/>`, ox, oyTop-22, ox+topW, oyTop-22)
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-size="10" font-weight="700" fill="#1D4ED8">%.2f mm</text>`, ox+topW/2, oyTop-26, bw)
	// Height dimension line left of top view.
	fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#2563EB" stroke-width="1.2"/>`, ox-24, oyTop, ox-24, oyTop+topH)
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="end" font-size="10" font-weight="700" fill="#1D4ED8">%.2f mm</text>`, ox-30, oyTop+topH/2+3, bh)
	b.WriteByte('\n')

	// Mounting holes.
	for _, mh := range sum.MountingHoles {
		mx, my := tx(mh.XMM), tyTop(mh.YMM)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="none" stroke="#64748B" stroke-width="1" stroke-dasharray="3,2"/>`, mx, my, mh.ClearanceMM*scale/2)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="#FFFFFF" stroke="#0F172A" stroke-width="1.2"/>`, mx, my, mh.DrillMM*scale/2)
		fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#475569" stroke-width="0.8"/>`, mx-4, my, mx+4, my)
		fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#475569" stroke-width="0.8"/>`, mx, my-4, mx, my+4)
	}

	// Component footprints.
	for _, fp := range rb.Footprints {
		cx := tx(fp.XMM - fp.CourtyardMM.Width/2)
		cy := tyTop(fp.YMM + fp.CourtyardMM.Height/2)
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#CBD5E1" stroke="#334155" stroke-width="1"/>`,
			cx, cy, fp.CourtyardMM.Width*scale, fp.CourtyardMM.Height*scale)
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" text-anchor="middle" font-size="8.5" font-weight="700" fill="#0F172A">%s</text>`,
			tx(fp.XMM), tyTop(fp.YMM)+3, html.EscapeString(fp.Ref))
	}

	// Highlighted enclosure openings.
	for _, op := range sum.Openings {
		ow := (op.WidthMM + 2*op.ClearanceMM) * scale
		oh := (op.HeightMM + 2*op.ClearanceMM) * scale
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#F97316" fill-opacity="0.22" stroke="#EA580C" stroke-width="1.5" stroke-dasharray="4,2"/>`,
			tx(op.CenterXMM)-ow/2, tyTop(op.CenterYMM)-oh/2, ow, oh)
	}
	b.WriteByte('\n')

	// --- FRONT ELEVATION VIEW (X-Z) ---
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="10.5" font-weight="700" fill="#334155">FRONT ELEVATION (X–Z)</text>`, ox, oyTop+topH+48)
	pcbTopY := tzFront(bt)
	pcbBotY := tzFront(0)
	fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#15803D" stroke="#0F172A" stroke-width="1.4"/>`, ox, pcbTopY, topW, pcbBotY-pcbTopY)
	b.WriteByte('\n')

	// Screw/standoff profiles in elevation.
	for _, mh := range sum.MountingHoles {
		mx := tx(mh.XMM)
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#94A3B8" stroke="#334155" stroke-width="0.9"/>`,
			mx-2.75*scale, tzFront(bt+2.8), 5.5*scale, tzFront(bt)-tzFront(bt+2.8))
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#94A3B8" stroke="#334155" stroke-width="0.9"/>`,
			mx-2.9*scale, tzFront(0), 5.8*scale, tzFront(-5.0)-tzFront(0))
	}

	// Component elevation boxes.
	for _, fp := range rb.Footprints {
		w := fp.CourtyardMM.Width
		h := 1.0
		if fp.Mechanical != nil && fp.Mechanical.BodyMM != nil {
			w = fp.Mechanical.BodyMM.Width
			h = fp.Mechanical.BodyMM.Height
		} else if fp.Category == "connector" {
			h = 8.5
		} else if fp.Category == "ic" {
			h = 1.8
		}
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#60A5FA" fill-opacity="0.55" stroke="#1E3A8A" stroke-width="1"/>`,
			tx(fp.XMM-w/2), tzFront(bt+h), w*scale, tzFront(bt)-tzFront(bt+h))
	}

	// Total Z-height callout.
	zTopY := tzFront(bt + sum.MaxTopHeightMM)
	zBotY := tzFront(-sum.MaxBotDepthMM)
	fmt.Fprintf(&b, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="#2563EB" stroke-width="1.2"/>`, ox+topW+26, zTopY, ox+topW+26, zBotY)
	fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-size="10" font-weight="700" fill="#1D4ED8">%.2f mm</text>`, ox+topW+32, (zTopY+zBotY)/2+3, sum.TotalHeightMM)
	b.WriteByte('\n')

	// Footer legend.
	fmt.Fprintf(&b, `<rect x="26" y="%.0f" width="12" height="10" fill="#F97316" fill-opacity="0.25" stroke="#EA580C" stroke-dasharray="3,2"/><text x="44" y="%.0f" font-size="10" fill="#334155">Enclosure Opening Cutout</text>`, canvasH-30, canvasH-22)
	fmt.Fprintf(&b, `<circle cx="220" cy="%.0f" r="5" fill="#FFFFFF" stroke="#0F172A"/><text x="232" y="%.0f" font-size="10" fill="#334155">M3 Mounting Hole</text>`, canvasH-25, canvasH-22)
	fmt.Fprintf(&b, `<text x="%.0f" y="%.0f" text-anchor="end" font-size="9.5" fill="#64748B">robotfab v%s  |  %d STL mesh(es)</text>`, canvasW-26, canvasH-22, model.Version, len(sum.STLFiles))
	b.WriteByte('\n')

	b.WriteString(`</svg>`)
	b.WriteByte('\n')
	return b.String()
}
