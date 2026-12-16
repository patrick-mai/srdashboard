package foxontherun

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"srdashboard/host/games/gameutil"
	"srdashboard/host/loader"
	"srdashboard/host/logicapi"
	"srdashboard/state"
)

func init() {
	loader.RegisterBuiltin("fox-on-the-run", func(m *loader.Manifest) logicapi.Logic {
		return New(m)
	})
}

const (
	PhaseCalibrate   = "calibrate"
	PhaseArming      = "arming"
	PhaseOpening     = "opening"
	PhaseChase       = "chase"
	PhaseRoundResult = "round_result"
	PhaseFinished    = "finished"

	OutcomeEscaped = "escaped"
	OutcomeCaught  = "caught"
	OutcomeNone    = ""
)

type Logic struct {
	manifest *loader.Manifest
}

func New(m *loader.Manifest) *Logic {
	return &Logic{manifest: m}
}

func (l *Logic) ID() string {
	if l.manifest != nil && l.manifest.ID != "" {
		return l.manifest.ID
	}
	return "fox-on-the-run"
}
func (l *Logic) Label() string {
	if l.manifest != nil && l.manifest.Label != "" {
		return l.manifest.Label
	}
	return "Fox on the Run"
}
func (l *Logic) Version() string {
	if l.manifest != nil && l.manifest.Version != "" {
		return l.manifest.Version
	}
	return "1.0.0"
}

type Player struct {
	RangeNum      int       `json:"rangeNum"`
	Active        bool      `json:"active"`
	Color         string    `json:"color"`
	ShooterName   string    `json:"shooterName"`
	Discipline    string    `json:"discipline"`
	Skill         float64   `json:"skill"`
	Equalizer     float64   `json:"equalizer"`
	CalValues     []float64 `json:"calValues"`
	Calibrated    bool      `json:"calibrated"`
	Ready         bool      `json:"ready"`
	WasWarmup     bool      `json:"wasWarmup"`
	FoxScore      float64   `json:"foxScore"`
	FoxChaseShots int       `json:"foxChaseShots"`
	Outcome       string    `json:"outcome"`
	HadFoxTurn    bool      `json:"hadFoxTurn"`
}

type ShotMark struct {
	RangeNum   int     `json:"rangeNum"`
	Role       string  `json:"role"` // fox | hunter | opening | calibrate
	Raw        float64 `json:"raw"`
	Delta      float64 `json:"delta"`
	LeadAfter  float64 `json:"leadAfter"`
	X          int     `json:"x"`
	Y          int     `json:"y"`
	Distance   float64 `json:"distance"`
	FullValue  int     `json:"fullValue"`
	TerrainID  string  `json:"terrainId,omitempty"`
	TerrainLbl string  `json:"terrainLabel,omitempty"`
	TerrainAmt float64 `json:"terrainAmount,omitempty"`
}

type RoundResult struct {
	FoxRange      int     `json:"foxRange"`
	Outcome       string  `json:"outcome"`
	FinalLead     float64 `json:"finalLead"`
	FoxChaseShots int     `json:"foxChaseShots"`
	OpeningSum    float64 `json:"openingSum"`
	StartBonus    float64 `json:"startBonus"`
}

type HuntState struct {
	Phase              string             `json:"phase"`
	NumRanges          int                `json:"numRanges"`
	Config             map[string]any     `json:"config"`
	Players            map[string]*Player `json:"players"`
	FoxOrder           []int              `json:"foxOrder"`
	FoxIndex           int                `json:"foxIndex"`
	CurrentFox         int                `json:"currentFox"`
	TurnRange          int                `json:"turnRange"`
	HunterIdx          int                `json:"hunterIdx"`
	ExpectFoxShot      bool               `json:"expectFoxShot"` // after a hunter, next is fox
	Lead               float64            `json:"lead"`
	OpeningCount       int                `json:"openingCount"`
	OpeningSum         float64            `json:"openingSum"`
	StartBonus         float64            `json:"startBonus"`
	FieldAvg           float64            `json:"fieldAvg"`
	ChaseShots         int                `json:"chaseShots"`
	FoxChaseShots      int                `json:"foxChaseShots"`
	HuntShots          []ShotMark         `json:"huntShots"`
	RoundResults       []RoundResult      `json:"roundResults"`
	LastTerrain        *terrainEffect     `json:"lastTerrain,omitempty"`
	StartBlockedReason string             `json:"startBlockedReason"`
	StatusLine         string             `json:"statusLine"`
	FieldOpen          bool               `json:"fieldOpen"`
}

