package component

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

// LoadFile validates a component YAML file against the v0.1 Component schema,
// unmarshals it, and runs pin-map, footprint, rating, and SPICE sanity checks.
func LoadFile(path string) (*model.Component, []diag.Diagnostic, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read component %s: %w", path, err)
	}

	_, diags, err := schema.ValidateBytes(data, path, "component")
	if err != nil {
		return nil, nil, err
	}
	if diag.HasErrors(diags) {
		return nil, diags, nil
	}

	var comp model.Component
	if err := yaml.Unmarshal(data, &comp); err != nil {
		diags = append(diags, diag.Diagnostic{
			Code:     "CMP000",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("failed to decode component: %v", err),
			Location: diag.Location{File: path},
		})
		return nil, diags, nil
	}

	diags = append(diags, CheckSanity(&comp, path)...)
	diag.SortDiagnostics(diags)
	return &comp, diags, nil
}

// CheckSanity performs deterministic electrical and mechanical consistency checks
// on a parsed Component manifest.
func CheckSanity(comp *model.Component, source string) []diag.Diagnostic {
	var diags []diag.Diagnostic
	name := comp.Metadata.Name

	pinByNum := make(map[string]model.PinSpec, len(comp.Spec.Pins))
	pinNameTypes := make(map[string][]string, len(comp.Spec.Pins))

	for _, p := range comp.Spec.Pins {
		if _, dup := pinByNum[p.Number]; dup {
			diags = append(diags, diag.Diagnostic{
				Code:     "CMP001",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("component %q has duplicate pin number %q", name, p.Number),
				Location: diag.Location{File: source, Component: name, Pin: p.Number, Field: "/spec/pins"},
			})
		} else {
			pinByNum[p.Number] = p
		}

		pinNameTypes[p.Name] = append(pinNameTypes[p.Name], p.Type)

		if p.MinVoltage != nil && p.MaxVoltage != nil && *p.MinVoltage > *p.MaxVoltage {
			diags = append(diags, diag.Diagnostic{
				Code:     "CMP005",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("pin %s (%s) has min_voltage (%g) > max_voltage (%g)", p.Number, p.Name, *p.MinVoltage, *p.MaxVoltage),
				Location: diag.Location{File: source, Component: name, Pin: p.Number, Field: "/spec/pins"},
			})
		}
	}

	// CMP002: duplicate pin names.
	pinNames := make([]string, 0, len(pinNameTypes))
	for pn := range pinNameTypes {
		pinNames = append(pinNames, pn)
	}
	sort.Strings(pinNames)
	for _, pn := range pinNames {
		types := pinNameTypes[pn]
		if len(types) <= 1 {
			continue
		}
		allPower := true
		for _, t := range types {
			if t != "power_in" && t != "power_out" {
				allPower = false
				break
			}
		}
		sev := diag.SeverityWarning
		if allPower || strings.EqualFold(pn, "GND") || strings.EqualFold(pn, "NC") {
			sev = diag.SeverityInfo
		}
		diags = append(diags, diag.Diagnostic{
			Code:     "CMP002",
			Severity: sev,
			Message:  fmt.Sprintf("component %q has duplicate pin name %q (%d occurrences)", name, pn, len(types)),
			Location: diag.Location{File: source, Component: name, Pin: pn, Field: "/spec/pins"},
		})
	}

	// CMP003 & CMP004: footprint pad consistency.
	if len(comp.Spec.Footprint.Pads) > 0 {
		seenPads := make(map[string]struct{}, len(comp.Spec.Footprint.Pads))
		mappedPins := make(map[string]bool, len(comp.Spec.Pins))
		for _, pad := range comp.Spec.Footprint.Pads {
			if _, dup := seenPads[pad.Number]; dup {
				diags = append(diags, diag.Diagnostic{
					Code:     "CMP003",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("component %q footprint %q has duplicate pad number %q", name, comp.Spec.Footprint.Name, pad.Number),
					Location: diag.Location{File: source, Component: name, Pin: pad.Number, Field: "/spec/footprint/pads"},
				})
			}
			seenPads[pad.Number] = struct{}{}

			if _, exists := pinByNum[pad.Pin]; !exists {
				diags = append(diags, diag.Diagnostic{
					Code:     "CMP003",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("footprint pad %q references unknown pin number %q", pad.Number, pad.Pin),
					Location: diag.Location{File: source, Component: name, Pin: pad.Pin, Field: "/spec/footprint/pads"},
				})
			} else {
				mappedPins[pad.Pin] = true
			}
		}

		for _, p := range comp.Spec.Pins {
			if p.Type == "nc" {
				continue
			}
			if !mappedPins[p.Number] {
				diags = append(diags, diag.Diagnostic{
					Code:     "CMP004",
					Severity: diag.SeverityWarning,
					Message:  fmt.Sprintf("non-NC pin %s (%s) has no matching pad in footprint %q", p.Number, p.Name, comp.Spec.Footprint.Name),
					Location: diag.Location{File: source, Component: name, Pin: p.Number, Field: "/spec/footprint/pads"},
				})
			}
		}
	}

	// CMP005: component-level ratings sanity.
	if r := comp.Spec.Ratings; r != nil {
		if r.VCCMin != nil && r.VCCMax != nil && *r.VCCMin > *r.VCCMax {
			diags = append(diags, diag.Diagnostic{
				Code:     "CMP005",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("component %q has vcc_min (%g) > vcc_max (%g)", name, *r.VCCMin, *r.VCCMax),
				Location: diag.Location{File: source, Component: name, Field: "/spec/ratings"},
			})
		}
		if r.TempMinC != nil && r.TempMaxC != nil && *r.TempMinC > *r.TempMaxC {
			diags = append(diags, diag.Diagnostic{
				Code:     "CMP005",
				Severity: diag.SeverityError,
				Message:  fmt.Sprintf("component %q has temp_min_c (%g) > temp_max_c (%g)", name, *r.TempMinC, *r.TempMaxC),
				Location: diag.Location{File: source, Component: name, Field: "/spec/ratings"},
			})
		}
	}

	// CMP006: SPICE pin_order references valid pin numbers.
	if comp.Spec.Spice != nil {
		for _, pinNum := range comp.Spec.Spice.PinOrder {
			if _, exists := pinByNum[pinNum]; !exists {
				diags = append(diags, diag.Diagnostic{
					Code:     "CMP006",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("spice.pin_order references unknown pin number %q", pinNum),
					Location: diag.Location{File: source, Component: name, Pin: pinNum, Field: "/spec/spice/pin_order"},
				})
			}
		}
	}

	diag.SortDiagnostics(diags)
	return diags
}

