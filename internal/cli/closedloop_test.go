package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotfab/robotfab/internal/model"
)

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		sp := filepath.Join(src, e.Name())
		dp := filepath.Join(dst, e.Name())
		if e.IsDir() {
			copyDir(t, sp, dp)
			continue
		}
		in, err := os.Open(sp)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(in)
		_ = in.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dp, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClosedLoopResistorTuningWithNgspice(t *testing.T) {
	if _, err := exec.LookPath("ngspice"); err != nil {
		t.Skip("ngspice not installed; skipping live closed-loop simulation test")
	}

	// Copy examples/ldo-3v3 into a temp workspace so we never mutate the repo fixture.
	tmp := t.TempDir()
	copyDir(t, filepath.Join("..", "..", "examples", "ldo-3v3"), tmp)

	schPath := filepath.Join(tmp, "schematic.yaml")
	tbPath := filepath.Join(tmp, "testbench.yaml")

	orig, err := os.ReadFile(schPath)
	if err != nil {
		t.Fatal(err)
	}

	// Step 1: De-tune R1 from 330R -> 1k (LED current drops below 3.0mA).
	bad := strings.Replace(string(orig), "value: 330R", "value: 1k", 1)
	if bad == string(orig) {
		t.Fatal("failed to patch R1 value in copied schematic.yaml")
	}
	if err := os.WriteFile(schPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}

	env1, err := SimRun(tbPath, "", "ngspice")
	if err != nil {
		t.Fatalf("SimRun #1 unexpected error: %v", err)
	}
	if env1.OK {
		t.Fatalf("expected SimRun #1 to fail with R1=1k, got ok=true data=%+v", env1.Data)
	}

	res1, ok := env1.Data.(*model.SimResult)
	if !ok || res1 == nil {
		t.Fatalf("expected *model.SimResult, got %T", env1.Data)
	}
	var ledCheck1 *model.CheckResult
	for i := range res1.Checks {
		if res1.Checks[i].ID == "LED_CURRENT_DC" {
			ledCheck1 = &res1.Checks[i]
			break
		}
	}
	if ledCheck1 == nil || ledCheck1.Passed || ledCheck1.Margin >= 0 {
		t.Fatalf("expected LED_CURRENT_DC to fail with negative margin, got %+v", ledCheck1)
	}

	// Step 2: Tune R1 back to 330R and verify all checks pass with positive margins.
	if err := os.WriteFile(schPath, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	env2, err := SimRun(tbPath, filepath.Join(tmp, "sim_out"), "ngspice")
	if err != nil {
		t.Fatalf("SimRun #2 unexpected error: %v", err)
	}
	if !env2.OK {
		t.Fatalf("expected SimRun #2 to pass with R1=330R, got diags=%+v", env2.Diagnostics)
	}
	res2 := env2.Data.(*model.SimResult)
	for _, c := range res2.Checks {
		if !c.Passed {
			t.Errorf("expected check %s to pass, got %+v", c.ID, c)
		}
	}
}
