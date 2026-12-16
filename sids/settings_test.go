package main

import "testing"

func TestSettingsRoundTrip(t *testing.T) {
	path := t.TempDir() + "/sids.json"
	in := appSettings{Out: "10.0.0.8:30169", Range: 3, Hz: 15, Face: "lp", Full: true, Sensor: "mxw2", ExpertHost: "192.168.4.1:5001"}
	if err := saveSettings(path, in); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(path)
	if got != in {
		t.Fatalf("got %+v", got)
	}
}

func TestSettingsNormalize(t *testing.T) {
	s := appSettings{Out: "  ", Range: 0, Hz: 40, Face: "x", Sensor: "MX02"}
	s.normalize()
	if s.Out != "192.168.0.101:5000" || s.Range != 1 || s.Hz != 20 || s.Face != "lg" || s.Sensor != "mx02" {
		t.Fatalf("%+v", s)
	}
	def := loadSettings(t.TempDir() + "/missing.json")
	if def.Hz != 10 || def.Sensor != "auto" {
		t.Fatalf("%+v", def)
	}
}
