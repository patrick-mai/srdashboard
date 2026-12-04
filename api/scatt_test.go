package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"srdashboard/scattfile"
	"srdashboard/state"
)

func TestScattPostAttachesAndGetReturnsBytes(t *testing.T) {
	dir := t.TempDir()
	ls := state.NewLiveState(1)
	when := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	ls.ApplyShotAt(1, &state.ShotPayload{
		X: 4, Y: -2, Distance: 4.5, DecValue: 10.2, FullValue: 10,
	}, when, when)
	h := &Handlers{State: ls, ConfigPath: filepath.Join(dir, "config.xml")}

	x := 58.25
	sess := scattfile.Session{
		Kind:       scattfile.KindBasic,
		Range:      1,
		SampleRate: 200,
		StartedMs:  when.UnixMilli(),
		Shots: []scattfile.Shot{{
			BreakIndex: 1628,
			StartedMs:  when.UnixMilli(),
			Gen:        0,
			Points: []scattfile.Point{
				{X: x, Y: -11.78, Index: 0, TMs: when.UnixMilli()},
				{X: 58.12, Y: -11.77, Index: 1, TMs: when.Add(5 * time.Millisecond).UnixMilli()},
			},
		}},
	}
	body, err := scattfile.Marshal(sess)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/scatt?range=1&name=probe.scatt-basic", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.Scatt(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("post %d %s", rec.Code, rec.Body.String())
	}
	snap, _ := ls.RangeSnapshot(1)
	if len(snap.Shots) != 1 || len(snap.Shots[0].AimTrace) != 2 || snap.Shots[0].AimTrace[0].X != x {
		t.Fatalf("aim %+v", snap.Shots[0].AimTrace)
	}

	get := httptest.NewRequest(http.MethodGet, "/api/scatt?range=1", nil)
	got := httptest.NewRecorder()
	h.Scatt(got, get)
	if got.Code != http.StatusOK {
		t.Fatalf("get %d %s", got.Code, got.Body.String())
	}
	if !bytes.Equal(got.Body.Bytes(), body) {
		t.Fatalf("bytes differ\n%s", got.Body.Bytes())
	}
}

func TestScattVendorStoredWhole(t *testing.T) {
	dir := t.TempDir()
	h := &Handlers{State: state.NewLiveState(1), ConfigPath: filepath.Join(dir, "config.xml")}
	raw := append([]byte("SQLite format 3\x00"), 0x01, 0x02, 0x03)
	req := httptest.NewRequest(http.MethodPost, "/api/scatt?range=1&name=alt.scatt-expert", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	h.Scatt(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("post %d", rec.Code)
	}
	get := httptest.NewRequest(http.MethodGet, "/api/scatt?range=1", nil)
	got := httptest.NewRecorder()
	h.Scatt(got, get)
	if !bytes.Equal(got.Body.Bytes(), raw) {
		t.Fatalf("got %q", got.Body.Bytes())
	}
}

func TestScattWritesFromLiveAim(t *testing.T) {
	dir := t.TempDir()
	ls := state.NewLiveState(1)
	ls.ApplyTrace(1, 1, []state.AimPoint{{X: 1.5, Y: -2}})
	ls.ApplyShot(1, &state.ShotPayload{X: 2, Y: 3, Distance: 3.6, DecValue: 9.5, FullValue: 9})
	h := &Handlers{State: ls, ConfigPath: filepath.Join(dir, "config.xml")}
	req := httptest.NewRequest(http.MethodGet, "/api/scatt?range=1&kind=expert&fresh=1", nil)
	rec := httptest.NewRecorder()
	h.Scatt(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}
	sess, err := scattfile.Unmarshal(rec.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Kind != scattfile.KindExpert || sess.Kind.Extension() != ".scatt-expert" {
		t.Fatalf("kind %s", sess.Kind)
	}
	if len(sess.Shots) != 1 || sess.Shots[0].Points[0].X != 1.5 || sess.Shots[0].Points[0].Y != -2 {
		t.Fatalf("%+v", sess.Shots)
	}
	if sess.Shots[0].BreachX == nil || *sess.Shots[0].BreachX != 2 {
		t.Fatalf("breach %+v", sess.Shots[0].BreachX)
	}
}
