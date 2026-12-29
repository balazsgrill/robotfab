package render

import (
	"fmt"
	"html"
	"sort"
	"strings"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

type point struct {
	x, y int
}

type pinPos struct {
	ref    string
	pinNum string
	name   string
	pType  string
	net    string
	side   string // "left", "right", "top", "bottom"
	pt     point
}

type placedComp struct {
	inst     model.CompiledInstance
	comp     *model.Component
	symKind  string
	zoneID   string
	cx, cy   int
	w, h     int
	vertical bool
	pins     []pinPos
}

type zoneFrame struct {
	id    string
	title string
	x, y  int
	w, h  int
}

// RenderSchematicSVG produces a deterministic, zone-separated SVG schematic with:
//   - Dashed functional zone frames ordered by spec.zones (or logical flow)
//   - Direct orthogonal wires for local (intra-zone) signal nets
//   - Named net-label tag flags for inter-zone / explicitly named nets
//   - Power flags and 3-bar GND symbols for power/ground rails
//   - Explicit 'X' no-connect markers on every unconnected pin
func RenderSchematicSVG(nl *model.CompiledNetlist, comps map[string]*model.Component, ercDiags []diag.Diagnostic) string {
	netByName := make(map[string]model.CompiledNet, len(nl.Nets))
	for _, n := range nl.Nets {
		netByName[n.Name] = n
	}

	// Build functional zone metadata map.
	zoneTitle := make(map[string]string, len(nl.Zones))
	declaredOrder := make([]string, 0, len(nl.Zones))
	for _, z := range nl.Zones {
		zoneTitle[z.ID] = z.Title
		declaredOrder = append(declaredOrder, z.ID)
	}

	// Group instances by zone (inst.Group; fallback "circuit").
	zoneOfRef := make(map[string]string, len(nl.Instances))
	zoneBuckets := make(map[string][]model.CompiledInstance)
	isVertical := make(map[string]bool)

	for _, inst := range nl.Instances {
		zid := strings.TrimSpace(inst.Group)
		if zid == "" {
			zid = "circuit"
		}
		zoneOfRef[inst.Ref] = zid
		zoneBuckets[zid] = append(zoneBuckets[zid], inst)

		def := comps[inst.Component]
		symKind := "generic"
		if def != nil && def.Spec.Symbol.Kind != "" {
			symKind = def.Spec.Symbol.Kind
		}

		hasGND := false
		for _, p := range inst.Pins {
			if p.Net != "" && netByName[p.Net].Class == "ground" {
				hasGND = true
			}
		}
		switch symKind {
		case "led", "diode":
			if hasGND {
				isVertical[inst.Ref] = true
			}
		case "resistor", "capacitor", "capacitor_polarized", "inductor":
			if hasGND && len(inst.Pins) == 2 {
				isVertical[inst.Ref] = true
			}
		}
	}

	// Order zones deterministically: declared order first, then logical flow priority, then alphabetical.
	flowRank := map[string]int{
		"input":        0,
		"power_in":     1,
		"conditioning": 2,
		"regulator":    3,
		"core":         3,
		"output":       4,
		"indicator":    5,
	}
	declaredRank := make(map[string]int, len(declaredOrder))
	for i, id := range declaredOrder {
		declaredRank[id] = i
	}
	zoneIDs := make([]string, 0, len(zoneBuckets))
	for id := range zoneBuckets {
		zoneIDs = append(zoneIDs, id)
	}
	sort.Slice(zoneIDs, func(i, j int) bool {
		a, b := zoneIDs[i], zoneIDs[j]
		da, oka := declaredRank[a]
		db, okb := declaredRank[b]
		if oka && okb {
			return da < db
		}
		if oka != okb {
			return oka
		}
		fa, foka := flowRank[strings.ToLower(a)]
		fb, fokb := flowRank[strings.ToLower(b)]
		if foka && fokb && fa != fb {
			return fa < fb
		}
		if foka != fokb {
			return foka
		}
		return a < b
	})

	// Layout zones side-by-side in clean columns.
	const (
		outerMarginX = 48
		outerTopY    = 84
		zonePadX     = 84
		zonePadTop   = 64
		zonePadBot   = 58
		zoneGapX     = 44
		itemGapY     = 175
		itemGapX     = 190
	)

	var placed []*placedComp
	var frames []zoneFrame
	pinLookup := make(map[string]pinPos)

	curX := outerMarginX
	maxZoneH := 0

	for _, zid := range zoneIDs {
		insts := zoneBuckets[zid]
		sort.Slice(insts, func(i, j int) bool {
			return insts[i].Ref < insts[j].Ref
		})

		// Use 1 column for <= 3 parts, 2 columns for larger zones.
		subCols := 1
		if len(insts) > 3 {
			subCols = 2
		}
		rows := (len(insts) + subCols - 1) / subCols
		if rows < 1 {
			rows = 1
		}

		zw := zonePadX*2 + (subCols-1)*itemGapX + 120
		zh := zonePadTop + zonePadBot + (rows-1)*itemGapY + 90
		if zh < 290 {
			zh = 290
		}
		if zh > maxZoneH {
			maxZoneH = zh
		}

		title := zoneTitle[zid]
		if title == "" {
			title = formatZoneTitle(zid)
		}
		frames = append(frames, zoneFrame{
			id:    zid,
			title: title,
			x:     curX,
			y:     outerTopY,
			w:     zw,
			h:     zh,
		})

		for idx, inst := range insts {
			sc := idx / rows
			sr := idx % rows
			cx := curX + zonePadX + 60 + sc*itemGapX
			cy := outerTopY + zonePadTop + 56 + sr*itemGapY

			def := comps[inst.Component]
			symKind := "generic"
			if def != nil && def.Spec.Symbol.Kind != "" {
				symKind = def.Spec.Symbol.Kind
			}
			pc := &placedComp{
				inst:     inst,
				comp:     def,
				symKind:  symKind,
				zoneID:   zid,
				cx:       cx,
				cy:       cy,
				vertical: isVertical[inst.Ref],
			}
			assignComponentGeometry(pc, netByName, sc == 0 && zid == zoneIDs[0])
			placed = append(placed, pc)
			for _, pp := range pc.pins {
				pinLookup[pp.ref+"\x00"+pp.pinNum] = pp
			}
		}

		curX += zw + zoneGapX
	}

	// Vertically center shorter zone frames? Keep top-aligned with uniform outer height.
	for i := range frames {
		frames[i].h = maxZoneH
	}

	canvasW := curX - zoneGapX + outerMarginX
	if canvasW < 980 {
		canvasW = 980
	}
	canvasH := outerTopY + maxZoneH + 106
	if canvasH < 520 {
		canvasH = 520
	}

	// Classify non-power, non-ground signal nets as local (intra-zone) vs named (inter-zone).
	isNamedNet := make(map[string]bool, len(nl.Nets))
	for _, net := range nl.Nets {
		if net.Class == "ground" || net.Class == "power" {
			continue
		}
		if net.Scope == "local" {
			isNamedNet[net.Name] = false
			continue
		}
		if net.Scope == "named" {
			isNamedNet[net.Name] = true
			continue
		}
		// Auto scope: cross-zone nets or single-pin nets become named labels.
		zones := make(map[string]bool)
		for _, c := range net.Connections {
			if z, ok := zoneOfRef[c.Ref]; ok {
				zones[z] = true
			}
		}
		isNamedNet[net.Name] = len(zones) > 1 || net.External
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace">`, canvasW, canvasH, canvasW, canvasH)
	b.WriteByte('\n')

	b.WriteString(`<defs>`)
	b.WriteString(`<pattern id="grid" width="20" height="20" patternUnits="userSpaceOnUse"><path d="M 20 0 L 0 0 0 20" fill="none" stroke="#E2E8F0" stroke-width="0.6"/></pattern>`)
	b.WriteString(`</defs>`)
	b.WriteByte('\n')

	b.WriteString(`<rect x="0" y="0" width="100%" height="100%" fill="#FFFFFF"/>`)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<rect x="14" y="14" width="%d" height="%d" fill="url(#grid)" stroke="#0F172A" stroke-width="1.8"/>`, canvasW-28, canvasH-28)
	b.WriteByte('\n')

	// Caption bar.
	fmt.Fprintf(&b, `<text x="30" y="40" font-size="16" font-weight="700" fill="#0F172A">%s</text>`, html.EscapeString(nl.Metadata.Name))
	if nl.Metadata.Description != "" {
		fmt.Fprintf(&b, `<text x="30" y="58" font-size="11" fill="#475569">%s</text>`, html.EscapeString(nl.Metadata.Description))
	}
	b.WriteByte('\n')

	// 1. Draw dashed functional zone frames.
	for _, zf := range frames {
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="8" fill="#F8FAFC" fill-opacity="0.65" stroke="#94A3B8" stroke-width="1.4" stroke-dasharray="6,4"/>`, zf.x, zf.y, zf.w, zf.h)
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="10.5" font-weight="700" letter-spacing="0.6" fill="#475569">%s</text>`, zf.x+12, zf.y+20, html.EscapeString(strings.ToUpper(zf.title)))
		b.WriteByte('\n')
	}

	// 2. Route local (intra-zone) signal nets directly inside their zone.
	signalColors := []string{"#15803D", "#1D4ED8", "#7C3AED", "#0F766E", "#B45309"}
	channelOffset := 0
	for ni, net := range nl.Nets {
		if net.Class == "ground" || net.Class == "power" || isNamedNet[net.Name] {
			continue
		}
		if len(net.Connections) < 2 {
			continue
		}
		color := signalColors[ni%len(signalColors)]
		pts := make([]pinPos, 0, len(net.Connections))
		for _, c := range net.Connections {
			if pp, ok := pinLookup[c.Ref+"\x00"+c.PinNumber]; ok {
				pts = append(pts, pp)
			}
		}
		if len(pts) < 2 {
			continue
		}
		routeSignalNet(&b, net.Name, pts, color, channelOffset)
		channelOffset++
	}

	// 3. Draw power flags, GND symbols, and named inter-zone net-label flags.
	for _, net := range nl.Nets {
		for _, c := range net.Connections {
			pp, ok := pinLookup[c.Ref+"\x00"+c.PinNumber]
			if !ok {
				continue
			}
			switch {
			case net.Class == "ground":
				drawGroundFlag(&b, pp)
			case net.Class == "power":
				drawPowerFlag(&b, pp, net.Name)
			case isNamedNet[net.Name]:
				drawNetLabelFlag(&b, pp, net.Name)
			}
		}
	}

	// 4. Draw component symbols and explicit 'X' markers on unconnected pins.
	for _, pc := range placed {
		drawSymbol(&b, pc)
		for _, pp := range pc.pins {
			if pp.net == "" {
				drawNoConnectX(&b, pp)
			}
		}
	}

	// 5. Title block (bottom-right, deterministic, no timestamps).
	errs, warns, _ := diag.Counts(ercDiags)
	ercLabel := fmt.Sprintf("ERC: PASS (%dW)", warns)
	ercBG, ercFG := "#DCFCE7", "#166534"
	if errs > 0 {
		ercLabel = fmt.Sprintf("ERC: FAIL (%dE / %dW)", errs, warns)
		ercBG, ercFG = "#FEE2E2", "#991B1B"
	}

	tbW, tbH := 330, 74
	tbX, tbY := canvasW-14-tbW, canvasH-14-tbH
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="#F8FAFC" stroke="#0F172A" stroke-width="1.5"/>`, tbX, tbY, tbW, tbH)
	b.WriteByte('\n')
	rev := nl.Metadata.Revision
	if rev == "" {
		rev = "v0.1"
	}
	fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="13" font-weight="700" fill="#0F172A">%s (%s)</text>`, tbX+12, tbY+22, html.EscapeString(nl.Metadata.Name), html.EscapeString(rev))
	fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="11" fill="#475569">Zones: %d  |  Parts: %d  |  Nets: %d  |  v%s</text>`, tbX+12, tbY+42, len(frames), len(nl.Instances), len(nl.Nets), model.Version)
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="150" height="20" rx="4" fill="%s"/>`, tbX+12, tbY+49, ercBG)
	fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="10" font-weight="700" fill="%s">%s</text>`, tbX+87, tbY+62, ercFG, html.EscapeString(ercLabel))
	b.WriteByte('\n')

	b.WriteString(`</svg>`)
	b.WriteByte('\n')
	return b.String()
}

