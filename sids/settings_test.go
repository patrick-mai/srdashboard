package main

import "testing"

func TestSettingsRoundTrip(t *testing.T) {
	path := t.TempDir() + "/sids.json"
	in := appSettings{Out: "10.0.0.8:30169", Range: 3, Hz: 15, Face: "lp", Full: true}
	if err := saveSettings(path, in); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(path)
	if got != in {
		t.Fatalf("got %+v", got)
	}
}

func TestSettingsNormalize(t *testing.T) {
	s := appSettings{Out: "  ", Range: 0, Hz: 40, Face: "x"}
	s.normalize()
	if s.Out != "192.168.0.101:5000" || s.Range != 1 || s.Hz != 20 || s.Face != "lg" {
		t.Fatalf("%+v", s)
	}
	if loadSettings(t.TempDir()+"/missing.json").Hz != 10 {
		t.Fatal("missing file")
	}
}
