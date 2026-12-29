package mech

import (
	"fmt"
	"math"
	"strings"
)

type Vec3 struct {
	X, Y, Z float64
}

type Triangle struct {
	A, B, C Vec3
	Normal  Vec3
}

// Mesh collects oriented 3D triangles for deterministic ASCII STL export.
type Mesh struct {
	Tris []Triangle
}

func sub(a, b Vec3) Vec3 {
	return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z}
}

func cross(a, b Vec3) Vec3 {
	return Vec3{
		a.Y*b.Z - a.Z*b.Y,
		a.Z*b.X - a.X*b.Z,
		a.X*b.Y - a.Y*b.X,
	}
}

func normalize(v Vec3) (Vec3, bool) {
	l := math.Sqrt(v.X*v.X + v.Y*v.Y + v.Z*v.Z)
	if l < 1e-12 {
		return Vec3{}, false
	}
	return Vec3{v.X / l, v.Y / l, v.Z / l}, true
}

// AddTri appends a triangle computing its outward unit normal; skips degenerate tris.
func (m *Mesh) AddTri(a, b, c Vec3) {
	n, ok := normalize(cross(sub(b, a), sub(c, a)))
	if !ok {
		return
	}
	m.Tris = append(m.Tris, Triangle{A: a, B: b, C: c, Normal: n})
}

// AddQuad splits a counter-clockwise quad (a,b,c,d) into two outward-facing triangles.
func (m *Mesh) AddQuad(a, b, c, d Vec3) {
	m.AddTri(a, b, c)
	m.AddTri(a, c, d)
}

// AddBox adds a watertight axis-aligned box spanning [x1..x2] x [y1..y2] x [z1..z2].
func (m *Mesh) AddBox(x1, y1, z1, x2, y2, z2 float64) {
	if x2 <= x1 || y2 <= y1 || z2 <= z1 {
		return
	}
	p000 := Vec3{x1, y1, z1}
	p100 := Vec3{x2, y1, z1}
	p110 := Vec3{x2, y2, z1}
	p010 := Vec3{x1, y2, z1}
	p001 := Vec3{x1, y1, z2}
	p101 := Vec3{x2, y1, z2}
	p111 := Vec3{x2, y2, z2}
	p011 := Vec3{x1, y2, z2}

	m.AddQuad(p001, p101, p111, p011) // +Z top
	m.AddQuad(p000, p010, p110, p100) // -Z bottom
	m.AddQuad(p000, p100, p101, p001) // -Y front
	m.AddQuad(p110, p010, p011, p111) // +Y back
	m.AddQuad(p010, p000, p001, p011) // -X left
	m.AddQuad(p100, p110, p111, p101) // +X right
}

// AddCylinder adds a watertight vertical cylinder centered at (cx, cy) from z1 to z2.
func (m *Mesh) AddCylinder(cx, cy, r, z1, z2 float64, segs int) {
	if r <= 0 || z2 <= z1 || segs < 8 {
		return
	}
	bc := Vec3{cx, cy, z1}
	tc := Vec3{cx, cy, z2}
	for i := 0; i < segs; i++ {
		a0 := 2 * math.Pi * float64(i) / float64(segs)
		a1 := 2 * math.Pi * float64(i+1) / float64(segs)
		b0 := Vec3{cx + r*math.Cos(a0), cy + r*math.Sin(a0), z1}
		b1 := Vec3{cx + r*math.Cos(a1), cy + r*math.Sin(a1), z1}
		t0 := Vec3{cx + r*math.Cos(a0), cy + r*math.Sin(a0), z2}
		t1 := Vec3{cx + r*math.Cos(a1), cy + r*math.Sin(a1), z2}

		m.AddTri(tc, t0, t1)    // top cap (+Z)
		m.AddTri(bc, b1, b0)    // bottom cap (-Z)
		m.AddQuad(b0, b1, t1, t0) // side wall
	}
}