func (l *Logic) Init(cfg map[string]any) (logicapi.SessionState, error) {
	merged := defaultConfig()
	for k, v := range cfg {
		merged[k] = v
	}
	n := gameutil.CfgInt(merged, "numRanges", 6)
	hs := &HuntState{
		Phase:      PhaseCalibrate,
		NumRanges:  n,
		Config:     merged,
		Players:    map[string]*Player{},
		FoxOrder:   nil,
		HuntShots:  []ShotMark{},
		StatusLine: "Einschießen — Kalibrierung der Meute",
	}
	for i := 1; i <= n; i++ {
		hs.Players[gameutil.Itoa(i)] = &Player{
			RangeNum:  i,
			Active:    true,
			Color:     gameutil.LaneColor(i),
			WasWarmup: true,
			CalValues: []float64{},
		}
	}
	hs.applyMembership(merged)
	return marshalState(hs)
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
	hs, err := unmarshalState(sess)
	if err != nil {
		return sess, nil, err
	}
	hs.ensurePlayers()
	var events []logicapi.PluginEvent
	if ctx.InactiveRanges != nil {
		hs.applyInactiveList(ctx.InactiveRanges)
	}
	p := hs.Players[gameutil.Itoa(ctx.RangeNum)]
	if p == nil || !p.Active {
		return marshalWithEvents(hs, nil)
	}
	if ctx.Live.ShooterName != "" {
		p.ShooterName = ctx.Live.ShooterName
	}
	if ctx.Live.Discipline != "" {
		p.Discipline = ctx.Live.Discipline
	}

	discard, openNow := gameutil.WarmupDiscard(hs.FieldOpen, gameutil.IsWarmupShot(ctx.Live.IsWarmup, ctx.Shot.IsWarmup))
	if discard {
		p.WasWarmup = true
		return marshalWithEvents(hs, nil)
	}
	if openNow {
		hs.openCompetitionField()
		events = append(events, logicapi.PluginEvent{Type: "ready", Data: map[string]any{"rangeNum": ctx.RangeNum}})
	}

	raw := gameutil.RawShotValue(ctx.Shot.DecValue, ctx.Shot.FullValue)

	switch hs.Phase {
	case PhaseCalibrate:
		need := gameutil.CfgInt(hs.Config, "calibrateShots", 5)
		if !p.Calibrated {
			p.CalValues = append(p.CalValues, raw)
			events = append(events, logicapi.PluginEvent{Type: "cal_shot", Data: map[string]any{
				"rangeNum": ctx.RangeNum, "raw": raw, "n": len(p.CalValues), "need": need,
			}})
			if len(p.CalValues) >= need {
				p.Calibrated = true
				p.Ready = true
			}
		}
		hs.FieldAvg = computeEqualizers(hs.Players, hs.Config)
		if hs.allCalibrated() {
			hs.Phase = PhaseArming
			hs.StatusLine = "Waidmannsheil — Meute bereit"
			if gameutil.CfgBool(hs.Config, "autoStartWhenAllReady", true) && hs.allReady() {
				events = append(events, hs.beginMatch()...)
			} else {
				hs.StartBlockedReason = hs.blockReason()
			}
		} else {
			hs.StatusLine = fmt.Sprintf("Kalibrierung — noch nicht alle Stände fertig")
		}
		return marshalWithEvents(hs, events)

	case PhaseArming:
		// ignore scoring shots until start
		return marshalWithEvents(hs, events)

	case PhaseOpening:
		if ctx.RangeNum != hs.CurrentFox {
			events = append(events, logicapi.PluginEvent{Type: "wrong_turn", Data: map[string]any{"rangeNum": ctx.RangeNum, "expected": hs.CurrentFox}})
			return marshalWithEvents(hs, events)
		}
		need := gameutil.CfgInt(hs.Config, "openingShots", 2)
		fp := hs.Players[gameutil.Itoa(hs.CurrentFox)]
		eq := 0.0
		if fp != nil {
			eq = fp.Equalizer
		}
		delta := effectiveDelta(raw, eq)
		hs.OpeningCount++
		hs.OpeningSum += delta
		hs.Lead = hs.OpeningSum // bonus applied when opening completes
		mark := ShotMark{
			RangeNum: ctx.RangeNum, Role: "opening", Raw: raw, Delta: delta,
			LeadAfter: hs.Lead, X: ctx.Shot.X, Y: ctx.Shot.Y, Distance: ctx.Shot.Distance, FullValue: ctx.Shot.FullValue,
		}
		hs.pushHuntShot(mark)
		events = append(events, logicapi.PluginEvent{Type: "opening_shot", Data: map[string]any{
			"rangeNum": ctx.RangeNum, "raw": raw, "delta": delta, "lead": hs.Lead, "n": hs.OpeningCount,
		}})
		if hs.OpeningCount >= need {
			skill := 0.0
			if fp != nil {
				skill = fp.Skill
			}
			hs.StartBonus = startBonusForFox(skill, hs.FieldAvg, hs.Config)
			hs.Lead = hs.OpeningSum + hs.StartBonus
			escape := gameutil.CfgFloat(hs.Config, "escapeTarget", 30)
			if hs.Lead >= escape {
				events = append(events, hs.finishHunt(OutcomeEscaped)...)
				return marshalWithEvents(hs, events)
			}
			hs.Phase = PhaseChase
			hs.ExpectFoxShot = false
			hs.HunterIdx = 0
			hs.setNextHunterTurn()
			hs.StatusLine = "Die Meute ist auf der Fährte"
			events = append(events, logicapi.PluginEvent{Type: "chase_start", Data: map[string]any{
				"fox": hs.CurrentFox, "lead": hs.Lead, "startBonus": hs.StartBonus,
			}})
			events = append(events, logicapi.PluginEvent{Type: "turn", Data: map[string]any{"rangeNum": hs.TurnRange}})
		} else {
			hs.StatusLine = fmt.Sprintf("Fuchs legt vor — Vorwurf %d/%d", hs.OpeningCount, need)
		}
		return marshalWithEvents(hs, events)

	case PhaseChase:
		if ctx.RangeNum != hs.TurnRange {
			events = append(events, logicapi.PluginEvent{Type: "wrong_turn", Data: map[string]any{"rangeNum": ctx.RangeNum, "expected": hs.TurnRange}})
			return marshalWithEvents(hs, events)
		}
		isFox := ctx.RangeNum == hs.CurrentFox
		fp := hs.Players[gameutil.Itoa(ctx.RangeNum)]
		eq := 0.0
		if fp != nil {
			eq = fp.Equalizer
		}
		escape := gameutil.CfgFloat(hs.Config, "escapeTarget", 30)
		terr := computeTerrain(hs.Lead, escape, hs.ChaseShots, isFox, hs.Config)
		base := effectiveDelta(raw, eq)
		delta := applyTerrainToDelta(base, terr, isFox)
		if terr.Amount > 0 {
			hs.LastTerrain = &terr
		} else {
			hs.LastTerrain = nil
		}
		if isFox {
			hs.Lead += delta
			hs.FoxChaseShots++
			if fp != nil {
				fp.FoxChaseShots++
			}
		} else {
			hs.Lead -= delta
		}
		hs.ChaseShots++
		mark := ShotMark{
			RangeNum: ctx.RangeNum, Role: map[bool]string{true: "fox", false: "hunter"}[isFox],
			Raw: raw, Delta: delta, LeadAfter: hs.Lead,
			X: ctx.Shot.X, Y: ctx.Shot.Y, Distance: ctx.Shot.Distance, FullValue: ctx.Shot.FullValue,
			TerrainID: terr.FlavorID, TerrainLbl: terr.FlavorLabel, TerrainAmt: terr.Amount,
		}
		hs.pushHuntShot(mark)
		events = append(events, logicapi.PluginEvent{Type: "hunt_shot", Data: map[string]any{
			"rangeNum": ctx.RangeNum, "isFox": isFox, "raw": raw, "delta": delta, "lead": hs.Lead,
			"terrainId": terr.FlavorID, "terrainLabel": terr.FlavorLabel, "terrainAmount": terr.Amount,
		}})

		if hs.Lead >= escape {
			events = append(events, hs.finishHunt(OutcomeEscaped)...)
			return marshalWithEvents(hs, events)
		}
		if hs.Lead <= 0 {
			hs.Lead = hs.Lead // may be slightly negative
			events = append(events, hs.finishHunt(OutcomeCaught)...)
			return marshalWithEvents(hs, events)
		}
		maxChase := gameutil.CfgInt(hs.Config, "maxChaseShots", 40)
		if hs.ChaseShots >= maxChase {
			hs.StatusLine = "Lange Jagd — Vorsprung hält sich in der Lichtung"
		}

		// Advance turn: hunter then fox then next hunter...
		if isFox {
			hs.ExpectFoxShot = false
			hs.setNextHunterTurn()
		} else {
			hs.ExpectFoxShot = true
			hs.TurnRange = hs.CurrentFox
		}
		events = append(events, logicapi.PluginEvent{Type: "turn", Data: map[string]any{"rangeNum": hs.TurnRange}})
		if hs.LastTerrain != nil && hs.LastTerrain.FlavorLabel != "" {
			hs.StatusLine = hs.LastTerrain.FlavorLabel
		} else if isFox {
			hs.StatusLine = "Der Fuchs zieht zum Bau"
		} else {
			hs.StatusLine = "Die Meute ist auf der Fährte"
		}
		return marshalWithEvents(hs, events)

	default:
		return marshalWithEvents(hs, events)
	}
}

