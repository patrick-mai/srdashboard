package udp

import (
	"encoding/json"
	"log"
	"net"
	"time"

	"srdashboard/state"
)

type calMemo struct {
	x, y float64
	at   time.Time
}

type calMessage struct {
	MessageType string  `json:"MessageType"`
	MessageVerb string  `json:"MessageVerb"`
	X           float64 `json:"X"`
	Y           float64 `json:"Y"`
}

func calPacket(x, y float64) []byte {
	b, _ := json.Marshal(calMessage{MessageType: "Event", MessageVerb: "Cal", X: x, Y: y})
	return b
}

func cloneUDP(src *net.UDPAddr) *net.UDPAddr {
	if src == nil {
		return nil
	}
	ip := make(net.IP, len(src.IP))
	copy(ip, src.IP)
	return &net.UDPAddr{IP: ip, Port: src.Port, Zone: src.Zone}
}

// rememberTrace keeps the sender of a Zielweg packet so the correction can
// go back to SIDS. Shot datagrams from OpticScore are left alone.
func (l *Listener) rememberTrace(data []byte, src *net.UDPAddr) {
	if l == nil || src == nil || len(data) == 0 {
		return
	}
	var msg struct {
		MessageVerb string `json:"MessageVerb"`
		Ranges      int    `json:"Ranges"`
		Objects     []struct {
			Range int `json:"Range"`
		} `json:"Objects"`
	}
	if json.Unmarshal(data, &msg) != nil || msg.MessageVerb != "Trace" {
		return
	}
	rng := msg.Ranges
	if len(msg.Objects) > 0 && msg.Objects[0].Range != 0 {
		rng = msg.Objects[0].Range
	}
	if rng == 0 {
		rng = 1
	}
	l.traceMu.Lock()
	if l.traceFrom == nil {
		l.traceFrom = map[int]*net.UDPAddr{}
	}
	l.traceFrom[rng] = cloneUDP(src)
	l.traceMu.Unlock()
}

// ReplyAimCal sends the latest hole-minus-trace offset back to SIDS.
// The same value is repeated at most every two seconds.
func (l *Listener) ReplyAimCal(st *state.LiveState, rng int) {
	if l == nil || st == nil || l.conn == nil {
		return
	}
	dx, dy, ok := st.AimCal(rng)
	if !ok {
		return
	}
	l.traceMu.Lock()
	src := l.traceFrom[rng]
	prev, seen := l.calSent[rng]
	if src == nil || (seen && prev.x == dx && prev.y == dy && time.Since(prev.at) < 2*time.Second) {
		l.traceMu.Unlock()
		return
	}
	dst := *src
	if l.calSent == nil {
		l.calSent = map[int]calMemo{}
	}
	l.calSent[rng] = calMemo{x: dx, y: dy, at: time.Now()}
	changed := !seen || prev.x != dx || prev.y != dy
	l.traceMu.Unlock()
	if _, err := l.conn.WriteToUDP(calPacket(dx, dy), &dst); err != nil {
		log.Printf("UDP cal range %d: %v", rng, err)
		return
	}
	if changed {
		log.Printf("UDP cal range %d: %.2f %.2f mm an %s", rng, dx, dy, dst.String())
	}
}
