package pcb

import (
	"fmt"
	"math"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

// CheckDRC runs deterministic geometric and connectivity Design Rule Checks
// (DRC001–DRC009) on a placed and routed board.
func CheckDRC(rb *model.RoutedBoard, source string) []diag.Diagnostic {
	var diags []diag.Diagnostic
	if rb == nil {
		return diags
	}
	dr := rb.DesignRules
	rules := buildNetRules(rb)
	bw, bh := rb.Outline.Width, rb.Outline.Height
	edgeClr := 0.0
	if dr.EdgeClearanceMM != nil {
		edgeClr = *dr.EdgeClearanceMM
	}
	minAnnular := 0.0
	if dr.MinAnnularRingMM != nil {
		minAnnular = *dr.MinAnnularRingMM
	}

	// Collect all pads and known nets.
	type padItem struct {
		ref string
		pad model.BoardPad
	}
	var allPads []padItem
	knownNets := make(map[string]bool)
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			allPads = append(allPads, padItem{ref: fp.Ref, pad: p})
			if p.Net != "" {
				knownNets[p.Net] = true
			}
		}
	}

	// DRC009: net class references unknown net name.
	for _, nc := range rb.NetClasses {
		for _, n := range nc.Nets {
			if !knownNets[n] {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC009",
					Severity: diag.SeverityWarning,
					Message:  fmt.Sprintf("net class %q references unknown net %q", nc.Name, n),
					Location: diag.Location{File: source, Net: n},
				})
			}
		}
	}

	// DRC012: assembly preference mismatch (SMD vs THT).
	if rb.AssemblyPreference == "smd" || rb.AssemblyPreference == "tht" {
		for _, fp := range rb.Footprints {
			hasTHT := false
			for _, p := range fp.Pads {
				if p.ThroughHole {
					hasTHT = true
					break
				}
			}
			if rb.AssemblyPreference == "smd" && hasTHT && fp.Category != "connector" {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC012",
					Severity: diag.SeverityWarning,
					Message:  fmt.Sprintf("component %s (%s) is through-hole, conflicting with assembly_preference: smd", fp.Ref, fp.Footprint),
					Location: diag.Location{File: source, Component: fp.Ref},
				})
			}
			if rb.AssemblyPreference == "tht" && !hasTHT {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC012",
					Severity: diag.SeverityWarning,
					Message:  fmt.Sprintf("component %s (%s) is SMD, conflicting with assembly_preference: tht", fp.Ref, fp.Footprint),
					Location: diag.Location{File: source, Component: fp.Ref},
				})
			}
		}
	}

	// DRC011: mounting hole clearance checks (courtyards, tracks, vias).
	for _, mh := range rb.MountingHoles {
		r := mh.ClearanceMM / 2
		for _, fp := range rb.Footprints {
			if distPtToRect(mh.XMM, mh.YMM, fp.XMM, fp.YMM, fp.CourtyardMM.Width, fp.CourtyardMM.Height) < r-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC011",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("footprint %s courtyard encroaches on mounting hole %s (%s clearance Ø%.1fmm)", fp.Ref, mh.Name, mh.Size, mh.ClearanceMM),
					Location: diag.Location{File: source, Component: fp.Ref},
				})
			}
		}
		for _, t := range rb.Tracks {
			if distPtToSeg(mh.XMM, mh.YMM, t.X1MM, t.Y1MM, t.X2MM, t.Y2MM)-t.WidthMM/2 < r-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC011",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("track on net %q (%s) encroaches on mounting hole %s", t.Net, t.Layer, mh.Name),
					Location: diag.Location{File: source, Net: t.Net},
				})
			}
		}
		for _, v := range rb.Vias {
			if distPt(mh.XMM, mh.YMM, v.XMM, v.YMM)-v.DiameterMM/2 < r-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC011",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("via on net %q encroaches on mounting hole %s", v.Net, mh.Name),
					Location: diag.Location{File: source, Net: v.Net},
				})
			}
		}
	}

	// DRC006 (courtyard overlap), DRC008 (outside outline), DRC005 (keepout overlap).
	for i, fp := range rb.Footprints {
		x1 := fp.XMM - fp.CourtyardMM.Width/2
		x2 := fp.XMM + fp.CourtyardMM.Width/2
		y1 := fp.YMM - fp.CourtyardMM.Height/2
		y2 := fp.YMM + fp.CourtyardMM.Height/2

		if x1 < -eps || y1 < -eps || x2 > bw+eps || y2 > bh+eps {
			diags = append(diags, diag.Diagnostic{
				Code:     "DRC008",
				Severity: diag.SeverityWarning,
				Message:  fmt.Sprintf("footprint %s courtyard extends outside board outline (%gx%g mm)", fp.Ref, bw, bh),
				Location: diag.Location{File: source, Component: fp.Ref},
			})
		}

		sideLayer := "F.Cu"
		if fp.Side == "bottom" {
			sideLayer = "B.Cu"
		}
		for _, ko := range rb.Keepouts {
			if len(ko.Layers) > 0 && !containsStr(ko.Layers, sideLayer) {
				continue
			}
			if rectOverlap(x1, y1, x2, y2, ko.XMM, ko.YMM, ko.XMM+ko.WidthMM, ko.YMM+ko.HeightMM) {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC005",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("footprint %s courtyard overlaps keepout %q", fp.Ref, ko.Name),
					Location: diag.Location{File: source, Component: fp.Ref},
				})
			}
		}

		for j := i + 1; j < len(rb.Footprints); j++ {
			other := rb.Footprints[j]
			if fp.Side != other.Side {
				continue
			}
			ox1 := other.XMM - other.CourtyardMM.Width/2
			ox2 := other.XMM + other.CourtyardMM.Width/2
			oy1 := other.YMM - other.CourtyardMM.Height/2
			oy2 := other.YMM + other.CourtyardMM.Height/2
			if rectOverlap(x1, y1, x2, y2, ox1, oy1, ox2, oy2) {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC006",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("courtyard overlap between %s and %s on %s side", fp.Ref, other.Ref, fp.Side),
					Location: diag.Location{File: source, Component: fp.Ref},
				})
			}
		}
	}

	// DRC001 (track width), DRC004 (edge clearance), DRC005 (track in keepout).
	for _, t := range rb.Tracks {
		nr := ruleForNet(rules, dr, t.Net)
		reqW := math.Max(dr.MinTraceMM, nr.traceMM)
		if t.WidthMM < reqW-eps {
			diags = append(diags, diag.Diagnostic{
				Code:     "DRC001",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("track on net %q width %.3fmm is below minimum %.3fmm", t.Net, t.WidthMM, reqW),
				Location: diag.Location{File: source, Net: t.Net},
			})
		}
		if edgeClr > 0 {
			hw := t.WidthMM / 2
			minX, maxX := math.Min(t.X1MM, t.X2MM)-hw, math.Max(t.X1MM, t.X2MM)+hw
			minY, maxY := math.Min(t.Y1MM, t.Y2MM)-hw, math.Max(t.Y1MM, t.Y2MM)+hw
			if minX < edgeClr-eps || minY < edgeClr-eps || maxX > bw-edgeClr+eps || maxY > bh-edgeClr+eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC004",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("track on net %q violates edge clearance (%.3fmm)", t.Net, edgeClr),
					Location: diag.Location{File: source, Net: t.Net},
				})
			}
		}
		for _, ko := range rb.Keepouts {
			if len(ko.Layers) > 0 && !containsStr(ko.Layers, t.Layer) {
				continue
			}
			if distSegToRect(t.X1MM, t.Y1MM, t.X2MM, t.Y2MM, ko.XMM+ko.WidthMM/2, ko.YMM+ko.HeightMM/2, ko.WidthMM, ko.HeightMM) < t.WidthMM/2-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC005",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("track on net %q (%s) enters keepout %q", t.Net, t.Layer, ko.Name),
					Location: diag.Location{File: source, Net: t.Net},
				})
			}
		}
	}

	// DRC002 (via dimensions), DRC004 (via edge clearance), DRC005 (via in keepout).
	for _, v := range rb.Vias {
		annular := (v.DiameterMM - v.DrillMM) / 2
		if v.DrillMM < dr.MinViaDrillMM-eps || v.DiameterMM < dr.MinViaDiameterMM-eps || (minAnnular > 0 && annular < minAnnular-eps) {
			diags = append(diags, diag.Diagnostic{
				Code:     "DRC002",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("via on net %q (diam=%.3fmm, drill=%.3fmm, annular=%.3fmm) violates design rules", v.Net, v.DiameterMM, v.DrillMM, annular),
				Location: diag.Location{File: source, Net: v.Net},
			})
		}
		if edgeClr > 0 {
			r := v.DiameterMM / 2
			if v.XMM-r < edgeClr-eps || v.YMM-r < edgeClr-eps || v.XMM+r > bw-edgeClr+eps || v.YMM+r > bh-edgeClr+eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC004",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("via on net %q at (%.2f,%.2f) violates edge clearance (%.3fmm)", v.Net, v.XMM, v.YMM, edgeClr),
					Location: diag.Location{File: source, Net: v.Net},
				})
			}
		}
		for _, ko := range rb.Keepouts {
			if distPtToRect(v.XMM, v.YMM, ko.XMM+ko.WidthMM/2, ko.YMM+ko.HeightMM/2, ko.WidthMM, ko.HeightMM) < v.DiameterMM/2-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC005",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("via on net %q at (%.2f,%.2f) enters keepout %q", v.Net, v.XMM, v.YMM, ko.Name),
					Location: diag.Location{File: source, Net: v.Net},
				})
			}
		}
	}

	// DRC004: pad edge clearance.
	if edgeClr > 0 {
		for _, pi := range allPads {
			p := pi.pad
			if p.XMM-p.WidthMM/2 < edgeClr-eps || p.YMM-p.HeightMM/2 < edgeClr-eps ||
				p.XMM+p.WidthMM/2 > bw-edgeClr+eps || p.YMM+p.HeightMM/2 > bh-edgeClr+eps {
				diags = append(diags, diag.Diagnostic{
					Code:     "DRC004",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("pad %s.%s violates edge clearance (%.3fmm)", pi.ref, p.Number, edgeClr),
					Location: diag.Location{File: source, Component: pi.ref, Pin: p.Number, Net: p.Net},
				})
			}
		}
	}

	// DRC003 / DRC010: copper-to-copper clearance violations across different nets.
	clearanceCode := func(a, b string) string {
		if rb.NetVoltages != nil {
			if math.Abs(rb.NetVoltages[a]) >= 100.0 || math.Abs(rb.NetVoltages[b]) >= 100.0 {
				return "DRC010"
			}
		}
		return "DRC003"
	}
	reqClr := func(a, b string) float64 {
		return requiredNetClearance(rb, rules, a, b)
	}

	// Pad-to-Pad.
	for i := 0; i < len(allPads); i++ {
		for j := i + 1; j < len(allPads); j++ {
			a, b := allPads[i], allPads[j]
			if a.ref == b.ref || a.pad.Net == b.pad.Net || !layerMatches(a.pad.Layer, b.pad.Layer) {
				continue
			}
			need := reqClr(a.pad.Net, b.pad.Net)
			got := distPadToPad(a.pad, b.pad)
			if got < need-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     clearanceCode(a.pad.Net, b.pad.Net),
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("clearance violation: pad %s.%s (%s) to %s.%s (%s) = %.3fmm < %.3fmm", a.ref, a.pad.Number, a.pad.Net, b.ref, b.pad.Number, b.pad.Net, got, need),
					Location: diag.Location{File: source, Component: a.ref, Pin: a.pad.Number, Net: a.pad.Net},
				})
			}
		}
	}

	// Track-to-Pad.
	for _, t := range rb.Tracks {
		for _, pi := range allPads {
			if pi.pad.Net == t.Net || !layerMatches(t.Layer, pi.pad.Layer) {
				continue
			}
			need := reqClr(t.Net, pi.pad.Net)
			got := distSegToPad(t, pi.pad)
			if got < need-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     clearanceCode(t.Net, pi.pad.Net),
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("clearance violation: track (%s, %s) to pad %s.%s (%s) = %.3fmm < %.3fmm", t.Net, t.Layer, pi.ref, pi.pad.Number, pi.pad.Net, got, need),
					Location: diag.Location{File: source, Component: pi.ref, Pin: pi.pad.Number, Net: t.Net},
				})
			}
		}
	}

	// Track-to-Track.
	for i := 0; i < len(rb.Tracks); i++ {
		for j := i + 1; j < len(rb.Tracks); j++ {
			a, b := rb.Tracks[i], rb.Tracks[j]
			if a.Net == b.Net || !layerMatches(a.Layer, b.Layer) {
				continue
			}
			need := reqClr(a.Net, b.Net)
			got := distSegToSeg(a.X1MM, a.Y1MM, a.X2MM, a.Y2MM, b.X1MM, b.Y1MM, b.X2MM, b.Y2MM) - a.WidthMM/2 - b.WidthMM/2
			if got < need-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     clearanceCode(a.Net, b.Net),
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("clearance violation: track %s to %s (%s) = %.3fmm < %.3fmm", a.Net, b.Net, a.Layer, got, need),
					Location: diag.Location{File: source, Net: a.Net},
				})
			}
		}
	}

	// Via-to-Pad, Via-to-Track, Via-to-Via.
	for i, v := range rb.Vias {
		for _, pi := range allPads {
			if pi.pad.Net == v.Net {
				continue
			}
			need := reqClr(v.Net, pi.pad.Net)
			got := distViaToPad(v, pi.pad)
			if got < need-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     clearanceCode(v.Net, pi.pad.Net),
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("clearance violation: via (%s) to pad %s.%s (%s) = %.3fmm < %.3fmm", v.Net, pi.ref, pi.pad.Number, pi.pad.Net, got, need),
					Location: diag.Location{File: source, Component: pi.ref, Pin: pi.pad.Number, Net: v.Net},
				})
			}
		}
		for _, t := range rb.Tracks {
			if t.Net == v.Net {
				continue
			}
			need := reqClr(v.Net, t.Net)
			got := distViaToSeg(v, t)
			if got < need-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     clearanceCode(v.Net, t.Net),
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("clearance violation: via (%s) to track (%s, %s) = %.3fmm < %.3fmm", v.Net, t.Net, t.Layer, got, need),
					Location: diag.Location{File: source, Net: v.Net},
				})
			}
		}
		for j := i + 1; j < len(rb.Vias); j++ {
			ov := rb.Vias[j]
			if ov.Net == v.Net {
				continue
			}
			need := reqClr(v.Net, ov.Net)
			got := distPt(v.XMM, v.YMM, ov.XMM, ov.YMM) - v.DiameterMM/2 - ov.DiameterMM/2
			if got < need-eps {
				diags = append(diags, diag.Diagnostic{
					Code:     clearanceCode(v.Net, ov.Net),
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("clearance violation: via %s to via %s = %.3fmm < %.3fmm", v.Net, ov.Net, got, need),
					Location: diag.Location{File: source, Net: v.Net},
				})
			}
		}
	}

	// DRC007: copper connectivity per net.
	diags = append(diags, checkConnectivity(rb, source)...)
	diag.SortDiagnostics(diags)
	return diags
}

