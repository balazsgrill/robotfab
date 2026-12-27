package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/robotfab/robotfab/internal/diag"
)

func TestBuildWritesArtifactsOnERCFailure(t *testing.T) {
	dir := t.TempDir()
	compDir := filepath.Join(dir, "components")
	if err := os.MkdirAll(compDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ic := `
apiVersion: robotfab/v0.1
kind: Component
metadata:
  name: test-ic
spec:
  category: ic
  symbol:
    kind: ic
    ref_prefix: U
  pins:
    - number: "1"
      name: VDD
      type: power_in
    - number: "2"
      name: GND
      type: power_in
  footprint:
    name: SOT23
`
	if err := os.WriteFile(filepath.Join(compDir, "test-ic.yaml"), []byte(ic), 0o644); err != nil {
		t.Fatal(err)
	}
	// VDD connected, GND unconnected -> ERC005 error.
	sch := `
apiVersion: robotfab/v0.1
kind: Schematic
metadata:
  name: failing-erc
spec:
  power_rails:
    - net: "+3V3"
      voltage: 3.3
      external: true
  components:
    - ref: U1
      component: test-ic
  nets:
    - name: "+3V3"
      class: power
      external: true
      connections:
        - U1.VDD
`
	schPath := filepath.Join(dir, "schematic.yaml")
	if err := os.WriteFile(schPath, []byte(sch), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")

	var stdout, stderr bytes.Buffer
	code := Run([]string{"build", schPath, "--out-dir", outDir}, &stdout, &stderr, nil)
	if code != 1 {
		t.Fatalf("expected exit code 1 on ERC failure, got %d (stderr=%s)", code, stderr.String())
	}

	var env diag.Envelope
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout.String())
	}
	if env.OK {
		t.Fatal("expected env.OK=false on ERC failure")
	}

	for _, rel := range []string{"netlist.json", "bom.csv", "erc.json", "schematic.svg", "review.md", "review.html", filepath.Join("pinouts", "test-ic.svg")} {
		p := filepath.Join(outDir, rel)
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected artifact %s to be written on ERC failure: %v", p, err)
		}
	}
}
