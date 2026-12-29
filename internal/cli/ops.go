package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/robotfab/robotfab/internal/component"
	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/erc"
	"github.com/robotfab/robotfab/internal/fab"
	"github.com/robotfab/robotfab/internal/mech"
	"github.com/robotfab/robotfab/internal/model"
	"github.com/robotfab/robotfab/internal/pcb"
	"github.com/robotfab/robotfab/internal/render"
	"github.com/robotfab/robotfab/internal/review"
	"github.com/robotfab/robotfab/internal/schema"
	"github.com/robotfab/robotfab/internal/schematic"
	"github.com/robotfab/robotfab/internal/spice"
)

func nonNilDiags(ds []diag.Diagnostic) []diag.Diagnostic {
	if ds == nil {
		return []diag.Diagnostic{}
	}
	return ds
}

func writeFileMkdir(path string, content []byte) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create dir %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// Validate executes schema validation for Component, Schematic, or Board YAML.
func Validate(path, kind string) (diag.Envelope, error) {
	detectedKind, diags, err := schema.ValidateFile(path, kind)
	if err != nil {
		return diag.Envelope{}, err
	}
	diag.SortDiagnostics(diags)
	return diag.Envelope{
		OK:          !diag.HasErrors(diags),
		Command:     "validate",
		Version:     model.Version,
		Diagnostics: nonNilDiags(diags),
		Data: map[string]any{
			"path": path,
			"kind": detectedKind,
		},
	}, nil
}

// ComponentInspect validates and sanity-checks a component, optionally emitting its pinout SVG.
func ComponentInspect(path, outSVG string) (diag.Envelope, error) {
	comp, diags, err := component.LoadFile(path)
	if err != nil {
		return diag.Envelope{}, err
	}
	var artifacts []diag.Artifact
	if comp != nil && outSVG != "" {
		svg := render.RenderPinoutSVG(comp)
		if err := writeFileMkdir(outSVG, []byte(svg)); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "pinout_svg", Path: outSVG})
	}
	return diag.Envelope{
		OK:          comp != nil && !diag.HasErrors(diags),
		Command:     "component inspect",
		Version:     model.Version,
		Diagnostics: nonNilDiags(diags),
		Data:        comp,
		Artifacts:   artifacts,
	}, nil
}

// SchematicCompile compiles a schematic YAML into a canonical netlist and optional BOM CSV.
func SchematicCompile(path string, libDirs []string, outNetlist, outBOM string) (diag.Envelope, error) {
	nl, _, _, diags, err := schematic.CompileFile(path, libDirs)
	if err != nil {
		return diag.Envelope{}, err
	}
	var artifacts []diag.Artifact
	if nl != nil && outNetlist != "" {
		b, err := json.MarshalIndent(nl, "", "  ")
		if err != nil {
			return diag.Envelope{}, err
		}
		b = append(b, '\n')
		if err := writeFileMkdir(outNetlist, b); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "netlist_json", Path: outNetlist})
	}
	if nl != nil && outBOM != "" {
		csv := schematic.FormatBOMCSV(nl.BOM)
		if err := writeFileMkdir(outBOM, []byte(csv)); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "bom_csv", Path: outBOM})
	}
	return diag.Envelope{
		OK:          nl != nil && !diag.HasErrors(diags),
		Command:     "schematic compile",
		Version:     model.Version,
		Diagnostics: nonNilDiags(diags),
		Data:        nl,
		Artifacts:   artifacts,
	}, nil
}

// SchematicERC compiles a schematic and runs deterministic ERC checks.
func SchematicERC(path string, libDirs []string) (diag.Envelope, error) {
	nl, sch, comps, cdiags, err := schematic.CompileFile(path, libDirs)
	if err != nil {
		return diag.Envelope{}, err
	}
	ediags := erc.Check(nl, sch, comps, path)
	all := erc.MergeUnique(cdiags, ediags)
	errs, warns, infos := diag.Counts(all)
	return diag.Envelope{
		OK:          nl != nil && !diag.HasErrors(all),
		Command:     "schematic erc",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data: map[string]any{
			"errors":   errs,
			"warnings": warns,
			"infos":    infos,
		},
	}, nil
}

