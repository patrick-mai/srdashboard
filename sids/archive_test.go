package main

import (
	"testing"

	"srdashboard/scattfile"
)

func TestFullAimClosesOnReplace(t *testing.T) {
	a := newFullAim()
	a.append([]point{{X: 1, Y: 2}, {X: 1.5, Y: 2}}, nil, nil, 1000, 1)
	a.append([]point{{X: 3, Y: 4}}, nil, nil, 1010, 1)
	a.markBreak()
	var saved []scattfile.Shot
	a.closeInto(&saved)
	if len(saved) != 1 || saved[0].BreakIndex != 2 || len(saved[0].Points) != 3 {
		t.Fatalf("%+v", saved)
	}
	if saved[0].Points[0].X != 1 || saved[0].Points[2].Y != 4 {
		t.Fatalf("points %+v", saved[0].Points)
	}
	a.append([]point{{X: 9, Y: 9}}, nil, nil, 1020, 2)
	sess, ok := buildScattSession(scattfile.KindBasic, 1, saved, a)
	if !ok || len(sess.Shots) != 2 || sess.Shots[1].Gen != 2 {
		t.Fatalf("%+v ok=%v", sess, ok)
	}
	if sess.SampleRate != 100 {
		t.Fatalf("rate %d", sess.SampleRate)
	}
	if sess.Kind.Extension() != ".scatt-basic" {
		t.Fatal(sess.Kind.Extension())
	}
}
