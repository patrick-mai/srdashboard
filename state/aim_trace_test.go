package state

import "testing"

func TestApplyTraceAttachesAndFollowsShot(t *testing.T) {
	ls := NewLiveState(1)
	ls.ApplyTrace(1, 3, []AimPoint{{X: -4, Y: 1}, {X: -2, Y: 0.5}})
	if !ls.ApplyShot(1, &ShotPayload{X: 100, Y: 20, Distance: 102, DecValue: 10.4, FullValue: 10}) {
		t.Fatal("ApplyShot failed")
	}
	snap, ok := ls.RangeSnapshot(1)
	if !ok || len(snap.Shots) != 1 {
		t.Fatalf("shot missing: ok=%v len=%d", ok, len(snap.Shots))
	}
	if len(snap.Shots[0].AimTrace) != 2 {
		t.Fatalf("aim at shot = %d, want 2", len(snap.Shots[0].AimTrace))
	}

	ls.ApplyTrace(1, 3, []AimPoint{{X: -4, Y: 1}, {X: -2, Y: 0.5}, {X: 0.5, Y: -0.2}})
	snap, _ = ls.RangeSnapshot(1)
	if len(snap.Shots[0].AimTrace) != 3 {
		t.Fatalf("follow-through = %d, want 3", len(snap.Shots[0].AimTrace))
	}

	// New aim generation must not keep writing the previous shot.
	ls.ApplyTrace(1, 4, []AimPoint{{X: 8, Y: 8}})
	snap, _ = ls.RangeSnapshot(1)
	if len(snap.Shots[0].AimTrace) != 3 {
		t.Fatalf("after gen bump aim = %d, want frozen 3", len(snap.Shots[0].AimTrace))
	}
}

func TestApplyTraceSnapshotDeepCopiesAim(t *testing.T) {
	ls := NewLiveState(1)
	ls.ApplyTrace(1, 1, []AimPoint{{X: 1, Y: 2}})
	ls.ApplyShot(1, &ShotPayload{X: 10, Y: 0, Distance: 10, DecValue: 10.8, FullValue: 10})
	snap, _ := ls.RangeSnapshot(1)
	snap.Shots[0].AimTrace[0].X = 99
	snap2, _ := ls.RangeSnapshot(1)
	if snap2.Shots[0].AimTrace[0].X != 1 {
		t.Fatalf("snapshot leaked mutation: got %v", snap2.Shots[0].AimTrace[0])
	}
}
