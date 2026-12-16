package main

import (
	"math"
	"os"
	"strings"
	"testing"

	"srdashboard/scattfile"
)

func TestViewFromScattReadsAim(t *testing.T) {
	s := scattfile.Session{
		Kind: scattfile.KindBasic, Range: 1, SampleRate: 116, StartedMs: 1_700_000_000_000,
		Shots: []scattfile.Shot{
			{BreakIndex: 1, StartedMs: 1_700_000_000_000, Points: []scattfile.Point{
				{X: 1, Y: 2}, {X: 3, Y: 4}, {X: 5, Y: 6},
			}},
			{BreakIndex: 0, StartedMs: 1_700_000_001_000, Points: []scattfile.Point{
				{X: 8, Y: -2}, {X: 9, Y: -3},
			}},
		},
	}
	b, err := scattfile.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	v, err := viewFromScatt("20261201-183600-bahn1.scatt-basic", b)
	if err != nil {
		t.Fatal(err)
	}
	if v.kind != scattfile.KindBasic || v.rate != 116 || v.rangeN != 1 || v.index != 1 {
		t.Fatalf("view %+v", v)
	}
	pts, br, ok := v.current()
	if !ok || len(pts) != 2 || br != 0 || pts[0].X != 8 || pts[1].Y != 3 {
		t.Fatalf("shot %+v br %d ok %v", pts, br, ok)
	}
	v.step(-1)
	pts, br, ok = v.current()
	if !ok || br != 1 || pts[1].X != 3 {
		t.Fatalf("first shot %+v br %d", pts, br)
	}
	v.step(-1)
	if v.index != 0 {
		t.Fatal(v.index)
	}
	text := v.summary()
	if !strings.Contains(text, "Basic") || !strings.Contains(text, "116 Hz") || !strings.Contains(text, "Schuss 1/2") || !strings.Contains(text, "Abbruch 3.00 / -4.00 mm") {
		t.Fatal(text)
	}
}

func TestViewFromScattExpertAndPastBreak(t *testing.T) {
	s := scattfile.Session{
		Kind: scattfile.KindExpert, Range: 2, SampleRate: 240, StartedMs: 1_700_000_000_000,
		Shots: []scattfile.Shot{{
			BreakIndex: 1628,
			StartedMs:  1_700_000_000_000,
			Points:     []scattfile.Point{{X: 324.27, Y: 380.35}, {X: 10, Y: 0}, {X: -4, Y: 2}},
		}},
	}
	b, err := scattfile.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	v, err := viewFromScatt("probe.scatt-expert", b)
	if err != nil {
		t.Fatal(err)
	}
	pts, br, ok := v.current()
	if !ok || br != 2 || float32(pts[0].X) != float32(324.27) {
		t.Fatalf("pts %+v br %d", pts, br)
	}
	text := v.summary()
	if !strings.Contains(text, "Expert") || !strings.Contains(text, "Abbruch 1628") || !strings.Contains(text, "gezeichnet bei Punkt 2") {
		t.Fatal(text)
	}
	half := fitReview(faceByID("lg"), pts, false)
	if half < 380 {
		t.Fatalf("half %v", half)
	}
}

func TestViewFromScattVendor(t *testing.T) {
	blob := append([]byte("SQLite format 3\x00"), 0x01)
	v, err := viewFromScatt("fremd.scatt-basic", blob)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := v.current(); ok || !strings.Contains(v.summary(), "Spur nicht lesbar") {
		t.Fatal(v.summary())
	}
}

func TestOpenWrittenCapture(t *testing.T) {
	const path = "testdata/2026-12-01-basic/captures/20261201-183600-bahn1.scatt-basic"
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	v, err := openScattFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pts, br, ok := v.current()
	if !ok || v.kind != scattfile.KindBasic || v.rate != 116 || len(pts) != 425 || br != 180 {
		t.Fatalf("kind %s rate %d pts %d br %d ok %v", v.kind, v.rate, len(pts), br, ok)
	}
	if pts[br].X != 0 || pts[br].Y != 0 {
		t.Fatalf("break %+v", pts[br])
	}
}

func TestDecimateKeepKeepsBreak(t *testing.T) {
	pts := make([]point, 500)
	for i := range pts {
		pts[i] = point{X: float64(i), Y: float64(i % 7)}
	}
	out, br := decimateKeep(pts, 321, 40)
	if len(out) > 43 || br < 0 || br >= len(out) {
		t.Fatalf("len %d br %d", len(out), br)
	}
	if out[br].X != 321 || out[0].X != 0 || out[len(out)-1].X != 499 {
		t.Fatalf("ends %v break %v", out[0], out[br])
	}
	same, br2 := decimateKeep(pts[:5], 2, 40)
	if len(same) != 5 || br2 != 2 || same[2].X != 2 {
		t.Fatalf("short %+v %d", same, br2)
	}
}

func TestFiniteAimSkipsNaN(t *testing.T) {
	pts := []point{{X: 1, Y: 1}, {X: math.NaN(), Y: 0}, {X: 4, Y: 5}}
	out, br := finiteAim(pts, 2)
	if len(out) != 2 || br != 1 || out[1].X != 4 {
		t.Fatalf("%+v %d", out, br)
	}
}
