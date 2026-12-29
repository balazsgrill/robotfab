package pcb

import (
	"math"
	"sort"

	"github.com/robotfab/robotfab/internal/model"
)

// GenerateCopperPours rasterizes every zone in rb.Zones onto a deterministic
// 0.25mm grid, clearing board edges, keepouts, mounting holes, and all
// non-zone-net copper (using elevated HV creepage when |voltage| >= 100V),
// then merges contiguous horizontal spans into compact CopperPourRects.
func GenerateCopperPours(rb *model.RoutedBoard) {
	rb.CopperPours = nil
	if len(rb.Zones) == 0 {
		return
	}
	rules := buildNetRules(rb)
	edgeClr := 0.5
	if rb.DesignRules.EdgeClearanceMM != nil {
		edgeClr = *rb.DesignRules.EdgeClearanceMM
	}
	bw, bh := rb.Outline.Width, rb.Outline.Height
	const step = 0.25

	zones := append([]model.ZoneSpec(nil), rb.Zones...)
	sort.Slice(zones, func(i, j int) bool {
		if zones[i].Layer != zones[j].Layer {
			return zones[i].Layer < zones[j].Layer
		}
		return zones[i].Name < zones[j].Name
	})

	for _, z := range zones {
		if z.Layer != "F.Cu" && z.Layer != "B.Cu" {
			continue
		}
		bx1, by1, bx2, by2 := edgeClr, edgeClr, bw-edgeClr, bh-edgeClr
		if z.BoundsMM != nil {
			bx1 = math.Max(bx1, z.BoundsMM.X)
			by1 = math.Max(by1, z.BoundsMM.Y)
			bx2 = math.Min(bx2, z.BoundsMM.X+z.BoundsMM.Width)
			by2 = math.Min(by2, z.BoundsMM.Y+z.BoundsMM.Height)
		}
		if bx2-bx1 < step || by2-by1 < step {
			continue
		}

		baseClr := 0.3
		if z.ClearanceMM != nil && *z.ClearanceMM > 0 {
			baseClr = *z.ClearanceMM
		}
		cols := int(math.Floor((bx2 - bx1) / step))
		rows := int(math.Floor((by2 - by1) / step))
		if cols <= 0 || rows <= 0 {
			continue
		}

		blocked := make([]bool, rows*cols)

		isBlocked := func(cx, cy float64) bool {
			// Keepouts on this layer.
			for _, ko := range rb.Keepouts {
				if len(ko.Layers) > 0 && !containsStr(ko.Layers, z.Layer) {
					continue
				}
				if cx >= ko.XMM-eps && cx <= ko.XMM+ko.WidthMM+eps &&
					cy >= ko.YMM-eps && cy <= ko.YMM+ko.HeightMM+eps {
					return true
				}
			}
			// Mounting hole clearances.
			for _, mh := range rb.MountingHoles {
				if distPt(cx, cy, mh.XMM, mh.YMM) < mh.ClearanceMM/2+0.15 {
					return true
				}
			}
			// Pads of other nets.
			for _, fp := range rb.Footprints {
				for _, p := range fp.Pads {
					if p.Net == z.Net || !layerMatches(p.Layer, z.Layer) {
						continue
					}
					clr := math.Max(baseClr, requiredNetClearance(rb, rules, z.Net, p.Net)) + 0.15
					if distPtToRect(cx, cy, p.XMM, p.YMM, p.WidthMM, p.HeightMM) < clr {
						return true
					}
				}
			}
			// Tracks of other nets.
			for _, t := range rb.Tracks {
				if t.Net == z.Net || t.Layer != z.Layer {
					continue
				}
				clr := math.Max(baseClr, requiredNetClearance(rb, rules, z.Net, t.Net)) + 0.15
				if distPtToSeg(cx, cy, t.X1MM, t.Y1MM, t.X2MM, t.Y2MM) < t.WidthMM/2+clr {
					return true
				}
			}
			// Vias of other nets.
			for _, v := range rb.Vias {
				if v.Net == z.Net {
					continue
				}
				clr := math.Max(baseClr, requiredNetClearance(rb, rules, z.Net, v.Net)) + 0.15
				if distPt(cx, cy, v.XMM, v.YMM) < v.DiameterMM/2+clr {
					return true
				}
			}
			return false
		}

		for r := 0; r < rows; r++ {
			cy := by1 + (float64(r)+0.5)*step
			for c := 0; c < cols; c++ {
				cx := bx1 + (float64(c)+0.5)*step
				if isBlocked(cx, cy) {
					blocked[r*cols+c] = true
				}
			}
		}

		// Merge contiguous horizontal filled runs per row.
		for r := 0; r < rows; r++ {
			y1 := round4(by1 + float64(r)*step)
			y2 := round4(y1 + step)
			c := 0
			for c < cols {
				if blocked[r*cols+c] {
					c++
					continue
				}
				start := c
				for c < cols && !blocked[r*cols+c] {
					c++
				}
				x1 := round4(bx1 + float64(start)*step)
				x2 := round4(bx1 + float64(c)*step)
				rb.CopperPours = append(rb.CopperPours, model.CopperPourRect{
					Zone:  z.Name,
					Layer: z.Layer,
					Net:   z.Net,
					X1MM:  x1,
					Y1MM:  y1,
					X2MM:  x2,
					Y2MM:  y2,
				})
			}
		}
	}
}

