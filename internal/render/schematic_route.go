package render

import (
	"container/heap"
	"fmt"
	"html"
	"math"
	"sort"
	"strings"
)

const routeGrid = 10

type box struct {
	x1, y1, x2, y2 int
}

func (b box) pad(p int) box {
	return box{x1: b.x1 - p, y1: b.y1 - p, x2: b.x2 + p, y2: b.y2 + p}
}

func (b box) intersects(o box) bool {
	return b.x1 < o.x2 && b.x2 > o.x1 && b.y1 < o.y2 && b.y2 > o.y1
}

func (b box) containsPt(x, y int) bool {
	return x >= b.x1 && x <= b.x2 && y >= b.y1 && y <= b.y2
}

// segIntersectsBoxInterior returns true if an axis-aligned segment strictly enters box b's interior.
func segIntersectsBoxInterior(x1, y1, x2, y2 int, b box) bool {
	if x1 == x2 {
		if x1 <= b.x1 || x1 >= b.x2 {
			return false
		}
		lo, hi := y1, y2
		if lo > hi {
			lo, hi = hi, lo
		}
		return lo < b.y2 && hi > b.y1
	}
	if y1 == y2 {
		if y1 <= b.y1 || y1 >= b.y2 {
			return false
		}
		lo, hi := x1, x2
		if lo > hi {
			lo, hi = hi, lo
		}
		return lo < b.x2 && hi > b.x1
	}
	// General AABB fallback for non-orthogonal segments.
	sb := box{x1: minInt(x1, x2), y1: minInt(y1, y2), x2: maxInt(x1, x2), y2: maxInt(y1, y2)}
	return sb.intersects(b)
}

type localNetSpec struct {
	name  string
	color string
	pts   []pinPos
}

type wireSeg struct {
	x1, y1, x2, y2 int
}

type routeEdgeKey struct {
	x1, y1, x2, y2 int
}

func makeEdgeKey(x1, y1, x2, y2 int) routeEdgeKey {
	if x1 > x2 || (x1 == x2 && y1 > y2) {
		return routeEdgeKey{x2, y2, x1, y1}
	}
	return routeEdgeKey{x1, y1, x2, y2}
}

type schAStarNode struct {
	x, y int
	dir  int // 0=start, 1=+X, 2=-X, 3=+Y, 4=-Y
	g, f int
}

type schAStarHeap []schAStarNode

func (h schAStarHeap) Len() int { return len(h) }
func (h schAStarHeap) Less(i, j int) bool {
	if h[i].f != h[j].f {
		return h[i].f < h[j].f
	}
	if h[i].g != h[j].g {
		return h[i].g < h[j].g
	}
	if h[i].y != h[j].y {
		return h[i].y < h[j].y
	}
	return h[i].x < h[j].x
}
func (h schAStarHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *schAStarHeap) Push(x any)   { *h = append(*h, x.(schAStarNode)) }
func (h *schAStarHeap) Pop() any {
	old := *h
	n := len(old)
	v := old[n-1]
	*h = old[:n-1]
	return v
}

func componentBodyBox(pc *placedComp) box {
	return box{
		x1: pc.cx - pc.w/2,
		y1: pc.cy - pc.h/2,
		x2: pc.cx + pc.w/2,
		y2: pc.cy + pc.h/2,
	}
}

func stubOutward(pp pinPos, dist int) point {
	switch pp.side {
	case "left":
		return point{pp.pt.x - dist, pp.pt.y}
	case "right":
		return point{pp.pt.x + dist, pp.pt.y}
	case "top":
		return point{pp.pt.x, pp.pt.y - dist}
	case "bottom":
		return point{pp.pt.x, pp.pt.y + dist}
	default:
		return pp.pt
	}
}

