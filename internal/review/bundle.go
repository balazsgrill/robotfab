package review

import (
	"fmt"
	"html"
	"sort"
	"strings"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

// BundleInput contains all validated design artifacts required to emit a
// human-reviewable Markdown and HTML stage-gate bundle.
type BundleInput struct {
	Netlist      *model.CompiledNetlist
	Diagnostics  []diag.Diagnostic
	SchematicSVG string
	PinoutSVGs   map[string]string // component name -> SVG contents
	SimResult    *model.SimResult
	WaveformSVGs map[string]string // analysis id -> SVG contents
	Board        *model.RoutedBoard
	DRCDiags     []diag.Diagnostic
	PCBSVG       string
	PCBTopSVG    string
	PCBBottomSVG string
	MechSummary  *model.MechanicalSummary
	MechSVG      string
}

// GenerateMarkdown renders a deterministic Git-friendly Markdown review report.
func GenerateMarkdown(in BundleInput) string {
	nl := in.Netlist
	errs, warns, infos := diag.Counts(in.Diagnostics)
	status := "PASS"
	if errs > 0 {
		status = "FAIL"
	}

	rev := nl.Metadata.Revision
	if rev == "" {
		rev = "v0.1"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Design Review Bundle: `%s` (%s)\n\n", nl.Metadata.Name, rev)
	if nl.Metadata.Description != "" {
		fmt.Fprintf(&b, "%s\n\n", nl.Metadata.Description)
	}
	fmt.Fprintf(&b, "- **ERC Status:** **%s** (%d error(s), %d warning(s), %d info)\n", status, errs, warns, infos)
	fmt.Fprintf(&b, "- **Components:** %d\n", len(nl.Instances))
	fmt.Fprintf(&b, "- **Nets:** %d\n", len(nl.Nets))
	fmt.Fprintf(&b, "- **Tool Version:** `robotfab v%s`\n\n", model.Version)

	b.WriteString("## Schematic\n\n")
	b.WriteString("![Schematic](schematic.svg)\n\n")

	b.WriteString("## ERC Diagnostics\n\n")
	if len(in.Diagnostics) == 0 {
		b.WriteString("All ERC checks passed (0 errors, 0 warnings).\n\n")
	} else {
		b.WriteString("| Severity | Code | Location | Message |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for _, d := range in.Diagnostics {
			loc := formatLocation(d.Location)
			fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n", d.Severity, d.Code, escapeMD(loc), escapeMD(d.Message))
		}
		b.WriteByte('\n')
	}

	b.WriteString("## Preliminary BOM\n\n")
	b.WriteString("| Designators | Qty | Component | Value | Footprint | MPN | DNP |\n")
	b.WriteString("| --- | ---: | --- | --- | --- | --- | --- |\n")
	for _, e := range nl.BOM {
		dnp := "No"
		if e.DNP {
			dnp = "Yes"
		}
		fmt.Fprintf(&b, "| %s | %d | `%s` | %s | `%s` | %s | %s |\n",
			strings.Join(e.Refs, ", "), e.Quantity, e.Component, escapeMD(e.Value), e.Footprint, escapeMD(e.MPN), dnp)
	}
	b.WriteByte('\n')

	// FR-6: Design rationale & traceability table.
	rationales := collectRationales(nl)
	if len(rationales) > 0 {
		b.WriteString("## Design Rationale & Traceability\n\n")
		b.WriteString("| Kind | Item | Rationale |\n")
		b.WriteString("| --- | --- | --- |\n")
		for _, r := range rationales {
			fmt.Fprintf(&b, "| %s | `%s` | %s |\n", r.kind, r.item, escapeMD(r.text))
		}
		b.WriteByte('\n')
	}

	if len(nl.Assertions) > 0 {
		b.WriteString("## Verification Assertions (Stage 3 Targets)\n\n")
		b.WriteString("| ID | Net | Metric | Bounds | Description |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, a := range nl.Assertions {
			fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | %s | %s |\n",
				a.ID, a.Net, a.Metric, formatAssertionBounds(a), escapeMD(a.Description))
		}
		b.WriteByte('\n')
	}

	if in.SimResult != nil {
		simStatus := "PASS"
		if !in.SimResult.Passed {
			simStatus = "FAIL"
		}
		b.WriteString("## Circuit Verification (SPICE Simulation)\n\n")
		fmt.Fprintf(&b, "- **Simulator:** `%s`\n", in.SimResult.Simulator)
		fmt.Fprintf(&b, "- **Testbench:** `%s`\n", in.SimResult.Testbench.Name)
		fmt.Fprintf(&b, "- **Status:** **%s**\n\n", simStatus)

		if len(in.SimResult.Checks) > 0 {
			b.WriteString("| Check ID | Analysis | Probe | Metric | Measured | Bounds | Margin | Status |\n")
			b.WriteString("| --- | --- | --- | --- | ---: | --- | ---: | --- |\n")
			for _, c := range in.SimResult.Checks {
				st := "PASS"
				if !c.Passed {
					st = "FAIL"
				}
				fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | `%s` | %g %s | %s | %+g %s | **%s** |\n",
					c.ID, c.Analysis, c.Probe, c.Metric, c.Measured, c.Unit, formatCheckBounds(c), c.Margin, c.Unit, st)
			}
			b.WriteByte('\n')
		}

		for _, id := range sortedKeys(in.WaveformSVGs) {
			fmt.Fprintf(&b, "### Waveform: `%s`\n\n![Waveform %s](waveforms/%s.svg)\n\n", id, id, id)
		}
	}

	if in.Board != nil {
		drcErrs, drcWarns, drcInfos := diag.Counts(in.DRCDiags)
		drcStatus := "PASS"
		if drcErrs > 0 {
			drcStatus = "FAIL"
		}
		b.WriteString("## PCB Layout & DRC\n\n")
		fmt.Fprintf(&b, "- **Board:** `%.1f × %.1f mm` (%d layers, %.1f mm)\n", in.Board.Outline.Width, in.Board.Outline.Height, in.Board.Layers, in.Board.ThicknessMM)
		fmt.Fprintf(&b, "- **DRC Status:** **%s** (%d error(s), %d warning(s), %d info)\n", drcStatus, drcErrs, drcWarns, drcInfos)
		fmt.Fprintf(&b, "- **Routing:** %d track segments (%.2f mm total), %d vias, %.1f%% utilization\n\n",
			in.Board.Stats.TrackCount, in.Board.Stats.TotalTraceLengthMM, in.Board.Stats.ViaCount, in.Board.Stats.UtilizationPct)

		if len(in.DRCDiags) == 0 {
			b.WriteString("All DRC checks passed (0 errors, 0 warnings).\n\n")
		} else {
			b.WriteString("| Severity | Code | Location | Message |\n")
			b.WriteString("| --- | --- | --- | --- |\n")
			for _, d := range in.DRCDiags {
				fmt.Fprintf(&b, "| %s | `%s` | %s | %s |\n", d.Severity, d.Code, escapeMD(formatLocation(d.Location)), escapeMD(d.Message))
			}
			b.WriteByte('\n')
		}

		if in.PCBSVG != "" {
			b.WriteString("### PCB Composite\n\n![PCB Composite](pcb/pcb.svg)\n\n")
		}
		if in.PCBTopSVG != "" {
			b.WriteString("### PCB Top Layer (`F.Cu`)\n\n![PCB Top](pcb/pcb_f_cu.svg)\n\n")
		}
		if in.PCBBottomSVG != "" {
			b.WriteString("### PCB Bottom Layer (`B.Cu`)\n\n![PCB Bottom](pcb/pcb_b_cu.svg)\n\n")
		}
	}

	if in.MechSummary != nil {
		ms := in.MechSummary
		b.WriteString("## Mechanical & Enclosure Documentation\n\n")
		fmt.Fprintf(&b, "- **PCB Envelope:** `%.2f × %.2f × %.2f mm` (`%.2f mm` total Z-height)\n", ms.BoardWidthMM, ms.BoardHeightMM, ms.BoardThickMM, ms.TotalHeightMM)
		fmt.Fprintf(&b, "- **Mounting Holes:** %d\n", len(ms.MountingHoles))
		fmt.Fprintf(&b, "- **Enclosure Openings:** %d\n\n", len(ms.Openings))
		if in.MechSVG != "" {
			b.WriteString("![Mechanical Drawing](mech/mechanical_drawing.svg)\n\n")
		}
		if len(ms.Openings) > 0 {
			b.WriteString("| Ref | Kind | Face | Center (X, Y, Z mm) | Size (mm) | Clearance (mm) |\n")
			b.WriteString("| --- | --- | --- | --- | --- | ---: |\n")
			for _, op := range ms.Openings {
				fmt.Fprintf(&b, "| `%s` | %s | %s | (%.2f, %.2f, %.2f) | %.2f × %.2f | %.2f |\n",
					op.Ref, op.Kind, op.Face, op.CenterXMM, op.CenterYMM, op.CenterZMM, op.WidthMM, op.HeightMM, op.ClearanceMM)
			}
			b.WriteByte('\n')
		}
		if len(ms.STLFiles) > 0 {
			b.WriteString("### 3D STL Files\n\n")
			for _, s := range ms.STLFiles {
				fmt.Fprintf(&b, "- `%s` (%d tris) — %s\n", s.Path, s.Triangles, s.Description)
			}
			b.WriteByte('\n')
		}
	}

	if len(in.PinoutSVGs) > 0 {
		b.WriteString("## Component Pinouts\n\n")
		names := sortedKeys(in.PinoutSVGs)
		for _, name := range names {
			fmt.Fprintf(&b, "- [%s](pinouts/%s.svg)\n", name, name)
		}
		b.WriteByte('\n')
	}

	return b.String()
}

