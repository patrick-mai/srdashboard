package autorennen

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"srdashboard/host/games/gameutil"
	"srdashboard/host/logicapi"
)

func (l *Logic) ViewModel(sess logicapi.SessionState, rangeNum int) (map[string]any, error) {
	rs, err := unmarshalState(sess)
	if err != nil {
		return nil, err
	}
	rs.syncCarsToNumRanges()
	rs.refreshPlaceReasons()
	cars := make([]map[string]any, 0, rs.NumRanges)
	for i := 1; i <= rs.NumRanges; i++ {
		c := rs.Cars[strconv.Itoa(i)]
		if c == nil || !c.Active {
			continue
		}
		cars = append(cars, carVM(c))
	}
	me := rs.Cars[strconv.Itoa(rangeNum)]
	var meVM map[string]any
	if me != nil {
		meVM = carVM(me)
	}
	var roundEndsAt any
	var roundRemainingSec any
	if end, ok := rs.roundSkipDeadline(); ok {
		roundEndsAt = end.UTC().Format(time.RFC3339Nano)
		roundRemainingSec = math.Max(0, end.Sub(time.Now()).Seconds())
	}
	var field any
	if rs.ActiveFieldEvent != nil {
		targets := make([]int, 0, len(rs.ActiveFieldEvent.Targets))
		for rn := range rs.ActiveFieldEvent.Targets {
			targets = append(targets, rn)
		}
		sort.Ints(targets)
		affectsMe := rs.ActiveFieldEvent.Targets[rangeNum]
		field = map[string]any{
			"type":      rs.ActiveFieldEvent.Type,
			"cueAt":     rs.ActiveFieldEvent.CueAt.UTC().Format(time.RFC3339Nano),
			"windowMs":  rs.ActiveFieldEvent.WindowMs,
			"cleared":   rs.ActiveFieldEvent.Cleared[rangeNum],
			"affectsMe": affectsMe,
			"targets":   targets,
			"pending":   affectsMe && !rs.ActiveFieldEvent.Cleared[rangeNum],
		}
	}
	var pitCue any
	var pitRemainingSec any
	pitWindowMs := gameutil.CfgInt(rs.Config, "pitCueWindowMs", 5000)
	if rs.PitCueAt != nil {
		pitCue = rs.PitCueAt.UTC().Format(time.RFC3339Nano)
		end := rs.PitCueAt.Add(time.Duration(pitWindowMs) * time.Millisecond)
		pitRemainingSec = math.Max(0, end.Sub(time.Now()).Seconds())
	}
	return map[string]any{
		"pluginId": l.ID(),
		"kind":     "game",
		"mode":     "shared",
		"label":    l.Label(),
		"rangeNum": rangeNum,
		"race": map[string]any{
			"phase":              rs.Phase,
			"circuitId":          rs.CircuitID,
			"motionMode":         rs.MotionMode,
			"currentRound":       rs.CurrentRound,
			"shotTotal":          rs.ShotTotal,
			"startBlockedReason": rs.StartBlockedReason,
			"gridSet":            rs.GridSet,
			"cars":               cars,
			"drsZones":           rs.DRSZones,
			"roundEndsAt":        roundEndsAt,
			"roundRemainingSec":  roundRemainingSec,
			"fieldEvent":         field,
			"pitCueAt":           pitCue,
			"pitWindowMs":        pitWindowMs,
			"pitRemainingSec":    pitRemainingSec,
			"stintPitRound":      rs.StintPitRound,
			"isPitRound":         rs.isPitRound(rs.CurrentRound),
			"currentSection":     rs.sectionOfShot(rs.CurrentRound),
			"sectionsPerLap":     rs.stintSize(),
			"powerSections":      rs.stintSize() - 1,
		},
		"me": meVM,
	}, nil
}

