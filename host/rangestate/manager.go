package rangestate

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"srdashboard/host/loader"
	"srdashboard/host/logicapi"
	"srdashboard/state"
)

type Broadcaster interface {
	BroadcastRange(rangeNum int, payload any)
	BroadcastAll(payload any)
}

// LiveSource provides live range snapshots for display-plugin view models.
type LiveSource interface {
	Snapshot() []state.RangeSnapshot
}

type Manager struct {
	mu             sync.RWMutex
	sessions       map[int]*RangePluginSession
	sharedState    logicapi.SessionState // used when mode=shared
	sharedMode     bool
	plugins        *loader.Manager
	numRanges      int
	inactiveRanges []int
	activeID       string
	broadcast      Broadcaster
	live           LiveSource
	tickStop       chan struct{}
	tickRunning    bool
	replaying      bool
	// kept games survive a plugin switch. backgroundGameID still receives
	// shots and clock ticks while a display plugin is on screen.
	kept             map[string]*keptGame
	backgroundGameID string
}

// keptGame is a game plugin's sessions, parked when another plugin is showing.
type keptGame struct {
	shared      bool
	sharedState logicapi.SessionState
	sessions    map[int]*RangePluginSession
}

func NewManager(numRanges int, pm *loader.Manager, activePluginID string) *Manager {
	s := make(map[int]*RangePluginSession)
	for i := 1; i <= numRanges; i++ {
		s[i] = &RangePluginSession{RangeNum: i, Phase: PhaseIdle}
	}
	return &Manager{
		sessions:  s,
		plugins:   pm,
		numRanges: numRanges,
		activeID:  activePluginID,
	}
}

func (m *Manager) SetBroadcaster(b Broadcaster)  { m.broadcast = b }
func (m *Manager) SetLiveSource(live LiveSource) { m.live = live }

// BeginReplay pauses the shared ticker and suppresses per-shot WebSocket
// notifies so a pasted log can drive game logic without flooding clients.
func (m *Manager) BeginReplay() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.replaying = true
	m.stopTickerLocked()
}

// InReplay is true between BeginReplay and EndReplay.
func (m *Manager) InReplay() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.replaying
}

// EndReplay rebuilds view models, resumes the ticker, and notifies clients once.
func (m *Manager) EndReplay() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.replaying = false
	if m.activeID == "" {
		return
	}
	ap, err := m.plugins.Get(m.activeID)
	if err == nil {
		if ap.Manifest.HasLogic() {
			m.refreshAllViewModelsLocked(ap)
		} else {
			now := time.Now()
			for i := 1; i <= m.numRanges; i++ {
				s := m.sessions[i]
				if s == nil || s.PluginID != m.activeID {
					continue
				}
				s.ViewModel = m.displayViewModelLocked(i, ap)
				s.UpdatedAt = now
			}
		}
		if bg := m.backgroundGameID; bg != "" {
			if gap, gerr := m.plugins.Get(bg); gerr == nil && gap.Manifest.HasLogic() {
				if g := m.kept[bg]; g != nil {
					m.refreshKeptViewModelsLocked(gap, g)
				}
			}
		}
	}
	m.syncTickerLocked()
	m.notifyLocked()
}

// SetNumRanges updates how many lanes the manager tracks and re-inits the
// active plugin so shared games (e.g. autorennen) drop/add cars to match.
func (m *Manager) SetNumRanges(n int) error {
	if n < 1 {
		return fmt.Errorf("numRanges must be >= 1")
	}
	m.mu.Lock()
	if m.numRanges == n {
		m.mu.Unlock()
		return nil
	}
	m.numRanges = n
	active := m.activeID
	bg := m.backgroundGameID
	m.mu.Unlock()
	if active == "" {
		return nil
	}
	if err := m.Activate(active); err != nil {
		return err
	}
	if bg != "" && bg != active {
		return m.reinitParked(bg)
	}
	return nil
}

func (m *Manager) NumRanges() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.numRanges
}

