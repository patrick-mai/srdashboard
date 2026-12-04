package udp

import (
	"log"
	"math"
	"sync"
)

// TracePoint is one aim sample in millimetres, origin at the target centre.
type TracePoint struct {
	X    float64 `json:"X"`
	Y    float64 `json:"Y"`
	Shot bool    `json:"Shot,omitempty"`
}

// TraceNotifier runs after a Zielweg datagram is accepted. It must not score.
// phase is "calibration" or "shot" when the sender names the aim, otherwise empty.
type TraceNotifier func(rng int, gen int, phase string, points []TracePoint)

var traceNotifiers sync.Map // *Pipeline -> TraceNotifier

func (p *Pipeline) setTraceNotifier(fn TraceNotifier) {
	if p == nil {
		return
	}
	if fn == nil {
		traceNotifiers.Delete(p)
		return
	}
	traceNotifiers.Store(p, fn)
}

func (p *Pipeline) traceNotifier() TraceNotifier {
	if p == nil {
		return nil
	}
	fn, ok := traceNotifiers.Load(p)
	if !ok || fn == nil {
		return nil
	}
	return fn.(TraceNotifier)
}

// SetTraceNotifier registers a callback invoked after a Zielweg datagram is accepted.
func (l *Listener) SetTraceNotifier(fn TraceNotifier) {
	if l == nil {
		return
	}
	l.pipe.setTraceNotifier(fn)
}

type tracePayload struct {
	Range  int          `json:"Range"`
	Gen    int          `json:"Gen"`
	Phase  string       `json:"Phase"`
	Points []TracePoint `json:"Points"`
}

func (p *Pipeline) ingestTraces(msg Message, verbose bool) {
	fn := p.traceNotifier()
	if fn == nil {
		return
	}
	for oi, raw := range msg.Objects {
		var tr tracePayload
		if err := decodeOpticScoreJSON(raw, &tr); err != nil {
			if verbose {
				log.Printf("UDP: failed to parse trace object[%d]: %v", oi, err)
			}
			continue
		}
		rng := tr.Range
		if rng == 0 {
			rng = msg.Ranges
		}
		if rng == 0 {
			rng = 1
		}
		if p.Filter != nil && !p.Filter.AllowShot(rng) {
			continue
		}
		pts := sanitizeTrace(tr.Points)
		if len(pts) == 0 && tr.Phase != "calibration" && tr.Phase != "shot" {
			continue
		}
		fn(rng, tr.Gen, tr.Phase, pts)
	}
}

func sanitizeTrace(pts []TracePoint) []TracePoint {
	if len(pts) > 400 {
		pts = pts[len(pts)-400:]
	}
	out := make([]TracePoint, 0, len(pts))
	for _, pt := range pts {
		if math.IsNaN(pt.X) || math.IsNaN(pt.Y) || math.IsInf(pt.X, 0) || math.IsInf(pt.Y, 0) {
			continue
		}
		if math.Abs(pt.X) > 200 || math.Abs(pt.Y) > 200 {
			continue
		}
		out = append(out, pt)
	}
	return out
}
