// sim-messrahmen pretends to be a DISAG SIZ/Messrahmen on OpticScore ResultServer (TCP 7030).
// OpticScore then emits real JSON Live UDP and VIZ traffic — no dashboard UDP injection.
//
// Flow for WPS / Preisschießen:
//  1. TCP connect to OpticScore:7030
//  2. welcome as shootingrange N
//  3. optional preisschiessen_logedin with start number (PS Login)
//  4. send <shot .../> XML packets (Messrahmen hit stream)
//
// Example:
//
//	go run ./cmd/sim-messrahmen -range 1 -code 1 -shots 5 -disk lp
package main

import (
	"bufio"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"os"
	"strings"
	"time"
)

const (
	etx       = byte(0x03)
	defaultOS = "127.0.0.1:7030"
)

func main() {
	osAddr := flag.String("optic", defaultOS, "OpticScore ResultServer host:port")
	rangeID := flag.Int("range", 1, "shootingrange / Stand number")
	code := flag.Int("code", 0, "Preisschießen start number (PS Login); 0 skips login")
	shots := flag.Int("shots", 5, "number of competition shots to send")
	warmup := flag.Int("warmup", 0, "number of warmup shots before competition")
	disk := flag.String("disk", "lp", "disktyp (lg/lp/kk/...)")
	menu := flag.String("menu", "", "menuid; empty uses a Flex-style placeholder")
	resVersion := flag.Int("resversion", 700, "SIZ resversion in welcome")
	interval := flag.Duration("interval", 400*time.Millisecond, "delay between shots")
	seed := flag.Int64("seed", time.Now().UnixNano(), "RNG seed for hit positions")
	keepAlive := flag.Bool("keep", false, "keep TCP open after shots (answer ping)")
	flag.Parse()

	rng := rand.New(rand.NewSource(*seed))
	menuID := strings.TrimSpace(*menu)
	if menuID == "" {
		// Flex WPS LP menuitem id (wps2026: menupoint 1000 / item 1011002001).
		// Override with -menu after reading <menuitem id="…"> from the login reply.
		menuID = "1000_1011002001"
	}

	conn, err := net.DialTimeout("tcp", *osAddr, 3*time.Second)
	if err != nil {
		fatalf("connect %s: %v", *osAddr, err)
	}
	defer conn.Close()
	fmt.Fprintf(os.Stderr, "connected to %s as stand %d\n", *osAddr, *rangeID)

	go drainServer(conn)

	welcome := fmt.Sprintf(
		`<message shootingrange="%d" resversion="%d">welcome, here i am</message>`,
		*rangeID, *resVersion,
	)
	if err := writeFrame(conn, welcome); err != nil {
		fatalf("welcome: %v", err)
	}
	fmt.Fprintf(os.Stderr, "sent welcome\n")
	// Let OpticScore finish AddResultServerClient + WaitForWelcome before shots.
	time.Sleep(800 * time.Millisecond)

	if *code > 0 {
		// Clear a sticky PS session so login is not rejected with
		// "Schütze bereits auf Stand N".
		logout := fmt.Sprintf(
			`<command shootingrange="%d">preisschiessen_logedout</command>`,
			*rangeID,
		)
		_ = writeFrame(conn, logout)
		time.Sleep(400 * time.Millisecond)

		login := fmt.Sprintf(
			`<command shootingrange="%d" code="%d">preisschiessen_logedin</command>`,
			*rangeID, *code,
		)
		if err := writeFrame(conn, login); err != nil {
			fatalf("login: %v", err)
		}
		fmt.Fprintf(os.Stderr, "sent preisschiessen_logedin code=%d\n", *code)
		// Wait for Login + Flex <menupoint>/<metas> before selecting the programme.
		time.Sleep(1500 * time.Millisecond)
	}

	setMenu := fmt.Sprintf(
		`<command shootingrange="%d" menuid="%s">set_menu</command>`,
		*rangeID, menuID,
	)
	if err := writeFrame(conn, setMenu); err != nil {
		fatalf("set_menu: %v", err)
	}
	fmt.Fprintf(os.Stderr, "sent set_menu %s\n", menuID)
	time.Sleep(600 * time.Millisecond)

	shotNo := 0
	for i := 0; i < *warmup; i++ {
		shotNo++
		xmlShot := buildShot(*rangeID, shotNo, shotNo, *disk, menuID, true, false, rng)
		if err := writeFrame(conn, xmlShot); err != nil {
			fatalf("warmup shot: %v", err)
		}
		fmt.Fprintf(os.Stderr, "warmup shot %d\n", shotNo)
		time.Sleep(*interval)
	}
	for i := 0; i < *shots; i++ {
		shotNo++
		xmlShot := buildShot(*rangeID, shotNo, shotNo-*warmup, *disk, menuID, false, true, rng)
		if err := writeFrame(conn, xmlShot); err != nil {
			fatalf("shot: %v", err)
		}
		fmt.Fprintf(os.Stderr, "competition shot %d: %s\n", shotNo, shortShot(xmlShot))
		time.Sleep(*interval)
	}

	// OpticScore queues incoming commands on a 50ms worker; do not drop TCP immediately.
	time.Sleep(1500 * time.Millisecond)
	if !*keepAlive {
		fmt.Fprintf(os.Stderr, "done (%d shots)\n", shotNo)
		return
	}
	fmt.Fprintf(os.Stderr, "keeping connection open; Ctrl+C to stop\n")
	select {}
}