// SchematicRender compiles, checks ERC, and emits an auto-laid-out schematic SVG.
func SchematicRender(path string, libDirs []string, outSVG string) (diag.Envelope, error) {
	nl, sch, comps, cdiags, err := schematic.CompileFile(path, libDirs)
	if err != nil {
		return diag.Envelope{}, err
	}
	ediags := erc.Check(nl, sch, comps, path)
	all := erc.MergeUnique(cdiags, ediags)
	var artifacts []diag.Artifact
	if nl != nil && outSVG != "" {
		svg := render.RenderSchematicSVG(nl, comps, all)
		if err := writeFileMkdir(outSVG, []byte(svg)); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "schematic_svg", Path: outSVG})
	}
	return diag.Envelope{
		OK:          nl != nil && !diag.HasErrors(all),
		Command:     "schematic render",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Artifacts:   artifacts,
	}, nil
}

// SimNetlist compiles the testbench's schematic and emits a self-contained ngspice deck.
func SimNetlist(tbPath, outCir string) (diag.Envelope, error) {
	tb, tdiags, err := spice.LoadTestbench(tbPath)
	if err != nil {
		return diag.Envelope{}, err
	}
	if tb == nil || diag.HasErrors(tdiags) {
		return diag.Envelope{
			OK:          false,
			Command:     "sim netlist",
			Version:     model.Version,
			Diagnostics: nonNilDiags(tdiags),
		}, nil
	}

	schPath := filepath.Join(filepath.Dir(tbPath), tb.Spec.Schematic)
	nl, _, comps, cdiags, err := schematic.CompileFile(schPath, tb.Spec.Libraries)
	if err != nil {
		return diag.Envelope{}, err
	}
	all := erc.MergeUnique(tdiags, cdiags)
	if nl == nil || diag.HasErrors(all) {
		return diag.Envelope{
			OK:          false,
			Command:     "sim netlist",
			Version:     model.Version,
			Diagnostics: nonNilDiags(all),
		}, nil
	}

	deck, gdiags, err := spice.GenerateNetlist(tb, tbPath, nl, comps)
	if err != nil {
		return diag.Envelope{}, err
	}
	all = erc.MergeUnique(all, gdiags)

	var artifacts []diag.Artifact
	if deck != nil && outCir != "" {
		if err := writeFileMkdir(outCir, []byte(deck.DeckText)); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "spice_deck", Path: outCir})
	}
	var data any
	if deck != nil {
		data = map[string]any{
			"testbench": tb.Metadata.Name,
			"schematic": nl.Metadata.Name,
			"analyses":  len(deck.Analyses),
			"deck":      deck.DeckText,
		}
	}
	return diag.Envelope{
		OK:          deck != nil && !diag.HasErrors(all),
		Command:     "sim netlist",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data:        data,
		Artifacts:   artifacts,
	}, nil
}

// SimRun executes headless ngspice verification against a Testbench YAML manifest,
// extracting metrics, evaluating checks, and optionally writing artifacts to outDir.
func SimRun(tbPath, outDir, ngspiceBin string) (diag.Envelope, error) {
	simRes, wfSVGs, deckText, all, err := runSimulation(tbPath, outDir, ngspiceBin)
	if err != nil {
		return diag.Envelope{}, err
	}
	var artifacts []diag.Artifact
	if outDir != "" {
		if deckText != "" {
			deckPath := filepath.Join(outDir, "deck.cir")
			if err := writeFileMkdir(deckPath, []byte(deckText)); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "spice_deck", Path: deckPath})
		}
		if simRes != nil {
			metricsPath := filepath.Join(outDir, "metrics.json")
			mb, err := json.MarshalIndent(simRes, "", "  ")
			if err != nil {
				return diag.Envelope{}, err
			}
			mb = append(mb, '\n')
			if err := writeFileMkdir(metricsPath, mb); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "sim_metrics", Path: metricsPath})
		}
		ids := make([]string, 0, len(wfSVGs))
		for id := range wfSVGs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			wPath := filepath.Join(outDir, "waveforms", id+".svg")
			if err := writeFileMkdir(wPath, []byte(wfSVGs[id])); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "waveform_svg", Path: wPath})
		}
	}

	return diag.Envelope{
		OK:          simRes != nil && simRes.Passed && !diag.HasErrors(all),
		Command:     "sim run",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data:        simRes,
		Artifacts:   artifacts,
	}, nil
}

