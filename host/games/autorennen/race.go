package autorennen

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"srdashboard/host/games/gameutil"
	"srdashboard/host/logicapi"
	"srdashboard/state"
)

func (rs *RaceState) applyGridShot(car *CarState, ctx logicapi.ShotContext) []logicapi.PluginEvent {
	var events []logicapi.PluginEvent
	if isZeroShot(ctx.Shot) {
		car.LastSpeed = 0
		car.LastBoostKind = "miss"
		setCarNote(car, "miss", "Nullschuss — kein Tempo")
		events = append(events, logicapi.PluginEvent{Type: "miss", Data: map[string]any{"rangeNum": car.RangeNum, "grid": true}})
	} else {
		score := rs.compressPace(effectiveScore(ctx.Shot, car.Handicap))
		car.LastSpeed = score
		car.LastBoostKind = ""
	}
	car.ShotThisRound = true
	car.ShotsFired = 1
	car.SkippedConsecutive = 0
	car.HasLastShot = true
	car.LastShotX = ctx.Shot.X
	car.LastShotY = ctx.Shot.Y
	storeShotCoords(car, ctx.Shot)

	// When all racing cars have fired grid shot, set positions
	all := true
	type scored struct {
		car   *CarState
		score float64
	}
	var list []scored
	for _, c := range rs.Cars {
		if c == nil || !c.Active || c.Status != StatusRacing {
			continue
		}
		if c.ShotsFired < 1 {
			all = false
		} else {
			list = append(list, scored{c, c.LastSpeed})
		}
	}
	if all && len(list) > 0 {
		sort.Slice(list, func(i, j int) bool { return list[i].score > list[j].score })
		for i, s := range list {
			s.car.Position = i + 1
		}
		rs.snapFieldToSection(1)
		rs.GridSet = true
		rs.CurrentRound = 2
		rs.RoundOpenedAt = nil
		for _, c := range rs.Cars {
			c.ShotThisRound = false
		}
		rs.refreshPlaceReasons()
		events = append(events, logicapi.PluginEvent{Type: "grid_set"})
	}
	return events
}

type overtakeResult struct {
	inDRS      bool
	passed     bool
	usedDRS    bool
	otherRange int
	otherPace  float64
}

func (rs *RaceState) applyPowerShot(car *CarState, ctx logicapi.ShotContext) []logicapi.PluginEvent {
	var events []logicapi.PluginEvent
	shotNum := car.ShotsFired + 1
	section := rs.sectionOfShot(shotNum)

	// Zero: pace 0 for this shot only — still counts as the shared round.
	if isZeroShot(ctx.Shot) {
		car.LastSpeed = 0
		car.HighStreak = 0
		car.LastBoostKind = "miss"
		setCarNote(car, "miss", "Nullschuss — kein Tempo")
		storeShotCoords(car, ctx.Shot)
		events = append(events, logicapi.PluginEvent{Type: "miss", Data: map[string]any{
			"rangeNum": car.RangeNum, "section": section,
		}})
		return events
	}

	score := rs.compressPace(effectiveScore(ctx.Shot, car.Handicap))
	boost := 1.0
	car.LastBoostKind = ""
	if car.StreakBoostUntil >= car.ShotsFired {
		boost = gameutil.CfgFloat(rs.Config, "streakBonus", 1.15)
		car.LastBoostKind = "streak"
	}
	speed := score * boost
	inDRS := rs.sectionInDRS(section)

	// streak
	thresh := gameutil.CfgFloat(rs.Config, "highShotThreshold", 9.0)
	if ctx.Shot.DecValue >= thresh || float64(ctx.Shot.FullValue) >= thresh {
		car.HighStreak++
		if car.HighStreak >= 3 {
			car.StreakBoostUntil = car.ShotsFired + 3
			events = append(events, logicapi.PluginEvent{Type: "streak_bonus", Data: map[string]any{"rangeNum": car.RangeNum}})
			car.HighStreak = 0
		}
	} else {
		car.HighStreak = 0
	}

	// hole-in-hole: temporary pace boost for this section's pass check
	if (ctx.Shot.FullValue == 9 || ctx.Shot.FullValue == 10) && car.HasLastShot {
		dsgPerMm := gameutil.CfgFloat(rs.Config, "dsgPerMm", 100)
		pelletR := gameutil.CfgFloat(rs.Config, "shotDiameterMm", 4.5) / 2 * dsgPerMm
		overlap := gameutil.CircleOverlapRatio(
			float64(car.LastShotX), float64(car.LastShotY),
			float64(ctx.Shot.X), float64(ctx.Shot.Y),
			pelletR,
		)
		minO := gameutil.CfgFloat(rs.Config, "holeInHoleMinOverlap", 0.5)
		if overlap > minO {
			speed *= 1.0 + gameutil.CfgFloat(rs.Config, "holeInHoleBonus", 0.05)
			car.LastBoostKind = "hole_in_hole"
			events = append(events, logicapi.PluginEvent{Type: "hole_in_hole", Data: map[string]any{
				"rangeNum": car.RangeNum, "overlap": overlap,
			}})
		}
	}
	storeShotCoords(car, ctx.Shot)
	car.LastSpeed = speed

	ot := rs.trySectionPass(car, speed, section)

	if inDRS {
		if ot.usedDRS {
			car.LastBoostKind = "drs"
		}
		events = append(events, logicapi.PluginEvent{Type: "drs_active", Data: map[string]any{
			"rangeNum": car.RangeNum,
			"section":  section,
			"passed":   ot.usedDRS,
		}})
	}
	if ot.passed {
		events = append(events, logicapi.PluginEvent{Type: "overtake", Data: map[string]any{
			"rangeNum":   car.RangeNum,
			"section":    section,
			"viaDRS":     ot.usedDRS,
			"otherRange": ot.otherRange,
			"myPace":     speed,
			"otherPace":  ot.otherPace,
		}})
	}
	return events
}

