package meyton

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"srdashboard/state"
	"srdashboard/udp"
)

func TestDecValueAndDiscipline(t *testing.T) {
	if DecValue(10, 109) != 10.9 {
		t.Fatalf("109 -> %v", DecValue(10, 109))
	}
	if DecValue(9, 0) != 9 {
		t.Fatalf("ring only -> %v", DecValue(9, 0))
	}
	kk := Scheibe{Disziplin: "KK 60 liegend", DisziplinID: 40180060}
	if DiscType(kk) != "KK" || ShotCount(kk.DisziplinID) != 60 {
		t.Fatalf("kk %#v label %q", kk, MenuLabel(kk))
	}
	if MenuLabel(kk) != "KK 60 liegend 60 Schuss" {
		t.Fatalf("label %q", MenuLabel(kk))
	}
	lp := Scheibe{Disziplin: "Luftpistole 40 Schuss", DisziplinID: 12010040}
	if DiscType(lp) != "LP" || MenuLabel(lp) != "Luftpistole 40 Schuss" {
		t.Fatalf("lp %s %q", DiscType(lp), MenuLabel(lp))
	}
	if DiscType(Scheibe{DisziplinID: 40180060}) != "KK" {
		t.Fatal("distance digit")
	}
}

func TestPendingBaselineThenNewShot(t *testing.T) {
	card := Scheibe{
		ID: 7, Stand: 2, First: "Anna", Last: "Müller",
		Disziplin: "Luftgewehr", DisziplinID: 11010040,
		Verein: "SV Adler", Mannschaft: "I",
	}
	old := Treffer{ScheibenID: 7, Stellung: 1, Nr: 1, X: 110, Y: 0, Ring: 10, Ring01: 105}
	e := LoadEngine(Cursor{})
	if got := e.Pending([]Scheibe{card}, []Treffer{old}, false); len(got) != 0 {
		t.Fatalf("baseline sent %d", len(got))
	}
	fresh := Treffer{ScheibenID: 7, Stellung: 1, Nr: 2, X: 80, Y: 20, Ring: 10, Ring01: 106}
	pkts := e.Pending([]Scheibe{card}, []Treffer{old, fresh}, false)
	if len(pkts) != 2 || pkts[0].Kind != "lane" || pkts[1].Kind != "shot" {
		t.Fatalf("want lane+shot, got %#v", kinds(pkts))
	}
	if again := e.Pending([]Scheibe{card}, []Treffer{old, fresh}, false); len(again) != 0 {
		t.Fatalf("resent %d", len(again))
	}

	st := state.NewLiveState(4)
	n := udp.IngestPacket(st, nil, pkts[1].Body)
	if n != 1 {
		t.Fatalf("ingest %d", n)
	}
	rs := mustRange(t, st, 2)
	if rs.ShotNumber != 1 || rs.ShooterName != "Anna Müller" || math.Abs(rs.CurrentValue-10.6) > 0.001 {
		t.Fatalf("display %+v", rs)
	}
	if rs.DiscType != "LG" || rs.TotalShotsToFire != 40 {
		t.Fatalf("program %s %d", rs.DiscType, rs.TotalShotsToFire)
	}
}

func TestProbeBeforeMatchAndTwoDisplays(t *testing.T) {
	card := Scheibe{ID: 3, Stand: 1, First: "Bea", Last: "Kurz", Disziplin: "Luftgewehr 40 Schuss", DisziplinID: 11010040}
	probe := Treffer{ScheibenID: 3, Stellung: 0, Nr: 1, X: 40, Y: 0, Ring: 10, Ring01: 108, At: time.Date(2026, 11, 25, 18, 0, 0, 0, time.Local), Millis: 250}
	match := Treffer{ScheibenID: 3, Stellung: 1, Nr: 1, X: 60, Y: 0, Ring: 10, Ring01: 107}
	e := LoadEngine(Cursor{})
	pkts := e.Pending([]Scheibe{card}, []Treffer{match, probe}, true)
	shots := filterKind(pkts, "shot")
	if len(shots) != 2 {
		t.Fatalf("shots %d", len(shots))
	}
	var first state.ShotPayload
	if err := decodeShot(shots[0].Body, &first); err != nil {
		t.Fatal(err)
	}
	if !first.IsWarmup || first.IsHot {
		t.Fatalf("probe not warmup: %+v", first)
	}
	if first.X != 40 || first.Y != 0 {
		t.Fatalf("coords %d,%d", first.X, first.Y)
	}
	a := state.NewLiveState(2)
	b := state.NewLiveState(2)
	for _, p := range shots {
		if udp.IngestPacket(a, nil, p.Body) != 1 || udp.IngestPacket(b, nil, p.Body) != 1 {
			t.Fatal("display missed a datagram")
		}
	}
	ra := mustRange(t, a, 1)
	rb := mustRange(t, b, 1)
	if ra.ShotNumber != 1 || rb.ShotNumber != 1 {
		t.Fatalf("displays diverged a=%d b=%d", ra.ShotNumber, rb.ShotNumber)
	}
	if math.Abs(ra.CurrentValue-10.7) > 0.001 || math.Abs(rb.CurrentValue-10.7) > 0.001 {
		t.Fatalf("values %v %v", ra.CurrentValue, rb.CurrentValue)
	}
}