func writeFrame(conn net.Conn, payload string) error {
	// ResultServerClient starts with delimiter '>'. As soon as it sees 0x03 it
	// switches to ETX framing. Do NOT append ETX on the first messages — that
	// empty ETX frame after welcome races the shot queue. Complete XML tags
	// already end with '>', which is enough while delimiter remains '>'.
	if !strings.HasSuffix(payload, ">") {
		return fmt.Errorf("payload must end with '>' for SIZ framing: %q", payload)
	}
	_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	_, err := conn.Write([]byte(payload))
	return err
}

func drainServer(conn net.Conn) {
	r := bufio.NewReader(conn)
	var buf []byte
	for {
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		b, err := r.ReadByte()
		if err != nil {
			if err != io.EOF {
				fmt.Fprintf(os.Stderr, "read: %v\n", err)
			}
			return
		}
		if b == etx {
			msg := string(buf)
			buf = buf[:0]
			if strings.Contains(msg, "<ping") {
				_ = writeFrame(conn, "<pong />")
			}
			if msg != "" {
				fmt.Fprintf(os.Stderr, "OS> %s\n", trimMsg(msg))
			}
			continue
		}
		buf = append(buf, b)
		// Also complete on '>' for early uncrypted welcome replies.
		if b == '>' && looksCompleteXML(buf) {
			msg := string(buf)
			buf = buf[:0]
			if strings.Contains(msg, "<ping") {
				_ = writeFrame(conn, "<pong />")
			}
			fmt.Fprintf(os.Stderr, "OS> %s\n", trimMsg(msg))
		}
	}
}

func looksCompleteXML(buf []byte) bool {
	s := string(buf)
	if !strings.HasPrefix(strings.TrimSpace(s), "<") {
		return false
	}
	// crude: last tag closed
	return strings.HasSuffix(s, "/>") || (strings.Contains(s, "</") && strings.HasSuffix(s, ">"))
}

func trimMsg(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 180 {
		return s[:180] + "…"
	}
	return s
}

func shortShot(s string) string {
	var x shotAttrs
	_ = xml.Unmarshal([]byte(s), &x)
	return fmt.Sprintf("x=%s y=%s teiler=%s full=%s dec=%s", x.X, x.Y, x.Teiler, x.Full, x.Dec)
}

type shotAttrs struct {
	XMLName xml.Name `xml:"shot"`
	X       string   `xml:"x,attr"`
	Y       string   `xml:"y,attr"`
	Teiler  string   `xml:"teiler,attr"`
	Full    string   `xml:"full,attr"`
	Dec     string   `xml:"dec,attr"`
}

func buildShot(rangeID, shotNum, shotCount int, disk, menuID string, warm, hot bool, rng *rand.Rand) string {
	// Match SRDashboard udp.PlaceShotForDisc bands so live validation accepts the hole.
	dec := 10.9 - float64(rng.Intn(50))/10 // 6.0 … 10.9
	if dec < 6 {
		dec = 6
	}
	dec = math.Round(dec*10) / 10
	full := int(math.Floor(dec + 1e-9))
	x, y, teiler := placeShot(disk, dec, rng.Intn(100000))
	shotValueTenths := int(math.Round(dec * 10))
	now := time.Now()
	ms := now.UnixMilli()
	// Intentionally omit uuid: Range.NewShot(string) + NewShot(Shot) both run for
	// every SIZ frame. With a UUID the first path fills tmp_shots_uuids and the
	// second aborts before shotnew — JSON Live never fires. Real SIZ often relies
	// on the Shot-object path; without uuid that path stays open.
	return fmt.Sprintf(
		`<shot shootingrange="%d" shot="%d" shotcount="%d" isvalid="true" ishot="%s" iswarm="%s" x="%d" y="%d" teiler="%.2f" winkel="%d" disktyp="%s" dummy="false" shotTime="%d" menuid="%s" datetime="%s" isinnerten="false" commentvalid="" valuation="" innerten="" full="%d" dec="%s">%d</shot>`,
		rangeID,
		shotNum,
		shotCount,
		boolStr(hot),
		boolStr(warm),
		x,
		y,
		teiler,
		rng.Intn(360),
		xmlEscape(disk),
		ms,
		xmlEscape(menuID),
		now.Format("02.01.2006 15:04:05"),
		full,
		formatDec(dec),
		shotValueTenths,
	)
}

func placeShot(disk string, dec float64, seed int) (x, y int, distance float64) {
	band := 25.0 // LG
	d := strings.ToLower(disk)
	if strings.Contains(d, "lp") || strings.Contains(d, "kk") {
		band = 80.0
	}
	if dec > 10.9 {
		dec = 10.9
	}
	if dec < 0 {
		dec = 0
	}
	step := int(math.Round((10.9 - dec) * 10))
	if step < 0 {
		step = 0
	}
	lo := float64(step) * band
	hi := lo + band
	t := float64((seed*17)%1000) / 1000
	if dec >= 10.9 {
		distance = t * band * 0.4
	} else {
		distance = lo + t*(hi-lo)
	}
	ang := float64((seed*47)%360) * math.Pi / 180
	x = int(math.Round(math.Cos(ang) * distance))
	y = int(math.Round(math.Sin(ang) * distance))
	distance = math.Round(math.Hypot(float64(x), float64(y))*10) / 10
	return x, y, distance
}

func formatDec(v float64) string {
	// German OpticScore samples sometimes use comma; invariant works for most parsers.
	return fmt.Sprintf("%.1f", v)
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(`&`, "&amp;", `<`, "&lt;", `>`, "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