func runSimulation(tbPath, outDir, ngspiceBin string) (*model.SimResult, map[string]string, string, []diag.Diagnostic, error) {
	tb, tdiags, err := spice.LoadTestbench(tbPath)
	if err != nil {
		return nil, nil, "", nil, err
	}
	if tb == nil || diag.HasErrors(tdiags) {
		return nil, nil, "", tdiags, nil
	}

	schPath := filepath.Join(filepath.Dir(tbPath), tb.Spec.Schematic)
	nl, _, comps, cdiags, err := schematic.CompileFile(schPath, tb.Spec.Libraries)
	if err != nil {
		return nil, nil, "", nil, err
	}
	all := erc.MergeUnique(tdiags, cdiags)
	if nl == nil || diag.HasErrors(all) {
		return nil, nil, "", all, nil
	}

	deck, gdiags, err := spice.GenerateNetlist(tb, tbPath, nl, comps)
	if err != nil {
		return nil, nil, "", nil, err
	}
	all = erc.MergeUnique(all, gdiags)
	if deck == nil || diag.HasErrors(all) {
		return nil, nil, "", all, nil
	}

	workDir := outDir
	cleanup := false
	if workDir == "" {
		tmp, err := os.MkdirTemp("", "robotfab-sim-*")
		if err != nil {
			return nil, nil, deck.DeckText, all, err
		}
		workDir = tmp
		cleanup = true
	} else {
		// Use a temporary scratch directory for raw ngspice files so outDir stays clean.
		tmp, err := os.MkdirTemp("", "robotfab-sim-*")
		if err != nil {
			return nil, nil, deck.DeckText, all, err
		}
		workDir = tmp
		cleanup = true
	}
	if cleanup {
		defer os.RemoveAll(workDir)
	}

	simRes, waveforms, rdiags, err := spice.Run(deck, ngspiceBin, workDir, tbPath)
	if err != nil {
		return nil, nil, deck.DeckText, all, err
	}
	all = erc.MergeUnique(all, rdiags)

	wfSVGs := make(map[string]string)
	if simRes != nil {
		for id, ws := range waveforms {
			if ws.AnalysisType == "op" {
				continue
			}
			wfSVGs[id] = render.RenderWaveformSVG(ws, simRes.Checks)
		}
	}
	return simRes, wfSVGs, deck.DeckText, all, nil
}

// PCBLayout places and routes a Board YAML manifest (or imports an external Specctra SES),
// runs DRC, and optionally writes layout JSON, DSN, DRC JSON, and PCB layer SVGs to outDir.
func PCBLayout(boardPath, outDir, sesPath string) (diag.Envelope, error) {
	rb, drcDiags, all, err := computeBoard(boardPath, sesPath)
	if err != nil {
		return diag.Envelope{}, err
	}
	var artifacts []diag.Artifact
	if rb != nil && outDir != "" {
		arts, err := writePCBArtifacts(rb, drcDiags, outDir)
		if err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, arts...)
	}
	errs, warns, _ := diag.Counts(drcDiags)
	var data any
	if rb != nil {
		data = map[string]any{
			"stats":        rb.Stats,
			"drc_errors":   errs,
			"drc_warnings": warns,
		}
	}
	return diag.Envelope{
		OK:          rb != nil && !diag.HasErrors(all),
		Command:     "pcb layout",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data:        data,
		Artifacts:   artifacts,
	}, nil
}

