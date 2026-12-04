package main

import "testing"

func TestBahnKeepsScoredTraceWhenNextPointIsStuck(t *testing.T) {
	var b bahnTrack
	b.push([]point{{X: -31.7, Y: 0.9}}, false)
	b.push([]point{{X: -43.7, Y: 31.8}}, false)
	if len(b.pts) != 2 {
		t.Fatalf("scored trace len=%d", len(b.pts))
	}
	b.shot = true
	for i := 0; i < 50; i++ {
		if b.push([]point{{X: -3.258, Y: 5.625}}, true) {
			t.Fatal("stuck point replaced the scored trace")
		}
	}
	if len(b.pts) != 2 || b.pts[1].X != -43.7 {
		t.Fatalf("scored trace lost: %+v", b.pts)
	}
}

func TestBahnReplacesOnceTheNextAimMoves(t *testing.T) {
	var b bahnTrack
	b.push([]point{{X: -31.7, Y: 0.9}, {X: -43.7, Y: 31.8}}, false)
	b.shot = true
	if b.push([]point{{X: -3.2, Y: 5.6}}, true) {
		t.Fatal("first sample of the next aim replaced the trace")
	}
	if !b.push([]point{{X: -2.0, Y: 6.2}}, false) {
		t.Fatal("moving next aim was kept off the trace")
	}
	if len(b.pts) != 2 || b.pts[0].X != -3.2 || b.pts[1].X != -2.0 {
		t.Fatalf("next aim = %+v", b.pts)
	}
	if b.shot {
		t.Fatal("shot flag stayed set")
	}
}

func TestBahnJoinsAShortGapInTheSameAim(t *testing.T) {
	var b bahnTrack
	b.push([]point{{X: 1, Y: 1}}, false)
	if b.push([]point{{X: 1.2, Y: 1.1}}, true) {
		t.Fatal("nearby sample after a gap started a new trace")
	}
	if len(b.pts) != 2 {
		t.Fatalf("len=%d", len(b.pts))
	}
}

func TestBahnMarksTheShotSample(t *testing.T) {
	b := bahnTrack{breakAt: -1, holdBreak: -1}
	b.add([]point{{X: 1, Y: 1}, {X: 2, Y: 1}, {X: 3, Y: 1}}, []bool{false, true, false}, false)
	if b.breakAt != 1 || len(b.pts) != 3 {
		t.Fatalf("break %d pts %+v", b.breakAt, b.pts)
	}
	b.add([]point{{X: 3.001, Y: 1}}, []bool{true}, false)
	if b.breakAt != 1 || len(b.pts) != 3 {
		t.Fatalf("second flag moved break %d len %d", b.breakAt, len(b.pts))
	}
}

func TestBahnDropsRepeatedSamples(t *testing.T) {
	var b bahnTrack
	b.push([]point{{X: 1, Y: 1}}, false)
	b.push([]point{{X: 1.001, Y: 1}}, false)
	b.push([]point{{X: 2, Y: 1}}, false)
	if len(b.pts) != 2 {
		t.Fatalf("len=%d", len(b.pts))
	}
}
