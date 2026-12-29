package render

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/robotfab/robotfab/internal/model"
	"github.com/robotfab/robotfab/internal/schematic"
)

func TestPinoutAndSchematicSVGDeterministicAndValidXML(t *testing.T) {
	ldo := &model.Component{
		APIVersion: model.APIVersion,
		Kind:       "Component",
		Metadata:   model.Metadata{Name: "ams1117-3.3"},
		Spec: model.ComponentSpec{
			Category: "ic",
			Symbol:   model.SymbolSpec{Kind: "ic", RefPrefix: "U"},
			Pins: []model.PinSpec{
				{Number: "1", Name: "GND", Type: "power_in", Side: "bottom"},
				{Number: "2", Name: "VOUT", Type: "power_out", Side: "right"},
				{Number: "3", Name: "VIN", Type: "power_in", Side: "left"},
			},
			Footprint: model.FootprintSpec{Name: "SOT-223"},
		},
	}
	res := &model.Component{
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
	}
	comps := map[string]*model.Component{
		"ams1117-3.3":   ldo,
		"resistor-0603": res,
	}

	p1 := RenderPinoutSVG(ldo)
	p2 := RenderPinoutSVG(ldo)
	if p1 != p2 {
		t.Fatal("pinout SVG is not deterministic")
	}
	if err := xml.Unmarshal([]byte(p1), new(any)); err != nil {
		t.Fatalf("pinout SVG is not valid XML: %v", err)
	}
	if strings.Contains(p1, "NaN") || strings.Contains(p1, "Inf") {
		t.Fatal("pinout SVG contains NaN or Inf")
	}

	sch := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "ldo-demo", Revision: "r1"},
		Spec: model.SchematicSpec{
			PowerRails: []model.PowerRailSpec{
				{Net: "+5V_IN", Voltage: 5, External: true},
				{Net: "+3V3", Voltage: 3.3},
			},
			Components: []model.ComponentInstance{
				{Ref: "U1", Component: "ams1117-3.3", Value: "AMS1117-3.3"},
				{Ref: "R1", Component: "resistor-0603", Value: "330R"},
			},
			Nets: []model.NetSpec{
				{Name: "+5V_IN", Class: "power", External: true, Connections: []string{"U1.VIN"}},
				{Name: "+3V3", Class: "power", Connections: []string{"U1.VOUT", "R1.1"}},
				{Name: "GND", Class: "ground", Connections: []string{"U1.GND", "R1.2"}},
			},
		},
	}
	nl, diags := schematic.Compile(sch, comps, "demo.yaml")
	if len(diags) != 0 {
		t.Fatalf("unexpected compile diags: %+v", diags)
	}

	s1 := RenderSchematicSVG(nl, comps, nil)
	s2 := RenderSchematicSVG(nl, comps, nil)
	if s1 != s2 {
		t.Fatal("schematic SVG is not deterministic")
	}
	if err := xml.Unmarshal([]byte(s1), new(any)); err != nil {
		t.Fatalf("schematic SVG is not valid XML: %v", err)
	}
	for _, want := range []string{"U1", "R1", "330R", "+5V_IN", "+3V3", "ERC: PASS"} {
		if !strings.Contains(s1, want) {
			t.Errorf("expected schematic SVG to contain %q", want)
		}
	}
}

func TestWaveformSVGDeterministicAndMultiSubplot(t *testing.T) {
	minV, maxV := 3.23, 3.37
	ws := &model.WaveformSeries{
		AnalysisID:   "startup",
		AnalysisType: "tran",
		XLabel:       "time",
		XUnit:        "s",
		X:            []float64{0, 0.001, 0.002, 0.003, 0.004},
		Traces: []model.Trace{
			{Name: "v_3v3", Kind: "voltage", Target: "+3V3", Unit: "V", Values: []float64{0, 1.5, 3.28, 3.30, 3.30}},
			{Name: "i_led", Kind: "current", Target: "R1", Unit: "A", Values: []float64{0, 0.0005, 0.0038, 0.0039, 0.0039}},
		},
	}
	checks := []model.CheckResult{
		{ID: "VOUT", Analysis: "startup", Probe: "v_3v3", Metric: "final", Unit: "V", Min: &minV, Max: &maxV, Passed: true},
	}

	w1 := RenderWaveformSVG(ws, checks)
	w2 := RenderWaveformSVG(ws, checks)
	if w1 != w2 {
		t.Fatal("waveform SVG is not deterministic")
	}
	if err := xml.Unmarshal([]byte(w1), new(any)); err != nil {
		t.Fatalf("waveform SVG is not valid XML: %v", err)
	}
	for _, want := range []string{"Voltage Traces", "Current Traces (mA)", "VOUT min", "VOUT max"} {
		if !strings.Contains(w1, want) {
			t.Errorf("expected waveform SVG to contain %q", want)
		}
	}
}

