package meyton

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Packet is one UDP datagram for every live display listening on the port.
type Packet struct {
	Kind  string // "lane" or "shot"
	Stand int
	Body  []byte
	Note  string
}

// Cursor is the poller memory: which treffer were already translated.
// A second display does not read this. It only hears the datagrams.
type Cursor struct {
	Primed    bool              `json:"primed"`
	Seen      map[string]string `json:"seen,omitempty"`
	Announced []int             `json:"announced,omitempty"`
}

// Engine turns an SSMDB2 snapshot into OpticScore UDP datagrams.
// The first call without replay only remembers what is already in the
// database, so a poller started against yesterday's cards does not flood
// the displays. Later treffer are sent, in Stellung/Treffer order, once.
type Engine struct {
	primed    bool
	seen      map[string]string
	announced map[int]struct{}
}

// LoadEngine restores a cursor. A primed cursor does not baseline again.
func LoadEngine(c Cursor) *Engine {
	e := &Engine{
		primed:    c.Primed,
		seen:      map[string]string{},
		announced: map[int]struct{}{},
	}
	for k, v := range c.Seen {
		e.seen[k] = v
	}
	for _, id := range c.Announced {
		e.announced[id] = struct{}{}
	}
	return e
}

// Cursor returns the state to persist after a poll.
func (e *Engine) Cursor() Cursor {
	if e == nil {
		return Cursor{}
	}
	c := Cursor{
		Primed: e.primed,
		Seen:   make(map[string]string, len(e.seen)),
	}
	for k, v := range e.seen {
		c.Seen[k] = v
	}
	for id := range e.announced {
		c.Announced = append(c.Announced, id)
	}
	sort.Ints(c.Announced)
	return c
}

// Pending returns datagrams that every display should receive.
// replay sends the current cards even on the first poll. Delete the cursor
// file before using it, otherwise already-sent treffer stay sent.
func (e *Engine) Pending(scheiben []Scheibe, treffer []Treffer, replay bool) []Packet {
	if e.seen == nil {
		e.seen = map[string]string{}
	}
	if e.announced == nil {
		e.announced = map[int]struct{}{}
	}
	if !e.primed && !replay {
		for _, t := range treffer {
			e.seen[t.Key()] = t.Fingerprint()
		}
		e.primed = true
		return nil
	}
	e.primed = true
	return e.diff(scheiben, treffer)
}

func (e *Engine) diff(scheiben []Scheibe, treffer []Treffer) []Packet {
	byID := map[int][]Treffer{}
	for _, t := range treffer {
		byID[t.ScheibenID] = append(byID[t.ScheibenID], t)
	}
	for id := range byID {
		sort.Slice(byID[id], func(i, j int) bool {
			if byID[id][i].Stellung != byID[id][j].Stellung {
				return byID[id][i].Stellung < byID[id][j].Stellung
			}
			return byID[id][i].Nr < byID[id][j].Nr
		})
	}
	cards := append([]Scheibe(nil), scheiben...)
	sort.Slice(cards, func(i, j int) bool {
		if cards[i].Stand != cards[j].Stand {
			return cards[i].Stand < cards[j].Stand
		}
		return cards[i].ID < cards[j].ID
	})

	var out []Packet
	for _, s := range cards {
		if s.Stand <= 0 || s.ID <= 0 {
			continue
		}
		shots := byID[s.ID]
		known := false
		var fresh []Treffer
		for _, t := range shots {
			fp := t.Fingerprint()
			if prev, ok := e.seen[t.Key()]; ok {
				known = true
				if prev != fp {
					out = append(out, Packet{
						Kind:  "note",
						Stand: s.Stand,
						Note: fmt.Sprintf("Stand %d Scheibe %d Stellung %d Treffer %d geändert, Displays behalten das schon gesendete Loch",
							s.Stand, t.ScheibenID, t.Stellung, t.Nr),
					})
					e.seen[t.Key()] = fp
				}
				continue
			}
			fresh = append(fresh, t)
		}
		if len(fresh) == 0 {
			if !known && len(shots) == 0 {
				if _, ok := e.announced[s.ID]; !ok {
					if pkt, err := LanePacket(s, true); err == nil {
						out = append(out, Packet{Kind: "lane", Stand: s.Stand, Body: pkt})
						e.announced[s.ID] = struct{}{}
					}
				}
			}
			continue
		}
		if _, ok := e.announced[s.ID]; !ok {
			if pkt, err := LanePacket(s, fresh[0].Stellung == 0); err == nil {
				out = append(out, Packet{Kind: "lane", Stand: s.Stand, Body: pkt})
				e.announced[s.ID] = struct{}{}
			}
		}
		for _, t := range fresh {
			body, err := ShotPacket(s, t)
			if err != nil {
				continue
			}
			note := RejectReason(s, t)
			out = append(out, Packet{Kind: "shot", Stand: s.Stand, Body: body, Note: note})
			e.seen[t.Key()] = t.Fingerprint()
		}
	}
	return out
}

// WriteCursor encodes the cursor for the state file.
func WriteCursor(c Cursor) ([]byte, error) {
	return json.MarshalIndent(c, "", "  ")
}

// ReadCursor decodes a state file. An empty buffer is an unprimed engine.
func ReadCursor(b []byte) (Cursor, error) {
	if len(b) == 0 {
		return Cursor{}, nil
	}
	var c Cursor
	if err := json.Unmarshal(b, &c); err != nil {
		return Cursor{}, err
	}
	return c, nil
}
