package wettkampf

import (
	"path/filepath"
	"testing"

	"srdashboard/state"
)

func TestWpsBest3UsesWholeValues(t *testing.T) {
	// 9.9, 10.5, 8.2, 9.1, 7.9 → ints 9,10,8,9,7 → best3 = 10+9+9 = 28
	full := []int{9, 10, 8, 9, 7}
	if got := best3IntFromFull(full); got != 28 {
		t.Fatalf("best3=%d want 28", got)
	}
}

func TestWpsDiceSumAndClamp(t *testing.T) {
	dice := normalizeDice([]int{6, 5, 4, 3, 2, 1, 0, 7, -1})
	if dice[6] != 0 || dice[7] != 0 || dice[8] != 0 {
		t.Fatalf("clamp failed: %#v", dice)
	}
	if sum := diceSum(dice); sum != 21 {
		t.Fatalf("diceSum=%d want 21", sum)
	}
}

func TestWpsObserveStoresShotsAndRanking(t *testing.T) {
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	snap := state.RangeSnapshot{
		RangeNum:    1,
		ShooterName: "Anna Müller",
		ClubName:    "SV Adler",
		TeamName:    "Adler I",
		IsWarmup:    false,
		ShotNumber:  5,
		TotalShotsToFire: 5,
		Shots: []state.Shot{
			{FullValue: 9, DecValue: 9.9, IsHot: true},
			{FullValue: 10, DecValue: 10.5, IsHot: true},
			{FullValue: 8, DecValue: 8.2, IsHot: true},
			{FullValue: 9, DecValue: 9.1, IsHot: true},
			{FullValue: 7, DecValue: 7.9, IsHot: true},
		},
	}
	s.Observe(snap)
	v := s.View()
	if len(v.Roster) != 1 {
		t.Fatalf("roster=%#v", v.Roster)
	}
	r := v.Roster[0]
	if len(r.WpsShots) != 5 || r.WpsShots[0].DecValue != 9.9 {
		t.Fatalf("shots=%#v", r.WpsShots)
	}
	if r.WpsBest3Int != 28 {
		t.Fatalf("best3=%d", r.WpsBest3Int)
	}
	if len(v.WpsRanking) != 1 || v.WpsRanking[0].Rank != 1 || v.WpsRanking[0].Best3Int != 28 {
		t.Fatalf("ranking=%#v", v.WpsRanking)
	}
}

func TestWpsPatchCategoryAndDice(t *testing.T) {
	s, _ := Open("")
	s.Observe(state.RangeSnapshot{
		RangeNum: 1, ShooterName: "Jonas Becker", ClubName: "SV Adler",
		Shots: []state.Shot{
			{FullValue: 10, DecValue: 10.2, IsHot: true},
			{FullValue: 9, DecValue: 9.4, IsHot: true},
			{FullValue: 9, DecValue: 9.0, IsHot: true},
			{FullValue: 8, DecValue: 8.5, IsHot: true},
			{FullValue: 8, DecValue: 8.1, IsHot: true},
		},
		ShotNumber: 5, TotalShotsToFire: 5,
	})
	key := s.View().Roster[0].Key
	cat := WpsCategorySchueler
	dice := []int{6, 6, 6, 1, 2, 3, 4, 5, 6}
	v := s.Apply(Patch{Roster: []RosterPatch{{
		Key: key, WpsCategory: &cat, WpsDice: dice,
	}}})
	r := v.Roster[0]
	if r.WpsCategory != WpsCategorySchueler {
		t.Fatalf("category=%q", r.WpsCategory)
	}
	if r.WpsDiceSum != 39 {
		t.Fatalf("diceSum=%d", r.WpsDiceSum)
	}
	// best3 of 10,9,9,8,8 = 28; total = 28+39 = 67
	if r.WpsBest3Int != 28 || r.WpsTotal != 67 {
		t.Fatalf("best3=%d total=%d", r.WpsBest3Int, r.WpsTotal)
	}
	if len(v.WpsRanking) != 1 || v.WpsRanking[0].Total != 67 {
		t.Fatalf("ranking=%#v", v.WpsRanking)
	}
	// team assignment must survive a WPS-only patch
	if r.TeamID == "" {
		t.Fatal("team cleared by wps patch")
	}
}

func TestWpsRankingSortAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wettkampf.xml")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Observe(state.RangeSnapshot{
		RangeNum: 1, ShooterName: "A Low", ClubName: "Club",
		Shots: []state.Shot{{FullValue: 8, DecValue: 8.1, IsHot: true}},
		ShotNumber: 1,
	})
	s.Observe(state.RangeSnapshot{
		RangeNum: 2, ShooterName: "B High", ClubName: "Club",
		Shots: []state.Shot{{FullValue: 10, DecValue: 10.5, IsHot: true}},
		ShotNumber: 1,
	})
	high := WpsCategoryMaennlich
	low := WpsCategoryWeiblich
	s.Apply(Patch{Roster: []RosterPatch{
		{Key: RosterKey("B High", "Club"), WpsCategory: &high, WpsDice: []int{6, 6, 6, 6, 6, 6, 6, 6, 6}},
		{Key: RosterKey("A Low", "Club"), WpsCategory: &low, WpsDice: []int{1, 1, 1, 1, 1, 1, 1, 1, 1}},
	}})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	v := s2.View()
	if len(v.WpsRanking) != 2 {
		t.Fatalf("ranking len=%d", len(v.WpsRanking))
	}
	if v.WpsRanking[0].Name != "B High" || v.WpsRanking[0].Rank != 1 {
		t.Fatalf("first=%#v", v.WpsRanking[0])
	}
	if v.WpsRanking[1].Name != "A Low" {
		t.Fatalf("second=%#v", v.WpsRanking[1])
	}
}

