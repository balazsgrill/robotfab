package spice

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

// Run writes deck.cir into workDir, executes ngspice in batch mode, parses
// wrdata files by header name, computes probe metrics, and evaluates checks.
func Run(deck *GeneratedDeck, ngspiceBin, workDir, tbPath string) (*model.SimResult, map[string]*model.WaveformSeries, []diag.Diagnostic, error) {
	if ngspiceBin == "" {
		ngspiceBin = "ngspice"
	}
	binPath, err := exec.LookPath(ngspiceBin)
	if err != nil {
		return nil, nil, []diag.Diagnostic{{
			Code:     "SIM001",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("ngspice executable %q not found on PATH", ngspiceBin),
			Hint:     "Install ngspice (e.g. apt install ngspice) or pass --ngspice <path>",
		}}, nil
	}

	simVersion := detectNgspiceVersion(binPath)

	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, nil, nil, fmt.Errorf("create workdir %s: %w", workDir, err)
	}
	deckPath := filepath.Join(workDir, "deck.cir")
	if err := os.WriteFile(deckPath, []byte(deck.DeckText), 0o644); err != nil {
		return nil, nil, nil, fmt.Errorf("write deck.cir: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, binPath, "-b", "deck.cir")
	cmd.Dir = workDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	combined := stdout.String() + "\n" + stderr.String()
	var diags []diag.Diagnostic
	if runErr != nil {
		diags = append(diags, diag.Diagnostic{
			Code:     "SIM003",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("ngspice exited with error: %v", runErr),
			Location: diag.Location{File: tbPath},
			Hint:     extractErrorSnippet(combined),
		})
		return nil, nil, diags, nil
	}

	if fatalMsg := detectFatalLog(combined); fatalMsg != "" {
		diags = append(diags, diag.Diagnostic{
			Code:     "SIM003",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("ngspice reported simulation error: %s", fatalMsg),
			Location: diag.Location{File: tbPath},
		})
		return nil, nil, diags, nil
	}

	waveforms := make(map[string]*model.WaveformSeries, len(deck.Analyses))
	analyses := make([]model.AnalysisResult, 0, len(deck.Analyses))

	for _, plan := range deck.Analyses {
		rawPath := filepath.Join(workDir, plan.RawFile)
		rawBytes, err := os.ReadFile(rawPath)
		if err != nil {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM003",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("missing ngspice output file %s for analysis %q", plan.RawFile, plan.Spec.ID),
				Location: diag.Location{File: tbPath},
				Hint:     extractErrorSnippet(combined),
			})
			continue
		}

		ws, err := ParseWrdata(string(rawBytes), plan)
		if err != nil {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM003",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("failed to parse %s: %v", plan.RawFile, err),
				Location: diag.Location{File: tbPath},
			})
			continue
		}

		waveforms[plan.Spec.ID] = ws
		metrics := make(map[string]model.ProbeMetrics, len(ws.Traces))
		for i, tr := range ws.Traces {
			metrics[tr.Name] = ComputeProbeMetrics(plan.Spec.Type, ws.X, tr.Values, plan.Probes[i].Spec)
		}
		analyses = append(analyses, model.AnalysisResult{
			ID:          plan.Spec.ID,
			Type:        plan.Spec.Type,
			SampleCount: len(ws.X),
			Metrics:     metrics,
		})
	}

	sort.Slice(analyses, func(i, j int) bool {
		return analyses[i].ID < analyses[j].ID
	})

	checks, cdiags := EvaluateChecks(deck.Testbench, analyses, tbPath)
	diags = append(diags, cdiags...)
	diag.SortDiagnostics(diags)

	passed := !diag.HasErrors(diags)
	res := &model.SimResult{
		SchemaVersion: model.APIVersion,
		Testbench:     deck.Testbench.Metadata,
		Schematic:     deck.Schematic.Metadata,
		Simulator:     simVersion,
		Passed:        passed,
		Analyses:      analyses,
		Checks:        checks,
	}
	return res, waveforms, diags, nil
}

