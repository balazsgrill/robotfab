package pcb

import (
	"fmt"
	"math"
	"os"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
	"github.com/robotfab/robotfab/internal/schema"
)

// LoadBoard validates a Board YAML manifest against v0.1 JSON Schema and decodes it.
func LoadBoard(path string) (*model.Board, []diag.Diagnostic, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read board %s: %w", path, err)
	}
	_, diags, err := schema.ValidateBytes(data, path, "board")
	if err != nil {
		return nil, nil, err
	}
	if diag.HasErrors(diags) {
		return nil, diags, nil
	}

	var b model.Board
	if err := yaml.Unmarshal(data, &b); err != nil {
		diags = append(diags, diag.Diagnostic{
			Code:     "PCB000",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("failed to decode board: %v", err),
			Location: diag.Location{File: path},
		})
		return nil, diags, nil
	}
	return &b, diags, nil
}

// Place applies explicit Board placement constraints and deterministically
// places remaining components using net-centroid spiraling while respecting
// courtyards, board edges, and keepouts.
func Place(board *model.Board, nl *model.CompiledNetlist, comps map[string]*model.Component, source string) (*model.RoutedBoard, []diag.Diagnostic) {
	var diags []diag.Diagnostic

	thickness := 1.6
	if board.Spec.ThicknessMM != nil && *board.Spec.ThicknessMM > 0 {
		thickness = *board.Spec.ThicknessMM
	}
	edgeClr := 0.5
	if board.Spec.DesignRules.EdgeClearanceMM != nil {
		edgeClr = *board.Spec.DesignRules.EdgeClearanceMM
	}

	rb := &model.RoutedBoard{
		SchemaVersion: model.APIVersion,
		Metadata:      board.Metadata,
		Layers:        board.Spec.Layers,
		ThicknessMM:   thickness,
		Outline:       board.Spec.OutlineMM,
		DesignRules:   board.Spec.DesignRules,
		NetClasses:    append([]model.NetClassSpec(nil), board.Spec.NetClasses...),
		Zones:         append([]model.ZoneSpec(nil), board.Spec.Zones...),
		Keepouts:      append([]model.KeepoutSpec(nil), board.Spec.Keepouts...),
		Tracks:        []model.TrackSegment{},
		Vias:          []model.Via{},
	}

	explicit := make(map[string]model.PlacementSpec, len(board.Spec.Placements))
	for _, p := range board.Spec.Placements {
		explicit[p.Ref] = p
	}

	instances := append([]model.CompiledInstance(nil), nl.Instances...)
	sort.Slice(instances, func(i, j int) bool {
		return instances[i].Ref < instances[j].Ref
	})

	// Build net -> class lookup to ignore GND when computing connectivity centroid.
	netClass := make(map[string]string, len(nl.Nets))
	for _, n := range nl.Nets {
		netClass[n.Name] = n.Class
	}

	placedByRef := make(map[string]model.PlacedFootprint, len(instances))
	var unplaced []model.CompiledInstance

	// 1. Place explicit components first.
	for _, inst := range instances {
		def := comps[inst.Component]
		if def == nil {
			diags = append(diags, diag.Diagnostic{
				Code:     "PCB002",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("component %q for %s not found in library", inst.Component, inst.Ref),
				Location: diag.Location{File: source, Component: inst.Ref},
			})
			continue
		}
		if p, ok := explicit[inst.Ref]; ok {
			side := p.Side
			if side == "" {
				side = "top"
			}
			rot := 0.0
			if p.RotationDeg != nil {
				rot = *p.RotationDeg
			}
			fp := buildPlacedFootprint(inst, def, p.XMM, p.YMM, rot, side, p.Locked)
			placedByRef[inst.Ref] = fp
		} else {
			unplaced = append(unplaced, inst)
		}
	}

	// 2. Deterministically auto-place remaining components.
	const (
		stepMM       = 0.5
		courtyardGap = 0.8
	)
	bw, bh := board.Spec.OutlineMM.Width, board.Spec.OutlineMM.Height

	for _, inst := range unplaced {
		def := comps[inst.Component]
		cy := effectiveCourtyard(def)

		// Compute centroid of already-placed neighbors sharing non-ground nets.
		sumX, sumY, count := 0.0, 0.0, 0
		myNets := make(map[string]bool)
		for _, pin := range inst.Pins {
			if pin.Net != "" && netClass[pin.Net] != "ground" {
				myNets[pin.Net] = true
			}
		}
		for _, other := range placedByRef {
			shares := false
			for _, pad := range other.Pads {
				if myNets[pad.Net] {
					shares = true
					break
				}
			}
			if shares {
				sumX += other.XMM
				sumY += other.YMM
				count++
			}
		}
		ax, ay := bw/2, bh/2
		if count > 0 {
			ax, ay = sumX/float64(count), sumY/float64(count)
		}
		ax = math.Round(ax/stepMM) * stepMM
		ay = math.Round(ay/stepMM) * stepMM

		chosenX, chosenY, found := ax, ay, false
		maxRing := int(math.Ceil(math.Max(bw, bh) / stepMM))

		for ring := 0; ring <= maxRing && !found; ring++ {
			for dy := -ring; dy <= ring && !found; dy++ {
				for dx := -ring; dx <= ring; dx++ {
					if ring > 0 && absInt(dx) != ring && absInt(dy) != ring {
						continue
					}
					cx := round4(ax + float64(dx)*stepMM)
					cyPos := round4(ay + float64(dy)*stepMM)
					if canPlaceAt(cx, cyPos, cy.Width, cy.Height, "top", bw, bh, edgeClr, courtyardGap, rb.Keepouts, placedByRef) {
						chosenX, chosenY, found = cx, cyPos, true
						break
					}
				}
			}
		}

		if !found {
			diags = append(diags, diag.Diagnostic{
				Code:     "PCB003",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("could not auto-place component %s (%s) without courtyard/keepout overlap", inst.Ref, inst.Component),
				Location: diag.Location{File: source, Component: inst.Ref},
			})
		}

		fp := buildPlacedFootprint(inst, def, chosenX, chosenY, 0, "top", false)
		placedByRef[inst.Ref] = fp
	}

	refs := make([]string, 0, len(placedByRef))
	for r := range placedByRef {
		refs = append(refs, r)
	}
	sort.Strings(refs)

	padCount := 0
	ctArea := 0.0
	for _, r := range refs {
		fp := placedByRef[r]
		rb.Footprints = append(rb.Footprints, fp)
		padCount += len(fp.Pads)
		ctArea += fp.CourtyardMM.Width * fp.CourtyardMM.Height
	}

	boardArea := bw * bh
	util := 0.0
	if boardArea > 0 {
		util = (ctArea / boardArea) * 100.0
	}
	rb.Stats = model.BoardStats{
		FootprintCount:   len(rb.Footprints),
		PadCount:         padCount,
		BoardAreaMM2:     round4(boardArea),
		CourtyardAreaMM2: round4(ctArea),
		UtilizationPct:   round4(util),
	}

	diag.SortDiagnostics(diags)
	return rb, diags
}

