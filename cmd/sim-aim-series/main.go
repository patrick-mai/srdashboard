// sim-aim-series streams five distinct aim paths, then a Messrahmen shot, then
 // follow-through. The path does not end on the hole — the dashboard pins it.
//
//	go run ./cmd/sim-aim-series
//	go run ./cmd/sim-aim-series -range 1 -port 5000
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"time"

	"srdashboard/udp"
)

type pt struct {
	X float64 `json:"X"`
	Y float64 `json:"Y"`
}

func main() {
	host := flag.String("host", "127.0.0.1", "Dashboard host")
	port := flag.Int("port", 5000, "Dashboard UDP port")
	rangeN := flag.Int("range", 1, "Bahn")
	hz := flag.Float64("hz", 10, "Trace packets per second")
	aimSec := flag.Float64("aim", 5.5, "Seconds of aim before the shot (≥5)")
	followSec := flag.Float64("follow", 2.2, "Seconds of path after the Messrahmen shot")
	pause := flag.Duration("pause", 800*time.Millisecond, "Pause before next aim generation")
	flag.Parse()

	if *aimSec < 5 {
		*aimSec = 5
	}
	if *followSec < 1.5 {
		*followSec = 1.5
	}
	addr := fmt.Sprintf("%s:%d", *host, *port)
	tick := time.Duration(float64(time.Second) / *hz)
	shots := 5
	log.Printf("sim-aim-series → %s Bahn %d, %d Schüsse · Zielweg %.1fs + Nachlauf %.1fs @ %.0f Hz",
		addr, *rangeN, shots, *aimSec, *followSec, *hz)

	gen := 1
	for i := 0; i < shots; i++ {
		aim := buildAim(i, *aimSec, *hz)
		follow := buildFollow(i, aim[len(aim)-1], *followSec, *hz)
		// Messrahmen hole is independent of the sensor path tip.
		dec := []float64{10.4, 9.7, 10.1, 8.9, 9.5}[i]
		xDSG, yDSG, dist := udp.PlaceShotForDisc("LG", dec, *rangeN*100+i*17)
		tip := aim[len(aim)-1]
		log.Printf("Schuss %d/%d · Gen %d · Zielweg %d Pkt tip=%.1f,%.1f mm · Rahmen dec=%.1f @ %d,%d (%.1f mm)",
			i+1, shots, gen, len(aim), tip.X, tip.Y, dec, xDSG, yDSG, dist/100)

		buf := make([]pt, 0, len(aim)+len(follow))
		if err := stream(addr, *rangeN, gen, aim, &buf, tick); err != nil {
			log.Fatal(err)
		}

		// Shot signal from the frame — path tip is elsewhere; UI must pin.
		if err := udp.SendShotPacket(addr, udp.ShotPacketOpts{
			Range:    *rangeN,
			X:        xDSG,
			Y:        yDSG,
			Distance: dist,
			DecValue: dec,
			Shooter:  "Zielweg",
			Lastname: "Demo",
			Club:     "SR Dashboard",
			MenuItem: "LG 40 Schuss",
			DiscType: "LG",
		}); err != nil {
			log.Fatal(err)
		}
		log.Printf("  → Rahmen-Schuss gesendet, Zielweg läuft weiter (%d Pkt)", len(follow))

		if err := stream(addr, *rangeN, gen, follow, &buf, tick); err != nil {
			log.Fatal(err)
		}

		time.Sleep(*pause)
		gen++
	}
	log.Printf("fertig: %d Schüsse mit Zielweg + Nachlauf", shots)
}

func stream(addr string, rangeN, gen int, pts []pt, buf *[]pt, tick time.Duration) error {
	for _, p := range pts {
		*buf = append(*buf, p)
		if len(*buf) > 400 {
			*buf = (*buf)[len(*buf)-400:]
		}
		if err := sendTrace(addr, rangeN, gen, "shot", *buf); err != nil {
			return err
		}
		time.Sleep(tick)
	}
	return nil
}

func sendTrace(addr string, rangeN, gen int, phase string, pts []pt) error {
	pkt := map[string]any{
		"MessageType": "Event",
		"MessageVerb": "Trace",
		"Ranges":      rangeN,
		"Objects": []map[string]any{{
			"Range":  rangeN,
			"Gen":    gen,
			"Phase":  phase,
			"Points": pts,
		}},
	}
	raw, err := json.Marshal(pkt)
	if err != nil {
		return err
	}
	return udp.SendRawPacket(addr, raw)
}

// Aim paths wander with distinct windings and deliberately do NOT settle onto
// the Messrahmen hole — the tip at fire time is offset so the UI must pin.
func buildAim(shot int, sec, hz float64) []pt {
	n := int(sec * hz)
	if n < 50 {
		n = 50
	}
	out := make([]pt, 0, n)
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n-1)
		var x, y float64
		switch shot % 5 {
		case 0: // Spiral inward, tip stays ~3 mm off centre
			r := 18*(1-0.75*t) + 3
			ang := t * 4.2 * math.Pi
			x = r * math.Cos(ang)
			y = r * math.Sin(ang)
		case 1: // Figure-8, leave tip mid-right of the 9-ring
			ang := t * 2.2 * math.Pi
			a := 12.0
			den := 1 + math.Sin(ang)*math.Sin(ang)
			x = a * math.Cos(ang) / den
			y = a * math.Sin(ang) * math.Cos(ang) / den
		case 2: // Horizontal sine, tip ends high-left of where a 10 will land
			x = -16 + 28*t
			y = 9 * math.Sin(t*5*math.Pi) * (0.4 + 0.6*(1-t))
		case 3: // Orbit, tip still circling ~8 mm out
			ang := t * 3.4 * math.Pi
			r := 14 - 5*t
			x = r * math.Cos(ang)
			y = r * math.Sin(ang) + 1.5
		default: // Lissajous, tip ends left-high
			ang := t * 2.1 * math.Pi
			x = 13 * math.Sin(2*ang+0.3) * (0.35 + 0.65*(1-t))
			y = 10 * math.Sin(3*ang) * (0.35 + 0.65*(1-t))
		}
		out = append(out, clamp(pt{X: x, Y: y}))
	}
	return out
}

// After the frame reports the hole, the sensor path keeps moving (recoil /
 // hold-on). Same gen so the dashboard adopts it as follow-through.
func buildFollow(shot int, from pt, sec, hz float64) []pt {
	n := int(sec * hz)
	if n < 15 {
		n = 15
	}
	out := make([]pt, 0, n)
	// Drift direction differs per shot so the pin shift is obvious.
	dx := []float64{2.5, -1.8, 3.2, -2.4, 1.2}[shot%5]
	dy := []float64{-1.5, 2.8, 0.6, -3.0, 2.2}[shot%5]
	for i := 0; i < n; i++ {
		u := float64(i+1) / float64(n)
		// Ease out + small wobble — continues past the fire tip.
		x := from.X + dx*u + 0.6*math.Sin(u*6*math.Pi+float64(shot))
		y := from.Y + dy*u + 0.5*math.Cos(u*5*math.Pi+float64(shot)*0.7)
		out = append(out, clamp(pt{X: x, Y: y}))
	}
	return out
}

func clamp(p pt) pt {
	if math.Abs(p.X) > 40 {
		p.X = math.Copysign(40, p.X)
	}
	if math.Abs(p.Y) > 40 {
		p.Y = math.Copysign(40, p.Y)
	}
	return p
}

func init() {
	log.SetOutput(os.Stdout)
	log.SetFlags(0)
}