func carVM(c *CarState) map[string]any {
	return map[string]any{
		"rangeNum":           c.RangeNum,
		"status":             c.Status,
		"ready":              c.Ready,
		"progress":           c.Progress,
		"lastSpeed":          c.LastSpeed,
		"lastShotValue":      c.LastShotValue,
		"shotsFired":         c.ShotsFired,
		"skippedConsecutive": c.SkippedConsecutive,
		"shotThisRound":      c.ShotThisRound,
		"highStreak":         c.HighStreak,
		"position":           c.Position,
		"shooterName":        c.ShooterName,
		"totalShots":         c.TotalShots,
		"discipline":         c.Discipline,
		"color":              c.Color,
		"handicap":           c.Handicap,
		"pendingPit":         c.PendingPit,
		"pitKind":            c.PitKind,
		"lastNote":           c.LastNote,
		"lastNoteKind":       c.LastNoteKind,
		"placeReason":        c.PlaceReason,
		"placeReasonKind":    c.PlaceReasonKind,
		"lastBoostKind":      c.LastBoostKind,
		"nextHint":           c.NextHint,
		"nextHintKind":       c.NextHintKind,
		"active":             c.Active,
	}
}

func setCarNote(car *CarState, kind, note string) {
	if car == nil {
		return
	}
	car.LastNoteKind = kind
	car.LastNote = note
}

func fieldTypeLabel(typ string) string {
	switch typ {
	case "puncture":
		return "Reifenplatzer"
	case "oil_leak":
		return "Ölverlust"
	default:
		return typ
	}
}

func boostLabelDE(kind string) string {
	switch kind {
	case "streak":
		return "Streak-Bonus"
	case "hole_in_hole":
		return "Hole-in-Hole"
	case "pit":
		return "Pit-Bonus"
	case "drs":
		return "DRS"
	case "miss":
		return "Nullschuss"
	default:
		return ""
	}
}

func (rs *RaceState) refreshPlaceReasons() {
	for _, car := range rs.Cars {
		if car == nil {
			continue
		}
		if car.Status != StatusRacing && car.Status != StatusFinished {
			if car.Status == StatusCrashed {
				car.PlaceReason = "DNF — ausgefallen"
				car.PlaceReasonKind = "crash"
				car.NextHint = ""
				car.NextHintKind = ""
			}
			continue
		}
		if car.Position <= 1 {
			car.PlaceReason = fmt.Sprintf("P1 — führend (Tempo %.1f)", car.LastSpeed)
			car.PlaceReasonKind = "lead"
		} else {
			ahead := rs.carByPosition(car.Position - 1)
			if ahead == nil {
				car.PlaceReason = fmt.Sprintf("P%d", car.Position)
				car.PlaceReasonKind = "place"
			} else if car.LastBoostKind == "miss" {
				car.PlaceReason = fmt.Sprintf("P%d — Nullschuss; Feld zieht vorbei", car.Position)
				car.PlaceReasonKind = "miss"
			} else if label := boostLabelDE(ahead.LastBoostKind); label != "" && ahead.LastBoostKind != "miss" {
				car.PlaceReason = fmt.Sprintf("P%d — Bahn %d hat %s", car.Position, ahead.RangeNum, label)
				car.PlaceReasonKind = "bonus"
			} else {
				car.PlaceReason = fmt.Sprintf("P%d — Bahn %d war besser (%.1f vs %.1f)",
					car.Position, ahead.RangeNum, ahead.LastSpeed, car.LastSpeed)
				car.PlaceReasonKind = "pace"
			}
		}
		rs.refreshNextHint(car)
	}
}

