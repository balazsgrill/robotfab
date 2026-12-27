package pcb

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/robotfab/robotfab/internal/diag"
	"github.com/robotfab/robotfab/internal/model"
)

const dsnResolution = 10 // 10 units per um => 10000 units per mm

func toUM10(mm float64) int {
	return int(math.Round(mm * 1000.0 * dsnResolution))
}

// ExportDSN generates a deterministic Specctra DSN S-expression compatible
// with Freerouting and standard external autorouters.
func ExportDSN(rb *model.RoutedBoard) string {
	var b strings.Builder
	fmt.Fprintf(&b, "(pcb %s\n", quoteSExpr(rb.Metadata.Name))
	b.WriteString("  (parser\n")
	b.WriteString("    (string_quote \")\n")
	b.WriteString("    (space_in_quoted_tokens on)\n")
	b.WriteString("    (host_cad \"robotfab\")\n")
	fmt.Fprintf(&b, "    (host_version \"%s\")\n", model.Version)
	b.WriteString("  )\n")
	fmt.Fprintf(&b, "  (resolution um %d)\n", dsnResolution)
	b.WriteString("  (unit um)\n")

	// Structure.
	b.WriteString("  (structure\n")
	b.WriteString("    (layer F.Cu (type signal) (property (index 0)))\n")
	b.WriteString("    (layer B.Cu (type signal) (property (index 1)))\n")
	fmt.Fprintf(&b, "    (boundary (rect pcb 0 0 %d %d))\n", toUM10(rb.Outline.Width), toUM10(rb.Outline.Height))
	viaName := fmt.Sprintf("Via_d%d_h%d", int(math.Round(rb.DesignRules.MinViaDiameterMM*1000)), int(math.Round(rb.DesignRules.MinViaDrillMM*1000)))
	fmt.Fprintf(&b, "    (via %q)\n", viaName)
	fmt.Fprintf(&b, "    (rule (width %d) (clear %d))\n", toUM10(rb.DesignRules.MinTraceMM), toUM10(rb.DesignRules.MinClearanceMM))
	b.WriteString("  )\n")

	// Placement.
	b.WriteString("  (placement\n")
	for _, fp := range rb.Footprints {
		side := "front"
		if fp.Side == "bottom" {
			side = "back"
		}
		fmt.Fprintf(&b, "    (component %s\n", quoteSExpr(fp.Footprint))
		fmt.Fprintf(&b, "      (place %s %d %d %s %g)\n", quoteSExpr(fp.Ref), toUM10(fp.XMM), toUM10(fp.YMM), side, fp.RotationDeg)
		b.WriteString("    )\n")
	}
	b.WriteString("  )\n")

	// Library (minimal padstacks + images per footprint).
	b.WriteString("  (library\n")
	seenImg := make(map[string]bool)
	padstacks := make(map[string]model.BoardPad)
	for _, fp := range rb.Footprints {
		if seenImg[fp.Footprint] {
			continue
		}
		seenImg[fp.Footprint] = true
		fmt.Fprintf(&b, "    (image %s\n", quoteSExpr(fp.Footprint))
		for _, p := range fp.Pads {
			psName := fmt.Sprintf("Pad_%s_%dx%d", p.Shape, int(math.Round(p.WidthMM*1000)), int(math.Round(p.HeightMM*1000)))
			padstacks[psName] = p
			fmt.Fprintf(&b, "      (pin %s %s %d %d)\n", quoteSExpr(psName), quoteSExpr(p.Number), toUM10(p.XMM-fp.XMM), toUM10(p.YMM-fp.YMM))
		}
		b.WriteString("    )\n")
	}
	psNames := make([]string, 0, len(padstacks))
	for n := range padstacks {
		psNames = append(psNames, n)
	}
	sort.Strings(psNames)
	for _, n := range psNames {
		p := padstacks[n]
		fmt.Fprintf(&b, "    (padstack %s\n", quoteSExpr(n))
		hw, hh := toUM10(p.WidthMM/2), toUM10(p.HeightMM/2)
		if p.ThroughHole {
			fmt.Fprintf(&b, "      (shape (circle F.Cu %d))\n", toUM10(math.Max(p.WidthMM, p.HeightMM)))
			fmt.Fprintf(&b, "      (shape (circle B.Cu %d))\n", toUM10(math.Max(p.WidthMM, p.HeightMM)))
		} else {
			fmt.Fprintf(&b, "      (shape (rect %s %d %d %d %d))\n", p.Layer, -hw, -hh, hw, hh)
		}
		b.WriteString("    )\n")
	}
	fmt.Fprintf(&b, "    (padstack %q\n", viaName)
	fmt.Fprintf(&b, "      (shape (circle F.Cu %d))\n", toUM10(rb.DesignRules.MinViaDiameterMM))
	fmt.Fprintf(&b, "      (shape (circle B.Cu %d))\n", toUM10(rb.DesignRules.MinViaDiameterMM))
	b.WriteString("    )\n")
	b.WriteString("  )\n")

	// Network.
	netPins := make(map[string][]string)
	for _, fp := range rb.Footprints {
		for _, p := range fp.Pads {
			if p.Net != "" {
				netPins[p.Net] = append(netPins[p.Net], fmt.Sprintf("%s-%s", fp.Ref, p.Number))
			}
		}
	}
	netNames := make([]string, 0, len(netPins))
	for n := range netPins {
		netNames = append(netNames, n)
	}
	sort.Strings(netNames)
	b.WriteString("  (network\n")
	for _, n := range netNames {
		pins := netPins[n]
		sort.Strings(pins)
		fmt.Fprintf(&b, "    (net %s (pins %s))\n", quoteSExpr(n), strings.Join(pins, " "))
	}
	for _, nc := range rb.NetClasses {
		if len(nc.Nets) == 0 {
			continue
		}
		quoted := make([]string, len(nc.Nets))
		for i, n := range nc.Nets {
			quoted[i] = quoteSExpr(n)
		}
		fmt.Fprintf(&b, "    (class %s %s\n", quoteSExpr(nc.Name), strings.Join(quoted, " "))
		fmt.Fprintf(&b, "      (circuit (use_via %q))\n", viaName)
		fmt.Fprintf(&b, "      (rule (width %d) (clear %d))\n", toUM10(nc.TraceMM), toUM10(nc.ClearanceMM))
		b.WriteString("    )\n")
	}
	b.WriteString("  )\n")

	// Existing wiring.
	b.WriteString("  (wiring\n")
	for _, t := range rb.Tracks {
		fmt.Fprintf(&b, "    (wire (path %s %d %d %d %d %d) (net %s))\n",
			t.Layer, toUM10(t.WidthMM), toUM10(t.X1MM), toUM10(t.Y1MM), toUM10(t.X2MM), toUM10(t.Y2MM), quoteSExpr(t.Net))
	}
	for _, v := range rb.Vias {
		fmt.Fprintf(&b, "    (via %q %d %d (net %s))\n", viaName, toUM10(v.XMM), toUM10(v.YMM), quoteSExpr(v.Net))
	}
	b.WriteString("  )\n")
	b.WriteString(")\n")
	return b.String()
}

