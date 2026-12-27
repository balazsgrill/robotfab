package schematic

import (
	"strings"
	"testing"

	"github.com/robotfab/robotfab/internal/model"
)

func testLibs() map[string]*model.Component {
	return map[string]*model.Component{
		"resistor-0603": {
			APIVersion: model.APIVersion,
			Kind:       "Component",
			Metadata:   model.Metadata{Name: "resistor-0603"},
			Spec: model.ComponentSpec{
				Category: "resistor",
				Symbol:   model.SymbolSpec{Kind: "resistor", RefPrefix: "R"},
				Pins: []model.PinSpec{
					{Number: "1", Name: "1", Type: "passive"},
					{Number: "2", Name: "2", Type: "passive"},
				},
				Footprint: model.FootprintSpec{Name: "R_0603"},
			},
		},
		"led-0603": {
			APIVersion: model.APIVersion,
			Kind:       "Component",
			Metadata:   model.Metadata{Name: "led-0603"},
			Spec: model.ComponentSpec{
				Category: "led",
				Symbol:   model.SymbolSpec{Kind: "led", RefPrefix: "D"},
				Pins: []model.PinSpec{
					{Number: "1", Name: "A", Type: "passive"},
					{Number: "2", Name: "K", Type: "passive"},
				},
				Footprint: model.FootprintSpec{Name: "LED_0603"},
			},
		},
	}
}

func TestCompileAndBOMDeterminism(t *testing.T) {
	v33 := 3.3
	sch := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "led-test"},
		Spec: model.SchematicSpec{
			Components: []model.ComponentInstance{
				{Ref: "R2", Component: "resistor-0603", Value: "330R"},
				{Ref: "R1", Component: "resistor-0603", Value: "330R"},
				{Ref: "D1", Component: "led-0603", Value: "GREEN"},
			},
			Nets: []model.NetSpec{
				{Name: "GND", Class: "ground", Connections: []string{"D1.K", "R2.2"}},
				{Name: "+3V3", Class: "power", Voltage: &v33, External: true, Connections: []string{"R1.1", "R2.1"}},
				{Name: "LED_A", Class: "signal", Connections: []string{"R1.2", "D1.A"}},
			},
		},
	}

	nl, diags := Compile(sch, testLibs(), "test.yaml")
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
	if len(nl.Instances) != 3 || nl.Instances[0].Ref != "D1" || nl.Instances[1].Ref != "R1" {
		t.Fatalf("instances not sorted: %+v", nl.Instances)
	}
	if len(nl.BOM) != 2 {
		t.Fatalf("expected 2 BOM entries, got %+v", nl.BOM)
	}
	csv := FormatBOMCSV(nl.BOM)
	if !strings.Contains(csv, "R1 R2,2,resistor-0603,330R,R_0603") {
		t.Fatalf("unexpected BOM CSV:\n%s", csv)
	}
}

func TestCompileMissingComponentAndPin(t *testing.T) {
	sch := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "bad"},
		Spec: model.SchematicSpec{
			Components: []model.ComponentInstance{
				{Ref: "R1", Component: "resistor-0603", Value: "10k"},
				{Ref: "U1", Component: "missing-part"},
			},
			Nets: []model.NetSpec{
				{Name: "N1", Connections: []string{"R1.NOPE", "U1.1", "X9.1"}},
			},
		},
	}

	_, diags := Compile(sch, testLibs(), "bad.yaml")
	want := map[string]bool{"NET001": false, "ERC001": false, "ERC002": false}
	for _, d := range diags {
		if _, ok := want[d.Code]; ok {
			want[d.Code] = true
		}
	}
	for code, found := range want {
		if !found {
			t.Errorf("expected diagnostic %s, got %+v", code, diags)
		}
	}
}