func routeZoneNets(
	wWires *strings.Builder,
	wLabels *strings.Builder,
	zf zoneFrame,
	comps []*placedComp,
	localNets []localNetSpec,
	flagBoxes []box,
	compLabelBoxes []box,
) {
	if len(localNets) == 0 {
		return
	}

	// Sort local nets deterministically: fewest pins first (short direct wires claim lanes first), then name.
	nets := append([]localNetSpec(nil), localNets...)
	sort.Slice(nets, func(i, j int) bool {
		if len(nets[i].pts) != len(nets[j].pts) {
			return len(nets[i].pts) < len(nets[j].pts)
		}
		return nets[i].name < nets[j].name
	})

	// Build obstacle list: padded component bodies + flag boxes + component Ref/Value labels.
	hardBodies := make([]box, 0, len(comps))
	obstacles := make([]box, 0, len(comps)+len(flagBoxes)+len(compLabelBoxes))
	for _, pc := range comps {
		bb := componentBodyBox(pc)
		hardBodies = append(hardBodies, bb)
		obstacles = append(obstacles, bb.pad(10))
	}
	for _, fb := range flagBoxes {
		obstacles = append(obstacles, fb.pad(4))
	}
	for _, lb := range compLabelBoxes {
		obstacles = append(obstacles, lb.pad(3))
	}

	// Grid bounds cover zone frame interior with 10px border margin.
	minX := zf.x + routeGrid
	maxX := zf.x + zf.w - routeGrid
	minY := zf.y + 30 // keep below zone title text
	maxY := zf.y + zf.h - routeGrid
	nx := (maxX - minX) / routeGrid
	ny := (maxY - minY) / routeGrid
	if nx < 2 || ny < 2 {
		return
	}
	toGX := func(x int) int {
		gx := int(math.Round(float64(x-minX) / float64(routeGrid)))
		if gx < 0 {
			return 0
		}
		if gx > nx {
			return nx
		}
		return gx
	}
	toGY := func(y int) int {
		gy := int(math.Round(float64(y-minY) / float64(routeGrid)))
		if gy < 0 {
			return 0
		}
		if gy > ny {
			return ny
		}
		return gy
	}
	toX := func(gx int) int { return minX + gx*routeGrid }
	toY := func(gy int) int { return minY + gy*routeGrid }

	// Precompute blocked grid cells (hard = component body+pad, soft = flags/labels).
	blocked := make([]bool, (nx+1)*(ny+1))
	softBlocked := make([]bool, (nx+1)*(ny+1))
	idxOf := func(gx, gy int) int { return gy*(nx+1) + gx }
	for gy := 0; gy <= ny; gy++ {
		py := toY(gy)
		for gx := 0; gx <= nx; gx++ {
			px := toX(gx)
			hard := false
			for _, bb := range hardBodies {
				if bb.pad(8).containsPt(px, py) {
					hard = true
					break
				}
			}
			if hard {
				blocked[idxOf(gx, gy)] = true
				continue
			}
			for _, ob := range obstacles {
				if ob.containsPt(px, py) {
					softBlocked[idxOf(gx, gy)] = true
					break
				}
			}
		}
	}

	// Track occupied grid edges (owner net ID) and horizontal/vertical vertex occupancy.
	edgeOwner := make(map[routeEdgeKey]int)
	vertexH := make(map[point]int) // horizontal wire net ID passing through grid cell
	vertexV := make(map[point]int) // vertical wire net ID passing through grid cell

	// Track placed label boxes for net name pill collision avoidance.
	labelObstacles := make([]box, 0, len(hardBodies)+len(flagBoxes)+len(compLabelBoxes)+len(nets))
	labelObstacles = append(labelObstacles, hardBodies...)
	labelObstacles = append(labelObstacles, flagBoxes...)
	labelObstacles = append(labelObstacles, compLabelBoxes...)

	snapToFree := func(pt point, pin pinPos) (int, int) {
		baseGX, baseGY := toGX(pt.x), toGY(pt.y)
		okSeg := func(gx, gy int) bool {
			px, py := toX(gx), toY(gy)
			for _, bb := range hardBodies {
				if segIntersectsBoxInterior(pin.pt.x, pin.pt.y, px, py, bb.pad(1)) {
					return false
				}
			}
			return true
		}
		if !blocked[idxOf(baseGX, baseGY)] && !softBlocked[idxOf(baseGX, baseGY)] && okSeg(baseGX, baseGY) {
			return baseGX, baseGY
		}
		for r := 1; r <= 12; r++ {
			bestD := 1 << 30
			bestX, bestY := -1, -1
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					if absInt(dx)+absInt(dy) != r {
						continue
					}
					gx, gy := baseGX+dx, baseGY+dy
					if gx < 0 || gx > nx || gy < 0 || gy > ny {
						continue
					}
					if blocked[idxOf(gx, gy)] || softBlocked[idxOf(gx, gy)] {
						continue
					}
					if !okSeg(gx, gy) {
						continue
					}
					d := (toX(gx)-pt.x)*(toX(gx)-pt.x) + (toY(gy)-pt.y)*(toY(gy)-pt.y)
					if d < bestD {
						bestD = d
						bestX, bestY = gx, gy
					}
				}
			}
			if bestX >= 0 {
				return bestX, bestY
			}
		}
		// Fallback: allow soft-blocked cell outside hard bodies.
		for r := 0; r <= 12; r++ {
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					gx, gy := baseGX+dx, baseGY+dy
					if gx < 0 || gx > nx || gy < 0 || gy > ny {
						continue
					}
					if !blocked[idxOf(gx, gy)] && okSeg(gx, gy) {
						return gx, gy
					}
				}
			}
		}
		return baseGX, baseGY
	}

	dirs := [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

	astar := func(sx, sy, tx, ty, netID int, allowSoft bool) ([]point, bool) {
		if sx == tx && sy == ty {
			return []point{{sx, sy}}, true
		}
		nStates := (nx + 1) * (ny + 1) * 5
		const inf = 1 << 29
		gScore := make([]int, nStates)
		parent := make([]int, nStates)
		for i := range gScore {
			gScore[i] = inf
			parent[i] = -1
		}
		stateIdx := func(x, y, d int) int { return (y*(nx+1)+x)*5 + d }

		startIdx := stateIdx(sx, sy, 0)
		gScore[startIdx] = 0
		pq := &schAStarHeap{{x: sx, y: sy, dir: 0, g: 0, f: (absInt(tx-sx) + absInt(ty-sy)) * 10}}
		heap.Init(pq)

		bestEnd := -1
		for pq.Len() > 0 {
			cur := heap.Pop(pq).(schAStarNode)
			ci := stateIdx(cur.x, cur.y, cur.dir)
			if cur.g > gScore[ci] {
				continue
			}
			if cur.x == tx && cur.y == ty {
				bestEnd = ci
				break
			}
			for di, dv := range dirs {
				nd := di + 1
				nxp, nyp := cur.x+dv[0], cur.y+dv[1]
				if nxp < 0 || nxp > nx || nyp < 0 || nyp > ny {
					continue
				}
				cIdx := idxOf(nxp, nyp)
				isEnd := nxp == tx && nyp == ty
				if blocked[cIdx] && !isEnd {
					continue
				}
				stepCost := 10
				if softBlocked[cIdx] && !isEnd {
					if !allowSoft {
						continue
					}
					stepCost += 120
				}
				ek := makeEdgeKey(cur.x, cur.y, nxp, nyp)
				if owner, ok := edgeOwner[ek]; ok {
					if owner != netID {
						continue // never overlap collinearly with a different net
					}
					stepCost = 1 // encourage clean bus/T sharing inside the same net
				} else {
					// Discourage perpendicular crossings slightly so nets stay untangled.
					np := point{nxp, nyp}
					if !isEnd {
						if nd <= 2 {
							if vOwn, ok := vertexV[np]; ok && vOwn != netID {
								stepCost += 60
							}
						} else {
							if hOwn, ok := vertexH[np]; ok && hOwn != netID {
								stepCost += 60
							}
						}
					}
				}
				if cur.dir != 0 && cur.dir != nd {
					stepCost += 35 // bend penalty for cleaner straight runs
				}
				ng := cur.g + stepCost
				ni := stateIdx(nxp, nyp, nd)
				if ng < gScore[ni] {
					gScore[ni] = ng
					parent[ni] = ci
					h := (absInt(tx-nxp) + absInt(ty-nyp)) * 10
					heap.Push(pq, schAStarNode{x: nxp, y: nyp, dir: nd, g: ng, f: ng + h})
				}
			}
		}
		if bestEnd < 0 {
			return nil, false
		}
		var rev []point
		for s := bestEnd; s >= 0; s = parent[s] {
			cell := s / 5
			rev = append(rev, point{cell % (nx + 1), cell / (nx + 1)})
		}
		for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
			rev[i], rev[j] = rev[j], rev[i]
		}
		return rev, true
	}

	for ni, net := range nets {
		netID := ni + 1
		if len(net.pts) < 2 {
			continue
		}

		// Sort pins deterministically.
		pins := append([]pinPos(nil), net.pts...)
		sort.Slice(pins, func(i, j int) bool {
			if pins[i].ref != pins[j].ref {
				return pins[i].ref < pins[j].ref
			}
			return pins[i].pinNum < pins[j].pinNum
		})

		// Compute stub points & grid entry coordinates.
		stubs := make([]point, len(pins))
		gridPts := make([]point, len(pins))
		for i, pp := range pins {
			s := stubOutward(pp, 14)
			gx, gy := snapToFree(s, pp)
			stubs[i] = s
			gridPts[i] = point{gx, gy}
		}

		// Draw crisp pin-to-entry stubs (strictly outside component bodies).
		var netSegs []wireSeg
		for i, pp := range pins {
			gp := point{toX(gridPts[i].x), toY(gridPts[i].y)}
			if pp.pt.x == gp.x || pp.pt.y == gp.y {
				netSegs = append(netSegs, wireSeg{pp.pt.x, pp.pt.y, gp.x, gp.y})
			} else if pp.side == "left" || pp.side == "right" {
				// Exit horizontally first to avoid grazing side of component.
				mid := point{gp.x, pp.pt.y}
				netSegs = append(netSegs, wireSeg{pp.pt.x, pp.pt.y, mid.x, mid.y})
				netSegs = append(netSegs, wireSeg{mid.x, mid.y, gp.x, gp.y})
			} else {
				mid := point{pp.pt.x, gp.y}
				netSegs = append(netSegs, wireSeg{pp.pt.x, pp.pt.y, mid.x, mid.y})
				netSegs = append(netSegs, wireSeg{mid.x, mid.y, gp.x, gp.y})
			}
		}

		// Build Prim's MST over grid entry points.
		inTree := make([]bool, len(pins))
		inTree[0] = true
		gridAdj := make(map[point]map[point]bool)
		addGridEdge := func(a, b point) {
			if gridAdj[a] == nil {
				gridAdj[a] = make(map[point]bool)
			}
			if gridAdj[b] == nil {
				gridAdj[b] = make(map[point]bool)
			}
			gridAdj[a][b] = true
			gridAdj[b][a] = true
		}

		var gridSegs []wireSeg
		for step := 1; step < len(pins); step++ {
			bestU, bestV := -1, -1
			bestDist := 1 << 30
			for u := 0; u < len(pins); u++ {
				if !inTree[u] {
					continue
				}
				for v := 0; v < len(pins); v++ {
					if inTree[v] {
						continue
					}
					d := absInt(gridPts[u].x-gridPts[v].x) + absInt(gridPts[u].y-gridPts[v].y)
					if d < bestDist || (d == bestDist && (u < bestU || (u == bestU && v < bestV))) {
						bestDist = d
						bestU, bestV = u, v
					}
				}
			}
			if bestV < 0 {
				break
			}
			inTree[bestV] = true

			path, ok := astar(gridPts[bestU].x, gridPts[bestU].y, gridPts[bestV].x, gridPts[bestV].y, netID, false)
			if !ok {
				path, ok = astar(gridPts[bestU].x, gridPts[bestU].y, gridPts[bestV].x, gridPts[bestV].y, netID, true)
			}
			if ok {
				for k := 0; k+1 < len(path); k++ {
					a, b := path[k], path[k+1]
					ek := makeEdgeKey(a.x, a.y, b.x, b.y)
					edgeOwner[ek] = netID
					if a.y == b.y {
						vertexH[a] = netID
						vertexH[b] = netID
					} else {
						vertexV[a] = netID
						vertexV[b] = netID
					}
					addGridEdge(a, b)
				}
			} else {
				// Perimeter fallback strictly outside component bodies along zone gutter.
				gx1, gy1 := gridPts[bestU].x, gridPts[bestU].y
				gx2, gy2 := gridPts[bestV].x, gridPts[bestV].y
				gRail := 0
				if gx1 > nx/2 && gx2 > nx/2 {
					gRail = nx
				}
				gridSegs = append(gridSegs,
					wireSeg{toX(gx1), toY(gy1), toX(gRail), toY(gy1)},
					wireSeg{toX(gRail), toY(gy1), toX(gRail), toY(gy2)},
					wireSeg{toX(gRail), toY(gy2), toX(gx2), toY(gy2)},
				)
			}
		}

		// Emit unique merged collinear grid edges.
		seenEdges := make(map[routeEdgeKey]bool)
		var rawGridEdges []wireSeg
		for a, nbrs := range gridAdj {
			for b := range nbrs {
				ek := makeEdgeKey(a.x, a.y, b.x, b.y)
				if seenEdges[ek] {
					continue
				}
				seenEdges[ek] = true
				rawGridEdges = append(rawGridEdges, wireSeg{toX(ek.x1), toY(ek.y1), toX(ek.x2), toY(ek.y2)})
			}
		}
		sort.Slice(rawGridEdges, func(i, j int) bool {
			a, b := rawGridEdges[i], rawGridEdges[j]
			if a.y1 != b.y1 {
				return a.y1 < b.y1
			}
			if a.x1 != b.x1 {
				return a.x1 < b.x1
			}
			if a.y2 != b.y2 {
				return a.y2 < b.y2
			}
			return a.x2 < b.x2
		})

		allSegs := append(netSegs, rawGridEdges...)
		allSegs = append(allSegs, gridSegs...)
		merged := mergeCollinearSegs(allSegs)

		for _, seg := range merged {
			if seg.x1 == seg.x2 && seg.y1 == seg.y2 {
				continue
			}
			fmt.Fprintf(wWires, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2" stroke-linecap="round"/>`,
				seg.x1, seg.y1, seg.x2, seg.y2, net.color)
			wWires.WriteByte('\n')
		}

		// Draw junction dots at true T-junctions (degree >= 3) on this net's routed graph.
		var junctions []point
		for pt, nbrs := range gridAdj {
			if len(nbrs) >= 3 {
				junctions = append(junctions, pt)
			}
		}
		sort.Slice(junctions, func(i, j int) bool {
			if junctions[i].y != junctions[j].y {
				return junctions[i].y < junctions[j].y
			}
			return junctions[i].x < junctions[j].x
		})
		for _, jp := range junctions {
			fmt.Fprintf(wWires, `<circle cx="%d" cy="%d" r="3" fill="%s"/>`, toX(jp.x), toY(jp.y), net.color)
			wWires.WriteByte('\n')
		}

		// Place local net label pill cleanly without overlapping components, flags, or other labels.
		if lb, ok := placeLocalNetLabel(wLabels, net.name, net.color, merged, labelObstacles, zf); ok {
			labelObstacles = append(labelObstacles, lb)
		}
		_ = stubs
	}
}