// ImportSES parses a Specctra .ses routing session file and replaces rb.Tracks / rb.Vias.
func ImportSES(rb *model.RoutedBoard, sesContent string) ([]diag.Diagnostic, error) {
	tokens := tokenizeSExpr(sesContent)
	pos := 0
	root, err := parseSExpr(tokens, &pos)
	if err != nil {
		return []diag.Diagnostic{{
			Code:     "PCB004",
			Severity: diag.SeverityError,
			Message:  fmt.Sprintf("failed to parse Specctra SES: %v", err),
		}}, nil
	}

	// Default resolution matches ExportDSN.
	scaleToMM := 1.0 / (1000.0 * dsnResolution)
	routesNode := findChild(root, "routes")
	if routesNode == nil {
		return []diag.Diagnostic{{
			Code:     "PCB004",
			Severity: diag.SeverityError,
			Message:  "SES file missing (routes ...) block",
		}}, nil
	}
	if resNode := findChild(routesNode, "resolution"); resNode != nil && len(resNode.list) >= 3 {
		unit := strings.ToLower(resNode.list[1].atom)
		mult, err := strconv.ParseFloat(resNode.list[2].atom, 64)
		if err == nil && mult > 0 {
			switch unit {
			case "um":
				scaleToMM = 1.0 / (1000.0 * mult)
			case "mm":
				scaleToMM = 1.0 / mult
			case "mil":
				scaleToMM = 0.0254 / mult
			}
		}
	}

	netOut := findChild(routesNode, "network_out")
	if netOut == nil {
		return []diag.Diagnostic{{
			Code:     "PCB004",
			Severity: diag.SeverityError,
			Message:  "SES file missing (network_out ...) block",
		}}, nil
	}

	var tracks []model.TrackSegment
	var vias []model.Via

	for _, child := range netOut.list[1:] {
		if len(child.list) < 2 || child.list[0].atom != "net" {
			continue
		}
		netName := child.list[1].atom
		for _, item := range child.list[2:] {
			if len(item.list) == 0 {
				continue
			}
			switch item.list[0].atom {
			case "wire":
				pathNode := findChild(item, "path")
				if pathNode == nil || len(pathNode.list) < 7 {
					continue
				}
				layer := pathNode.list[1].atom
				widthRaw, err := strconv.ParseFloat(pathNode.list[2].atom, 64)
				if err != nil {
					continue
				}
				widthMM := round4(widthRaw * scaleToMM)
				coords := pathNode.list[3:]
				for i := 0; i+3 < len(coords); i += 2 {
					x1, _ := strconv.ParseFloat(coords[i].atom, 64)
					y1, _ := strconv.ParseFloat(coords[i+1].atom, 64)
					x2, _ := strconv.ParseFloat(coords[i+2].atom, 64)
					y2, _ := strconv.ParseFloat(coords[i+3].atom, 64)
					tracks = append(tracks, model.TrackSegment{
						Net: netName, Layer: layer, WidthMM: widthMM,
						X1MM: round4(x1 * scaleToMM), Y1MM: round4(y1 * scaleToMM),
						X2MM: round4(x2 * scaleToMM), Y2MM: round4(y2 * scaleToMM),
					})
				}
			case "via":
				if len(item.list) < 4 {
					continue
				}
				x, _ := strconv.ParseFloat(item.list[2].atom, 64)
				y, _ := strconv.ParseFloat(item.list[3].atom, 64)
				vias = append(vias, model.Via{
					Net:        netName,
					XMM:        round4(x * scaleToMM),
					YMM:        round4(y * scaleToMM),
					DrillMM:    rb.DesignRules.MinViaDrillMM,
					DiameterMM: rb.DesignRules.MinViaDiameterMM,
					FromLayer:  "F.Cu",
					ToLayer:    "B.Cu",
				})
			}
		}
	}

	rb.Tracks = tracks
	rb.Vias = vias
	UpdateBoardStats(rb, nil)
	return nil, nil
}

