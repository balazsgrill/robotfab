package pcb

import (
	"container/heap"
	"fmt"
	"math"
	"sort"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

const gridPitch = 0.25

var layerNames = [2]string{"F.Cu", "B.Cu"}

type astarNode struct {
	idx   int
	layer int
	x, y  int
	dir   int // 0: start, 1..8: compass, 9: via
	g, f  float64
}

type astarHeap []astarNode

func (h astarHeap) Len() int { return len(h) }
func (h astarHeap) Less(i, j int) bool {
	if h[i].f != h[j].f {
		return h[i].f < h[j].f
	}
	if h[i].g != h[j].g {
		return h[i].g < h[j].g
	}
	if h[i].layer != h[j].layer {
		return h[i].layer < h[j].layer
	}
	if h[i].y != h[j].y {
		return h[i].y < h[j].y
	}
	return h[i].x < h[j].x
}
func (h astarHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *astarHeap) Push(x any)   { *h = append(*h, x.(astarNode)) }
func (h *astarHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

type netPad struct {
	ref string
	pad model.BoardPad
}

// Route deterministically routes all multi-pad nets on a 2-layer board using
// Prim's MST decomposition and an obstacle-aware, via-minimizing 8-way
// octilinear (45-degree slope) A* grid router, then generates cleared copper
// pours and high-voltage silkscreen isolation boxes.
func Route(rb *model.RoutedBoard, source string) []diag.Diagnostic {
	var diags []diag.Diagnostic
	rules := buildNetRules(rb)

	bw, bh := rb.Outline.Width, rb.Outline.Height
	nx := int(math.Floor(bw/gridPitch)) + 1
	ny := int(math.Floor(bh/gridPitch)) + 1
	edgeClr := 0.5
	if rb.DesignRules.EdgeClearanceMM != nil {
		edgeClr = *rb.DesignRules.EdgeClearanceMM
	}

	padsByNet := make(map[string][]netPad)
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if p.Net == "" {
				continue
			}
			padsByNet[p.Net] = append(padsByNet[p.Net], netPad{ref: fp.Ref, pad: p})
		}
	}

	netNames := make([]string, 0, len(padsByNet))
	for name, list := range padsByNet {
		if len(list) >= 2 {
			netNames = append(netNames, name)
		}
	}
	sort.Slice(netNames, func(i, j int) bool {
		li, lj := len(padsByNet[netNames[i]]), len(padsByNet[netNames[j]])
		if li != lj {
			return li < lj
		}
		return netNames[i] < netNames[j]
	})

	rb.Tracks = nil
	rb.Vias = nil
	var unrouted []string

	const routeSafety = 0.02

	for _, net := range netNames {
		pads := padsByNet[net]
		sort.Slice(pads, func(i, j int) bool {
			if pads[i].ref != pads[j].ref {
				return pads[i].ref < pads[j].ref
			}
			return pads[i].pad.Number < pads[j].pad.Number
		})

		nr := ruleForNet(rules, rb.DesignRules, net)
		halfW := nr.traceMM / 2
		viaR := nr.viaDiamMM / 2

		blocked := buildBlockedGrid(rb, rules, net, nx, ny, edgeClr, halfW, routeSafety)
		viaBlocked := buildViaBlockedGrid(rb, rules, net, nx, ny, edgeClr, viaR, routeSafety)

		edges := primMST(pads)
		netFailed := false

		for _, e := range edges {
			a, b := pads[e[0]].pad, pads[e[1]].pad
			segs, vias, ok := routePair(a, b, net, nr, nx, ny, blocked, viaBlocked)
			if !ok {
				netFailed = true
				continue
			}
			rb.Tracks = append(rb.Tracks, segs...)
			rb.Vias = append(rb.Vias, vias...)
		}

		if netFailed {
			unrouted = append(unrouted, net)
			diags = append(diags, diag.Diagnostic{
				Code:     "PCB001",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("could not completely route net %q on %d-layer grid", net, rb.Layers),
				Location: diag.Location{File: source, Net: net},
			})
		}
	}

	sort.Slice(rb.Tracks, func(i, j int) bool {
		a, b := rb.Tracks[i], rb.Tracks[j]
		if a.Net != b.Net {
			return a.Net < b.Net
		}
		if a.Layer != b.Layer {
			return a.Layer < b.Layer
		}
		if a.X1MM != b.X1MM {
			return a.X1MM < b.X1MM
		}
		if a.Y1MM != b.Y1MM {
			return a.Y1MM < b.Y1MM
		}
		if a.X2MM != b.X2MM {
			return a.X2MM < b.X2MM
		}
		return a.Y2MM < b.Y2MM
	})
	sort.Slice(rb.Vias, func(i, j int) bool {
		a, b := rb.Vias[i], rb.Vias[j]
		if a.Net != b.Net {
			return a.Net < b.Net
		}
		if a.XMM != b.XMM {
			return a.XMM < b.XMM
		}
		return a.YMM < b.YMM
	})

	// Generate cleared copper pours (GND + declared zones) and HV isolation boxes.
	GenerateCopperPours(rb)
	ComputeHVIsolationBoxes(rb)

	sort.Strings(unrouted)
	UpdateBoardStats(rb, unrouted)
	diag.SortDiagnostics(diags)
	return diags
}

