package fab

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

const maskExpansionMM = 0.05

// ExportAll writes deterministic RS-274X Gerbers, Excellon metric drill,
// JLCPCB-compatible CPL/BOM CSVs, and a manufacturing checklist under outDir.
func ExportAll(rb *model.RoutedBoard, drcDiags []diag.Diagnostic, outDir string) ([]diag.Artifact, error) {
	gerberDir := filepath.Join(outDir, "gerbers")
	fabDir := filepath.Join(outDir, "fab")
	if err := os.MkdirAll(gerberDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(fabDir, 0o755); err != nil {
		return nil, err
	}

	name := rb.Metadata.Name
	files := []struct {
		kind string
		path string
		body string
	}{
		{"gerber_f_cu", filepath.Join(gerberDir, name+"-F_Cu.gtl"), generateCopperGerber(rb, "F.Cu")},
		{"gerber_b_cu", filepath.Join(gerberDir, name+"-B_Cu.gbl"), generateCopperGerber(rb, "B.Cu")},
		{"gerber_f_mask", filepath.Join(gerberDir, name+"-F_Mask.gts"), generateMaskGerber(rb, "F.Cu")},
		{"gerber_b_mask", filepath.Join(gerberDir, name+"-B_Mask.gbs"), generateMaskGerber(rb, "B.Cu")},
		{"gerber_f_silks", filepath.Join(gerberDir, name+"-F_SilkS.gto"), generateSilkGerber(rb)},
		{"gerber_edge_cuts", filepath.Join(gerberDir, name+"-Edge_Cuts.gm1"), generateOutlineGerber(rb)},
		{"excellon_drill", filepath.Join(gerberDir, name+".drl"), generateExcellon(rb)},
		{"cpl_csv", filepath.Join(fabDir, "cpl.csv"), generateCPLCSV(rb)},
		{"fab_bom_csv", filepath.Join(fabDir, "bom.csv"), generateFabBOMCSV(rb)},
		{"fab_checklist", filepath.Join(fabDir, "checklist.md"), generateChecklist(rb, drcDiags)},
	}

	artifacts := make([]diag.Artifact, 0, len(files))
	for _, f := range files {
		if err := os.WriteFile(f.path, []byte(f.body), 0o644); err != nil {
			return nil, fmt.Errorf("write %s: %w", f.path, err)
		}
		artifacts = append(artifacts, diag.Artifact{Kind: f.kind, Path: f.path})
	}
	return artifacts, nil
}

// RS-274X integer coordinate formatting (4.6 metric: 1mm = 1,000,000 units).
func fmtGerberCoord(mm float64) string {
	return fmt.Sprintf("%d", int64(math.Round(mm*1e6)))
}

func gerberHeader(title string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "G04 robotfab v%s - %s*\n", model.Version, title)
	b.WriteString("%FSLAX46Y46*%\n")
	b.WriteString("%MOMM*%\n")
	b.WriteString("%LPD*%\n")
	b.WriteString("G01*\n")
	return b.String()
}

type apertureDef struct {
	key string
	def string // e.g., "C,0.600000" or "R,1.000000X1.500000"
}

type apertureTable struct {
	byKey map[string]int
	list  []apertureDef
}

func newApertureTable() *apertureTable {
	return &apertureTable{byKey: make(map[string]int)}
}

func (at *apertureTable) add(def string) int {
	if id, ok := at.byKey[def]; ok {
		return id
	}
	id := 10 + len(at.list)
	at.byKey[def] = id
	at.list = append(at.list, apertureDef{key: def, def: def})
	return id
}

func (at *apertureTable) write(b *strings.Builder) {
	for i, a := range at.list {
		fmt.Fprintf(b, "%%ADD%d%s*%%\n", 10+i, a.def)
	}
}

