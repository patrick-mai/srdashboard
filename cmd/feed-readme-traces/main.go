// feed-readme-traces fills a local dashboard with synthetic scores and real
// SCATT aim paths. Shooter names, clubs and ring values are invented. The
// polylines come from a .scatt-basic file and are not rescored.
//
//	go run ./cmd/feed-readme-traces -file C:\src\private\pmai.scatt-basic -addr 127.0.0.1:5011
package main

import (
	"encoding/json"
	"flag"
	"log"
	"math"
	"os"
	"time"

	"srdashboard/scattfile"
	"srdashboard/udp"
)

type lane struct {
	first, last, club string
	disc, menu        string
	band              float64
	mean              float64
}

var lanes = []lane{
	{"Mira", "Holm", "SV Nordlicht", "LG", "LG 40 Schuss", 25, 10.3},
	{"Jonas", "Beck", "SG Adler", "LG", "LG 40 Schuss", 25, 10.5},
	{"Lena", "Vogt", "BC Kiefer", "LG", "LG 30 Schuss Auflage", 25, 10.4},
	{"Paul", "Kranz", "SV Moor", "LG", "LG 30 Schuss Auflage", 25, 10.2},
	{"Nora", "Feld", "SG Linde", "LG", "LG 40 Schuss", 25, 10.1},
	{"Tim", "Busch", "BC Quelle", "LG", "LG 40 Schuss", 25, 10.6},
}

type sample struct {
	X, Y float64
	Shot bool
}

func main() {
	file := flag.String("file", `C:\src\private\pmai.scatt-basic`, "scatt file with real aim paths")
	addr := flag.String("addr", "127.0.0.1:5011", "dashboard UDP")
	gap := flag.Duration("gap", 160*time.Millisecond, "pause after each shot")
	probeN := flag.Int("probe", 4, "synthetic sighting shots per stand")
	scoreN := flag.Int("score", 10, "synthetic scoring shots per stand; the last one carries the aim path")
	flag.Parse()

	b, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	sess, err := scattfile.Unmarshal(b)
	if err != nil {
		log.Fatal(err)
	}
	picked := pickTraces(sess.Shots, len(lanes))
	if len(picked) < len(lanes) {
		log.Fatalf("only %d usable aim paths, want %d", len(picked), len(lanes))
	}
	log.Printf("session rate %d Hz, %d shots, using indices %v", sess.SampleRate, len(sess.Shots), picked)

	for i, ln := range lanes {
		tr := window(sess.Shots[picked[i]])
		log.Printf("stand %d %s %s · %d pts · span %.1f mm", i+1, ln.first, ln.last, len(tr), span(tr))
		for n := 0; n < *probeN; n++ {
			dec := round1(ln.mean - 0.4 + wobble(i, n))
			if err := sendShot(*addr, i+1, ln, dec, true, n); err != nil {
				log.Fatal(err)
			}
			time.Sleep(*gap)
		}
		for n := 0; n < *scoreN; n++ {
			last := n == *scoreN-1
			dec := round1(ln.mean + wobble(i, n+20))
			if last {
				if err := sendTrace(*addr, i+1, n+1, tr); err != nil {
					log.Fatal(err)
				}
				time.Sleep(40 * time.Millisecond)
			}
			if err := sendShot(*addr, i+1, ln, dec, false, 100+n); err != nil {
				log.Fatal(err)
			}
			time.Sleep(*gap)
		}
	}
	log.Printf("fertig")
}

func sendShot(addr string, rangeN int, ln lane, dec float64, warmup bool, seed int) error {
	x, y, dist := udp.PlaceShotForDisc(ln.disc, dec, rangeN*100+seed)
	return udp.SendShotPacket(addr, udp.ShotPacketOpts{
		Range:    rangeN,
		X:        x,
		Y:        y,
		Distance: dist,
		DecValue: dec,
		IsWarmup: warmup,
		Shooter:  ln.first,
		Lastname: ln.last,
		Club:     ln.club,
		MenuItem: ln.menu,
		DiscType: ln.disc,
	})
}

func sendTrace(addr string, rangeN, gen int, pts []sample) error {
	raw := make([]map[string]any, len(pts))
	for i, p := range pts {
		raw[i] = map[string]any{"X": p.X, "Y": p.Y, "Shot": p.Shot}
	}
	pkt := map[string]any{
		"MessageType": "Event",
		"MessageVerb": "Trace",
		"Ranges":      rangeN,
		"Objects": []map[string]any{{
			"Range":  rangeN,
			"Gen":    gen,
			"Phase":  "shot",
			"Points": raw,
		}},
	}
	buf, err := json.Marshal(pkt)
	if err != nil {
		return err
	}
	return udp.SendRawPacket(addr, buf)
}