func formatZoneTitle(id string) string {
	s := strings.ReplaceAll(id, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	if s == "" {
		return "Circuit"
	}
	return s
}

func assignComponentGeometry(pc *placedComp, netByName map[string]model.CompiledNet, faceRight bool) {
	pins := pc.inst.Pins

	switch pc.symKind {
	case "resistor", "capacitor", "capacitor_polarized", "inductor", "diode", "led":
		if pc.vertical && len(pins) == 2 {
			pc.w, pc.h = 34, 68
			topIdx, botIdx := 0, 1
			if netByName[pins[0].Net].Class == "ground" && netByName[pins[1].Net].Class != "ground" {
				topIdx, botIdx = 1, 0
			}
			pc.pins = []pinPos{
				{ref: pc.inst.Ref, pinNum: pins[topIdx].Number, name: pins[topIdx].Name, pType: pins[topIdx].Type, net: pins[topIdx].Net, side: "top", pt: point{pc.cx, pc.cy - pc.h/2}},
				{ref: pc.inst.Ref, pinNum: pins[botIdx].Number, name: pins[botIdx].Name, pType: pins[botIdx].Type, net: pins[botIdx].Net, side: "bottom", pt: point{pc.cx, pc.cy + pc.h/2}},
			}
			return
		}
		pc.w, pc.h = 74, 34
		if len(pins) == 2 {
			pc.pins = []pinPos{
				{ref: pc.inst.Ref, pinNum: pins[0].Number, name: pins[0].Name, pType: pins[0].Type, net: pins[0].Net, side: "left", pt: point{pc.cx - pc.w/2, pc.cy}},
				{ref: pc.inst.Ref, pinNum: pins[1].Number, name: pins[1].Name, pType: pins[1].Type, net: pins[1].Net, side: "right", pt: point{pc.cx + pc.w/2, pc.cy}},
			}
			return
		}
	case "connector":
		pc.w = 64
		pc.h = maxInt(60, len(pins)*28+24)
		side := "left"
		px := pc.cx - pc.w/2
		if faceRight {
			side = "right"
			px = pc.cx + pc.w/2
		}
		for i, p := range pins {
			py := pc.cy - ((len(pins)-1)*28)/2 + i*28
			pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: side, pt: point{px, py}})
		}
		return
	}

	var left, right, bottom []model.CompiledPin
	defSide := make(map[string]string)
	if pc.comp != nil {
		for _, sp := range pc.comp.Spec.Pins {
			defSide[sp.Number] = sp.Side
		}
	}
	for _, p := range pins {
		s := defSide[p.Number]
		switch s {
		case "left":
			left = append(left, p)
		case "right":
			right = append(right, p)
		case "bottom":
			bottom = append(bottom, p)
		default:
			if p.Type == "power_out" || p.Type == "output" {
				right = append(right, p)
			} else if strings.EqualFold(p.Name, "GND") || strings.EqualFold(p.Name, "VSS") {
				bottom = append(bottom, p)
			} else {
				left = append(left, p)
			}
		}
	}

	sideRows := maxInt(len(left), len(right))
	if sideRows < 1 {
		sideRows = 1
	}
	pc.w = 118
	pc.h = maxInt(74, sideRows*30+36)

	for i, p := range left {
		py := pc.cy - ((len(left)-1)*30)/2 + i*30
		pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: "left", pt: point{pc.cx - pc.w/2 - 18, py}})
	}
	for i, p := range right {
		py := pc.cy - ((len(right)-1)*30)/2 + i*30
		pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: "right", pt: point{pc.cx + pc.w/2 + 18, py}})
	}
	for i, p := range bottom {
		px := pc.cx - ((len(bottom)-1)*30)/2 + i*30
		pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: "bottom", pt: point{px, pc.cy + pc.h/2 + 18}})
	}
}

