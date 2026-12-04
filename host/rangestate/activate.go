package rangestate

import (
	"fmt"
	"time"

	"srdashboard/config"
	"srdashboard/host/loader"
	"srdashboard/host/logicapi"
)

// Activate binds the given plugin as the site-active plugin on all ranges.
// Switching away from a game parks it. Switching back restores that session
// instead of starting over. Activating the plugin that is already running
// (lane-count change, replay clear) still starts a fresh session.
func (m *Manager) Activate(pluginID string) error {
	ap, err := m.plugins.Get(pluginID)
	if err != nil {
		return fmt.Errorf("plugin %q not loaded: %w", pluginID, err)
	}

	cfg := m.plugins.MergedConfig(pluginID)
	if cfg == nil {
		cfg = map[string]any{}
	}
	now := time.Now()
	shared := ap.Manifest.Mode == loader.ModeShared

	m.mu.Lock()
	defer m.mu.Unlock()
	prevID := m.activeID
	numRanges := m.numRanges
	cfg["numRanges"] = numRanges
	cfg["inactiveRanges"] = append([]int(nil), m.inactiveRanges...)

	leavingGame := false
	if prevID != "" && prevID != pluginID {
		if cur, gerr := m.plugins.Get(prevID); gerr == nil && cur.Manifest.HasLogic() {
			m.stashGameLocked(prevID)
			leavingGame = true
		}
	}

	if pluginID != prevID && ap.Manifest.HasLogic() {
		if g := m.kept[pluginID]; g != nil && len(g.sessions) > 0 {
			m.sessions = g.sessions
			m.sharedMode = g.shared
			m.sharedState = g.sharedState
			m.activeID = pluginID
			m.backgroundGameID = ""
			for _, s := range m.sessions {
				if s != nil {
					s.clearEvents()
				}
			}
			m.refreshAllViewModelsLocked(ap)
			m.syncTickerLocked()
			m.notifyLocked()
			return nil
		}
	}

	// Build every session before touching manager state, so a plugin that
	// fails to initialise partway through leaves the previous plugin running
	// instead of a half-switched mix of old and new sessions.
	var sharedSess logicapi.SessionState
	if ap.Manifest.HasLogic() {
		sharedSess, err = ap.Logic.Init(cfg)
		if err != nil {
			return err
		}
	}

	staged := make(map[int]*RangePluginSession, numRanges)
	for i := 1; i <= numRanges; i++ {
		var sess logicapi.SessionState
		var vm map[string]any
		if ap.Manifest.HasLogic() {
			if shared {
				sess = sharedSess
			} else {
				sess, err = ap.Logic.Init(cfg)
				if err != nil {
					return fmt.Errorf("init range %d: %w", i, err)
				}
			}
			vm, err = ap.Logic.ViewModel(sess, i)
			if err != nil {
				return fmt.Errorf("view model range %d: %w", i, err)
			}
		} else {
			vm = m.displayViewModelLocked(i, ap)
		}
		staged[i] = &RangePluginSession{
			RangeNum:  i,
			PluginID:  pluginID,
			Phase:     PhaseActive,
			Config:    cfg,
			State:     sess,
			ViewModel: vm,
			ShotCount: 0,
			StartedAt: now,
			UpdatedAt: now,
		}
	}

	m.sharedMode = shared
	m.sharedState = sharedSess
	m.sessions = staged
	m.activeID = pluginID
	if ap.Manifest.HasLogic() {
		m.rememberGameLocked(pluginID, shared, sharedSess, staged)
		m.backgroundGameID = ""
	} else if leavingGame {
		m.backgroundGameID = prevID
	}
	m.syncTickerLocked()
	m.notifyLocked()
	return nil
}

// EnsureActive starts the configured active plugin if sessions are idle.
func (m *Manager) EnsureActive() error {
	m.mu.RLock()
	id := m.activeID
	m.mu.RUnlock()
	if id == "" {
		id = "classic-range"
	}
	return m.Activate(id)
}

func (m *Manager) stashGameLocked(id string) {
	if m.sessions == nil {
		return
	}
	if m.kept == nil {
		m.kept = map[string]*keptGame{}
	}
	g := m.kept[id]
	if g == nil {
		g = &keptGame{}
		m.kept[id] = g
	}
	g.shared = m.sharedMode
	g.sharedState = m.sharedState
	g.sessions = m.sessions
}

func (m *Manager) rememberGameLocked(id string, shared bool, sharedState logicapi.SessionState, sessions map[int]*RangePluginSession) {
	if m.kept == nil {
		m.kept = map[string]*keptGame{}
	}
	m.kept[id] = &keptGame{shared: shared, sharedState: sharedState, sessions: sessions}
}

