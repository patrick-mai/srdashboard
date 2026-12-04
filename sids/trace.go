package main

import (
	"encoding/binary"
	"math"
)

type point struct {
	X    float64 `json:"X"`
	Y    float64 `json:"Y"`
	Shot bool    `json:"Shot,omitempty"`
}

type run struct {
	addr uint64
	pts  []point
}

// extractRuns finds smooth float64 (x, y) traces in a little-endian heap dump.
// Coordinates are millimetres. phase 0 and 1 cover the two possible pair alignments.
func extractRuns(base uint64, raw []byte, limit float64, minPoints int) []run {
	count := len(raw) / 8
	if minPoints < 2 || count < minPoints*2 {
		return nil
	}
	vals := make([]float64, count)
	for i := 0; i < count; i++ {
		vals[i] = math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8 : i*8+8]))
	}
	var runs []run
	for _, phase := range []int{0, 1} {
		sub := vals[phase:]
		n := len(sub) / 2
		for i := 0; i < n; {
			if !plausible(sub[i*2], sub[i*2+1], limit) {
				i++
				continue
			}
			j := i + 1
			for j < n && plausible(sub[j*2], sub[j*2+1], limit) {
				j++
			}
			if j-i >= minPoints {
				pts := make([]point, j-i)
				for k := i; k < j; k++ {
					pts[k-i] = point{X: sub[k*2], Y: sub[k*2+1]}
				}
				if smooth(pts) {
					runs = append(runs, run{
						addr: base + uint64((phase+i*2)*8),
						pts:  pts,
					})
				}
			}
			i = j
		}
	}
	return dedupeRuns(runs)
}

func dedupeRuns(runs []run) []run {
	out := make([]run, 0, len(runs))
	for _, r := range runs {
		replaced := false
		for i, o := range out {
			if !overlaps(r, o) {
				continue
			}
			if betterRun(r, o) {
				out[i] = r
			}
			replaced = true
			break
		}
		if !replaced {
			out = append(out, r)
		}
	}
	return out
}

func overlaps(a, b run) bool {
	a1 := a.addr + uint64(len(a.pts))*16
	b1 := b.addr + uint64(len(b.pts))*16
	return a.addr < b1 && b.addr < a1
}

func betterRun(a, b run) bool {
	if len(a.pts) > len(b.pts)+2 {
		return true
	}
	if len(b.pts) > len(a.pts)+2 {
		return false
	}
	sa, sb := meanStep(a.pts), meanStep(b.pts)
	if math.Abs(sa-sb) <= 0.15*math.Max(sb, 0.01) {
		return a.addr < b.addr
	}
	return sa < sb
}

func meanStep(pts []point) float64 {
	if len(pts) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(pts); i++ {
		sum += math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
	}
	return sum / float64(len(pts)-1)
}

func plausible(x, y, limit float64) bool {
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return false
	}
	if math.Abs(x) > limit || math.Abs(y) > limit {
		return false
	}
	return math.Abs(x) > 1e-12 || math.Abs(y) > 1e-12
}

func smooth(pts []point) bool {
	if len(pts) < 2 {
		return false
	}
	var sum, maxStep float64
	var sx, sy, sx2, sy2 float64
	for i, p := range pts {
		sx += p.X
		sy += p.Y
		sx2 += p.X * p.X
		sy2 += p.Y * p.Y
		if i == 0 {
			continue
		}
		d := math.Hypot(p.X-pts[i-1].X, p.Y-pts[i-1].Y)
		sum += d
		if d > maxStep {
			maxStep = d
		}
	}
	n := float64(len(pts))
	mean := sum / float64(len(pts)-1)
	if mean > 3 || maxStep > 15 {
		return false
	}
	vx := sx2/n - (sx/n)*(sx/n)
	vy := sy2/n - (sy/n)*(sy/n)
	if vx < 0 {
		vx = 0
	}
	if vy < 0 {
		vy = 0
	}
	std := math.Sqrt(vx)
	if s := math.Sqrt(vy); s > std {
		std = s
	}
	return std >= 0.3
}

// parseTrack reads one trace that starts at the first byte. Used once the
// address is known, so a quiet hold is kept even when the spread is small.
func parseTrack(raw []byte, limit float64) ([]point, bool) {
	n := len(raw) / 16
	if n < 2 {
		return nil, false
	}
	pts := make([]point, 0, n)
	for i := 0; i < n; i++ {
		x := math.Float64frombits(binary.LittleEndian.Uint64(raw[i*16 : i*16+8]))
		y := math.Float64frombits(binary.LittleEndian.Uint64(raw[i*16+8 : i*16+16]))
		if !plausible(x, y, limit) {
			break
		}
		if len(pts) > 0 {
			d := math.Hypot(x-pts[len(pts)-1].X, y-pts[len(pts)-1].Y)
			if d > 15 {
				break
			}
		}
		pts = append(pts, point{X: x, Y: y})
	}
	if len(pts) < 2 {
		return nil, false
	}
	return pts, true
}

// pickLive chooses the longest run whose end moved between two scans.
func pickLive(prev, next []run) (run, bool) {
	var best run
	found := false
	for _, b := range next {
		if len(b.pts) == 0 || !tailMoved(prev, b) {
			continue
		}
		if !found || len(b.pts) > len(best.pts) {
			best = b
			found = true
		}
	}
	return best, found
}

func tailMoved(prev []run, b run) bool {
	end := b.pts[len(b.pts)-1]
	for _, a := range prev {
		if a.addr != b.addr || len(a.pts) == 0 {
			continue
		}
		tail := a.pts[len(a.pts)-1]
		d := math.Hypot(end.X-tail.X, end.Y-tail.Y)
		if d > 0.01 && d < 30 {
			return true
		}
	}
	return false
}

func longest(runs []run) (run, bool) {
	var best run
	found := false
	for _, r := range runs {
		if !found || len(r.pts) > len(best.pts) {
			best = r
			found = true
		}
	}
	return best, found
}

// decimate keeps about one sample in every keepEvery, always the last point,
// and never more than maxN points.
func decimate(pts []point, keepEvery, maxN int) []point {
	if len(pts) == 0 {
		return nil
	}
	if keepEvery < 1 {
		keepEvery = 1
	}
	out := make([]point, 0, len(pts)/keepEvery+1)
	for i := 0; i < len(pts); i += keepEvery {
		out = append(out, pts[i])
	}
	last := pts[len(pts)-1]
	if out[len(out)-1] != last {
		out = append(out, last)
	}
	if maxN > 1 && len(out) > maxN {
		stride := (len(out) + maxN - 1) / maxN
		if stride < 1 {
			stride = 1
		}
		slim := make([]point, 0, maxN)
		for i := 0; i < len(out); i += stride {
			slim = append(slim, out[i])
		}
		if slim[len(slim)-1] != last {
			slim = append(slim, last)
		}
		out = slim
	}
	return out
}

// follow counts a new trace when the allocation moves or the run shrinks.
type follow struct {
	gen   int
	addr  uint64
	lastN int
	have  bool
}

func (f *follow) observe(addr uint64, n int) int {
	if !f.have || addr != f.addr || (f.lastN > 30 && n+10 < f.lastN) {
		f.gen++
		f.have = true
		f.addr = addr
	}
	f.lastN = n
	return f.gen
}
