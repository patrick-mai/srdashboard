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
	pts       []point
	hold      []point
	shot      bool
	breakAt   int // index in pts, -1 until the shot sample
	holdBreak int
}

func (b *bahnTrack) push(sample []point, gap bool) bool {
	return b.add(sample, nil, gap)
}

func (b *bahnTrack) add(sample []point, shot []bool, gap bool) bool {
	if len(sample) == 0 {
		return false
	}
	if len(b.hold) > 0 {
		b.hold = appendFreshMarked(b.hold, sample, shot, &b.holdBreak)
		if spread(b.hold) < bahnMove {
			return false
		}
		b.pts = append([]point(nil), b.hold...)
		b.breakAt = b.holdBreak
		b.hold = nil
		b.holdBreak = -1
		b.shot = false
		return true
	}
	if len(b.pts) == 0 {
		b.breakAt = -1
		b.pts = appendFreshMarked(b.pts, sample, shot, &b.breakAt)
		return false
	}
	end := b.pts[len(b.pts)-1]
	far := math.Hypot(sample[0].X-end.X, sample[0].Y-end.Y) > bahnJoin
	if gap && (far || b.shot) {
		b.holdBreak = -1
		b.hold = appendFreshMarked(nil, sample, shot, &b.holdBreak)
		if spread(b.hold) < bahnMove {
			return false
		}
		b.pts = append([]point(nil), b.hold...)
		b.breakAt = b.holdBreak
		b.hold = nil
		b.holdBreak = -1
		b.shot = false
		return true
	}
	b.pts = appendFreshMarked(b.pts, sample, shot, &b.breakAt)
	return false
}

func appendFreshMarked(dst, sample []point, shot []bool, breakAt *int) []point {
	for i, p := range sample {
		mark := i < len(shot) && shot[i]
		if len(dst) > 0 && math.Hypot(p.X-dst[len(dst)-1].X, p.Y-dst[len(dst)-1].Y) < bahnSame {
			if mark && breakAt != nil && *breakAt < 0 {
				*breakAt = len(dst) - 1
			}
			continue
		}
		dst = append(dst, p)
		if mark && breakAt != nil && *breakAt < 0 {
			*breakAt = len(dst) - 1
		}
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