// LoadLibrary scans directories (in sorted filename order) for Component YAML manifests.
func LoadLibrary(dirs []string) (map[string]*model.Component, []diag.Diagnostic, error) {
	lib := make(map[string]*model.Component)
	var diags []diag.Diagnostic

	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				diags = append(diags, diag.Diagnostic{
					Code:     "CMP007",
					Severity: diag.SeverityWarning,
					Message:  fmt.Sprintf("component library directory does not exist: %s", dir),
					Location: diag.Location{File: dir},
				})
				continue
			}
			return nil, diags, fmt.Errorf("read library dir %s: %w", dir, err)
		}

		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			lower := strings.ToLower(e.Name())
			if strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)

		for _, fname := range names {
			full := filepath.Join(dir, fname)
			data, err := os.ReadFile(full)
			if err != nil {
				return nil, diags, fmt.Errorf("read %s: %w", full, err)
			}
			var header struct {
				Kind string `yaml:"kind"`
			}
			if err := yaml.Unmarshal(data, &header); err != nil {
				diags = append(diags, diag.Diagnostic{
					Code:     "SCHEMA001",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("invalid YAML syntax: %v", err),
					Location: diag.Location{File: full},
				})
				continue
			}
			if header.Kind != "Component" {
				continue
			}

			comp, cdiags, err := LoadFile(full)
			if err != nil {
				return nil, diags, err
			}
			diags = append(diags, cdiags...)
			if comp == nil {
				continue
			}
			if _, exists := lib[comp.Metadata.Name]; exists {
				diags = append(diags, diag.Diagnostic{
					Code:     "CMP008",
					Severity: diag.SeverityError,
					Message:  fmt.Sprintf("duplicate component name %q in library", comp.Metadata.Name),
					Location: diag.Location{File: full, Component: comp.Metadata.Name},
				})
				continue
			}
			lib[comp.Metadata.Name] = comp
		}
	}

	diag.SortDiagnostics(diags)
	return lib, diags, nil
}
