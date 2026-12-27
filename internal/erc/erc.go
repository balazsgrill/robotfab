package erc

import (
	"fmt"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

// Check runs deterministic Electrical Rules Checks (ERC001–ERC012) on a compiled netlist.
// Any existing compiler diagnostics should be passed in or merged separately; Check
// inspects both the compiled netlist and the original schematic (for ERC001/ERC002/ERC003/ERC010
// if called directly on raw structures).
func Check(nl *model.CompiledNetlist, sch *model.Schematic, comps map[string]*model.Component, source string) []diag.Diagnostic {
	var diags []diag.Diagnostic
	if nl == nil {
		return diags
	}

	// Index power rails by net name.
	railByNet := make(map[string]model.PowerRailSpec, len(nl.PowerRails))
	for _, r := range nl.PowerRails {
		railByNet[r.Net] = r
	}

	// Build pin lookup per instance for voltage checks.
	pinByRefNum := make(map[string]model.CompiledPin)
	for _, inst := range nl.Instances {
		// Build no_connect set (matches by pin name or pin number).
		ncSet := make(map[string]bool, len(inst.NoConnect))
		for _, tok := range inst.NoConnect {
			ncSet[tok] = true
		}

		// ERC012: passive missing value.
		if (inst.Category == "resistor" || inst.Category == "capacitor" || inst.Category == "inductor") && inst.Value == "" {
			diags = append(diags, diag.Diagnostic{
				Code:     "ERC012",
				Severity: diag.SeverityWarning,
				Message:  fmt.Sprintf("%s %s is missing a component value", inst.Category, inst.Ref),
				Location: diag.Location{File: source, Component: inst.Ref},
				Hint:     "Set spec.components[].value or define spec.default_value on the component",
			})
		}

		for _, p := range inst.Pins {
			pinByRefNum[inst.Ref+"\x00"+p.Number] = p

			if p.Net != "" {
				// ERC007: NC pin connected to a net.
				if p.Type == "nc" {
					diags = append(diags, diag.Diagnostic{
						Code:     "ERC007",
						Severity: diag.SeverityError,
						Message:  fmt.Sprintf("no-connect (nc) pin %s.%s (%s) is connected to net %q", inst.Ref, p.Number, p.Name, p.Net),
						Location: diag.Location{File: source, Component: inst.Ref, Pin: p.Name, Net: p.Net},
					})
				}
				continue
			}

			// Unconnected pin checks.
			if p.Type == "power_in" {
				// ERC005: unconnected power_in pin.
				diags = append(diags, diag.Diagnostic{
					Code:     "ERC005",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("power_in pin %s.%s (%s) is unconnected", inst.Ref, p.Number, p.Name),
					Location: diag.Location{File: source, Component: inst.Ref, Pin: p.Name},
					Hint:     fmt.Sprintf("Connect %s.%s to an appropriate power or ground net", inst.Ref, p.Name),
				})
				continue
			}

			if p.Type == "nc" || ncSet[p.Name] || ncSet[p.Number] {
				continue
			}

			// ERC009: unconnected non-NC pin.
			switch p.Type {
			case "input", "output", "bidirectional", "passive", "open_collector", "open_drain":
				diags = append(diags, diag.Diagnostic{
					Code:     "ERC009",
					Severity: diag.SeverityWarning,
					Message:  fmt.Sprintf("pin %s.%s (%s, type %s) is unconnected", inst.Ref, p.Number, p.Name, p.Type),
					Location: diag.Location{File: source, Component: inst.Ref, Pin: p.Name},
					Hint:     fmt.Sprintf("Connect the pin or explicitly mark %q in %s.no_connect", p.Name, inst.Ref),
				})
			}
		}
	}

	// Net-level rules: ERC004, ERC006, ERC008, ERC011.
	for _, net := range nl.Nets {
		external := net.External
		var railVoltage *float64 = net.Voltage
		if r, ok := railByNet[net.Name]; ok {
			if r.External {
				external = true
			}
			if railVoltage == nil {
				v := r.Voltage
				railVoltage = &v
			}
		}

		// ERC008: single-pin dangling net (unless external).
		if len(net.Connections) == 1 && !external {
			c := net.Connections[0]
			diags = append(diags, diag.Diagnostic{
				Code:     "ERC008",
				Severity: diag.SeverityWarning,
				Message:  fmt.Sprintf("net %q has only one connected pin (%s.%s)", net.Name, c.Ref, c.PinName),
				Location: diag.Location{File: source, Component: c.Ref, Pin: c.PinName, Net: net.Name},
				Hint:     "Connect another pin or mark the net external: true if it terminates off-board",
			})
		}

		// Tally pin types on distinct component instances.
		driverRefs := make(map[string]string) // ref -> driver type ("output" | "power_out")
		hasPowerIn := false
		hasPowerOut := false
		hasInput := false
		hasInputSource := false

		for _, c := range net.Connections {
			switch c.PinType {
			case "power_out":
				hasPowerOut = true
				hasInputSource = true
				if _, exists := driverRefs[c.Ref]; !exists {
					driverRefs[c.Ref] = "power_out"
				}
			case "output":
				hasInputSource = true
				if _, exists := driverRefs[c.Ref]; !exists {
					driverRefs[c.Ref] = "output"
				}
			case "power_in":
				hasPowerIn = true
			case "input":
				hasInput = true
			case "bidirectional", "passive", "open_collector", "open_drain":
				hasInputSource = true
			}

			// ERC011: voltage compatibility check.
			if railVoltage != nil {
				pin := pinByRefNum[c.Ref+"\x00"+c.PinNumber]
				if pin.MaxVoltage != nil && *railVoltage > *pin.MaxVoltage {
					diags = append(diags, diag.Diagnostic{
						Code:     "ERC011",
						Severity: diag.SeverityError,
						Message:  fmt.Sprintf("net %q voltage (%gV) exceeds %s.%s (%s) max_voltage (%gV)", net.Name, *railVoltage, c.Ref, c.PinNumber, c.PinName, *pin.MaxVoltage),
						Location: diag.Location{File: source, Component: c.Ref, Pin: c.PinName, Net: net.Name},
					})
				}
				if pin.MinVoltage != nil && *railVoltage < *pin.MinVoltage {
					diags = append(diags, diag.Diagnostic{
						Code:     "ERC011",
						Severity: diag.SeverityWarning,
						Message:  fmt.Sprintf("net %q voltage (%gV) is below %s.%s (%s) min_voltage (%gV)", net.Name, *railVoltage, c.Ref, c.PinNumber, c.PinName, *pin.MinVoltage),
						Location: diag.Location{File: source, Component: c.Ref, Pin: c.PinName, Net: net.Name},
					})
				}
			}
		}

		// ERC004: multiple driving outputs on same net.
		if len(driverRefs) >= 2 {
			diags = append(diags, diag.Diagnostic{
				Code:     "ERC004",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("net %q has %d driving output pins from distinct components", net.Name, len(driverRefs)),
				Location: diag.Location{File: source, Net: net.Name},
			})
		}

		// ERC006: undriven power or input net.
		if hasPowerIn && !hasPowerOut && net.Class != "ground" && !external {
			diags = append(diags, diag.Diagnostic{
				Code:     "ERC006",
				Severity: diag.SeverityWarning,
				Message:  fmt.Sprintf("power net %q feeds power_in pin(s) but has no power_out driver and is not marked external", net.Name),
				Location: diag.Location{File: source, Net: net.Name},
				Hint:     "Add a regulator/power_out driver or mark the net or power_rail as external: true",
			})
		} else if hasInput && !hasInputSource && !external {
			diags = append(diags, diag.Diagnostic{
				Code:     "ERC006",
				Severity: diag.SeverityWarning,
				Message:  fmt.Sprintf("net %q feeds input pin(s) with no output/passive driver and is not marked external", net.Name),
				Location: diag.Location{File: source, Net: net.Name},
			})
		}
	}

	diag.SortDiagnostics(diags)
	return diags
}

// MergeUnique combines compiler and ERC diagnostics without duplicating identical entries.
func MergeUnique(groups ...[]diag.Diagnostic) []diag.Diagnostic {
	type key struct {
		code, sev, file, comp, pin, net, field, msg string
	}
	seen := make(map[key]struct{})
	var out []diag.Diagnostic
	for _, g := range groups {
		for _, d := range g {
			k := key{
				code: d.Code, sev: string(d.Severity),
				file: d.Location.File, comp: d.Location.Component,
				pin: d.Location.Pin, net: d.Location.Net,
				field: d.Location.Field, msg: d.Message,
			}
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			out = append(out, d)
		}
	}
	diag.SortDiagnostics(out)
	return out
}
