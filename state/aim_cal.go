package state

import "math"

// AimCal is the latest hole minus the flagged trace sample, in millimetres.
// The next aim on the sensor window uses it so the trace sits on the target.
// A sample more than 100 mm away is ignored.
func (ls *LiveState) AimCal(rng int) (dx, dy float64, ok bool) {
	if ls == nil {
		return 0, 0, false
	}
	ls.mu.RLock()
	defer ls.mu.RUnlock()
	rs := ls.Ranges[rng]
	if rs == nil || len(rs.Shots) == 0 {
		return 0, 0, false
	}
	sh := rs.Shots[len(rs.Shots)-1]
	p, hit := shotSample(sh.AimTrace)
	if !hit && rs.followOpen {
		p, hit = shotSample(rs.liveTrace)
	}
	if !hit {
		return 0, 0, false
	}
	dx = float64(sh.X)/100 - p.X
	dy = float64(sh.Y)/100 - p.Y
	if math.IsNaN(dx) || math.IsNaN(dy) || math.Abs(dx) > 100 || math.Abs(dy) > 100 {
		return 0, 0, false
	}
	return dx, dy, true
}

func shotSample(pts []AimPoint) (AimPoint, bool) {
	for _, p := range pts {
		if p.Shot {
			return p, true
		}
	}
	return AimPoint{}, false
}
