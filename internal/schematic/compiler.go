package schematic

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/robotfab/robotfab/internal/component"
	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
	"github.com/robotfab/robotfab/internal/schema"
)

// CompileFile validates, loads component libraries, resolves pin connections,
// and produces a deterministically ordered CompiledNetlist and BOM.
func CompileFile(schematicPath string, extraLibDirs []string) (*model.CompiledNetlist, *model.Schematic, map[string]*model.Component, []diag.Diagnostic, error) {
	data, err := os.ReadFile(schematicPath)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read schematic %s: %w", schematicPath, err)
	}

	_, diags, err := schema.ValidateBytes(data, schematicPath, "schematic")
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if diag.HasErrors(diags) {
		return nil, nil, nil, diags, nil
	}

	var sch model.Schematic
	if err := yaml.Unmarshal(data, &sch); err != nil {
		diags = append(diags, diag.Diagnostic{
			Code:     "NET000",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("failed to decode schematic: %v", err),
			Location: diag.Location{File: schematicPath},
		})
		return nil, nil, nil, diags, nil
	}

	baseDir := filepath.Dir(schematicPath)
	libDirs := resolveLibraryDirs(baseDir, sch.Spec.Libraries, extraLibDirs)

	comps, ldiags, err := component.LoadLibrary(libDirs)
	if err != nil {
		return nil, &sch, nil, diags, err
	}
	diags = append(diags, ldiags...)

	nl, cdiags := Compile(&sch, comps, schematicPath)
	diags = append(diags, cdiags...)
	diag.SortDiagnostics(diags)
	return nl, &sch, comps, diags, nil
}

func resolveLibraryDirs(baseDir string, specDirs []string, extraDirs []string) []string {
	dirs := make([]string, 0, len(specDirs)+len(extraDirs)+1)
	seen := make(map[string]struct{})
	add := func(d string) {
		clean := filepath.Clean(d)
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		dirs = append(dirs, clean)
	}

	if len(specDirs) == 0 {
		add(filepath.Join(baseDir, "components"))
	} else {
		for _, d := range specDirs {
			if filepath.IsAbs(d) {
				add(d)
			} else {
				add(filepath.Join(baseDir, d))
			}
		}
	}
	for _, d := range extraDirs {
		add(d)
	}
	return dirs
}

