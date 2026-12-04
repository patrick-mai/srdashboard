package main

import "math"

// faceSpec is an ISSF face in millimetres, matching the dashboard SVGs.
// Radius(n) is the outer edge of ring n. The black disk starts at BlackFrom.
type faceSpec struct {
	ID        string
	Label     string
	TenR      float64
	Step      float64
	BlackFrom int
	InnerTen  float64
	Stroke    float64
}

func (f faceSpec) Radius(ring int) float64 {
	return f.TenR + float64(10-ring)*f.Step
}

func (f faceSpec) Outer() float64 { return f.Radius(1) }

func (f faceSpec) Ring8() float64 { return f.Radius(8) }

func (f faceSpec) BlackR() float64 { return f.Radius(f.BlackFrom) }

var faces = []faceSpec{
	{ID: "lg", Label: "Luftgewehr", TenR: 0.25, Step: 2.5, BlackFrom: 4, InnerTen: 0.25, Stroke: 0.12},
	{ID: "lp", Label: "Luftpistole", TenR: 5.75, Step: 8, BlackFrom: 7, InnerTen: 2.5, Stroke: 0.40},
	{ID: "kk", Label: "Kleinkaliber", TenR: 5.2, Step: 8, BlackFrom: 3, InnerTen: 2.5, Stroke: 0.25},
}

func faceByID(id string) faceSpec {
	for _, f := range faces {
		if f.ID == id {
			return f
		}
	}
	return faces[0]
}

// fitHalf is the half-span of the view in millimetres.
// The tight view matches the tablet: at least ring 8, otherwise the trace plus 6 mm, never past ±100.
// The full view is the scoring disk plus the same 4 mm pad the Masterdisplay uses, also capped at ±100.
func fitHalf(face faceSpec, pts []point, full bool) float64 {
	if full {
		h := face.Outer() + 4
		if h > 100 {
			h = 100
		}
		if h < 1 {
			h = 1
		}
		return h
	}
	maxR := 0.0
	for _, p := range pts {
		if math.Abs(p.X) > 200 || math.Abs(p.Y) > 200 {
			continue
		}
		if r := math.Hypot(p.X, p.Y); r > maxR {
			maxR = r
		}
	}
	half := math.Max(face.Ring8(), maxR+6)
	if half > 100 {
		half = 100
	}
	if half < 1 {
		half = 1
	}
	return half
}

func visiblePoints(pts []point) []point {
	if len(pts) == 0 {
		return nil
	}
	out := make([]point, 0, len(pts))
	for _, p := range pts {
		if !finite(p.X) || !finite(p.Y) {
			continue
		}
		if math.Abs(p.X) > 200 || math.Abs(p.Y) > 200 {
			continue
		}
		out = append(out, p)
	}
	return out
}

func penPx(mm, scale float64, minPx, maxPx int) int {
	w := int(math.Round(mm * scale))
	if w < minPx {
		return minPx
	}
	if w > maxPx {
		return maxPx
	}
	return w
}
