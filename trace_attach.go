package main

import (
	"srdashboard/api"
	"srdashboard/state"
	"srdashboard/udp"
)

func attachTrace(l *udp.Listener, hub *api.Hub, st *state.LiveState) {
	l.SetTraceNotifier(func(rng int, gen int, phase string, pts []udp.TracePoint) {
		aim := make([]state.AimPoint, len(pts))
		wire := make([]map[string]any, len(pts))
		for i, p := range pts {
			aim[i] = state.AimPoint{X: p.X, Y: p.Y, Shot: p.Shot}
			one := map[string]any{"x": p.X, "y": p.Y}
			if p.Shot {
				one["shot"] = true
			}
			wire[i] = one
		}
		if st != nil {
			st.ApplyTrace(rng, gen, aim)
			l.ReplyAimCal(st, rng)
		}
		hub.BroadcastRange(rng, map[string]any{
			"type":   "trace",
			"range":  rng,
			"gen":    gen,
			"phase":  phase,
			"points": wire,
		})
	})
}
