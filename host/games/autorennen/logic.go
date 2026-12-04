package autorennen

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"srdashboard/host/games/gameutil"
	"srdashboard/host/loader"
	"srdashboard/host/logicapi"
	"srdashboard/state"
)

func init() {
	loader.RegisterBuiltin("autorennen", func(m *loader.Manifest) logicapi.Logic {
		return New(m)
	})
}

const (
	PhaseWarmup   = "warmup_collect"
	PhaseArming   = "arming"
	PhaseRacing   = "racing"
	PhaseFinished = "finished"

	StatusActive   = "active"
	StatusReady    = "ready"
	StatusRacing   = "racing"
	StatusFinished = "finished"
	StatusCrashed  = "crashed"

	MotionPush   = "push"
	MotionCruise = "cruise"
)

type Logic struct {
	manifest *loader.Manifest
}

func New(m *loader.Manifest) *Logic {
	return &Logic{manifest: m}
}

func (l *Logic) ID() string {
	if l.manifest != nil {
		return l.manifest.ID
	}
	return "autorennen"
}
func (l *Logic) Label() string {
	if l.manifest != nil && l.manifest.Label != "" {
		return l.manifest.Label
	}
	return "Autorennen"
}
func (l *Logic) Version() string {
	if l.manifest != nil && l.manifest.Version != "" {
		return l.manifest.Version
	}
	return "1.0.0"
}

type DRSZone struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type FieldEvent struct {
	Type     string       `json:"type"`
	CueAt    time.Time    `json:"cueAt"`
	WindowMs int          `json:"windowMs"`
	Targets  map[int]bool `json:"targets"` // cars that must take this pit
	Cleared  map[int]bool `json:"cleared"`
}

type CarState struct {
	RangeNum           int     `json:"rangeNum"`
	Status             string  `json:"status"`
	Ready              bool    `json:"ready"`
	Progress           float64 `json:"progress"`
	LastSpeed          float64 `json:"lastSpeed"`
	ShotsFired         int     `json:"shotsFired"`
	SkippedConsecutive int     `json:"skippedConsecutive"`
	ShotThisRound      bool    `json:"shotThisRound"`
	HighStreak         int     `json:"highStreak"`
	StreakBoostUntil   int     `json:"streakBoostUntil"`
	Handicap           float64 `json:"handicap"`
	Position           int     `json:"position"`
	ShooterName        string  `json:"shooterName"`
	TotalShots         int     `json:"totalShots"`
	Discipline         string  `json:"discipline"`
	WasWarmup          bool    `json:"wasWarmup"`
	LastShotX          int     `json:"lastShotX"`
	LastShotY          int     `json:"lastShotY"`
	LastShotValue      float64 `json:"lastShotValue"`
	HasLastShot        bool    `json:"hasLastShot"`
	Color              string  `json:"color"`
	PendingPit         bool    `json:"pendingPit"`
	PitKind            string  `json:"pitKind"` // stint | field
	LastNote           string  `json:"lastNote"`
	LastNoteKind       string  `json:"lastNoteKind"`
	PlaceReason        string  `json:"placeReason"`
	PlaceReasonKind    string  `json:"placeReasonKind"`
	LastBoostKind      string  `json:"lastBoostKind"` // miss|streak|hole_in_hole|drs|pit|""
	NextHint           string  `json:"nextHint"`
	NextHintKind       string  `json:"nextHintKind"`
	Active             bool    `json:"active"`
}

type RaceState struct {
	Phase              string               `json:"phase"`
	CircuitID          string               `json:"circuitId"`
	MotionMode         string               `json:"motionMode"`
	CurrentRound       int                  `json:"currentRound"`
	RoundOpenedAt      *time.Time           `json:"roundOpenedAt,omitempty"`
	RoundDurationSec   int                  `json:"roundDurationSec"`
	ShotTotal          int                  `json:"shotTotal"`
	StartBlockedReason string               `json:"startBlockedReason,omitempty"`
	GridSet            bool                 `json:"gridSet"`
	Cars               map[string]*CarState `json:"cars"`
	ActiveFieldEvent   *FieldEvent          `json:"activeFieldEvent,omitempty"`
	LastFieldEventAt   *time.Time           `json:"lastFieldEventAt,omitempty"`
	DRSZones           []DRSZone            `json:"drsZones"`
	Config             map[string]any       `json:"config"`
	NumRanges          int                  `json:"numRanges"`
	PitCueAt           *time.Time           `json:"pitCueAt,omitempty"`
	StintPitRound      int                  `json:"stintPitRound"`
	FieldOpen          bool                 `json:"fieldOpen"`
	InactiveRanges     []int                `json:"inactiveRanges,omitempty"`
}

