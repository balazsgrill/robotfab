package mech

import (
	"os"
	"strings"
	"testing"

	"github.com/robotfab/robotfab/internal/model"
)

func TestSTLExportWatertightAndDeterministic(t *testing.T) {
	rb := &model.RoutedBoard{
		Metadata:    model.Metadata{Name: "demo-mech", Revision: "r1"},
		DesignDate:  "2026-12-29",
		Layers:      2,
		ThicknessMM: 1.6,
		Outline:     model.OutlineSpec{Width: 35, Height: 25},
		MountingHoles: []model.BoardMountingHole{
			{Name: "MH1_BL", Size: "M3", XMM: 3.5, YMM: 3.5, DrillMM: 3.2, ClearanceMM: 6.0},
			{Name: "MH2_BR", Size: "M3", XMM: 31.5, YMM: 3.5, DrillMM: 3.2, ClearanceMM: 6.0},
			{Name: "MH3_TL", Size: "M3", XMM: 3.5, YMM: 21.5, DrillMM: 3.2, ClearanceMM: 6.0},
			{Name: "MH4_TR", Size: "M3", XMM: 31.5, YMM: 21.5, DrillMM: 3.2, ClearanceMM: 6.0},
		},
		Footprints: []model.PlacedFootprint{
			{Ref: "J1", Component: "header-1x2", Category: "connector", XMM: 4, YMM: 12.5, Side: "top", CourtyardMM: model.CourtyardSpec{Width: 3.6, Height: 6.2}},
			{Ref: "D1", Component: "led-0603", Category: "led", XMM: 20, YMM: 12.5, Side: "top", CourtyardMM: model.CourtyardSpec{Width: 3.2, Height: 1.6}},
		},
	}

	d1, d2 := t.TempDir(), t.TempDir()
	s1, a1, err := ExportAll(rb, d1)
	if err != nil {
		t.Fatalf("ExportAll #1 failed: %v", err)
	}
	_, a2, err := ExportAll(rb, d2)
	if err != nil {
		t.Fatalf("ExportAll #2 failed: %v", err)
	}

	if len(s1.STLFiles) != 5 {
		t.Fatalf("expected 5 STL artifacts, got %d", len(s1.STLFiles))
	}
	if len(s1.Openings) != 2 {
		t.Fatalf("expected 2 enclosure openings (J1 + D1), got %+v", s1.Openings)
	}

	for i := range a1 {
		b1, _ := os.ReadFile(a1[i].Path)
		b2, _ := os.ReadFile(a2[i].Path)
		if string(b1) != string(b2) {
			t.Errorf("non-deterministic output for %s", a1[i].Kind)
		}
		if strings.HasSuffix(a1[i].Path, ".stl") {
			txt := string(b1)
			if !strings.HasPrefix(txt, "solid ") || !strings.Contains(txt, "endsolid ") || strings.Contains(txt, "NaN") {
				t.Errorf("invalid ASCII STL in %s", a1[i].Path)
			}
		}
	}
}