// UpdateBoardStats recomputes track/via counts, total trace length, and utilization.
func UpdateBoardStats(rb *model.RoutedBoard, unrouted []string) {
	totalLen := 0.0
	for _, t := range rb.Tracks {
		totalLen += distPt(t.X1MM, t.Y1MM, t.X2MM, t.Y2MM)
	}
	padCount := 0
	ctArea := 0.0
	for _, fp := range rb.Footprints {
		padCount += len(fp.Pads)
		ctArea += fp.CourtyardMM.Width * fp.CourtyardMM.Height
	}
	boardArea := rb.Outline.Width * rb.Outline.Height
	util := 0.0
	if boardArea > 0 {
		util = (ctArea / boardArea) * 100.0
	}
	rb.Stats = model.BoardStats{
		FootprintCount:     len(rb.Footprints),
		PadCount:           padCount,
		TrackCount:         len(rb.Tracks),
		ViaCount:           len(rb.Vias),
		TotalTraceLengthMM: round4(totalLen),
		UnroutedNets:       unrouted,
		BoardAreaMM2:       round4(boardArea),
		CourtyardAreaMM2:   round4(ctArea),
		UtilizationPct:     round4(util),
	}
}

func primMST(pads []netPad) [][2]int {
	n := len(pads)
	if n < 2 {
		return nil
	}
	inTree := make([]bool, n)
	inTree[0] = true
	edges := make([][2]int, 0, n-1)
	for step := 1; step < n; step++ {
		bestU, bestV := -1, -1
		bestD := math.Inf(1)
		for u := 0; u < n; u++ {
			if !inTree[u] {
				continue
			}
			for v := 0; v < n; v++ {
				if inTree[v] {
					continue
				}
				d := distPt(pads[u].pad.XMM, pads[u].pad.YMM, pads[v].pad.XMM, pads[v].pad.YMM)
				if d < bestD-eps {
					bestD = d
					bestU, bestV = u, v
				}
			}
		}
		if bestV < 0 {
			break
		}
		inTree[bestV] = true
		edges = append(edges, [2]int{bestU, bestV})
	}
	return edges
}