func checkConnectivity(rb *model.RoutedBoard, source string) []diag.Diagnostic {
	const touchTol = 0.02
	var diags []diag.Diagnostic

	padsByNet := make(map[string][]model.BoardPad)
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if p.Net != "" {
				padsByNet[p.Net] = append(padsByNet[p.Net], p)
			}
		}
	}
	tracksByNet := make(map[string][]model.TrackSegment)
	for _, t := range rb.Tracks {
		tracksByNet[t.Net] = append(tracksByNet[t.Net], t)
	}
	viasByNet := make(map[string][]model.Via)
	for _, v := range rb.Vias {
		viasByNet[v.Net] = append(viasByNet[v.Net], v)
	}

	for net, pads := range padsByNet {
		if len(pads) < 2 {
			continue
		}
		tracks := tracksByNet[net]
		vias := viasByNet[net]
		nPads, nTracks, nVias := len(pads), len(tracks), len(vias)
		total := nPads + nTracks + nVias

		parent := make([]int, total)
		for i := range parent {
			parent[i] = i
		}
		var find func(int) int
		find = func(x int) int {
			for parent[x] != x {
				parent[x] = parent[parent[x]]
				x = parent[x]
			}
			return x
		}
		union := func(a, b int) {
			ra, rb := find(a), find(b)
			if ra != rb {
				parent[ra] = rb
			}
		}

		// Connect pad <-> pad (e.g., thermal tab touching pad? normally via track).
		for i := 0; i < nPads; i++ {
			for j := i + 1; j < nPads; j++ {
				if layerMatches(pads[i].Layer, pads[j].Layer) && distPadToPad(pads[i], pads[j]) <= touchTol {
					union(i, j)
				}
			}
		}
		// Connect track <-> pad.
		for ti, t := range tracks {
			for pi, p := range pads {
				if layerMatches(t.Layer, p.Layer) && distSegToPad(t, p) <= touchTol {
					union(nPads+ti, pi)
				}
			}
		}
		// Connect track <-> track.
		for i := 0; i < nTracks; i++ {
			for j := i + 1; j < nTracks; j++ {
				a, b := tracks[i], tracks[j]
				if !layerMatches(a.Layer, b.Layer) {
					continue
				}
				d := distSegToSeg(a.X1MM, a.Y1MM, a.X2MM, a.Y2MM, b.X1MM, b.Y1MM, b.X2MM, b.Y2MM) - a.WidthMM/2 - b.WidthMM/2
				if d <= touchTol {
					union(nPads+i, nPads+j)
				}
			}
		}
		// Connect via <-> pad & via <-> track & via <-> via.
		for vi, v := range vias {
			vIdx := nPads + nTracks + vi
			for pi, p := range pads {
				if distViaToPad(v, p) <= touchTol {
					union(vIdx, pi)
				}
			}
			for ti, t := range tracks {
				if distViaToSeg(v, t) <= touchTol {
					union(vIdx, nPads+ti)
				}
			}
			for vj := vi + 1; vj < nVias; vj++ {
				if distPt(v.XMM, v.YMM, vias[vj].XMM, vias[vj].YMM) <= (v.DiameterMM+vias[vj].DiameterMM)/2+touchTol {
					union(vIdx, nPads+nTracks+vj)
				}
			}
		}

		root0 := find(0)
		connected := true
		for i := 1; i < nPads; i++ {
			if find(i) != root0 {
				connected = false
				break
			}
		}
		if !connected {
			diags = append(diags, diag.Diagnostic{
				Code:     "DRC007",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("net %q is disconnected (not all %d pads share a continuous copper path)", net, nPads),
				Location: diag.Location{File: source, Net: net},
			})
		}
	}
	return diags
}