func (l *Logic) Tick(sess logicapi.SessionState, now time.Time) (logicapi.SessionState, []logicapi.PluginEvent, bool, error) {
	return sess, nil, false, nil
}

func (l *Logic) Control(sess logicapi.SessionState, action string, params map[string]any) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	hs, err := unmarshalState(sess)
	if err != nil {
		return sess, nil, err
	}
	hs.ensurePlayers()
	var events []logicapi.PluginEvent
	switch action {
	case "sync_live":
		hs.applyLive(params)
		if hs.Phase == PhaseCalibrate || hs.Phase == PhaseArming {
			hs.FieldAvg = computeEqualizers(hs.Players, hs.Config)
			if hs.Phase == PhaseCalibrate && hs.allCalibrated() {
				hs.Phase = PhaseArming
			}
			if hs.Phase == PhaseArming && gameutil.CfgBool(hs.Config, "autoStartWhenAllReady", true) && hs.allReady() && hs.allCalibrated() {
				events = append(events, hs.beginMatch()...)
			} else {
				hs.StartBlockedReason = hs.blockReason()
			}
		}
	case "start":
		if hs.Phase == PhaseCalibrate || hs.Phase == PhaseArming {
			// force equalizers from whatever we have
			hs.FieldAvg = computeEqualizers(hs.Players, hs.Config)
			events = append(events, hs.beginMatch()...)
		}
	case "reset":
		cfg := hs.Config
		n := hs.NumRanges
		fresh, _ := l.Init(cfg)
		hs2, _ := unmarshalState(fresh)
		hs2.NumRanges = n
		hs2.ensurePlayers()
		return marshalWithEvents(hs2, []logicapi.PluginEvent{{Type: "reset"}})
	case "set_skill":
		if hs.Config["skillOverrides"] == nil {
			hs.Config["skillOverrides"] = map[string]any{}
		}
		if m, ok := hs.Config["skillOverrides"].(map[string]any); ok {
			for k, v := range params {
				if k == "live" || k == "numRanges" {
					continue
				}
				m[k] = v
			}
		}
		hs.FieldAvg = computeEqualizers(hs.Players, hs.Config)
	case "set_equalizer":
		if hs.Config["equalizerOverrides"] == nil {
			hs.Config["equalizerOverrides"] = map[string]any{}
		}
		if m, ok := hs.Config["equalizerOverrides"].(map[string]any); ok {
			for k, v := range params {
				if k == "live" || k == "numRanges" {
					continue
				}
				m[k] = v
			}
		}
		hs.FieldAvg = computeEqualizers(hs.Players, hs.Config)
	}
	return marshalWithEvents(hs, events)
}

