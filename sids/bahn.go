package main

import "math"

const (
	bahnMove = 0.4  // millimetres; a new aim has to travel this far before it replaces the scored one
	bahnJoin = 15   // a short gap closer than this is still the same aim
	bahnSame = 0.02 // repeated samples of one coordinate
)

// bahnTrack is the aim currently sent to the dashboard.
// After a shot, a following sample that never moves stays in hold
// and does not wipe the scored trace.
type bahnTrack struct {
	pts  []point
	hold []point
	shot bool
}

func (b *bahnTrack) push(sample []point, gap bool) bool {
	if len(sample) == 0 {
		return false
	}
	if len(b.hold) > 0 {
		b.hold = appendFresh(b.hold, sample)
		if spread(b.hold) < bahnMove {
			return false
		}
		b.pts = append([]point(nil), b.hold...)
		b.hold = nil
		b.shot = false
		return true
	}
	if len(b.pts) == 0 {
		b.pts = appendFresh(b.pts, sample)
		return false
	}
	end := b.pts[len(b.pts)-1]
	far := math.Hypot(sample[0].X-end.X, sample[0].Y-end.Y) > bahnJoin
	if gap && (far || b.shot) {
		b.hold = appendFresh(nil, sample)
		if spread(b.hold) < bahnMove {
			return false
		}
		b.pts = append([]point(nil), b.hold...)
		b.hold = nil
		b.shot = false
		return true
	}
	b.pts = appendFresh(b.pts, sample)
	return false
}

func appendFresh(dst, sample []point) []point {
	for _, p := range sample {
		if len(dst) > 0 && math.Hypot(p.X-dst[len(dst)-1].X, p.Y-dst[len(dst)-1].Y) < bahnSame {
			continue
		}
		dst = append(dst, p)
	}
	return dst
}

func spread(pts []point) float64 {
	if len(pts) == 0 {
		return 0
	}
	var max float64
	o := pts[0]
	for _, p := range pts[1:] {
		d := math.Hypot(p.X-o.X, p.Y-o.Y)
		if d > max {
			max = d
		}
	}
	return max
}