func (l *Logic) Init(cfg map[string]any) (logicapi.SessionState, error) {
	merged := defaultConfig()
	for k, v := range cfg {
		merged[k] = v
	}
	numRanges := gameutil.CfgInt(merged, "numRanges", 6)
	circuit := gameutil.CfgString(merged, "circuitId", "bergsee")
	stint := gameutil.CfgInt(merged, "stintSize", 10)
	if stint < 2 {
		stint = 10
	}
	rs := &RaceState{
		Phase:            PhaseWarmup,
		CircuitID:        circuit,
		MotionMode:       gameutil.CfgString(merged, "motionMode", MotionPush),
		CurrentRound:     1,
		RoundDurationSec: gameutil.CfgInt(merged, "roundDurationSec", 120),
		Cars:             map[string]*CarState{},
		DRSZones:         resolveDRSZones(merged, circuit, stint),
		Config:           merged,
		NumRanges:        numRanges,
	}
	handicaps := map[string]any{}
	if h, ok := merged["handicaps"].(map[string]any); ok {
		handicaps = h
	}
	for i := 1; i <= numRanges; i++ {
		hc := 1.0
		if v, ok := handicaps[strconv.Itoa(i)]; ok {
			hc = gameutil.ToFloat(v, 1.0)
		}
		color := defaultColors[(i-1)%len(defaultColors)]
		rs.Cars[strconv.Itoa(i)] = &CarState{
			RangeNum:  i,
			Status:    StatusActive,
			Handicap:  hc,
			Color:     color,
			WasWarmup: true,
			Active:    true,
		}
	}
	rs.applyMembership(merged)
	rs.formStartingGrid()
	return marshalState(rs)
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
	rs, err := unmarshalState(sess)
	if err != nil {
		return sess, nil, err
	}
	var events []logicapi.PluginEvent
	rs.syncCarsToNumRanges()
	if ctx.InactiveRanges != nil {
		rs.applyInactiveList(ctx.InactiveRanges)
	}
	car := rs.Cars[strconv.Itoa(ctx.RangeNum)]
	if car == nil || !car.Active {
		return sess, nil, nil
	}
	if ctx.Live.ShooterName != "" {
		car.ShooterName = ctx.Live.ShooterName
	}
	if ctx.Live.Discipline != "" {
		car.Discipline = ctx.Live.Discipline
	}
	if ctx.Live.TotalShotsToFire > 0 {
		car.TotalShots = ctx.Live.TotalShotsToFire
	}

	// Warmup tracking / ready. First competition shot opens the field so
	// remaining active lanes count as no-warmup too.
	discard, openNow := gameutil.WarmupDiscard(rs.FieldOpen, gameutil.IsWarmupShot(ctx.Live.IsWarmup, ctx.Shot.IsWarmup))
	if discard {
		car.WasWarmup = true
		return marshalWithEvents(rs, nil)
	}
	if openNow {
		rs.openCompetitionField()
		if ctx.Replay {
			n := car.TotalShots
			if n <= 0 {
				n = 60
			}
			for _, c := range rs.Cars {
				if c != nil && c.Active && c.TotalShots <= 0 {
					c.TotalShots = n
				}
			}
		}
		events = append(events, logicapi.PluginEvent{Type: "ready", Data: map[string]any{"rangeNum": ctx.RangeNum}})
		if auto, reason := rs.canAutoStart(); auto {
			evs := rs.forceStart(ctx.Now)
			events = append(events, evs...)
		} else if reason != "" {
			rs.StartBlockedReason = reason
		}
	}

	if rs.Phase != PhaseRacing {
		return marshalWithEvents(rs, events)
	}
	if car.Status == StatusCrashed || car.Status == StatusFinished {
		return marshalWithEvents(rs, events)
	}

	// Stint pit (every 10th). Field events convert the next budgeted shot into
	// a pit — never an extra shot, because the range hard-stops at TotalShots.
	stintSize := gameutil.CfgInt(rs.Config, "stintSize", 10)
	nextShotNum := car.ShotsFired + 1
	isStintPit := stintSize > 0 && nextShotNum%stintSize == 0
	fieldPit := rs.ActiveFieldEvent != nil &&
		rs.ActiveFieldEvent.Targets[ctx.RangeNum] &&
		!rs.ActiveFieldEvent.Cleared[ctx.RangeNum]

	if !rs.GridSet {
		evs := rs.applyGridShot(car, ctx)
		events = append(events, evs...)
		return marshalWithEvents(rs, events)
	}

	// Round membership: lagging cars may catch up, but must not yank the
	// whole field back to an earlier section marker.
	expected := car.ShotsFired + 1
	snapTo := expected
	if rs.GridSet && expected < rs.CurrentRound {
		// Late catch-up shot — park the field at the current shared round.
		snapTo = rs.CurrentRound
	}

	if rs.RoundOpenedAt == nil {
		t := ctx.Now
		rs.RoundOpenedAt = &t
		// Prefer the shared pit cue armed when the round opened for everyone.
		// Only fall back to cue-on-first-shot if arming was missed.
		if isStintPit && !fieldPit && rs.PitCueAt == nil {
			events = append(events, rs.armPitRound(t)...)
		}
	}

	// Mark before applying pace so trySectionPass / resolveRoundPasses see this
	// round's result instead of comparing against a stale LastSpeed.
	car.ShotThisRound = true
	car.SkippedConsecutive = 0

	if fieldPit {
		// puncture → one car; oil_leak → all racing cars. Counts as this round's shot.
		evs := rs.applyPitShot(car, ctx, true)
		events = append(events, evs...)
		rs.ActiveFieldEvent.Cleared[ctx.RangeNum] = true
		car.PendingPit = false
		if rs.allFieldCleared() {
			rs.ActiveFieldEvent = nil
			if !rs.isPitRound(rs.CurrentRound) {
				rs.PitCueAt = nil
			}
		}
	} else if isStintPit {
		evs := rs.applyPitShot(car, ctx, false)
		events = append(events, evs...)
	} else {
		evs := rs.applyPowerShot(car, ctx)
		events = append(events, evs...)
	}

	car.ShotsFired++
	// Re-resolve section passes now that this car's pace is known, so a
	// trailing car that already shot can still overtake once the car ahead fires.
	section := rs.sectionOfShot(snapTo)
	rs.resolveRoundPasses(section)
	rs.snapFieldToSection(snapTo)
	if car.TotalShots > 0 && car.ShotsFired >= car.TotalShots {
		car.Status = StatusFinished
		events = append(events, logicapi.PluginEvent{Type: "finished", Data: map[string]any{"rangeNum": car.RangeNum}})
	}

	rs.recomputePositions()
	rs.refreshPlaceReasons()
	events = append(events, rs.maybeAdvanceRound(ctx.Now)...)
	rs.maybeFinish()
	if !ctx.Replay {
		rs.maybeRandomFieldEvent(ctx.Now, &events)
	}

	return marshalWithEvents(rs, events)
}