// SetInactiveRanges records side-menu membership and re-syncs the active game
// so only those lanes take part.
func (m *Manager) SetInactiveRanges(nums []int) {
	m.mu.Lock()
	m.inactiveRanges = append([]int(nil), nums...)
	active := m.activeID
	m.mu.Unlock()
	if active != "" {
		m.syncLiveReady(false)
	}
}

func (m *Manager) InactiveRanges() []int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]int(nil), m.inactiveRanges...)
}

func (m *Manager) isInactiveLocked(n int) bool {
	for _, x := range m.inactiveRanges {
		if x == n {
			return true
		}
	}
	return false
}

func (m *Manager) ActivePluginID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeID
}

func (m *Manager) displayViewModelLocked(rangeNum int, ap *loader.ActivePlugin) map[string]any {
	vm := map[string]any{
		"rangeNum": rangeNum,
		"pluginId": ap.Manifest.ID,
		"kind":     ap.Manifest.Kind,
		"mode":     ap.Manifest.Mode,
		"label":    ap.Manifest.Label,
	}
	if m.live != nil {
		for _, rs := range m.live.Snapshot() {
			if rs.RangeNum == rangeNum {
				vm["range"] = rs
				break
			}
		}
	}
	return vm
}

// controlRange picks the per-range session a control applies to.
// Shared games always use range 1, which holds the shared state.
func controlRange(params map[string]any, numRanges int) int {
	n := 1
	if params != nil {
		switch v := params["rangeNum"].(type) {
		case int:
			n = v
		case int64:
			n = int(v)
		case float64:
			n = int(v)
		case json.Number:
			i, err := v.Int64()
			if err == nil {
				n = int(i)
			}
		}
	}
	if n < 1 || n > numRanges {
		return 1
	}
	return n
}

// Control handles master actions: start, reset, field_event.
// Per-range plugins apply the action to params.rangeNum (default 1) and, when
// the logic emits a fanout event, copy that payload into the other ranges.
func (m *Manager) Control(action string, params map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeID == "" {
		return fmt.Errorf("no active plugin")
	}
	ap, err := m.plugins.Get(m.activeID)
	if err != nil {
		return err
	}
	ext, ok := ap.Logic.(logicapi.ExtendedLogic)
	if !ok {
		return fmt.Errorf("plugin does not support control")
	}
	if params == nil {
		params = map[string]any{}
	}
	params["numRanges"] = m.numRanges
	params["inactiveRanges"] = append([]int(nil), m.inactiveRanges...)
	// Attach live totals for start gate
	if _, has := params["live"]; !has {
		params["live"] = m.liveMapLocked()
	} else if live, ok := params["live"].(map[string]any); ok {
		m.stampLiveActiveLocked(live)
	}
	if _, has := params["now"]; !has {
		params["now"] = time.Now().UTC().Format(time.RFC3339Nano)
	}

	rangeNum := 1
	if !m.sharedMode {
		rangeNum = controlRange(params, m.numRanges)
	}
	sess := m.sessions[rangeNum]
	if sess == nil {
		return fmt.Errorf("no session for range %d", rangeNum)
	}
	newState, events, err := ext.Control(m.sessionStateLocked(sess), action, params)
	if err != nil {
		return err
	}
	if m.sharedMode {
		m.applyStateLocked(newState, true)
		m.appendEventsAllLocked(events)
		m.refreshAllViewModelsLocked(ap)
		m.notifyAllSessionsLocked()
		return nil
	}
	s := m.sessions[rangeNum]
	s.State = newState
	s.appendEvents(events)
	s.UpdatedAt = time.Now()
	vm, err := ap.Logic.ViewModel(s.State, rangeNum)
	if err != nil {
		return err
	}
	s.ViewModel = vm
	m.persistConfigFromEvents(m.activeID, events)
	if err := m.applyFanoutLocked(ap, rangeNum, events); err != nil {
		return err
	}
	m.notifyRangeLocked(rangeNum)
	return nil
}