func routeSignalNet(b *strings.Builder, netName string, pts []pinPos, color string, track int) {
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].pt.x != pts[j].pt.x {
			return pts[i].pt.x < pts[j].pt.x
		}
		return pts[i].pt.y < pts[j].pt.y
	})

	midX := (pts[0].pt.x+pts[len(pts)-1].pt.x)/2 + (track%5-2)*12
	for _, pp := range pts {
		fmt.Fprintf(b, `<polyline points="%d,%d %d,%d" fill="none" stroke="%s" stroke-width="2" stroke-linejoin="round"/>`,
			pp.pt.x, pp.pt.y, midX, pp.pt.y, color)
		b.WriteByte('\n')
	}

	minY, maxY := pts[0].pt.y, pts[0].pt.y
	for _, pp := range pts[1:] {
		if pp.pt.y < minY {
			minY = pp.pt.y
		}
		if pp.pt.y > maxY {
			maxY = pp.pt.y
		}
	}
	if minY != maxY {
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2"/>`, midX, minY, midX, maxY, color)
		b.WriteByte('\n')
	}
	if len(pts) >= 3 {
		for _, pp := range pts {
			fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="3" fill="%s"/>`, midX, pp.pt.y, color)
			b.WriteByte('\n')
		}
	}
	fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="600" fill="%s">%s</text>`,
		midX, minY-6, color, html.EscapeString(netName))
	b.WriteByte('\n')
}