func generateCopperGerber(rb *model.RoutedBoard, layer string) string {
	at := newApertureTable()
	type flashOp struct {
		ap   int
		x, y float64
	}
	type drawOp struct {
		ap             int
		x1, y1, x2, y2 float64
	}
	var flashes []flashOp
	var draws []drawOp

	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if !p.ThroughHole && p.Layer != layer {
				continue
			}
			var def string
			if p.Shape == "round" {
				def = fmt.Sprintf("C,%.6f", math.Max(p.WidthMM, p.HeightMM))
			} else {
				def = fmt.Sprintf("R,%.6fX%.6f", p.WidthMM, p.HeightMM)
			}
			flashes = append(flashes, flashOp{ap: at.add(def), x: p.XMM, y: p.YMM})
		}
	}
	for _, v := range rb.Vias {
		def := fmt.Sprintf("C,%.6f", v.DiameterMM)
		flashes = append(flashes, flashOp{ap: at.add(def), x: v.XMM, y: v.YMM})
	}
	for _, t := range rb.Tracks {
		if t.Layer != layer {
			continue
		}
		def := fmt.Sprintf("C,%.6f", t.WidthMM)
		draws = append(draws, drawOp{ap: at.add(def), x1: t.X1MM, y1: t.Y1MM, x2: t.X2MM, y2: t.Y2MM})
	}

	var b strings.Builder
	b.WriteString(gerberHeader(rb.Metadata.Name + " " + layer))
	at.write(&b)

	// Emit cleared copper pour regions (RS-274X G36/G37 filled rectangles).
	for _, r := range rb.CopperPours {
		if r.Layer != layer {
			continue
		}
		b.WriteString("G36*\n")
		fmt.Fprintf(&b, "X%sY%sD02*\n", fmtGerberCoord(r.X1MM), fmtGerberCoord(r.Y1MM))
		fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(r.X2MM), fmtGerberCoord(r.Y1MM))
		fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(r.X2MM), fmtGerberCoord(r.Y2MM))
		fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(r.X1MM), fmtGerberCoord(r.Y2MM))
		fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(r.X1MM), fmtGerberCoord(r.Y1MM))
		b.WriteString("G37*\n")
	}

	curAP := -1
	for _, f := range flashes {
		if f.ap != curAP {
			fmt.Fprintf(&b, "D%d*\n", f.ap)
			curAP = f.ap
		}
		fmt.Fprintf(&b, "X%sY%sD03*\n", fmtGerberCoord(f.x), fmtGerberCoord(f.y))
	}
	for _, d := range draws {
		if d.ap != curAP {
			fmt.Fprintf(&b, "D%d*\n", d.ap)
			curAP = d.ap
		}
		fmt.Fprintf(&b, "X%sY%sD02*\n", fmtGerberCoord(d.x1), fmtGerberCoord(d.y1))
		fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(d.x2), fmtGerberCoord(d.y2))
	}
	b.WriteString("M02*\n")
	return b.String()
}

func generateMaskGerber(rb *model.RoutedBoard, layer string) string {
	at := newApertureTable()
	type flashOp struct {
		ap   int
		x, y float64
	}
	var flashes []flashOp
	exp := 2 * maskExpansionMM

	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if !p.ThroughHole && p.Layer != layer {
				continue
			}
			var def string
			if p.Shape == "round" {
				def = fmt.Sprintf("C,%.6f", math.Max(p.WidthMM, p.HeightMM)+exp)
			} else {
				def = fmt.Sprintf("R,%.6fX%.6f", p.WidthMM+exp, p.HeightMM+exp)
			}
			flashes = append(flashes, flashOp{ap: at.add(def), x: p.XMM, y: p.YMM})
		}
	}

	var b strings.Builder
	b.WriteString(gerberHeader(rb.Metadata.Name + " " + layer + " Mask"))
	at.write(&b)
	curAP := -1
	for _, f := range flashes {
		if f.ap != curAP {
			fmt.Fprintf(&b, "D%d*\n", f.ap)
			curAP = f.ap
		}
		fmt.Fprintf(&b, "X%sY%sD03*\n", fmtGerberCoord(f.x), fmtGerberCoord(f.y))
	}
	b.WriteString("M02*\n")
	return b.String()
}