func (l *Logic) Tick(sess logicapi.SessionState, now time.Time) (logicapi.SessionState, []logicapi.PluginEvent, bool, error) {
	rs, err := unmarshalState(sess)
	if err != nil {
		return sess, nil, false, err
	}
	if rs.Phase != PhaseRacing {
		return sess, nil, false, nil
	}
	var events []logicapi.PluginEvent
	changed := false

	// Field event timeout — only targeted cars are penalized.
	if rs.ActiveFieldEvent != nil {
		win := time.Duration(rs.ActiveFieldEvent.WindowMs) * time.Millisecond
		if now.After(rs.ActiveFieldEvent.CueAt.Add(win)) {
			for rangeNum := range rs.ActiveFieldEvent.Targets {
				car := rs.Cars[strconv.Itoa(rangeNum)]
				if car == nil || car.Status == StatusCrashed || car.Status == StatusFinished {
					continue
				}
				if !rs.ActiveFieldEvent.Cleared[rangeNum] {
					car.Progress = math.Max(0, car.Progress-0.03)
					car.SkippedConsecutive++
					setCarNote(car, "pit_fail", fmt.Sprintf("Feld-Event verpasst (%s)", fieldTypeLabel(rs.ActiveFieldEvent.Type)))
					if car.SkippedConsecutive >= gameutil.CfgInt(rs.Config, "skippedRoundsToCrash", 2) {
						car.Status = StatusCrashed
						events = append(events, logicapi.PluginEvent{Type: "crash", Data: map[string]any{"rangeNum": car.RangeNum, "reason": "field_event"}})
					}
					changed = true
				}
			}
			rs.ActiveFieldEvent = nil
			// Keep stint pit cue if this is still a pit round; only clear the
			// field-event overlay. Clearing PitCueAt here made late pit shots
			// look like instant reactions (cue = now).
			if !rs.isPitRound(rs.CurrentRound) {
				rs.PitCueAt = nil
			}
			changed = true
		}
	}

	if rs.ActiveFieldEvent == nil {
		if deadline, ok := rs.roundSkipDeadline(); ok && (now.After(deadline) || now.Equal(deadline)) {
			for _, car := range rs.Cars {
				if car == nil || !car.Active || car.Status == StatusCrashed || car.Status == StatusFinished {
					continue
				}
				if car.Status != StatusRacing {
					continue
				}
				if !car.ShotThisRound {
					car.SkippedConsecutive++
					changed = true
					events = append(events, logicapi.PluginEvent{Type: "round_skip", Data: map[string]any{
						"rangeNum": car.RangeNum, "round": rs.CurrentRound, "skipped": car.SkippedConsecutive,
					}})
					if car.SkippedConsecutive >= gameutil.CfgInt(rs.Config, "skippedRoundsToCrash", 2) {
						car.Status = StatusCrashed
						events = append(events, logicapi.PluginEvent{Type: "crash", Data: map[string]any{"rangeNum": car.RangeNum, "reason": "skipped_rounds"}})
					}
				}
			}
			rs.CurrentRound++
			rs.RoundOpenedAt = nil
			rs.PitCueAt = nil
			for _, car := range rs.Cars {
				car.ShotThisRound = false
			}
			changed = true
			events = append(events, logicapi.PluginEvent{Type: "round_closed", Data: map[string]any{"nextRound": rs.CurrentRound}})
			events = append(events, rs.armPitRoundIfNeeded(now)...)
			rs.maybeFinish()
		}
	}

	if !changed {
		return sess, nil, false, nil
	}
	rs.recomputePositions()
	rs.refreshPlaceReasons()
	out, err := marshalState(rs)
	return out, events, true, err
}

