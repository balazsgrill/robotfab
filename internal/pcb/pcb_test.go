package pcb

import (
	"path/filepath"
	"testing"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
	"github.com/robotfab/robotfab/internal/schematic"
)

func hasCode(ds []diag.Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}

func TestLDOPlaceRouteDRCAndDeterminism(t *testing.T) {
	boardPath := filepath.Join("..", "..", "examples", "ldo-3v3", "board.yaml")
	schPath := filepath.Join("..", "..", "examples", "ldo-3v3", "schematic.yaml")

	b, bdiags, err := LoadBoard(boardPath)
	if err != nil || b == nil || diag.HasErrors(bdiags) {
		t.Fatalf("LoadBoard failed: err=%v diags=%+v", err, bdiags)
	}
	nl, _, comps, sdiags, err := schematic.CompileFile(schPath, nil)
	if err != nil || nl == nil || diag.HasErrors(sdiags) {
		t.Fatalf("CompileFile failed: err=%v diags=%+v", err, sdiags)
	}

	rb1, pdiags1 := Place(b, nl, comps, boardPath)
	if diag.HasErrors(pdiags1) {
		t.Fatalf("Place failed: %+v", pdiags1)
	}
	rdiags1 := Route(rb1, boardPath)
	if diag.HasErrors(rdiags1) {
		t.Fatalf("Route failed: %+v", rdiags1)
	}
	drc1 := CheckDRC(rb1, boardPath)
	if len(drc1) != 0 {
		t.Fatalf("expected 0 DRC diagnostics on examples/ldo-3v3, got %+v", drc1)
	}

	// Verify determinism.
	rb2, _ := Place(b, nl, comps, boardPath)
	_ = Route(rb2, boardPath)
	if len(rb1.Tracks) != len(rb2.Tracks) || len(rb1.Vias) != len(rb2.Vias) {
		t.Fatalf("routing not deterministic: tracks %d vs %d, vias %d vs %d", len(rb1.Tracks), len(rb2.Tracks), len(rb1.Vias), len(rb2.Vias))
	}
	dsn1, dsn2 := ExportDSN(rb1), ExportDSN(rb2)
	if dsn1 != dsn2 {
		t.Fatal("ExportDSN is not deterministic")
	}

	// Verify Specctra DSN/SES round-trip with minimal SES snippet.
	ses := `(session "ldo-3v3-board"
  (routes
    (resolution um 10)
    (network_out
      (net "+3V3"
        (wire (path F.Cu 6000 10000 10000 20000 10000))
        (via "Via_d600_h300" 20000 10000)
      )
    )
  )
)`
	rbSES, _ := Place(b, nl, comps, boardPath)
	sdiags2, err := ImportSES(rbSES, ses)
	if err != nil || diag.HasErrors(sdiags2) {
		t.Fatalf("ImportSES failed: err=%v diags=%+v", err, sdiags2)
	}
	if len(rbSES.Tracks) != 1 || len(rbSES.Vias) != 1 {
		t.Fatalf("expected 1 track & 1 via from SES, got %d tracks %d vias", len(rbSES.Tracks), len(rbSES.Vias))
	}
}

func TestDRCAllRulesTriggered(t *testing.T) {
	edge := 0.5
	annular := 0.15
	rb := &model.RoutedBoard{
		Layers:  2,
		Outline: model.OutlineSpec{Width: 20, Height: 20},
		DesignRules: model.DesignRulesSpec{
			MinTraceMM:       0.2,
			MinClearanceMM:   0.2,
			MinViaDrillMM:    0.3,
			MinViaDiameterMM: 0.6,
			MinAnnularRingMM: &annular,
			EdgeClearanceMM:  &edge,
		},
		NetClasses: []model.NetClassSpec{
			{Name: "ghost", TraceMM: 0.2, ClearanceMM: 0.2, Nets: []string{"NO_SUCH_NET"}}, // DRC009
		},
		Keepouts: []model.KeepoutSpec{
			{Name: "ko1", Layers: []string{"F.Cu"}, XMM: 0, YMM: 0, WidthMM: 4, HeightMM: 4},
		},
		Footprints: []model.PlacedFootprint{
			{
				Ref: "U1", XMM: 1, YMM: 1, Side: "top",
				CourtyardMM: model.CourtyardSpec{Width: 4, Height: 4}, // DRC008 + DRC005
				Pads: []model.BoardPad{
					{Number: "1", Net: "A", XMM: 1, YMM: 1, WidthMM: 1, HeightMM: 1, Shape: "rect", Layer: "F.Cu"}, // DRC004
					{Number: "2", Net: "A", XMM: 15, YMM: 15, WidthMM: 1, HeightMM: 1, Shape: "rect", Layer: "F.Cu"},
				},
			},
			{
				Ref: "U2", XMM: 2, YMM: 1, Side: "top",
				CourtyardMM: model.CourtyardSpec{Width: 4, Height: 4}, // DRC006 overlap U1
				Pads: []model.BoardPad{
					{Number: "1", Net: "B", XMM: 1.5, YMM: 1, WidthMM: 1, HeightMM: 1, Shape: "rect", Layer: "F.Cu"}, // DRC003 vs U1.1
				},
			},
		},
		Tracks: []model.TrackSegment{
			{Net: "A", Layer: "F.Cu", WidthMM: 0.1, X1MM: 0.1, Y1MM: 5, X2MM: 5, Y2MM: 5}, // DRC001, DRC004
		},
		Vias: []model.Via{
			{Net: "B", XMM: 0.2, YMM: 10, DrillMM: 0.2, DiameterMM: 0.3, FromLayer: "F.Cu", ToLayer: "B.Cu"}, // DRC002, DRC004
		},
	}

	diags := CheckDRC(rb, "synth.yaml")
	for _, code := range []string{"DRC001", "DRC002", "DRC003", "DRC004", "DRC005", "DRC006", "DRC007", "DRC008", "DRC009"} {
		if !hasCode(diags, code) {
			t.Errorf("expected %s in %+v", code, diags)
		}
	}
}
