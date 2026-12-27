package spice

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
	"github.com/robotfab/robotfab/internal/schema"
)

// ProbeBinding maps a logical testbench probe to its ngspice vector expression.
type ProbeBinding struct {
	Spec       model.ProbeSpec
	Expression string // e.g., "v(n_p3v3)", "@r_r1[i]", "@d_d1[id]", "i(v_in)"
}

// AnalysisPlan holds the resolved probe expressions and raw output filename for one analysis.
type AnalysisPlan struct {
	Spec    model.AnalysisSpec
	RawFile string
	Probes  []ProbeBinding
}

// GeneratedDeck is a self-contained, bit-for-bit reproducible ngspice deck.
type GeneratedDeck struct {
	DeckText  string
	Testbench *model.Testbench
	Schematic *model.CompiledNetlist
	Analyses  []AnalysisPlan
}

// LoadTestbench validates a Testbench YAML manifest against v0.1 JSON Schema and decodes it.
func LoadTestbench(path string) (*model.Testbench, []diag.Diagnostic, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read testbench %s: %w", path, err)
	}
	_, diags, err := schema.ValidateBytes(data, path, "testbench")
	if err != nil {
		return nil, nil, err
	}
	if diag.HasErrors(diags) {
		return nil, diags, nil
	}

	var tb model.Testbench
	if err := yaml.Unmarshal(data, &tb); err != nil {
		diags = append(diags, diag.Diagnostic{
			Code:     "SIM000",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("failed to decode testbench: %v", err),
			Location: diag.Location{File: path},
		})
		return nil, diags, nil
	}
	return &tb, diags, nil
}