func (l *Logic) Control(sess logicapi.SessionState, action string, params map[string]any) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	rs, err := unmarshalState(sess)
	if err != nil {
		return sess, nil, err
	}
	now := time.Now()
	if s, ok := params["now"].(string); ok {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			now = t
		}
	}
	var events []logicapi.PluginEvent

	switch action {
	case "sync_live":
		rs.applyLive(params)
		if rs.Phase == PhaseWarmup || rs.Phase == PhaseArming {
			if auto, reason := rs.canAutoStart(); auto {
				events = append(events, rs.forceStart(now)...)
			} else {
				rs.StartBlockedReason = reason
			}
		}
	case "start":
		rs.applyLive(params)
		if ok, reason := rs.startGate(); !ok {
			rs.StartBlockedReason = reason
			return marshalWithEvents(rs, nil)
		}
		events = append(events, rs.forceStart(now)...)
	case "reset":
		num := rs.NumRanges
		cfg := rs.Config
		cfg["numRanges"] = num
		fresh, err := l.Init(cfg)
		if err != nil {
			return sess, nil, err
		}
		return fresh, []logicapi.PluginEvent{{Type: "reset"}}, nil
	case "field_event":
		if rs.Phase != PhaseRacing {
			return sess, nil, fmt.Errorf("race not running")
		}
		typ := "puncture"
		if t, ok := params["type"].(string); ok && t != "" {
			typ = t
		}
		target := 0
		if v, ok := params["rangeNum"]; ok {
			target = int(gameutil.ToFloat(v, 0))
		}
		events = append(events, rs.openFieldEvent(typ, now, target)...)
	default:
		return sess, nil, fmt.Errorf("unknown action %q", action)
	}
	return marshalWithEvents(rs, events)
}