func generateSilkGerber(rb *model.RoutedBoard) string {
	at := newApertureTable()
	lineAP := at.add("C,0.120000")
	hvAP := at.add("C,0.180000")
	dotAP := at.add("C,0.350000")

	var b strings.Builder
	b.WriteString(gerberHeader(rb.Metadata.Name + " F.SilkS"))
	at.write(&b)

	drawSeg := func(x1, y1, x2, y2 float64) {
		fmt.Fprintf(&b, "X%sY%sD02*\n", fmtGerberCoord(x1), fmtGerberCoord(y1))
		fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(x2), fmtGerberCoord(y2))
	}
	drawText := func(txt string, x, y, charH float64) {
		for _, s := range StrokeText(txt, x, y, charH) {
			drawSeg(s[0], s[1], s[2], s[3])
		}
	}

	fmt.Fprintf(&b, "D%d*\n", lineAP)
	// Board name, revision & deterministic design date on top silkscreen margin.
	headerTxt := rb.Metadata.Name
	if rb.Metadata.Revision != "" {
		headerTxt += " " + rb.Metadata.Revision
	}
	if rb.DesignDate != "" {
		headerTxt += " " + rb.DesignDate
	}
	charH := 1.0
	tw := StrokeTextWidth(headerTxt, charH)
	hx := (rb.Outline.Width - tw) / 2
	if hx < 7.0 {
		hx = 7.0
	}
	drawText(headerTxt, hx, rb.Outline.Height-2.2, charH)

	for _, fp := range rb.Footprints {
		if fp.Side != "top" {
			continue
		}
		x1 := fp.XMM - fp.CourtyardMM.Width/2
		x2 := fp.XMM + fp.CourtyardMM.Width/2
		y1 := fp.YMM - fp.CourtyardMM.Height/2
		y2 := fp.YMM + fp.CourtyardMM.Height/2
		drawSeg(x1, y1, x2, y1)
		drawSeg(x2, y1, x2, y2)
		drawSeg(x2, y2, x1, y2)
		drawSeg(x1, y2, x1, y1)

		// Component ref label above courtyard.
		drawText(fp.Ref, x1, y2+0.4, 0.8)

		// Orientation markings for polarized / directional components.
		switch fp.SymbolKind {
		case "capacitor_polarized":
			drawText("+", x1-1.1, y2-1.0, 0.9)
		case "diode", "led":
			drawSeg(x2+0.3, y1, x2+0.3, y2)
		}

		// Pin names next to external connector pins.
		if fp.Category == "connector" || fp.SymbolKind == "connector" {
			for _, p := range fp.Pads {
				lbl := fp.PinNames[p.Number]
				if lbl == "" {
					lbl = p.Net
				}
				if lbl == "" {
					continue
				}
				lx := p.XMM + p.WidthMM/2 + 0.5
				if fp.XMM > rb.Outline.Width/2 {
					lx = p.XMM - p.WidthMM/2 - StrokeTextWidth(lbl, 0.65) - 0.5
				}
				drawText(lbl, lx, p.YMM-0.32, 0.65)
			}
		}
	}

	// High-voltage separation fences & "HV" labels.
	if len(rb.HVIsolationBoxes) > 0 {
		fmt.Fprintf(&b, "D%d*\n", hvAP)
		for _, hv := range rb.HVIsolationBoxes {
			drawSeg(hv.X1MM, hv.Y1MM, hv.X2MM, hv.Y1MM)
			drawSeg(hv.X2MM, hv.Y1MM, hv.X2MM, hv.Y2MM)
			drawSeg(hv.X2MM, hv.Y2MM, hv.X1MM, hv.Y2MM)
			drawSeg(hv.X1MM, hv.Y2MM, hv.X1MM, hv.Y1MM)
			drawText(fmt.Sprintf("HV %.0fV", math.Abs(hv.VoltageV)), hv.X1MM+0.4, hv.Y2MM+0.4, 0.85)
		}
	}

	// Pin-1 indicator dots.
	fmt.Fprintf(&b, "D%d*\n", dotAP)
	for _, fp := range rb.Footprints {
		if fp.Side != "top" || len(fp.Pads) == 0 {
			continue
		}
		if fp.SymbolKind == "ic" || fp.SymbolKind == "connector" || fp.Category == "ic" || fp.Category == "connector" || fp.Category == "transistor" {
			dx := fp.XMM - fp.CourtyardMM.Width/2 + 0.3
			dy := fp.YMM + fp.CourtyardMM.Height/2 - 0.3
			fmt.Fprintf(&b, "X%sY%sD03*\n", fmtGerberCoord(dx), fmtGerberCoord(dy))
		}
	}
	b.WriteString("M02*\n")
	return b.String()
}