// ComputeHVIsolationBoxes computes silkscreen isolation fence boxes around any
// high-voltage (|voltage| >= 100V) net so assembly technicians and reviewers
// clearly see the pour separation boundary.
func ComputeHVIsolationBoxes(rb *model.RoutedBoard) {
	rb.HVIsolationBoxes = nil
	if len(rb.NetVoltages) == 0 {
		return
	}

	hvNets := make([]string, 0)
	for net, v := range rb.NetVoltages {
		if math.Abs(v) >= 100.0 {
			hvNets = append(hvNets, net)
		}
	}
	sort.Strings(hvNets)

	for _, net := range hvNets {
		v := rb.NetVoltages[net]
		clr := hvClearanceMM(v)
		pad := clr * 0.6
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)

		for _, fp := range rb.Footprints {
			for _, p := range fp.Pads {
				if p.Net != net {
					continue
				}
				minX = math.Min(minX, p.XMM-p.WidthMM/2)
				minY = math.Min(minY, p.YMM-p.HeightMM/2)
				maxX = math.Max(maxX, p.XMM+p.WidthMM/2)
				maxY = math.Max(maxY, p.YMM+p.HeightMM/2)
			}
		}
		for _, t := range rb.Tracks {
			if t.Net != net {
				continue
			}
			minX = math.Min(minX, math.Min(t.X1MM, t.X2MM)-t.WidthMM/2)
			minY = math.Min(minY, math.Min(t.Y1MM, t.Y2MM)-t.WidthMM/2)
			maxX = math.Max(maxX, math.Max(t.X1MM, t.X2MM)+t.WidthMM/2)
			maxY = math.Max(maxY, math.Max(t.Y1MM, t.Y2MM)+t.WidthMM/2)
		}
		if math.IsInf(minX, 1) {
			continue
		}
		rb.HVIsolationBoxes = append(rb.HVIsolationBoxes, model.HVIsolationBox{
			Net:         net,
			VoltageV:    v,
			ClearanceMM: clr,
			X1MM:        round4(math.Max(0.2, minX-pad)),
			Y1MM:        round4(math.Max(0.2, minY-pad)),
			X2MM:        round4(math.Min(rb.Outline.Width-0.2, maxX+pad)),
			Y2MM:        round4(math.Min(rb.Outline.Height-0.2, maxY+pad)),
		})
	}
}
