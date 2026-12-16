package foxontherun

import (
	"srdashboard/host/games/gameutil"
	"srdashboard/host/logicapi"
)

func (l *Logic) ViewModel(sess logicapi.SessionState, rangeNum int) (map[string]any, error) {
	hs, err := unmarshalState(sess)
	if err != nil {
		return nil, err
	}
	hs.ensurePlayers()
	escape := gameutil.CfgFloat(hs.Config, "escapeTarget", 30)
	players := make([]map[string]any, 0, hs.NumRanges)
	for i := 1; i <= hs.NumRanges; i++ {
		p := hs.Players[gameutil.Itoa(i)]
		if p == nil {
			continue
		}
		players = append(players, playerVM(p))
	}
	me := hs.Players[gameutil.Itoa(rangeNum)]
	var meVM map[string]any
	if me != nil {
		meVM = playerVM(me)
	}

	recent := hs.recentShots(3)
	recentVM := make([]map[string]any, 0, len(recent))
	for _, s := range recent {
		recentVM = append(recentVM, shotVM(s, hs))
	}

	var lastOwn, lastForeign map[string]any
	for i := len(hs.HuntShots) - 1; i >= 0; i-- {
		s := hs.HuntShots[i]
		if lastOwn == nil && s.RangeNum == rangeNum {
			lastOwn = shotVM(s, hs)
		}
		if lastForeign == nil && s.RangeNum != rangeNum {
			lastForeign = shotVM(s, hs)
		}
		if lastOwn != nil && lastForeign != nil {
			break
		}
	}

	role := "jäger"
	if hs.CurrentFox == rangeNum && (hs.Phase == PhaseOpening || hs.Phase == PhaseChase || hs.Phase == PhaseRoundResult) {
		role = "fuchs"
	}
	myTurn := hs.TurnRange == rangeNum && (hs.Phase == PhaseOpening || hs.Phase == PhaseChase)

	foxProg := 0.0
	if escape > 0 {
		foxProg = gameutil.ClampFloat(hs.Lead/escape, 0, 1)
	}
	packProg := 1.0 - foxProg

	var terrain any
	if hs.LastTerrain != nil && hs.LastTerrain.Amount > 0 {
		terrain = map[string]any{
			"id":     hs.LastTerrain.FlavorID,
			"label":  hs.LastTerrain.FlavorLabel,
			"kind":   hs.LastTerrain.Kind,
			"side":   hs.LastTerrain.Side,
			"amount": hs.LastTerrain.Amount,
		}
	}

	results := make([]map[string]any, 0, len(hs.RoundResults))
	for _, r := range hs.RoundResults {
		results = append(results, map[string]any{
			"foxRange": r.FoxRange, "outcome": r.Outcome, "finalLead": r.FinalLead,
			"foxChaseShots": r.FoxChaseShots, "openingSum": r.OpeningSum, "startBonus": r.StartBonus,
		})
	}

	return map[string]any{
		"pluginId": l.ID(),
		"kind":     "game",
		"mode":     "shared",
		"label":    l.Label(),
		"rangeNum": rangeNum,
		"hunt": map[string]any{
			"phase":                hs.Phase,
			"statusLine":           hs.StatusLine,
			"startBlockedReason":   hs.StartBlockedReason,
			"currentFox":           hs.CurrentFox,
			"turnRange":            hs.TurnRange,
			"lead":                 hs.Lead,
			"escapeTarget":         escape,
			"foxProgress":          foxProg,
			"packProgress":         packProg,
			"openingCount":         hs.OpeningCount,
			"openingShots":         gameutil.CfgInt(hs.Config, "openingShots", 2),
			"openingSum":           hs.OpeningSum,
			"startBonus":           hs.StartBonus,
			"chaseShots":           hs.ChaseShots,
			"foxChaseShots":        hs.FoxChaseShots,
			"fieldAvg":             hs.FieldAvg,
			"foxOrder":             hs.FoxOrder,
			"foxIndex":             hs.FoxIndex,
			"players":              players,
			"recentShots":          recentVM,
			"terrain":              terrain,
			"roundResults":         results,
			"maxChaseShots":        gameutil.CfgInt(hs.Config, "maxChaseShots", 40),
			"defaultTargetProfile": gameutil.CfgString(hs.Config, "defaultTargetProfile", "air_rifle_10m"),
		},
		"me":          meVM,
		"myRole":      role,
		"myTurn":      myTurn,
		"lastOwn":     lastOwn,
		"lastForeign": lastForeign,
	}, nil
}

func playerVM(p *Player) map[string]any {
	return map[string]any{
		"rangeNum": p.RangeNum, "active": p.Active, "color": p.Color,
		"shooterName": p.ShooterName, "discipline": p.Discipline,
		"skill": p.Skill, "equalizer": p.Equalizer, "calibrated": p.Calibrated,
		"calCount": len(p.CalValues), "ready": p.Ready,
		"foxScore": p.FoxScore, "foxChaseShots": p.FoxChaseShots,
		"outcome": p.Outcome, "hadFoxTurn": p.HadFoxTurn,
	}
}

func shotVM(s ShotMark, hs *HuntState) map[string]any {
	color := ""
	if p := hs.Players[gameutil.Itoa(s.RangeNum)]; p != nil {
		color = p.Color
	}
	return map[string]any{
		"rangeNum": s.RangeNum, "role": s.Role, "raw": s.Raw, "delta": s.Delta,
		"leadAfter": s.LeadAfter, "x": s.X, "y": s.Y, "distance": s.Distance,
		"fullValue": s.FullValue, "color": color,
		"terrainId": s.TerrainID, "terrainLabel": s.TerrainLbl, "terrainAmount": s.TerrainAmt,
	}
}

func (hs *HuntState) recentShots(n int) []ShotMark {
	if n <= 0 || len(hs.HuntShots) == 0 {
		return nil
	}
	if len(hs.HuntShots) <= n {
		out := make([]ShotMark, len(hs.HuntShots))
		copy(out, hs.HuntShots)
		return out
	}
	out := make([]ShotMark, n)
	copy(out, hs.HuntShots[len(hs.HuntShots)-n:])
	return out
}