func drawNetLabelFlag(b *strings.Builder, pp pinPos, netName string) {
	x, y := pp.pt.x, pp.pt.y
	w := len(netName)*6 + 16
	h := 16
	switch pp.side {
	case "left":
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1D4ED8" stroke-width="1.8"/>`, x, y, x-12, y)
		fmt.Fprintf(b, `<polygon points="%d,%d %d,%d %d,%d %d,%d %d,%d" fill="#EFF6FF" stroke="#1D4ED8" stroke-width="1.4"/>`,
			x-12, y, x-18, y-h/2, x-18-w, y-h/2, x-18-w, y+h/2, x-18, y+h/2)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="700" fill="#1E40AF">%s</text>`,
			x-18-w/2, y+3, html.EscapeString(netName))
	case "top":
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1D4ED8" stroke-width="1.8"/>`, x, y, x, y-12)
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="3" fill="#EFF6FF" stroke="#1D4ED8" stroke-width="1.4"/>`,
			x-w/2, y-12-h, w, h)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="700" fill="#1E40AF">%s</text>`,
			x, y-12-h/2+3, html.EscapeString(netName))
	case "bottom":
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1D4ED8" stroke-width="1.8"/>`, x, y, x, y+12)
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="3" fill="#EFF6FF" stroke="#1D4ED8" stroke-width="1.4"/>`,
			x-w/2, y+12, w, h)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="700" fill="#1E40AF">%s</text>`,
			x, y+12+h/2+3, html.EscapeString(netName))
	default: // right
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1D4ED8" stroke-width="1.8"/>`, x, y, x+12, y)
		fmt.Fprintf(b, `<polygon points="%d,%d %d,%d %d,%d %d,%d %d,%d" fill="#EFF6FF" stroke="#1D4ED8" stroke-width="1.4"/>`,
			x+12, y, x+18, y-h/2, x+18+w, y-h/2, x+18+w, y+h/2, x+18, y+h/2)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="700" fill="#1E40AF">%s</text>`,
			x+18+w/2, y+3, html.EscapeString(netName))
	}
	b.WriteByte('\n')
}

func drawNoConnectX(b *strings.Builder, pp pinPos) {
	x, y := pp.pt.x, pp.pt.y
	fmt.Fprintf(b, `<g class="no-connect" data-pin="%s.%s">`, html.EscapeString(pp.ref), html.EscapeString(pp.pinNum))
	fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x-4, y-4, x+4, y+4)
	fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x-4, y+4, x+4, y-4)
	b.WriteString(`</g>`)
	b.WriteByte('\n')
}

func drawGroundFlag(b *strings.Builder, pp pinPos) {
	x, y := pp.pt.x, pp.pt.y
	gx, gy := x, y+18
	switch pp.side {
	case "left":
		gx = x - 16
		fmt.Fprintf(b, `<polyline points="%d,%d %d,%d %d,%d" fill="none" stroke="#334155" stroke-width="1.8"/>`, x, y, gx, y, gx, gy)
	case "right":
		gx = x + 16
		fmt.Fprintf(b, `<polyline points="%d,%d %d,%d %d,%d" fill="none" stroke="#334155" stroke-width="1.8"/>`, x, y, gx, y, gx, gy)
	case "top":
		gy = y - 16
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#334155" stroke-width="1.8"/>`, x, y, gx, gy)
	default:
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#334155" stroke-width="1.8"/>`, x, y, gx, gy)
	}
	b.WriteByte('\n')
	fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2"/>`, gx-10, gy, gx+10, gy)
	fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, gx-6, gy+4, gx+6, gy+4)
	fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.5"/>`, gx-3, gy+8, gx+3, gy+8)
	b.WriteByte('\n')
}

