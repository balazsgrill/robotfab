package schema

import (
	"testing"
)

func TestValidateValidComponent(t *testing.T) {
	src := `
apiVersion: robotfab/v0.1
kind: Component
metadata:
  name: resistor-0603
spec:
  category: resistor
  symbol:
    kind: resistor
    ref_prefix: R
  pins:
    - number: "1"
      name: "1"
      type: passive
    - number: "2"
      name: "2"
      type: passive
  footprint:
    name: R_0603
`
	kind, diags, err := ValidateBytes([]byte(src), "res.yaml", "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if kind != "Component" {
		t.Fatalf("expected kind Component, got %q", kind)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics, got %+v", diags)
	}
}

func TestValidateInvalidSchematic(t *testing.T) {
	src := `
apiVersion: robotfab/v0.1
kind: Schematic
metadata:
  name: bad-board
spec:
  components:
    - ref: r1
      component: resistor-0603
  nets:
    - name: N1
      connections:
        - "R1.1"
  extraField: true
`
	kind, diags, err := ValidateBytes([]byte(src), "bad.yaml", "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if kind != "Schematic" {
		t.Fatalf("expected kind Schematic, got %q", kind)
	}
	if len(diags) < 2 {
		t.Fatalf("expected at least 2 schema diagnostics, got %+v", diags)
	}
}

func TestValidateBoardAndKindMismatch(t *testing.T) {
	src := `
apiVersion: robotfab/v0.1
kind: Board
metadata:
  name: demo-board
spec:
  schematic: schematic.yaml
  layers: 2
  outline_mm:
    width: 35
    height: 25
  design_rules:
    min_trace_mm: 0.2
    min_clearance_mm: 0.2
    min_via_drill_mm: 0.3
    min_via_diameter_mm: 0.6
`
	kind, diags, err := ValidateBytes([]byte(src), "board.yaml", "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if kind != "Board" || len(diags) != 0 {
		t.Fatalf("expected valid Board, got kind=%q diags=%+v", kind, diags)
	}

	_, diags, err = ValidateBytes([]byte(src), "board.yaml", "schematic")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(diags) == 0 {
		t.Fatalf("expected kind mismatch diagnostic when validating Board as Schematic")
	}
}

func TestValidateTestbench(t *testing.T) {
	src := `
apiVersion: robotfab/v0.1
kind: Testbench
metadata:
  name: ldo-tb
spec:
  schematic: schematic.yaml
  stimuli:
    - name: IN
      kind: vpulse
      pos_net: "+5V_IN"
      dc: "5"
      pulse:
        v1: 0
        v2: 5
        td: "0"
        tr: 200u
        tf: 200u
        pw: 100m
        per: 200m
  analyses:
    - id: dc_op
      type: op
      probes:
        - name: v_3v3
          kind: voltage
          target: "+3V3"
    - id: startup
      type: tran
      step: 50u
      stop: 10m
      probes:
        - name: v_3v3
          kind: voltage
          target: "+3V3"
  checks:
    - id: VOUT_DC
      description: 3.3V regulation check
      analysis: dc_op
      probe: v_3v3
      metric: dc
      unit: V
      min: 3.23
      max: 3.37
`
	kind, diags, err := ValidateBytes([]byte(src), "tb.yaml", "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if kind != "Testbench" || len(diags) != 0 {
		t.Fatalf("expected valid Testbench, got kind=%q diags=%+v", kind, diags)
	}
}
