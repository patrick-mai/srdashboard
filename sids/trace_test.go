package main

import (
	"encoding/binary"
	"math"
	"testing"
)

func encodePairs(pts []point) []byte {
	raw := make([]byte, len(pts)*16)
	for i, p := range pts {
		binary.LittleEndian.PutUint64(raw[i*16:], math.Float64bits(p.X))
		binary.LittleEndian.PutUint64(raw[i*16+8:], math.Float64bits(p.Y))
	}
	return raw
}

func wave(n int) []point {
	pts := make([]point, n)
	for i := range pts {
		pts[i] = point{X: 2 + float64(i)*0.08, Y: 1 + math.Sin(float64(i)/8)*3}
	}
	return pts
}

func TestExtractRun(t *testing.T) {
	pts := wave(80)
	runs := extractRuns(0x2000, encodePairs(pts), 30, 40)
	if len(runs) != 1 {
		t.Fatalf("runs = %d", len(runs))
	}
	if runs[0].addr != 0x2000 {
		t.Fatalf("addr = %#x", runs[0].addr)
	}
	if math.Abs(runs[0].pts[0].X-pts[0].X) > 1e-9 || math.Abs(runs[0].pts[len(pts)-1].Y-pts[len(pts)-1].Y) > 1e-9 {
		t.Fatalf("endpoints got %v .. %v", runs[0].pts[0], runs[0].pts[len(runs[0].pts)-1])
	}
}

func TestExtractRejectsFlat(t *testing.T) {
	pts := make([]point, 80)
	for i := range pts {
		pts[i] = point{X: 1.25, Y: -0.5}
	}
	if runs := extractRuns(0, encodePairs(pts), 30, 40); len(runs) != 0 {
		t.Fatalf("flat run accepted: %d", len(runs))
	}
}

func TestPickLiveIgnoresStillCopy(t *testing.T) {
	still := run{addr: 1, pts: wave(50)}
	moving := run{addr: 2, pts: wave(40)}
	next := append(wave(40), point{X: 6, Y: 4})
	got, ok := pickLive([]run{still, moving}, []run{still, {addr: 2, pts: next}})
	if !ok || got.addr != 2 {
		t.Fatalf("got addr=%d ok=%v", got.addr, ok)
	}
}

func TestDecimateKeepsLast(t *testing.T) {
	pts := wave(100)
	out := decimate(pts, 5, 10)
	if len(out) > 11 {
		t.Fatalf("len %d", len(out))
	}
	last := out[len(out)-1]
	want := pts[len(pts)-1]
	if last != want {
		t.Fatalf("last = %v, want %v", last, want)
	}
}

func TestFollowBumpsOnShrink(t *testing.T) {
	var f follow
	if g := f.observe(0x1000, 80); g != 1 {
		t.Fatalf("gen %d", g)
	}
	if g := f.observe(0x1000, 90); g != 1 {
		t.Fatalf("growth gen %d", g)
	}
	if g := f.observe(0x1000, 20); g != 2 {
		t.Fatalf("shrink gen %d", g)
	}
}