func (rs *RaceState) carByPosition(pos int) *CarState {
	for _, c := range rs.Cars {
		if c == nil || !c.Active || c.Status == StatusCrashed {
			continue
		}
		if c.Status != StatusRacing && c.Status != StatusFinished {
			continue
		}
		if c.Position == pos {
			return c
		}
	}
	return nil
}

// trySectionPass compares this section's pace to the car ahead in race order.
// On success the positions swap; geographic progress is applied by snapFieldToSection.
// Only compares against cars that have already shot this round — otherwise LastSpeed
// is from the previous round and shot order would decide places.
// In DRS, chase pace is boosted by 1+min(placesBehind,3)*drsStackPerPlace.
func (rs *RaceState) trySectionPass(car *CarState, speed float64, section int) overtakeResult {
	res := overtakeResult{inDRS: rs.sectionInDRS(section)}
	if car.Position <= 1 {
		return res
	}
	ahead := rs.carByPosition(car.Position - 1)
	if ahead == nil || ahead.Status == StatusCrashed {
		return res
	}
	// Wait until the car ahead has posted this round's pace.
	if !ahead.ShotThisRound && ahead.Status == StatusRacing {
		return res
	}
	res.otherRange = ahead.RangeNum
	res.otherPace = ahead.LastSpeed
	ratio := gameutil.CfgFloat(rs.Config, "overtakeRatio", 1.12)
	canPass := false
	viaDRS := false
	if res.inDRS {
		placesBehind := car.Position - 1
		if placesBehind > 3 {
			placesBehind = 3
		}
		boost := 1.0 + float64(placesBehind)*gameutil.CfgFloat(rs.Config, "drsStackPerPlace", 0.12)
		if speed*boost >= ahead.LastSpeed {
			canPass = true
			viaDRS = true
		}
	}
	if !canPass && speed >= ahead.LastSpeed*ratio {
		canPass = true
	}
	if !canPass {
		reason := fmt.Sprintf("Kein Überholen — Bahn %d zu stark (%.1f vs %.1f)", ahead.RangeNum, ahead.LastSpeed, speed)
		if res.inDRS {
			reason = fmt.Sprintf("Bahn %d mit DRS nicht eingeholt (%.1f vs %.1f)", ahead.RangeNum, ahead.LastSpeed, speed)
		}
		setCarNote(car, "blocked", reason)
		return res
	}
	car.Position, ahead.Position = ahead.Position, car.Position
	res.passed = true
	res.usedDRS = viaDRS
	drsTag := ""
	if viaDRS {
		drsTag = " — DRS"
	}
	setCarNote(car, "overtake", fmt.Sprintf("Überholt Bahn %d%s", ahead.RangeNum, drsTag))
	loseTag := ""
	if viaDRS {
		loseTag = " — DRS aktiv"
	}
	setCarNote(ahead, "overtaken", fmt.Sprintf("Platz verloren an Bahn %d%s", car.RangeNum, loseTag))
	return res
}