func (hs *HuntState) pushHuntShot(m ShotMark) {
	hs.HuntShots = append(hs.HuntShots, m)
}

func (hs *HuntState) beginMatch() []logicapi.PluginEvent {
	hs.FoxOrder = hs.activeRanges()
	hs.FoxIndex = 0
	hs.RoundResults = nil
	if len(hs.FoxOrder) == 0 {
		hs.StatusLine = "Keine aktiven Stände"
		return nil
	}
	hs.FieldAvg = computeEqualizers(hs.Players, hs.Config)
	return append([]logicapi.PluginEvent{{Type: "match_start"}}, hs.startFoxRound()...)
}

func (hs *HuntState) startFoxRound() []logicapi.PluginEvent {
	if hs.FoxIndex >= len(hs.FoxOrder) {
		hs.Phase = PhaseFinished
		hs.TurnRange = 0
		hs.StatusLine = "Jagd zu Ende — Waidmannsheil"
		return []logicapi.PluginEvent{{Type: "match_finished"}}
	}
	fox := hs.FoxOrder[hs.FoxIndex]
	hs.CurrentFox = fox
	hs.Phase = PhaseOpening
	hs.OpeningCount = 0
	hs.OpeningSum = 0
	hs.StartBonus = 0
	hs.Lead = 0
	hs.ChaseShots = 0
	hs.FoxChaseShots = 0
	hs.HuntShots = nil
	hs.LastTerrain = nil
	hs.ExpectFoxShot = false
	hs.HunterIdx = 0
	hs.TurnRange = fox
	hs.StartBlockedReason = ""
	if p := hs.Players[gameutil.Itoa(fox)]; p != nil {
		p.HadFoxTurn = true
		p.Outcome = OutcomeNone
		p.FoxChaseShots = 0
	}
	hs.StatusLine = fmt.Sprintf("Fuchs auf Stand %d — Vorwürfe", fox)
	return []logicapi.PluginEvent{
		{Type: "fox_round", Data: map[string]any{"fox": fox, "index": hs.FoxIndex}},
		{Type: "turn", Data: map[string]any{"rangeNum": fox}},
	}
}