type sExpr struct {
	atom string
	list []*sExpr
}

func quoteSExpr(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\n()\"+-.") {
		return strconv.Quote(s)
	}
	return s
}

func tokenizeSExpr(src string) []string {
	var tokens []string
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '(' || c == ')':
			tokens = append(tokens, string(c))
			i++
		case c == '"':
			j := i + 1
			var buf strings.Builder
			for j < len(src) && src[j] != '"' {
				if src[j] == '\\' && j+1 < len(src) {
					j++
				}
				buf.WriteByte(src[j])
				j++
			}
			tokens = append(tokens, buf.String())
			i = j + 1
		default:
			j := i
			for j < len(src) && src[j] != ' ' && src[j] != '\t' && src[j] != '\n' && src[j] != '\r' && src[j] != '(' && src[j] != ')' {
				j++
			}
			tokens = append(tokens, src[i:j])
			i = j
		}
	}
	return tokens
}

func parseSExpr(tokens []string, pos *int) (*sExpr, error) {
	if *pos >= len(tokens) {
		return nil, fmt.Errorf("unexpected EOF")
	}
	tok := tokens[*pos]
	*pos++
	if tok == "(" {
		node := &sExpr{}
		for *pos < len(tokens) && tokens[*pos] != ")" {
			child, err := parseSExpr(tokens, pos)
			if err != nil {
				return nil, err
			}
			node.list = append(node.list, child)
		}
		if *pos >= len(tokens) || tokens[*pos] != ")" {
			return nil, fmt.Errorf("missing closing parenthesis")
		}
		*pos++
		return node, nil
	}
	if tok == ")" {
		return nil, fmt.Errorf("unexpected ')'")
	}
	return &sExpr{atom: tok}, nil
}

func findChild(node *sExpr, name string) *sExpr {
	if node == nil {
		return nil
	}
	for _, c := range node.list {
		if len(c.list) > 0 && c.list[0].atom == name {
			return c
		}
	}
	return nil
}
