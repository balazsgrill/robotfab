package spice

import (
	"fmt"
	"math"
	"sort"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

func floatPtr(v float64) *float64 {
	return &v
}

func round6(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return v
	}
	return math.Round(v*1e6) / 1e6
}

// ComputeProbeMetrics derives deterministic summary metrics for a single trace.
func ComputeProbeMetrics(analysisType string, x []float64, y []float64, probe model.ProbeSpec) model.ProbeMetrics {
	baseUnit := "V"
	if probe.Kind == "current" {
		baseUnit = "A"
	}
	pm := model.ProbeMetrics{
		Kind:   probe.Kind,
		Target: probe.Target,
		Unit:   baseUnit,
	}
	if len(y) == 0 {
		return pm
	}

	if analysisType == "op" {
		pm.DC = floatPtr(round6(y[0]))
		pm.Min = floatPtr(round6(y[0]))
		pm.Max = floatPtr(round6(y[0]))
		pm.Mean = floatPtr(round6(y[0]))
		pm.Final = floatPtr(round6(y[0]))
		return pm
	}

	n := len(y)
	initial := y[0]
	final := y[n-1]
	minV, maxV := y[0], y[0]
	for _, v := range y[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}

	// Mean (trapezoidal time-weighted when x spans > 0).
	mean := 0.0
	if len(x) == n && x[n-1] > x[0] {
		area := 0.0
		for i := 1; i < n; i++ {
			dt := x[i] - x[i-1]
			area += 0.5 * (y[i] + y[i-1]) * dt
		}
		mean = area / (x[n-1] - x[0])
	} else {
		sum := 0.0
		for _, v := range y {
			sum += v
		}
		mean = sum / float64(n)
	}

	// Steady-state window: last 25% of samples (at least 1 sample).
	startIdx := (n * 3) / 4
	if startIdx >= n {
		startIdx = n - 1
	}
	ssMin, ssMax, ssSum := y[startIdx], y[startIdx], 0.0
	for i := startIdx; i < n; i++ {
		v := y[i]
		if v < ssMin {
			ssMin = v
		}
		if v > ssMax {
			ssMax = v
		}
		ssSum += v
	}
	ssMean := ssSum / float64(n-startIdx)
	ripplePP := ssMax - ssMin

	// Overshoot percentage relative to steady-state mean.
	overshootPct := 0.0
	if math.Abs(ssMean) > 1e-12 && maxV > ssMean {
		overshootPct = ((maxV - ssMean) / math.Abs(ssMean)) * 100.0
	}

	// Rise time (10% -> 90%) via linear interpolation.
	var riseTime *float64
	if len(x) == n && ssMean > initial+1e-9 {
		lo := initial + 0.1*(ssMean-initial)
		hi := initial + 0.9*(ssMean-initial)
		t10, found10 := firstCrossing(x, y, lo)
		t90, found90 := firstCrossing(x, y, hi)
		if found10 && found90 && t90 >= t10 {
			rt := round6(t90 - t10)
			riseTime = &rt
		}
	}

	pm.Initial = floatPtr(round6(initial))
	pm.Final = floatPtr(round6(final))
	pm.Mean = floatPtr(round6(mean))
	pm.Min = floatPtr(round6(minV))
	pm.Max = floatPtr(round6(maxV))
	pm.SteadyMean = floatPtr(round6(ssMean))
	pm.RipplePP = floatPtr(round6(ripplePP))
	pm.OvershootPct = floatPtr(round6(overshootPct))
	pm.RiseTimeS = riseTime
	return pm
}

func firstCrossing(x, y []float64, threshold float64) (float64, bool) {
	for i := 1; i < len(y); i++ {
		if y[i-1] < threshold && y[i] >= threshold {
			dy := y[i] - y[i-1]
			if math.Abs(dy) < 1e-15 {
				return x[i], true
			}
			frac := (threshold - y[i-1]) / dy
			return x[i-1] + frac*(x[i]-x[i-1]), true
		}
	}
	return 0, false
}