// resolveRoundPasses repeatedly applies section passes among cars that have
// already shot this round, so order matches this round's paces regardless of
// who fired first.
func (rs *RaceState) resolveRoundPasses(section int) {
	for pass := 0; pass < rs.NumRanges; pass++ {
		moved := false
		for i := 1; i <= rs.NumRanges; i++ {
			car := rs.Cars[strconv.Itoa(i)]
			if car == nil || car.Status != StatusRacing || !car.ShotThisRound {
				continue
			}
			if car.Position <= 1 {
				continue
			}
			ot := rs.trySectionPass(car, car.LastSpeed, section)
			if ot.passed {
				moved = true
			}
		}
		if !moved {
			return
		}
	}
}

// snapFieldToSection parks the whole field at the given shot's section marker,
// ordered by race Position. Everyone shares the section so beginners are not
// left behind on the track — only order differs.
func (rs *RaceState) snapFieldToSection(shotNum int) {
	stint := rs.stintSize()
	if shotNum < 1 {
		shotNum = 1
	}
	section := rs.sectionOfShot(shotNum)
	lap := (shotNum - 1) / stint
	base := float64(lap) + float64(section)/float64(stint)

	var list []*CarState
	for _, c := range rs.Cars {
		if c == nil || c.Status == StatusCrashed {
			continue
		}
		if c.Status == StatusRacing || c.Status == StatusFinished {
			list = append(list, c)
		}
	}
	if len(list) == 0 {
		return
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Position != list[j].Position {
			return list[i].Position < list[j].Position
		}
		return list[i].RangeNum < list[j].RangeNum
	})
	// Pack inside ~65% of one section so sprites stay on this marker, not the next.
	sectionSpan := 1.0 / float64(stint)
	gap := (sectionSpan * 0.65) / float64(len(list))
	if gap < 0.006 {
		gap = 0.006
	}
	if gap > 0.02 {
		gap = 0.02
	}
	for i, c := range list {
		c.Position = i + 1
		c.Progress = base - float64(i)*gap
	}
}

// applyOvertake delegates to section pass logic (no continuous progress deltas).
func (rs *RaceState) applyOvertake(car *CarState, speed, desiredDelta float64) overtakeResult {
	_ = desiredDelta
	shotNum := car.ShotsFired
	if shotNum < 1 {
		shotNum = 1
	}
	section := rs.sectionOfShot(shotNum)
	ot := rs.trySectionPass(car, speed, section)
	rs.snapFieldToSection(shotNum)
	return ot
}

// enforceMinGap keeps racing cars in single file: nobody may sit on top of
// another car. Trailing cars are pulled back to maintain gridGap behind the
// car immediately ahead (by progress).
func (rs *RaceState) enforceMinGap() {
	gap := gameutil.CfgFloat(rs.Config, "gridGap", 0.08)
	if gap < 0.06 {
		gap = 0.06
	}
	type pair struct {
		c *CarState
		p float64
	}
	var list []pair
	for _, c := range rs.Cars {
		if c == nil || c.Status == StatusCrashed {
			continue
		}
		list = append(list, pair{c, c.Progress})
	}
	if len(list) < 2 {
		return
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].p != list[j].p {
			return list[i].p > list[j].p
		}
		return list[i].c.RangeNum < list[j].c.RangeNum
	})
	for i := 1; i < len(list); i++ {
		maxAllowed := list[i-1].c.Progress - gap
		if list[i].c.Progress > maxAllowed {
			list[i].c.Progress = maxAllowed
		}
	}
}

// formStartingGrid parks every active car in a tight single-file pack just
// behind the start/finish, Bahn 1 at the front. Gaps match snapFieldToSection
// so the first scoring shot does not teleport the field backwards.
func (rs *RaceState) formStartingGrid() {
	order := make([]*CarState, 0, rs.NumRanges)
	for i := 1; i <= rs.NumRanges; i++ {
		c := rs.Cars[strconv.Itoa(i)]
		if c == nil || !c.Active || c.Status == StatusCrashed {
			continue
		}
		order = append(order, c)
	}
	n := len(order)
	if n == 0 {
		return
	}
	stint := rs.stintSize()
	sectionSpan := 1.0 / float64(stint)
	gap := (sectionSpan * 0.65) / float64(n)
	if gap < 0.006 {
		gap = 0.006
	}
	if gap > 0.02 {
		gap = 0.02
	}
	for i, car := range order {
		car.Progress = gap * float64(n-1-i)
		car.Position = i + 1
	}
	rs.recomputePositions()
}

