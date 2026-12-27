package review

import (
	"strings"
	"testing"

	"github.com/robotfab/robotfab/internal/model"
)

func TestGenerateMarkdownAndHTMLDeterministic(t *testing.T) {
	vMin, vMax := 3.23, 3.37
	in := BundleInput{
		Netlist: &model.CompiledNetlist{
			SchemaVersion: model.APIVersion,
			Metadata:      model.Metadata{Name: "ldo-3v3", Revision: "r1", Description: "5V to 3.3V regulator"},
			PowerRails:    []model.PowerRailSpec{{Net: "+3V3", Voltage: 3.3, Rationale: "Main MCU rail"}},
			Instances: []model.CompiledInstance{
				{Ref: "U1", Component: "ams1117-3.3", Value: "AMS1117-3.3", Footprint: "SOT-223", Rationale: "Low-cost linear regulator"},
			},
			Nets: []model.CompiledNet{
				{Name: "+3V3", Class: "power", Rationale: "Regulated output"},
			},
			BOM: []model.BOMEntry{
				{Refs: []string{"U1"}, Quantity: 1, Component: "ams1117-3.3", Value: "AMS1117-3.3", Footprint: "SOT-223"},
			},
			Assertions: []model.AssertionSpec{
				{ID: "VOUT", Description: "3.3V regulation tolerance", Net: "+3V3", Metric: "dc_voltage", Min: &vMin, Max: &vMax, Unit: "V"},
			},
		},
		SchematicSVG: `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`,
		PinoutSVGs:   map[string]string{"ams1117-3.3": `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`},
	}

	md1, md2 := GenerateMarkdown(in), GenerateMarkdown(in)
	if md1 != md2 {
		t.Fatal("markdown output not deterministic")
	}
	for _, want := range []string{"ldo-3v3", "All ERC checks passed", "Main MCU rail", "VOUT", "pinouts/ams1117-3.3.svg"} {
		if !strings.Contains(md1, want) {
			t.Errorf("markdown missing %q", want)
		}
	}

	h1, h2 := GenerateHTML(in), GenerateHTML(in)
	if h1 != h2 {
		t.Fatal("HTML output not deterministic")
	}
	for _, want := range []string{"<!DOCTYPE html>", "ERC: PASS", "Low-cost linear regulator", "AMS1117-3.3"} {
		if !strings.Contains(h1, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
}