func (hs *HuntState) finishHunt(outcome string) []logicapi.PluginEvent {
	fp := hs.Players[gameutil.Itoa(hs.CurrentFox)]
	finalLead := hs.Lead
	score := 0.0
	if outcome == OutcomeEscaped {
		score = finalLead
		hs.StatusLine = "Der Fuchs ist in den Bau"
	} else {
		finalLead = 0
		if hs.Lead < 0 {
			// keep raw for display in result but score 0
		}
		hs.StatusLine = "Der Fuchs ist gestellt"
	}
	if fp != nil {
		fp.Outcome = outcome
		fp.FoxScore = score
		fp.FoxChaseShots = hs.FoxChaseShots
	}
	res := RoundResult{
		FoxRange: hs.CurrentFox, Outcome: outcome, FinalLead: score,
		FoxChaseShots: hs.FoxChaseShots, OpeningSum: hs.OpeningSum, StartBonus: hs.StartBonus,
	}
	hs.RoundResults = append(hs.RoundResults, res)
	hs.Phase = PhaseRoundResult
	evType := "escaped"
	if outcome == OutcomeCaught {
		evType = "caught"
	}
	events := []logicapi.PluginEvent{{Type: evType, Data: map[string]any{
		"fox": hs.CurrentFox, "lead": hs.Lead, "score": score,
	}}}
	hs.FoxIndex++
	events = append(events, hs.startFoxRound()...)
	return events
}

func (hs *HuntState) setNextHunterTurn() {
	hunters := hs.hunters()
	if len(hunters) == 0 {
		hs.TurnRange = hs.CurrentFox
		return
	}
	if hs.HunterIdx >= len(hunters) {
		hs.HunterIdx = 0
	}
	hs.TurnRange = hunters[hs.HunterIdx]
	hs.HunterIdx++
}

func (hs *HuntState) hunters() []int {
	out := make([]int, 0, hs.NumRanges)
	for _, r := range hs.activeRanges() {
		if r != hs.CurrentFox {
			out = append(out, r)
		}
	}
	return out
}

func (hs *HuntState) activeRanges() []int {
	out := make([]int, 0, hs.NumRanges)
	for i := 1; i <= hs.NumRanges; i++ {
		p := hs.Players[gameutil.Itoa(i)]
		if p != nil && p.Active {
			out = append(out, i)
		}
	}
	sort.Ints(out)
	return out
}

