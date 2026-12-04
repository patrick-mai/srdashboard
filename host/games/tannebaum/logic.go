package tannebaum

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"srdashboard/host/games/gameutil"
	"srdashboard/host/loader"
	"srdashboard/host/logicapi"
	"srdashboard/state"
)

func init() {
	loader.RegisterBuiltin("tannebaum-einzel", func(m *loader.Manifest) logicapi.Logic {
		return New(m, ModeEinzel)
	})
	loader.RegisterBuiltin("tannebaum-team", func(m *loader.Manifest) logicapi.Logic {
		return New(m, ModeTeam)
	})
}

const (
	ModeEinzel = "einzel"
	ModeTeam   = "team"

	ResultOwn  = "own"
	ResultGift = "gift"
	ResultMiss = "miss"
)

type Logic struct {
	manifest *loader.Manifest
	mode     string
}

func New(m *loader.Manifest, mode string) *Logic {
	return &Logic{manifest: m, mode: mode}
}

func (l *Logic) ID() string {
	if l.manifest != nil && l.manifest.ID != "" {
		return l.manifest.ID
	}
	if l.mode == ModeTeam {
		return "tannebaum-team"
	}
	return "tannebaum-einzel"
}

func (l *Logic) Label() string {
	if l.manifest != nil && l.manifest.Label != "" {
		return l.manifest.Label
	}
	if l.mode == ModeTeam {
		return "Tannebaum Team"
	}
	return "Tannebaum Einzel"
}

func (l *Logic) Version() string {
	if l.manifest != nil && l.manifest.Version != "" {
		return l.manifest.Version
	}
	return "1.0.0"
}

// Shooter is a physical range / lane.
type Shooter struct {
	RangeNum    int    `json:"rangeNum"`
	Active      bool   `json:"active"`
	Ready       bool   `json:"ready"`
	WasWarmup   bool   `json:"wasWarmup"`
	ShooterName string `json:"shooterName"`
	Discipline  string `json:"discipline"`
	Color       string `json:"color"`
	ContenderID string `json:"contenderId"`
}

// Contender owns one tree (Einzel: one range; Team: one side).
type Contender struct {
	ID           string                    `json:"id"`
	Label        string                    `json:"label"`
	Color        string                    `json:"color"`
	RangeNums    []int                     `json:"rangeNums"`
	Stages       map[string]map[string]int `json:"stages"` // stageID → leafKey → remaining
	CurrentStage string                    `json:"currentStage"`
	Finished     bool                      `json:"finished"`
	FinishOrder  int                       `json:"finishOrder"`
}

type ShotMark struct {
	RangeNum    int     `json:"rangeNum"`
	ContenderID string  `json:"contenderId"`
	TargetID    string  `json:"targetId"`
	Raw         float64 `json:"raw"`
	Mapped      float64 `json:"mapped"`
	StageID     string  `json:"stageId"`
	Result      string  `json:"result"` // own | gift | miss
	X           int     `json:"x"`
	Y           int     `json:"y"`
	Distance    float64 `json:"distance"`
	FullValue   int     `json:"fullValue"`
}

type GameState struct {
	Phase              string                `json:"phase"`
	Mode               string                `json:"mode"`
	NumRanges          int                   `json:"numRanges"`
	Config             map[string]any        `json:"config"`
	Shooters           map[string]*Shooter   `json:"shooters"`
	Contenders         map[string]*Contender `json:"contenders"`
	TeamPicks          map[string]string     `json:"teamPicks"` // rangeNum → "a"|"b" (runtime picks)
	Shots              []ShotMark            `json:"shots"`
	WinnerID           string                `json:"winnerId"`
	FinishCount        int                   `json:"finishCount"`
	StartBlockedReason string                `json:"startBlockedReason"`
	StatusLine         string                `json:"statusLine"`
	FieldOpen          bool                  `json:"fieldOpen"`
}

