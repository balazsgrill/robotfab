package spice

import (
	"math"
	"testing"

	"github.com/robotfab/robotfab/internal/model"
)

func TestNormalizeValueAndSanitizeNode(t *testing.T) {
	cases := []struct {
		raw, cat, want string
	}{
		{"330R", "resistor", "330"},
		{"4k7", "resistor", "4.7k"},
		{"2R2", "resistor", "2.2"},
		{"1M", "resistor", "1meg"},
		{"1MOhm", "resistor", "1meg"},
		{"10uF", "capacitor", "10u"},
		{"100nF", "capacitor", "100n"},
		{"22pF", "capacitor", "22p"},
		{"10mH", "inductor", "10m"},
		{"5V", "voltage", "5"},
	}
	for _, tc := range cases {
		got, err := NormalizeValue(tc.raw, tc.cat)
		if err != nil || got != tc.want {
			t.Errorf("NormalizeValue(%q, %q) = (%q, %v), want %q", tc.raw, tc.cat, got, err, tc.want)
		}
	}

	if got := SanitizeNode("GND", "ground"); got != "0" {
		t.Errorf("expected 0 for GND, got %q", got)
	}
	if got := SanitizeNode("+5V_IN", "power"); got != "n_p5v_in" {
		t.Errorf("expected n_p5v_in, got %q", got)
	}
	if got := SanitizeNode("+3V3", "power"); got != "n_p3v3" {
		t.Errorf("expected n_p3v3, got %q", got)
	}
}

func TestScaleUnit(t *testing.T) {
	v, u, err := ScaleUnit(0.0039, "current", "mA")
	if err != nil || u != "mA" || math.Abs(v-3.9) > 1e-9 {
		t.Fatalf("ScaleUnit current failed: %v %q %v", v, u, err)
	}
	v, u, err = ScaleUnit(0.012, "voltage", "mV")
	if err != nil || u != "mV" || math.Abs(v-12.0) > 1e-9 {
		t.Fatalf("ScaleUnit voltage failed: %v %q %v", v, u, err)
	}
}

func TestParseWrdataAndMetrics(t *testing.T) {
	raw := `
 time            v(n_p3v3)       @r_r1[i]
 0.00000000e+00  0.00000000e+00  0.00000000e+00
 1.00000000e-03  1.65000000e+00  1.50000000e-03
 2.00000000e-03  3.30000000e+00  3.90000000e-03
 3.00000000e-03  3.31000000e+00  3.91000000e-03
 4.00000000e-03  3.29000000e+00  3.89000000e-03
`
	plan := AnalysisPlan{
		Spec: model.AnalysisSpec{ID: "startup", Type: "tran"},
		Probes: []ProbeBinding{
			{Spec: model.ProbeSpec{Name: "v_3v3", Kind: "voltage", Target: "+3V3"}, Expression: "v(n_p3v3)"},
			{Spec: model.ProbeSpec{Name: "i_led", Kind: "current", Target: "R1"}, Expression: "@r_r1[i]"},
		},
	}

	ws, err := ParseWrdata(raw, plan)
	if err != nil {
		t.Fatalf("ParseWrdata failed: %v", err)
	}
	if len(ws.X) != 5 || len(ws.Traces) != 2 {
		t.Fatalf("unexpected series dimensions: x=%d traces=%d", len(ws.X), len(ws.Traces))
	}

	pm := ComputeProbeMetrics("tran", ws.X, ws.Traces[0].Values, plan.Probes[0].Spec)
	if pm.Final == nil || math.Abs(*pm.Final-3.29) > 1e-6 {
		t.Fatalf("unexpected final voltage: %+v", pm.Final)
	}
	if pm.RiseTimeS == nil || *pm.RiseTimeS <= 0 {
		t.Fatalf("expected positive rise time, got %+v", pm.RiseTimeS)
	}
}
