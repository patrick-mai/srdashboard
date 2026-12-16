package main

import (
	"srdashboard/api"
	"srdashboard/host/rangestate"
	"srdashboard/state"
	"srdashboard/udp"
)

func attachLane(l *udp.Listener, st *state.LiveState, ps *rangestate.Manager, hub *api.Hub) {
	l.SetLaneNotifier(func(rng int) {
		rs, ok := st.RangeSnapshot(rng)
		if !ok || ps.InReplay() {
			return
		}
		if rs.IsWarmup {
			ps.SyncLiveReady()
		} else {
			ps.SyncLiveReadyIfArming()
		}
		hub.BroadcastRange(rng, map[string]any{
			"type":  "live",
			"range": rs,
		})
	})
}