func (l *Logic) Init(cfg map[string]any) (logicapi.SessionState, error) {
	merged := defaultConfig(l.mode)
	for k, v := range cfg {
		merged[k] = v
	}
	merged["mode"] = l.mode
	n := gameutil.CfgInt(merged, "numRanges", 6)
	gs := &GameState{
		Phase:      gameutil.PhaseWarmup,
		Mode:       l.mode,
		NumRanges:  n,
		Config:     merged,
		Shooters:   map[string]*Shooter{},
		Contenders: map[string]*Contender{},
		TeamPicks:  map[string]string{},
		Shots:      []ShotMark{},
		StatusLine: "Einschießen — danach Tannebaum",
	}
	for i := 1; i <= n; i++ {
		gs.Shooters[gameutil.Itoa(i)] = &Shooter{
			RangeNum:  i,
			Active:    true,
			WasWarmup: true,
			Color:     gameutil.LaneColor(i),
		}
	}
	gs.applyMembership(merged)
	gs.rebuildContenders()
	return marshalState(gs)
}

func (l *Logic) OnShot(sess logicapi.SessionState, rangeNum int, shot state.Shot, shotIndex int) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	return l.OnShotCtx(sess, logicapi.ShotContext{
		RangeNum:  rangeNum,
		Shot:      shot,
		ShotIndex: shotIndex,
		Live:      logicapi.LiveRangeInfo{IsWarmup: shot.IsWarmup},
		Now:       time.Now(),
	})
}

