package udp

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"srdashboard/state"
)

func TestReplyAimCalReachesTheTraceSender(t *testing.T) {
	st := state.NewLiveState(1)
	l, err := NewListener(0, st, "")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Stop()
	l.SetTraceNotifier(func(rng, gen int, phase string, pts []TracePoint) {
		aim := make([]state.AimPoint, len(pts))
		for i, p := range pts {
			aim[i] = state.AimPoint{X: p.X, Y: p.Y, Shot: p.Shot}
		}
		st.ApplyTrace(rng, gen, aim)
	})
	client, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	raw := []byte(`{"MessageType":"Event","MessageVerb":"Trace","Ranges":3,"Objects":[{"Range":1,"Gen":2,"Phase":"shot","Points":[{"X":0.5,"Y":-22,"Shot":true}]}]}`)
	l.dispatch(raw, client.LocalAddr().(*net.UDPAddr))
	now := time.Now()
	st.ApplyShotAt(1, &state.ShotPayload{X: 400, Y: 0, FullValue: 10, DecValue: 10.5, Distance: 4}, now, now)
	l.ReplyAimCal(st, 1)
	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 512)
	n, _, err := client.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	var msg calMessage
	if err := json.Unmarshal(buf[:n], &msg); err != nil {
		t.Fatal(err)
	}
	if msg.MessageVerb != "Cal" || msg.X != 3.5 || msg.Y != 22 {
		t.Fatalf("cal %+v", msg)
	}
}