// GenerateHTML renders a single self-contained HTML5 review dashboard with
// inline CSS and inline SVGs (zero external assets, zero timestamps).
func GenerateHTML(in BundleInput) string {
	nl := in.Netlist
	errs, warns, infos := diag.Counts(in.Diagnostics)
	badgeText := fmt.Sprintf("PASS (%dE / %dW / %dI)", errs, warns, infos)
	badgeClass := "badge-pass"
	if errs > 0 {
		badgeText = fmt.Sprintf("FAIL (%dE / %dW / %dI)", errs, warns, infos)
		badgeClass = "badge-fail"
	} else if warns > 0 {
		badgeClass = "badge-warn"
	}

	rev := nl.Metadata.Revision
	if rev == "" {
		rev = "v0.1"
	}

	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>%s (%s) — robotfab Review</title>\n", html.EscapeString(nl.Metadata.Name), html.EscapeString(rev))
	b.WriteString(`<style>
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; margin: 0; padding: 24px; background: #F1F5F9; color: #0F172A; line-height: 1.5; }
.container { max-width: 1440px; margin: 0 auto; }
header { background: #FFFFFF; border: 1px solid #CBD5E1; border-radius: 10px; padding: 20px 24px; margin-bottom: 20px; display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; }
h1 { margin: 0; font-size: 1.5rem; }
h2 { margin: 0 0 12px; font-size: 1.15rem; color: #1E293B; }
.sub { color: #475569; margin: 4px 0 0; font-size: 0.92rem; }
.badge { display: inline-block; padding: 6px 14px; border-radius: 999px; font-weight: 700; font-size: 0.85rem; }
.badge-pass { background: #DCFCE7; color: #166534; }
.badge-warn { background: #FEF3C7; color: #92400E; }
.badge-fail { background: #FEE2E2; color: #991B1B; }
section { background: #FFFFFF; border: 1px solid #CBD5E1; border-radius: 10px; padding: 20px 24px; margin-bottom: 20px; }
.svg-wrap { overflow-x: auto; border: 1px solid #E2E8F0; border-radius: 6px; padding: 8px; background: #FFFFFF; }
.svg-wrap svg { max-width: 100%; height: auto; display: block; margin: 0 auto; }
.svg-wrap.svg-full svg { max-width: none; }
.sec-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: 12px; }
.sec-head h2 { margin: 0; }
.zoom-btn { background: #F8FAFC; border: 1px solid #CBD5E1; border-radius: 6px; padding: 4px 10px; font-size: 0.82rem; font-weight: 600; color: #334155; cursor: pointer; }
.zoom-btn:hover { background: #E2E8F0; }
table { width: 100%; border-collapse: collapse; font-size: 0.9rem; }
th, td { text-align: left; padding: 8px 10px; border-bottom: 1px solid #E2E8F0; vertical-align: top; }
th { background: #F8FAFC; font-weight: 600; color: #334155; }
code { background: #F1F5F9; padding: 1px 5px; border-radius: 4px; font-size: 0.85em; }
.pinout-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(380px, 1fr)); gap: 16px; }
footer { text-align: center; color: #64748B; font-size: 0.82rem; margin-top: 12px; }
</style>
</head>
<body>
<div class="container">
`)

	fmt.Fprintf(&b, "<header><div><h1>%s <span style=\"color:#64748B;font-weight:400\">(%s)</span></h1>", html.EscapeString(nl.Metadata.Name), html.EscapeString(rev))
	if nl.Metadata.Description != "" {
		fmt.Fprintf(&b, "<p class=\"sub\">%s</p>", html.EscapeString(nl.Metadata.Description))
	}
	fmt.Fprintf(&b, "</div><div><span class=\"badge %s\">ERC: %s</span></div></header>\n", badgeClass, html.EscapeString(badgeText))

	b.WriteString(`<section><div class="sec-head"><h2>Schematic</h2><button type="button" class="zoom-btn" onclick="var w=this.closest('section').querySelector('.svg-wrap');w.classList.toggle('svg-full');this.textContent=w.classList.contains('svg-full')?'Fit Width':'Toggle 100% Zoom';">Toggle 100% Zoom</button></div><div class="svg-wrap">`)
	b.WriteString(in.SchematicSVG)
	b.WriteString("</div></section>\n")

	b.WriteString("<section><h2>ERC Diagnostics</h2>")
	if len(in.Diagnostics) == 0 {
		b.WriteString("<p>All ERC checks passed (0 errors, 0 warnings).</p>")
	} else {
		b.WriteString("<table><thead><tr><th>Severity</th><th>Code</th><th>Location</th><th>Message</th></tr></thead><tbody>")
		for _, d := range in.Diagnostics {
			fmt.Fprintf(&b, "<tr><td>%s</td><td><code>%s</code></td><td>%s</td><td>%s</td></tr>",
				html.EscapeString(string(d.Severity)), html.EscapeString(d.Code), html.EscapeString(formatLocation(d.Location)), html.EscapeString(d.Message))
		}
		b.WriteString("</tbody></table>")
	}
	b.WriteString("</section>\n")

	b.WriteString("<section><h2>Preliminary BOM</h2><table><thead><tr><th>Designators</th><th>Qty</th><th>Component</th><th>Value</th><th>Footprint</th><th>MPN</th><th>DNP</th></tr></thead><tbody>")
	for _, e := range nl.BOM {
		dnp := "No"
		if e.DNP {
			dnp = "Yes"
		}
		fmt.Fprintf(&b, "<tr><td>%s</td><td>%d</td><td><code>%s</code></td><td>%s</td><td><code>%s</code></td><td>%s</td><td>%s</td></tr>",
			html.EscapeString(strings.Join(e.Refs, ", ")), e.Quantity, html.EscapeString(e.Component),
			html.EscapeString(e.Value), html.EscapeString(e.Footprint), html.EscapeString(e.MPN), dnp)
	}
	b.WriteString("</tbody></table></section>\n")

	if rationales := collectRationales(nl); len(rationales) > 0 {
		b.WriteString("<section><h2>Design Rationale &amp; Traceability</h2><table><thead><tr><th>Kind</th><th>Item</th><th>Rationale</th></tr></thead><tbody>")
		for _, r := range rationales {
			fmt.Fprintf(&b, "<tr><td>%s</td><td><code>%s</code></td><td>%s</td></tr>",
				html.EscapeString(r.kind), html.EscapeString(r.item), html.EscapeString(r.text))
		}
		b.WriteString("</tbody></table></section>\n")
	}

	if len(nl.Assertions) > 0 {
		b.WriteString("<section><h2>Verification Assertions (Stage 3 Targets)</h2><table><thead><tr><th>ID</th><th>Net</th><th>Metric</th><th>Bounds</th><th>Description</th></tr></thead><tbody>")
		for _, a := range nl.Assertions {
			fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td><code>%s</code></td><td><code>%s</code></td><td>%s</td><td>%s</td></tr>",
				html.EscapeString(a.ID), html.EscapeString(a.Net), html.EscapeString(a.Metric),
				html.EscapeString(formatAssertionBounds(a)), html.EscapeString(a.Description))
		}
		b.WriteString("</tbody></table></section>\n")
	}

	if in.SimResult != nil {
		simBadge := "PASS"
		simClass := "badge-pass"
		if !in.SimResult.Passed {
			simBadge = "FAIL"
			simClass = "badge-fail"
		}
		fmt.Fprintf(&b, "<section><h2>Circuit Verification (SPICE Simulation) <span class=\"badge %s\" style=\"margin-left:8px;font-size:0.75rem;padding:3px 10px\">%s</span></h2>", simClass, simBadge)
		fmt.Fprintf(&b, "<p class=\"sub\" style=\"margin-bottom:12px\">Simulator: <code>%s</code>  |  Testbench: <code>%s</code></p>", html.EscapeString(in.SimResult.Simulator), html.EscapeString(in.SimResult.Testbench.Name))

		if len(in.SimResult.Checks) > 0 {
			b.WriteString("<table><thead><tr><th>Check ID</th><th>Analysis</th><th>Probe</th><th>Metric</th><th>Measured</th><th>Bounds</th><th>Margin</th><th>Status</th></tr></thead><tbody>")
			for _, c := range in.SimResult.Checks {
				st := `<span class="badge badge-pass" style="padding:2px 8px;font-size:0.75rem">PASS</span>`
				if !c.Passed {
					st = `<span class="badge badge-fail" style="padding:2px 8px;font-size:0.75rem">FAIL</span>`
				}
				fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td><code>%s</code></td><td><code>%s</code></td><td><code>%s</code></td><td>%g %s</td><td>%s</td><td>%+g %s</td><td>%s</td></tr>",
					html.EscapeString(c.ID), html.EscapeString(c.Analysis), html.EscapeString(c.Probe), html.EscapeString(c.Metric),
					c.Measured, html.EscapeString(c.Unit), html.EscapeString(formatCheckBounds(c)), c.Margin, html.EscapeString(c.Unit), st)
			}
			b.WriteString("</tbody></table>")
		}
		for _, id := range sortedKeys(in.WaveformSVGs) {
			b.WriteString(`<div class="svg-wrap" style="margin-top:14px">`)
			b.WriteString(in.WaveformSVGs[id])
			b.WriteString(`</div>`)
		}
		b.WriteString("</section>\n")
	}

	if in.Board != nil {
		drcErrs, drcWarns, drcInfos := diag.Counts(in.DRCDiags)
		drcBadge := fmt.Sprintf("PASS (%dE / %dW / %dI)", drcErrs, drcWarns, drcInfos)
		drcClass := "badge-pass"
		if drcErrs > 0 {
			drcBadge = fmt.Sprintf("FAIL (%dE / %dW / %dI)", drcErrs, drcWarns, drcInfos)
			drcClass = "badge-fail"
		} else if drcWarns > 0 {
			drcClass = "badge-warn"
		}
		fmt.Fprintf(&b, "<section><h2>PCB Layout &amp; DRC <span class=\"badge %s\" style=\"margin-left:8px;font-size:0.75rem;padding:3px 10px\">%s</span></h2>", drcClass, html.EscapeString(drcBadge))
		fmt.Fprintf(&b, "<p class=\"sub\" style=\"margin-bottom:12px\">%.1f × %.1f mm (%d layers, %.1f mm)  |  %d tracks (%.2f mm)  |  %d vias  |  %.1f%% utilization</p>",
			in.Board.Outline.Width, in.Board.Outline.Height, in.Board.Layers, in.Board.ThicknessMM,
			in.Board.Stats.TrackCount, in.Board.Stats.TotalTraceLengthMM, in.Board.Stats.ViaCount, in.Board.Stats.UtilizationPct)

		if len(in.DRCDiags) == 0 {
			b.WriteString("<p>All DRC checks passed (0 errors, 0 warnings).</p>")
		} else {
			b.WriteString("<table><thead><tr><th>Severity</th><th>Code</th><th>Location</th><th>Message</th></tr></thead><tbody>")
			for _, d := range in.DRCDiags {
				fmt.Fprintf(&b, "<tr><td>%s</td><td><code>%s</code></td><td>%s</td><td>%s</td></tr>",
					html.EscapeString(string(d.Severity)), html.EscapeString(d.Code), html.EscapeString(formatLocation(d.Location)), html.EscapeString(d.Message))
			}
			b.WriteString("</tbody></table>")
		}
		if in.PCBSVG != "" {
			b.WriteString(`<div class="svg-wrap" style="margin-top:14px">`)
			b.WriteString(in.PCBSVG)
			b.WriteString(`</div>`)
		}
		if in.PCBTopSVG != "" || in.PCBBottomSVG != "" {
			b.WriteString(`<div class="pinout-grid" style="margin-top:14px">`)
			if in.PCBTopSVG != "" {
				b.WriteString(`<div class="svg-wrap">` + in.PCBTopSVG + `</div>`)
			}
			if in.PCBBottomSVG != "" {
				b.WriteString(`<div class="svg-wrap">` + in.PCBBottomSVG + `</div>`)
			}
			b.WriteString(`</div>`)
		}
		b.WriteString("</section>\n")
	}

	if in.MechSummary != nil {
		ms := in.MechSummary
		b.WriteString("<section><h2>Mechanical &amp; Enclosure Documentation</h2>")
		fmt.Fprintf(&b, "<p class=\"sub\" style=\"margin-bottom:12px\">PCB: %.2f × %.2f × %.2f mm  |  Total Z-height: %.2f mm  |  %d mounting hole(s)  |  %d enclosure opening(s)</p>",
			ms.BoardWidthMM, ms.BoardHeightMM, ms.BoardThickMM, ms.TotalHeightMM, len(ms.MountingHoles), len(ms.Openings))
		if in.MechSVG != "" {
			b.WriteString(`<div class="svg-wrap" style="margin-bottom:14px">` + in.MechSVG + `</div>`)
		}
		if len(ms.Openings) > 0 {
			b.WriteString("<table><thead><tr><th>Ref</th><th>Kind</th><th>Face</th><th>Center (X, Y, Z mm)</th><th>Size (mm)</th><th>Clearance (mm)</th></tr></thead><tbody>")
			for _, op := range ms.Openings {
				fmt.Fprintf(&b, "<tr><td><code>%s</code></td><td>%s</td><td>%s</td><td>(%.2f, %.2f, %.2f)</td><td>%.2f × %.2f</td><td>%.2f</td></tr>",
					html.EscapeString(op.Ref), html.EscapeString(op.Kind), html.EscapeString(op.Face),
					op.CenterXMM, op.CenterYMM, op.CenterZMM, op.WidthMM, op.HeightMM, op.ClearanceMM)
			}
			b.WriteString("</tbody></table>")
		}
		if len(ms.STLFiles) > 0 {
			b.WriteString("<h3 style=\"margin:14px 0 6px;font-size:0.95rem\">3D STL Files</h3><ul>")
			for _, s := range ms.STLFiles {
				fmt.Fprintf(&b, "<li><code>%s</code> (%d tris) — %s</li>", html.EscapeString(s.Path), s.Triangles, html.EscapeString(s.Description))
			}
			b.WriteString("</ul>")
		}
		b.WriteString("</section>\n")
	}

	if len(in.PinoutSVGs) > 0 {
		b.WriteString("<section><h2>Component Pinouts</h2><div class=\"pinout-grid\">")
		for _, name := range sortedKeys(in.PinoutSVGs) {
			b.WriteString("<div class=\"svg-wrap\">")
			b.WriteString(in.PinoutSVGs[name])
			b.WriteString("</div>")
		}
		b.WriteString("</div></section>\n")
	}

	fmt.Fprintf(&b, "<footer>Generated by robotfab v%s  |  %d components  |  %d nets</footer>\n", model.Version, len(nl.Instances), len(nl.Nets))
	b.WriteString("</div>\n</body>\n</html>\n")
	return b.String()
}