// GenerateNetlist converts a CompiledNetlist, Component library, and Testbench
// into a self-contained, reproducible ngspice deck with all models inlined.
func GenerateNetlist(tb *model.Testbench, tbPath string, nl *model.CompiledNetlist, comps map[string]*model.Component) (*GeneratedDeck, []diag.Diagnostic, error) {
	var diags []diag.Diagnostic
	tbDir := filepath.Dir(tbPath)
	schDir := filepath.Dir(filepath.Join(tbDir, tb.Spec.Schematic))

	// Build net -> sanitized SPICE node lookup.
	nodeByNet := make(map[string]string, len(nl.Nets))
	for _, n := range nl.Nets {
		nodeByNet[n.Name] = SanitizeNode(n.Name, n.Class)
	}
	resolveNode := func(netName string) (string, bool) {
		if node, ok := nodeByNet[netName]; ok {
			return node, true
		}
		if strings.EqualFold(netName, "GND") || netName == "0" {
			return "0", true
		}
		return "", false
	}

	// Collect and inline unique model files deterministically.
	modelFiles := make(map[string]string) // resolved abs path -> display label
	addModelFile := func(rawPath string, bases ...string) {
		if rawPath == "" {
			return
		}
		if filepath.IsAbs(rawPath) {
			if _, err := os.Stat(rawPath); err == nil {
				modelFiles[filepath.Clean(rawPath)] = filepath.Base(rawPath)
				return
			}
		}
		for _, base := range bases {
			candidate := filepath.Clean(filepath.Join(base, rawPath))
			if _, err := os.Stat(candidate); err == nil {
				modelFiles[candidate] = filepath.Base(candidate)
				return
			}
		}
		diags = append(diags, diag.Diagnostic{
			Code:     "SIM002",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("SPICE model file %q not found", rawPath),
			Location: diag.Location{File: tbPath},
		})
	}

	for _, mf := range tb.Spec.Models {
		addModelFile(mf, tbDir, schDir)
	}

	// Sort instances by Ref for deterministic element order.
	instances := append([]model.CompiledInstance(nil), nl.Instances...)
	sort.Slice(instances, func(i, j int) bool {
		return instances[i].Ref < instances[j].Ref
	})

	var inlineBlocks []string
	var elemLines []string
	elemByRef := make(map[string]string) // Ref -> SPICE element name (e.g., "r_r1", "d_d1")
	elemKind := make(map[string]string)  // Ref -> primitive prefix lowercase ("r", "c", "l", "d", "x")

	for _, inst := range instances {
		if inst.DNP {
			elemLines = append(elemLines, fmt.Sprintf("* skipped %s (%s): DNP", inst.Ref, inst.Component))
			continue
		}
		def := comps[inst.Component]
		if def == nil || def.Spec.Spice == nil {
			elemLines = append(elemLines, fmt.Sprintf("* skipped %s (%s): no SPICE model binding", inst.Ref, inst.Component))
			continue
		}
		sp := def.Spec.Spice
		if sp.ModelFile != "" {
			addModelFile(sp.ModelFile, filepath.Join(schDir, "components"), schDir, tbDir)
		}
		if strings.TrimSpace(sp.InlineModel) != "" {
			inlineBlocks = append(inlineBlocks, fmt.Sprintf("* --- inline model: %s ---\n%s", inst.Component, strings.TrimSpace(sp.InlineModel)))
		}

		// Map pin number -> node name.
		pinNodes := make(map[string]string, len(inst.Pins))
		for _, p := range inst.Pins {
			if p.Net == "" {
				continue
			}
			if nd, ok := resolveNode(p.Net); ok {
				pinNodes[p.Number] = nd
			}
		}

		pinOrder := sp.PinOrder
		if len(pinOrder) == 0 {
			for _, p := range inst.Pins {
				pinOrder = append(pinOrder, p.Number)
			}
			sort.Strings(pinOrder)
		}
		nodes := make([]string, 0, len(pinOrder))
		missingPin := false
		for _, pnum := range pinOrder {
			nd, ok := pinNodes[pnum]
			if !ok {
				diags = append(diags, diag.Diagnostic{
					Code:     "SIM002",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("component %s pin %q is unconnected; cannot emit SPICE element", inst.Ref, pnum),
					Location: diag.Location{File: tbPath, Component: inst.Ref, Pin: pnum},
				})
				missingPin = true
				break
			}
			nodes = append(nodes, nd)
		}
		if missingPin {
			continue
		}

		switch sp.ModelType {
		case "primitive":
			prim := strings.ToUpper(strings.TrimSpace(sp.Primitive))
			if prim == "" {
				switch inst.Category {
				case "resistor":
					prim = "R"
				case "capacitor":
					prim = "C"
				case "inductor":
					prim = "L"
				case "diode", "led":
					prim = "D"
				}
			}
			val, err := NormalizeValue(inst.Value, inst.Category)
			if err != nil {
				diags = append(diags, diag.Diagnostic{
					Code:     "SIM002",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("component %s invalid SPICE value %q: %v", inst.Ref, inst.Value, err),
					Location: diag.Location{File: tbPath, Component: inst.Ref},
				})
				continue
			}
			name := fmt.Sprintf("%s_%s", prim, inst.Ref)
			elemLines = append(elemLines, fmt.Sprintf("%s %s %s", name, strings.Join(nodes, " "), val))
			elemByRef[inst.Ref] = strings.ToLower(name)
			elemKind[inst.Ref] = strings.ToLower(prim)

		case "model":
			prim := strings.ToUpper(strings.TrimSpace(sp.Primitive))
			if prim == "" {
				prim = "D"
			}
			modelName := strings.TrimSpace(sp.ModelName)
			if modelName == "" {
				modelName = strings.TrimSpace(sp.SubcktName)
			}
			if modelName == "" {
				diags = append(diags, diag.Diagnostic{
					Code:     "SIM002",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("component %s has model_type 'model' without model_name", inst.Ref),
					Location: diag.Location{File: tbPath, Component: inst.Ref},
				})
				continue
			}
			name := fmt.Sprintf("%s_%s", prim, inst.Ref)
			elemLines = append(elemLines, fmt.Sprintf("%s %s %s", name, strings.Join(nodes, " "), modelName))
			elemByRef[inst.Ref] = strings.ToLower(name)
			elemKind[inst.Ref] = strings.ToLower(prim)

		case "subckt":
			if sp.SubcktName == "" {
				diags = append(diags, diag.Diagnostic{
					Code:     "SIM002",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("component %s has model_type 'subckt' without subckt_name", inst.Ref),
					Location: diag.Location{File: tbPath, Component: inst.Ref},
				})
				continue
			}
			name := fmt.Sprintf("X_%s", inst.Ref)
			elemLines = append(elemLines, fmt.Sprintf("%s %s %s", name, strings.Join(nodes, " "), sp.SubcktName))
			elemByRef[inst.Ref] = strings.ToLower(name)
			elemKind[inst.Ref] = "x"
		}
	}

	// Emit stimuli deterministically (preserve order or sort by name? sort by name for reproducibility).
	stims := append([]model.StimulusSpec(nil), tb.Spec.Stimuli...)
	sort.Slice(stims, func(i, j int) bool {
		return stims[i].Name < stims[j].Name
	})

	stimElem := make(map[string]string, len(stims))
	stimKind := make(map[string]string, len(stims))
	var stimLines []string

	for _, st := range stims {
		pos, ok := resolveNode(st.PosNet)
		if !ok {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM002",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("stimulus %q pos_net %q not found in netlist", st.Name, st.PosNet),
				Location: diag.Location{File: tbPath, Net: st.PosNet},
			})
			continue
		}
		negName := st.NegNet
		if negName == "" {
			negName = "GND"
		}
		neg, ok := resolveNode(negName)
		if !ok {
			diags = append(diags, diag.Diagnostic{
				Code:     "SIM002",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("stimulus %q neg_net %q not found in netlist", st.Name, negName),
				Location: diag.Location{File: tbPath, Net: negName},
			})
			continue
		}

		switch st.Kind {
		case "vdc":
			val, _ := NormalizeValue(st.Value, "voltage")
			name := "V_" + st.Name
			stimLines = append(stimLines, fmt.Sprintf("%s %s %s DC %s", name, pos, neg, val))
			stimElem[st.Name] = strings.ToLower(name)
			stimKind[st.Name] = "v"

		case "vpulse":
			if st.Pulse == nil {
				diags = append(diags, diag.Diagnostic{
					Code:     "SIM002",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("stimulus %q kind vpulse requires pulse block", st.Name),
					Location: diag.Location{File: tbPath},
				})
				continue
			}
			p := st.Pulse
			name := "V_" + st.Name
			dcPart := ""
			if st.DC != "" {
				val, _ := NormalizeValue(st.DC, "voltage")
				dcPart = fmt.Sprintf("DC %s ", val)
			}
			stimLines = append(stimLines, fmt.Sprintf("%s %s %s %sPULSE(%g %g %s %s %s %s %s)", name, pos, neg, dcPart, p.V1, p.V2, p.TD, p.TR, p.TF, p.PW, p.Per))
			stimElem[st.Name] = strings.ToLower(name)
			stimKind[st.Name] = "v"

		case "vsine":
			if st.Sine == nil {
				diags = append(diags, diag.Diagnostic{
					Code:     "SIM002",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("stimulus %q kind vsine requires sine block", st.Name),
					Location: diag.Location{File: tbPath},
				})
				continue
			}
			sn := st.Sine
			name := "V_" + st.Name
			dcPart := ""
			if st.DC != "" {
				val, _ := NormalizeValue(st.DC, "voltage")
				dcPart = fmt.Sprintf("DC %s ", val)
			}
			if sn.TD != "" {
				stimLines = append(stimLines, fmt.Sprintf("%s %s %s %sSIN(%g %g %s %s)", name, pos, neg, dcPart, sn.VO, sn.VA, sn.Freq, sn.TD))
			} else {
				stimLines = append(stimLines, fmt.Sprintf("%s %s %s %sSIN(%g %g %s)", name, pos, neg, dcPart, sn.VO, sn.VA, sn.Freq))
			}
			stimElem[st.Name] = strings.ToLower(name)
			stimKind[st.Name] = "v"

		case "idc":
			val, _ := NormalizeValue(st.Value, "current")
			name := "I_" + st.Name
			stimLines = append(stimLines, fmt.Sprintf("%s %s %s DC %s", name, pos, neg, val))
			stimElem[st.Name] = strings.ToLower(name)
			stimKind[st.Name] = "i"

		case "resistor":
			val, _ := NormalizeValue(st.Value, "resistor")
			name := "R_" + st.Name
			stimLines = append(stimLines, fmt.Sprintf("%s %s %s %s", name, pos, neg, val))
			stimElem[st.Name] = strings.ToLower(name)
			stimKind[st.Name] = "r"

		case "capacitor":
			val, _ := NormalizeValue(st.Value, "capacitor")
			name := "C_" + st.Name
			stimLines = append(stimLines, fmt.Sprintf("%s %s %s %s", name, pos, neg, val))
			stimElem[st.Name] = strings.ToLower(name)
			stimKind[st.Name] = "c"
		}
	}

	// Build analysis plans and resolve probe vector expressions.
	saveSet := make(map[string]struct{})
	var plans []AnalysisPlan
	for _, a := range tb.Spec.Analyses {
		plan := AnalysisPlan{
			Spec:    a,
			RawFile: fmt.Sprintf("raw_%s.txt", a.ID),
		}
		for _, pr := range a.Probes {
			var expr string
			switch pr.Kind {
			case "voltage":
				nd, ok := resolveNode(pr.Target)
				if !ok {
					diags = append(diags, diag.Diagnostic{
						Code:     "SIM002",
						Severity: diag.SeverityError,
						Message:  fmt.Sprintf("analysis %q probe %q targets unknown net %q", a.ID, pr.Name, pr.Target),
						Location: diag.Location{File: tbPath, Net: pr.Target},
					})
					continue
				}
				expr = fmt.Sprintf("v(%s)", nd)

			case "current":
				if elem, ok := elemByRef[pr.Target]; ok {
					k := elemKind[pr.Target]
					switch k {
					case "d":
						expr = fmt.Sprintf("@%s[id]", elem)
					case "r", "c", "l":
						expr = fmt.Sprintf("@%s[i]", elem)
					default:
						expr = fmt.Sprintf("i(%s)", elem)
					}
					saveSet[expr] = struct{}{}
				} else if elem, ok := stimElem[pr.Target]; ok {
					k := stimKind[pr.Target]
					switch k {
					case "v":
						expr = fmt.Sprintf("i(%s)", elem)
					case "r", "c":
						expr = fmt.Sprintf("@%s[i]", elem)
					default:
						expr = fmt.Sprintf("i(%s)", elem)
					}
					saveSet[expr] = struct{}{}
				} else {
					diags = append(diags, diag.Diagnostic{
						Code:     "SIM002",
						Severity: diag.SeverityError,
						Message:  fmt.Sprintf("analysis %q probe %q targets unknown component/stimulus %q", a.ID, pr.Name, pr.Target),
						Location: diag.Location{File: tbPath, Component: pr.Target},
					})
					continue
				}
			}
			plan.Probes = append(plan.Probes, ProbeBinding{
				Spec:       pr,
				Expression: expr,
			})
		}
		plans = append(plans, plan)
	}

	if diag.HasErrors(diags) {
		diag.SortDiagnostics(diags)
		return nil, diags, nil
	}

	// Read and sort model files deterministically by basename, then content.
	type modelEntry struct {
		label   string
		content string
	}
	var loadedModels []modelEntry
	for absPath, label := range modelFiles {
		raw, err := os.ReadFile(absPath)
		if err != nil {
			return nil, diags, fmt.Errorf("read model file %s: %w", absPath, err)
		}
		loadedModels = append(loadedModels, modelEntry{
			label:   label,
			content: strings.TrimSpace(string(raw)),
		})
	}
	sort.Slice(loadedModels, func(i, j int) bool {
		if loadedModels[i].label != loadedModels[j].label {
			return loadedModels[i].label < loadedModels[j].label
		}
		return loadedModels[i].content < loadedModels[j].content
	})
	sort.Strings(inlineBlocks)

	// Assemble self-contained ngspice deck.
	var b strings.Builder
	fmt.Fprintf(&b, "* robotfab SPICE deck: %s (schematic: %s)\n", tb.Metadata.Name, nl.Metadata.Name)
	fmt.Fprintf(&b, "* Generated by robotfab v%s\n\n", model.Version)

	if len(loadedModels) > 0 || len(inlineBlocks) > 0 {
		b.WriteString("* === SPICE Models & Subcircuits ===\n")
		for _, m := range loadedModels {
			fmt.Fprintf(&b, "* --- model: %s ---\n%s\n\n", m.label, m.content)
		}
		for _, blk := range inlineBlocks {
			fmt.Fprintf(&b, "%s\n\n", blk)
		}
	}

	b.WriteString("* === Circuit Elements ===\n")
	for _, line := range elemLines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')

	if len(stimLines) > 0 {
		b.WriteString("* === Testbench Stimuli ===\n")
		for _, line := range stimLines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	// Build sorted save list for deterministic control section.
	saves := make([]string, 0, len(saveSet))
	for s := range saveSet {
		saves = append(saves, s)
	}
	sort.Strings(saves)

	b.WriteString(".control\n")
	b.WriteString("set noaskquit\n")
	b.WriteString("set wr_vecnames\n")
	b.WriteString("set wr_singlescale\n")
	if len(saves) > 0 {
		fmt.Fprintf(&b, "save all %s\n", strings.Join(saves, " "))
	} else {
		b.WriteString("save all\n")
	}

	for _, plan := range plans {
		a := plan.Spec
		switch a.Type {
		case "op":
			b.WriteString("op\n")
		case "tran":
			step := a.Step
			if step == "" {
				step = "10u"
			}
			stop := a.Stop
			if stop == "" {
				stop = "10m"
			}
			if a.Start != "" {
				fmt.Fprintf(&b, "tran %s %s %s\n", step, stop, a.Start)
			} else {
				fmt.Fprintf(&b, "tran %s %s\n", step, stop)
			}
		case "dc":
			src := a.Source
			if elem, ok := stimElem[src]; ok {
				src = elem
			}
			fmt.Fprintf(&b, "dc %s %s %s %s\n", src, a.SweepStart, a.SweepStop, a.SweepStep)
		case "ac":
			varType := a.Variation
			if varType == "" {
				varType = "dec"
			}
			pts := a.Points
			if pts <= 0 {
				pts = 20
			}
			fmt.Fprintf(&b, "ac %s %d %s %s\n", varType, pts, a.FStart, a.FStop)
		}

		exprs := make([]string, 0, len(plan.Probes))
		for _, pr := range plan.Probes {
			exprs = append(exprs, pr.Expression)
		}
		fmt.Fprintf(&b, "wrdata %s %s\n", plan.RawFile, strings.Join(exprs, " "))
	}

	b.WriteString(".endc\n")
	b.WriteString(".end\n")

	diag.SortDiagnostics(diags)
	return &GeneratedDeck{
		DeckText:  b.String(),
		Testbench: tb,
		Schematic: nl,
		Analyses:  plans,
	}, diags, nil
}