func (rs *RaceState) applyPitShot(car *CarState, ctx logicapi.ShotContext, field bool) []logicapi.PluginEvent {
	var events []logicapi.PluginEvent
	// Both stint and field pits consume the upcoming budgeted shot index.
	shotNum := car.ShotsFired + 1
	section := rs.sectionOfShot(shotNum)

	// Pit zero: hard fail — lose one place, no reaction bonus. Still clears the pit.
	if isZeroShot(ctx.Shot) {
		car.LastSpeed = 0
		car.LastBoostKind = "miss"
		dropped := rs.dropOnePlace(car)
		note := "Pit-Null — einen Platz verloren"
		if !dropped {
			note = "Pit-Null — letzter Platz"
		}
		setCarNote(car, "pit_fail", note)
		events = append(events, logicapi.PluginEvent{Type: "pit_fail", Data: map[string]any{
			"rangeNum": car.RangeNum, "reason": "zero", "dropped": dropped, "field": field,
		}})
		storeShotCoords(car, ctx.Shot)
		car.PendingPit = false
		return events
	}

	cue := time.Time{}
	if field && rs.ActiveFieldEvent != nil {
		cue = rs.ActiveFieldEvent.CueAt
	} else if rs.PitCueAt != nil {
		cue = *rs.PitCueAt
	} else {
		cue = ctx.Now
	}
	reaction := ctx.Now.Sub(cue).Milliseconds()
	if reaction < 0 {
		reaction = 0
	}
	window := gameutil.CfgInt(rs.Config, "pitCueWindowMs", 5000)
	scoreW := gameutil.CfgFloat(rs.Config, "pitScoreWeight", 1.0)
	reactW := gameutil.CfgFloat(rs.Config, "pitReactionWeight", 0.0004)
	pace := rs.compressPace(effectiveScore(ctx.Shot, car.Handicap))
	// Keep pit bonus on the same scale as normal section pace so LastSpeed
	// comparisons stay meaningful for the next round.
	bonus := scoreW*pace + reactW*math.Max(0, float64(window)-float64(reaction))
	car.LastBoostKind = "pit"
	if reaction > int64(window) {
		bonus = pace * 0.5
		car.LastBoostKind = ""
		events = append(events, logicapi.PluginEvent{Type: "pit_slow", Data: map[string]any{"rangeNum": car.RangeNum, "reactionMs": reaction}})
		setCarNote(car, "pit_ok", fmt.Sprintf("Pit langsam (%dms)", reaction))
	} else {
		events = append(events, logicapi.PluginEvent{Type: "pit_ok", Data: map[string]any{"rangeNum": car.RangeNum, "reactionMs": reaction, "bonus": bonus}})
		setCarNote(car, "pit_ok", fmt.Sprintf("Pit OK — Bonus (%.0fms)", float64(reaction)))
	}
	car.LastSpeed = bonus
	ot := rs.trySectionPass(car, bonus, section)
	if ot.passed {
		events = append(events, logicapi.PluginEvent{Type: "overtake", Data: map[string]any{
			"rangeNum":   car.RangeNum,
			"section":    section,
			"viaDRS":     false,
			"pit":        true,
			"otherRange": ot.otherRange,
			"myPace":     bonus,
			"otherPace":  ot.otherPace,
		}})
	}
	storeShotCoords(car, ctx.Shot)
	car.PendingPit = false
	return events
}

func (rs *RaceState) maybeAdvanceRound(now time.Time) []logicapi.PluginEvent {
	// If all racing cars have shot this round, close early
	pending := false
	for _, car := range rs.Cars {
		if car == nil || !car.Active || car.Status != StatusRacing {
			continue
		}
		if !car.ShotThisRound {
			pending = true
			break
		}
	}
	if !pending && rs.GridSet {
		completed := rs.CurrentRound
		rs.snapFieldToSection(completed)
		rs.CurrentRound++
		rs.RoundOpenedAt = nil
		rs.PitCueAt = nil
		for _, car := range rs.Cars {
			car.ShotThisRound = false
		}
		return rs.armPitRoundIfNeeded(now)
	}
	return nil
}

