package main

import (
	"encoding/hex"

	"srdashboard/scattfile"
)

// fullSample is one sensor sample kept for the training file.
// The live polyline still drops repeats and stops at 2500 points.
const fullAimCap = 120000

type fullSample struct {
	X, Y float64
	TMs  int64
	Raw  []byte
}

type fullAim struct {
	samples []fullSample
	breakAt int
	gen     int
	started int64
}

func newFullAim() fullAim {
	return fullAim{breakAt: -1}
}

func (a *fullAim) append(pts []point, raws [][]byte, shot []bool, tMs int64, gen int) (closed scattfile.Shot, didClose bool) {
	if len(pts) == 0 {
		return scattfile.Shot{}, false
	}
	if len(a.samples) == 0 {
		a.started = tMs
		a.breakAt = -1
	}
	if gen > 0 {
		a.gen = gen
	}
	for i, p := range pts {
		if len(a.samples) >= fullAimCap {
			sh, ok := a.shot()
			*a = newFullAim()
			a.started = tMs
			a.gen = gen
			if ok {
				closed = sh
				didClose = true
			}
		}
		var raw []byte
		if i < len(raws) && len(raws[i]) > 0 {
			raw = append([]byte(nil), raws[i]...)
		}
		a.samples = append(a.samples, fullSample{X: p.X, Y: p.Y, TMs: tMs, Raw: raw})
		if i < len(shot) && shot[i] {
			a.markBreak()
		}
	}
	return closed, didClose
}

func (a *fullAim) markBreak() {
	if len(a.samples) == 0 || a.breakAt >= 0 {
		return
	}
	a.breakAt = len(a.samples) - 1
}

func (a *fullAim) shot() (scattfile.Shot, bool) {
	if len(a.samples) == 0 {
		return scattfile.Shot{}, false
	}
	sh := scattfile.Shot{
		BreakIndex: a.breakAt,
		StartedMs:  a.started,
		Gen:        a.gen,
		Points:     make([]scattfile.Point, len(a.samples)),
	}
	for i, s := range a.samples {
		sh.Points[i] = scattfile.Point{X: s.X, Y: s.Y, Index: i, TMs: s.TMs}
		if len(s.Raw) > 0 {
			sh.Raw = append(sh.Raw, scattfile.Raw{Index: i, Hex: hex.EncodeToString(s.Raw)})
		}
	}
	return sh, true
}

func (a *fullAim) closeInto(dst *[]scattfile.Shot) {
	sh, ok := a.shot()
	*a = newFullAim()
	if ok {
		*dst = append(*dst, sh)
	}
}

func buildScattSession(kind scattfile.Kind, rangeN int, saved []scattfile.Shot, open fullAim) (scattfile.Session, bool) {
	shots := append([]scattfile.Shot(nil), saved...)
	if sh, ok := open.shot(); ok {
		shots = append(shots, sh)
	}
	if len(shots) == 0 || rangeN < 1 {
		return scattfile.Session{}, false
	}
	var all []scattfile.Point
	for _, s := range shots {
		all = append(all, s.Points...)
	}
	return scattfile.Session{
		Kind:       kind,
		Range:      rangeN,
		SampleRate: scattfile.MeasureRate(all),
		StartedMs:  shots[0].StartedMs,
		Shots:      shots,
	}, true
}