func TestEmptyCardSendsLaneOnce(t *testing.T) {
	card := Scheibe{ID: 9, Stand: 4, First: "Cem", Last: "Yilmaz", Disziplin: "LG 30 Schuss Auflage"}
	e := LoadEngine(Cursor{Primed: true})
	pkts := e.Pending([]Scheibe{card}, nil, false)
	if len(pkts) != 1 || pkts[0].Kind != "lane" {
		t.Fatalf("%#v", kinds(pkts))
	}
	if again := e.Pending([]Scheibe{card}, nil, false); len(again) != 0 {
		t.Fatalf("lane resent")
	}
}

func TestCorrectionDoesNotResend(t *testing.T) {
	card := Scheibe{ID: 1, Stand: 1, Disziplin: "Luftgewehr 40 Schuss"}
	shot := Treffer{ScheibenID: 1, Stellung: 1, Nr: 1, X: 50, Y: 0, Ring: 10, Ring01: 107}
	e := LoadEngine(Cursor{})
	_ = e.Pending([]Scheibe{card}, []Treffer{shot}, true)
	shot.X = 80
	pkts := e.Pending([]Scheibe{card}, []Treffer{shot}, false)
	for _, p := range pkts {
		if p.Kind == "shot" {
			t.Fatal("correction was sent as a second shot")
		}
	}
	if len(pkts) != 1 || pkts[0].Kind != "note" {
		t.Fatalf("%#v", kinds(pkts))
	}
}

func TestCursorRoundTrip(t *testing.T) {
	e := LoadEngine(Cursor{})
	card := Scheibe{ID: 4, Stand: 1, Disziplin: "Luftgewehr"}
	_ = e.Pending([]Scheibe{card}, []Treffer{{ScheibenID: 4, Stellung: 1, Nr: 1, X: 10, Y: 0, Ring: 10, Ring01: 109}}, true)
	raw, err := WriteCursor(e.Cursor())
	if err != nil {
		t.Fatal(err)
	}
	c, err := ReadCursor(raw)
	if err != nil {
		t.Fatal(err)
	}
	next := LoadEngine(c)
	if got := next.Pending([]Scheibe{card}, []Treffer{{ScheibenID: 4, Stellung: 1, Nr: 1, X: 10, Y: 0, Ring: 10, Ring01: 109}}, false); len(got) != 0 {
		t.Fatalf("restored cursor resent %d", len(got))
	}
}

func mustRange(t *testing.T, st *state.LiveState, rng int) state.RangeSnapshot {
	t.Helper()
	rs, ok := st.RangeSnapshot(rng)
	if !ok {
		t.Fatalf("range %d missing", rng)
	}
	return rs
}

func kinds(pkts []Packet) []string {
	out := make([]string, len(pkts))
	for i, p := range pkts {
		out[i] = p.Kind
	}
	return out
}

func filterKind(pkts []Packet, kind string) []Packet {
	var out []Packet
	for _, p := range pkts {
		if p.Kind == kind {
			out = append(out, p)
		}
	}
	return out
}

func decodeShot(body []byte, dst *state.ShotPayload) error {
	var msg udp.Message
	if err := json.Unmarshal(body, &msg); err != nil {
		return err
	}
	return json.Unmarshal(msg.Objects[0], dst)
}
