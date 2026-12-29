package mech

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

// ExportAll builds deterministic 3D ASCII STL meshes (board with mounting holes,
// mounting screws/standoffs, components, enclosure cutout volumes, combined assembly),
// plus dimensions.json and enclosure_guide.md under <outDir>/mech/.
func ExportAll(rb *model.RoutedBoard, outDir string) (*model.MechanicalSummary, []diag.Artifact, error) {
	mechDir := filepath.Join(outDir, "mech")
	if err := os.MkdirAll(mechDir, 0o755); err != nil {
		return nil, nil, err
	}

	bw, bh, bt := rb.Outline.Width, rb.Outline.Height, rb.ThicknessMM
	name := rb.Metadata.Name

	// 1. Board substrate STL (uses 3x3 patch decomposition when 4 corner holes are present).
	boardMesh := buildBoardMesh(rb, bw, bh, bt)

	// 2. Mounting screws & bottom standoff bosses STL.
	screwsMesh := &Mesh{}
	for _, mh := range rb.MountingHoles {
		shaftR := math.Max(0.8, (mh.DrillMM-0.2)/2)
		headR := shaftR + 1.25
		if mh.Size == "M3" {
			shaftR, headR = 1.5, 2.75
		} else if mh.Size == "M2.5" {
			shaftR, headR = 1.25, 2.25
		} else if mh.Size == "M2" {
			shaftR, headR = 1.0, 1.9
		}
		// Screw head on top, shaft through board, standoff boss underneath.
		screwsMesh.AddCylinder(mh.XMM, mh.YMM, headR, bt, bt+2.8, 24)
		screwsMesh.AddCylinder(mh.XMM, mh.YMM, shaftR, -3.0, bt, 20)
		screwsMesh.AddCylinder(mh.XMM, mh.YMM, headR+0.25, -5.0, 0, 24)
	}

	// 3. Component bodies & 4. Enclosure opening cutout volumes.
	compMesh := &Mesh{}
	openingsMesh := &Mesh{}
	var openings []model.EnclosureOpening
	maxTopH := 0.0
	maxBotD := 0.0

	if len(rb.MountingHoles) > 0 {
		maxTopH = 2.8
		maxBotD = 5.0
	}

	fps := append([]model.PlacedFootprint(nil), rb.Footprints...)
	sort.Slice(fps, func(i, j int) bool {
		return fps[i].Ref < fps[j].Ref
	})

	for _, fp := range fps {
		w, l, h, zOff, pinH := inferBodyDimensions(fp)
		// Rotate footprint box width/length if rotated 90/270 deg.
		if math.Abs(math.Sin(fp.RotationDeg*math.Pi/180.0)) > 0.707 {
			w, l = l, w
		}

		if fp.Side == "bottom" {
			z2 := -zOff
			z1 := z2 - h
			compMesh.AddBox(fp.XMM-w/2, fp.YMM-l/2, z1, fp.XMM+w/2, fp.YMM+l/2, z2)
			if -z1 > maxBotD {
				maxBotD = -z1
			}
		} else {
			z1 := bt + zOff
			z2 := z1 + h
			compMesh.AddBox(fp.XMM-w/2, fp.YMM-l/2, z1, fp.XMM+w/2, fp.YMM+l/2, z2)
			if z2-bt > maxTopH {
				maxTopH = z2 - bt
			}
			if pinH > 0 {
				compMesh.AddBox(fp.XMM-w*0.35, fp.YMM-l*0.35, -pinH, fp.XMM+w*0.35, fp.YMM+l*0.35, 0)
				if pinH > maxBotD {
					maxBotD = pinH
				}
			}
		}

		// Determine if this part needs an enclosure opening.
		if op := inferEnclosureOpening(fp, w, l, h, bt); op != nil {
			openings = append(openings, *op)
			// Extrude a generous boolean-subtraction cutout volume around the opening.
			cw := op.WidthMM + 2*op.ClearanceMM
			ch := op.HeightMM + 2*op.ClearanceMM
			switch op.Face {
			case "top":
				openingsMesh.AddBox(op.CenterXMM-cw/2, op.CenterYMM-ch/2, bt+h*0.4, op.CenterXMM+cw/2, op.CenterYMM+ch/2, bt+h+10.0)
			case "left":
				openingsMesh.AddBox(-8.0, op.CenterYMM-cw/2, op.CenterZMM-ch/2, op.CenterXMM+w/2, op.CenterYMM+cw/2, op.CenterZMM+ch/2)
			case "right":
				openingsMesh.AddBox(op.CenterXMM-w/2, op.CenterYMM-cw/2, op.CenterZMM-ch/2, bw+8.0, op.CenterYMM+cw/2, op.CenterZMM+ch/2)
			case "front":
				openingsMesh.AddBox(op.CenterXMM-cw/2, -8.0, op.CenterZMM-ch/2, op.CenterXMM+cw/2, op.CenterYMM+l/2, op.CenterZMM+ch/2)
			case "back":
				openingsMesh.AddBox(op.CenterXMM-cw/2, op.CenterYMM-l/2, op.CenterZMM-ch/2, op.CenterXMM+cw/2, bh+8.0, op.CenterZMM+ch/2)
			default:
				openingsMesh.AddBox(op.CenterXMM-cw/2, op.CenterYMM-ch/2, bt+h*0.4, op.CenterXMM+cw/2, op.CenterYMM+ch/2, bt+h+10.0)
			}
		}
	}

	// 5. Combined full assembly STL.
	assemblyMesh := &Mesh{}
	assemblyMesh.Merge(boardMesh)
	assemblyMesh.Merge(screwsMesh)
	assemblyMesh.Merge(compMesh)

	stlEntries := []struct {
		key, fname, desc string
		mesh             *Mesh
	}{
		{"board", name + "-board.stl", "PCB substrate with mounting holes", boardMesh},
		{"mounting_screws", name + "-mounting-screws.stl", "M3 screw heads, shafts, and bottom standoff bosses", screwsMesh},
		{"components", name + "-components.stl", "3D component body envelope volumes", compMesh},
		{"openings", name + "-openings.stl", "Enclosure cutout / light-pipe / connector access volumes", openingsMesh},
		{"assembly", name + "-assembly.stl", "Combined board + hardware + components assembly", assemblyMesh},
	}

	var stlArtifacts []model.STLArtifact
	var artifacts []diag.Artifact
	for _, e := range stlEntries {
		p := filepath.Join(mechDir, e.fname)
		content := e.mesh.FormatASCII(name + "_" + e.key)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return nil, nil, fmt.Errorf("write %s: %w", p, err)
		}
		stlArtifacts = append(stlArtifacts, model.STLArtifact{
			Name:        e.key,
			Path:        "mech/" + e.fname,
			Triangles:   len(e.mesh.Tris),
			Description: e.desc,
		})
		artifacts = append(artifacts, diag.Artifact{Kind: "stl_" + e.key, Path: p})
	}

	sum := &model.MechanicalSummary{
		SchemaVersion:  model.APIVersion,
		BoardName:      rb.Metadata.Name,
		Revision:       rb.Metadata.Revision,
		DesignDate:     rb.DesignDate,
		BoardWidthMM:   round2(bw),
		BoardHeightMM:  round2(bh),
		BoardThickMM:   round2(bt),
		MaxTopHeightMM: round2(maxTopH),
		MaxBotDepthMM:  round2(maxBotD),
		TotalHeightMM:  round2(maxBotD + bt + maxTopH),
		MountingHoles:  rb.MountingHoles,
		Openings:       openings,
		STLFiles:       stlArtifacts,
	}

	// Write dimensions.json.
	dimPath := filepath.Join(mechDir, "dimensions.json")
	dimBytes, err := json.MarshalIndent(sum, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	dimBytes = append(dimBytes, '\n')
	if err := os.WriteFile(dimPath, dimBytes, 0o644); err != nil {
		return nil, nil, err
	}
	artifacts = append(artifacts, diag.Artifact{Kind: "mech_dimensions", Path: dimPath})

	// Write enclosure_guide.md.
	guidePath := filepath.Join(mechDir, "enclosure_guide.md")
	if err := os.WriteFile(guidePath, []byte(GenerateEnclosureGuide(sum)), 0o644); err != nil {
		return nil, nil, err
	}
	artifacts = append(artifacts, diag.Artifact{Kind: "enclosure_guide", Path: guidePath})

	return sum, artifacts, nil
}

