package fab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotfab/robotfab/internal/model"
)

func TestExportAllFormatsAndDeterminism(t *testing.T) {
	drill := 1.0
	rb := &model.RoutedBoard{
		Metadata:    model.Metadata{Name: "demo-pcb"},
		Layers:      2,
		ThicknessMM: 1.6,
		Outline:     model.OutlineSpec{Width: 30, Height: 20},
		DesignRules: model.DesignRulesSpec{
			MinTraceMM:       0.2,
			MinClearanceMM:   0.2,
			MinViaDrillMM:    0.3,
			MinViaDiameterMM: 0.6,
		},
		Footprints: []model.PlacedFootprint{
			{
				Ref: "J1", Value: "5V_IN", Footprint: "HDR_1x2", XMM: 5, YMM: 10, Side: "top",
				CourtyardMM: model.CourtyardSpec{Width: 4, Height: 6},
				Pads: []model.BoardPad{
					{Number: "1", Net: "+5V", XMM: 5, YMM: 8.73, WidthMM: 1.7, HeightMM: 1.7, Shape: "rect", DrillMM: &drill, ThroughHole: true, Layer: "*.Cu"},
				},
			},
			{
				Ref: "R1", Value: "330R", Footprint: "R_0603", XMM: 15, YMM: 10, Side: "top",
				CourtyardMM: model.CourtyardSpec{Width: 3.2, Height: 1.6},
				Pads: []model.BoardPad{
					{Number: "1", Net: "+5V", XMM: 14.2, YMM: 10, WidthMM: 0.9, HeightMM: 0.95, Shape: "rect", Layer: "F.Cu"},
				},
			},
		},
		Tracks: []model.TrackSegment{
			{Net: "+5V", Layer: "F.Cu", WidthMM: 0.4, X1MM: 5, Y1MM: 8.73, X2MM: 14.2, Y2MM: 10},
		},
		Vias: []model.Via{
			{Net: "+5V", XMM: 10, YMM: 10, DrillMM: 0.3, DiameterMM: 0.6, FromLayer: "F.Cu", ToLayer: "B.Cu"},
		},
	}

	d1, d2 := t.TempDir(), t.TempDir()
	a1, err := ExportAll(rb, nil, d1)
	if err != nil || len(a1) != 10 {
		t.Fatalf("ExportAll #1 failed: err=%v count=%d", err, len(a1))
	}
	a2, err := ExportAll(rb, nil, d2)
	if err != nil || len(a2) != 10 {
		t.Fatalf("ExportAll #2 failed: err=%v count=%d", err, len(a2))
	}

	// Byte-for-byte check across all exported files.
	for i := range a1 {
		b1, _ := os.ReadFile(a1[i].Path)
		b2, _ := os.ReadFile(a2[i].Path)
		if string(b1) != string(b2) {
			t.Errorf("non-deterministic output for %s", a1[i].Kind)
		}
	}

	fcu, _ := os.ReadFile(filepath.Join(d1, "gerbers", "demo-pcb-F_Cu.gtl"))
	for _, want := range []string{"%FSLAX46Y46*%", "%MOMM*%", "M02*"} {
		if !strings.Contains(string(fcu), want) {
			t.Errorf("Gerber F.Cu missing %q", want)
		}
	}
	drl, _ := os.ReadFile(filepath.Join(d1, "gerbers", "demo-pcb.drl"))
	for _, want := range []string{"M48", "METRIC,TZ", "T1C0.300", "T2C1.000", "M30"} {
		if !strings.Contains(string(drl), want) {
			t.Errorf("Excellon drill missing %q:\n%s", want, drl)
		}
	}
	cpl, _ := os.ReadFile(filepath.Join(d1, "fab", "cpl.csv"))
	if !strings.Contains(string(cpl), "Designator,Val,Package,Mid X,Mid Y,Rotation,Layer") {
		t.Errorf("unexpected CPL header:\n%s", cpl)
	}
}
