// send-trace sends one aim trace to the dashboard UDP port.
//
//	go run ./cmd/send-trace
//	go run ./cmd/send-trace -port 5000 -ranges 1,2
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"strconv"
	"strings"

	"srdashboard/udp"
)

func main() {
	host := flag.String("host", "127.0.0.1", "Dashboard-Rechner")
	port := flag.Int("port", 5000, "UDP-Port des Dashboards")
	rangesFlag := flag.String("ranges", "1,2", "Stände, kommagetrennt")
	gen := flag.Int("gen", 1, "Bahn-Generation")
	flag.Parse()

	ranges, err := parseRanges(*rangesFlag)
	if err != nil {
		log.Fatal(err)
	}
	points := []map[string]float64{
		{"X": -40, "Y": 0},
		{"X": -20, "Y": 18},
		{"X": 0, "Y": 8},
		{"X": 16, "Y": -12},
		{"X": 36, "Y": 6},
	}
	objects := make([]map[string]any, 0, len(ranges))
	for _, rng := range ranges {
		objects = append(objects, map[string]any{
			"Range":  rng,
			"Gen":    *gen,
			"Points": points,
		})
	}
	pkt := map[string]any{
		"MessageType": "Event",
		"MessageVerb": "Trace",
		"Ranges":      ranges[0],
		"Objects":     objects,
	}
	raw, err := json.Marshal(pkt)
	if err != nil {
		log.Fatal(err)
	}
	// The running dashboard logs only packets it does not understand.
	// "{}" must produce: UDP: ignored message MessageType="" MessageVerb=""
	probe := []byte("{}")
	for _, addr := range destinations(*host, *port) {
		if err := udp.SendRawPacket(addr, probe); err != nil {
			log.Printf("Sonde %s: %v", addr, err)
			continue
		}
		log.Printf("Sonde {} an %s. Im Dashboard-Log muss jetzt ignored message stehen.", addr)
		if err := udp.SendRawPacket(addr, raw); err != nil {
			log.Printf("Bahn %s: %v", addr, err)
			continue
		}
		log.Printf("Bahn an %s, Stände %s, %d Punkte", addr, *rangesFlag, len(points))
	}
}

func destinations(host string, port int) []string {
	out := []string{fmt.Sprintf("%s:%d", host, port)}
	if host == "127.0.0.1" {
		out = append(out, fmt.Sprintf("[::1]:%d", port))
	}
	return out
}

func parseRanges(s string) ([]int, error) {
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("Stand %q", part)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("kein Stand")
	}
	return out, nil
}
