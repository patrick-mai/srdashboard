package main

import "testing"

func TestParseAimCal(t *testing.T) {
	x, y, ok := parseAimCal([]byte(`{"MessageType":"Event","MessageVerb":"Cal","X":3.6,"Y":22}`))
	if !ok || x != 3.6 || y != 22 {
		t.Fatalf("%v %v %v", x, y, ok)
	}
	if _, _, ok := parseAimCal([]byte(`{"MessageVerb":"Trace","X":1,"Y":2}`)); ok {
		t.Fatal("trace packet taken as a correction")
	}
}
