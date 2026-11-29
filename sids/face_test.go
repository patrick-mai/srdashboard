package main

import "math"
import "testing"

func TestFaceRadiiMatchSVG(t *testing.T) {
	lg := faceByID("lg")
	if math.Abs(lg.Ring8()-5.25) > 1e-9 || math.Abs(lg.Outer()-22.75) > 1e-9 || math.Abs(lg.BlackR()-15.25) > 1e-9 {
		t.Fatalf("lg %+v", lg)
	}
	lp := faceByID("lp")
	if math.Abs(lp.Ring8()-21.75) > 1e-9 || math.Abs(lp.BlackR()-29.75) > 1e-9 || math.Abs(lp.Outer()-77.75) > 1e-9 {
		t.Fatalf("lp %+v", lp)
	}
	kk := faceByID("kk")
	if math.Abs(kk.BlackR()-61.2) > 1e-9 || math.Abs(kk.Outer()-77.2) > 1e-9 || math.Abs(kk.Radius(10)-5.2) > 1e-9 {
		t.Fatalf("kk %+v", kk)
	}
	if faceByID("nope").ID != "lg" {
		t.Fatal("unknown face")
	}
}

func TestFitHalf(t *testing.T) {
	lg := faceByID("lg")
	if h := fitHalf(lg, nil, false); math.Abs(h-6) > 1e-9 {
		t.Fatalf("empty tight %v", h)
	}
	pts := []point{{X: 20, Y: 0}}
	if h := fitHalf(lg, pts, false); math.Abs(h-26) > 1e-9 {
		t.Fatalf("trace %v", h)
	}
	far := []point{{X: 190, Y: 0}, {X: 400, Y: 0}}
	if h := fitHalf(lg, far, false); math.Abs(h-100) > 1e-9 {
		t.Fatalf("cap %v", h)
	}
	if h := fitHalf(lg, nil, true); math.Abs(h-26.75) > 1e-9 {
		t.Fatalf("full %v", h)
	}
	got := visiblePoints([]point{{X: 1, Y: 2}, {X: 250, Y: 0}, {X: math.NaN(), Y: 0}})
	if len(got) != 1 || got[0].X != 1 {
		t.Fatalf("visible %v", got)
	}
}

func TestPenPx(t *testing.T) {
	if penPx(0.28, 10, 2, 8) != 3 {
		t.Fatal(penPx(0.28, 10, 2, 8))
	}
	if penPx(0.01, 1, 2, 8) != 2 || penPx(5, 10, 2, 8) != 8 {
		t.Fatal("clamp")
	}
}