// PCBDRC places, routes, and runs DRC on a Board YAML manifest without writing files.
func PCBDRC(boardPath string) (diag.Envelope, error) {
	rb, drcDiags, all, err := computeBoard(boardPath, "")
	if err != nil {
		return diag.Envelope{}, err
	}
	errs, warns, _ := diag.Counts(drcDiags)
	var data any
	if rb != nil {
		data = map[string]any{
			"stats":        rb.Stats,
			"drc_errors":   errs,
			"drc_warnings": warns,
		}
	}
	return diag.Envelope{
		OK:          rb != nil && !diag.HasErrors(all),
		Command:     "pcb drc",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data:        data,
	}, nil
}

// PCBExport places, routes, DRC-checks, and writes Gerbers, Excellon drill,
// CPL, BOM, checklist, DSN, layout JSON, and PCB layer SVGs into outDir.
func PCBExport(boardPath, outDir, sesPath string) (diag.Envelope, error) {
	rb, drcDiags, all, err := computeBoard(boardPath, sesPath)
	if err != nil {
		return diag.Envelope{}, err
	}
	var artifacts []diag.Artifact
	if rb != nil && outDir != "" {
		arts, err := writePCBArtifacts(rb, drcDiags, outDir)
		if err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, arts...)

		if !diag.HasErrors(drcDiags) {
			fabArts, err := fab.ExportAll(rb, drcDiags, outDir)
			if err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, fabArts...)

			mechSum, mechArts, err := mech.ExportAll(rb, outDir)
			if err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, mechArts...)
			mechSVG := render.RenderMechanicalDrawingSVG(rb, mechSum)
			mechSVGPath := filepath.Join(outDir, "mech", "mechanical_drawing.svg")
			if err := writeFileMkdir(mechSVGPath, []byte(mechSVG)); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "mech_drawing_svg", Path: mechSVGPath})
		}
	}
	errs, warns, _ := diag.Counts(drcDiags)
	var data any
	if rb != nil {
		data = map[string]any{
			"stats":        rb.Stats,
			"drc_errors":   errs,
			"drc_warnings": warns,
			"exported":     !diag.HasErrors(drcDiags),
		}
	}
	return diag.Envelope{
		OK:          rb != nil && !diag.HasErrors(all),
		Command:     "pcb export",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data:        data,
		Artifacts:   artifacts,
	}, nil
}

// PCBMech generates 3D STL meshes (board, mounting screws, components, openings,
// full assembly), dimensions.json, enclosure_guide.md, and mechanical_drawing.svg.
func PCBMech(boardPath, outDir string) (diag.Envelope, error) {
	rb, _, all, err := computeBoard(boardPath, "")
	if err != nil {
		return diag.Envelope{}, err
	}
	var (
		artifacts []diag.Artifact
		mechSum   *model.MechanicalSummary
	)
	if rb != nil && outDir != "" {
		mechSum, artifacts, err = mech.ExportAll(rb, outDir)
		if err != nil {
			return diag.Envelope{}, err
		}
		mechSVG := render.RenderMechanicalDrawingSVG(rb, mechSum)
		mechSVGPath := filepath.Join(outDir, "mech", "mechanical_drawing.svg")
		if err := writeFileMkdir(mechSVGPath, []byte(mechSVG)); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "mech_drawing_svg", Path: mechSVGPath})
	}
	return diag.Envelope{
		OK:          rb != nil && mechSum != nil && !diag.HasErrors(all),
		Command:     "pcb mech",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data:        mechSum,
		Artifacts:   artifacts,
	}, nil
}