// EvaluateChecks compares extracted simulation metrics against all testbench checks.
func EvaluateChecks(tb *model.Testbench, analyses []model.AnalysisResult, tbPath string) ([]model.CheckResult, []diag.Diagnostic) {
	byID := make(map[string]model.AnalysisResult, len(analyses))
	for _, a := range analyses {
		byID[a.ID] = a
	}

	checks := append([]model.CheckSpec(nil), tb.Spec.Checks...)
	sort.Slice(checks, func(i, j int) bool {
		return checks[i].ID < checks[j].ID
	})

	results := make([]model.CheckResult, 0, len(checks))
	var diags []diag.Diagnostic

	for _, c := range checks {
		ar, ok := byID[c.Analysis]
		if !ok {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM102",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("check %q references unknown analysis %q", c.ID, c.Analysis),
				Location: diag.Location{File: tbPath},
			})
			continue
		}
		pm, ok := ar.Metrics[c.Probe]
		if !ok {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM102",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("check %q references unknown probe %q in analysis %q", c.ID, c.Probe, c.Analysis),
				Location: diag.Location{File: tbPath},
			})
			continue
		}

		rawPtr, baseKind := extractMetricValue(pm, c.Metric)
		if rawPtr == nil {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM102",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("metric %q is unavailable for analysis %q (type %s) probe %q", c.Metric, c.Analysis, ar.Type, c.Probe),
				Location: diag.Location{File: tbPath},
			})
			continue
		}

		scaled, unit, err := ScaleUnit(*rawPtr, baseKind, c.Unit)
		if err != nil {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM102",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("check %q invalid unit: %v", c.ID, err),
				Location: diag.Location{File: tbPath},
			})
			continue
		}
		scaled = round6(scaled)

		minBound := c.Min
		maxBound := c.Max
		if c.Target != nil && c.TolerancePct != nil {
			delta := math.Abs(*c.Target) * (*c.TolerancePct / 100.0)
			if minBound == nil {
				v := round6(*c.Target - delta)
				minBound = &v
			}
			if maxBound == nil {
				v := round6(*c.Target + delta)
				maxBound = &v
			}
		}

		passed := true
		margin := math.Inf(1)
		if minBound != nil {
			m := scaled - *minBound
			if m < margin {
				margin = m
			}
			if scaled < *minBound {
				passed = false
			}
		}
		if maxBound != nil {
			m := *maxBound - scaled
			if m < margin {
				margin = m
			}
			if scaled > *maxBound {
				passed = false
			}
		}
		if math.IsInf(margin, 1) {
			margin = 0
		}
		margin = round6(margin)

		cr := model.CheckResult{
			ID:          c.ID,
			Description: c.Description,
			Analysis:    c.Analysis,
			Probe:       c.Probe,
			Metric:      c.Metric,
			Unit:        unit,
			Measured:    scaled,
			Min:         minBound,
			Max:         maxBound,
			Target:      c.Target,
			Margin:      margin,
			Passed:      passed,
		}
		results = append(results, cr)

		if !passed {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM101",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("check %s FAILED: %s = %g %s (bounds: %s, margin: %g %s)", c.ID, c.Metric, scaled, unit, formatBounds(minBound, maxBound, unit), margin, unit),
				Location: diag.Location{File: tbPath, Net: pm.Target},
				Hint:     c.Description,
			})
		}
	}

	diag.SortDiagnostics(diags)
	return results, diags
}

func extractMetricValue(pm model.ProbeMetrics, metric string) (*float64, string) {
	baseKind := "voltage"
	if pm.Kind == "current" {
		baseKind = "current"
	}
	switch metric {
	case "dc":
		return pm.DC, baseKind
	case "initial":
		return pm.Initial, baseKind
	case "final":
		return pm.Final, baseKind
	case "mean":
		return pm.Mean, baseKind
	case "min":
		return pm.Min, baseKind
	case "max":
		return pm.Max, baseKind
	case "steady_mean":
		return pm.SteadyMean, baseKind
	case "ripple_pp":
		return pm.RipplePP, baseKind
	case "overshoot_pct":
		return pm.OvershootPct, "percent"
	case "rise_time_s":
		return pm.RiseTimeS, "time"
	default:
		return nil, baseKind
	}
}

func formatBounds(minV, maxV *float64, unit string) string {
	switch {
	case minV != nil && maxV != nil:
		return fmt.Sprintf("%g..%g %s", *minV, *maxV, unit)
	case minV != nil:
		return fmt.Sprintf(">= %g %s", *minV, unit)
	case maxV != nil:
		return fmt.Sprintf("<= %g %s", *maxV, unit)
	default:
		return "none"
	}
}
