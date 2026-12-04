package meyton

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"srdashboard/state"
	"srdashboard/udp"
)

// Scheibe is one SSMDB2 target card, the latest per stand.
type Scheibe struct {
	ID          int
	Stand       int
	First       string
	Last        string
	Pass        int
	Disziplin   string
	DisziplinID int
	Verein      string
	VereinID    int
	Mannschaft  string
}

// Treffer is one SSMDB2 shot. Stellung 0 is the sighting position.
type Treffer struct {
	ScheibenID int
	Stellung   int
	Nr         int
	X          int
	Y          int
	Ring       int
	Ring01     int
	At         time.Time
	Millis     int
}

func (t Treffer) Key() string {
	return fmt.Sprintf("%d:%d:%d", t.ScheibenID, t.Stellung, t.Nr)
}

func (t Treffer) Fingerprint() string {
	return fmt.Sprintf("%d,%d,%d,%d", t.X, t.Y, t.Ring, t.Ring01)
}

// DecValue converts SSMDB2 Ring01 (tenths of a ring, 109 = 10.9).
// A row that only filled Ring falls back to that whole-ring value.
func DecValue(ring, ring01 int) float64 {
	tenths := ring01
	if tenths <= 0 && ring > 0 {
		tenths = ring * 10
	}
	if tenths < 0 {
		tenths = 0
	}
	if tenths > 109 {
		tenths = 109
	}
	return float64(tenths) / 10
}

// DiscType maps a Meyton discipline name, then the leading distance digit
// of DisziplinID (4/5/6 are 50 m and beyond, treated as smallbore).
func DiscType(s Scheibe) string {
	l := strings.ToLower(s.Disziplin)
	switch {
	case strings.Contains(l, "pistole") || strings.Contains(l, "luftpistole"):
		return "LP"
	case strings.Contains(l, "kleinkaliber") || strings.Contains(l, "kk"):
		return "KK"
	case strings.Contains(l, "luftgewehr") || strings.Contains(l, "gewehr"):
		return "LG"
	}
	switch distanceDigit(s.DisziplinID) {
	case 4, 5, 6:
		return "KK"
	default:
		return "LG"
	}
}

func distanceDigit(id int) int {
	if id <= 0 {
		return 0
	}
	s := strconv.Itoa(id)
	return int(s[0] - '0')
}

// ShotCount is the last three digits of DisziplinID (the programme length).
func ShotCount(id int) int {
	if id < 1000 {
		return 0
	}
	n := id % 1000
	if n <= 0 || n > 200 {
		return 0
	}
	return n
}

// MenuLabel is the OpticScore programme string. The Masterdisplay reads the shot
// count from the word "Schuss", so a Meyton name without it gains the count
// from DisziplinID.
func MenuLabel(s Scheibe) string {
	name := strings.TrimSpace(s.Disziplin)
	if name == "" {
		name = DiscType(s)
	}
	if state.ParseTotalShotsFromMenuItem(name) > 0 {
		return name
	}
	if n := ShotCount(s.DisziplinID); n > 0 {
		return fmt.Sprintf("%s %d Schuss", name, n)
	}
	return name
}

func shotAt(t Treffer) time.Time {
	if t.At.IsZero() {
		return time.Time{}
	}
	ms := t.Millis
	if ms < 0 {
		ms = 0
	}
	if ms > 999 {
		ms = 999
	}
	at := t.At.In(time.Local)
	return time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), ms*int(time.Millisecond), time.Local)
}

func shotOpts(s Scheibe, t Treffer) udp.ShotPacketOpts {
	dec := DecValue(t.Ring, t.Ring01)
	dist := math.Hypot(float64(t.X), float64(t.Y))
	opts := udp.ShotPacketOpts{
		Range:    s.Stand,
		X:        t.X,
		Y:        t.Y,
		Distance: dist,
		DecValue: dec,
		IsWarmup: t.Stellung == 0,
		Shooter:  strings.TrimSpace(s.First),
		Lastname: strings.TrimSpace(s.Last),
		Club:     strings.TrimSpace(s.Verein),
		Team:     strings.TrimSpace(s.Mannschaft),
		ShotAt:   shotAt(t),
		MenuItem: MenuLabel(s),
		DiscType: DiscType(s),
	}
	if s.Pass > 0 {
		opts.PassNumber = strconv.Itoa(s.Pass)
	}
	if s.VereinID > 0 {
		opts.ClubID = strconv.Itoa(s.VereinID)
	}
	return opts
}

// ShotPacket is one OpticScore Event/Shot datagram for this treffer.
func ShotPacket(s Scheibe, t Treffer) ([]byte, error) {
	return udp.BuildMeasuredShotPacket(shotOpts(s, t))
}

// RejectReason reports why a display listener would drop this shot.
// The packet is still sent; the coordinates stay the measured ones.
func RejectReason(s Scheibe, t Treffer) string {
	opts := shotOpts(s, t)
	sp := &state.ShotPayload{
		X: opts.X, Y: opts.Y, Distance: opts.Distance,
		FullValue: udp.FullValueOf(opts.DecValue),
		DecValue:  opts.DecValue,
		DiscType:  opts.DiscType,
	}
	if opts.MenuItem != "" {
		sp.MenuItem = &struct {
			MenuPointName string `json:"MenuPointName"`
			MenuItemName  string `json:"MenuItemName"`
		}{MenuItemName: opts.MenuItem}
	}
	if err := udp.ValidateShot(sp); err != nil {
		return err.Error()
	}
	return ""
}

// LanePacket is an Event/Lane datagram so the name is on the stand before
// the first shot. The dashboard receives Lane on public and private trees;
// the shot datagram still carries the same shooter.
func LanePacket(s Scheibe, warmup bool) ([]byte, error) {
	obj := map[string]any{
		"Range":    s.Stand,
		"IsWarmup": warmup,
		"DiscType": DiscType(s),
		"MenuItem": map[string]any{"MenuItemName": MenuLabel(s)},
	}
	sh := map[string]any{}
	if first := strings.TrimSpace(s.First); first != "" {
		sh["Firstname"] = first
	}
	if last := strings.TrimSpace(s.Last); last != "" {
		sh["Lastname"] = last
	}
	if s.Pass > 0 {
		sh["Identification"] = strconv.Itoa(s.Pass)
	}
	club := map[string]any{}
	if name := strings.TrimSpace(s.Verein); name != "" {
		club["Name"] = name
	}
	if s.VereinID > 0 {
		club["ID"] = strconv.Itoa(s.VereinID)
	}
	if len(club) > 0 {
		sh["Club"] = club
	}
	if team := strings.TrimSpace(s.Mannschaft); team != "" {
		sh["Team"] = map[string]any{"Name": team}
	}
	if len(sh) > 0 {
		obj["Shooter"] = sh
	}
	msg := map[string]any{
		"MessageType": "Event",
		"MessageVerb": "Lane",
		"Ranges":      s.Stand,
		"Objects":     []any{obj},
	}
	return json.Marshal(msg)
}