func (hs *HuntState) allCalibrated() bool {
	n := 0
	for _, p := range hs.Players {
		if p == nil || !p.Active {
			continue
		}
		n++
		if !p.Calibrated {
			return false
		}
	}
	return n > 0
}

func (hs *HuntState) allReady() bool {
	n := 0
	for _, p := range hs.Players {
		if p == nil || !p.Active {
			continue
		}
		n++
		if !p.Ready {
			return false
		}
	}
	return n > 0
}

func (hs *HuntState) blockReason() string {
	missing := []int{}
	for _, r := range hs.activeRanges() {
		p := hs.Players[gameutil.Itoa(r)]
		if p == nil {
			continue
		}
		if !p.Calibrated || !p.Ready {
			missing = append(missing, r)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("Warte auf Stände %v", missing)
}

func (hs *HuntState) ensurePlayers() {
	if hs.Players == nil {
		hs.Players = map[string]*Player{}
	}
	if hs.NumRanges < 1 {
		hs.NumRanges = 6
	}
	for i := 1; i <= hs.NumRanges; i++ {
		k := gameutil.Itoa(i)
		if hs.Players[k] == nil {
			hs.Players[k] = &Player{
				RangeNum: i, Active: true, Color: gameutil.LaneColor(i),
				WasWarmup: true, CalValues: []float64{},
			}
		}
	}
	hs.applyMembership(hs.Config)
}

func (hs *HuntState) applyLive(params map[string]any) {
	if n := gameutil.CfgInt(params, "numRanges", 0); n > 0 {
		hs.NumRanges = n
		hs.ensurePlayers()
	}
	hs.applyMembership(params)
	live, _ := params["live"].(map[string]any)
	if live == nil {
		return
	}
	for k, v := range live {
		rn, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		p := hs.Players[gameutil.Itoa(rn)]
		if p == nil {
			continue
		}
		if name, ok := m["shooterName"].(string); ok {
			p.ShooterName = name
		}
		if disc, ok := m["discipline"].(string); ok {
			p.Discipline = disc
		}
		warmup, _ := m["isWarmup"].(bool)
		if !hs.FieldOpen {
			if p.WasWarmup && !warmup {
				p.WasWarmup = false
				p.Ready = true
			}
			if warmup {
				p.WasWarmup = true
			}
		}
		p.Active = gameutil.LiveActive(m, p.Active)
	}
}

func (hs *HuntState) applyMembership(params map[string]any) {
	skip, ok := gameutil.InactiveSetFromParams(params)
	if !ok {
		return
	}
	hs.applyInactiveListFromSet(skip)
}

func (hs *HuntState) applyInactiveList(nums []int) {
	hs.applyInactiveListFromSet(gameutil.IntSet(nums))
}

func (hs *HuntState) applyInactiveListFromSet(skip map[int]bool) {
	if hs.Config != nil {
		list := make([]int, 0, len(skip))
		for n := range skip {
			list = append(list, n)
		}
		hs.Config["inactiveRanges"] = list
	}
	for i := 1; i <= hs.NumRanges; i++ {
		p := hs.Players[gameutil.Itoa(i)]
		if p != nil {
			p.Active = !skip[i]
		}
	}
}

func (hs *HuntState) openCompetitionField() {
	hs.FieldOpen = true
	for _, p := range hs.Players {
		if p == nil || !p.Active {
			continue
		}
		p.WasWarmup = false
		p.Ready = true
	}
}

func marshalState(hs *HuntState) (logicapi.SessionState, error) {
	return gameutil.MarshalState(hs)
}

func unmarshalState(sess logicapi.SessionState) (*HuntState, error) {
	var hs HuntState
	if len(sess) == 0 {
		return &HuntState{Players: map[string]*Player{}, Config: defaultConfig()}, nil
	}
	if err := json.Unmarshal(sess, &hs); err != nil {
		return nil, err
	}
	if hs.Config == nil {
		hs.Config = defaultConfig()
	}
	if hs.Players == nil {
		hs.Players = map[string]*Player{}
	}
	return &hs, nil
}

func marshalWithEvents(hs *HuntState, events []logicapi.PluginEvent) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	return gameutil.MarshalWithEvents(hs, events)
}
