//go:build windows

package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func main() {
	runtime.LockOSThread()
	outAddr := flag.String("out", "", "UDP-Adresse des Dashboards (leer = gespeichert oder 192.168.0.101:5000)")
	rangeN := flag.Int("range", 0, "Stand (0 = gespeichert oder 1)")
	hz := flag.Int("hz", 0, "Sendungen pro Sekunde an das Masterdisplay (0 = gespeichert oder 10)")
	sensor := flag.String("sensor", "", "Sensor: auto|basic|mx02|mxw2 (leer = gespeichert oder auto)")
	expertHost := flag.String("expert-host", "", "MX-W2 Wi-Fi Host:Port (leer = gespeichert)")
	logPath := flag.String("log", "", "USB-Diagnosedatei (leer = sids-usb.log neben der exe)")
	flag.Parse()

	cfg := liveCfg{appSettings: loadSettings(configPath())}
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "out":
			if *outAddr != "" {
				cfg.Out = *outAddr
			}
		case "range":
			if *rangeN > 0 {
				cfg.Range = *rangeN
			}
		case "hz":
			if *hz > 0 {
				cfg.Hz = *hz
			}
		case "sensor":
			if *sensor != "" {
				cfg.Sensor = *sensor
			}
		case "expert-host":
			cfg.ExpertHost = *expertHost
		}
	})
	cfg.normalize()

	if err := startUSBLog(*logPath); err != nil {
		log.Printf("USB-Diagnose: %v", err)
	} else {
		defer stopUSBLog()
		log.Printf("USB-Diagnose: %s", traceLog.path)
	}

	ctx, cancel := context.WithCancel(context.Background())
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sig:
			cancel()
			for i := 0; i < 50 && !postClose(); i++ {
				time.Sleep(20 * time.Millisecond)
			}
		case <-ctx.Done():
		}
	}()

	done := make(chan struct{})
	go func() {
		sensorLoop(ctx, &cfg, &sess)
		close(done)
	}()
	if err := runWindow(&cfg, &sess, cancel); err != nil {
		log.Printf("fenster: %v", err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

var sess sessionState

func sensorLoop(ctx context.Context, cfg *liveCfg, sess *sessionState) {
	var proc *reader
	defer func() {
		sess.setReader(nil)
		if proc != nil {
			proc.close()
		}
		if saveCyclePicture() {
			log.Printf("Bild: %s", picturePath())
		}
	}()

	var dst net.Conn
	var dialed string
	defer func() {
		if dst != nil {
			dst.Close()
		}
	}()

	_, _, hz := cfg.send()
	if hz < 1 {
		hz = 1
	}
	tick := time.NewTicker(time.Second / time.Duration(hz))
	defer tick.Stop()

	var fol follow
	var loggedMiss bool
	var retryAt time.Time
	var reported time.Time
	var arch scattArch
	defer func() {
		if proc != nil {
			out, rangeN, _ := cfg.send()
			flushScatt(proc, rangeN, out, &arch)
		}
	}()

	step := func() {
		out, rangeN, wantHz := cfg.send()
		if wantHz >= 1 && wantHz != hz {
			hz = wantHz
			tick.Reset(time.Second / time.Duration(hz))
		}
		if out != dialed {
			if dst != nil {
				dst.Close()
				dst = nil
			}
			c, err := net.Dial("udp", out)
			if err != nil {
				sess.setNote("UDP: " + errText(err))
				dialed = ""
			} else {
				dst = c
				dialed = out
				go readAimCal(c)
				if _, note := sess.get(); strings.HasPrefix(note, "UDP") {
					sess.setNote("")
				}
				log.Printf("sids -> %s Stand %d, %d Hz, Scheibe lokal", out, rangeN, hz)
				traceLog.printf("udp ziel %s stand %d", out, rangeN)
			}
		}
		if proc != nil && (proc.phaseDone() || !proc.alive()) {
			flushScatt(proc, rangeN, out, &arch)
			why := "Sensor weg"
			if err := proc.failure(); err != nil {
				why = errText(err)
				traceLog.printf("verbindung weg: %s", why)
			}
			log.Printf("Sensor: %s", why)
			sess.setNote(why)
			sess.setReader(nil)
			proc.close()
			proc = nil
			fol = follow{}
			retryAt = time.Now().Add(time.Second)
			loggedMiss = false
			return
		}
		if proc == nil {
			if time.Now().Before(retryAt) {
				return
			}
			next, err := openConfiguredSensor(cfg)
			if err != nil {
				retryAt = time.Now().Add(time.Second)
				if !loggedMiss {
					log.Printf("%v", err)
					traceLog.printf("öffnen: %s", errText(err))
					sess.setNote(errText(err))
					loggedMiss = true
				}
				return
			}
			loggedMiss = false
			proc = next
			sess.setReader(proc)
			sess.setNote("")
			mode, host := cfg.sensor()
			log.Printf("Sensor offen (%s). Auf die Scheibe zielen.", mode.label())
			if proc.dev != nil {
				traceLog.printf("sensor offen %s modus=%s host=%s", proc.dev.path, mode, host)
			} else {
				traceLog.printf("sensor offen modus=%s host=%s", mode, host)
			}
			return
		}
		phase := proc.aimPhase()
		if phase == "" || dst == nil {
			return
		}
		live, ok := proc.current()
		var gen int
		var pts []point
		if ok && len(live.pts) > 0 {
			gen = fol.observe(live.addr, len(live.pts))
			br := proc.shotAtIndex()
			if br >= 0 {
				pts, br = decimateKeep(live.pts, br, 400)
				if br >= 0 && br < len(pts) {
					pts[br].Shot = true
				}
			} else {
				pts = decimate(live.pts, 5, 400)
			}
		} else {
			gen = fol.gen
			if gen == 0 {
				gen = 1
			}
		}
		if err := sendTrace(dst, rangeN, gen, phase, pts); err != nil {
			log.Printf("senden: %v", err)
			traceLog.printf("udp: %s", errText(err))
			sess.setNote("Senden: " + errText(err))
			return
		}
		if _, note := sess.get(); strings.HasPrefix(note, "Senden") || strings.HasPrefix(note, "UDP") {
			sess.setNote("")
		}
		if time.Since(reported) > 2*time.Second && len(pts) > 0 {
			reported = time.Now()
			traceLog.printf("udp gen=%d phase=%s punkte=%d von %.3f,%.3f bis %.3f,%.3f",
				gen, phase, len(pts), pts[0].X, pts[0].Y, pts[len(pts)-1].X, pts[len(pts)-1].Y)
		}
		flushScatt(proc, rangeN, out, &arch)
	}

	step()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			step()
		}
	}
}

type tracePacket struct {
	MessageType string     `json:"MessageType"`
	MessageVerb string     `json:"MessageVerb"`
	Ranges      int        `json:"Ranges"`
	Objects     []traceObj `json:"Objects"`
}

type traceObj struct {
	Range  int     `json:"Range"`
	Gen    int     `json:"Gen"`
	Phase  string  `json:"Phase,omitempty"`
	Points []point `json:"Points"`
}

func sendTrace(dst net.Conn, rangeN, gen int, phase string, pts []point) error {
	if pts == nil {
		pts = []point{}
	}
	pkt := tracePacket{
		MessageType: "Event",
		MessageVerb: "Trace",
		Ranges:      rangeN,
		Objects: []traceObj{{
			Range:  rangeN,
			Gen:    gen,
			Phase:  phase,
			Points: pts,
		}},
	}
	raw, err := json.Marshal(pkt)
	if err != nil {
		return err
	}
	_, err = dst.Write(raw)
	return err
}