// roundSkipDeadline is when the current round may close and mark non-shooters as skipped.
// Power rounds: clock starts on first shot (RoundOpenedAt).
// Stint pit rounds: clock starts on the shared pit cue, never before the reaction window
// ends, so lagging lanes are not skipped while the PIT NOW banner is still live.
func (rs *RaceState) roundSkipDeadline() (time.Time, bool) {
	dur := time.Duration(rs.RoundDurationSec) * time.Second
	if dur <= 0 {
		dur = 120 * time.Second
	}
	if rs.isPitRound(rs.CurrentRound) && rs.PitCueAt != nil {
		window := time.Duration(gameutil.CfgInt(rs.Config, "pitCueWindowMs", 5000)) * time.Millisecond
		// Full round length from cue, but never before the reaction window closes.
		end := rs.PitCueAt.Add(dur)
		earliest := rs.PitCueAt.Add(window)
		if end.Before(earliest) {
			end = earliest
		}
		return end, true
	}
	if rs.RoundOpenedAt != nil {
		return rs.RoundOpenedAt.Add(dur), true
	}
	return time.Time{}, false
}

// armPitRoundIfNeeded starts a shared pit countdown when the new round is a
// stint pit. All ranges see the same pitCueAt so countdowns stay in sync.
func (rs *RaceState) armPitRoundIfNeeded(now time.Time) []logicapi.PluginEvent {
	if rs.Phase != PhaseRacing || !rs.GridSet {
		return nil
	}
	if !rs.isPitRound(rs.CurrentRound) {
		return nil
	}
	if rs.PitCueAt != nil {
		return nil
	}
	return rs.armPitRound(now)
}

func (rs *RaceState) armPitRound(now time.Time) []logicapi.PluginEvent {
	rs.PitCueAt = &now
	rs.StintPitRound = rs.CurrentRound
	window := gameutil.CfgInt(rs.Config, "pitCueWindowMs", 5000)
	return []logicapi.PluginEvent{{Type: "pit_cue", Data: map[string]any{
		"kind":     "stint",
		"round":    rs.CurrentRound,
		"at":       now.UTC().Format(time.RFC3339Nano),
		"windowMs": window,
	}}}
}

func (rs *RaceState) maybeFinish() {
	allDone := true
	any := false
	for _, car := range rs.Cars {
		if car == nil || !car.Active {
			continue
		}
		if car.Status == StatusRacing {
			allDone = false
		}
		if car.Status == StatusFinished || car.Status == StatusCrashed || car.Status == StatusRacing {
			any = true
		}
	}
	if any && allDone {
		rs.Phase = PhaseFinished
	}
}

func (rs *RaceState) maybeRandomFieldEvent(now time.Time, events *[]logicapi.PluginEvent) {
	if !gameutil.CfgBool(rs.Config, "fieldEventsEnabled", true) {
		return
	}
	if rs.ActiveFieldEvent != nil {
		return
	}
	// Stint pit rounds already have a shared cue — don't stack a second pit demand.
	if rs.isPitRound(rs.CurrentRound) {
		return
	}
	minGap := gameutil.CfgInt(rs.Config, "fieldEventMinGapSec", 90)
	if rs.LastFieldEventAt != nil && now.Sub(*rs.LastFieldEventAt) < time.Duration(minGap)*time.Second {
		return
	}
	chance := gameutil.CfgFloat(rs.Config, "fieldEventChancePerRound", 0.08)
	// Mix wall-clock entropy so the same round numbers do not always trigger.
	seed := float64(now.UnixNano()%1000000)/1000000.0 + float64(rs.CurrentRound)*0.137
	if math.Mod(seed, 1.0) > chance {
		return
	}
	typ := "puncture"
	if (now.UnixNano() & 1) == 0 {
		typ = "oil_leak"
	}
	*events = append(*events, rs.openFieldEvent(typ, now, 0)...)
}