// Compile converts a parsed Schematic and Component library map into a
// canonical CompiledNetlist, collecting compiler and pin-resolution diagnostics.
func Compile(sch *model.Schematic, comps map[string]*model.Component, source string) (*model.CompiledNetlist, []diag.Diagnostic) {
	var diags []diag.Diagnostic

	// Rail voltage lookup.
	railByNet := make(map[string]model.PowerRailSpec, len(sch.Spec.PowerRails))
	rails := append([]model.PowerRailSpec(nil), sch.Spec.PowerRails...)
	sort.Slice(rails, func(i, j int) bool {
		return rails[i].Net < rails[j].Net
	})
	for _, r := range rails {
		railByNet[r.Net] = r
	}

	// Build instances and detect duplicate designators (ERC010).
	instByRef := make(map[string]*model.CompiledInstance, len(sch.Spec.Components))
	compByRef := make(map[string]*model.Component, len(sch.Spec.Components))

	for _, c := range sch.Spec.Components {
		if _, dup := instByRef[c.Ref]; dup {
			diags = append(diags, diag.Diagnostic{
				Code:     "ERC010",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("duplicate component designator %q", c.Ref),
				Location: diag.Location{File: source, Component: c.Ref},
			})
			continue
		}

		def, ok := comps[c.Component]
		if !ok {
			diags = append(diags, diag.Diagnostic{
				Code:     "NET001",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("component %q referenced by %s not found in libraries", c.Component, c.Ref),
				Location: diag.Location{File: source, Component: c.Ref},
				Hint:     "Add the component YAML manifest to ./components or pass --lib <dir>",
			})
			continue
		}

		val := c.Value
		if val == "" {
			val = def.Spec.DefaultValue
		}
		mpn := c.MPN
		if mpn == "" {
			mpn = def.Spec.MPN
		}

		pins := make([]model.CompiledPin, len(def.Spec.Pins))
		for i, p := range def.Spec.Pins {
			pins[i] = model.CompiledPin{
				Number:     p.Number,
				Name:       p.Name,
				Type:       p.Type,
				MinVoltage: p.MinVoltage,
				MaxVoltage: p.MaxVoltage,
			}
		}
		sort.Slice(pins, func(i, j int) bool {
			return pins[i].Number < pins[j].Number
		})

		nc := append([]string(nil), c.NoConnect...)
		sort.Strings(nc)

		inst := &model.CompiledInstance{
			Ref:       c.Ref,
			Component: c.Component,
			Category:  def.Spec.Category,
			Value:     val,
			Footprint: def.Spec.Footprint.Name,
			MPN:       mpn,
			DNP:       c.DNP,
			Group:     c.Group,
			NoConnect: nc,
			Rationale: c.Rationale,
			Pins:      pins,
		}
		instByRef[c.Ref] = inst
		compByRef[c.Ref] = def
	}

	// Build nets and resolve REF.PIN connections.
	seenNets := make(map[string]struct{}, len(sch.Spec.Nets))
	nets := make([]model.CompiledNet, 0, len(sch.Spec.Nets))
	pinNetAssigned := make(map[string]string) // key: REF\x00PIN_NUM -> net name

	for _, n := range sch.Spec.Nets {
		if _, dup := seenNets[n.Name]; dup {
			diags = append(diags, diag.Diagnostic{
				Code:     "NET002",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("duplicate net name %q", n.Name),
				Location: diag.Location{File: source, Net: n.Name},
			})
			continue
		}
		seenNets[n.Name] = struct{}{}

		class := n.Class
		if class == "" {
			class = "signal"
		}
		voltage := n.Voltage
		external := n.External
		if r, ok := railByNet[n.Name]; ok {
			if voltage == nil {
				v := r.Voltage
				voltage = &v
			}
			if r.External {
				external = true
			}
			if class == "signal" && r.Voltage != 0 {
				class = "power"
			}
		}

		conns := make([]model.PinRef, 0, len(n.Connections))
		for _, raw := range n.Connections {
			parts := strings.SplitN(raw, ".", 2)
			if len(parts) != 2 {
				diags = append(diags, diag.Diagnostic{
					Code:     "NET003",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("invalid connection syntax %q on net %q (expected REF.PIN)", raw, n.Name),
					Location: diag.Location{File: source, Net: n.Name},
				})
				continue
			}
			ref, pinToken := parts[0], parts[1]

			inst, ok := instByRef[ref]
			if !ok {
				// Avoid emitting ERC001 if component manifest was missing (NET001 already emitted)
				hasMissingDef := false
				for _, sc := range sch.Spec.Components {
					if sc.Ref == ref {
						if _, found := comps[sc.Component]; !found {
							hasMissingDef = true
							break
						}
					}
				}
				if !hasMissingDef {
					diags = append(diags, diag.Diagnostic{
						Code:     "ERC001",
						Severity: diag.SeverityError,
						Message:  fmt.Sprintf("net %q references unknown component %q", n.Name, ref),
						Location: diag.Location{File: source, Component: ref, Net: n.Name},
					})
				}
				continue
			}

			pinIdx, resolveDiag := resolvePin(inst, pinToken, source, n.Name)
			if resolveDiag != nil {
				diags = append(diags, *resolveDiag)
				continue
			}

			p := &inst.Pins[pinIdx]
			key := ref + "\x00" + p.Number
			if prev, already := pinNetAssigned[key]; already && prev != n.Name {
				diags = append(diags, diag.Diagnostic{
					Code:     "ERC003",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("pin %s.%s (%s) is connected to multiple nets (%q and %q)", ref, p.Number, p.Name, prev, n.Name),
					Location: diag.Location{File: source, Component: ref, Pin: p.Name, Net: n.Name},
				})
			} else {
				pinNetAssigned[key] = n.Name
				p.Net = n.Name
			}

			conns = append(conns, model.PinRef{
				Ref:       ref,
				PinNumber: p.Number,
				PinName:   p.Name,
				PinType:   p.Type,
			})
		}

		sort.Slice(conns, func(i, j int) bool {
			if conns[i].Ref != conns[j].Ref {
				return conns[i].Ref < conns[j].Ref
			}
			return conns[i].PinNumber < conns[j].PinNumber
		})

		nets = append(nets, model.CompiledNet{
			Name:        n.Name,
			Class:       class,
			Scope:       n.Scope,
			Voltage:     voltage,
			External:    external,
			Rationale:   n.Rationale,
			Connections: conns,
		})
	}

	sort.Slice(nets, func(i, j int) bool {
		return nets[i].Name < nets[j].Name
	})

	refs := make([]string, 0, len(instByRef))
	for ref := range instByRef {
		refs = append(refs, ref)
	}
	sort.Strings(refs)

	instances := make([]model.CompiledInstance, 0, len(refs))
	for _, ref := range refs {
		instances = append(instances, *instByRef[ref])
	}

	assertions := append([]model.AssertionSpec(nil), sch.Spec.Assertions...)
	sort.Slice(assertions, func(i, j int) bool {
		return assertions[i].ID < assertions[j].ID
	})

	nl := &model.CompiledNetlist{
		SchemaVersion: model.APIVersion,
		Metadata:      sch.Metadata,
		Zones:         append([]model.SchematicZoneSpec(nil), sch.Spec.Zones...),
		PowerRails:    rails,
		Instances:     instances,
		Nets:          nets,
		BOM:           buildBOM(instances),
		Assertions:    assertions,
	}

	diag.SortDiagnostics(diags)
	return nl, diags
}