func (l *Logic) OnShotCtx(sess logicapi.SessionState, ctx logicapi.ShotContext) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	gs, err := unmarshalState(sess)
	if err != nil {
		return sess, nil, err
	}
	if gs.Mode == "" {
		gs.Mode = l.mode
	}
	gs.ensure()
	var events []logicapi.PluginEvent
	if ctx.InactiveRanges != nil {
		gs.applyInactiveList(ctx.InactiveRanges)
	}

	sh := gs.Shooters[gameutil.Itoa(ctx.RangeNum)]
	if sh == nil || !sh.Active {
		return marshalWithEvents(gs, nil)
	}
	if ctx.Live.ShooterName != "" {
		sh.ShooterName = ctx.Live.ShooterName
	}
	if ctx.Live.Discipline != "" {
		sh.Discipline = ctx.Live.Discipline
	}

	discard, openNow := gameutil.WarmupDiscard(gs.FieldOpen, gameutil.IsWarmupShot(ctx.Live.IsWarmup, ctx.Shot.IsWarmup))
	if discard {
		sh.WasWarmup = true
		return marshalWithEvents(gs, nil)
	}
	if openNow {
		gs.openCompetitionField()
		events = append(events, logicapi.PluginEvent{Type: "ready", Data: map[string]any{"rangeNum": ctx.RangeNum}})
		if gs.Phase == gameutil.PhaseArming && gameutil.CfgBool(gs.Config, "autoStartWhenAllReady", true) && gs.allReady() {
			events = append(events, gs.beginPlay()...)
		} else if gs.Phase == gameutil.PhaseArming {
			gs.StartBlockedReason = gs.blockReason()
		}
	}

	raw := gameutil.RawShotValue(ctx.Shot.DecValue, ctx.Shot.FullValue)

	if gs.Phase != gameutil.PhasePlaying {
		return marshalWithEvents(gs, events)
	}

	own := gs.contenderForRange(ctx.RangeNum)
	if own == nil || own.Finished {
		events = append(events, logicapi.PluginEvent{Type: "miss", Data: map[string]any{
			"rangeNum": ctx.RangeNum, "raw": raw, "reason": "finished",
		}})
		return marshalWithEvents(gs, events)
	}

	candidates := mapShotCandidates(raw)
	mark := ShotMark{
		RangeNum: ctx.RangeNum, ContenderID: own.ID,
		Raw: raw, Result: ResultMiss,
		X: ctx.Shot.X, Y: ctx.Shot.Y, Distance: ctx.Shot.Distance, FullValue: ctx.Shot.FullValue,
	}
	if len(candidates) == 0 {
		gs.pushShot(mark)
		gs.StatusLine = "Fehl — Wert außerhalb A/B/C"
		events = append(events, logicapi.PluginEvent{Type: "miss", Data: map[string]any{
			"rangeNum": ctx.RangeNum, "raw": raw,
		}})
		return marshalWithEvents(gs, events)
	}

	// 1) Strike own tree first: most precise stage (C → B → A), exact needle
	// then any remaining own needle this shot can still reach (value ≤ mapped).
	for _, cand := range candidates {
		hitVal, ok := ownStrikeValue(own.Stages[cand.StageID], cand.Value)
		if !ok {
			continue
		}
		strikeLeaf(own.Stages[cand.StageID], hitVal)
		mark.Mapped = hitVal
		mark.StageID = cand.StageID
		mark.Result = ResultOwn
		mark.TargetID = own.ID
		gs.pushShot(mark)
		events = append(events, logicapi.PluginEvent{Type: "strike", Data: map[string]any{
			"rangeNum": ctx.RangeNum, "raw": raw, "mapped": hitVal, "stageId": cand.StageID,
			"contenderId": own.ID, "gift": false,
		}})
		gs.afterStrike(own)
		events = append(events, gs.finishEvents(own)...)
		gs.refreshStatus()
		return marshalWithEvents(gs, events)
	}

	// 2) Nothing left on own tree at or below this hit → gift the mapped needle.
	for _, cand := range candidates {
		target := gs.findGiftTarget(own.ID, cand.StageID, cand.Value)
		if target == nil {
			continue
		}
		strikeLeaf(target.Stages[cand.StageID], cand.Value)
		mark.Mapped = cand.Value
		mark.StageID = cand.StageID
		mark.Result = ResultGift
		mark.TargetID = target.ID
		gs.pushShot(mark)
		events = append(events, logicapi.PluginEvent{Type: "strike", Data: map[string]any{
			"rangeNum": ctx.RangeNum, "raw": raw, "mapped": cand.Value, "stageId": cand.StageID,
			"contenderId": target.ID, "fromId": own.ID, "gift": true,
		}})
		gs.afterStrike(target)
		events = append(events, gs.finishEvents(target)...)
		gs.refreshStatus()
		gs.StatusLine = fmt.Sprintf("Geschenk → %s (Stufe %s: %s)", target.Label, cand.StageID, fmtLeaf(cand.Value))
		return marshalWithEvents(gs, events)
	}

	mark.Mapped = candidates[0].Value
	mark.StageID = candidates[0].StageID
	gs.pushShot(mark)
	gs.StatusLine = fmt.Sprintf("Fehl — %s schon geräumt", fmtLeaf(candidates[0].Value))
	events = append(events, logicapi.PluginEvent{Type: "miss", Data: map[string]any{
		"rangeNum": ctx.RangeNum, "raw": raw, "mapped": mark.Mapped, "stageId": mark.StageID,
	}})
	return marshalWithEvents(gs, events)
}

func (l *Logic) Tick(sess logicapi.SessionState, now time.Time) (logicapi.SessionState, []logicapi.PluginEvent, bool, error) {
	return sess, nil, false, nil
}