func (rs *RaceState) applyLive(params map[string]any) {
	if n := gameutil.CfgInt(params, "numRanges", 0); n > 0 {
		rs.NumRanges = n
		rs.syncCarsToNumRanges()
	}
	rs.applyMembership(params)
	live, _ := params["live"].(map[string]any)
	if live == nil {
		return
	}
	for k, v := range live {
		car := rs.Cars[k]
		if car == nil {
			continue
		}
		m, _ := v.(map[string]any)
		if m == nil {
			continue
		}
		if n := gameutil.CfgInt(m, "totalShotsToFire", 0); n > 0 {
			car.TotalShots = n
		}
		if d, ok := m["discipline"].(string); ok {
			car.Discipline = d
		}
		if name, ok := m["shooterName"].(string); ok {
			car.ShooterName = name
		}
		warmup, _ := m["isWarmup"].(bool)
		if !rs.FieldOpen {
			if car.WasWarmup && !warmup {
				car.WasWarmup = false
				car.Ready = true
				if car.Status == StatusActive {
					car.Status = StatusReady
				}
				if rs.Phase == PhaseWarmup {
					rs.Phase = PhaseArming
				}
			}
			if warmup {
				car.WasWarmup = true
			}
		}
		car.Active = gameutil.LiveActive(m, car.Active)
	}
}

func (rs *RaceState) applyMembership(params map[string]any) {
	skip, ok := gameutil.InactiveSetFromParams(params)
	if !ok {
		return
	}
	rs.applyInactiveListFromSet(skip)
}

func (rs *RaceState) applyInactiveList(nums []int) {
	rs.applyInactiveListFromSet(gameutil.IntSet(nums))
}

func (rs *RaceState) applyInactiveListFromSet(skip map[int]bool) {
	list := make([]int, 0, len(skip))
	for n := range skip {
		list = append(list, n)
	}
	sort.Ints(list)
	rs.InactiveRanges = list
	if rs.Config != nil {
		rs.Config["inactiveRanges"] = list
	}
	rs.syncCarsToNumRanges()
}

func (rs *RaceState) openCompetitionField() {
	rs.FieldOpen = true
	for _, car := range rs.Cars {
		if car == nil || !car.Active {
			continue
		}
		car.WasWarmup = false
		car.Ready = true
		if car.Status == StatusActive {
			car.Status = StatusReady
		}
	}
	if rs.Phase == PhaseWarmup {
		rs.Phase = PhaseArming
	}
}

// syncCarsToNumRanges adds missing cars and drops extras so the field
// always matches the configured lane count (avoids leftover cars 7–12
// after shrinking from a larger setup).
func (rs *RaceState) syncCarsToNumRanges() {
	if rs.NumRanges < 1 {
		rs.NumRanges = 1
	}
	if rs.Cars == nil {
		rs.Cars = map[string]*CarState{}
	}
	handicaps := map[string]any{}
	if rs.Config != nil {
		if h, ok := rs.Config["handicaps"].(map[string]any); ok {
			handicaps = h
		}
	}
	for i := 1; i <= rs.NumRanges; i++ {
		k := strconv.Itoa(i)
		if rs.Cars[k] != nil {
			continue
		}
		hc := 1.0
		if v, ok := handicaps[k]; ok {
			hc = gameutil.ToFloat(v, 1.0)
		}
		rs.Cars[k] = &CarState{
			RangeNum:  i,
			Status:    StatusActive,
			Handicap:  hc,
			Color:     defaultColors[(i-1)%len(defaultColors)],
			WasWarmup: true,
			Active:    true,
		}
	}
	skip := gameutil.IntSet(rs.InactiveRanges)
	for i := 1; i <= rs.NumRanges; i++ {
		if c := rs.Cars[strconv.Itoa(i)]; c != nil {
			c.Active = !skip[i]
		}
	}
	for k, c := range rs.Cars {
		if c == nil || c.RangeNum < 1 || c.RangeNum > rs.NumRanges {
			delete(rs.Cars, k)
		}
	}
	// Keep a visible single-file formation whenever everyone is still bunched
	// (warmup / before the first scoring shot).
	allParked := true
	for _, c := range rs.Cars {
		if c.Status == StatusCrashed {
			continue
		}
		if c.Progress > 0.001 || c.ShotsFired > 0 {
			allParked = false
			break
		}
	}
	if allParked {
		rs.formStartingGrid()
	}
}

