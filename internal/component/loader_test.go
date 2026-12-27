package component

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/robotfab/robotfab/internal/diag"
)

func hasCode(ds []diag.Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}

func TestCheckSanityCleanAndErrors(t *testing.T) {
	dir := t.TempDir()

	clean := `
apiVersion: robotfab/v0.1
kind: Component
metadata:
  name: ams1117-3.3
spec:
  category: ic
  symbol:
    kind: ic
    ref_prefix: U
  pins:
    - number: "1"
      name: GND
      type: power_in
    - number: "2"
      name: VOUT
      type: power_out
    - number: "3"
      name: VIN
      type: power_in
      min_voltage: 4.5
      max_voltage: 15
  footprint:
    name: SOT-223
    pads:
      - number: "1"
        pin: "1"
        x_mm: -2.3
        y_mm: 3.15
        width_mm: 1.0
        height_mm: 1.5
        shape: rect
      - number: "2"
        pin: "2"
        x_mm: 0
        y_mm: 3.15
        width_mm: 1.0
        height_mm: 1.5
        shape: rect
      - number: "3"
        pin: "3"
        x_mm: 2.3
        y_mm: 3.15
        width_mm: 1.0
        height_mm: 1.5
        shape: rect
      - number: "4"
        pin: "2"
        x_mm: 0
        y_mm: -3.15
        width_mm: 3.3
        height_mm: 1.8
        shape: rect
  spice:
    model_type: subckt
    subckt_name: AMS1117_3V3
    pin_order: ["3", "1", "2"]
`
	cleanPath := filepath.Join(dir, "clean.yaml")
	if err := os.WriteFile(cleanPath, []byte(clean), 0o644); err != nil {
		t.Fatal(err)
	}
	comp, diags, err := LoadFile(cleanPath)
	if err != nil || comp == nil {
		t.Fatalf("expected clean load, comp=%v err=%v diags=%+v", comp, err, diags)
	}
	if len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics, got %+v", diags)
	}

	bad := `
apiVersion: robotfab/v0.1
kind: Component
metadata:
  name: broken-ic
spec:
  category: ic
  symbol:
    kind: ic
    ref_prefix: U
  pins:
    - number: "1"
      name: SIG
      type: input
      min_voltage: 5
      max_voltage: 3
    - number: "1"
      name: SIG
      type: input
    - number: "2"
      name: OUT
      type: output
  ratings:
    vcc_min: 10
    vcc_max: 5
    temp_min_c: 85
    temp_max_c: -40
  footprint:
    name: BAD_PKG
    pads:
      - number: "1"
        pin: "99"
        x_mm: 0
        y_mm: 0
        width_mm: 1
        height_mm: 1
        shape: rect
      - number: "1"
        pin: "1"
        x_mm: 2
        y_mm: 0
        width_mm: 1
        height_mm: 1
        shape: rect
  spice:
    model_type: subckt
    subckt_name: BROKEN
    pin_order: ["1", "42"]
`
	badPath := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(badPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	_, bdiags, err := LoadFile(badPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"CMP001", "CMP002", "CMP003", "CMP004", "CMP005", "CMP006"} {
		if !hasCode(bdiags, code) {
			t.Errorf("expected diagnostic %s, got %+v", code, bdiags)
		}
	}
}