func buildBlockedGrid(rb *model.RoutedBoard, rules map[string]netRule, net string, nx, ny int, edgeClr, halfW, safety float64) [2][]bool {
	var blocked [2][]bool
	blocked[0] = make([]bool, nx*ny)
	blocked[1] = make([]bool, nx*ny)
	bw, bh := rb.Outline.Width, rb.Outline.Height
	border := edgeClr + halfW + safety

	markRect := func(layer int, x1, y1, x2, y2 float64) {
		ix1 := clampInt(int(math.Floor(x1/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil(x2/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor(y1/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil(y2/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			if py < y1-eps || py > y2+eps {
				continue
			}
			row := y * nx
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if px < x1-eps || px > x2+eps {
					continue
				}
				blocked[layer][row+x] = true
			}
		}
	}

	// Board edges.
	for y := 0; y < ny; y++ {
		py := float64(y) * gridPitch
		for x := 0; x < nx; x++ {
			px := float64(x) * gridPitch
			if px < border-eps || py < border-eps || px > bw-border+eps || py > bh-border+eps {
				idx := y*nx + x
				blocked[0][idx] = true
				blocked[1][idx] = true
			}
		}
	}

	// Mounting holes (both layers).
	for _, mh := range rb.MountingHoles {
		m := mh.ClearanceMM/2 + halfW + safety
		ix1 := clampInt(int(math.Floor((mh.XMM-m)/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil((mh.XMM+m)/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor((mh.YMM-m)/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil((mh.YMM+m)/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			row := y * nx
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if distPt(px, py, mh.XMM, mh.YMM) < m+eps {
					blocked[0][row+x] = true
					blocked[1][row+x] = true
				}
			}
		}
	}

	// Keepouts.
	for _, ko := range rb.Keepouts {
		pad := halfW + safety
		for li, lname := range layerNames {
			if len(ko.Layers) > 0 && !containsStr(ko.Layers, lname) {
				continue
			}
			markRect(li, ko.XMM-pad, ko.YMM-pad, ko.XMM+ko.WidthMM+pad, ko.YMM+ko.HeightMM+pad)
		}
	}

	// Pads of OTHER nets (with HV clearance when applicable).
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if p.Net == net {
				continue
			}
			clr := requiredNetClearance(rb, rules, net, p.Net)
			m := halfW + clr + safety
			for li, lname := range layerNames {
				if !layerMatches(p.Layer, lname) {
					continue
				}
				markRect(li, p.XMM-p.WidthMM/2-m, p.YMM-p.HeightMM/2-m, p.XMM+p.WidthMM/2+m, p.YMM+p.HeightMM/2+m)
			}
		}
	}

	// Tracks of OTHER nets.
	for _, t := range rb.Tracks {
		if t.Net == net {
			continue
		}
		li := 0
		if t.Layer == "B.Cu" {
			li = 1
		}
		clr := requiredNetClearance(rb, rules, net, t.Net)
		m := halfW + t.WidthMM/2 + clr + safety
		x1 := math.Min(t.X1MM, t.X2MM) - m
		x2 := math.Max(t.X1MM, t.X2MM) + m
		y1 := math.Min(t.Y1MM, t.Y2MM) - m
		y2 := math.Max(t.Y1MM, t.Y2MM) + m
		ix1 := clampInt(int(math.Floor(x1/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil(x2/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor(y1/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil(y2/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			row := y * nx
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if distPtToSeg(px, py, t.X1MM, t.Y1MM, t.X2MM, t.Y2MM) < m+eps {
					blocked[li][row+x] = true
				}
			}
		}
	}

	// Vias of OTHER nets (block both layers).
	for _, v := range rb.Vias {
		if v.Net == net {
			continue
		}
		clr := requiredNetClearance(rb, rules, net, v.Net)
		m := halfW + v.DiameterMM/2 + clr + safety
		ix1 := clampInt(int(math.Floor((v.XMM-m)/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil((v.XMM+m)/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor((v.YMM-m)/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil((v.YMM+m)/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			row := y * nx
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if distPt(px, py, v.XMM, v.YMM) < m+eps {
					blocked[0][row+x] = true
					blocked[1][row+x] = true
				}
			}
		}
	}

	return blocked
}

func buildViaBlockedGrid(rb *model.RoutedBoard, rules map[string]netRule, net string, nx, ny int, edgeClr, viaR, safety float64) []bool {
	vb := make([]bool, nx*ny)
	bw, bh := rb.Outline.Width, rb.Outline.Height
	border := edgeClr + viaR + safety

	for y := 0; y < ny; y++ {
		py := float64(y) * gridPitch
		for x := 0; x < nx; x++ {
			px := float64(x) * gridPitch
			if px < border-eps || py < border-eps || px > bw-border+eps || py > bh-border+eps {
				vb[y*nx+x] = true
			}
		}
	}
	for _, mh := range rb.MountingHoles {
		m := mh.ClearanceMM/2 + viaR + safety
		ix1 := clampInt(int(math.Floor((mh.XMM-m)/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil((mh.XMM+m)/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor((mh.YMM-m)/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil((mh.YMM+m)/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if distPt(px, py, mh.XMM, mh.YMM) < m+eps {
					vb[y*nx+x] = true
				}
			}
		}
	}
	for _, ko := range rb.Keepouts {
		pad := viaR + safety
		ix1 := clampInt(int(math.Floor((ko.XMM-pad)/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil((ko.XMM+ko.WidthMM+pad)/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor((ko.YMM-pad)/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil((ko.YMM+ko.HeightMM+pad)/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			if py < ko.YMM-pad-eps || py > ko.YMM+ko.HeightMM+pad+eps {
				continue
			}
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if px >= ko.XMM-pad-eps && px <= ko.XMM+ko.WidthMM+pad+eps {
					vb[y*nx+x] = true
				}
			}
		}
	}
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if p.Net == net {
				continue
			}
			clr := requiredNetClearance(rb, rules, net, p.Net)
			m := viaR + clr + safety
			ix1 := clampInt(int(math.Floor((p.XMM-p.WidthMM/2-m)/gridPitch)), 0, nx-1)
			ix2 := clampInt(int(math.Ceil((p.XMM+p.WidthMM/2+m)/gridPitch)), 0, nx-1)
			iy1 := clampInt(int(math.Floor((p.YMM-p.HeightMM/2-m)/gridPitch)), 0, ny-1)
			iy2 := clampInt(int(math.Ceil((p.YMM+p.HeightMM/2+m)/gridPitch)), 0, ny-1)
			for y := iy1; y <= iy2; y++ {
				py := float64(y) * gridPitch
				for x := ix1; x <= ix2; x++ {
					px := float64(x) * gridPitch
					if distPtToRect(px, py, p.XMM, p.YMM, p.WidthMM, p.HeightMM) < m+eps {
						vb[y*nx+x] = true
					}
				}
			}
		}
	}
	for _, t := range rb.Tracks {
		if t.Net == net {
			continue
		}
		clr := requiredNetClearance(rb, rules, net, t.Net)
		m := viaR + t.WidthMM/2 + clr + safety
		ix1 := clampInt(int(math.Floor((math.Min(t.X1MM, t.X2MM)-m)/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil((math.Max(t.X1MM, t.X2MM)+m)/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor((math.Min(t.Y1MM, t.Y2MM)-m)/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil((math.Max(t.Y1MM, t.Y2MM)+m)/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if distPtToSeg(px, py, t.X1MM, t.Y1MM, t.X2MM, t.Y2MM) < m+eps {
					vb[y*nx+x] = true
				}
			}
		}
	}
	for _, v := range rb.Vias {
		if v.Net == net {
			continue
		}
		clr := requiredNetClearance(rb, rules, net, v.Net)
		m := viaR + v.DiameterMM/2 + clr + safety
		ix1 := clampInt(int(math.Floor((v.XMM-m)/gridPitch)), 0, nx-1)
		ix2 := clampInt(int(math.Ceil((v.XMM+m)/gridPitch)), 0, nx-1)
		iy1 := clampInt(int(math.Floor((v.YMM-m)/gridPitch)), 0, ny-1)
		iy2 := clampInt(int(math.Ceil((v.YMM+m)/gridPitch)), 0, ny-1)
		for y := iy1; y <= iy2; y++ {
			py := float64(y) * gridPitch
			for x := ix1; x <= ix2; x++ {
				px := float64(x) * gridPitch
				if distPt(px, py, v.XMM, v.YMM) < m+eps {
					vb[y*nx+x] = true
				}
			}
		}
	}
	// Avoid placing vias directly inside same-net SMD pads.
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if p.Net != net {
				continue
			}
			m := viaR
			ix1 := clampInt(int(math.Floor((p.XMM-p.WidthMM/2-m)/gridPitch)), 0, nx-1)
			ix2 := clampInt(int(math.Ceil((p.XMM+p.WidthMM/2+m)/gridPitch)), 0, nx-1)
			iy1 := clampInt(int(math.Floor((p.YMM-p.HeightMM/2-m)/gridPitch)), 0, ny-1)
			iy2 := clampInt(int(math.Ceil((p.YMM+p.HeightMM/2+m)/gridPitch)), 0, ny-1)
			for y := iy1; y <= iy2; y++ {
				py := float64(y) * gridPitch
				for x := ix1; x <= ix2; x++ {
					px := float64(x) * gridPitch
					if distPtToRect(px, py, p.XMM, p.YMM, p.WidthMM, p.HeightMM) < 0.05 {
						vb[y*nx+x] = true
					}
				}
			}
		}
	}
	return vb
}

func routePair(a, b model.BoardPad, net string, nr netRule, nx, ny int, blocked [2][]bool, viaBlocked []bool) ([]model.TrackSegment, []model.Via, bool) {
	sx, sy, sLayers, okA := padEntryCell(a, nx, ny, blocked)
	gx, gy, gLayers, okB := padEntryCell(b, nx, ny, blocked)
	if !okA || !okB {
		return nil, nil, false
	}

	total := 2 * nx * ny
	gScore := make([]float64, total)
	parent := make([]int, total)
	closed := make([]bool, total)
	for i := range gScore {
		gScore[i] = math.Inf(1)
		parent[i] = -1
	}

	encode := func(layer, x, y int) int {
		return (layer*ny+y)*nx + x
	}
	decode := func(idx int) (layer, x, y int) {
		layer = idx / (nx * ny)
		rem := idx % (nx * ny)
		y = rem / nx
		x = rem % nx
		return
	}

	goalSet := make(map[int]bool, len(gLayers))
	for _, gl := range gLayers {
		goalSet[encode(gl, gx, gy)] = true
	}

	pq := &astarHeap{}
	heap.Init(pq)
	for _, sl := range sLayers {
		id := encode(sl, sx, sy)
		gScore[id] = 0
		h := math.Hypot(float64(gx-sx), float64(gy-sy))
		heap.Push(pq, astarNode{idx: id, layer: sl, x: sx, y: sy, dir: 0, g: 0, f: h})
	}

	// 8-way octilinear moves (orthogonal + 45-degree diagonal slopes).
	dirs := [8][3]int{
		{1, 0, 1},   // E
		{-1, 0, 2},  // W
		{0, 1, 3},   // N
		{0, -1, 4},  // S
		{1, 1, 5},   // NE
		{-1, 1, 6},  // NW
		{1, -1, 7},  // SE
		{-1, -1, 8}, // SW
	}
	sqrt2 := math.Sqrt2

	foundIdx := -1
	for pq.Len() > 0 {
		cur := heap.Pop(pq).(astarNode)
		if closed[cur.idx] {
			continue
		}
		if goalSet[cur.idx] {
			foundIdx = cur.idx
			break
		}
		closed[cur.idx] = true

		for _, d := range dirs {
			dx, dy, dirCode := d[0], d[1], d[2]
			nxPos, nyPos := cur.x+dx, cur.y+dy
			if nxPos < 0 || nxPos >= nx || nyPos < 0 || nyPos >= ny {
				continue
			}
			cell := nyPos*nx + nxPos
			nid := encode(cur.layer, nxPos, nyPos)
			if closed[nid] {
				continue
			}
			if blocked[cur.layer][cell] && !goalSet[nid] {
				continue
			}
			// Guard against diagonal corner clipping across blocked orthogonal cells.
			if dx != 0 && dy != 0 {
				adj1 := cur.y*nx + nxPos
				adj2 := nyPos*nx + cur.x
				if blocked[cur.layer][adj1] || blocked[cur.layer][adj2] {
					continue
				}
			}

			stepCost := 1.0
			if dx != 0 && dy != 0 {
				stepCost = sqrt2
			}
			// Gentle preference for keeping traces on F.Cu (leaving B.Cu clean for GND return plane).
			if cur.layer == 1 {
				stepCost *= 1.08
			}
			if cur.dir != 0 && cur.dir != dirCode {
				stepCost += 0.35
			}
			ng := cur.g + stepCost
			if ng < gScore[nid] {
				gScore[nid] = ng
				parent[nid] = cur.idx
				h := math.Hypot(float64(gx-nxPos), float64(gy-nyPos))
				heap.Push(pq, astarNode{idx: nid, layer: cur.layer, x: nxPos, y: nyPos, dir: dirCode, g: ng, f: ng + h})
			}
		}

		// High via cost strongly minimizes layer transitions (EMI & DFM friendly).
		otherLayer := 1 - cur.layer
		cell := cur.y*nx + cur.x
		if !viaBlocked[cell] && !blocked[otherLayer][cell] {
			nid := encode(otherLayer, cur.x, cur.y)
			if !closed[nid] {
				ng := cur.g + 25.0
				if ng < gScore[nid] {
					gScore[nid] = ng
					parent[nid] = cur.idx
					h := math.Hypot(float64(gx-cur.x), float64(gy-cur.y))
					heap.Push(pq, astarNode{idx: nid, layer: otherLayer, x: cur.x, y: cur.y, dir: 9, g: ng, f: ng + h})
				}
			}
		}
	}

	if foundIdx < 0 {
		return nil, nil, false
	}

	type step struct {
		layer, x, y int
	}
	var path []step
	for cur := foundIdx; cur != -1; cur = parent[cur] {
		l, x, y := decode(cur)
		path = append(path, step{l, x, y})
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}

	var segs []model.TrackSegment
	var vias []model.Via

	// Start pad center -> first grid cell stub.
	startLayer := layerNames[path[0].layer]
	px0, py0 := round4(float64(path[0].x)*gridPitch), round4(float64(path[0].y)*gridPitch)
	if distPt(a.XMM, a.YMM, px0, py0) > eps {
		segs = append(segs, model.TrackSegment{
			Net: net, Layer: startLayer, WidthMM: nr.traceMM,
			X1MM: a.XMM, Y1MM: a.YMM, X2MM: px0, Y2MM: py0,
		})
	}

	runStart := path[0]
	prev := path[0]
	for i := 1; i < len(path); i++ {
		cur := path[i]
		if cur.layer != prev.layer {
			if prev.x != runStart.x || prev.y != runStart.y {
				segs = append(segs, model.TrackSegment{
					Net: net, Layer: layerNames[runStart.layer], WidthMM: nr.traceMM,
					X1MM: round4(float64(runStart.x) * gridPitch),
					Y1MM: round4(float64(runStart.y) * gridPitch),
					X2MM: round4(float64(prev.x) * gridPitch),
					Y2MM: round4(float64(prev.y) * gridPitch),
				})
			}
			vias = append(vias, model.Via{
				Net:        net,
				XMM:        round4(float64(cur.x) * gridPitch),
				YMM:        round4(float64(cur.y) * gridPitch),
				DrillMM:    nr.viaDrillMM,
				DiameterMM: nr.viaDiamMM,
				FromLayer:  "F.Cu",
				ToLayer:    "B.Cu",
			})
			runStart = cur
			prev = cur
			continue
		}

		dx1, dy1 := prev.x-runStart.x, prev.y-runStart.y
		dx2, dy2 := cur.x-prev.x, cur.y-prev.y
		if (dx1 != 0 || dy1 != 0) && (dx1*dy2-dy1*dx2 != 0) {
			segs = append(segs, model.TrackSegment{
				Net: net, Layer: layerNames[runStart.layer], WidthMM: nr.traceMM,
				X1MM: round4(float64(runStart.x) * gridPitch),
				Y1MM: round4(float64(runStart.y) * gridPitch),
				X2MM: round4(float64(prev.x) * gridPitch),
				Y2MM: round4(float64(prev.y) * gridPitch),
			})
			runStart = prev
		}
		prev = cur
	}
	if prev.x != runStart.x || prev.y != runStart.y {
		segs = append(segs, model.TrackSegment{
			Net: net, Layer: layerNames[runStart.layer], WidthMM: nr.traceMM,
			X1MM: round4(float64(runStart.x) * gridPitch),
			Y1MM: round4(float64(runStart.y) * gridPitch),
			X2MM: round4(float64(prev.x) * gridPitch),
			Y2MM: round4(float64(prev.y) * gridPitch),
		})
	}

	endLayer := layerNames[path[len(path)-1].layer]
	pxN, pyN := round4(float64(prev.x)*gridPitch), round4(float64(prev.y)*gridPitch)
	if distPt(pxN, pyN, b.XMM, b.YMM) > eps {
		segs = append(segs, model.TrackSegment{
			Net: net, Layer: endLayer, WidthMM: nr.traceMM,
			X1MM: pxN, Y1MM: pyN, X2MM: b.XMM, Y2MM: b.YMM,
		})
	}

	return segs, vias, true
}

func padEntryCell(p model.BoardPad, nx, ny int, blocked [2][]bool) (int, int, []int, bool) {
	var layers []int
	if p.ThroughHole || p.Layer == "*.Cu" {
		layers = []int{0, 1}
	} else if p.Layer == "B.Cu" {
		layers = []int{1}
	} else {
		layers = []int{0}
	}

	cx := clampInt(int(math.Round(p.XMM/gridPitch)), 0, nx-1)
	cy := clampInt(int(math.Round(p.YMM/gridPitch)), 0, ny-1)

	for r := 0; r <= 3; r++ {
		var valid []int
		bestDist := math.Inf(1)
		bx, by := cx, cy
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if r > 0 && absInt(dx) != r && absInt(dy) != r {
					continue
				}
				x, y := cx+dx, cy+dy
				if x < 0 || x >= nx || y < 0 || y >= ny {
					continue
				}
				var open []int
				for _, l := range layers {
					if !blocked[l][y*nx+x] {
						open = append(open, l)
					}
				}
				if len(open) == 0 {
					continue
				}
				d := distPt(float64(x)*gridPitch, float64(y)*gridPitch, p.XMM, p.YMM)
				if d < bestDist {
					bestDist = d
					bx, by = x, y
					valid = open
				}
			}
		}
		if len(valid) > 0 {
			return bx, by, valid, true
		}
	}
	return 0, 0, nil, false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
