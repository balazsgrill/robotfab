package render

import (
	"fmt"
	"html"
	"math"
	"strings"

	"github.com/robotfab/robotfab/internal/model"
)

var tracePalette = []string{"#2563EB", "#DC2626", "#16A34A", "#9333EA", "#EA580C", "#0D9488"}

// RenderWaveformSVG renders a deterministic, multi-subplot SVG waveform plot
// separating voltage and current traces onto independent y-axes, with dashed
// assertion limit lines where checks apply.
func RenderWaveformSVG(ws *model.WaveformSeries, checks []model.CheckResult) string {
	if ws == nil || len(ws.X) == 0 || len(ws.Traces) == 0 {
		return `<svg xmlns="http://www.w3.org/2000/svg" width="600" height="120"><text x="20" y="64" font-family="monospace" font-size="13" fill="#475569">No waveform data</text></svg>` + "\n"
	}

	var voltageTraces, currentTraces []model.Trace
	for _, tr := range ws.Traces {
		if tr.Kind == "current" {
			currentTraces = append(currentTraces, tr)
		} else {
			voltageTraces = append(voltageTraces, tr)
		}
	}

	type subplot struct {
		title  string
		kind   string
		unit   string
		scale  float64
		traces []model.Trace
	}
	var subplots []subplot
	if len(voltageTraces) > 0 {
		subplots = append(subplots, subplot{
			title:  "Voltage Traces",
			kind:   "voltage",
			unit:   "V",
			scale:  1.0,
			traces: voltageTraces,
		})
	}
	if len(currentTraces) > 0 {
		maxAbs := 0.0
		for _, tr := range currentTraces {
			for _, v := range tr.Values {
				if math.Abs(v) > maxAbs {
					maxAbs = math.Abs(v)
				}
			}
		}
		unit, scale := "A", 1.0
		if maxAbs < 1.0 {
			unit, scale = "mA", 1e3
		}
		subplots = append(subplots, subplot{
			title:  "Current Traces",
			kind:   "current",
			unit:   unit,
			scale:  scale,
			traces: currentTraces,
		})
	}

	// Determine X axis scaling (s -> ms / us when appropriate).
	xMin, xMax := ws.X[0], ws.X[len(ws.X)-1]
	for _, xv := range ws.X[1:] {
		if xv < xMin {
			xMin = xv
		}
		if xv > xMax {
			xMax = xv
		}
	}
	xUnit := ws.XUnit
	xScale := 1.0
	if ws.XUnit == "s" {
		span := xMax - xMin
		switch {
		case span > 0 && span < 1e-3:
			xUnit, xScale = "us", 1e6
		case span > 0 && span < 1.0:
			xUnit, xScale = "ms", 1e3
		}
	}
	xAxisLabel := ws.XLabel
	if xUnit != "" {
		xAxisLabel = fmt.Sprintf("%s (%s)", ws.XLabel, xUnit)
	}

	const (
		width    = 860
		padLeft  = 78
		padRight = 32
		headerH  = 54
		plotH    = 210
		plotGap  = 58
		footerH  = 42
	)
	plotW := width - padLeft - padRight
	totalH := headerH + len(subplots)*plotH + (len(subplots)-1)*plotGap + footerH

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace">`, width, totalH, width, totalH)
	b.WriteByte('\n')
	b.WriteString(`<rect x="0" y="0" width="100%" height="100%" fill="#FFFFFF"/>`)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<rect x="10" y="10" width="%d" height="%d" rx="8" fill="#F8FAFC" stroke="#CBD5E1" stroke-width="1.2"/>`, width-20, totalH-20)
	b.WriteByte('\n')
	fmt.Fprintf(&b, `<text x="26" y="34" font-size="15" font-weight="700" fill="#0F172A">Simulation Waveforms: %s (%s)</text>`, html.EscapeString(ws.AnalysisID), html.EscapeString(strings.ToUpper(ws.AnalysisType)))
	b.WriteByte('\n')

	colorIdx := 0
	for si, sp := range subplots {
		py := headerH + si*(plotH+plotGap)

		// Compute y-bounds including any matching check bounds (min/max).
		yMin := math.Inf(1)
		yMax := math.Inf(-1)
		for _, tr := range sp.traces {
			for _, v := range tr.Values {
				sv := v * sp.scale
				if sv < yMin {
					yMin = sv
				}
				if sv > yMax {
					yMax = sv
				}
			}
		}

		// Collect applicable check limit lines.
		type limitLine struct {
			val   float64
			label string
		}
		var limits []limitLine
		probeSet := make(map[string]bool, len(sp.traces))
		for _, tr := range sp.traces {
			probeSet[tr.Name] = true
		}
		for _, c := range checks {
			if c.Analysis != ws.AnalysisID || !probeSet[c.Probe] {
				continue
			}
			if c.Metric != "dc" && c.Metric != "final" && c.Metric != "steady_mean" && c.Metric != "mean" && c.Metric != "min" && c.Metric != "max" {
				continue
			}
			mult := unitScaleFactor(c.Unit, sp.unit)
			if mult == 0 {
				continue
			}
			if c.Min != nil {
				lv := *c.Min * mult
				limits = append(limits, limitLine{val: lv, label: fmt.Sprintf("%s min", c.ID)})
				if lv < yMin {
					yMin = lv
				}
				if lv > yMax {
					yMax = lv
				}
			}
			if c.Max != nil {
				lv := *c.Max * mult
				limits = append(limits, limitLine{val: lv, label: fmt.Sprintf("%s max", c.ID)})
				if lv < yMin {
					yMin = lv
				}
				if lv > yMax {
					yMax = lv
				}
			}
		}

		if math.IsInf(yMin, 1) || math.IsInf(yMax, -1) {
			yMin, yMax = 0, 1
		}
		if math.Abs(yMax-yMin) < 1e-9 {
			yMin -= 0.5
			yMax += 0.5
		} else {
			pad := (yMax - yMin) * 0.1
			yMin -= pad
			yMax += pad
		}

		// Subplot background & frame.
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="11.5" font-weight="700" fill="#334155">%s (%s)</text>`, padLeft, py-8, html.EscapeString(sp.title), html.EscapeString(sp.unit))
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="%d" fill="#FFFFFF" stroke="#94A3B8" stroke-width="1"/>`, padLeft, py, plotW, plotH)
		b.WriteByte('\n')

		// Horizontal grid lines (5 ticks).
		const ticks = 4
		for ti := 0; ti <= ticks; ti++ {
			frac := float64(ti) / float64(ticks)
			yv := yMax - frac*(yMax-yMin)
			yy := float64(py) + frac*float64(plotH)
			fmt.Fprintf(&b, `<line x1="%d" y1="%.1f" x2="%d" y2="%.1f" stroke="#E2E8F0" stroke-width="1"/>`, padLeft, yy, padLeft+plotW, yy)
			fmt.Fprintf(&b, `<text x="%d" y="%.1f" text-anchor="end" font-size="10" fill="#475569">%.3g</text>`, padLeft-8, yy+3.5, yv)
			b.WriteByte('\n')
		}

		// Vertical grid lines (6 ticks).
		const xTicks = 5
		for ti := 0; ti <= xTicks; ti++ {
			frac := float64(ti) / float64(xTicks)
			xv := (xMin + frac*(xMax-xMin)) * xScale
			xx := float64(padLeft) + frac*float64(plotW)
			fmt.Fprintf(&b, `<line x1="%.1f" y1="%d" x2="%.1f" y2="%d" stroke="#E2E8F0" stroke-width="1"/>`, xx, py, xx, py+plotH)
			fmt.Fprintf(&b, `<text x="%.1f" y="%d" text-anchor="middle" font-size="10" fill="#475569">%.3g</text>`, xx, py+plotH+15, xv)
			b.WriteByte('\n')
		}

		xSpan := xMax - xMin
		if xSpan <= 0 {
			xSpan = 1
		}
		ySpan := yMax - yMin

		// Draw dashed check limit lines.
		for _, lim := range limits {
			ly := float64(py) + (yMax-lim.val)/ySpan*float64(plotH)
			fmt.Fprintf(&b, `<line x1="%d" y1="%.2f" x2="%d" y2="%.2f" stroke="#EF4444" stroke-width="1" stroke-dasharray="5,4" opacity="0.75"/>`, padLeft, ly, padLeft+plotW, ly)
			fmt.Fprintf(&b, `<text x="%d" y="%.2f" text-anchor="end" font-size="8.5" fill="#B91C1C">%s</text>`, padLeft+plotW-4, ly-3, html.EscapeString(lim.label))
			b.WriteByte('\n')
		}

		// Draw traces (downsample deterministically if > 600 points for crisp SVG size).
		legendX := padLeft + 190
		for _, tr := range sp.traces {
			color := tracePalette[colorIdx%len(tracePalette)]
			colorIdx++

			step := 1
			if len(ws.X) > 600 {
				step = len(ws.X) / 600
			}
			var pts strings.Builder
			for i := 0; i < len(ws.X); i += step {
				xx := float64(padLeft) + (ws.X[i]-xMin)/xSpan*float64(plotW)
				yy := float64(py) + (yMax-tr.Values[i]*sp.scale)/ySpan*float64(plotH)
				if i > 0 {
					pts.WriteByte(' ')
				}
				fmt.Fprintf(&pts, "%.1f,%.1f", xx, yy)
			}
			// Always include the final sample.
			last := len(ws.X) - 1
			if last%step != 0 {
				xx := float64(padLeft) + (ws.X[last]-xMin)/xSpan*float64(plotW)
				yy := float64(py) + (yMax-tr.Values[last]*sp.scale)/ySpan*float64(plotH)
				fmt.Fprintf(&pts, " %.1f,%.1f", xx, yy)
			}

			fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="%s" stroke-width="2" stroke-linejoin="round"/>`, pts.String(), color)
			b.WriteByte('\n')

			finalVal := tr.Values[last] * sp.scale
			fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2.5"/>`, legendX, py-11, legendX+14, py-11, color)
			fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="10" font-weight="600" fill="#0F172A">%s (%s=%.3g%s)</text>`, legendX+19, py-8, html.EscapeString(tr.Name), html.EscapeString(tr.Target), finalVal, html.EscapeString(sp.unit))
			legendX += 185
			b.WriteByte('\n')
		}

		if si == len(subplots)-1 {
			fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="11" font-weight="600" fill="#334155">%s</text>`, padLeft+plotW/2, py+plotH+32, html.EscapeString(xAxisLabel))
			b.WriteByte('\n')
		}
	}

	fmt.Fprintf(&b, `<text x="26" y="%d" font-size="9.5" fill="#64748B">Generated by robotfab v%s  |  %d sample(s)</text>`, totalH-16, model.Version, len(ws.X))
	b.WriteByte('\n')
	b.WriteString(`</svg>`)
	b.WriteByte('\n')
	return b.String()
}

func unitScaleFactor(fromUnit, toUnit string) float64 {
	if fromUnit == toUnit {
		return 1.0
	}
	scale := map[string]float64{
		"V": 1, "mV": 1e-3, "uV": 1e-6,
		"A": 1, "mA": 1e-3, "uA": 1e-6,
	}
	f, ok1 := scale[fromUnit]
	t, ok2 := scale[toUnit]
	if !ok1 || !ok2 {
		return 0
	}
	// Ensure both are voltage or both are current.
	isV := func(u string) bool { return strings.HasSuffix(u, "V") }
	if isV(fromUnit) != isV(toUnit) {
		return 0
	}
	return f / t
}