func (l *Logic) Control(sess logicapi.SessionState, action string, params map[string]any) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	gs, err := unmarshalState(sess)
	if err != nil {
		return sess, nil, err
	}
	if gs.Mode == "" {
		gs.Mode = l.mode
	}
	gs.ensure()
	var events []logicapi.PluginEvent
	switch action {
	case "sync_live":
		gs.applyLive(params)
		if gs.Phase == gameutil.PhaseWarmup || gs.Phase == gameutil.PhaseArming {
			if gs.anyReady() && gs.Phase == gameutil.PhaseWarmup {
				gs.Phase = gameutil.PhaseArming
			}
			if gs.Phase == gameutil.PhaseArming && gameutil.CfgBool(gs.Config, "autoStartWhenAllReady", true) && gs.allReady() {
				events = append(events, gs.beginPlay()...)
			} else {
				gs.StartBlockedReason = gs.blockReason()
			}
		}
	case "start":
		if gs.Phase == gameutil.PhaseWarmup || gs.Phase == gameutil.PhaseArming || gs.Phase == gameutil.PhasePlaying {
			events = append(events, gs.beginPlay()...)
		}
	case "set_team":
		if gs.Mode != ModeTeam {
			return marshalWithEvents(gs, events)
		}
		rn := gameutil.CfgInt(params, "rangeNum", 0)
		team := strings.ToLower(strings.TrimSpace(fmt.Sprint(params["team"])))
		if rn < 1 || rn > gs.NumRanges {
			return marshalWithEvents(gs, events)
		}
		switch team {
		case "a", "team-a", "teama", "1":
			team = "a"
		case "b", "team-b", "teamb", "2":
			team = "b"
		default:
			return marshalWithEvents(gs, events)
		}
		if gs.TeamPicks == nil {
			gs.TeamPicks = map[string]string{}
		}
		gs.TeamPicks[gameutil.Itoa(rn)] = team
		gs.rebuildContenders()
		gs.StatusLine = fmt.Sprintf("Stand %d → Team %s", rn, strings.ToUpper(team))
		events = append(events, logicapi.PluginEvent{Type: "team_pick", Data: map[string]any{
			"rangeNum": rn, "team": team,
		}})
	case "reset":
		cfg := gs.Config
		n := gs.NumRanges
		fresh, _ := l.Init(cfg)
		gs2, _ := unmarshalState(fresh)
		gs2.NumRanges = n
		gs2.ensure()
		return marshalWithEvents(gs2, []logicapi.PluginEvent{{Type: "reset"}})
	}
	return marshalWithEvents(gs, events)
}

func (gs *GameState) afterStrike(c *Contender) {
	if c == nil {
		return
	}
	c.CurrentStage = firstOpenStage(c)
	if totalRemaining(c) > 0 {
		return
	}
	if c.Finished {
		return
	}
	c.Finished = true
	c.CurrentStage = ""
	gs.FinishCount++
	c.FinishOrder = gs.FinishCount
	if gs.WinnerID == "" {
		gs.WinnerID = c.ID
		gs.Phase = gameutil.PhaseFinished
		gs.StatusLine = fmt.Sprintf("%s hat den Tannebaum geräumt!", c.Label)
	}
}

func (gs *GameState) finishEvents(c *Contender) []logicapi.PluginEvent {
	if c == nil || !c.Finished {
		return nil
	}
	ev := []logicapi.PluginEvent{{Type: "cleared", Data: map[string]any{
		"contenderId": c.ID, "winner": gs.WinnerID == c.ID,
	}}}
	if gs.Phase == gameutil.PhaseFinished && gs.WinnerID == c.ID {
		ev = append(ev, logicapi.PluginEvent{Type: "match_finished", Data: map[string]any{
			"winnerId": gs.WinnerID,
		}})
	}
	return ev
}

func firstOpenStage(c *Contender) string {
	if c == nil {
		return ""
	}
	for _, id := range stageOrder {
		if !stageCleared(c.Stages[id]) {
			return id
		}
	}
	return ""
}

func (gs *GameState) findGiftTarget(fromID, stageID string, value float64) *Contender {
	var best *Contender
	ids := make([]string, 0, len(gs.Contenders))
	for id := range gs.Contenders {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if id == fromID {
			continue
		}
		c := gs.Contenders[id]
		if c == nil || c.Finished {
			continue
		}
		// Opponent must still have this stage to clear (not yet past it with no leaves).
		if stageCleared(c.Stages[stageID]) {
			continue
		}
		if !hasLeaf(c.Stages[stageID], value) {
			continue
		}
		if best == nil {
			best = c
			continue
		}
		// Prefer opponent still working this stage, then most remaining overall.
		if c.CurrentStage == stageID && best.CurrentStage != stageID {
			best = c
			continue
		}
		if totalRemaining(c) > totalRemaining(best) {
			best = c
		}
	}
	return best
}