// applyFanoutLocked copies a catalog event into every per-range session
// except the one that already applied the control.
func (m *Manager) applyFanoutLocked(ap *loader.ActivePlugin, origin int, events []logicapi.PluginEvent) error {
	fan, ok := ap.Logic.(logicapi.FanoutLogic)
	if !ok {
		return nil
	}
	var payload map[string]any
	for _, ev := range events {
		if ev.Type == logicapi.EventFanout && ev.Data != nil {
			payload = ev.Data
		}
	}
	if payload == nil {
		return nil
	}
	now := time.Now()
	for i := 1; i <= m.numRanges; i++ {
		if i == origin {
			continue
		}
		s := m.sessions[i]
		if s == nil {
			continue
		}
		st, err := fan.ApplyFanout(s.State, payload)
		if err != nil {
			return err
		}
		s.State = st
		vm, err := ap.Logic.ViewModel(st, i)
		if err != nil {
			return err
		}
		s.ViewModel = vm
		s.UpdatedAt = now
		m.notifyRangeLocked(i)
	}
	return nil
}

// RefreshDisplayViewModels rebuilds display view models from live state (e.g. after live poll).
func (m *Manager) RefreshDisplayViewModels() {
	m.mu.Lock()
	defer m.mu.Unlock()
	ap, err := m.plugins.Get(m.activeID)
	if err != nil || ap.Manifest.HasLogic() {
		return
	}
	for i := 1; i <= m.numRanges; i++ {
		s := m.sessions[i]
		if s == nil || s.PluginID != m.activeID {
			continue
		}
		s.ViewModel = m.displayViewModelLocked(i, ap)
		s.UpdatedAt = time.Now()
	}
}

func (m *Manager) SnapshotAll() ([]SessionSnapshot, ActiveSnapshot) {
	m.mu.RLock()
	n := m.numRanges
	m.mu.RUnlock()
	out := make([]SessionSnapshot, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, m.snapshotRangeInternal(i))
	}
	return out, m.activeSnapshot()
}

func (m *Manager) SnapshotRange(rangeNum int) SessionSnapshot {
	return m.snapshotRangeInternal(rangeNum)
}

func (m *Manager) snapshotRangeInternal(rangeNum int) SessionSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[rangeNum]
	if !ok {
		return SessionSnapshot{RangeNum: rangeNum, Phase: PhaseIdle}
	}
	if ap, err := m.plugins.Get(s.PluginID); err == nil && ap.Manifest.IsDisplay() {
		s.ViewModel = m.displayViewModelLocked(rangeNum, ap)
	}
	snap := s.snapshot()
	if snap.ViewModel != nil {
		cp := make(map[string]any, len(snap.ViewModel)+1)
		for k, v := range snap.ViewModel {
			cp[k] = v
		}
		cp["rangeNum"] = rangeNum
		snap.ViewModel = cp
	}
	s.clearEvents()
	return snap
}

