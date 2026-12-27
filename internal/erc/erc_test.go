package erc

import (
	"testing"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
	"github.com/robotfab/robotfab/internal/schematic"
)

func f64(v float64) *float64 { return &v }

func sampleLib() map[string]*model.Component {
	return map[string]*model.Component{
		"ldo": {
			APIVersion: model.APIVersion,
			Kind:       "Component",
			Metadata:   model.Metadata{Name: "ldo"},
			Spec: model.ComponentSpec{
				Category: "ic",
				Symbol:   model.SymbolSpec{Kind: "ic", RefPrefix: "U"},
				Pins: []model.PinSpec{
					{Number: "1", Name: "GND", Type: "power_in"},
					{Number: "2", Name: "VOUT", Type: "power_out"},
					{Number: "3", Name: "VIN", Type: "power_in", MinVoltage: f64(4.5), MaxVoltage: f64(15)},
					{Number: "4", Name: "EN", Type: "input"},
					{Number: "5", Name: "NC_PIN", Type: "nc"},
					{Number: "6", Name: "OUT", Type: "output"},
				},
				Footprint: model.FootprintSpec{Name: "SOT23-6"},
			},
		},
		"res": {
			APIVersion: model.APIVersion,
			Kind:       "Component",
			Metadata:   model.Metadata{Name: "res"},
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
	}
}

func hasCode(ds []diag.Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}

func TestERCCleanPasses(t *testing.T) {
	sch := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "clean"},
		Spec: model.SchematicSpec{
			PowerRails: []model.PowerRailSpec{
				{Net: "+5V", Voltage: 5.0, External: true},
				{Net: "+3V3", Voltage: 3.3},
			},
			Components: []model.ComponentInstance{
				{Ref: "U1", Component: "ldo", NoConnect: []string{"OUT"}},
				{Ref: "R1", Component: "res", Value: "10k"},
			},
			Nets: []model.NetSpec{
				{Name: "GND", Class: "ground", Connections: []string{"U1.GND", "R1.2"}},
				{Name: "+5V", Class: "power", External: true, Connections: []string{"U1.VIN", "U1.EN"}},
				{Name: "+3V3", Class: "power", Connections: []string{"U1.VOUT", "R1.1"}},
			},
		},
	}
	lib := sampleLib()
	nl, cdiags := schematic.Compile(sch, lib, "clean.yaml")
	all := MergeUnique(cdiags, Check(nl, sch, lib, "clean.yaml"))
	if len(all) != 0 {
		t.Fatalf("expected 0 diagnostics, got %+v", all)
	}
}

func TestERCAllRulesTriggered(t *testing.T) {
	lib := sampleLib()

	// Test ERC001, ERC002, ERC003, ERC010 via compiler + ERC.
	schStruct := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "bad-struct"},
		Spec: model.SchematicSpec{
			Components: []model.ComponentInstance{
				{Ref: "U1", Component: "ldo"},
				{Ref: "U1", Component: "ldo"}, // ERC010
			},
			Nets: []model.NetSpec{
				{Name: "N1", Connections: []string{"U9.1", "U1.NOPE", "U1.VIN"}}, // ERC001, ERC002
				{Name: "N2", Connections: []string{"U1.VIN"}},                   // ERC003, ERC008
			},
		},
	}
	nl1, cd1 := schematic.Compile(schStruct, lib, "bad1.yaml")
	d1 := MergeUnique(cd1, Check(nl1, schStruct, lib, "bad1.yaml"))
	for _, code := range []string{"ERC001", "ERC002", "ERC003", "ERC008", "ERC010"} {
		if !hasCode(d1, code) {
			t.Errorf("expected %s in %+v", code, d1)
		}
	}

	// Test ERC004, ERC005, ERC006, ERC007, ERC009, ERC011, ERC012.
	schElec := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "bad-elec"},
		Spec: model.SchematicSpec{
			PowerRails: []model.PowerRailSpec{
				{Net: "+24V", Voltage: 24.0}, // exceeds 15V max_voltage, also undriven
			},
			Components: []model.ComponentInstance{
				{Ref: "U1", Component: "ldo"},
				{Ref: "U2", Component: "ldo"},
				{Ref: "R1", Component: "res"}, // missing value (ERC012)
			},
			Nets: []model.NetSpec{
				{Name: "+24V", Class: "power", Connections: []string{"U1.VIN"}},           // ERC006, ERC008, ERC011
				{Name: "CLASH", Class: "signal", Connections: []string{"U1.OUT", "U2.OUT"}}, // ERC004
				{Name: "BADNC", Class: "signal", Connections: []string{"U1.NC_PIN", "R1.1"}}, // ERC007
				{Name: "FLOAT_IN", Class: "signal", Connections: []string{"U1.EN"}},      // ERC006, ERC008
			},
		},
	}
	nl2, cd2 := schematic.Compile(schElec, lib, "bad2.yaml")
	d2 := MergeUnique(cd2, Check(nl2, schElec, lib, "bad2.yaml"))
	for _, code := range []string{"ERC004", "ERC005", "ERC006", "ERC007", "ERC008", "ERC009", "ERC011", "ERC012"} {
		if !hasCode(d2, code) {
			t.Errorf("expected %s in %+v", code, d2)
		}
	}
}