func mergeCollinearSegs(segs []wireSeg) []wireSeg {
	var horiz, vert, other []wireSeg
	for _, s := range segs {
		if s.x1 == s.x2 && s.y1 == s.y2 {
			continue
		}
		if s.y1 == s.y2 {
			if s.x1 > s.x2 {
				s.x1, s.x2 = s.x2, s.x1
			}
			horiz = append(horiz, s)
		} else if s.x1 == s.x2 {
			if s.y1 > s.y2 {
				s.y1, s.y2 = s.y2, s.y1
			}
			vert = append(vert, s)
		} else {
			other = append(other, s)
		}
	}
	sort.Slice(horiz, func(i, j int) bool {
		if horiz[i].y1 != horiz[j].y1 {
			return horiz[i].y1 < horiz[j].y1
		}
		return horiz[i].x1 < horiz[j].x1
	})
	var out []wireSeg
	for _, s := range horiz {
		if n := len(out); n > 0 && out[n-1].y1 == s.y1 && s.x1 <= out[n-1].x2 {
			if s.x2 > out[n-1].x2 {
				out[n-1].x2 = s.x2
			}
			continue
		}
		out = append(out, s)
	}

	sort.Slice(vert, func(i, j int) bool {
		if vert[i].x1 != vert[j].x1 {
			return vert[i].x1 < vert[j].x1
		}
		return vert[i].y1 < vert[j].y1
	})
	var vOut []wireSeg
	for _, s := range vert {
		if n := len(vOut); n > 0 && vOut[n-1].x1 == s.x1 && s.y1 <= vOut[n-1].y2 {
			if s.y2 > vOut[n-1].y2 {
				vOut[n-1].y2 = s.y2
			}
			continue
		}
		vOut = append(vOut, s)
	}
	out = append(out, vOut...)
	out = append(out, other...)
	return out
}