func resolvePin(inst *model.CompiledInstance, token string, source, netName string) (int, *diag.Diagnostic) {
	// Match by pin name first.
	var nameMatches []int
	for i, p := range inst.Pins {
		if p.Name == token {
			nameMatches = append(nameMatches, i)
		}
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], nil
	}
	if len(nameMatches) > 1 {
		d := diag.Diagnostic{
			Code:     "NET003",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("ambiguous pin name %q on component %s (%d pins share this name); reference by pin number instead", token, inst.Ref, len(nameMatches)),
			Location: diag.Location{File: source, Component: inst.Ref, Pin: token, Net: netName},
		}
		return -1, &d
	}

	// Fallback: match by pin number.
	for i, p := range inst.Pins {
		if p.Number == token {
			return i, nil
		}
	}

	d := diag.Diagnostic{
		Code:     "ERC002",
		Severity: diag.SeverityError,
		Message:  fmt.Sprintf("component %s (%s) has no pin named or numbered %q", inst.Ref, inst.Component, token),
		Location: diag.Location{File: source, Component: inst.Ref, Pin: token, Net: netName},
	}
	return -1, &d
}

type bomKey struct {
	component string
	value     string
	footprint string
	mpn       string
	dnp       bool
}

func buildBOM(instances []model.CompiledInstance) []model.BOMEntry {
	groups := make(map[bomKey][]string)
	for _, inst := range instances {
		k := bomKey{
			component: inst.Component,
			value:     inst.Value,
			footprint: inst.Footprint,
			mpn:       inst.MPN,
			dnp:       inst.DNP,
		}
		groups[k] = append(groups[k], inst.Ref)
	}

	entries := make([]model.BOMEntry, 0, len(groups))
	for k, refs := range groups {
		sort.Strings(refs)
		entries = append(entries, model.BOMEntry{
			Refs:      refs,
			Quantity:  len(refs),
			Component: k.component,
			Value:     k.value,
			Footprint: k.footprint,
			MPN:       k.mpn,
			DNP:       k.dnp,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Component != entries[j].Component {
			return entries[i].Component < entries[j].Component
		}
		if entries[i].Value != entries[j].Value {
			return entries[i].Value < entries[j].Value
		}
		if entries[i].Footprint != entries[j].Footprint {
			return entries[i].Footprint < entries[j].Footprint
		}
		if entries[i].MPN != entries[j].MPN {
			return entries[i].MPN < entries[j].MPN
		}
		return !entries[i].DNP && entries[j].DNP
	})
	return entries
}

// FormatBOMCSV formats the BOM deterministically as RFC 4180 CSV.
func FormatBOMCSV(bom []model.BOMEntry) string {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Designators", "Quantity", "Component", "Value", "Footprint", "MPN", "DNP"})
	for _, e := range bom {
		dnp := "false"
		if e.DNP {
			dnp = "true"
		}
		_ = w.Write([]string{
			strings.Join(e.Refs, " "),
			fmt.Sprintf("%d", e.Quantity),
			e.Component,
			e.Value,
			e.Footprint,
			e.MPN,
			dnp,
		})
	}
	w.Flush()
	return buf.String()
}
