package pcb

import (
	"math"

	"github.com/robotfab/robotfab/internal/model"
)

const eps = 1e-6

func round4(v float64) float64 {
	return math.Round(v*1e4) / 1e4
}

func distPt(x1, y1, x2, y2 float64) float64 {
	return math.Hypot(x2-x1, y2-y1)
}

func distPtToSeg(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	lenSq := dx*dx + dy*dy
	if lenSq <= 1e-12 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

func orient(ax, ay, bx, by, cx, cy float64) float64 {
	return (bx-ax)*(cy-ay) - (by-ay)*(cx-ax)
}

func onSeg(ax, ay, bx, by, px, py float64) bool {
	return px >= math.Min(ax, bx)-eps && px <= math.Max(ax, bx)+eps &&
		py >= math.Min(ay, by)-eps && py <= math.Max(ay, by)+eps
}

func segsIntersect(x1, y1, x2, y2, x3, y3, x4, y4 float64) bool {
	o1 := orient(x1, y1, x2, y2, x3, y3)
	o2 := orient(x1, y1, x2, y2, x4, y4)
	o3 := orient(x3, y3, x4, y4, x1, y1)
	o4 := orient(x3, y3, x4, y4, x2, y2)

	if ((o1 > eps && o2 < -eps) || (o1 < -eps && o2 > eps)) &&
		((o3 > eps && o4 < -eps) || (o3 < -eps && o4 > eps)) {
		return true
	}
	if math.Abs(o1) <= eps && onSeg(x1, y1, x2, y2, x3, y3) {
		return true
	}
	if math.Abs(o2) <= eps && onSeg(x1, y1, x2, y2, x4, y4) {
		return true
	}
	if math.Abs(o3) <= eps && onSeg(x3, y3, x4, y4, x1, y1) {
		return true
	}
	if math.Abs(o4) <= eps && onSeg(x3, y3, x4, y4, x2, y2) {
		return true
	}
	return false
}

func distSegToSeg(x1, y1, x2, y2, x3, y3, x4, y4 float64) float64 {
	if segsIntersect(x1, y1, x2, y2, x3, y3, x4, y4) {
		return 0
	}
	d1 := distPtToSeg(x1, y1, x3, y3, x4, y4)
	d2 := distPtToSeg(x2, y2, x3, y3, x4, y4)
	d3 := distPtToSeg(x3, y3, x1, y1, x2, y2)
	d4 := distPtToSeg(x4, y4, x1, y1, x2, y2)
	return math.Min(math.Min(d1, d2), math.Min(d3, d4))
}

func rectOverlap(ax1, ay1, ax2, ay2, bx1, by1, bx2, by2 float64) bool {
	return ax1 < bx2-eps && ax2 > bx1+eps && ay1 < by2-eps && ay2 > by1+eps
}

// distPtToRect returns Euclidean distance from (px,py) to an axis-aligned rectangle centered at (cx,cy).
func distPtToRect(px, py, cx, cy, w, h float64) float64 {
	dx := math.Max(math.Abs(px-cx)-w/2, 0)
	dy := math.Max(math.Abs(py-cy)-h/2, 0)
	return math.Hypot(dx, dy)
}

// distRectToRect returns minimum distance between two axis-aligned rectangles.
func distRectToRect(ax, ay, aw, ah, bx, by, bw, bh float64) float64 {
	dx := math.Max(math.Abs(ax-bx)-(aw+bw)/2, 0)
	dy := math.Max(math.Abs(ay-by)-(ah+bh)/2, 0)
	return math.Hypot(dx, dy)
}

// distSegToRect returns minimum distance between a line segment and an axis-aligned rectangle.
func distSegToRect(x1, y1, x2, y2, cx, cy, w, h float64) float64 {
	hw, hh := w/2, h/2
	rx1, ry1, rx2, ry2 := cx-hw, cy-hh, cx+hw, cy+hh
	// Endpoint inside rect?
	if (x1 >= rx1-eps && x1 <= rx2+eps && y1 >= ry1-eps && y1 <= ry2+eps) ||
		(x2 >= rx1-eps && x2 <= rx2+eps && y2 >= ry1-eps && y2 <= ry2+eps) {
		return 0
	}
	d1 := distSegToSeg(x1, y1, x2, y2, rx1, ry1, rx2, ry1)
	d2 := distSegToSeg(x1, y1, x2, y2, rx2, ry1, rx2, ry2)
	d3 := distSegToSeg(x1, y1, x2, y2, rx2, ry2, rx1, ry2)
	d4 := distSegToSeg(x1, y1, x2, y2, rx1, ry2, rx1, ry1)
	return math.Min(math.Min(d1, d2), math.Min(d3, d4))
}

func distPadToPad(a, b model.BoardPad) float64 {
	if a.Shape == "round" && b.Shape == "round" {
		ra := math.Max(a.WidthMM, a.HeightMM) / 2
		rb := math.Max(b.WidthMM, b.HeightMM) / 2
		return math.Max(distPt(a.XMM, a.YMM, b.XMM, b.YMM)-ra-rb, 0)
	}
	if a.Shape == "round" {
		ra := math.Max(a.WidthMM, a.HeightMM) / 2
		return math.Max(distPtToRect(a.XMM, a.YMM, b.XMM, b.YMM, b.WidthMM, b.HeightMM)-ra, 0)
	}
	if b.Shape == "round" {
		rb := math.Max(b.WidthMM, b.HeightMM) / 2
		return math.Max(distPtToRect(b.XMM, b.YMM, a.XMM, a.YMM, a.WidthMM, a.HeightMM)-rb, 0)
	}
	return distRectToRect(a.XMM, a.YMM, a.WidthMM, a.HeightMM, b.XMM, b.YMM, b.WidthMM, b.HeightMM)
}

func distSegToPad(t model.TrackSegment, p model.BoardPad) float64 {
	if p.Shape == "round" {
		rp := math.Max(p.WidthMM, p.HeightMM) / 2
		return distPtToSeg(p.XMM, p.YMM, t.X1MM, t.Y1MM, t.X2MM, t.Y2MM) - rp - t.WidthMM/2
	}
	return distSegToRect(t.X1MM, t.Y1MM, t.X2MM, t.Y2MM, p.XMM, p.YMM, p.WidthMM, p.HeightMM) - t.WidthMM/2
}

func distViaToPad(v model.Via, p model.BoardPad) float64 {
	rv := v.DiameterMM / 2
	if p.Shape == "round" {
		rp := math.Max(p.WidthMM, p.HeightMM) / 2
		return distPt(v.XMM, v.YMM, p.XMM, p.YMM) - rv - rp
	}
	return distPtToRect(v.XMM, v.YMM, p.XMM, p.YMM, p.WidthMM, p.HeightMM) - rv
}

func distViaToSeg(v model.Via, t model.TrackSegment) float64 {
	return distPtToSeg(v.XMM, v.YMM, t.X1MM, t.Y1MM, t.X2MM, t.Y2MM) - v.DiameterMM/2 - t.WidthMM/2
}

func layerMatches(a, b string) bool {
	if a == b || a == "*.Cu" || b == "*.Cu" {
		return true
	}
	return false
}

type netRule struct {
	traceMM     float64
	clearanceMM float64
	viaDrillMM  float64
	viaDiamMM   float64
}

func buildNetRules(rb *model.RoutedBoard) map[string]netRule {
	def := netRule{
		traceMM:     rb.DesignRules.MinTraceMM,
		clearanceMM: rb.DesignRules.MinClearanceMM,
		viaDrillMM:  rb.DesignRules.MinViaDrillMM,
		viaDiamMM:   rb.DesignRules.MinViaDiameterMM,
	}
	rules := make(map[string]netRule)
	for _, nc := range rb.NetClasses {
		nr := def
		if nc.TraceMM > 0 {
			nr.traceMM = nc.TraceMM
		}
		if nc.ClearanceMM > 0 {
			nr.clearanceMM = nc.ClearanceMM
		}
		if nc.ViaDrillMM != nil && *nc.ViaDrillMM > 0 {
			nr.viaDrillMM = *nc.ViaDrillMM
		}
		if nc.ViaDiameterMM != nil && *nc.ViaDiameterMM > 0 {
			nr.viaDiamMM = *nc.ViaDiameterMM
		}
		for _, net := range nc.Nets {
			rules[net] = nr
		}
	}
	return rules
}

func ruleForNet(rules map[string]netRule, dr model.DesignRulesSpec, net string) netRule {
	if r, ok := rules[net]; ok {
		return r
	}
	return netRule{
		traceMM:     dr.MinTraceMM,
		clearanceMM: dr.MinClearanceMM,
		viaDrillMM:  dr.MinViaDrillMM,
		viaDiamMM:   dr.MinViaDiameterMM,
	}
}

// hvClearanceMM returns the required creepage/clearance in mm for high-voltage
// nets (|voltage| >= 100V), returning 0 for low-voltage nets.
func hvClearanceMM(voltageV float64) float64 {
	av := math.Abs(voltageV)
	if av < 100.0 {
		return 0
	}
	return round4(math.Max(2.5, 1.5+0.005*av))
}

func requiredNetClearance(rb *model.RoutedBoard, rules map[string]netRule, netA, netB string) float64 {
	ca := ruleForNet(rules, rb.DesignRules, netA).clearanceMM
	cb := ruleForNet(rules, rb.DesignRules, netB).clearanceMM
	req := math.Max(rb.DesignRules.MinClearanceMM, math.Max(ca, cb))
	if rb.NetVoltages != nil {
		va := rb.NetVoltages[netA]
		vb := rb.NetVoltages[netB]
		if math.Abs(va) >= 100.0 || math.Abs(vb) >= 100.0 {
			diff := math.Abs(va - vb)
			hv := hvClearanceMM(math.Max(diff, math.Max(math.Abs(va), math.Abs(vb))))
			if hv > req {
				req = hv
			}
		}
	}
	return req
}