func effectiveCourtyard(def *model.Component) model.CourtyardSpec {
	if def.Spec.Footprint.CourtyardMM != nil {
		return *def.Spec.Footprint.CourtyardMM
	}
	minX, maxX, minY, maxY := 0.0, 0.0, 0.0, 0.0
	for i, p := range def.Spec.Footprint.Pads {
		x1, x2 := p.XMM-p.WidthMM/2, p.XMM+p.WidthMM/2
		y1, y2 := p.YMM-p.HeightMM/2, p.YMM+p.HeightMM/2
		if i == 0 || x1 < minX {
			minX = x1
		}
		if i == 0 || x2 > maxX {
			maxX = x2
		}
		if i == 0 || y1 < minY {
			minY = y1
		}
		if i == 0 || y2 > maxY {
			maxY = y2
		}
	}
	return model.CourtyardSpec{
		Width:  round4(math.Max(2.0, (maxX-minX)+1.0)),
		Height: round4(math.Max(2.0, (maxY-minY)+1.0)),
	}
}

func buildPlacedFootprint(inst model.CompiledInstance, def *model.Component, x, y, rotDeg float64, side string, locked bool) model.PlacedFootprint {
	cy := effectiveCourtyard(def)
	rad := rotDeg * math.Pi / 180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)

	ctW, ctH := cy.Width, cy.Height
	if math.Abs(sinR) > 0.707 {
		ctW, ctH = cy.Height, cy.Width
	}

	pinNet := make(map[string]string, len(inst.Pins))
	for _, p := range inst.Pins {
		pinNet[p.Number] = p.Net
	}

	pads := make([]model.BoardPad, 0, len(def.Spec.Footprint.Pads))
	for _, pad := range def.Spec.Footprint.Pads {
		lx, ly := pad.XMM, pad.YMM
		if side == "bottom" {
			lx = -lx
		}
		px := round4(x + lx*cosR - ly*sinR)
		py := round4(y + lx*sinR + ly*cosR)
		pw, ph := pad.WidthMM, pad.HeightMM
		if math.Abs(sinR) > 0.707 {
			pw, ph = pad.HeightMM, pad.WidthMM
		}
		tht := pad.DrillMM != nil && *pad.DrillMM > 0
		layer := "F.Cu"
		if tht {
			layer = "*.Cu"
		} else if side == "bottom" {
			layer = "B.Cu"
		}
		pads = append(pads, model.BoardPad{
			Number:      pad.Number,
			Pin:         pad.Pin,
			Net:         pinNet[pad.Pin],
			XMM:         px,
			YMM:         py,
			WidthMM:     round4(pw),
			HeightMM:    round4(ph),
			Shape:       pad.Shape,
			DrillMM:     pad.DrillMM,
			ThroughHole: tht,
			Layer:       layer,
		})
	}
	sort.Slice(pads, func(i, j int) bool {
		return pads[i].Number < pads[j].Number
	})

	return model.PlacedFootprint{
		Ref:         inst.Ref,
		Component:   inst.Component,
		Value:       inst.Value,
		Footprint:   inst.Footprint,
		MPN:         inst.MPN,
		DNP:         inst.DNP,
		XMM:         round4(x),
		YMM:         round4(y),
		RotationDeg: rotDeg,
		Side:        side,
		Locked:      locked,
		CourtyardMM: model.CourtyardSpec{Width: round4(ctW), Height: round4(ctH)},
		Pads:        pads,
	}
}

func canPlaceAt(cx, cy, w, h float64, side string, bw, bh, edgeClr, gap float64, keepouts []model.KeepoutSpec, placed map[string]model.PlacedFootprint) bool {
	x1, y1 := cx-w/2, cy-h/2
	x2, y2 := cx+w/2, cy+h/2
	if x1 < edgeClr-eps || y1 < edgeClr-eps || x2 > bw-edgeClr+eps || y2 > bh-edgeClr+eps {
		return false
	}
	sideLayer := "F.Cu"
	if side == "bottom" {
		sideLayer = "B.Cu"
	}
	for _, ko := range keepouts {
		if len(ko.Layers) > 0 && !containsStr(ko.Layers, sideLayer) {
			continue
		}
		if rectOverlap(x1, y1, x2, y2, ko.XMM, ko.YMM, ko.XMM+ko.WidthMM, ko.YMM+ko.HeightMM) {
			return false
		}
	}
	for _, other := range placed {
		if other.Side != side {
			continue
		}
		if distRectToRect(cx, cy, w, h, other.XMM, other.YMM, other.CourtyardMM.Width, other.CourtyardMM.Height) < gap-eps {
			return false
		}
	}
	return true
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