func buildBoardMesh(rb *model.RoutedBoard, bw, bh, bt float64) *Mesh {
	m := &Mesh{}
	if len(rb.MountingHoles) != 4 {
		m.AddBox(0, 0, 0, bw, bh, bt)
		return m
	}

	// Check if holes sit nicely near the 4 corners (symmetric inset patch grid).
	var minX, maxX, minY, maxY float64
	minX, maxX = rb.MountingHoles[0].XMM, rb.MountingHoles[0].XMM
	minY, maxY = rb.MountingHoles[0].YMM, rb.MountingHoles[0].YMM
	for _, h := range rb.MountingHoles[1:] {
		minX = math.Min(minX, h.XMM)
		maxX = math.Max(maxX, h.XMM)
		minY = math.Min(minY, h.YMM)
		maxY = math.Max(maxY, h.YMM)
	}
	splitX1 := math.Min(bw*0.35, minX*2.0)
	splitX2 := math.Max(bw*0.65, bw-(bw-maxX)*2.0)
	splitY1 := math.Min(bh*0.35, minY*2.0)
	splitY2 := math.Max(bh*0.65, bh-(bh-maxY)*2.0)
	if splitX1 >= splitX2 || splitY1 >= splitY2 {
		m.AddBox(0, 0, 0, bw, bh, bt)
		return m
	}

	// Build 3x3 patch grid: 4 corner patches with holes + 5 solid center/edge patches.
	xs := [4]float64{0, splitX1, splitX2, bw}
	ys := [4]float64{0, splitY1, splitY2, bh}
	for iy := 0; iy < 3; iy++ {
		for ix := 0; ix < 3; ix++ {
			px1, px2 := xs[ix], xs[ix+1]
			py1, py2 := ys[iy], ys[iy+1]
			// Find if a mounting hole sits strictly inside this patch.
			var match *model.BoardMountingHole
			for i := range rb.MountingHoles {
				h := &rb.MountingHoles[i]
				r := h.DrillMM / 2
				if h.XMM-r > px1+0.1 && h.XMM+r < px2-0.1 && h.YMM-r > py1+0.1 && h.YMM+r < py2-0.1 {
					match = h
					break
				}
			}
			if match != nil {
				m.AddPatchWithHole(px1, py1, px2, py2, 0, bt, match.XMM, match.YMM, match.DrillMM/2, 24)
			} else {
				m.AddBox(px1, py1, 0, px2, py2, bt)
			}
		}
	}
	return m
}