func TestPCBSVGDeterministicAndValidXML(t *testing.T) {
	drill := 1.0
	rb := &model.RoutedBoard{
		Metadata:    model.Metadata{Name: "demo-pcb"},
		Layers:      2,
		ThicknessMM: 1.6,
		Outline:     model.OutlineSpec{Width: 35, Height: 25},
		Footprints: []model.PlacedFootprint{
			{
				Ref: "J1", XMM: 5, YMM: 12.5, Side: "top",
				CourtyardMM: model.CourtyardSpec{Width: 4, Height: 6},
				Pads: []model.BoardPad{
					{Number: "1", Net: "+5V", XMM: 5, YMM: 11.23, WidthMM: 1.7, HeightMM: 1.7, Shape: "rect", DrillMM: &drill, ThroughHole: true, Layer: "*.Cu"},
				},
			},
		},
		Tracks: []model.TrackSegment{
			{Net: "+5V", Layer: "F.Cu", WidthMM: 0.6, X1MM: 5, Y1MM: 11.23, X2MM: 15, Y2MM: 11.23},
		},
		Vias: []model.Via{
			{Net: "+5V", XMM: 15, YMM: 11.23, DrillMM: 0.3, DiameterMM: 0.6, FromLayer: "F.Cu", ToLayer: "B.Cu"},
		},
	}

	s1 := RenderPCBSVG(rb, nil, "all")
	s2 := RenderPCBSVG(rb, nil, "all")
	if s1 != s2 {
		t.Fatal("PCB SVG is not deterministic")
	}
	if err := xml.Unmarshal([]byte(s1), new(any)); err != nil {
		t.Fatalf("PCB SVG is not valid XML: %v", err)
	}
	for _, want := range []string{"demo-pcb", "J1", "DRC: PASS"} {
		if !strings.Contains(s1, want) {
			t.Errorf("expected PCB SVG to contain %q", want)
		}
	}
}

func TestSchematicZonesNamedNetsAndNoConnectX(t *testing.T) {
	res := &model.Component{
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
	}
	ic := &model.Component{
		APIVersion: model.APIVersion,
		Kind:       "Component",
		Metadata:   model.Metadata{Name: "ic"},
		Spec: model.ComponentSpec{
			Category: "ic",
			Symbol:   model.SymbolSpec{Kind: "ic", RefPrefix: "U"},
			Pins: []model.PinSpec{
				{Number: "1", Name: "IN", Type: "input", Side: "left"},
				{Number: "2", Name: "OUT", Type: "output", Side: "right"},
				{Number: "3", Name: "NC", Type: "nc", Side: "right"},
			},
			Footprint: model.FootprintSpec{Name: "SOT23"},
		},
	}
	comps := map[string]*model.Component{"res": res, "ic": ic}
	sch := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "zoned-test"},
		Spec: model.SchematicSpec{
			Zones: []model.SchematicZoneSpec{
				{ID: "front", Title: "Front End"},
				{ID: "driver", Title: "Driver Stage"},
			},
			Components: []model.ComponentInstance{
				{Ref: "R1", Component: "res", Value: "10k", Group: "front"},
				{Ref: "R2", Component: "res", Value: "1k", Group: "front"},
				{Ref: "U1", Component: "ic", Group: "driver"},
			},
			Nets: []model.NetSpec{
				{Name: "LOCAL_DIV", Class: "signal", Connections: []string{"R1.2", "R2.1"}},
				{Name: "CROSS_SIG", Class: "signal", Connections: []string{"R1.1", "U1.IN"}},
				{Name: "GND", Class: "ground", Connections: []string{"R2.2"}},
			},
		},
	}
	nl, diags := schematic.Compile(sch, comps, "zoned.yaml")
	if len(diags) != 0 {
		t.Fatalf("unexpected compile diags: %+v", diags)
	}
	svg := RenderSchematicSVG(nl, comps, nil)
	if err := xml.Unmarshal([]byte(svg), new(any)); err != nil {
		t.Fatalf("zoned schematic SVG invalid XML: %v", err)
	}
	for _, want := range []string{"FRONT END", "DRIVER STAGE", "CROSS_SIG", "LOCAL_DIV", `class="no-connect" data-pin="U1.3"`} {
		if !strings.Contains(svg, want) {
			t.Errorf("expected schematic SVG to contain %q", want)
		}
	}
}

