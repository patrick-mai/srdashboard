package rangestate

import (
	"time"

	"srdashboard/host/logicapi"
)

func (m *Manager) stopTickerLocked() {
	if m.tickRunning && m.tickStop != nil {
		close(m.tickStop)
		m.tickRunning = false
		m.tickStop = nil
	}
}

func (m *Manager) startTickerLocked() {
	if m.replaying {
		return
	}
	m.stopTickerLocked()
	stop := make(chan struct{})
	m.tickStop = stop
	m.tickRunning = true
	go m.tickLoop(stop)
}

func (m *Manager) tickLoop(stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			m.Tick(now)
		}
	}
}

func (m *Manager) syncTickerLocked() {
	if m.replaying {
		m.stopTickerLocked()
		return
	}
	need := false
	if m.backgroundGameID != "" {
		if g := m.kept[m.backgroundGameID]; g != nil && g.shared {
			need = true
		}
	} else if m.sharedMode && m.activeID != "" {
		if ap, err := m.plugins.Get(m.activeID); err == nil && ap.Manifest.HasLogic() {
			need = true
		}
	}
	if need {
		if !m.tickRunning {
			m.startTickerLocked()
		}
		return
	}
	m.stopTickerLocked()
}

// Tick advances shared game clocks (round deadlines, field events).
func (m *Manager) Tick(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.replaying || m.activeID == "" {
		return
	}
	if m.backgroundGameID != "" {
		m.tickKeptLocked(m.backgroundGameID, now)
		return
	}
	if !m.sharedMode {
		return
	}
	ap, err := m.plugins.Get(m.activeID)
	if err != nil {
		return
	}
	ext, ok := ap.Logic.(logicapi.ExtendedLogic)
	if !ok {
		return
	}
	newState, events, changed, err := ext.Tick(m.sharedState, now)
	if err != nil || !changed {
		return
	}
	m.applyStateLocked(newState, true)
	m.appendEventsAllLocked(events)
	m.refreshAllViewModelsLocked(ap)
	m.notifyAllSessionsLocked()
}

func (m *Manager) tickKeptLocked(id string, now time.Time) {
	g := m.kept[id]
	if g == nil || !g.shared {
		return
	}
	ap, err := m.plugins.Get(id)
	if err != nil || ap == nil {
		return
	}
	ext, ok := ap.Logic.(logicapi.ExtendedLogic)
	if !ok {
		return
	}
	newState, _, changed, err := ext.Tick(g.sharedState, now)
	if err != nil || !changed {
		return
	}
	g.sharedState = newState
	for _, sess := range g.sessions {
		if sess != nil {
			sess.State = newState
			sess.UpdatedAt = now
		}
	}
	m.refreshKeptViewModelsLocked(ap, g)
}

func (m *Manager) Notify() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notifyLocked()
}

func (m *Manager) notifyLocked() {
	if m.replaying || m.broadcast == nil {
		return
	}
	active := m.activeSnapshotUnlocked()
	m.broadcast.BroadcastAll(map[string]any{"type": "active_plugin", "active": active})
	m.broadcast.BroadcastAll(map[string]any{
		"type":  "match",
		"match": map[string]any{"active": active.Active, "pluginId": active.PluginID},
	})
	for i := 1; i <= m.numRanges; i++ {
		m.notifyRangeLocked(i)
	}
}

func (m *Manager) notifyAllSessionsLocked() {
	if m.sharedMode {
		// One broadcast for the whole field — clients already share state.
		// Prefer range 1's session payload (full race viewModel).
		m.notifyRangeLocked(1)
		if m.broadcast != nil {
			m.broadcast.BroadcastAll(map[string]any{"type": "plugin_race", "pluginId": m.activeID})
		}
		// Drain events on the other range sessions so they do not replay later.
		for i := 2; i <= m.numRanges; i++ {
			if s := m.sessions[i]; s != nil {
				s.clearEvents()
			}
		}
		return
	}
	for i := 1; i <= m.numRanges; i++ {
		m.notifyRangeLocked(i)
	}
}

func (m *Manager) notifyRangeLocked(rangeNum int) {
	s, ok := m.sessions[rangeNum]
	if !ok {
		return
	}
	if m.replaying {
		s.clearEvents()
		return
	}
	if m.broadcast == nil {
		return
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
	msg := map[string]any{"type": "plugin_session", "session": snap}
	if m.sharedMode {
		// Shared games: every client needs every range, and BroadcastAll
		// already covers the range-filtered subscribers.
		m.broadcast.BroadcastAll(msg)
	} else {
		m.broadcast.BroadcastRange(rangeNum, msg)
	}
	// Events are one-shot notifications. Dropping them here keeps the buffer
	// from growing for the whole session and stops WebSocket clients from
	// replaying the same event in every later update.
	s.clearEvents()
}
