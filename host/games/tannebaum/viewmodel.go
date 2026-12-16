package tannebaum

import (
	"sort"

	"srdashboard/host/games/gameutil"
	"srdashboard/host/logicapi"
)

func (l *Logic) ViewModel(sess logicapi.SessionState, rangeNum int) (map[string]any, error) {
	gs, err := unmarshalState(sess)
	if err != nil {
		return nil, err
	}
	if gs.Mode == "" {
		gs.Mode = l.mode
	}
	gs.ensure()

	contenders := make([]map[string]any, 0, len(gs.Contenders))
	ids := make([]string, 0, len(gs.Contenders))
	for id := range gs.Contenders {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		contenders = append(contenders, contenderVM(gs.Contenders[id]))
	}

	shooters := make([]map[string]any, 0, gs.NumRanges)
	for i := 1; i <= gs.NumRanges; i++ {
		sh := gs.Shooters[gameutil.Itoa(i)]
		if sh == nil {
			continue
		}
		shooters = append(shooters, shooterVM(sh))
	}

	recent := gs.recentShots(5)
	recentVM := make([]map[string]any, 0, len(recent))
	for _, s := range recent {
		recentVM = append(recentVM, shotVM(s, gs))
	}

	me := gs.Shooters[gameutil.Itoa(rangeNum)]
	var meVM map[string]any
	if me != nil {
		meVM = shooterVM(me)
	}
	myTree := gs.contenderForRange(rangeNum)
	var myTreeVM map[string]any
	if myTree != nil {
		myTreeVM = contenderVM(myTree)
	}

	var lastOwn, lastForeign map[string]any
	for i := len(gs.Shots) - 1; i >= 0; i-- {
		s := gs.Shots[i]
		if lastOwn == nil && s.RangeNum == rangeNum {
			lastOwn = shotVM(s, gs)
		}
		if lastForeign == nil && s.RangeNum != rangeNum {
			lastForeign = shotVM(s, gs)
		}
		if lastOwn != nil && lastForeign != nil {
			break
		}
	}

	stageMeta := make([]map[string]any, 0, len(stageSpecs()))
	for _, sp := range stageSpecs() {
		stageMeta = append(stageMeta, map[string]any{
			"id": sp.ID, "label": sp.Label, "min": sp.Min, "max": sp.Max, "step": sp.Step,
		})
	}

	return map[string]any{
		"pluginId": l.ID(),
		"kind":     "game",
		"mode":     "shared",
		"label":    l.Label(),
		"rangeNum": rangeNum,
		"tree": map[string]any{
			"gameMode":             gs.Mode,
			"phase":                gs.Phase,
			"statusLine":           gs.StatusLine,
			"startBlockedReason":   gs.StartBlockedReason,
			"winnerId":             gs.WinnerID,
			"contenders":           contenders,
			"shooters":             shooters,
			"recentShots":          recentVM,
			"stageMeta":            stageMeta,
			"teamPicks":            gs.TeamPicks,
			"canPickTeam":          gs.Mode == ModeTeam && gs.Phase != gameutil.PhaseFinished,
			"defaultTargetProfile": gameutil.CfgString(gs.Config, "defaultTargetProfile", "air_rifle_10m"),
		},
		"me":          meVM,
		"myTree":      myTreeVM,
		"lastOwn":     lastOwn,
		"lastForeign": lastForeign,
	}, nil
}

func (gs *GameState) recentShots(n int) []ShotMark {
	if n <= 0 || len(gs.Shots) == 0 {
		return nil
	}
	if len(gs.Shots) <= n {
		out := make([]ShotMark, len(gs.Shots))
		copy(out, gs.Shots)
		return out
	}
	out := make([]ShotMark, n)
	copy(out, gs.Shots[len(gs.Shots)-n:])
	return out
}

func contenderVM(c *Contender) map[string]any {
	if c == nil {
		return nil
	}
	stages := map[string]any{}
	for _, sp := range stageSpecs() {
		leaves := c.Stages[sp.ID]
		items := make([]map[string]any, 0)
		vals := make([]float64, 0, len(sp.Leaves))
		for k := range sp.Leaves {
			vals = append(vals, parseLeafKey(k))
		}
		sort.Float64s(vals)
		for _, v := range vals {
			k := leafKey(v)
			rem := 0
			if leaves != nil {
				rem = leaves[k]
			}
			max := sp.Leaves[k]
			items = append(items, map[string]any{
				"value": v, "label": fmtLeaf(v), "remaining": rem, "max": max,
				"cleared": rem <= 0,
			})
		}
		stages[sp.ID] = map[string]any{
			"id": sp.ID, "label": sp.Label,
			"remaining": stageRemaining(leaves),
			"cleared":   stageCleared(leaves),
			"leaves":    items,
			"active":    c.CurrentStage == sp.ID,
		}
	}
	return map[string]any{
		"id": c.ID, "label": c.Label, "color": c.Color,
		"rangeNums": c.RangeNums, "currentStage": c.CurrentStage,
		"finished": c.Finished, "finishOrder": c.FinishOrder,
		"remaining": totalRemaining(c), "stages": stages,
	}
}

func shooterVM(sh *Shooter) map[string]any {
	if sh == nil {
		return nil
	}
	team := ""
	if sh.ContenderID == "team-a" {
		team = "a"
	} else if sh.ContenderID == "team-b" {
		team = "b"
	}
	return map[string]any{
		"rangeNum": sh.RangeNum, "active": sh.Active, "ready": sh.Ready,
		"shooterName": sh.ShooterName, "discipline": sh.Discipline,
		"color": sh.Color, "contenderId": sh.ContenderID, "team": team,
	}
}

func shotVM(s ShotMark, gs *GameState) map[string]any {
	color := ""
	if sh := gs.Shooters[gameutil.Itoa(s.RangeNum)]; sh != nil {
		color = sh.Color
	}
	return map[string]any{
		"rangeNum": s.RangeNum, "contenderId": s.ContenderID, "targetId": s.TargetID,
		"raw": s.Raw, "mapped": s.Mapped, "stageId": s.StageID, "result": s.Result,
		"x": s.X, "y": s.Y, "distance": s.Distance, "fullValue": s.FullValue,
		"color": color,
	}
}

func fmtLeaf(v float64) string {
	return fmtFloat1(v)
}
