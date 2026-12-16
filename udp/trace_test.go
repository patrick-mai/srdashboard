package udp

import (
	"testing"

	"srdashboard/state"
)

func TestIngestTraceDoesNotScore(t *testing.T) {
	st := state.NewLiveState(4)
	var gotRng, gotGen, gotN int
	p := &Pipeline{State: st}
	var gotPhase string
	p.setTraceNotifier(func(rng int, gen int, phase string, points []TracePoint) {
		gotRng, gotGen, gotN, gotPhase = rng, gen, len(points), phase
	})
	n := p.Ingest([]byte(`{"MessageType":"Event","MessageVerb":"Trace","Ranges":2,"Objects":[{"Range":2,"Gen":4,"Points":[{"X":1.5,"Y":-2.25},{"X":0,"Y":0}]}]}`))
	if n != 0 || st.Ranges[2].ShotNumber != 0 {
		t.Fatalf("trace counted as shots: n=%d shotNumber=%d", n, st.Ranges[2].ShotNumber)
	}
	if gotRng != 2 || gotGen != 4 || gotN != 2 || gotPhase != "" {
		t.Fatalf("notifier rng=%d gen=%d n=%d phase=%s", gotRng, gotGen, gotN, gotPhase)
	}
	if p.Ingest([]byte(`{"MessageType":"Event","MessageVerb":"Trace","Objects":[{"Range":1,"Gen":1,"Phase":"calibration"}]}`)) != 0 || gotPhase != "calibration" || gotN != 0 {
		t.Fatalf("calibration prompt phase=%s n=%d", gotPhase, gotN)
	}
	pkt, err := BuildShotPacket(ShotPacketOpts{Range: 2, DecValue: 10.4, Shooter: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Ingest(pkt) != 1 || st.Ranges[2].ShotNumber != 1 {
		t.Fatalf("shot after trace: shotNumber=%d", st.Ranges[2].ShotNumber)
	}
}
