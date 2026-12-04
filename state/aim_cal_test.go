package state

import (
	"testing"
	"time"
)

func TestAimCalUsesFlaggedSample(t *testing.T) {
	ls := NewLiveState(1)
	now := time.Now()
	ls.ApplyTrace(1, 1, []AimPoint{{X: 0, Y: -22, Shot: true}, {X: 1, Y: -21}})
	ls.ApplyShotAt(1, &ShotPayload{X: 0, Y: 0, FullValue: 10, DecValue: 10.9, Distance: 22}, now, now)
	dx, dy, ok := ls.AimCal(1)
	if !ok || dx != 0 || dy != 22 {
		t.Fatalf("cal %v %v ok=%v", dx, dy, ok)
	}
}

func TestAimCalWaitsForTheShotMark(t *testing.T) {
	ls := NewLiveState(1)
	now := time.Now()
	ls.ApplyTrace(1, 1, []AimPoint{{X: 0, Y: -22}})
	ls.ApplyShotAt(1, &ShotPayload{X: 0, Y: 0, FullValue: 10, DecValue: 10.9, Distance: 22}, now, now)
	if _, _, ok := ls.AimCal(1); ok {
		t.Fatal("unmarked trace produced a correction")
	}
}

func TestAimCalRejectsAWildOffset(t *testing.T) {
	ls := NewLiveState(1)
	now := time.Now()
	ls.ApplyTrace(1, 1, []AimPoint{{X: 0, Y: -180, Shot: true}})
	ls.ApplyShotAt(1, &ShotPayload{X: 0, Y: 0, FullValue: 9, DecValue: 9.0, Distance: 180}, now, now)
	if _, _, ok := ls.AimCal(1); ok {
		t.Fatal("wild offset accepted")
	}
}