func inferBodyDimensions(fp model.PlacedFootprint) (w, l, h, zOff, pinH float64) {
	if fp.Mechanical != nil && fp.Mechanical.BodyMM != nil {
		b := fp.Mechanical.BodyMM
		zOff = 0
		if b.ZOffsetMM != nil {
			zOff = *b.ZOffsetMM
		}
		pinH = 0
		if fp.Mechanical.PinHeightMM != nil {
			pinH = *fp.Mechanical.PinHeightMM
		}
		return b.Width, b.Length, b.Height, zOff, pinH
	}

	// Sensible category/symbol defaults when explicit mechanical metadata is absent.
	switch fp.Category {
	case "connector":
		return math.Max(2.5, fp.CourtyardMM.Width-0.8), math.Max(2.5, fp.CourtyardMM.Height-0.8), 8.5, 0, 2.8
	case "led":
		return 1.6, 0.8, 0.8, 0, 0
	case "display":
		return math.Max(10.0, fp.CourtyardMM.Width-0.5), math.Max(8.0, fp.CourtyardMM.Height-0.5), 4.0, 0, 0
	case "sensor":
		return math.Max(3.0, fp.CourtyardMM.Width-0.5), math.Max(3.0, fp.CourtyardMM.Height-0.5), 2.5, 0, 0
	case "switch":
		return 6.0, 6.0, 5.0, 0, 0
	case "ic":
		return math.Max(3.0, fp.CourtyardMM.Width-1.0), math.Max(3.0, fp.CourtyardMM.Height-1.0), 1.8, 0, 0
	case "capacitor":
		if fp.SymbolKind == "capacitor_polarized" {
			return 3.2, 1.6, 1.8, 0, 0
		}
		return 1.6, 0.8, 0.8, 0, 0
	default:
		return 1.6, 0.8, 0.55, 0, 0
	}
}

func inferEnclosureOpening(fp model.PlacedFootprint, w, l, h, bt float64) *model.EnclosureOpening {
	if fp.Mechanical != nil && fp.Mechanical.EnclosureCutout != nil {
		ec := fp.Mechanical.EnclosureCutout
		clr := 0.5
		if ec.ClearanceMM != nil {
			clr = *ec.ClearanceMM
		}
		return &model.EnclosureOpening{
			Ref:         fp.Ref,
			Component:   fp.Component,
			Kind:        ec.Kind,
			Face:        ec.Face,
			CenterXMM:   round2(fp.XMM),
			CenterYMM:   round2(fp.YMM),
			CenterZMM:   round2(bt + h/2),
			WidthMM:     round2(ec.WidthMM),
			HeightMM:    round2(ec.HeightMM),
			ClearanceMM: round2(clr),
			Notes:       ec.Notes,
		}
	}

	switch fp.Category {
	case "connector":
		return &model.EnclosureOpening{
			Ref: fp.Ref, Component: fp.Component, Kind: "connector_access", Face: "top",
			CenterXMM: round2(fp.XMM), CenterYMM: round2(fp.YMM), CenterZMM: round2(bt + h/2),
			WidthMM: round2(w), HeightMM: round2(l), ClearanceMM: 1.0,
			Notes: "External header/connector access opening",
		}
	case "led":
		return &model.EnclosureOpening{
			Ref: fp.Ref, Component: fp.Component, Kind: "light_pipe", Face: "top",
			CenterXMM: round2(fp.XMM), CenterYMM: round2(fp.YMM), CenterZMM: round2(bt + h),
			WidthMM: 2.0, HeightMM: 2.0, ClearanceMM: 0.4,
			Notes: "Indicator LED light-pipe / viewing hole",
		}
	case "display":
		return &model.EnclosureOpening{
			Ref: fp.Ref, Component: fp.Component, Kind: "display_window", Face: "top",
			CenterXMM: round2(fp.XMM), CenterYMM: round2(fp.YMM), CenterZMM: round2(bt + h),
			WidthMM: round2(w), HeightMM: round2(l), ClearanceMM: 0.5,
			Notes: "Display viewing window",
		}
	case "sensor":
		return &model.EnclosureOpening{
			Ref: fp.Ref, Component: fp.Component, Kind: "sensor_aperture", Face: "top",
			CenterXMM: round2(fp.XMM), CenterYMM: round2(fp.YMM), CenterZMM: round2(bt + h),
			WidthMM: round2(w), HeightMM: round2(l), ClearanceMM: 0.5,
			Notes: "Sensor aperture opening",
		}
	case "switch":
		return &model.EnclosureOpening{
			Ref: fp.Ref, Component: fp.Component, Kind: "button_access", Face: "top",
			CenterXMM: round2(fp.XMM), CenterYMM: round2(fp.YMM), CenterZMM: round2(bt + h),
			WidthMM: round2(w), HeightMM: round2(l), ClearanceMM: 0.6,
			Notes: "Switch/button actuator access",
		}
	}
	return nil
}

