// Command meyton-poll reads the Meyton SSMDB2 MySQL database and sends each
// new shot as an OpticScore UDP datagram. Run it once for all displays. Every live
// display already listens on the UDP port, so a broadcast reaches all of
// them. Do not start a poller inside each display.
//
//	meyton-poll -host 192.168.10.200 -user meyton -password <from the SSMDB2 manual>
//	meyton-poll -udp 255.255.255.255:5000,192.168.0.50:5000
//	meyton-poll -replay
//
// The state file remembers treffer already sent. The first start only
// baselines the current cards. -replay sends the current cards once; delete
// the state file first if a previous run already marked them sent.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"srdashboard/meyton"
)

func main() {
	host := flag.String("host", "192.168.10.200", "SSMDB2 host (Shootmaster)")
	port := flag.Int("port", 3306, "MySQL port")
	dbName := flag.String("db", "SSMDB2", "Database name")
	user := flag.String("user", "meyton", "MySQL user")
	password := flag.String("password", os.Getenv("MEYTON_PASSWORD"), "MySQL password, or env MEYTON_PASSWORD")
	udpTargets := flag.String("udp", "255.255.255.255:5000", "Comma-separated UDP targets. Broadcast reaches every display on the LAN.")
	interval := flag.Duration("interval", 300*time.Millisecond, "Poll interval")
	statePath := flag.String("state", "meyton-poll.json", "Cursor file so a restart does not send the same shots again")
	replay := flag.Bool("replay", false, "Send the current cards once, then continue live. Delete the state file to resend shots it already marked.")
	flag.Parse()

	if *password == "" {
		log.Fatal("mysql password is empty (-password or MEYTON_PASSWORD)")
	}
	targets := meyton.SplitTargets(*udpTargets)
	if len(targets) == 0 {
		log.Fatal("no udp target")
	}

	db, err := meyton.Open(*host, *port, *user, *password, *dbName)
	if err != nil {
		log.Fatalf("mysql: %v", err)
	}
	defer db.Close()

	conns, err := meyton.Dial(targets)
	if err != nil {
		log.Fatalf("udp: %v", err)
	}
	defer meyton.Close(conns)

	engine := meyton.LoadEngine(readState(*statePath))
	log.Printf("meyton-poll %s@%s:%d/%s -> %s every %s", *user, *host, *port, *dbName, *udpTargets, interval.String())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var lastErr time.Time
	replayOnce := *replay
	poll := func() {
		qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		cards, shots, err := db.Active(qctx)
		cancel()
		if err != nil {
			if time.Since(lastErr) > 5*time.Second {
				log.Printf("mysql: %v", err)
				lastErr = time.Now()
			}
			return
		}
		lastErr = time.Time{}
		pkts := engine.Pending(cards, shots, replayOnce)
		replayOnce = false
		for _, p := range pkts {
			switch p.Kind {
			case "shot", "lane":
				if err := meyton.Write(conns, p.Body); err != nil {
					log.Printf("udp: %v", err)
					return
				}
				if p.Note != "" {
					log.Printf("stand %d: display may drop this shot: %s", p.Stand, p.Note)
				}
			case "note":
				log.Print(p.Note)
			}
		}
		if err := writeState(*statePath, engine.Cursor()); err != nil {
			log.Printf("state: %v", err)
		}
	}

	poll()
	tick := time.NewTicker(*interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Printf("stop")
			return
		case <-tick.C:
			poll()
		}
	}
}

func readState(path string) meyton.Cursor {
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("state %s: %v", path, err)
		}
		return meyton.Cursor{}
	}
	c, err := meyton.ReadCursor(b)
	if err != nil {
		log.Printf("state %s: %v (starting from a baseline)", path, err)
		return meyton.Cursor{}
	}
	log.Printf("state %s: %d treffer already sent", path, len(c.Seen))
	return c
}

func writeState(path string, c meyton.Cursor) error {
	b, err := meyton.WriteCursor(c)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	_ = os.Remove(path)
	return os.Rename(tmp, path)
}
