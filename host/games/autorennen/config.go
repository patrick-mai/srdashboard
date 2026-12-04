package autorennen

import (
	"math"
	"sort"

	"srdashboard/host/games/gameutil"
	"srdashboard/state"
)

func (l *Logic) DefaultConfig() map[string]any {
	return defaultConfig()
}

func (l *Logic) ConfigSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"circuitId":                map[string]any{"type": "string", "enum": []string{"bergsee", "steinring", "hafenpark", "langring"}},
			"motionMode":               map[string]any{"type": "string", "enum": []string{"push", "cruise"}},
			"stintSize":                map[string]any{"type": "integer"},
			"roundDurationSec":         map[string]any{"type": "integer"},
			"skippedRoundsToCrash":     map[string]any{"type": "integer"},
			"overtakeRatio":            map[string]any{"type": "number"},
			"paceCompress":             map[string]any{"type": "number"},
			"pacePivot":                map[string]any{"type": "number"},
			"drsStackPerPlace":         map[string]any{"type": "number"},
			"drsSections":              map[string]any{"type": "string"},
			"gridGap":                  map[string]any{"type": "number"},
			"trackLength":              map[string]any{"type": "number"},
			"highShotThreshold":        map[string]any{"type": "number"},
			"streakBonus":              map[string]any{"type": "number"},
			"pitCueWindowMs":           map[string]any{"type": "integer"},
			"pitScoreWeight":           map[string]any{"type": "number"},
			"pitReactionWeight":        map[string]any{"type": "number"},
			"autoStartWhenAllReady":    map[string]any{"type": "boolean"},
			"requireEqualShotTotals":   map[string]any{"type": "boolean"},
			"fieldEventsEnabled":       map[string]any{"type": "boolean"},
			"fieldEventMinGapSec":      map[string]any{"type": "integer"},
			"fieldEventChancePerRound": map[string]any{"type": "number"},
			"holeInHoleMinOverlap":     map[string]any{"type": "number"},
			"holeInHoleBonus":          map[string]any{"type": "number"},
			"shotDiameterMm":           map[string]any{"type": "number"},
			"dsgPerMm":                 map[string]any{"type": "number"},
			"handicaps":                map[string]any{"type": "object"},
		},
	}
}

// Sweet spot A defaults: softer non-DRS overtake, compressed pace toward 8.0,
// wide DRS sections, and position-scaled DRS chase aid.
func defaultConfig() map[string]any {
	return map[string]any{
		"circuitId":                "bergsee",
		"motionMode":               MotionPush,
		"stintSize":                10,
		"roundDurationSec":         120,
		"skippedRoundsToCrash":     2,
		"overtakeRatio":            1.12,
		"paceCompress":             0.50,
		"pacePivot":                8.0,
		"drsStackPerPlace":         0.12,
		"drsSections":              "2,3,4,7,8",
		"gridGap":                  0.08,
		"trackLength":              1.0,
		"highShotThreshold":        9.0,
		"streakBonus":              1.15,
		"pitCueWindowMs":           5000,
		"pitScoreWeight":           1.0,
		"pitReactionWeight":        0.0004,
		"autoStartWhenAllReady":    true,
		"requireEqualShotTotals":   true,
		"fieldEventsEnabled":       true,
		"fieldEventMinGapSec":      90,
		"fieldEventChancePerRound": 0.08,
		"holeInHoleMinOverlap":     0.5,
		"holeInHoleBonus":          0.05,
		"shotDiameterMm":           4.5,
		"dsgPerMm":                 100.0,
		"handicaps":                map[string]any{},
	}
}

var defaultColors = []string{
	"#e10600", "#1e5bc6", "#00d2be", "#ff8700",
	"#f596c8", "#239971", "#ffffff", "#5e8faa",
	"#b6babd", "#52e252",
}

var circuitDRS = map[string][]DRSZone{
	"bergsee":   {{Start: 0.72, End: 0.88}, {Start: 0.18, End: 0.28}},
	"steinring": {{Start: 0.65, End: 0.82}, {Start: 0.30, End: 0.40}},
	"hafenpark": {{Start: 0.70, End: 0.85}, {Start: 0.10, End: 0.22}},
	"langring":  {{Start: 0.82, End: 0.96}, {Start: 0.08, End: 0.18}},
}

func (rs *RaceState) stintSize() int {
	n := gameutil.CfgInt(rs.Config, "stintSize", 10)
	if n < 2 {
		return 10
	}
	return n
}

// sectionOfShot maps shot number → 1..stintSize (last section is the pit).
func (rs *RaceState) sectionOfShot(shotNum int) int {
	if shotNum < 1 {
		shotNum = 1
	}
	stint := rs.stintSize()
	return ((shotNum - 1) % stint) + 1
}

func (rs *RaceState) sectionInDRS(section int) bool {
	if sections := gameutil.CfgIntList(rs.Config, "drsSections", nil); len(sections) > 0 {
		for _, s := range sections {
			if s == section {
				return true
			}
		}
		return false
	}
	stint := rs.stintSize()
	mid := (float64(section) - 0.5) / float64(stint)
	return inDRSZone(rs.DRSZones, mid)
}

func (rs *RaceState) isPitRound(round int) bool {
	stintSize := gameutil.CfgInt(rs.Config, "stintSize", 10)
	return stintSize > 0 && round > 0 && round%stintSize == 0
}

func effectiveScore(shot state.Shot, handicap float64) float64 {
	s := shot.DecValue
	if s <= 0 {
		s = float64(shot.FullValue)
	}
	if handicap <= 0 {
		handicap = 1
	}
	return s * handicap
}

// compressPace remaps Dec-based score toward pacePivot:
//
//	pace = pivot + (score - pivot) * paceCompress
//
// compress=1 keeps live Dec pace; 0.5 is Sweet spot A.
func (rs *RaceState) compressPace(score float64) float64 {
	compress := gameutil.CfgFloat(rs.Config, "paceCompress", 0.50)
	if compress >= 0.999 {
		return score
	}
	if compress < 0 {
		compress = 0
	}
	pivot := gameutil.CfgFloat(rs.Config, "pacePivot", 8.0)
	return pivot + (score-pivot)*compress
}

func inDRSZone(zones []DRSZone, progress float64) bool {
	lap := progress - math.Floor(progress)
	for _, z := range zones {
		if lap >= z.Start && lap <= z.End {
			return true
		}
	}
	return false
}

func resolveDRSZones(cfg map[string]any, circuit string, stint int) []DRSZone {
	if sections := gameutil.CfgIntList(cfg, "drsSections", nil); len(sections) > 0 {
		return zonesFromSections(sections, stint)
	}
	if z := circuitDRS[circuit]; z != nil {
		return z
	}
	return circuitDRS["bergsee"]
}

func zonesFromSections(sections []int, stint int) []DRSZone {
	if stint < 2 {
		stint = 10
	}
	set := map[int]bool{}
	for _, s := range sections {
		if s >= 1 && s < stint {
			set[s] = true
		}
	}
	list := make([]int, 0, len(set))
	for s := range set {
		list = append(list, s)
	}
	sort.Ints(list)
	var zones []DRSZone
	for i := 0; i < len(list); {
		start := list[i]
		end := start
		for i+1 < len(list) && list[i+1] == end+1 {
			i++
			end = list[i]
		}
		zStart := (float64(start) - 0.5) / float64(stint)
		zEnd := (float64(end) - 0.5) / float64(stint)
		pad := 0.04
		zones = append(zones, DRSZone{
			Start: math.Max(0, zStart-pad),
			End:   math.Min(0.999, zEnd+pad),
		})
		i++
	}
	return zones
}