func TestSchematicMultiRowZoneWrapAndTallIC(t *testing.T) {
	res := &model.Component{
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
	}
	tallPins := make([]model.PinSpec, 0, 20)
	for i := 1; i <= 20; i++ {
		side := "left"
		if i > 10 {
			side = "right"
		}
		tallPins = append(tallPins, model.PinSpec{
			Number: fmt.Sprintf("%d", i),
			Name:   fmt.Sprintf("P%d", i),
			Type:   "bidirectional",
			Side:   side,
		})
	}
	tallIC := &model.Component{
		APIVersion: model.APIVersion,
		Kind:       "Component",
		Metadata:   model.Metadata{Name: "tall-ic"},
		Spec: model.ComponentSpec{
			Category:  "ic",
			Symbol:    model.SymbolSpec{Kind: "ic", RefPrefix: "U"},
			Pins:      tallPins,
			Footprint: model.FootprintSpec{Name: "MOD20"},
		},
	}
	comps := map[string]*model.Component{"res": res, "tall-ic": tallIC}

	var zones []model.SchematicZoneSpec
	var instances []model.ComponentInstance
	var nets []model.NetSpec
	refIdx := 1
	for z := 1; z <= 7; z++ {
		zid := fmt.Sprintf("z%d", z)
		zones = append(zones, model.SchematicZoneSpec{ID: zid, Title: fmt.Sprintf("Zone %d", z)})
		if z == 7 {
			instances = append(instances,
				model.ComponentInstance{Ref: "U1", Component: "tall-ic", Group: zid},
				model.ComponentInstance{Ref: fmt.Sprintf("R%d", refIdx), Component: "res", Value: "1k", Group: zid},
			)
			nets = append(nets, model.NetSpec{
				Name:        "TALL_NET",
				Class:       "signal",
				Connections: []string{"U1.P1", fmt.Sprintf("R%d.1", refIdx)},
			})
			refIdx++
		} else {
			refs := make([]string, 0, 4)
			for k := 0; k < 4; k++ {
				r := fmt.Sprintf("R%d", refIdx)
				refIdx++
				instances = append(instances, model.ComponentInstance{Ref: r, Component: "res", Value: "10k", Group: zid})
				refs = append(refs, r)
			}
			nets = append(nets, model.NetSpec{
				Name:        fmt.Sprintf("N_%d", z),
				Class:       "signal",
				Connections: []string{refs[0] + ".2", refs[1] + ".1"},
			})
		}
	}

	sch := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "multirow-test"},
		Spec: model.SchematicSpec{
			Zones:      zones,
			Components: instances,
			Nets:       nets,
		},
	}
	nl, diags := schematic.Compile(sch, comps, "multirow.yaml")
	if len(diags) != 0 {
		t.Fatalf("unexpected compile diags: %+v", diags)
	}
	s1 := RenderSchematicSVG(nl, comps, nil)
	s2 := RenderSchematicSVG(nl, comps, nil)
	if s1 != s2 {
		t.Fatal("multi-row schematic SVG is not deterministic")
	}
	if err := xml.Unmarshal([]byte(s1), new(any)); err != nil {
		t.Fatalf("multi-row schematic SVG invalid XML: %v", err)
	}

	wRe := regexp.MustCompile(`<svg[^>]+width="(\d+)"`)
	wm := wRe.FindStringSubmatch(s1)
	if len(wm) != 2 {
		t.Fatal("could not parse SVG width attribute")
	}
	w, err := strconv.Atoi(wm[1])
	if err != nil {
		t.Fatalf("invalid SVG width: %v", err)
	}
	if w > 2400 {
		t.Errorf("expected multi-row wrapped SVG width <= 2400, got %d", w)
	}

	yRe := regexp.MustCompile(`rect x="\d+" y="(\d+)" width="\d+" height="\d+" rx="8"`)
	ys := make(map[string]bool)
	for _, m := range yRe.FindAllStringSubmatch(s1, -1) {
		ys[m[1]] = true
	}
	if len(ys) < 2 {
		t.Errorf("expected multiple distinct zone row y-coordinates, got %v", ys)
	}
}