// reinitParked replaces a parked game after the lane count changes.
// The plugin on screen stays as it is.
func (m *Manager) reinitParked(id string) error {
	ap, err := m.plugins.Get(id)
	if err != nil || ap == nil || !ap.Manifest.HasLogic() {
		return err
	}
	cfg := m.plugins.MergedConfig(id)
	if cfg == nil {
		cfg = map[string]any{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg["numRanges"] = m.numRanges
	cfg["inactiveRanges"] = append([]int(nil), m.inactiveRanges...)
	shared := ap.Manifest.Mode == loader.ModeShared
	sharedSess, err := ap.Logic.Init(cfg)
	if err != nil {
		return err
	}
	now := time.Now()
	staged := make(map[int]*RangePluginSession, m.numRanges)
	for i := 1; i <= m.numRanges; i++ {
		sess := sharedSess
		if !shared {
			sess, err = ap.Logic.Init(cfg)
			if err != nil {
				return fmt.Errorf("init range %d: %w", i, err)
			}
		}
		vm, err := ap.Logic.ViewModel(sess, i)
		if err != nil {
			return fmt.Errorf("view model range %d: %w", i, err)
		}
		staged[i] = &RangePluginSession{
			RangeNum: i, PluginID: id, Phase: PhaseActive,
			Config: cfg, State: sess, ViewModel: vm,
			StartedAt: now, UpdatedAt: now,
		}
	}
	m.rememberGameLocked(id, shared, sharedSess, staged)
	return nil
}

// persistConfigFromEvents writes keys from a persist_config event into the
// plugin override file. The live session already has the new value.
func (m *Manager) persistConfigFromEvents(pluginID string, events []logicapi.PluginEvent) {
	if m.plugins == nil || pluginID == "" {
		return
	}
	var patch map[string]any
	for _, ev := range events {
		if ev.Type != "persist_config" || ev.Data == nil {
			continue
		}
		if patch == nil {
			patch = map[string]any{}
		}
		for k, v := range ev.Data {
			patch[k] = v
		}
	}
	if len(patch) == 0 {
		return
	}
	overrides, err := config.LoadPluginConfig(m.plugins.RootDir(), pluginID)
	if err != nil {
		return
	}
	if overrides == nil {
		overrides = map[string]any{}
	}
	for k, v := range patch {
		overrides[k] = v
	}
	_ = config.SavePluginConfig(m.plugins.RootDir(), pluginID, overrides)
}

func (m *Manager) sessionStateLocked(s *RangePluginSession) logicapi.SessionState {
	if m.sharedMode {
		return m.sharedState
	}
	return s.State
}

func (m *Manager) applyStateLocked(newState logicapi.SessionState, shared bool) {
	if shared {
		m.sharedState = newState
		if g := m.kept[m.activeID]; g != nil && g.shared {
			g.sharedState = newState
		}
		for i := 1; i <= m.numRanges; i++ {
			if sess := m.sessions[i]; sess != nil {
				sess.State = newState
			}
		}
		return
	}
}

func (m *Manager) appendEventsAllLocked(events []logicapi.PluginEvent) {
	if len(events) == 0 {
		return
	}
	now := time.Now()
	for i := 1; i <= m.numRanges; i++ {
		if s := m.sessions[i]; s != nil {
			s.appendEvents(events)
			s.UpdatedAt = now
		}
	}
}

func (m *Manager) refreshAllViewModelsLocked(ap *loader.ActivePlugin) {
	now := time.Now()
	for i := 1; i <= m.numRanges; i++ {
		s := m.sessions[i]
		if s == nil || s.PluginID != m.activeID {
			continue
		}
		vm, err := ap.Logic.ViewModel(m.sessionStateLocked(s), i)
		if err != nil {
			continue
		}
		s.ViewModel = vm
		s.UpdatedAt = now
	}
}

func (m *Manager) refreshKeptViewModelsLocked(ap *loader.ActivePlugin, g *keptGame) {
	if ap == nil || g == nil || ap.Logic == nil {
		return
	}
	now := time.Now()
	for i := 1; i <= m.numRanges; i++ {
		s := g.sessions[i]
		if s == nil {
			continue
		}
		st := s.State
		if g.shared {
			st = g.sharedState
		}
		vm, err := ap.Logic.ViewModel(st, i)
		if err != nil {
			continue
		}
		s.ViewModel = vm
		s.UpdatedAt = now
	}
}