func computeBoard(boardPath, sesPath string) (*model.RoutedBoard, []diag.Diagnostic, []diag.Diagnostic, error) {
	b, bdiags, err := pcb.LoadBoard(boardPath)
	if err != nil {
		return nil, nil, nil, err
	}
	if b == nil || diag.HasErrors(bdiags) {
		return nil, nil, bdiags, nil
	}
	schPath := filepath.Join(filepath.Dir(boardPath), b.Spec.Schematic)
	nl, _, comps, sdiags, err := schematic.CompileFile(schPath, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	all := erc.MergeUnique(bdiags, sdiags)
	if nl == nil || diag.HasErrors(all) {
		return nil, nil, all, nil
	}

	rb, pdiags := pcb.Place(b, nl, comps, boardPath)
	all = erc.MergeUnique(all, pdiags)

	if sesPath != "" {
		sesBytes, err := os.ReadFile(sesPath)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("read SES %s: %w", sesPath, err)
		}
		sesDiags, err := pcb.ImportSES(rb, string(sesBytes))
		if err != nil {
			return nil, nil, nil, err
		}
		all = erc.MergeUnique(all, sesDiags)
	} else {
		rdiags := pcb.Route(rb, boardPath)
		all = erc.MergeUnique(all, rdiags)
	}

	drcDiags := pcb.CheckDRC(rb, boardPath)
	all = erc.MergeUnique(all, drcDiags)
	return rb, drcDiags, all, nil
}

func writePCBArtifacts(rb *model.RoutedBoard, drcDiags []diag.Diagnostic, outDir string) ([]diag.Artifact, error) {
	pcbDir := filepath.Join(outDir, "pcb")
	if err := os.MkdirAll(pcbDir, 0o755); err != nil {
		return nil, err
	}
	var artifacts []diag.Artifact

	layoutPath := filepath.Join(pcbDir, "board_layout.json")
	lb, err := json.MarshalIndent(rb, "", "  ")
	if err != nil {
		return nil, err
	}
	lb = append(lb, '\n')
	if err := writeFileMkdir(layoutPath, lb); err != nil {
		return nil, err
	}
	artifacts = append(artifacts, diag.Artifact{Kind: "board_layout", Path: layoutPath})

	drcPath := filepath.Join(pcbDir, "drc.json")
	db, err := json.MarshalIndent(nonNilDiags(drcDiags), "", "  ")
	if err != nil {
		return nil, err
	}
	db = append(db, '\n')
	if err := writeFileMkdir(drcPath, db); err != nil {
		return nil, err
	}
	artifacts = append(artifacts, diag.Artifact{Kind: "drc_json", Path: drcPath})

	dsnPath := filepath.Join(pcbDir, rb.Metadata.Name+".dsn")
	if err := writeFileMkdir(dsnPath, []byte(pcb.ExportDSN(rb))); err != nil {
		return nil, err
	}
	artifacts = append(artifacts, diag.Artifact{Kind: "specctra_dsn", Path: dsnPath})

	for _, layer := range []struct {
		filter, fname, kind string
	}{
		{"all", "pcb.svg", "pcb_svg"},
		{"F.Cu", "pcb_f_cu.svg", "pcb_top_svg"},
		{"B.Cu", "pcb_b_cu.svg", "pcb_bottom_svg"},
	} {
		p := filepath.Join(pcbDir, layer.fname)
		if err := writeFileMkdir(p, []byte(render.RenderPCBSVG(rb, drcDiags, layer.filter))); err != nil {
			return nil, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: layer.kind, Path: p})
	}
	return artifacts, nil
}

// ProjectBuild runs the full M2 pipeline.
func ProjectBuild(path string, libDirs []string, outDir string) (diag.Envelope, error) {
	return ProjectBuildWithOptions(path, libDirs, outDir, "", "", "")
}

// ProjectBuildWithTestbench runs the M2 + optional M3 pipeline.
func ProjectBuildWithTestbench(path string, libDirs []string, outDir string, testbenchPath, ngspiceBin string) (diag.Envelope, error) {
	return ProjectBuildWithOptions(path, libDirs, outDir, testbenchPath, ngspiceBin, "")
}