func (rs *RaceState) startGate() (bool, string) {
	requireEqual := gameutil.CfgBool(rs.Config, "requireEqualShotTotals", true)
	var total int
	first := true
	readyCount := 0
	for i := 1; i <= rs.NumRanges; i++ {
		car := rs.Cars[strconv.Itoa(i)]
		if car == nil || !car.Active {
			continue
		}
		if car.TotalShots <= 0 {
			return false, fmt.Sprintf("Bahn %d: Disziplin/Schusszahl fehlt (OpticScore Programm setzen)", i)
		}
		if first {
			total = car.TotalShots
			first = false
		} else if requireEqual && car.TotalShots != total {
			return false, fmt.Sprintf("Unterschiedliche Schusszahlen (Bahn %d: %d vs %d)", i, car.TotalShots, total)
		}
		if car.Ready {
			readyCount++
		}
	}
	if first {
		return false, "Keine aktiven Bahnen"
	}
	rs.ShotTotal = total
	return true, ""
}

func (rs *RaceState) canAutoStart() (bool, string) {
	if !gameutil.CfgBool(rs.Config, "autoStartWhenAllReady", true) {
		return false, ""
	}
	ok, reason := rs.startGate()
	if !ok {
		return false, reason
	}
	for i := 1; i <= rs.NumRanges; i++ {
		car := rs.Cars[strconv.Itoa(i)]
		if car == nil || !car.Active {
			continue
		}
		if !car.Ready {
			return false, "Warte auf alle Bahnen (Probe beenden)"
		}
	}
	return true, ""
}

func (rs *RaceState) forceStart(now time.Time) []logicapi.PluginEvent {
	rs.Phase = PhaseRacing
	rs.CurrentRound = 1
	rs.RoundOpenedAt = nil
	rs.GridSet = false
	rs.StartBlockedReason = ""
	ok, _ := rs.startGate()
	_ = ok
	for _, car := range rs.Cars {
		if car == nil || !car.Active || car.Status == StatusCrashed {
			continue
		}
		car.Status = StatusRacing
		car.ShotsFired = 0
		car.SkippedConsecutive = 0
		car.ShotThisRound = false
		car.HighStreak = 0
	}
	rs.formStartingGrid()
	rs.refreshPlaceReasons()
	return []logicapi.PluginEvent{{Type: "race_start", Data: map[string]any{"at": now.UTC().Format(time.RFC3339Nano), "shotTotal": rs.ShotTotal}}}
}

func marshalState(rs *RaceState) (logicapi.SessionState, error) {
	return gameutil.MarshalState(rs)
}

func marshalWithEvents(rs *RaceState, events []logicapi.PluginEvent) (logicapi.SessionState, []logicapi.PluginEvent, error) {
	return gameutil.MarshalWithEvents(rs, events)
}

func unmarshalState(sess logicapi.SessionState) (*RaceState, error) {
	var rs RaceState
	if len(sess) == 0 {
		return nil, fmt.Errorf("empty state")
	}
	if err := json.Unmarshal(sess, &rs); err != nil {
		return nil, err
	}
	if rs.Cars == nil {
		rs.Cars = map[string]*CarState{}
	}
	return &rs, nil
}

var _ logicapi.ExtendedLogic = (*Logic)(nil)
