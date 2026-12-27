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
	col      int
	cx, cy   int
	w, h     int
	vertical bool
	pins     []pinPos
}

// RenderSchematicSVG produces a deterministic, orthogonal auto-laid-out SVG
// schematic with standard electrical symbols, power/GND flags, routed signal
// nets, junction dots, and a title block.
func RenderSchematicSVG(nl *model.CompiledNetlist, comps map[string]*model.Component, ercDiags []diag.Diagnostic) string {
	netByName := make(map[string]model.CompiledNet, len(nl.Nets))
	for _, n := range nl.Nets {
		netByName[n.Name] = n
	}

	// Classify each component instance into deterministic columns (0..4).
	colBuckets := make(map[int][]model.CompiledInstance)
	isShuntToGND := make(map[string]bool)
	isVertical := make(map[string]bool)

	for _, inst := range nl.Instances {
		def := comps[inst.Component]
		symKind := "generic"
		if def != nil && def.Spec.Symbol.Kind != "" {
			symKind = def.Spec.Symbol.Kind
		}

		// Determine if a 2-pin passive connects to a ground net.
		hasGND := false
		hasPower := false
		hasExtInput := false
		for _, p := range inst.Pins {
			if p.Net == "" {
				continue
			}
			n := netByName[p.Net]
			if n.Class == "ground" {
				hasGND = true
			}
			if n.Class == "power" {
				hasPower = true
				if n.External {
					hasExtInput = true
				}
			}
		}

		col := 2
		switch symKind {
		case "connector":
			if hasExtInput {
				col = 0
			} else {
				col = 4
			}
		case "ic":
			col = 2
		case "led", "diode":
			col = 4
			if hasGND {
				isShuntToGND[inst.Ref] = true
				isVertical[inst.Ref] = true
			}
		case "resistor", "capacitor", "capacitor_polarized", "inductor":
			if hasGND && len(inst.Pins) == 2 {
				isShuntToGND[inst.Ref] = true
				isVertical[inst.Ref] = true
			}
			if hasExtInput && hasGND {
				col = 1
			} else if hasExtInput {
				col = 1
			} else if hasPower && !hasGND {
				// Series passive off an output rail (e.g. LED current limiter).
				col = 3
			} else if hasPower && hasGND {
				col = 3
			} else {
				col = 3
			}
		default:
			col = 2
		}

		colBuckets[col] = append(colBuckets[col], inst)
	}

	colKeys := make([]int, 0, len(colBuckets))
	for k := range colBuckets {
		colKeys = append(colKeys, k)
	}
	sort.Ints(colKeys)

	const (
		marginX    = 90
		marginY    = 90
		colSpacing = 220
		rowSpacing = 175
	)

	// Re-index active columns compactly to avoid empty gaps.
	colIndex := make(map[int]int, len(colKeys))
	maxRows := 1
	for idx, k := range colKeys {
		colIndex[k] = idx
		sort.Slice(colBuckets[k], func(i, j int) bool {
			ai, aj := colBuckets[k][i], colBuckets[k][j]
			if ai.Group != aj.Group {
				return ai.Group < aj.Group
			}
			return ai.Ref < aj.Ref
		})
		if len(colBuckets[k]) > maxRows {
			maxRows = len(colBuckets[k])
		}
	}

	numCols := len(colKeys)
	if numCols < 1 {
		numCols = 1
	}

	canvasW := marginX*2 + (numCols-1)*colSpacing + 220
	if canvasW < 980 {
		canvasW = 980
	}
	canvasH := marginY*2 + maxRows*rowSpacing + 90
	if canvasH < 520 {
		canvasH = 520
	}

	placed := make([]*placedComp, 0, len(nl.Instances))
	pinLookup := make(map[string]pinPos)

	for _, k := range colKeys {
		ci := colIndex[k]
		cx := marginX + 100 + ci*colSpacing
		insts := colBuckets[k]
		colH := (len(insts) - 1) * rowSpacing
		startY := (canvasH - 70 - colH) / 2
		if startY < marginY+40 {
			startY = marginY + 40
		}

		for ri, inst := range insts {
			cy := startY + ri*rowSpacing
			def := comps[inst.Component]
			symKind := "generic"
			if def != nil && def.Spec.Symbol.Kind != "" {
				symKind = def.Spec.Symbol.Kind
			}
			pc := &placedComp{
				inst:     inst,
				comp:     def,
				symKind:  symKind,
				col:      ci,
				cx:       cx,
				cy:       cy,
				vertical: isVertical[inst.Ref],
			}
			assignComponentGeometry(pc, netByName)
			placed = append(placed, pc)
			for _, pp := range pc.pins {
				pinLookup[pp.ref+"\x00"+pp.pinNum] = pp
			}
		}
	}

	// Build SVG output.
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace">`, canvasW, canvasH, canvasW, canvasH)
	b.WriteByte('\n')

	// Subtle engineering grid pattern.
	b.WriteString(`<defs>`)
	b.WriteString(`<pattern id="grid" width="20" height="20" patternUnits="userSpaceOnUse"><path d="M 20 0 L 0 0 0 20" fill="none" stroke="#E2E8F0" stroke-width="0.6"/></pattern>`)
	b.WriteString(`</defs>`)
	b.WriteByte('\n')

	// Background and border.
	b.WriteString(`<rect x="0" y="0" width="100%" height="100%" fill="#FFFFFF"/>`)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<rect x="14" y="14" width="%d" height="%d" fill="url(#grid)" stroke="#0F172A" stroke-width="1.8"/>`, canvasW-28, canvasH-28)
	b.WriteByte('\n')

	// Top caption bar.
	fmt.Fprintf(&b, `<text x="30" y="40" font-size="16" font-weight="700" fill="#0F172A">%s</text>`, html.EscapeString(nl.Metadata.Name))
	if nl.Metadata.Description != "" {
		fmt.Fprintf(&b, `<text x="30" y="58" font-size="11" fill="#475569">%s</text>`, html.EscapeString(nl.Metadata.Description))
	}
	b.WriteByte('\n')

	// 1. Route signal nets first so wires sit cleanly underneath component symbols.
	signalColors := []string{"#15803D", "#1D4ED8", "#7C3AED", "#0F766E", "#B45309"}
	channelOffset := 0
	for ni, net := range nl.Nets {
		if net.Class == "ground" || net.Class == "power" {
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

	// 2. Draw power and ground flags directly on each pin belonging to power/ground nets.
	for _, net := range nl.Nets {
		if net.Class != "ground" && net.Class != "power" {
			continue
		}
		for _, c := range net.Connections {
			pp, ok := pinLookup[c.Ref+"\x00"+c.PinNumber]
			if !ok {
				continue
			}
			if net.Class == "ground" {
				drawGroundFlag(&b, pp)
			} else {
				drawPowerFlag(&b, pp, net.Name)
			}
		}
	}

	// 3. Draw component symbols and labels.
	for _, pc := range placed {
		drawSymbol(&b, pc)
	}

	// 4. Title block (bottom-right, deterministic, no timestamps).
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
	fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="11" fill="#475569">Parts: %d  |  Nets: %d  |  robotfab v%s</text>`, tbX+12, tbY+42, len(nl.Instances), len(nl.Nets), model.Version)
	fmt.Fprintf(&b, `<rect x="%d" y="%d" width="150" height="20" rx="4" fill="%s"/>`, tbX+12, tbY+49, ercBG)
	fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="10" font-weight="700" fill="%s">%s</text>`, tbX+87, tbY+62, ercFG, html.EscapeString(ercLabel))
	b.WriteByte('\n')

	b.WriteString(`</svg>`)
	b.WriteByte('\n')
	return b.String()
}

func assignComponentGeometry(pc *placedComp, netByName map[string]model.CompiledNet) {
	pins := pc.inst.Pins

	switch pc.symKind {
	case "resistor", "capacitor", "capacitor_polarized", "inductor", "diode", "led":
		if pc.vertical && len(pins) == 2 {
			pc.w, pc.h = 34, 68
			// Place the non-ground pin at the top and the ground pin at the bottom.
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
		// Connectors on the left column face right; on the right column face left.
		side := "left"
		px := pc.cx - pc.w/2
		if pc.col == 0 {
			side = "right"
			px = pc.cx + pc.w/2
		}
		for i, p := range pins {
			py := pc.cy - ((len(pins)-1)*28)/2 + i*28
			pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: side, pt: point{px, py}})
		}
		return
	}

	// Default IC / generic box symbol with side hints.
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
	// Sort endpoints left-to-right, then top-to-bottom for deterministic routing.
	sort.Slice(pts, func(i, j int) bool {
		if pts[i].pt.x != pts[j].pt.x {
			return pts[i].pt.x < pts[j].pt.x
		}
		return pts[i].pt.y < pts[j].pt.y
	})

	midX := (pts[0].pt.x+pts[len(pts)-1].pt.x)/2 + (track%5-2)*12

	// Draw orthogonal L/Z segments connecting all pins to the trunk at midX.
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

	// Draw junction dots where 3+ pins share the trunk.
	if len(pts) >= 3 {
		for _, pp := range pts {
			fmt.Fprintf(b, `<circle cx="%d" cy="%d" r="3" fill="%s"/>`, midX, pp.pt.y, color)
			b.WriteByte('\n')
		}
	}

	// Net label near trunk midpoint.
	fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="600" fill="%s">%s</text>`,
		midX, minY-6, color, html.EscapeString(netName))
	b.WriteByte('\n')
}

func drawGroundFlag(b *strings.Builder, pp pinPos) {
	x, y := pp.pt.x, pp.pt.y
	// Drop a short stub away from the pin side if horizontal.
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
		// IC / generic rectangle.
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
