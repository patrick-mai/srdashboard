package state

import "strings"

// LaneUpdate is shooter, program and probe state from a UDP Event/Lane datagram.
// Empty strings leave the current value. Warmup applies only while the lane has
// no shots; nil leaves the flag. RequireName, when set, skips the update unless
// this lane is already that shooter.
type LaneUpdate struct {
	Range       int
	ShooterName string
	RequireName string
	ClubName    string
	DiscType    string
	Discipline  string
	TotalShots  int
	Warmup      *bool
}

// ApplyLaneUpdate applies a lane datagram. A different shooter archives a finished
// start and clears the lane, the same way a shooter change on the next shot would.
// Program and probe/match are filled only while the lane still has no shots.
// Reports whether anything visible changed.
func (ls *LiveState) ApplyLaneUpdate(a LaneUpdate) bool {
	if ls == nil || a.Range <= 0 {
		return false
	}
	ls.mu.Lock()
	defer ls.mu.Unlock()
	rs, ok := ls.Ranges[a.Range]
	if !ok || rs == nil {
		return false
	}
	require := cleanName(a.RequireName)
	if require != "" && !strings.EqualFold(cleanName(rs.ShooterName), require) {
		return false
	}

	changed := false
	name := cleanName(a.ShooterName)
	if name != "" && name != rs.ShooterName {
		if rangeHasResult(rs) {
			archiveRangeLocked(ls, rs)
		}
		fresh := emptyRangeState(a.Range)
		*rs = *fresh
		rs.ShooterName = name
		changed = true
	}

	if club := strings.TrimSpace(a.ClubName); club != "" && club != rs.ClubName {
		rs.ClubName = club
		changed = true
	}

	// Shots already on the lane came from a shot datagram. Pre-shot fields only
	// fill an empty target, or the lane just cleared for a new shooter.
	if rangeHasResult(rs) {
		return changed
	}
	if disc := strings.ToUpper(strings.TrimSpace(a.DiscType)); disc != "" && disc != rs.DiscType {
		rs.DiscType = disc
		changed = true
	}
	if label := strings.TrimSpace(a.Discipline); label != "" && label != rs.Discipline {
		rs.Discipline = label
		changed = true
	}
	if a.TotalShots > 0 && a.TotalShots != rs.TotalShotsToFire {
		rs.TotalShotsToFire = a.TotalShots
		changed = true
	}
	if a.Warmup != nil && rs.IsWarmup != *a.Warmup {
		rs.IsWarmup = *a.Warmup
		changed = true
	}
	return changed
}

func cleanName(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