func drawPowerFlag(b *strings.Builder, pp pinPos, netName string) {
	x, y := pp.pt.x, pp.pt.y
	fx, fy := x, y-22
	anchor := "middle"
	labelX, labelY := fx, fy-7
	switch pp.side {
	case "left":
		fx, fy = x-18, y
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="2.2"/>`, fx, fy-7, fx, fy+7)
		anchor = "end"
		labelX, labelY = fx-5, fy+3
	case "right":
		fx, fy = x+18, y
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="2.2"/>`, fx, fy-7, fx, fy+7)
		anchor = "start"
		labelX, labelY = fx+5, fy+3
	case "bottom":
		fx, fy = x, y+18
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="2.2"/>`, fx-8, fy, fx+8, fy)
		labelY = fy + 13
	default:
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<polyline points="%d,%d %d,%d %d,%d" fill="none" stroke="#DC2626" stroke-width="2"/>`, fx-6, fy+5, fx, fy-2, fx+6, fy+5)
	}
	b.WriteByte('\n')
	fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="%s" font-size="10" font-weight="700" fill="#B91C1C">%s</text>`, labelX, labelY, anchor, html.EscapeString(netName))
	b.WriteByte('\n')
}

func drawSymbol(b *strings.Builder, pc *placedComp) {
	cx, cy := pc.cx, pc.cy
	switch pc.symKind {
	case "resistor":
		if pc.vertical {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy-pc.h/2, cx, cy-16)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy+16, cx, cy+pc.h/2)
			fmt.Fprintf(b, `<rect x="%d" y="%d" width="14" height="32" fill="#FFFFFF" stroke="#0F172A" stroke-width="2"/>`, cx-7, cy-16)
			drawSideLabel(b, cx+14, cy, "start", pc.inst.Ref, pc.inst.Value)
		} else {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-18, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+18, cy, cx+pc.w/2, cy)
			fmt.Fprintf(b, `<rect x="%d" y="%d" width="36" height="14" fill="#FFFFFF" stroke="#0F172A" stroke-width="2"/>`, cx-18, cy-7)
			drawTopLabel(b, cx, cy-14, pc.inst.Ref, pc.inst.Value)
		}
	case "capacitor", "capacitor_polarized":
		pol := pc.symKind == "capacitor_polarized"
		if pc.vertical {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy-pc.h/2, cx, cy-5)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy+5, cx, cy+pc.h/2)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.4"/>`, cx-12, cy-5, cx+12, cy-5)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.4"/>`, cx-12, cy+5, cx+12, cy+5)
			if pol {
				fmt.Fprintf(b, `<text x="%d" y="%d" font-size="11" font-weight="700" fill="#0F172A">+</text>`, cx+9, cy-10)
			}
			drawSideLabel(b, cx+16, cy, "start", pc.inst.Ref, pc.inst.Value)
		} else {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-5, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+5, cy, cx+pc.w/2, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.4"/>`, cx-5, cy-12, cx-5, cy+12)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.4"/>`, cx+5, cy-12, cx+5, cy+12)
			if pol {
				fmt.Fprintf(b, `<text x="%d" y="%d" font-size="11" font-weight="700" fill="#0F172A">+</text>`, cx-16, cy-10)
			}
			drawTopLabel(b, cx, cy-18, pc.inst.Ref, pc.inst.Value)
		}
	case "led", "diode":
		isLED := pc.symKind == "led"
		if pc.vertical {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy-pc.h/2, cx, cy-9)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy+9, cx, cy+pc.h/2)
			fmt.Fprintf(b, `<polygon points="%d,%d %d,%d %d,%d" fill="#DCFCE7" stroke="#0F172A" stroke-width="2"/>`, cx-10, cy-9, cx+10, cy-9, cx, cy+9)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.2"/>`, cx-10, cy+9, cx+10, cy+9)
			if isLED {
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#16A34A" stroke-width="1.4"/>`, cx+10, cy-2, cx+18, cy+6)
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#16A34A" stroke-width="1.4"/>`, cx+10, cy+5, cx+18, cy+13)
			}
			drawSideLabel(b, cx+22, cy, "start", pc.inst.Ref, pc.inst.Value)
		} else {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-9, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+9, cy, cx+pc.w/2, cy)
			fmt.Fprintf(b, `<polygon points="%d,%d %d,%d %d,%d" fill="#DCFCE7" stroke="#0F172A" stroke-width="2"/>`, cx-9, cy-10, cx-9, cy+10, cx+9, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.2"/>`, cx+9, cy-10, cx+9, cy+10)
			drawTopLabel(b, cx, cy-16, pc.inst.Ref, pc.inst.Value)
		}
	case "inductor":
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-24, cy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+24, cy, cx+pc.w/2, cy)
		fmt.Fprintf(b, `<path d="M %d %d A 6 6 0 0 1 %d %d A 6 6 0 0 1 %d %d A 6 6 0 0 1 %d %d A 6 6 0 0 1 %d %d" fill="none" stroke="#0F172A" stroke-width="2"/>`,
			cx-24, cy, cx-12, cy, cx, cy, cx+12, cy, cx+24, cy)
		drawTopLabel(b, cx, cy-14, pc.inst.Ref, pc.inst.Value)
	case "connector":
		bx, by := cx-pc.w/2, cy-pc.h/2
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="4" fill="#F1F5F9" stroke="#0F172A" stroke-width="2"/>`, bx, by, pc.w, pc.h)
		drawTopLabel(b, cx, by-8, pc.inst.Ref, pc.inst.Value)
		for _, pp := range pc.pins {
			if pp.side == "right" {
				fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="3.5" fill="#FFFFFF" stroke="#0F172A" stroke-width="1.8"/>`, bx+pc.w, pp.pt.y)
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="end" font-size="10" fill="#0F172A">%s</text>`, bx+pc.w-8, pp.pt.y+3, html.EscapeString(pp.pinNum))
			} else {
				fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="3.5" fill="#FFFFFF" stroke="#0F172A" stroke-width="1.8"/>`, bx, pp.pt.y)
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="start" font-size="10" fill="#0F172A">%s</text>`, bx+8, pp.pt.y+3, html.EscapeString(pp.pinNum))
			}
		}
	default:
		bx, by := cx-pc.w/2, cy-pc.h/2
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="5" fill="#FFFBEB" stroke="#0F172A" stroke-width="2"/>`, bx, by, pc.w, pc.h)
		drawTopLabel(b, cx, by-8, pc.inst.Ref, pc.inst.Value)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="10" fill="#475569">%s</text>`, cx, cy+4, html.EscapeString(pc.inst.Component))
		for _, pp := range pc.pins {
			switch pp.side {
			case "left":
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, pp.pt.x, pp.pt.y, bx, pp.pt.y)
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="start" font-size="10" font-weight="600" fill="#0F172A">%s</text>`, bx+6, pp.pt.y+3, html.EscapeString(pp.name))
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="end" font-size="8.5" fill="#64748B">%s</text>`, bx-3, pp.pt.y-3, html.EscapeString(pp.pinNum))
			case "right":
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, bx+pc.w, pp.pt.y, pp.pt.x, pp.pt.y)
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="end" font-size="10" font-weight="600" fill="#0F172A">%s</text>`, bx+pc.w-6, pp.pt.y+3, html.EscapeString(pp.name))
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="start" font-size="8.5" fill="#64748B">%s</text>`, bx+pc.w+3, pp.pt.y-3, html.EscapeString(pp.pinNum))
			case "bottom":
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, pp.pt.x, by+pc.h, pp.pt.x, pp.pt.y)
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="600" fill="#0F172A">%s</text>`, pp.pt.x, by+pc.h-6, html.EscapeString(pp.name))
			}
		}
	}
	b.WriteByte('\n')
}

func drawTopLabel(b *strings.Builder, x, y int, ref, val string) {
	if val != "" {
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="11" font-weight="700" fill="#0F172A">%s</text>`, x, y-12, html.EscapeString(ref))
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="10" fill="#475569">%s</text>`, x, y, html.EscapeString(val))
	} else {
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="11" font-weight="700" fill="#0F172A">%s</text>`, x, y, html.EscapeString(ref))
	}
}

func drawSideLabel(b *strings.Builder, x, y int, anchor, ref, val string) {
	if val != "" {
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="%s" font-size="11" font-weight="700" fill="#0F172A">%s</text>`, x, y-3, anchor, html.EscapeString(ref))
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="%s" font-size="10" fill="#475569">%s</text>`, x, y+10, anchor, html.EscapeString(val))
	} else {
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="%s" font-size="11" font-weight="700" fill="#0F172A">%s</text>`, x, y+3, anchor, html.EscapeString(ref))
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