// GenerateEnclosureGuide emits a deterministic Markdown enclosure design guide.
func GenerateEnclosureGuide(sum *model.MechanicalSummary) string {
	var b strings.Builder
	rev := sum.Revision
	if rev == "" {
		rev = "v0.1"
	}
	fmt.Fprintf(&b, "# Mechanical & Enclosure Guide: `%s` (%s)\n\n", sum.BoardName, rev)
	if sum.DesignDate != "" {
		fmt.Fprintf(&b, "- **Design Date:** `%s`\n", sum.DesignDate)
	}
	fmt.Fprintf(&b, "- **PCB Outline:** `%.2f × %.2f × %.2f mm` (origin `0,0,0` at bottom-left bottom face)\n", sum.BoardWidthMM, sum.BoardHeightMM, sum.BoardThickMM)
	fmt.Fprintf(&b, "- **Vertical Envelope:** `%.2f mm` below PCB + `%.2f mm` PCB + `%.2f mm` above PCB = **`%.2f mm` total**\n",
		sum.MaxBotDepthMM, sum.BoardThickMM, sum.MaxTopHeightMM, sum.TotalHeightMM)
	fmt.Fprintf(&b, "- **Drawing:** ![Mechanical Drawing](mechanical_drawing.svg)\n\n")

	if len(sum.MountingHoles) > 0 {
		b.WriteString("## Mounting Holes & Standoffs\n\n")
		b.WriteString("| Hole | Size | X (mm) | Y (mm) | Drill (mm) | Keepout Ø (mm) |\n")
		b.WriteString("| --- | --- | ---: | ---: | ---: | ---: |\n")
		for _, mh := range sum.MountingHoles {
			fmt.Fprintf(&b, "| `%s` | %s | %.2f | %.2f | %.2f | %.2f |\n", mh.Name, mh.Size, mh.XMM, mh.YMM, mh.DrillMM, mh.ClearanceMM)
		}
		b.WriteByte('\n')
	}

	if len(sum.Openings) > 0 {
		b.WriteString("## Enclosure Openings (Connectors, LEDs, Displays, Sensors)\n\n")
		b.WriteString("| Ref | Component | Kind | Face | Center (X, Y, Z mm) | Size (W × H mm) | Clearance (mm) | Notes |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | ---: | --- |\n")
		for _, op := range sum.Openings {
			fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | (%.2f, %.2f, %.2f) | %.2f × %.2f | %.2f | %s |\n",
				op.Ref, op.Component, op.Kind, op.Face, op.CenterXMM, op.CenterYMM, op.CenterZMM, op.WidthMM, op.HeightMM, op.ClearanceMM, op.Notes)
		}
		b.WriteByte('\n')
	}

	b.WriteString("## 3D STL Files (Millimeters, Z-Up)\n\n")
	b.WriteString("| File | Triangles | Purpose |\n")
	b.WriteString("| --- | ---: | --- |\n")
	for _, s := range sum.STLFiles {
		fmt.Fprintf(&b, "| `%s` | %d | %s |\n", s.Path, s.Triangles, s.Description)
	}
	b.WriteString("\nImport `*-openings.stl` as a negative/boolean-difference volume in OpenSCAD, FreeCAD, Fusion 360, or Blender to cut exact clearances for external connectors, LED light pipes, displays, and sensors.\n")
	return b.String()
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
