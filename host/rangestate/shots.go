package rangestate

import (
	"time"

	"srdashboard/host/loader"
	"srdashboard/host/logicapi"
	"srdashboard/state"
)

func (m *Manager) liveInfo(rangeNum int) logicapi.LiveRangeInfo {
	info := logicapi.LiveRangeInfo{}
	if m.live == nil {
		return info
	}
	for _, rs := range m.live.Snapshot() {
		if rs.RangeNum == rangeNum {
			info.IsWarmup = rs.IsWarmup
			info.TotalShotsToFire = rs.TotalShotsToFire
			info.Discipline = rs.Discipline
			info.DiscType = rs.DiscType
			info.ShooterName = rs.ShooterName
			return info
		}
	}
	return info
}

func (m *Manager) OnShot(rangeNum int, shot state.Shot, shotIndex int) {
	m.mu.Lock()
	s, ok := m.sessions[rangeNum]
	if !ok || s.PluginID == "" || s.Phase == PhaseIdle {
		m.mu.Unlock()
		return
	}
	pluginID := s.PluginID
	shared := m.sharedMode
	m.mu.Unlock()

	ap, err := m.plugins.Get(pluginID)
	if err != nil {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok = m.sessions[rangeNum]
	if !ok || s.PluginID != pluginID {
		return
	}
	if m.isInactiveLocked(rangeNum) {
		return
	}

	if ap.Manifest.HasLogic() {
		now := time.Now()
		if m.replaying {
			if !shot.At.IsZero() {
				now = shot.At
			} else if !shot.ReceivedAt.IsZero() {
				now = shot.ReceivedAt
			}
		}
		live := m.liveInfo(rangeNum)
		if m.replaying && live.TotalShotsToFire <= 0 {
			// Console logs have no OpticScore program length.
			live.TotalShotsToFire = 60
		}
		ctx := logicapi.ShotContext{
			RangeNum:       rangeNum,
			Shot:           shot,
			ShotIndex:      shotIndex,
			Live:           live,
			NumRanges:      m.numRanges,
			InactiveRanges: append([]int(nil), m.inactiveRanges...),
			Now:            now,
			Replay:         m.replaying,
		}
		var newState logicapi.SessionState
		var events []logicapi.PluginEvent
		if ext, ok := ap.Logic.(logicapi.ExtendedLogic); ok {
			newState, events, err = ext.OnShotCtx(m.sessionStateLocked(s), ctx)
		} else {
			newState, events, err = ap.Logic.OnShot(m.sessionStateLocked(s), rangeNum, shot, shotIndex)
		}
		if err != nil {
			return
		}
		if shared {
			m.applyStateLocked(newState, true)
		} else {
			s.State = newState
		}
		s.ShotCount++
		s.UpdatedAt = time.Now()
		if m.replaying {
			return
		}
		m.persistConfigFromEvents(pluginID, events)
		if shared {
			// Shared games broadcast range 1's session to every client
			// (Masterdisplay + all tablets). Events must live on that session, not
			// only on the lane that shot, or stands 2+ stay silent.
			m.appendEventsAllLocked(events)
			m.refreshAllViewModelsLocked(ap)
			m.notifyAllSessionsLocked()
		} else {
			s.appendEvents(events)
			vm, _ := ap.Logic.ViewModel(s.State, rangeNum)
			s.ViewModel = vm
			m.notifyRangeLocked(rangeNum)
		}
		return
	}
	// Display plugin is on screen. Keep scoring the parked game.
	if m.backgroundGameID != "" {
		if bg, berr := m.plugins.Get(m.backgroundGameID); berr == nil {
			m.shotKeptLocked(bg, rangeNum, shot, shotIndex)
		}
	}
	s.ShotCount++
	s.UpdatedAt = time.Now()
	if m.replaying {
		return
	}
	s.ViewModel = m.displayViewModelLocked(rangeNum, ap)
}

func (m *Manager) shotKeptLocked(ap *loader.ActivePlugin, rangeNum int, shot state.Shot, shotIndex int) {
	if ap == nil || !ap.Manifest.HasLogic() {
		return
	}
	g := m.kept[ap.Manifest.ID]
	if g == nil {
		return
	}
	s := g.sessions[rangeNum]
	if s == nil {
		return
	}
	now := time.Now()
	if m.replaying {
		if !shot.At.IsZero() {
			now = shot.At
		} else if !shot.ReceivedAt.IsZero() {
			now = shot.ReceivedAt
		}
	}
	live := m.liveInfo(rangeNum)
	if m.replaying && live.TotalShotsToFire <= 0 {
		live.TotalShotsToFire = 60
	}
	base := s.State
	if g.shared {
		base = g.sharedState
	}
	ctx := logicapi.ShotContext{
		RangeNum:       rangeNum,
		Shot:           shot,
		ShotIndex:      shotIndex,
		Live:           live,
		NumRanges:      m.numRanges,
		InactiveRanges: append([]int(nil), m.inactiveRanges...),
		Now:            now,
		Replay:         m.replaying,
	}
	var newState logicapi.SessionState
	var err error
	if ext, ok := ap.Logic.(logicapi.ExtendedLogic); ok {
		newState, _, err = ext.OnShotCtx(base, ctx)
	} else {
		newState, _, err = ap.Logic.OnShot(base, rangeNum, shot, shotIndex)
	}
	if err != nil {
		return
	}
	if g.shared {
		g.sharedState = newState
		for _, sess := range g.sessions {
			if sess != nil {
				sess.State = newState
			}
		}
	} else {
		s.State = newState
	}
	s.ShotCount++
	s.UpdatedAt = now
	m.refreshKeptViewModelsLocked(ap, g)
}