func totalRemaining(c *Contender) int {
	if c == nil {
		return 0
	}
	n := 0
	for _, leaves := range c.Stages {
		n += stageRemaining(leaves)
	}
	return n
}

func (gs *GameState) beginPlay() []logicapi.PluginEvent {
	gs.rebuildContenders()
	gs.Phase = gameutil.PhasePlaying
	gs.WinnerID = ""
	gs.FinishCount = 0
	gs.Shots = nil
	gs.StartBlockedReason = ""
	gs.StatusLine = "Tannebaum — Team wählen, dann räumen"
	for _, c := range gs.Contenders {
		if c == nil {
			continue
		}
		c.Finished = false
		c.FinishOrder = 0
		c.CurrentStage = StageA
		c.Stages = freshStages()
	}
	return []logicapi.PluginEvent{{Type: "match_start", Data: map[string]any{"mode": gs.Mode}}}
}

func freshStages() map[string]map[string]int {
	out := map[string]map[string]int{}
	for _, sp := range stageSpecs() {
		out[sp.ID] = cloneLeaves(sp.Leaves)
	}
	return out
}

func (gs *GameState) rebuildContenders() {
	if gs.Contenders == nil {
		gs.Contenders = map[string]*Contender{}
	}
	if gs.TeamPicks == nil {
		gs.TeamPicks = map[string]string{}
	}
	assignments := map[string]any{}
	if a, ok := gs.Config["teamAssignments"].(map[string]any); ok {
		assignments = a
	}

	if gs.Mode == ModeTeam {
		oldA := gs.Contenders["team-a"]
		oldB := gs.Contenders["team-b"]
		teamA := &Contender{
			ID: "team-a", Label: "Team A", Color: gameutil.LaneColors[0],
			RangeNums: []int{}, Stages: freshStages(), CurrentStage: StageA,
		}
		teamB := &Contender{
			ID: "team-b", Label: "Team B", Color: gameutil.LaneColors[1],
			RangeNums: []int{}, Stages: freshStages(), CurrentStage: StageA,
		}
		// Keep tree progress when only membership changes.
		if oldA != nil && (gs.Phase == gameutil.PhasePlaying || gs.Phase == gameutil.PhaseFinished) {
			teamA.Stages = oldA.Stages
			teamA.CurrentStage = oldA.CurrentStage
			teamA.Finished = oldA.Finished
			teamA.FinishOrder = oldA.FinishOrder
		}
		if oldB != nil && (gs.Phase == gameutil.PhasePlaying || gs.Phase == gameutil.PhaseFinished) {
			teamB.Stages = oldB.Stages
			teamB.CurrentStage = oldB.CurrentStage
			teamB.Finished = oldB.Finished
			teamB.FinishOrder = oldB.FinishOrder
		}
		for i := 1; i <= gs.NumRanges; i++ {
			sh := gs.Shooters[gameutil.Itoa(i)]
			if sh == nil || !sh.Active {
				continue
			}
			teamKey := gs.teamKeyForRange(i, assignments)
			var c *Contender
			if teamKey == "b" {
				c = teamB
			} else {
				c = teamA
			}
			c.RangeNums = append(c.RangeNums, i)
			sh.ContenderID = c.ID
			sh.Color = c.Color
		}
		gs.Contenders = map[string]*Contender{}
		if len(teamA.RangeNums) > 0 {
			gs.Contenders[teamA.ID] = teamA
		}
		if len(teamB.RangeNums) > 0 {
			gs.Contenders[teamB.ID] = teamB
		}
		return
	}

	// Einzel: one tree per active range
	next := map[string]*Contender{}
	for i := 1; i <= gs.NumRanges; i++ {
		sh := gs.Shooters[gameutil.Itoa(i)]
		if sh == nil || !sh.Active {
			continue
		}
		id := "r" + gameutil.Itoa(i)
		label := "Stand " + gameutil.Itoa(i)
		if sh.ShooterName != "" {
			label = sh.ShooterName
		}
		c := &Contender{
			ID: id, Label: label, Color: sh.Color,
			RangeNums: []int{i}, Stages: freshStages(), CurrentStage: StageA,
		}
		if old, ok := gs.Contenders[id]; ok && old != nil && gs.Phase == gameutil.PhasePlaying {
			c.Stages = old.Stages
			c.CurrentStage = old.CurrentStage
			c.Finished = old.Finished
			c.FinishOrder = old.FinishOrder
		}
		sh.ContenderID = id
		next[id] = c
	}
	gs.Contenders = next
}