// ProjectBuildWithOptions runs the unified M2 + optional M3 + optional M4 pipeline.
func ProjectBuildWithOptions(path string, libDirs []string, outDir string, testbenchPath, ngspiceBin, boardPath string) (diag.Envelope, error) {
	nl, sch, comps, cdiags, err := schematic.CompileFile(path, libDirs)
	if err != nil {
		return diag.Envelope{}, err
	}
	ediags := erc.Check(nl, sch, comps, path)
	all := erc.MergeUnique(cdiags, ediags)

	var (
		simRes   *model.SimResult
		wfSVGs   map[string]string
		deckText string
		rb       *model.RoutedBoard
		drcDiags []diag.Diagnostic
		pcbSVG   string
		pcbTop   string
		pcbBot   string
	)
	if testbenchPath != "" && nl != nil && !diag.HasErrors(all) {
		var sdiags []diag.Diagnostic
		simRes, wfSVGs, deckText, sdiags, err = runSimulation(testbenchPath, outDir, ngspiceBin)
		if err != nil {
			return diag.Envelope{}, err
		}
		all = erc.MergeUnique(all, sdiags)
	}
	if boardPath != "" && nl != nil && !diag.HasErrors(all) {
		var pAll []diag.Diagnostic
		rb, drcDiags, pAll, err = computeBoard(boardPath, "")
		if err != nil {
			return diag.Envelope{}, err
		}
		all = erc.MergeUnique(all, pAll)
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return diag.Envelope{}, fmt.Errorf("create out-dir %s: %w", outDir, err)
	}

	var artifacts []diag.Artifact

	// Always emit erc.json.
	ercPath := filepath.Join(outDir, "erc.json")
	ercBytes, err := json.MarshalIndent(nonNilDiags(all), "", "  ")
	if err != nil {
		return diag.Envelope{}, err
	}
	ercBytes = append(ercBytes, '\n')
	if err := writeFileMkdir(ercPath, ercBytes); err != nil {
		return diag.Envelope{}, err
	}
	artifacts = append(artifacts, diag.Artifact{Kind: "erc_json", Path: ercPath})

	if nl != nil {
		// netlist.json
		nlPath := filepath.Join(outDir, "netlist.json")
		nlBytes, err := json.MarshalIndent(nl, "", "  ")
		if err != nil {
			return diag.Envelope{}, err
		}
		nlBytes = append(nlBytes, '\n')
		if err := writeFileMkdir(nlPath, nlBytes); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "netlist_json", Path: nlPath})

		// bom.csv
		bomPath := filepath.Join(outDir, "bom.csv")
		if err := writeFileMkdir(bomPath, []byte(schematic.FormatBOMCSV(nl.BOM))); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "bom_csv", Path: bomPath})

		// pinouts/*.svg for referenced components (sorted by name).
		usedSet := make(map[string]struct{})
		for _, inst := range nl.Instances {
			usedSet[inst.Component] = struct{}{}
		}
		usedNames := make([]string, 0, len(usedSet))
		for n := range usedSet {
			usedNames = append(usedNames, n)
		}
		sort.Strings(usedNames)

		pinoutSVGs := make(map[string]string, len(usedNames))
		for _, name := range usedNames {
			def := comps[name]
			if def == nil {
				continue
			}
			svg := render.RenderPinoutSVG(def)
			pinoutSVGs[name] = svg
			pPath := filepath.Join(outDir, "pinouts", name+".svg")
			if err := writeFileMkdir(pPath, []byte(svg)); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "pinout_svg", Path: pPath})
		}

		// Optional M3 artifacts.
		if deckText != "" {
			deckPath := filepath.Join(outDir, "deck.cir")
			if err := writeFileMkdir(deckPath, []byte(deckText)); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "spice_deck", Path: deckPath})
		}
		if simRes != nil {
			metricsPath := filepath.Join(outDir, "metrics.json")
			mb, err := json.MarshalIndent(simRes, "", "  ")
			if err != nil {
				return diag.Envelope{}, err
			}
			mb = append(mb, '\n')
			if err := writeFileMkdir(metricsPath, mb); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "sim_metrics", Path: metricsPath})
		}
		if len(wfSVGs) > 0 {
			ids := make([]string, 0, len(wfSVGs))
			for id := range wfSVGs {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				wPath := filepath.Join(outDir, "waveforms", id+".svg")
				if err := writeFileMkdir(wPath, []byte(wfSVGs[id])); err != nil {
					return diag.Envelope{}, err
				}
				artifacts = append(artifacts, diag.Artifact{Kind: "waveform_svg", Path: wPath})
			}
		}

		// Optional M4 & Mechanical/STL artifacts.
		var (
			mechSum *model.MechanicalSummary
			mechSVG string
		)
		if rb != nil {
			pcbArts, err := writePCBArtifacts(rb, drcDiags, outDir)
			if err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, pcbArts...)
			pcbSVG = render.RenderPCBSVG(rb, drcDiags, "all")
			pcbTop = render.RenderPCBSVG(rb, drcDiags, "F.Cu")
			pcbBot = render.RenderPCBSVG(rb, drcDiags, "B.Cu")
			if !diag.HasErrors(drcDiags) {
				fabArts, err := fab.ExportAll(rb, drcDiags, outDir)
				if err != nil {
					return diag.Envelope{}, err
				}
				artifacts = append(artifacts, fabArts...)
			}
			mechArts := []diag.Artifact{}
			mechSum, mechArts, err = mech.ExportAll(rb, outDir)
			if err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, mechArts...)
			mechSVG = render.RenderMechanicalDrawingSVG(rb, mechSum)
			mechSVGPath := filepath.Join(outDir, "mech", "mechanical_drawing.svg")
			if err := writeFileMkdir(mechSVGPath, []byte(mechSVG)); err != nil {
				return diag.Envelope{}, err
			}
			artifacts = append(artifacts, diag.Artifact{Kind: "mech_drawing_svg", Path: mechSVGPath})
		}

		// schematic.svg
		schSVG := render.RenderSchematicSVG(nl, comps, all)
		schSVGPath := filepath.Join(outDir, "schematic.svg")
		if err := writeFileMkdir(schSVGPath, []byte(schSVG)); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "schematic_svg", Path: schSVGPath})

		// review.md & review.html
		bundleIn := review.BundleInput{
			Netlist:      nl,
			Diagnostics:  all,
			SchematicSVG: schSVG,
			PinoutSVGs:   pinoutSVGs,
			SimResult:    simRes,
			WaveformSVGs: wfSVGs,
			Board:        rb,
			DRCDiags:     drcDiags,
			PCBSVG:       pcbSVG,
			PCBTopSVG:    pcbTop,
			PCBBottomSVG: pcbBot,
			MechSummary:  mechSum,
			MechSVG:      mechSVG,
		}
		mdPath := filepath.Join(outDir, "review.md")
		if err := writeFileMkdir(mdPath, []byte(review.GenerateMarkdown(bundleIn))); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "review_md", Path: mdPath})

		htmlPath := filepath.Join(outDir, "review.html")
		if err := writeFileMkdir(htmlPath, []byte(review.GenerateHTML(bundleIn))); err != nil {
			return diag.Envelope{}, err
		}
		artifacts = append(artifacts, diag.Artifact{Kind: "review_html", Path: htmlPath})
	}

	errs, warns, infos := diag.Counts(all)
	data := map[string]any{
		"out_dir":  outDir,
		"errors":   errs,
		"warnings": warns,
		"infos":    infos,
	}
	if simRes != nil {
		data["sim_passed"] = simRes.Passed
		data["sim_checks"] = len(simRes.Checks)
	}
	if rb != nil {
		drcErrs, _, _ := diag.Counts(drcDiags)
		data["drc_passed"] = drcErrs == 0
		data["tracks"] = rb.Stats.TrackCount
		data["vias"] = rb.Stats.ViaCount
	}
	return diag.Envelope{
		OK:          nl != nil && !diag.HasErrors(all),
		Command:     "build",
		Version:     model.Version,
		Diagnostics: nonNilDiags(all),
		Data:        data,
		Artifacts:   artifacts,
	}, nil
}