func generateOutlineGerber(rb *model.RoutedBoard) string {
	at := newApertureTable()
	edgeAP := at.add("C,0.100000")
	w, h := rb.Outline.Width, rb.Outline.Height

	var b strings.Builder
	b.WriteString(gerberHeader(rb.Metadata.Name + " Edge.Cuts"))
	at.write(&b)
	fmt.Fprintf(&b, "D%d*\n", edgeAP)
	fmt.Fprintf(&b, "X%sY%sD02*\n", fmtGerberCoord(0), fmtGerberCoord(0))
	fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(w), fmtGerberCoord(0))
	fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(w), fmtGerberCoord(h))
	fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(0), fmtGerberCoord(h))
	fmt.Fprintf(&b, "X%sY%sD01*\n", fmtGerberCoord(0), fmtGerberCoord(0))
	b.WriteString("M02*\n")
	return b.String()
}

func generateExcellon(rb *model.RoutedBoard) string {
	type hit struct {
		x, y float64
	}
	hitsByDrill := make(map[string][]hit)
	drillVal := make(map[string]float64)

	addHit := func(diam, x, y float64) {
		key := fmt.Sprintf("%.3f", diam)
		drillVal[key] = diam
		hitsByDrill[key] = append(hitsByDrill[key], hit{x: x, y: y})
	}

	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if p.ThroughHole && p.DrillMM != nil {
				addHit(*p.DrillMM, p.XMM, p.YMM)
			}
		}
	}
	for _, v := range rb.Vias {
		addHit(v.DrillMM, v.XMM, v.YMM)
	}
	for _, mh := range rb.MountingHoles {
		addHit(mh.DrillMM, mh.XMM, mh.YMM)
	}

	keys := make([]string, 0, len(hitsByDrill))
	for k := range hitsByDrill {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return drillVal[keys[i]] < drillVal[keys[j]]
	})

	var b strings.Builder
	b.WriteString("M48\n")
	fmt.Fprintf(&b, "; robotfab v%s drill file for %s\n", model.Version, rb.Metadata.Name)
	b.WriteString("METRIC,TZ\n")
	b.WriteString("FMAT,2\n")
	for i, k := range keys {
		fmt.Fprintf(&b, "T%dC%.3f\n", i+1, drillVal[k])
	}
	b.WriteString("%\n")
	b.WriteString("G90\n")
	b.WriteString("G05\n")
	for i, k := range keys {
		fmt.Fprintf(&b, "T%d\n", i+1)
		hits := hitsByDrill[k]
		sort.Slice(hits, func(a, c int) bool {
			if hits[a].x != hits[c].x {
				return hits[a].x < hits[c].x
			}
			return hits[a].y < hits[c].y
		})
		for _, h := range hits {
			fmt.Fprintf(&b, "X%.3fY%.3f\n", h.x, h.y)
		}
	}
	b.WriteString("M30\n")
	return b.String()
}

func generateCPLCSV(rb *model.RoutedBoard) string {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Designator", "Val", "Package", "Mid X", "Mid Y", "Rotation", "Layer"})
	for _, fp := range rb.Footprints {
		if fp.DNP {
			continue
		}
		_ = w.Write([]string{
			fp.Ref,
			fp.Value,
			fp.Footprint,
			fmt.Sprintf("%.4fmm", fp.XMM),
			fmt.Sprintf("%.4fmm", fp.YMM),
			fmt.Sprintf("%.1f", fp.RotationDeg),
			fp.Side,
		})
	}
	w.Flush()
	return buf.String()
}