// ParseWrdata parses ngspice `wrdata` output (with `wr_vecnames` and
// `wr_singlescale`) using case-insensitive column-header matching.
func ParseWrdata(content string, plan AnalysisPlan) (*model.WaveformSeries, error) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var headers []string
	var rows [][]float64

	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if headers == nil {
			headers = make([]string, len(fields))
			for i, f := range fields {
				headers[i] = strings.ToLower(f)
			}
			continue
		}
		if len(fields) != len(headers) {
			return nil, fmt.Errorf("row has %d columns, expected %d", len(fields), len(headers))
		}
		row := make([]float64, len(fields))
		for i, f := range fields {
			v, err := strconv.ParseFloat(f, 64)
			if err != nil {
				return nil, fmt.Errorf("parse float %q in column %s: %w", f, headers[i], err)
			}
			row[i] = v
		}
		rows = append(rows, row)
	}

	if len(headers) == 0 || len(rows) == 0 {
		return nil, fmt.Errorf("empty wrdata output")
	}

	colByName := make(map[string]int, len(headers))
	for i, h := range headers {
		if _, exists := colByName[h]; !exists {
			colByName[h] = i
		}
	}

	xLabel, xUnit := "time", "s"
	switch plan.Spec.Type {
	case "op":
		xLabel, xUnit = "op", ""
	case "dc":
		xLabel, xUnit = headers[0], ""
	case "ac":
		xLabel, xUnit = "frequency", "Hz"
	}

	x := make([]float64, len(rows))
	for r, row := range rows {
		x[r] = row[0]
	}

	traces := make([]model.Trace, 0, len(plan.Probes))
	for _, pb := range plan.Probes {
		targetKey := strings.ToLower(pb.Expression)
		idx, ok := colByName[targetKey]
		if !ok {
			return nil, fmt.Errorf("column %q not found in wrdata header %v", pb.Expression, headers)
		}
		vals := make([]float64, len(rows))
		for r, row := range rows {
			vals[r] = row[idx]
		}
		unit := "V"
		if pb.Spec.Kind == "current" {
			unit = "A"
		}
		traces = append(traces, model.Trace{
			Name:   pb.Spec.Name,
			Kind:   pb.Spec.Kind,
			Target: pb.Spec.Target,
			Unit:   unit,
			Values: vals,
		})
	}

	return &model.WaveformSeries{
		AnalysisID:   plan.Spec.ID,
		AnalysisType: plan.Spec.Type,
		XLabel:       xLabel,
		XUnit:        xUnit,
		X:            x,
		Traces:       traces,
	}, nil
}

func detectNgspiceVersion(binPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binPath, "--version").CombinedOutput()
	if err != nil {
		return "ngspice"
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "**"))
		if strings.HasPrefix(line, "ngspice-") {
			parts := strings.Fields(line)
			if len(parts) > 0 {
				return parts[0]
			}
		}
	}
	return "ngspice"
}

func detectFatalLog(log string) string {
	fatalTokens := []string{
		"timestep too small",
		"singular matrix",
		"unknown subckt",
		"could not find",
		"simulation aborted",
		"fatal error",
	}
	for _, line := range strings.Split(log, "\n") {
		lower := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(lower, "error:") || strings.HasPrefix(lower, "error(") {
			return strings.TrimSpace(line)
		}
		for _, tok := range fatalTokens {
			if strings.Contains(lower, tok) {
				return strings.TrimSpace(line)
			}
		}
	}
	return ""
}

func extractErrorSnippet(log string) string {
	var lines []string
	for _, l := range strings.Split(log, "\n") {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		lower := strings.ToLower(t)
		if strings.Contains(lower, "error") || strings.Contains(lower, "warning") || strings.Contains(lower, "abort") {
			lines = append(lines, t)
		}
		if len(lines) >= 4 {
			break
		}
	}
	return strings.Join(lines, " | ")
}