func TestSchematicNoWireThroughComponentBody(t *testing.T) {
	res := &model.Component{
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
	}
	ic := &model.Component{
		APIVersion: model.APIVersion,
		Kind:       "Component",
		Metadata:   model.Metadata{Name: "ic"},
		Spec: model.ComponentSpec{
			Category: "ic",
			Symbol:   model.SymbolSpec{Kind: "ic", RefPrefix: "U"},
			Pins: []model.PinSpec{
				{Number: "1", Name: "VIN", Type: "power_in", Side: "top"},
				{Number: "2", Name: "IN_A", Type: "input", Side: "left"},
				{Number: "3", Name: "IN_B", Type: "input", Side: "left"},
				{Number: "4", Name: "OUT_A", Type: "output", Side: "right"},
				{Number: "5", Name: "GND", Type: "power_in", Side: "bottom"},
			},
			Footprint: model.FootprintSpec{Name: "SOIC"},
		},
	}
	comps := map[string]*model.Component{"res": res, "ic": ic}
	sch := &model.Schematic{
		APIVersion: model.APIVersion,
		Kind:       "Schematic",
		Metadata:   model.Metadata{Name: "routing-check"},
		Spec: model.SchematicSpec{
			Zones: []model.SchematicZoneSpec{
				{ID: "stage", Title: "Amplifier Stage"},
			},
			Components: []model.ComponentInstance{
				{Ref: "U1", Component: "ic", Value: "OPX", Group: "stage"},
				{Ref: "R1", Component: "res", Value: "10k", Group: "stage"},
				{Ref: "R2", Component: "res", Value: "20k", Group: "stage"},
				{Ref: "R3", Component: "res", Value: "30k", Group: "stage"},
				{Ref: "R4", Component: "res", Value: "40k", Group: "stage"},
			},
			Nets: []model.NetSpec{
				{Name: "+5V", Class: "power", External: true, Connections: []string{"U1.VIN"}},
				{Name: "GND", Class: "ground", Connections: []string{"U1.GND", "R4.2"}},
				{Name: "SIG_A", Class: "signal", Scope: "local", Connections: []string{"U1.IN_A", "R1.2", "R2.1"}},
				{Name: "SIG_B", Class: "signal", Scope: "local", Connections: []string{"U1.IN_B", "R3.2", "R4.1"}},
				{Name: "FB_NET", Class: "signal", Scope: "local", Connections: []string{"U1.OUT_A", "R1.1", "R3.1"}},
			},
		},
	}
	nl, diags := schematic.Compile(sch, comps, "routing.yaml")
	if len(diags) != 0 {
		t.Fatalf("unexpected compile diags: %+v", diags)
	}
	svg := RenderSchematicSVG(nl, comps, nil)
	if err := xml.Unmarshal([]byte(svg), new(any)); err != nil {
		t.Fatalf("invalid XML: %v", err)
	}

	bodyRe := regexp.MustCompile(`<rect class="comp-body" data-ref="([^"]+)" x="(\d+)" y="(\d+)" width="(\d+)" height="(\d+)"`)
	type bodyEntry struct {
		ref string
		b   box
	}
	var bodies []bodyEntry
	for _, m := range bodyRe.FindAllStringSubmatch(svg, -1) {
		x, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		w, _ := strconv.Atoi(m[4])
		h, _ := strconv.Atoi(m[5])
		bodies = append(bodies, bodyEntry{ref: m[1], b: box{x, y, x + w, y + h}})
	}
	if len(bodies) != 5 {
		t.Fatalf("expected 5 component bodies, got %d", len(bodies))
	}

	// Only routed local signal wires have stroke-linecap="round".
	wireRe := regexp.MustCompile(`<line x1="(\d+)" y1="(\d+)" x2="(\d+)" y2="(\d+)" stroke="[^"]+" stroke-width="2" stroke-linecap="round"`)
	wires := wireRe.FindAllStringSubmatch(svg, -1)
	if len(wires) == 0 {
		t.Fatal("expected routed wire segments")
	}
	for _, wm := range wires {
		x1, _ := strconv.Atoi(wm[1])
		y1, _ := strconv.Atoi(wm[2])
		x2, _ := strconv.Atoi(wm[3])
		y2, _ := strconv.Atoi(wm[4])
		for _, be := range bodies {
			if segIntersectsBoxInterior(x1, y1, x2, y2, be.b) {
				t.Errorf("wire (%d,%d)-(%d,%d) passes through component %s body %+v", x1, y1, x2, y2, be.ref, be.b)
			}
		}
	}
}