// ActiveSnapshot describes the site-active plugin (replaces old match snapshot).
type ActiveSnapshot struct {
	Active   bool   `json:"active"`
	PluginID string `json:"pluginId,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Label    string `json:"label,omitempty"`
	Mode     string `json:"mode,omitempty"`
}

func (m *Manager) activeSnapshot() ActiveSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeSnapshotUnlocked()
}

func (m *Manager) activeSnapshotUnlocked() ActiveSnapshot {
	if m.activeID == "" {
		return ActiveSnapshot{Active: false}
	}
	snap := ActiveSnapshot{Active: true, PluginID: m.activeID}
	if ap, err := m.plugins.Get(m.activeID); err == nil {
		snap.Kind = ap.Manifest.Kind
		snap.Label = ap.Manifest.Label
		snap.Mode = ap.Manifest.Mode
	}
	return snap
}

// SyncLiveReady marks ranges ready when leaving warmup (called optionally from live path).
func (m *Manager) SyncLiveReady() {
	m.syncLiveReady(false)
}

// SyncLiveReadyIfArming only runs the sync when the shared game is still
// collecting ready signals, so competition shots do not rebuild every view model.
func (m *Manager) SyncLiveReadyIfArming() {
	m.syncLiveReady(true)
}

func (m *Manager) syncLiveReady(onlyIfArming bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeID == "" || m.live == nil {
		return
	}
	ap, err := m.plugins.Get(m.activeID)
	if err != nil {
		return
	}
	if !ap.Manifest.HasLogic() {
		if m.backgroundGameID != "" {
			m.syncKeptLiveLocked(m.backgroundGameID, onlyIfArming)
		}
		return
	}
	if !m.sharedMode {
		return
	}
	if onlyIfArming {
		// Peek shared phase without a full unmarshal when possible.
		phase := sharedPhase(m.sharedState)
		if phase != "" && phase != "warmup_collect" && phase != "arming" {
			return
		}
	}
	ext, ok := ap.Logic.(logicapi.ExtendedLogic)
	if !ok {
		return
	}
	lives := m.liveMapLocked()
	newState, events, err := ext.Control(m.sharedState, "sync_live", map[string]any{
		"live":           lives,
		"numRanges":      m.numRanges,
		"inactiveRanges": append([]int(nil), m.inactiveRanges...),
		"now":            time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return
	}
	m.applyStateLocked(newState, true)
	if m.replaying {
		return
	}
	m.appendEventsAllLocked(events)
	m.refreshAllViewModelsLocked(ap)
	m.notifyAllSessionsLocked()
}

func (m *Manager) syncKeptLiveLocked(id string, onlyIfArming bool) {
	g := m.kept[id]
	if g == nil || !g.shared {
		return
	}
	ap, err := m.plugins.Get(id)
	if err != nil || ap == nil || !ap.Manifest.HasLogic() {
		return
	}
	ext, ok := ap.Logic.(logicapi.ExtendedLogic)
	if !ok {
		return
	}
	if onlyIfArming {
		phase := sharedPhase(g.sharedState)
		if phase != "" && phase != "warmup_collect" && phase != "arming" {
			return
		}
	}
	newState, _, err := ext.Control(g.sharedState, "sync_live", map[string]any{
		"live":           m.liveMapLocked(),
		"numRanges":      m.numRanges,
		"inactiveRanges": append([]int(nil), m.inactiveRanges...),
		"now":            time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return
	}
	g.sharedState = newState
	for _, sess := range g.sessions {
		if sess != nil {
			sess.State = newState
		}
	}
	m.refreshKeptViewModelsLocked(ap, g)
}

func (m *Manager) liveMapLocked() map[string]any {
	inactive := map[int]bool{}
	for _, n := range m.inactiveRanges {
		inactive[n] = true
	}
	lives := map[string]any{}
	for i := 1; i <= m.numRanges; i++ {
		lives[fmt.Sprintf("%d", i)] = map[string]any{"active": !inactive[i]}
	}
	if m.live == nil {
		return lives
	}
	for _, rs := range m.live.Snapshot() {
		k := fmt.Sprintf("%d", rs.RangeNum)
		entry, _ := lives[k].(map[string]any)
		if entry == nil {
			entry = map[string]any{}
			lives[k] = entry
		}
		entry["totalShotsToFire"] = rs.TotalShotsToFire
		entry["discipline"] = rs.Discipline
		entry["discType"] = rs.DiscType
		entry["isWarmup"] = rs.IsWarmup
		entry["shooterName"] = rs.ShooterName
		entry["active"] = !inactive[rs.RangeNum]
	}
	return lives
}

func (m *Manager) stampLiveActiveLocked(live map[string]any) {
	if live == nil {
		return
	}
	inactive := map[int]bool{}
	for _, n := range m.inactiveRanges {
		inactive[n] = true
	}
	for i := 1; i <= m.numRanges; i++ {
		k := fmt.Sprintf("%d", i)
		entry, _ := live[k].(map[string]any)
		if entry == nil {
			live[k] = map[string]any{"active": !inactive[i]}
			continue
		}
		if _, has := entry["active"]; !has {
			entry["active"] = !inactive[i]
		}
	}
}

func sharedPhase(sess logicapi.SessionState) string {
	if len(sess) == 0 {
		return ""
	}
	var peek struct {
		Phase string `json:"phase"`
	}
	if err := json.Unmarshal(sess, &peek); err != nil {
		return ""
	}
	return peek.Phase
}