// openFieldEvent starts a field pit on the next budgeted shot.
// puncture → single car (forceRange if >0, else pick one racing car).
// oil_leak (and unknown types) → all racing cars.
func (rs *RaceState) openFieldEvent(typ string, now time.Time, forceRange int) []logicapi.PluginEvent {
	win := gameutil.CfgInt(rs.Config, "pitCueWindowMs", 5000)
	targets := rs.pickFieldTargets(typ, forceRange, now)
	rs.ActiveFieldEvent = &FieldEvent{
		Type:     typ,
		CueAt:    now,
		WindowMs: win,
		Targets:  targets,
		Cleared:  map[int]bool{},
	}
	rs.LastFieldEventAt = &now
	rs.PitCueAt = &now
	for rangeNum := range targets {
		car := rs.Cars[strconv.Itoa(rangeNum)]
		if car == nil || car.Status != StatusRacing {
			continue
		}
		car.PendingPit = true
		car.PitKind = "field"
		if typ == "puncture" {
			setCarNote(car, "pit_fail", "Reifenplatzer — PIT NOW")
		} else {
			setCarNote(car, "pit_fail", "Ölverlust — PIT NOW")
		}
	}
	targetList := make([]int, 0, len(targets))
	for rn := range targets {
		targetList = append(targetList, rn)
	}
	sort.Ints(targetList)
	return []logicapi.PluginEvent{{Type: "field_event", Data: map[string]any{
		"type": typ, "cueAt": now.UTC().Format(time.RFC3339Nano), "windowMs": win, "targets": targetList,
	}}}
}

func (rs *RaceState) pickFieldTargets(typ string, forceRange int, now time.Time) map[int]bool {
	targets := map[int]bool{}
	var racing []*CarState
	for i := 1; i <= rs.NumRanges; i++ {
		c := rs.Cars[strconv.Itoa(i)]
		if c != nil && c.Active && c.Status == StatusRacing {
			racing = append(racing, c)
		}
	}
	if len(racing) == 0 {
		return targets
	}
	if typ == "puncture" {
		if forceRange > 0 {
			for _, c := range racing {
				if c.RangeNum == forceRange {
					targets[forceRange] = true
					return targets
				}
			}
		}
		idx := int(now.UnixNano()) % len(racing)
		if idx < 0 {
			idx = -idx
		}
		targets[racing[idx].RangeNum] = true
		return targets
	}
	// oil_leak: everyone
	for _, c := range racing {
		targets[c.RangeNum] = true
	}
	return targets
}

func (rs *RaceState) allFieldCleared() bool {
	if rs.ActiveFieldEvent == nil {
		return true
	}
	for rangeNum := range rs.ActiveFieldEvent.Targets {
		car := rs.Cars[strconv.Itoa(rangeNum)]
		if car == nil || car.Status != StatusRacing {
			continue
		}
		if !rs.ActiveFieldEvent.Cleared[rangeNum] {
			return false
		}
	}
	return true
}

func (rs *RaceState) recomputePositions() {
	type pair struct {
		c *CarState
		p float64
	}
	var list []pair
	var crashed []*CarState
	for _, c := range rs.Cars {
		if c == nil || !c.Active {
			continue
		}
		if c.Status == StatusCrashed {
			crashed = append(crashed, c)
			continue
		}
		if c.Status != StatusRacing && c.Status != StatusFinished &&
			c.Status != StatusReady && c.Status != StatusActive {
			continue
		}
		list = append(list, pair{c, c.Progress})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].p != list[j].p {
			return list[i].p > list[j].p
		}
		return list[i].c.RangeNum < list[j].c.RangeNum
	})
	for i, p := range list {
		p.c.Position = i + 1
	}
	// Crashed cars keep trailing positions so carByPosition never lands on them mid-pack.
	base := len(list)
	sort.Slice(crashed, func(i, j int) bool { return crashed[i].RangeNum < crashed[j].RangeNum })
	for i, c := range crashed {
		c.Position = base + i + 1
	}
}

func isZeroShot(shot state.Shot) bool {
	return shot.FullValue == 0 && shot.DecValue <= 0
}

// dropOnePlace swaps the car with the one immediately behind. Returns false if already last.
func (rs *RaceState) dropOnePlace(car *CarState) bool {
	if car == nil {
		return false
	}
	behind := rs.carByPosition(car.Position + 1)
	if behind == nil {
		return false
	}
	car.Position, behind.Position = behind.Position, car.Position
	setCarNote(behind, "overtake", fmt.Sprintf("Bahn %d Pit-Null — Platz gewonnen", car.RangeNum))
	return true
}

func storeShotCoords(car *CarState, shot state.Shot) {
	car.LastShotX = shot.X
	car.LastShotY = shot.Y
	car.HasLastShot = true
	if shot.DecValue > 0 {
		car.LastShotValue = shot.DecValue
	} else {
		car.LastShotValue = float64(shot.FullValue)
	}
}
