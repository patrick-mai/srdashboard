package udp

import (
	"log"
	"strings"
	"sync"

	"srdashboard/state"
)

// LaneNotifier runs after a lane datagram changed a range.
type LaneNotifier func(rng int)

var laneNotifiers sync.Map // *Pipeline -> LaneNotifier

func (p *Pipeline) setLaneNotifier(fn LaneNotifier) {
	if p == nil {
		return
	}
	if fn == nil {
		laneNotifiers.Delete(p)
		return
	}
	laneNotifiers.Store(p, fn)
}

func (p *Pipeline) laneNotifier() LaneNotifier {
	if p == nil {
		return nil
	}
	fn, ok := laneNotifiers.Load(p)
	if !ok || fn == nil {
		return nil
	}
	return fn.(LaneNotifier)
}

// SetLaneNotifier registers a callback invoked after a lane datagram changes a range.
func (l *Listener) SetLaneNotifier(fn LaneNotifier) {
	if l == nil {
		return
	}
	l.pipe.setLaneNotifier(fn)
}

// ingestSide handles datagrams that are not Event/Shot.
// The public tree drops this file. Its ingestSide still accepts Event/Trace
// and draws the Zielweg via udp/trace.go.
func (p *Pipeline) ingestSide(msg Message, raw []byte, verbose bool) (bool, int) {
	if msg.MessageType != "Event" {
		return false, 0
	}
	switch msg.MessageVerb {
	case "Lane":
		p.ingestLanes(msg, verbose)
		return true, 0
	case "Trace":
		p.ingestTraces(msg, verbose)
		return true, 0
	case "Log":
		p.ingestLog(raw, verbose)
		return true, 0
	default:
		return false, 0
	}
}

type lanePayload struct {
	Range    int    `json:"Range"`
	IsWarmup *bool  `json:"IsWarmup"`
	DiscType string `json:"DiscType"`
	MenuItem *struct {
		MenuItemName string `json:"MenuItemName"`
	} `json:"MenuItem"`
	Shooter *state.ShotShooter `json:"Shooter"`
}

func (p *Pipeline) ingestLanes(msg Message, verbose bool) {
	for oi, raw := range msg.Objects {
		var lane lanePayload
		if err := decodeOpticScoreJSON(raw, &lane); err != nil {
			if verbose {
				log.Printf("UDP: failed to parse lane object[%d]: %v", oi, err)
			}
			continue
		}
		rng := lane.Range
		if rng == 0 {
			rng = msg.Ranges
		}
		if rng == 0 {
			if verbose {
				log.Printf("UDP: lane object[%d] has no range", oi)
			}
			continue
		}
		if p.Filter != nil && !p.Filter.AllowShot(rng) {
			continue
		}
		upd := state.LaneUpdate{
			Range:    rng,
			DiscType: lane.DiscType,
			Warmup:   lane.IsWarmup,
		}
		if lane.Shooter != nil {
			upd.ShooterName = lane.Shooter.Firstname + " " + lane.Shooter.Lastname
			if lane.Shooter.Club != nil {
				upd.ClubName = lane.Shooter.Club.Name
			}
		}
		if lane.MenuItem != nil {
			upd.Discipline = lane.MenuItem.MenuItemName
			upd.TotalShots = state.ParseTotalShotsFromMenuItem(lane.MenuItem.MenuItemName)
		}
		if !p.State.ApplyLaneUpdate(upd) {
			continue
		}
		if verbose {
			log.Printf("UDP: lane update range=%d", rng)
		}
		if fn := p.laneNotifier(); fn != nil {
			fn(rng)
		}
	}
}

// LogNotifier receives one stand-tablet log chunk. It must not score.
type LogNotifier func(stand, seq, part, parts int, text string)

var logNotifiers sync.Map // *Pipeline -> LogNotifier

func (p *Pipeline) setLogNotifier(fn LogNotifier) {
	if p == nil {
		return
	}
	if fn == nil {
		logNotifiers.Delete(p)
		return
	}
	logNotifiers.Store(p, fn)
}

func (p *Pipeline) logNotifier() LogNotifier {
	if p == nil {
		return nil
	}
	fn, ok := logNotifiers.Load(p)
	if !ok || fn == nil {
		return nil
	}
	return fn.(LogNotifier)
}

// SetLogNotifier registers a callback invoked after a stand log chunk is accepted.
func (l *Listener) SetLogNotifier(fn LogNotifier) {
	if l == nil {
		return
	}
	l.pipe.setLogNotifier(fn)
}

type standLogDatagram struct {
	Stand int    `json:"Stand"`
	Seq   int    `json:"Seq"`
	Part  int    `json:"Part"`
	Parts int    `json:"Parts"`
	Text  string `json:"Text"`
}

// ingestLog accepts Event/Log and ignores malformed chunks. It does not score
// and does not call the trace notifier.
func (p *Pipeline) ingestLog(raw []byte, verbose bool) {
	var d standLogDatagram
	if err := decodeOpticScoreJSON(raw, &d); err != nil {
		if verbose {
			log.Printf("UDP: ignored malformed log: %v", err)
		}
		return
	}
	text := d.Text
	if d.Stand < 1 || d.Seq < 0 || strings.TrimSpace(text) == "" || len(text) > 4000 {
		return
	}
	part, parts := d.Part, d.Parts
	if part == 0 && parts == 0 {
		part, parts = 1, 1
	}
	if part < 1 || parts < 1 || parts > 64 || part > parts {
		return
	}
	if fn := p.logNotifier(); fn != nil {
		fn(d.Stand, d.Seq, part, parts, text)
	}
}