// teamKeyForRange returns "a" or "b". Runtime TeamPicks win over config, then odd/even.
func (gs *GameState) teamKeyForRange(rangeNum int, assignments map[string]any) string {
	key := gameutil.Itoa(rangeNum)
	if gs.TeamPicks != nil {
		if v, ok := gs.TeamPicks[key]; ok {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "b", "team-b", "teamb", "2":
				return "b"
			case "a", "team-a", "teama", "1":
				return "a"
			}
		}
	}
	if assignments != nil {
		if v, ok := assignments[key]; ok {
			switch strings.ToLower(strings.TrimSpace(fmt.Sprint(v))) {
			case "b", "team-b", "teamb", "2":
				return "b"
			case "a", "team-a", "teama", "1":
				return "a"
			}
		}
	}
	if rangeNum%2 == 0 {
		return "b"
	}
	return "a"
}

func (gs *GameState) contenderForRange(rangeNum int) *Contender {
	sh := gs.Shooters[gameutil.Itoa(rangeNum)]
	if sh == nil {
		return nil
	}
	return gs.Contenders[sh.ContenderID]
}

func (gs *GameState) ensure() {
	if gs.Config == nil {
		gs.Config = defaultConfig(gs.Mode)
	}
	if gs.Shooters == nil {
		gs.Shooters = map[string]*Shooter{}
	}
	if gs.NumRanges < 1 {
		gs.NumRanges = 6
	}
	for i := 1; i <= gs.NumRanges; i++ {
		if gs.Shooters[gameutil.Itoa(i)] == nil {
			gs.Shooters[gameutil.Itoa(i)] = &Shooter{
				RangeNum: i, Active: true, WasWarmup: true,
				Color: gameutil.LaneColor(i),
			}
		}
	}
	gs.applyMembership(gs.Config)
	if len(gs.Contenders) == 0 {
		gs.rebuildContenders()
	}
}

func (gs *GameState) allReady() bool {
	n := 0
	for _, sh := range gs.Shooters {
		if sh == nil || !sh.Active {
			continue
		}
		n++
		if !sh.Ready {
			return false
		}
	}
	return n > 0
}

func (gs *GameState) anyReady() bool {
	for _, sh := range gs.Shooters {
		if sh != nil && sh.Active && sh.Ready {
			return true
		}
	}
	return false
}

