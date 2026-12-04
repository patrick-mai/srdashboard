package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"srdashboard/scattfile"
)

// scattShotView is one aim from a Scatt file, in millimetres.
// brk is the stored break index and may lie past the last sample.
type scattShotView struct {
	pts []point
	brk int
}

func (s scattShotView) marker() int {
	if len(s.pts) == 0 {
		return -1
	}
	if s.brk < 0 || s.brk >= len(s.pts) {
		return len(s.pts) - 1
	}
	return s.brk
}

// scattView is a training opened for checking. index is the shot on screen.
type scattView struct {
	path   string
	kind   scattfile.Kind
	rangeN int
	rate   int
	shots  []scattShotView
	index  int
	warn   string
}

func openScattFile(path string) (scattView, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return scattView{}, err
	}
	return viewFromScatt(path, b)
}

func viewFromScatt(path string, b []byte) (scattView, error) {
	sess, err := scattfile.Unmarshal(b)
	if err != nil {
		if errors.Is(err, scattfile.ErrVendorTrace) {
			return scattView{path: path, warn: "SQLite-Datei, Spur nicht lesbar"}, nil
		}
		return scattView{}, err
	}
	v := scattView{
		path:   path,
		kind:   sess.Kind,
		rangeN: sess.Range,
		rate:   sess.SampleRate,
		shots:  make([]scattShotView, len(sess.Shots)),
	}
	for i, sh := range sess.Shots {
		pts := make([]point, len(sh.Points))
		for j, p := range sh.Points {
			// The window draws positive Y upward. In the file the approach
			// from below is stored as positive Y, so the view flips it.
			pts[j] = point{X: p.X, Y: -p.Y}
		}
		v.shots[i] = scattShotView{pts: pts, brk: sh.BreakIndex}
	}
	if len(v.shots) > 0 {
		v.index = len(v.shots) - 1
	}
	return v, nil
}

func (v *scattView) step(d int) {
	if len(v.shots) == 0 {
		return
	}
	n := v.index + d
	if n < 0 || n >= len(v.shots) {
		return
	}
	v.index = n
}

func (v scattView) current() ([]point, int, bool) {
	if v.index < 0 || v.index >= len(v.shots) {
		return nil, -1, false
	}
	sh := v.shots[v.index]
	if len(sh.pts) == 0 {
		return nil, -1, false
	}
	return sh.pts, sh.marker(), true
}

func (v scattView) summary() string {
	name := filepath.Base(v.path)
	if name == "." || name == "" || name == string(filepath.Separator) {
		name = "Scatt-Datei"
	}
	if v.warn != "" && len(v.shots) == 0 {
		return name + "\r\n" + v.warn
	}
	kind := "Basic"
	if v.kind == scattfile.KindExpert {
		kind = "Expert"
	}
	if len(v.shots) == 0 {
		return fmt.Sprintf("%s\r\n%s · Bahn %d · %d Hz · keine Schüsse", name, kind, v.rangeN, v.rate)
	}
	sh := v.shots[v.index]
	n := len(sh.pts)
	line := fmt.Sprintf("%s\r\n%s · Bahn %d · %d Hz · Schuss %d/%d\r\n%d Punkte · Abbruch %d",
		name, kind, v.rangeN, v.rate, v.index+1, len(v.shots), n, sh.brk)
	if n > 0 && (sh.brk < 0 || sh.brk >= n) {
		line += fmt.Sprintf("\r\nAbbruch liegt außerhalb, gezeichnet bei Punkt %d", sh.marker())
	} else if n > 0 {
		p := sh.pts[sh.brk]
		line += fmt.Sprintf("\r\nAbbruch %.2f / %.2f mm", p.X, p.Y)
	}
	return line
}

// finiteAim drops samples that cannot be drawn and keeps the break on a remaining point.
func finiteAim(pts []point, br int) ([]point, int) {
	if len(pts) == 0 {
		return nil, -1
	}
	out := make([]point, 0, len(pts))
	nb := -1
	for i, p := range pts {
		if !finite(p.X) || !finite(p.Y) {
			continue
		}
		if i == br {
			nb = len(out)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, -1
	}
	if nb < 0 {
		nb = len(out) - 1
	}
	return out, nb
}

// decimateKeep thins a trace for the window and always keeps the break sample.
func decimateKeep(pts []point, breakAt, maxN int) ([]point, int) {
	if len(pts) == 0 {
		return nil, -1
	}
	if breakAt < 0 || breakAt >= len(pts) {
		breakAt = len(pts) - 1
	}
	if maxN < 3 {
		maxN = 3
	}
	if len(pts) <= maxN {
		return append([]point(nil), pts...), breakAt
	}
	seen := make([]bool, len(pts))
	idx := make([]int, 0, maxN+3)
	add := func(i int) {
		if i < 0 {
			i = 0
		}
		if i >= len(pts) {
			i = len(pts) - 1
		}
		if seen[i] {
			return
		}
		seen[i] = true
		idx = append(idx, i)
	}
	stride := float64(len(pts)-1) / float64(maxN-1)
	for n := 0; n < maxN; n++ {
		add(int(math.Round(float64(n) * stride)))
	}
	add(0)
	add(breakAt)
	add(len(pts) - 1)
	sort.Ints(idx)
	out := make([]point, len(idx))
	br := 0
	for i, j := range idx {
		out[i] = pts[j]
		if j == breakAt {
			br = i
		}
	}
	return out, br
}

// fitReview is the half-span for a file check. The live view stays inside ±100 mm.
// A stored aim may sit further out, and the window opens far enough to show it.
func fitReview(face faceSpec, pts []point, full bool) float64 {
	half := fitHalf(face, nil, full)
	maxR := 0.0
	for _, p := range pts {
		if !finite(p.X) || !finite(p.Y) {
			continue
		}
		if r := math.Hypot(p.X, p.Y); r > maxR {
			maxR = r
		}
	}
	if maxR+6 > half {
		half = maxR + 6
	}
	if half > 2000 {
		half = 2000
	}
	if half < 1 {
		half = 1
	}
	return half
}
