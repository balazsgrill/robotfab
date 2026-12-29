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

const icHeaderH = 26

// RenderSchematicSVG produces a deterministic, zone-separated SVG schematic with:
//   - Dashed functional zone frames wrapped into balanced multi-row grids
//   - Connectivity-ordered component placement inside each zone
//   - Dynamic 4-side IC sizing with dedicated header bar (no pin/label collisions)
//   - Obstacle-aware orthogonal routing for local (intra-zone) signal nets
//   - Named net-label tag flags sized into guaranteed collision-free gutters
//   - Power flags, 3-bar GND symbols, and red 'X' no-connect markers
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

	// Layout zones in a multi-row grid with exact flag/label clearance and obstacle-free corridors.
	const (
		outerMarginX   = 48
		outerTopY      = 84
		zonePadTop     = 48
		zonePadBot     = 46
		zoneGapX       = 44
		zoneGapY       = 44
		leftChannelW   = 40
		centerChannelW = 100
		rightChannelW  = 40
		rowGutterY     = 46
		maxRowW        = 2200
	)

	type plannedComp struct {
		inst   model.CompiledInstance
		def    *model.Component
		sym    string
		vert   bool
		sc     int
		relCX  int
		relCY  int
		extL   int
		extR   int
		extT   int
		extB   int
	}
	type zonePlan struct {
		id    string
		title string
		w, h  int
		comps []plannedComp
	}

	plans := make([]zonePlan, 0, len(zoneIDs))
	for zIdx, zid := range zoneIDs {
		insts := orderZoneComponents(zoneBuckets[zid], nl.Nets, netByName, isNamedNet, comps)

		// Use 1 column for <= 3 parts, 2 columns for larger zones.
		subCols := 1
		if len(insts) > 3 {
			subCols = 2
		}
		rows := (len(insts) + subCols - 1) / subCols
		if rows < 1 {
			rows = 1
		}

		// Measure every component's exact body + flag + label extents per sub-column.
		maxExtL := make([]int, subCols)
		maxExtR := make([]int, subCols)
		pComps := make([]plannedComp, 0, len(insts))

		for idx, inst := range insts {
			sc := idx / rows
			def := comps[inst.Component]
			symKind := "generic"
			if def != nil && def.Spec.Symbol.Kind != "" {
				symKind = def.Spec.Symbol.Kind
			}
			faceRight := zIdx == 0 && sc == 0
			extL, extR, extT, extB := computeComponentExtents(inst, def, netByName, isNamedNet, isVertical[inst.Ref], symKind, faceRight)
			if extL > maxExtL[sc] {
				maxExtL[sc] = extL
			}
			if extR > maxExtR[sc] {
				maxExtR[sc] = extR
			}
			pComps = append(pComps, plannedComp{
				inst: inst,
				def:  def,
				sym:  symKind,
				vert: isVertical[inst.Ref],
				sc:   sc,
				extL: extL,
				extR: extR,
				extT: extT,
				extB: extB,
			})
		}

		colCenter := make([]int, subCols)
		colCenter[0] = leftChannelW + maxExtL[0]
		if subCols == 2 {
			colCenter[1] = colCenter[0] + maxExtR[0] + centerChannelW + maxExtL[1]
		}
		zw := colCenter[subCols-1] + maxExtR[subCols-1] + rightChannelW

		colY := make([]int, subCols)
		for c := 0; c < subCols; c++ {
			colY[c] = zonePadTop
		}
		for i := range pComps {
			pc := &pComps[i]
			pc.relCX = colCenter[pc.sc]
			pc.relCY = colY[pc.sc] + pc.extT
			colY[pc.sc] = pc.relCY + pc.extB + rowGutterY
		}

		maxColY := zonePadTop
		for _, cyEnd := range colY {
			yEnd := cyEnd - rowGutterY
			if yEnd > maxColY {
				maxColY = yEnd
			}
		}
		zh := maxInt(290, maxColY+zonePadBot)

		title := zoneTitle[zid]
		if title == "" {
			title = formatZoneTitle(zid)
		}
		plans = append(plans, zonePlan{
			id:    zid,
			title: title,
			w:     zw,
			h:     zh,
			comps: pComps,
		})
	}

	// Wrap zones into balanced rows constrained by maxRowW.
	var zoneRows [][]zonePlan
	curRowW := 0
	for _, zp := range plans {
		if len(zoneRows) == 0 {
			zoneRows = append(zoneRows, []zonePlan{zp})
			curRowW = zp.w
			continue
		}
		if curRowW+zoneGapX+zp.w > maxRowW {
			zoneRows = append(zoneRows, []zonePlan{zp})
			curRowW = zp.w
		} else {
			last := len(zoneRows) - 1
			zoneRows[last] = append(zoneRows[last], zp)
			curRowW += zoneGapX + zp.w
		}
	}

	var placed []*placedComp
	var frames []zoneFrame
	compsByZone := make(map[string][]*placedComp, len(plans))
	pinLookup := make(map[string]pinPos)

	curY := outerTopY
	maxRowUsedW := 0
	for rowIdx, row := range zoneRows {
		rowMaxH := 0
		for _, zp := range row {
			if zp.h > rowMaxH {
				rowMaxH = zp.h
			}
		}
		curX := outerMarginX
		for colInRow, zp := range row {
			frames = append(frames, zoneFrame{
				id:    zp.id,
				title: zp.title,
				x:     curX,
				y:     curY,
				w:     zp.w,
				h:     rowMaxH,
			})
			for _, pcSpec := range zp.comps {
				pc := &placedComp{
					inst:     pcSpec.inst,
					comp:     pcSpec.def,
					symKind:  pcSpec.sym,
					zoneID:   zp.id,
					cx:       curX + pcSpec.relCX,
					cy:       curY + pcSpec.relCY,
					vertical: pcSpec.vert,
				}
				faceRight := rowIdx == 0 && colInRow == 0 && pcSpec.sc == 0
				assignComponentGeometry(pc, netByName, faceRight)
				placed = append(placed, pc)
				compsByZone[zp.id] = append(compsByZone[zp.id], pc)
				for _, pp := range pc.pins {
					pinLookup[pp.ref+"\x00"+pp.pinNum] = pp
				}
			}
			curX += zp.w + zoneGapX
		}
		rowUsedW := curX - zoneGapX - outerMarginX
		if rowUsedW > maxRowUsedW {
			maxRowUsedW = rowUsedW
		}
		curY += rowMaxH + zoneGapY
	}

	canvasW := maxInt(980, maxRowUsedW+outerMarginX*2)
	canvasH := maxInt(520, curY-zoneGapY+106)

	// Draw flags into a buffer while collecting exact flag obstacle boxes per zone.
	var flagsBuf strings.Builder
	flagBoxesByZone := make(map[string][]box, len(frames))
	for _, net := range nl.Nets {
		for _, c := range net.Connections {
			pp, ok := pinLookup[c.Ref+"\x00"+c.PinNumber]
			if !ok {
				continue
			}
			zid := zoneOfRef[c.Ref]
			switch {
			case net.Class == "ground":
				fb := drawGroundFlag(&flagsBuf, pp)
				flagBoxesByZone[zid] = append(flagBoxesByZone[zid], fb)
			case net.Class == "power":
				fb := drawPowerFlag(&flagsBuf, pp, net.Name)
				flagBoxesByZone[zid] = append(flagBoxesByZone[zid], fb)
			case isNamedNet[net.Name]:
				fb := drawNetLabelFlag(&flagsBuf, pp, net.Name)
				flagBoxesByZone[zid] = append(flagBoxesByZone[zid], fb)
			}
		}
	}

	// Draw component symbols into a buffer while collecting Ref/Value label obstacle boxes per zone.
	var compsBuf strings.Builder
	labelBoxesByZone := make(map[string][]box, len(frames))
	for _, pc := range placed {
		if lb, ok := drawSymbol(&compsBuf, pc); ok {
			labelBoxesByZone[pc.zoneID] = append(labelBoxesByZone[pc.zoneID], lb)
		}
		for _, pp := range pc.pins {
			if pp.net == "" {
				drawNoConnectX(&compsBuf, pp)
			}
		}
	}

	// Collect local intra-zone nets and route them with obstacle-aware orthogonal A*.
	signalColors := []string{"#15803D", "#1D4ED8", "#7C3AED", "#0F766E", "#B45309"}
	localNetsByZone := make(map[string][]localNetSpec, len(frames))
	for ni, net := range nl.Nets {
		if net.Class == "ground" || net.Class == "power" || isNamedNet[net.Name] {
			continue
		}
		if len(net.Connections) < 2 {
			continue
		}
		color := signalColors[ni%len(signalColors)]
		ptsByZone := make(map[string][]pinPos)
		for _, c := range net.Connections {
			if pp, ok := pinLookup[c.Ref+"\x00"+c.PinNumber]; ok {
				zid := zoneOfRef[c.Ref]
				ptsByZone[zid] = append(ptsByZone[zid], pp)
			}
		}
		for zid, pts := range ptsByZone {
			if len(pts) >= 2 {
				localNetsByZone[zid] = append(localNetsByZone[zid], localNetSpec{
					name:  net.Name,
					color: color,
					pts:   pts,
				})
			}
		}
	}

	var wiresBuf, wireLabelsBuf strings.Builder
	for _, zf := range frames {
		routeZoneNets(&wiresBuf, &wireLabelsBuf, zf, compsByZone[zf.id], localNetsByZone[zf.id], flagBoxesByZone[zf.id], labelBoxesByZone[zf.id])
	}

	// Assemble final SVG in strict visual z-order.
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

	// 1. Dashed functional zone frames.
	for _, zf := range frames {
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" rx="8" fill="#F8FAFC" fill-opacity="0.65" stroke="#94A3B8" stroke-width="1.4" stroke-dasharray="6,4"/>`, zf.x, zf.y, zf.w, zf.h)
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="10.5" font-weight="700" letter-spacing="0.6" fill="#475569">%s</text>`, zf.x+12, zf.y+20, html.EscapeString(strings.ToUpper(zf.title)))
		b.WriteByte('\n')
	}

	// 2. Obstacle-aware routed local wires & junction dots.
	b.WriteString(wiresBuf.String())

	// 3. Power flags, GND flags, and named inter-zone net-label flags.
	b.WriteString(flagsBuf.String())

	// 4. Component symbols and explicit 'X' no-connect markers.
	b.WriteString(compsBuf.String())

	// 5. Local wire net-label pills (drawn on top for crisp legibility).
	b.WriteString(wireLabelsBuf.String())

	// 6. Title block (bottom-right, deterministic, no timestamps).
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

// orderZoneComponents orders components inside a zone by local-signal BFS connectivity
// so coupled subcircuits sit adjacent instead of being scattered alphabetically.
func orderZoneComponents(insts []model.CompiledInstance, nets []model.CompiledNet, netByName map[string]model.CompiledNet, isNamedNet map[string]bool, comps map[string]*model.Component) []model.CompiledInstance {
	if len(insts) <= 2 {
		out := append([]model.CompiledInstance(nil), insts...)
		sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
		return out
	}

	byRef := make(map[string]model.CompiledInstance, len(insts))
	adj := make(map[string]map[string]bool, len(insts))
	for _, inst := range insts {
		byRef[inst.Ref] = inst
		adj[inst.Ref] = make(map[string]bool)
	}
	for _, net := range nets {
		if net.Class == "ground" || net.Class == "power" || isNamedNet[net.Name] {
			continue
		}
		var refs []string
		for _, c := range net.Connections {
			if _, ok := byRef[c.Ref]; ok {
				refs = append(refs, c.Ref)
			}
		}
		for i := 0; i < len(refs); i++ {
			for j := i + 1; j < len(refs); j++ {
				if refs[i] != refs[j] {
					adj[refs[i]][refs[j]] = true
					adj[refs[j]][refs[i]] = true
				}
			}
		}
	}

	// Deterministic seed priority: connectors first, then ICs/generic, then highest degree, then Ref.
	seedRank := func(ref string) int {
		inst := byRef[ref]
		def := comps[inst.Component]
		if def != nil && def.Spec.Symbol.Kind == "connector" {
			return 0
		}
		if def != nil && (def.Spec.Symbol.Kind == "ic" || def.Spec.Symbol.Kind == "generic") {
			return 1
		}
		return 2
	}

	allRefs := make([]string, 0, len(insts))
	for ref := range byRef {
		allRefs = append(allRefs, ref)
	}
	sort.Slice(allRefs, func(i, j int) bool {
		ri, rj := seedRank(allRefs[i]), seedRank(allRefs[j])
		if ri != rj {
			return ri < rj
		}
		di, dj := len(adj[allRefs[i]]), len(adj[allRefs[j]])
		if di != dj {
			return di > dj
		}
		return allRefs[i] < allRefs[j]
	})

	visited := make(map[string]bool, len(insts))
	out := make([]model.CompiledInstance, 0, len(insts))
	for _, start := range allRefs {
		if visited[start] {
			continue
		}
		queue := []string{start}
		visited[start] = true
		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			out = append(out, byRef[u])
			nbrs := make([]string, 0, len(adj[u]))
			for v := range adj[u] {
				if !visited[v] {
					nbrs = append(nbrs, v)
				}
			}
			sort.Strings(nbrs)
			for _, v := range nbrs {
				if !visited[v] {
					visited[v] = true
					queue = append(queue, v)
				}
			}
		}
	}
	return out
}

func formatZoneTitle(id string) string {
	s := strings.ReplaceAll(id, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	if s == "" {
		return "Circuit"
	}
	return s
}

func splitICPins(pins []model.CompiledPin, comp *model.Component) (left, right, top, bottom []model.CompiledPin) {
	defSide := make(map[string]string)
	if comp != nil {
		for _, sp := range comp.Spec.Pins {
			defSide[sp.Number] = sp.Side
		}
	}
	for _, p := range pins {
		switch defSide[p.Number] {
		case "left":
			left = append(left, p)
		case "right":
			right = append(right, p)
		case "top":
			top = append(top, p)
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
	return left, right, top, bottom
}

func roundUpEven10(v int) int {
	r := ((v + 19) / 20) * 20
	return r
}

func computeComponentSize(inst model.CompiledInstance, comp *model.Component, vertical bool, symKind string) (int, int) {
	pins := inst.Pins
	switch symKind {
	case "resistor", "capacitor", "capacitor_polarized", "inductor", "diode", "led":
		if vertical && len(pins) == 2 {
			return 34, 68
		}
		if len(pins) == 2 {
			return 74, 34
		}
	case "connector":
		return 64, maxInt(60, len(pins)*28+24)
	}

	left, right, top, bottom := splitICPins(pins, comp)
	maxLeftName := 0
	for _, p := range left {
		if len(p.Name) > maxLeftName {
			maxLeftName = len(p.Name)
		}
	}
	maxRightName := 0
	for _, p := range right {
		if len(p.Name) > maxRightName {
			maxRightName = len(p.Name)
		}
	}
	titleLen := maxInt(len(inst.Ref)+len(inst.Value)+3, 10)
	headerW := titleLen*6 + 24
	sideW := (maxLeftName+maxRightName)*6 + 44
	topBotW := maxInt(len(top), len(bottom))*54 + 32
	w := roundUpEven10(maxInt(124, maxInt(headerW, maxInt(sideW, topBotW))))

	sideRows := maxInt(len(left), len(right))
	if sideRows < 1 {
		sideRows = 1
	}
	// Reserve icHeaderH at top inside the IC body for Ref + Value.
	h := roundUpEven10(maxInt(80, icHeaderH+sideRows*34+28))
	return w, h
}

func flagProtrusionForPin(netName string, netByName map[string]model.CompiledNet, isNamedNet map[string]bool, side string) int {
	if netName == "" {
		return 10
	}
	n := netByName[netName]
	switch {
	case n.Class == "ground":
		if side == "left" || side == "right" {
			return 30
		}
		return 34
	case n.Class == "power":
		if side == "left" || side == "right" {
			return 26 + len(netName)*7
		}
		return 40
	case isNamedNet[netName]:
		if side == "left" || side == "right" {
			return 20 + len(netName)*6 + 18
		}
		return 34
	default:
		// Local net wire stub.
		return 18
	}
}

func computeComponentExtents(inst model.CompiledInstance, comp *model.Component, netByName map[string]model.CompiledNet, isNamedNet map[string]bool, vertical bool, symKind string, faceRight bool) (extL, extR, extT, extB int) {
	w, h := computeComponentSize(inst, comp, vertical, symKind)
	extL, extR, extT, extB = w/2, w/2, h/2, h/2

	// Ref/Value label extents.
	lblW := maxInt(len(inst.Ref), len(inst.Value))*7 + 16
	switch symKind {
	case "resistor", "capacitor", "capacitor_polarized", "inductor", "diode", "led":
		if vertical && len(inst.Pins) == 2 {
			extR = maxInt(extR, 22+lblW)
			topIdx, botIdx := 0, 1
			if netByName[inst.Pins[0].Net].Class == "ground" && netByName[inst.Pins[1].Net].Class != "ground" {
				topIdx, botIdx = 1, 0
			}
			extT = maxInt(extT, h/2+flagProtrusionForPin(inst.Pins[topIdx].Net, netByName, isNamedNet, "top"))
			extB = maxInt(extB, h/2+flagProtrusionForPin(inst.Pins[botIdx].Net, netByName, isNamedNet, "bottom"))
			return
		}
		extT = maxInt(extT, h/2+32)
		if len(inst.Pins) == 2 {
			extL = maxInt(extL, w/2+flagProtrusionForPin(inst.Pins[0].Net, netByName, isNamedNet, "left"))
			extR = maxInt(extR, w/2+flagProtrusionForPin(inst.Pins[1].Net, netByName, isNamedNet, "right"))
		}
		return
	case "connector":
		extT = maxInt(extT, h/2+32)
		side := "left"
		if faceRight {
			side = "right"
		}
		maxFlag := 18
		for _, p := range inst.Pins {
			fp := flagProtrusionForPin(p.Net, netByName, isNamedNet, side)
			if fp > maxFlag {
				maxFlag = fp
			}
		}
		if side == "right" {
			extR = maxInt(extR, w/2+maxFlag)
		} else {
			extL = maxInt(extL, w/2+maxFlag)
		}
		return
	}

	// IC / generic 4-side component (Ref/Value drawn inside top header bar).
	left, right, top, bottom := splitICPins(inst.Pins, comp)
	for _, p := range left {
		extL = maxInt(extL, w/2+18+flagProtrusionForPin(p.Net, netByName, isNamedNet, "left"))
	}
	for _, p := range right {
		extR = maxInt(extR, w/2+18+flagProtrusionForPin(p.Net, netByName, isNamedNet, "right"))
	}
	for _, p := range top {
		extT = maxInt(extT, h/2+18+flagProtrusionForPin(p.Net, netByName, isNamedNet, "top"))
	}
	for _, p := range bottom {
		extB = maxInt(extB, h/2+18+flagProtrusionForPin(p.Net, netByName, isNamedNet, "bottom"))
	}
	return
}

func assignComponentGeometry(pc *placedComp, netByName map[string]model.CompiledNet, faceRight bool) {
	pins := pc.inst.Pins
	pc.w, pc.h = computeComponentSize(pc.inst, pc.comp, pc.vertical, pc.symKind)

	switch pc.symKind {
	case "resistor", "capacitor", "capacitor_polarized", "inductor", "diode", "led":
		if pc.vertical && len(pins) == 2 {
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
		if len(pins) == 2 {
			pc.pins = []pinPos{
				{ref: pc.inst.Ref, pinNum: pins[0].Number, name: pins[0].Name, pType: pins[0].Type, net: pins[0].Net, side: "left", pt: point{pc.cx - pc.w/2, pc.cy}},
				{ref: pc.inst.Ref, pinNum: pins[1].Number, name: pins[1].Name, pType: pins[1].Type, net: pins[1].Net, side: "right", pt: point{pc.cx + pc.w/2, pc.cy}},
			}
			return
		}
	case "connector":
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

	left, right, top, bottom := splitICPins(pins, pc.comp)
	bodyTop := pc.cy - pc.h/2
	sideCenterY := bodyTop + icHeaderH + (pc.h-icHeaderH)/2
	for i, p := range left {
		py := sideCenterY - ((len(left)-1)*34)/2 + i*34
		pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: "left", pt: point{pc.cx - pc.w/2 - 18, py}})
	}
	for i, p := range right {
		py := sideCenterY - ((len(right)-1)*34)/2 + i*34
		pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: "right", pt: point{pc.cx + pc.w/2 + 18, py}})
	}
	for i, p := range top {
		px := pc.cx - ((len(top)-1)*54)/2 + i*54
		pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: "top", pt: point{px, pc.cy - pc.h/2 - 18}})
	}
	for i, p := range bottom {
		px := pc.cx - ((len(bottom)-1)*54)/2 + i*54
		pc.pins = append(pc.pins, pinPos{ref: pc.inst.Ref, pinNum: p.Number, name: p.Name, pType: p.Type, net: p.Net, side: "bottom", pt: point{px, pc.cy + pc.h/2 + 18}})
	}
}

func drawNetLabelFlag(b *strings.Builder, pp pinPos, netName string) box {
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
		b.WriteByte('\n')
		return box{x1: x - 18 - w, y1: y - h/2, x2: x, y2: y + h/2}
	case "top":
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1D4ED8" stroke-width="1.8"/>`, x, y, x, y-12)
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="3" fill="#EFF6FF" stroke="#1D4ED8" stroke-width="1.4"/>`,
			x-w/2, y-12-h, w, h)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="700" fill="#1E40AF">%s</text>`,
			x, y-12-h/2+3, html.EscapeString(netName))
		b.WriteByte('\n')
		return box{x1: x - w/2, y1: y - 12 - h, x2: x + w/2, y2: y}
	case "bottom":
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1D4ED8" stroke-width="1.8"/>`, x, y, x, y+12)
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="3" fill="#EFF6FF" stroke="#1D4ED8" stroke-width="1.4"/>`,
			x-w/2, y+12, w, h)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="700" fill="#1E40AF">%s</text>`,
			x, y+12+h/2+3, html.EscapeString(netName))
		b.WriteByte('\n')
		return box{x1: x - w/2, y1: y, x2: x + w/2, y2: y + 12 + h}
	default: // right
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#1D4ED8" stroke-width="1.8"/>`, x, y, x+12, y)
		fmt.Fprintf(b, `<polygon points="%d,%d %d,%d %d,%d %d,%d %d,%d" fill="#EFF6FF" stroke="#1D4ED8" stroke-width="1.4"/>`,
			x+12, y, x+18, y-h/2, x+18+w, y-h/2, x+18+w, y+h/2, x+18, y+h/2)
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="700" fill="#1E40AF">%s</text>`,
			x+18+w/2, y+3, html.EscapeString(netName))
		b.WriteByte('\n')
		return box{x1: x, y1: y - h/2, x2: x + 18 + w, y2: y + h/2}
	}
}

func drawNoConnectX(b *strings.Builder, pp pinPos) {
	x, y := pp.pt.x, pp.pt.y
	fmt.Fprintf(b, `<g class="no-connect" data-pin="%s.%s">`, html.EscapeString(pp.ref), html.EscapeString(pp.pinNum))
	fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x-4, y-4, x+4, y+4)
	fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x-4, y+4, x+4, y-4)
	b.WriteString(`</g>`)
	b.WriteByte('\n')
}

func drawGroundFlag(b *strings.Builder, pp pinPos) box {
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
	return box{x1: minInt(x, gx-10), y1: minInt(y, gy), x2: maxInt(x, gx+10), y2: maxInt(y, gy+8)}
}

func drawPowerFlag(b *strings.Builder, pp pinPos, netName string) box {
	x, y := pp.pt.x, pp.pt.y
	fx, fy := x, y-22
	anchor := "middle"
	labelX, labelY := fx, fy-7
	lw := len(netName)*6 + 8
	var bb box
	switch pp.side {
	case "left":
		fx, fy = x-18, y
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="2.2"/>`, fx, fy-7, fx, fy+7)
		anchor = "end"
		labelX, labelY = fx-5, fy+3
		bb = box{x1: fx - 5 - lw, y1: fy - 9, x2: x, y2: fy + 9}
	case "right":
		fx, fy = x+18, y
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="2.2"/>`, fx, fy-7, fx, fy+7)
		anchor = "start"
		labelX, labelY = fx+5, fy+3
		bb = box{x1: x, y1: fy - 9, x2: fx + 5 + lw, y2: fy + 9}
	case "bottom":
		fx, fy = x, y+18
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="2.2"/>`, fx-8, fy, fx+8, fy)
		labelY = fy + 13
		bb = box{x1: fx - maxInt(8, lw/2), y1: y, x2: fx + maxInt(8, lw/2), y2: fy + 16}
	default:
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#DC2626" stroke-width="1.8"/>`, x, y, fx, fy)
		fmt.Fprintf(b, `<polyline points="%d,%d %d,%d %d,%d" fill="none" stroke="#DC2626" stroke-width="2"/>`, fx-6, fy+5, fx, fy-2, fx+6, fy+5)
		bb = box{x1: fx - maxInt(6, lw/2), y1: fy - 18, x2: fx + maxInt(6, lw/2), y2: y}
	}
	b.WriteByte('\n')
	fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="%s" font-size="10" font-weight="700" fill="#B91C1C">%s</text>`, labelX, labelY, anchor, html.EscapeString(netName))
	b.WriteByte('\n')
	return bb
}

func drawSymbol(b *strings.Builder, pc *placedComp) (box, bool) {
	cx, cy := pc.cx, pc.cy
	var lblBox box
	hasLbl := false
	lblW := maxInt(len(pc.inst.Ref), len(pc.inst.Value))*7 + 4

	switch pc.symKind {
	case "resistor":
		if pc.vertical {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy-pc.h/2, cx, cy-16)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx, cy+16, cx, cy+pc.h/2)
			fmt.Fprintf(b, `<rect class="comp-body" data-ref="%s" x="%d" y="%d" width="14" height="32" fill="#FFFFFF" stroke="#0F172A" stroke-width="2"/>`, html.EscapeString(pc.inst.Ref), cx-7, cy-16)
			drawSideLabel(b, cx+14, cy, "start", pc.inst.Ref, pc.inst.Value)
			lblBox, hasLbl = box{cx + 12, cy - 14, cx + 14 + lblW, cy + 14}, true
		} else {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-18, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+18, cy, cx+pc.w/2, cy)
			fmt.Fprintf(b, `<rect class="comp-body" data-ref="%s" x="%d" y="%d" width="36" height="14" fill="#FFFFFF" stroke="#0F172A" stroke-width="2"/>`, html.EscapeString(pc.inst.Ref), cx-18, cy-7)
			drawTopLabel(b, cx, cy-14, pc.inst.Ref, pc.inst.Value)
			lblBox, hasLbl = box{cx - lblW/2, cy - 36, cx + lblW/2, cy - 12}, true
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
			lblBox, hasLbl = box{cx + 14, cy - 14, cx + 16 + lblW, cy + 14}, true
		} else {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-5, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+5, cy, cx+pc.w/2, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.4"/>`, cx-5, cy-12, cx-5, cy+12)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.4"/>`, cx+5, cy-12, cx+5, cy+12)
			if pol {
				fmt.Fprintf(b, `<text x="%d" y="%d" font-size="11" font-weight="700" fill="#0F172A">+</text>`, cx-16, cy-10)
			}
			drawTopLabel(b, cx, cy-18, pc.inst.Ref, pc.inst.Value)
			lblBox, hasLbl = box{cx - lblW/2, cy - 40, cx + lblW/2, cy - 16}, true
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
			lblBox, hasLbl = box{cx + 20, cy - 14, cx + 22 + lblW, cy + 14}, true
		} else {
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-9, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+9, cy, cx+pc.w/2, cy)
			fmt.Fprintf(b, `<polygon points="%d,%d %d,%d %d,%d" fill="#DCFCE7" stroke="#0F172A" stroke-width="2"/>`, cx-9, cy-10, cx-9, cy+10, cx+9, cy)
			fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="2.2"/>`, cx+9, cy-10, cx+9, cy+10)
			drawTopLabel(b, cx, cy-16, pc.inst.Ref, pc.inst.Value)
			lblBox, hasLbl = box{cx - lblW/2, cy - 38, cx + lblW/2, cy - 14}, true
		}
	case "inductor":
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx-pc.w/2, cy, cx-24, cy)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, cx+24, cy, cx+pc.w/2, cy)
		fmt.Fprintf(b, `<path d="M %d %d A 6 6 0 0 1 %d %d A 6 6 0 0 1 %d %d A 6 6 0 0 1 %d %d A 6 6 0 0 1 %d %d" fill="none" stroke="#0F172A" stroke-width="2"/>`,
			cx-24, cy, cx-12, cy, cx, cy, cx+12, cy, cx+24, cy)
		drawTopLabel(b, cx, cy-14, pc.inst.Ref, pc.inst.Value)
		lblBox, hasLbl = box{cx - lblW/2, cy - 36, cx + lblW/2, cy - 12}, true
	case "connector":
		bx, by := cx-pc.w/2, cy-pc.h/2
		fmt.Fprintf(b, `<rect class="comp-body" data-ref="%s" x="%d" y="%d" width="%d" height="%d" rx="4" fill="#F1F5F9" stroke="#0F172A" stroke-width="2"/>`, html.EscapeString(pc.inst.Ref), bx, by, pc.w, pc.h)
		drawTopLabel(b, cx, by-8, pc.inst.Ref, pc.inst.Value)
		lblBox, hasLbl = box{cx - lblW/2, by - 30, cx + lblW/2, by - 6}, true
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
		fmt.Fprintf(b, `<rect class="comp-body" data-ref="%s" x="%d" y="%d" width="%d" height="%d" rx="5" fill="#FFFBEB" stroke="#0F172A" stroke-width="2"/>`, html.EscapeString(pc.inst.Ref), bx, by, pc.w, pc.h)
		// Crisp header strip inside top of IC/generic box keeps Ref/Value clear of top power flags and side pin names.
		fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="4" fill="#FEF3C7" stroke="none"/>`, bx+1, by+1, pc.w-2, icHeaderH-1)
		fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#D97706" stroke-width="1" stroke-opacity="0.5"/>`, bx, by+icHeaderH, bx+pc.w, by+icHeaderH)
		headerText := pc.inst.Ref
		if pc.inst.Value != "" {
			headerText = pc.inst.Ref + " · " + pc.inst.Value
		}
		fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="10.5" font-weight="700" fill="#0F172A">%s</text>`, cx, by+17, html.EscapeString(headerText))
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
			case "top":
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, pp.pt.x, by, pp.pt.x, pp.pt.y)
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="start" font-size="9" font-weight="600" fill="#475569">%s</text>`, pp.pt.x+4, by-6, html.EscapeString(pp.name))
			case "bottom":
				fmt.Fprintf(b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="#0F172A" stroke-width="1.8"/>`, pp.pt.x, by+pc.h, pp.pt.x, pp.pt.y)
				fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="600" fill="#0F172A">%s</text>`, pp.pt.x, by+pc.h-6, html.EscapeString(pp.name))
			}
		}
	}
	b.WriteByte('\n')
	return lblBox, hasLbl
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