func generateFabBOMCSV(rb *model.RoutedBoard) string {
	type key struct {
		val, fp, mpn string
	}
	groups := make(map[key][]string)
	for _, fp := range rb.Footprints {
		if fp.DNP {
			continue
		}
		k := key{val: fp.Value, fp: fp.Footprint, mpn: fp.MPN}
		groups[k] = append(groups[k], fp.Ref)
	}
	type row struct {
		comment, refs, fp, mpn string
		qty                    int
	}
	var rows []row
	for k, refs := range groups {
		sort.Strings(refs)
		rows = append(rows, row{
			comment: k.val,
			refs:    strings.Join(refs, " "),
			fp:      k.fp,
			mpn:     k.mpn,
			qty:     len(refs),
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].fp != rows[j].fp {
			return rows[i].fp < rows[j].fp
		}
		if rows[i].comment != rows[j].comment {
			return rows[i].comment < rows[j].comment
		}
		return rows[i].refs < rows[j].refs
	})

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Comment", "Designator", "Footprint", "MPN", "Quantity"})
	for _, r := range rows {
		_ = w.Write([]string{r.comment, r.refs, r.fp, r.mpn, fmt.Sprintf("%d", r.qty)})
	}
	w.Flush()
	return buf.String()
}

func generateChecklist(rb *model.RoutedBoard, drcDiags []diag.Diagnostic) string {
	errs, warns, _ := diag.Counts(drcDiags)
	pass := func(ok bool) string {
		if ok {
			return "PASS"
		}
		return "FAIL"
	}

	minAnnular := (rb.DesignRules.MinViaDiameterMM - rb.DesignRules.MinViaDrillMM) / 2
	name := rb.Metadata.Name

	var b strings.Builder
	fmt.Fprintf(&b, "# Manufacturing Checklist: `%s`\n\n", name)
	fmt.Fprintf(&b, "- **Board Size:** %.2f × %.2f mm (%d layers, %.1f mm thickness)\n", rb.Outline.Width, rb.Outline.Height, rb.Layers, rb.ThicknessMM)
	fmt.Fprintf(&b, "- **DRC Status:** **%s** (%d error(s), %d warning(s))\n", pass(errs == 0), errs, warns)
	fmt.Fprintf(&b, "- **Parts / Tracks / Vias:** %d footprints, %d segments (%.2f mm), %d vias\n", rb.Stats.FootprintCount, rb.Stats.TrackCount, rb.Stats.TotalTraceLengthMM, rb.Stats.ViaCount)
	fmt.Fprintf(&b, "- **Courtyard Utilization:** %.1f%%\n", rb.Stats.UtilizationPct)
	fmt.Fprintf(&b, "- **Tool Version:** `robotfab v%s`\n\n", model.Version)

	b.WriteString("## Standard 2-Layer DFM Compliance (JLCPCB-class baseline)\n\n")
	b.WriteString("| Check | Design Value | Fab Minimum | Status |\n")
	b.WriteString("| --- | ---: | ---: | --- |\n")
	fmt.Fprintf(&b, "| Min Trace Width | %.3f mm | 0.127 mm | **%s** |\n", rb.DesignRules.MinTraceMM, pass(rb.DesignRules.MinTraceMM >= 0.127-1e-6))
	fmt.Fprintf(&b, "| Min Clearance | %.3f mm | 0.127 mm | **%s** |\n", rb.DesignRules.MinClearanceMM, pass(rb.DesignRules.MinClearanceMM >= 0.127-1e-6))
	fmt.Fprintf(&b, "| Min Via Drill | %.3f mm | 0.300 mm | **%s** |\n", rb.DesignRules.MinViaDrillMM, pass(rb.DesignRules.MinViaDrillMM >= 0.300-1e-6))
	fmt.Fprintf(&b, "| Min Annular Ring | %.3f mm | 0.130 mm | **%s** |\n\n", minAnnular, pass(minAnnular >= 0.130-1e-6))

	b.WriteString("## Exported Files\n\n")
	for _, f := range []string{
		"gerbers/" + name + "-F_Cu.gtl",
		"gerbers/" + name + "-B_Cu.gbl",
		"gerbers/" + name + "-F_Mask.gts",
		"gerbers/" + name + "-B_Mask.gbs",
		"gerbers/" + name + "-F_SilkS.gto",
		"gerbers/" + name + "-Edge_Cuts.gm1",
		"gerbers/" + name + ".drl",
		"fab/cpl.csv",
		"fab/bom.csv",
	} {
		fmt.Fprintf(&b, "- `%s`\n", f)
	}
	return b.String()
}
