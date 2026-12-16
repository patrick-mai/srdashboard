package foxontherun

import (
	"math"

	"srdashboard/host/games/gameutil"
)

// computeEqualizers sets skill + equalizer on each active player from calibration
// (or skill overrides). fieldAvg is the mean skill across players with a skill.
func computeEqualizers(players map[string]*Player, cfg map[string]any) float64 {
	eqOn := gameutil.CfgBool(cfg, "equalizerEnabled", true)
	eqMin := gameutil.CfgFloat(cfg, "equalizerMin", -2)
	eqMax := gameutil.CfgFloat(cfg, "equalizerMax", 2)

	overrides := map[string]any{}
	if o, ok := cfg["skillOverrides"].(map[string]any); ok {
		overrides = o
	}
	eqOverrides := map[string]any{}
	if o, ok := cfg["equalizerOverrides"].(map[string]any); ok {
		eqOverrides = o
	}

	skills := make([]float64, 0, len(players))
	for _, p := range players {
		if p == nil || !p.Active {
			continue
		}
		if v, ok := overrides[gameutil.Itoa(p.RangeNum)]; ok {
			p.Skill = gameutil.ToFloat(v, p.Skill)
			p.Calibrated = true
		} else if len(p.CalValues) > 0 {
			p.Skill = gameutil.MeanFloats(p.CalValues)
			p.Calibrated = true
		}
		if p.Calibrated && p.Skill > 0 {
			skills = append(skills, p.Skill)
		}
	}
	fieldAvg := gameutil.MeanFloats(skills)
	for _, p := range players {
		if p == nil || !p.Active {
			continue
		}
		if v, ok := eqOverrides[gameutil.Itoa(p.RangeNum)]; ok {
			p.Equalizer = gameutil.ToFloat(v, 0)
			continue
		}
		if !eqOn || !p.Calibrated || fieldAvg <= 0 {
			p.Equalizer = 0
			continue
		}
		p.Equalizer = gameutil.ClampFloat(fieldAvg-p.Skill, eqMin, eqMax)
	}
	return fieldAvg
}

func startBonusForFox(foxSkill, fieldAvg float64, cfg map[string]any) float64 {
	factor := gameutil.CfgFloat(cfg, "startBonusFactor", 1)
	lo := gameutil.CfgFloat(cfg, "startBonusMin", 0)
	hi := gameutil.CfgFloat(cfg, "startBonusMax", 8)
	gap := fieldAvg - foxSkill
	return gameutil.ClampFloat(gap*factor, lo, hi)
}

func effectiveDelta(raw, equalizer float64) float64 {
	return math.Max(0, raw+equalizer)
}
