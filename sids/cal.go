package main

import (
	"encoding/json"
	"log"
	"math"
	"net"
	"sync"
)

// aimShift is the dashboard correction in millimetres. It moves only the
// local target window. The UDP points stay raw, so the dashboard does not
// apply the same offset a second time.
var (
	aimMu       sync.Mutex
	aimDX       float64
	aimDY       float64
	aimHave     bool
	aimLoggedDX float64
	aimLoggedDY float64
)

func aimShift() (float64, float64) {
	aimMu.Lock()
	defer aimMu.Unlock()
	return aimDX, aimDY
}

func noteAimCal(x, y float64) {
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return
	}
	aimMu.Lock()
	same := aimHave && x == aimLoggedDX && y == aimLoggedDY
	aimDX, aimDY, aimHave = x, y, true
	if !same {
		aimLoggedDX, aimLoggedDY = x, y
	}
	aimMu.Unlock()
	if same {
		return
	}
	log.Printf("Korrektur %.2f %.2f mm", x, y)
	traceLog.printf("korrektur %.3f %.3f", x, y)
}

func parseAimCal(b []byte) (float64, float64, bool) {
	var msg struct {
		MessageVerb string  `json:"MessageVerb"`
		X           float64 `json:"X"`
		Y           float64 `json:"Y"`
	}
	if json.Unmarshal(b, &msg) != nil || msg.MessageVerb != "Cal" {
		return 0, 0, false
	}
	if math.IsNaN(msg.X) || math.IsNaN(msg.Y) || math.IsInf(msg.X, 0) || math.IsInf(msg.Y, 0) {
		return 0, 0, false
	}
	return msg.X, msg.Y, true
}

func readAimCal(c net.Conn) {
	buf := make([]byte, 2048)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return
		}
		if x, y, ok := parseAimCal(buf[:n]); ok {
			noteAimCal(x, y)
		}
	}
}

func shiftAimCal(pts []point) {
	if len(pts) == 0 {
		return
	}
	dx, dy := aimShift()
	if dx == 0 && dy == 0 {
		return
	}
	for i := range pts {
		pts[i].X += dx
		pts[i].Y += dy
	}
}
