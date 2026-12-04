package udp

import (
	"fmt"
	"testing"

	"srdashboard/state"
)

func TestIngestLogDoesNotScore(t *testing.T) {
	st := state.NewLiveState(4)
	p := &Pipeline{State: st}
	var traces int
	p.setTraceNotifier(func(int, int, string, []TracePoint) { traces++ })
	var got []string
	p.setLogNotifier(func(stand, seq, part, parts int, text string) {
		got = append(got, fmt.Sprintf("%d %d %d/%d %s", stand, seq, part, parts, text))
	})
	raw := []byte(`{"MessageType":"Event","MessageVerb":"Log","Stand":2,"Seq":7,"Part":1,"Parts":2,"Text":"hello"}`)
	if n := p.Ingest(raw); n != 0 || st.Ranges[2].ShotNumber != 0 {
		t.Fatalf("log counted as shots: n=%d shotNumber=%d", n, st.Ranges[2].ShotNumber)
	}
	if traces != 0 {
		t.Fatalf("log invoked trace notifier %d times", traces)
	}
	if len(got) != 1 || got[0] != "2 7 1/2 hello" {
		t.Fatalf("notifier %#v", got)
	}
	for _, bad := range []string{
		`{"MessageType":"Event","MessageVerb":"Log"}`,
		`{"MessageType":"Event","MessageVerb":"Log","Stand":0,"Seq":1,"Text":"x"}`,
		`{"MessageType":"Event","MessageVerb":"Log","Stand":1,"Seq":1,"Part":2,"Parts":1,"Text":"x"}`,
		`not-json`,
	} {
		if n := p.Ingest([]byte(bad)); n != 0 {
			t.Fatalf("malformed %q counted as %d shots", bad, n)
		}
	}
	if len(got) != 1 {
		t.Fatalf("malformed log invoked notifier: %#v", got)
	}
	pkt, err := BuildShotPacket(ShotPacketOpts{Range: 2, DecValue: 9.8})
	if err != nil {
		t.Fatal(err)
	}
	if p.Ingest(pkt) != 1 || st.Ranges[2].ShotNumber != 1 {
		t.Fatalf("shot after log: shotNumber=%d", st.Ranges[2].ShotNumber)
	}
}

func TestIngestLaneBeforeShot(t *testing.T) {
	st := state.NewLiveState(4)
	got := 0
	p := &Pipeline{State: st}
	p.setLaneNotifier(func(rng int) { got = rng })
	n := p.Ingest([]byte(`{"MessageType":"Event","MessageVerb":"Lane","Objects":[{"Range":4,"IsWarmup":true,"DiscType":"LG","MenuItem":{"MenuItemName":"LG 30 Schuss Auflage"},"Shooter":{"Firstname":"Anna","Lastname":"Müller","Club":{"Name":"SV Adler"}}}]}`))
	if n != 0 {
		t.Fatalf("lane datagram counted as %d shots", n)
	}
	if got != 4 {
		t.Fatalf("notifier range = %d", got)
	}
	rs, ok := st.RangeSnapshot(4)
	if !ok || rs.ShooterName != "Anna Müller" || rs.ClubName != "SV Adler" || rs.Discipline != "LG 30 Schuss Auflage" || rs.TotalShotsToFire != 30 || !rs.IsWarmup || rs.ShotNumber != 0 {
		t.Fatalf("lane %#v", rs)
	}
	got = 0
	if p.Ingest([]byte(`{"MessageType":"Event","MessageVerb":"Lane","Objects":[{"Range":4,"IsWarmup":true,"DiscType":"LG","MenuItem":{"MenuItemName":"LG 30 Schuss Auflage"},"Shooter":{"Firstname":"Anna","Lastname":"Müller","Club":{"Name":"SV Adler"}}}]}`)) != 0 || got != 0 {
		t.Fatal("repeat lane datagram should be a no-op")
	}
}