func wpsSnap(name, club string, rng int, resultID string, shots []state.Shot) state.RangeSnapshot {
	return state.RangeSnapshot{
		RangeNum:         rng,
		ShooterName:      name,
		ClubName:         club,
		ResultID:         resultID,
		IsWarmup:         false,
		ShotNumber:       len(shots),
		TotalShotsToFire: 5,
		Shots:            shots,
	}
}

func TestWpsSecondDurchgangKeepsBothStarts(t *testing.T) {
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	first := []state.Shot{
		{FullValue: 9, DecValue: 9.1, IsHot: true},
		{FullValue: 8, DecValue: 8.4, IsHot: true},
		{FullValue: 9, DecValue: 9.0, IsHot: true},
		{FullValue: 7, DecValue: 7.2, IsHot: true},
		{FullValue: 8, DecValue: 8.0, IsHot: true},
	}
	second := []state.Shot{
		{FullValue: 10, DecValue: 10.4, IsHot: true},
		{FullValue: 10, DecValue: 10.1, IsHot: true},
		{FullValue: 9, DecValue: 9.8, IsHot: true},
		{FullValue: 9, DecValue: 9.3, IsHot: true},
		{FullValue: 8, DecValue: 8.6, IsHot: true},
	}
	s.Observe(wpsSnap("Anna Müller", "SV Adler", 1, "11", first))
	v := s.View()
	if len(v.Roster) != 1 || !v.Roster[0].Locked {
		t.Fatalf("first start should lock roster: %#v", v.Roster)
	}
	if len(v.WpsRanking) != 1 || v.WpsRanking[0].Best3Int != 26 {
		t.Fatalf("first ranking=%#v", v.WpsRanking)
	}

	cat := WpsCategoryWeiblich
	s.Apply(Patch{Roster: []RosterPatch{{
		Key: v.WpsRanking[0].Key, WpsCategory: &cat, WpsDice: []int{1, 1, 1, 1, 1, 1, 1, 1, 1},
	}}})

	s.Observe(wpsSnap("Anna Müller", "SV Adler", 2, "12", second[:1]))
	v = s.View()
	if len(v.Roster) != 1 {
		t.Fatalf("team roster must stay one person: %#v", v.Roster)
	}
	if v.Roster[0].WpsBest3Int != 26 {
		t.Fatalf("locked roster overwritten: %#v", v.Roster[0])
	}
	if len(v.WpsRanking) != 2 {
		t.Fatalf("second durchgang missing: %#v", v.WpsRanking)
	}

	s.Observe(wpsSnap("Anna Müller", "SV Adler", 2, "12", second))
	v = s.View()
	if len(v.WpsRanking) != 2 {
		t.Fatalf("ranking=%#v", v.WpsRanking)
	}
	var firstRow, secondRow *WpsRankingEntry
	for i := range v.WpsRanking {
		row := v.WpsRanking[i]
		if row.Durchgang == 1 {
			firstRow = &v.WpsRanking[i]
		}
		if row.Durchgang == 2 {
			secondRow = &v.WpsRanking[i]
		}
	}
	if firstRow == nil || secondRow == nil {
		t.Fatalf("durchgang labels missing: %#v", v.WpsRanking)
	}
	if firstRow.Starts != 2 || secondRow.Starts != 2 {
		t.Fatalf("starts first=%d second=%d", firstRow.Starts, secondRow.Starts)
	}
	if firstRow.Best3Int != 26 || firstRow.DiceSum != 9 || firstRow.Category != WpsCategoryWeiblich {
		t.Fatalf("first start lost: %#v", firstRow)
	}
	if secondRow.Best3Int != 29 {
		t.Fatalf("second best3=%d want 29", secondRow.Best3Int)
	}
	if secondRow.Category != WpsCategoryWeiblich {
		t.Fatalf("category not copied: %#v", secondRow)
	}
	if secondRow.Key == firstRow.Key {
		t.Fatal("starts must keep distinct keys")
	}

	dice := []int{6, 6, 6, 6, 6, 6, 6, 6, 6}
	s.Apply(Patch{Roster: []RosterPatch{{Key: secondRow.Key, WpsDice: dice}}})
	v = s.View()
	for _, row := range v.WpsRanking {
		if row.Durchgang == 1 && row.DiceSum != 9 {
			t.Fatalf("first dice changed: %#v", row)
		}
		if row.Durchgang == 2 && (row.DiceSum != 54 || row.Total != 83) {
			t.Fatalf("second dice=%#v", row)
		}
	}
}

func TestWpsSecondDurchgangWithoutResultID(t *testing.T) {
	s, _ := Open("")
	done := []state.Shot{
		{FullValue: 8, DecValue: 8.0, IsHot: true},
		{FullValue: 8, DecValue: 8.1, IsHot: true},
		{FullValue: 8, DecValue: 8.2, IsHot: true},
		{FullValue: 8, DecValue: 8.3, IsHot: true},
		{FullValue: 8, DecValue: 8.4, IsHot: true},
	}
	s.Observe(wpsSnap("Jonas Becker", "SV Adler", 1, "", done))
	s.Observe(wpsSnap("Jonas Becker", "SV Adler", 1, "", done[:2]))
	v := s.View()
	if len(v.WpsRanking) != 2 {
		t.Fatalf("restart without result id ranking=%#v", v.WpsRanking)
	}
	if v.WpsRanking[0].Name != "Jonas Becker" || v.WpsRanking[1].Name != "Jonas Becker" {
		t.Fatalf("names=%#v", v.WpsRanking)
	}
}
