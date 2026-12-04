package state

import "testing"

func TestApplyLaneUpdateBeforeFirstShot(t *testing.T) {
	ls := NewLiveState(2)
	warm := true
	if !ls.ApplyLaneUpdate(LaneUpdate{
		Range:       2,
		ShooterName: "  Anna   Müller ",
		DiscType:    "lg",
		Discipline:  "LG 30 Schuss Auflage",
		TotalShots:  30,
		Warmup:      &warm,
	}) {
		t.Fatal("expected a change")
	}
	if ls.ApplyLaneUpdate(LaneUpdate{
		Range:       2,
		ShooterName: "Anna Müller",
		DiscType:    "LG",
		Discipline:  "LG 30 Schuss Auflage",
		TotalShots:  30,
		Warmup:      &warm,
	}) {
		t.Fatal("repeat assignment must not count as a change")
	}

	rs, ok := ls.RangeSnapshot(2)
	if !ok {
		t.Fatal("missing range")
	}
	if rs.ShooterName != "Anna Müller" || rs.DiscType != "LG" || rs.Discipline != "LG 30 Schuss Auflage" {
		t.Fatalf("lane = %#v", rs)
	}
	if rs.TotalShotsToFire != 30 || !rs.IsWarmup || rs.ShotNumber != 0 {
		t.Fatalf("program/probe = total %d warmup %v shots %d", rs.TotalShotsToFire, rs.IsWarmup, rs.ShotNumber)
	}

	if !ls.ApplyLaneUpdate(LaneUpdate{Range: 2, ClubName: "SV Adler", RequireName: "anna müller"}) {
		t.Fatal("club fill should apply")
	}
	rs, _ = ls.RangeSnapshot(2)
	if rs.ClubName != "SV Adler" || rs.ShooterName != "Anna Müller" {
		t.Fatalf("after club: %#v", rs)
	}
	if ls.ApplyLaneUpdate(LaneUpdate{Range: 2, ClubName: "Andere", RequireName: "Jonas Becker"}) {
		t.Fatal("club for a different shooter must not apply")
	}

	if !ls.ApplyShot(2, &ShotPayload{
		X: 10, Y: -4, Distance: 10.8, DecValue: 10.5, FullValue: 10, IsWarmup: true,
		Shooter:  &ShotShooter{Firstname: "Anna", Lastname: "Müller"},
		DiscType: "LG",
		MenuItem: &struct {
			MenuPointName string `json:"MenuPointName"`
			MenuItemName  string `json:"MenuItemName"`
		}{MenuItemName: "LG 30 Schuss Auflage"},
	}) {
		t.Fatal("shot")
	}
	rs, _ = ls.RangeSnapshot(2)
	if rs.ShotNumber != 1 || rs.ShooterName != "Anna Müller" || !rs.IsWarmup {
		t.Fatalf("first shot should keep the preassigned shooter: %#v", rs)
	}
	if len(ls.SessionResults()) != 1 {
		t.Fatalf("preassignment must not archive an empty start: %#v", ls.SessionResults())
	}
	if !ls.ApplyLaneUpdate(LaneUpdate{Range: 2, ClubName: "SV Neu", RequireName: "Anna Müller"}) {
		t.Fatal("club should still fill after shots exist")
	}
	rs, _ = ls.RangeSnapshot(2)
	if rs.ClubName != "SV Neu" || rs.ShotNumber != 1 {
		t.Fatalf("club update changed the series: %#v", rs)
	}

	cold := false
	if ls.ApplyLaneUpdate(LaneUpdate{
		Range: 2, ShooterName: "Anna Müller", Discipline: "LG 40 Schuss", TotalShots: 40, Warmup: &cold,
	}) {
		t.Fatal("lane update must not rewrite a lane that already has shots")
	}
	rs, _ = ls.RangeSnapshot(2)
	if rs.Discipline != "LG 30 Schuss Auflage" || rs.TotalShotsToFire != 30 || !rs.IsWarmup || rs.ShotNumber != 1 {
		t.Fatalf("shot lane was rewritten: %#v", rs)
	}
}

func TestApplyLaneUpdateShooterChangeArchives(t *testing.T) {
	ls := NewLiveState(1)
	ls.ApplyShot(1, &ShotPayload{
		X: 1, Y: 1, Distance: 1.4, DecValue: 10.8, FullValue: 10,
		Shooter: &ShotShooter{Firstname: "Anna", Lastname: "Müller", Club: &ShotClub{Name: "SV Adler"}},
	})
	if !ls.ApplyLaneUpdate(LaneUpdate{Range: 1, ShooterName: "Jonas Becker", DiscType: "kk", Discipline: "KK 40 Schuss", TotalShots: 40}) {
		t.Fatal("expected shooter change")
	}
	rs, _ := ls.RangeSnapshot(1)
	if rs.ShooterName != "Jonas Becker" || rs.ShotNumber != 0 || rs.ClubName != "" {
		t.Fatalf("new shooter should start clean: %#v", rs)
	}
	if rs.DiscType != "KK" || rs.TotalShotsToFire != 40 {
		t.Fatalf("new program = %#v", rs)
	}
	found := false
	for _, s := range ls.SessionResults() {
		if !s.Live && s.ShooterName == "Anna Müller" && s.ShotNumber == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("previous start not archived: %#v", ls.SessionResults())
	}
}

func TestApplyLaneUpdateUnknownRange(t *testing.T) {
	ls := NewLiveState(1)
	if ls.ApplyLaneUpdate(LaneUpdate{Range: 4, ShooterName: "Anna Müller"}) {
		t.Fatal("range 4 is not configured")
	}
}

func TestPreisschiessenFlexLikeLoginThenFirstUDPShot(t *testing.T) {
	ls := NewLiveState(2)
	warm := true
	if !ls.ApplyLaneUpdate(LaneUpdate{
		Range:       1,
		ShooterName: "Berta Klein",
		DiscType:    "LP",
		Discipline:  "LP 40 Schuss",
		TotalShots:  40,
		Warmup:      &warm,
	}) {
		t.Fatal("expected VIZ preassignment")
	}

	if !ls.ApplyShot(1, &ShotPayload{
		X: 10, Y: -5, Distance: 11.2, DecValue: 9.7, FullValue: 9, IsWarmup: true,
		Shooter:  &ShotShooter{Firstname: "Berta", Lastname: "Klein"},
		DiscType: "LP",
		MenuItem: &struct {
			MenuPointName string `json:"MenuPointName"`
			MenuItemName  string `json:"MenuItemName"`
		}{MenuPointName: "Sportordnung", MenuItemName: "LP 40 Schuss"},
	}) {
		t.Fatal("first shot")
	}

	rs, _ := ls.RangeSnapshot(1)
	if rs.ShooterName != "Berta Klein" {
		t.Fatalf("ShooterName = %q, want Berta Klein", rs.ShooterName)
	}
	if rs.DiscType != "LP" {
		t.Fatalf("DiscType = %q, want LP", rs.DiscType)
	}
	if rs.Discipline != "LP 40 Schuss" {
		t.Fatalf("Discipline = %q, want LP 40 Schuss", rs.Discipline)
	}
	if rs.TotalShotsToFire != 40 {
		t.Fatalf("TotalShotsToFire = %d, want 40", rs.TotalShotsToFire)
	}
	if rs.ShotNumber != 1 || !rs.IsWarmup {
		t.Fatalf("state after first shot = %#v", rs)
	}
}