// pickTraces chooses one aim per stand: long enough to read, and not six
// copies of the same quiet hold.
func pickTraces(shots []scattfile.Shot, n int) []int {
	type cand struct {
		i    int
		span float64
		path float64
	}
	var cs []cand
	for i, sh := range shots {
		w := window(sh)
		if len(w) < 40 {
			continue
		}
		sp, pa := span(w), pathLen(w)
		// Full recorded aim, not the last two seconds. Short holds stay out.
		if sp < 35 || pa < 90 {
			continue
		}
		cs = append(cs, cand{i, sp, pa})
	}
	// Prefer a spread of shapes: sort by span, then take with a gap.
	for i := 0; i < len(cs); i++ {
		for j := i + 1; j < len(cs); j++ {
			if cs[j].span > cs[i].span {
				cs[i], cs[j] = cs[j], cs[i]
			}
		}
	}
	var out []int
	for _, c := range cs {
		if len(out) > 0 && c.i-out[len(out)-1] < 3 && c.i > out[len(out)-1] {
			continue
		}
		// Also skip a shot that sits next to one already chosen.
		near := false
		for _, prev := range out {
			if abs(c.i-prev) < 3 {
				near = true
				break
			}
		}
		if near {
			continue
		}
		out = append(out, c.i)
		if len(out) == n {
			return out
		}
	}
	if len(out) < n {
		for _, c := range cs {
			dup := false
			for _, prev := range out {
				if prev == c.i {
					dup = true
				}
			}
			if dup {
				continue
			}
			out = append(out, c.i)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

// window keeps the whole recorded aim plus a short follow-through.
// The dashboard stores at most 400 samples, so a longer file is thinned
// evenly. The trigger sample stays in place and is marked.
func window(sh scattfile.Shot) []sample {
	pts := sh.Points
	if len(pts) == 0 {
		return nil
	}
	br := sh.BreakIndex
	if br < 0 || br >= len(pts) {
		br = len(pts) - 1
	}
	// Follow-through only while the rifle is still on the aim. The rest of the
	// file is the gun leaving the target; that one ray zooms the scheibe out
	// and the approach looks short.
	end := br + 1
	for i := br + 1; i < len(pts) && i < br+50; i++ {
		if math.Hypot(pts[i].X-pts[br].X, pts[i].Y-pts[br].Y) > 12 {
			break
		}
		end = i + 1
	}
	raw := pts[:end]
	const maxN = 360
	stride := 1
	if len(raw) > maxN {
		stride = int(math.Ceil(float64(len(raw)) / float64(maxN)))
	}
	out := make([]sample, 0, len(raw)/stride+2)
	kept := false
	for i := 0; i < len(raw); i += stride {
		if !kept && br < i {
			out = append(out, sample{X: raw[br].X, Y: raw[br].Y, Shot: true})
			kept = true
		}
		out = append(out, sample{X: raw[i].X, Y: raw[i].Y, Shot: i == br})
		if i == br {
			kept = true
		}
	}
	if !kept {
		out = append(out, sample{X: raw[br].X, Y: raw[br].Y, Shot: true})
	}
	return out
}

func span(pts []sample) float64 {
	if len(pts) == 0 {
		return 0
	}
	minX, maxX := pts[0].X, pts[0].X
	minY, maxY := pts[0].Y, pts[0].Y
	for _, p := range pts {
		minX, maxX = math.Min(minX, p.X), math.Max(maxX, p.X)
		minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
	}
	return math.Hypot(maxX-minX, maxY-minY)
}

func pathLen(pts []sample) float64 {
	sum := 0.0
	for i := 1; i < len(pts); i++ {
		sum += math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
	}
	return sum
}

func wobble(lane, n int) float64 {
	return float64((n*17+lane*13)%21)/10.0 - 1.0
}

func round1(v float64) float64 {
	if v < 6.5 {
		v = 6.5
	}
	if v > 10.9 {
		v = 10.9
	}
	return math.Round(v*10) / 10
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func init() {
	log.SetFlags(0)
	log.SetOutput(os.Stdout)
}