// AddPatchWithHole builds a watertight rectangular plate [x1..x2] x [y1..y2] x [z1..z2]
// containing a single circular through-hole centered at (hx, hy) of radius r.
func (m *Mesh) AddPatchWithHole(x1, y1, x2, y2, z1, z2, hx, hy, r float64, segs int) {
	// Ray-to-rectangle intersection from hole center (hx, hy) at angle theta.
	rayRect := func(theta float64) (float64, float64) {
		dx, dy := math.Cos(theta), math.Sin(theta)
		tMin := math.Inf(1)
		if dx > 1e-12 {
			tMin = math.Min(tMin, (x2-hx)/dx)
		} else if dx < -1e-12 {
			tMin = math.Min(tMin, (x1-hx)/dx)
		}
		if dy > 1e-12 {
			tMin = math.Min(tMin, (y2-hy)/dy)
		} else if dy < -1e-12 {
			tMin = math.Min(tMin, (y1-hy)/dy)
		}
		return hx + dx*tMin, hy + dy*tMin
	}

	// Build sorted angles containing uniform ring angles + exact 4 rectangle corners
	// so outer boundary edges match rectangle corners cleanly with zero gaps.
	angles := make([]float64, 0, segs+4)
	for i := 0; i < segs; i++ {
		angles = append(angles, 2*math.Pi*float64(i)/float64(segs))
	}
	corners := [][2]float64{{x2, y1}, {x2, y2}, {x1, y2}, {x1, y1}}
	for _, c := range corners {
		a := math.Atan2(c[1]-hy, c[0]-hx)
		if a < 0 {
			a += 2 * math.Pi
		}
		angles = append(angles, a)
	}
	// Insertion sort + deduplicate close angles.
	for i := 1; i < len(angles); i++ {
		key := angles[i]
		j := i - 1
		for j >= 0 && angles[j] > key {
			angles[j+1] = angles[j]
			j--
		}
		angles[j+1] = key
	}
	uniq := make([]float64, 0, len(angles))
	for _, a := range angles {
		if len(uniq) == 0 || a-uniq[len(uniq)-1] > 1e-4 {
			uniq = append(uniq, a)
		}
	}
	if len(uniq) > 1 && (2*math.Pi-(uniq[len(uniq)-1]-uniq[0])) < 1e-4 {
		uniq = uniq[:len(uniq)-1]
	}

	n := len(uniq)
	for i := 0; i < n; i++ {
		a0 := uniq[i]
		a1 := uniq[(i+1)%n]
		ox0, oy0 := rayRect(a0)
		ox1, oy1 := rayRect(a1)
		ix0, iy0 := hx+r*math.Cos(a0), hy+r*math.Sin(a0)
		ix1, iy1 := hx+r*math.Cos(a1), hy+r*math.Sin(a1)

		// Top face (+Z) ring segment.
		m.AddQuad(
			Vec3{ix0, iy0, z2},
			Vec3{ox0, oy0, z2},
			Vec3{ox1, oy1, z2},
			Vec3{ix1, iy1, z2},
		)
		// Bottom face (-Z) ring segment.
		m.AddQuad(
			Vec3{ix0, iy0, z1},
			Vec3{ix1, iy1, z1},
			Vec3{ox1, oy1, z1},
			Vec3{ox0, oy0, z1},
		)
		// Inner hole wall (normal pointing inward toward hole axis).
		m.AddQuad(
			Vec3{ix0, iy0, z1},
			Vec3{ix0, iy0, z2},
			Vec3{ix1, iy1, z2},
			Vec3{ix1, iy1, z1},
		)
		// Outer perimeter wall segment.
		m.AddQuad(
			Vec3{ox0, oy0, z1},
			Vec3{ox1, oy1, z1},
			Vec3{ox1, oy1, z2},
			Vec3{ox0, oy0, z2},
		)
	}
}

// Merge appends all triangles from other into m.
func (m *Mesh) Merge(other *Mesh) {
	if other == nil {
		return
	}
	m.Tris = append(m.Tris, other.Tris...)
}

// FormatASCII encodes the mesh as deterministic ASCII STL (no timestamps).
func (m *Mesh) FormatASCII(solidName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "solid %s\n", solidName)
	for _, t := range m.Tris {
		fmt.Fprintf(&b, "  facet normal %.6f %.6f %.6f\n", t.Normal.X, t.Normal.Y, t.Normal.Z)
		b.WriteString("    outer loop\n")
		fmt.Fprintf(&b, "      vertex %.6f %.6f %.6f\n", t.A.X, t.A.Y, t.A.Z)
		fmt.Fprintf(&b, "      vertex %.6f %.6f %.6f\n", t.B.X, t.B.Y, t.B.Z)
		fmt.Fprintf(&b, "      vertex %.6f %.6f %.6f\n", t.C.X, t.C.Y, t.C.Z)
		b.WriteString("    endloop\n")
		b.WriteString("  endfacet\n")
	}
	fmt.Fprintf(&b, "endsolid %s\n", solidName)
	return b.String()
}