func pickBestLabelBox(netName string, segs []wireSeg, obstacles []box, zf zoneFrame) (box, bool) {
	if len(segs) == 0 {
		return box{}, false
	}
	lw := len(netName)*6 + 10
	lh := 14

	type cand struct {
		cx, cy int
		score  int
		bb     box
	}
	var cands []cand
	for _, s := range segs {
		length := absInt(s.x2-s.x1) + absInt(s.y2-s.y1)
		if length < 16 {
			continue
		}
		isHoriz := s.y1 == s.y2
		// Try midpoint and quarter points along long segments.
		fracs := []float64{0.5}
		if length >= 120 {
			fracs = []float64{0.5, 0.3, 0.7}
		}
		for _, f := range fracs {
			mx := s.x1 + int(math.Round(float64(s.x2-s.x1)*f))
			my := s.y1 + int(math.Round(float64(s.y2-s.y1)*f))
			offsets := []point{{0, -9}, {0, 9}}
			if !isHoriz {
				offsets = []point{{lw/2 + 4, 0}, {-(lw/2 + 4), 0}, {0, 0}}
			}
			for _, off := range offsets {
				cx, cy := mx+off.x, my+off.y
				bb := box{x1: cx - lw/2, y1: cy - lh/2, x2: cx + lw/2, y2: cy + lh/2}
				if bb.x1 < zf.x+6 || bb.x2 > zf.x+zf.w-6 || bb.y1 < zf.y+26 || bb.y2 > zf.y+zf.h-6 {
					continue
				}
				overlaps := 0
				for _, ob := range obstacles {
					if bb.intersects(ob) {
						overlaps++
					}
				}
				pref := 0
				if isHoriz {
					pref = 40
				}
				score := overlaps*10000 - length - pref
				cands = append(cands, cand{cx: cx, cy: cy, score: score, bb: bb})
			}
		}
	}
	if len(cands) == 0 {
		s := segs[0]
		cx := (s.x1 + s.x2) / 2
		cy := (s.y1 + s.y2) / 2
		return box{x1: cx - lw/2, y1: cy - lh/2, x2: cx + lw/2, y2: cy + lh/2}, true
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score < cands[j].score
		}
		if cands[i].cy != cands[j].cy {
			return cands[i].cy < cands[j].cy
		}
		return cands[i].cx < cands[j].cx
	})
	return cands[0].bb, true
}

func placeLocalNetLabel(b *strings.Builder, netName, color string, segs []wireSeg, obstacles []box, zf zoneFrame) (box, bool) {
	bb, ok := pickBestLabelBox(netName, segs, obstacles, zf)
	if !ok {
		return box{}, false
	}
	cx := (bb.x1 + bb.x2) / 2
	cy := (bb.y1 + bb.y2) / 2
	fmt.Fprintf(b, `<rect x="%d" y="%d" width="%d" height="%d" rx="3" fill="#FFFFFF" fill-opacity="0.94" stroke="%s" stroke-opacity="0.35" stroke-width="0.8"/>`,
		bb.x1, bb.y1, bb.x2-bb.x1, bb.y2-bb.y1, color)
	fmt.Fprintf(b, `<text x="%d" y="%d" text-anchor="middle" font-size="9.5" font-weight="600" fill="%s">%s</text>`,
		cx, cy+3, color, html.EscapeString(netName))
	b.WriteByte('\n')
	return bb, true
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