func (gs *GameState) blockReason() string {
	missing := []int{}
	for i := 1; i <= gs.NumRanges; i++ {
		sh := gs.Shooters[gameutil.Itoa(i)]
		if sh == nil || !sh.Active {
			continue
		}
		if !sh.Ready {
			missing = append(missing, i)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("Warte auf Bereitschaft: Stände %v", missing)
}

func (gs *GameState) refreshStatus() {
	if gs.Phase == gameutil.PhaseFinished {
		return
	}
	if gs.Phase != gameutil.PhasePlaying {
		return
	}
	gs.StatusLine = "Tannebaum läuft"
}

func (gs *GameState) pushShot(m ShotMark) {
	gs.Shots = append(gs.Shots, m)
	if len(gs.Shots) > 80 {
		gs.Shots = gs.Shots[len(gs.Shots)-80:]
	}
}

func (gs *GameState) applyLive(params map[string]any) {
	if params == nil {
		return
	}
	if n, ok := params["numRanges"]; ok {
		gs.NumRanges = gameutil.CfgInt(map[string]any{"n": n}, "n", gs.NumRanges)
		gs.ensure()
	}
	gs.applyMembership(params)
	live, _ := params["live"].(map[string]any)
	if live == nil {
		if gs.Mode == ModeTeam || gs.Phase != gameutil.PhasePlaying {
			gs.rebuildContenders()
		}
		return
	}
	for k, raw := range live {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		rn, _ := strconv.Atoi(k)
		if rn < 1 {
			rn = gameutil.CfgInt(m, "rangeNum", 0)
		}
		if rn < 1 {
			continue
		}
		sh := gs.Shooters[gameutil.Itoa(rn)]
		if sh == nil {
			sh = &Shooter{RangeNum: rn, Active: true, WasWarmup: true, Color: gameutil.LaneColor(rn)}
			gs.Shooters[gameutil.Itoa(rn)] = sh
		}
		if name, ok := m["shooterName"].(string); ok && name != "" {
			sh.ShooterName = name
		}
		if disc, ok := m["discipline"].(string); ok && disc != "" {
			sh.Discipline = disc
		}
		if warmup, ok := m["isWarmup"].(bool); ok && warmup && !gs.FieldOpen {
			sh.WasWarmup = true
		}
		sh.Active = gameutil.LiveActive(m, sh.Active)
	}
	if gs.Mode == ModeTeam || gs.Phase != gameutil.PhasePlaying {
		gs.rebuildContenders()
	}
}

func (gs *GameState) applyMembership(params map[string]any) {
	skip, ok := gameutil.InactiveSetFromParams(params)
	if !ok {
		return
	}
	gs.applyInactiveListFromSet(skip)
}

func (gs *GameState) applyInactiveList(nums []int) {
	gs.applyInactiveListFromSet(gameutil.IntSet(nums))
}

func (gs *GameState) applyInactiveListFromSet(skip map[int]bool) {
	if gs.Config != nil {
		list := make([]int, 0, len(skip))
		for n := range skip {
			list = append(list, n)
		}
		gs.Config["inactiveRanges"] = list
	}
	for i := 1; i <= gs.NumRanges; i++ {
		sh := gs.Shooters[gameutil.Itoa(i)]
		if sh != nil {
			sh.Active = !skip[i]
		}
	}
}

func (gs *GameState) openCompetitionField() {
	gs.FieldOpen = true
	for _, sh := range gs.Shooters {
		if sh == nil || !sh.Active {
			continue
		}
		sh.WasWarmup = false
		sh.Ready = true
	}
	if gs.Phase == gameutil.PhaseWarmup {
		gs.Phase = gameutil.PhaseArming
		gs.StatusLine = "Bereit — Tannebaum starten"
	}
}

func marshalState(gs *GameState) (logicapi.SessionState, error) {
	return gameutil.MarshalState(gs)
}

func unmarshalState(sess logicapi.SessionState) (*GameState, error) {
	var gs GameState
	if len(sess) == 0 {
		return &GameState{
			Shooters: map[string]*Shooter{}, Contenders: map[string]*Contender{},
			Config: defaultConfig(ModeEinzel), Mode: ModeEinzel,
		}, nil
	}
	if err := json.Unmarshal(sess, &gs); err != nil {
		return nil, err
	}
	if gs.Config == nil {
		gs.Config = defaultConfig(gs.Mode)
	}
	if gs.Shooters == nil {
		gs.Shooters = map[string]*Shooter{}
	}
	if gs.Contenders == nil {
		gs.Contenders = map[string]*Contender{}
	}
	if gs.TeamPicks == nil {
		gs.TeamPicks = map[string]string{}
	}
	return &gs, nil
}

func marshalWithEvents(gs *GameState, events []logicapi.PluginEvent) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	return gameutil.MarshalWithEvents(gs, events)
}