type rationaleEntry struct {
	kind string
	item string
	text string
}

func collectRationales(nl *model.CompiledNetlist) []rationaleEntry {
	var out []rationaleEntry
	for _, r := range nl.PowerRails {
		if strings.TrimSpace(r.Rationale) != "" {
			out = append(out, rationaleEntry{kind: "Power Rail", item: r.Net, text: r.Rationale})
		}
	}
	for _, c := range nl.Instances {
		if strings.TrimSpace(c.Rationale) != "" {
			out = append(out, rationaleEntry{kind: "Component", item: c.Ref, text: c.Rationale})
		}
	}
	for _, n := range nl.Nets {
		if strings.TrimSpace(n.Rationale) != "" {
			out = append(out, rationaleEntry{kind: "Net", item: n.Name, text: n.Rationale})
		}
	}
	return out
}

func formatLocation(loc diag.Location) string {
	var parts []string
	if loc.Component != "" {
		if loc.Pin != "" {
			parts = append(parts, loc.Component+"."+loc.Pin)
		} else {
			parts = append(parts, loc.Component)
		}
	}
	if loc.Net != "" {
		parts = append(parts, "net:"+loc.Net)
	}
	if loc.Field != "" {
		parts = append(parts, loc.Field)
	}
	if len(parts) == 0 {
		return loc.File
	}
	return strings.Join(parts, " ")
}

func formatCheckBounds(c model.CheckResult) string {
	switch {
	case c.Min != nil && c.Max != nil:
		return fmt.Sprintf("%g – %g %s", *c.Min, *c.Max, c.Unit)
	case c.Min != nil:
		return fmt.Sprintf("≥ %g %s", *c.Min, c.Unit)
	case c.Max != nil:
		return fmt.Sprintf("≤ %g %s", *c.Max, c.Unit)
	default:
		return "—"
	}
}

func formatAssertionBounds(a model.AssertionSpec) string {
	unit := a.Unit
	switch {
	case a.Min != nil && a.Max != nil:
		return fmt.Sprintf("%g – %g %s", *a.Min, *a.Max, unit)
	case a.Target != nil:
		return fmt.Sprintf("target %g %s", *a.Target, unit)
	case a.Min != nil:
		return fmt.Sprintf("≥ %g %s", *a.Min, unit)
	case a.Max != nil:
		return fmt.Sprintf("≤ %g %s", *a.Max, unit)
	default:
		return "—"
	}
}

func escapeMD(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