// refreshNextHint writes a concrete prep line for the shooter's next action
// (overtake target, DRS, pit cue, defend lead).
func (rs *RaceState) refreshNextHint(car *CarState) {
	if car == nil || car.Status != StatusRacing {
		if car != nil && car.Status == StatusFinished {
			car.NextHint = "Im Ziel"
			car.NextHintKind = "done"
		}
		return
	}

	// Field event: next budgeted shot is a pit for targeted cars only.
	// Others keep racing — field pits are not extra shots.
	if rs.ActiveFieldEvent != nil && rs.ActiveFieldEvent.Targets[car.RangeNum] && !rs.ActiveFieldEvent.Cleared[car.RangeNum] {
		if rs.ActiveFieldEvent.Type == "puncture" {
			car.NextHint = "Reifenplatzer — nächster Schuss ist PIT, schnell und treffsicher"
		} else {
			car.NextHint = "Ölverlust — nächster Schuss ist PIT, schnell und treffsicher"
		}
		car.NextHintKind = "pit_now"
		return
	}

	if !rs.GridSet {
		car.NextHint = "Startschuss — bester Schuss sichert die Pole"
		car.NextHintKind = "grid"
		return
	}

	nextRound := rs.CurrentRound
	if car.ShotThisRound {
		nextRound = rs.CurrentRound + 1
	}
	if nextRound < 1 {
		nextRound = 1
	}

	if rs.isPitRound(nextRound) {
		if car.ShotThisRound {
			car.NextHint = "Nächste Runde ist PIT — auf Signal reagieren"
		} else {
			car.NextHint = "PIT-Runde — auf Signal reagieren, Treffer + Tempo"
		}
		car.NextHintKind = "pit_prep"
		return
	}

	section := rs.sectionOfShot(nextRound)
	inDRS := rs.sectionInDRS(section)
	stint := rs.stintSize()
	shotsToPit := stint - ((nextRound - 1) % stint) - 1
	if shotsToPit < 0 {
		shotsToPit = 0
	}

	if car.ShotThisRound {
		if shotsToPit == 0 {
			car.NextHint = "Warten — nächste Runde PIT"
		} else if inDRS {
			car.NextHint = fmt.Sprintf("Warten — nächste Sektion %d mit DRS", section)
		} else {
			car.NextHint = fmt.Sprintf("Warten auf Feld — noch %d bis PIT", shotsToPit)
		}
		car.NextHintKind = "wait"
		return
	}

	ahead := rs.carByPosition(car.Position - 1)
	behind := rs.carByPosition(car.Position + 1)

	if car.Position <= 1 {
		if behind != nil {
			need := rs.defendPace(car, behind, inDRS)
			car.NextHint = fmt.Sprintf("Führung halten — stärker als Bahn %d (Ziel Tempo ≥ %.1f)", behind.RangeNum, need)
			if inDRS {
				car.NextHint = fmt.Sprintf("P1 · DRS — Bahn %d lauert, Tempo ≥ %.1f halten", behind.RangeNum, behind.LastSpeed)
			}
			car.NextHintKind = "defend"
			return
		}
		car.NextHint = "Führung halten — stark und sicher schießen"
		car.NextHintKind = "defend"
		return
	}

	if ahead == nil {
		car.NextHint = "Bereit — nächster Schuss"
		car.NextHintKind = "ready"
		return
	}

	need := rs.overtakeTargetPace(ahead, car.Position, inDRS)
	if inDRS {
		car.NextHint = fmt.Sprintf("DRS aktiv — schieß mind. Tempo %.1f (Bahn %d hat %.1f) zum Überholen",
			need, ahead.RangeNum, ahead.LastSpeed)
		car.NextHintKind = "overtake_drs"
		return
	}
	car.NextHint = fmt.Sprintf("Schieß besser als Bahn %d — Ziel Tempo ≥ %.1f (aktuell %.1f) zum Überholen",
		ahead.RangeNum, need, ahead.LastSpeed)
	car.NextHintKind = "overtake"
}

func (rs *RaceState) overtakeTargetPace(ahead *CarState, chasePos int, inDRS bool) float64 {
	if ahead == nil {
		return 0
	}
	if inDRS {
		placesBehind := chasePos - 1
		if placesBehind > 3 {
			placesBehind = 3
		}
		boost := 1.0 + float64(placesBehind)*gameutil.CfgFloat(rs.Config, "drsStackPerPlace", 0.12)
		if boost < 0.01 {
			boost = 1
		}
		return ahead.LastSpeed / boost
	}
	return ahead.LastSpeed * gameutil.CfgFloat(rs.Config, "overtakeRatio", 1.12)
}

// defendPace: pace the leader needs so the car behind cannot pass this section.
func (rs *RaceState) defendPace(leader, behind *CarState, inDRS bool) float64 {
	if behind == nil {
		return leader.LastSpeed
	}
	if inDRS {
		placesBehind := behind.Position - 1
		if placesBehind > 3 {
			placesBehind = 3
		}
		boost := 1.0 + float64(placesBehind)*gameutil.CfgFloat(rs.Config, "drsStackPerPlace", 0.12)
		return behind.LastSpeed*boost + 0.05
	}
	ratio := gameutil.CfgFloat(rs.Config, "overtakeRatio", 1.12)
	if ratio < 0.01 {
		ratio = 1.12
	}
	return behind.LastSpeed/ratio + 0.05
}
