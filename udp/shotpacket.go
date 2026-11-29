package udp

import (
	"encoding/json"
	"math"
	"net"
	"time"

	"srdashboard/state"
)

// ShotPacketOpts describes one synthetic OpticScore Shot UDP payload.
type ShotPacketOpts struct {
	Range      int
	X          int
	Y          int
	Distance   float64
	DecValue   float64
	IsWarmup   bool
	Shooter    string
	Lastname   string
	Club       string
	Team       string
	PassNumber string    // Shooter.Identification
	ClubID     string    // Club.ID, Vereinsnummer
	ShotAt     time.Time // zero → omit ShotDateTime (server uses receive time)
	MenuItem   string
	DiscType   string // LG / LP / KK; empty → LG for synthetic packets
}

// BuildShotPacket returns JSON bytes for a DISAG Event/Shot message.
// A hole that fails ValidateShot is moved onto the teiler band so synthetic
// generators still produce a shot the listener will accept.
func BuildShotPacket(opts ShotPacketOpts) ([]byte, error) {
	return buildShotPacket(opts, true)
}

// BuildMeasuredShotPacket is the same envelope with the given coordinates
// kept. A Meyton measurement must not be moved onto a synthetic hole; the
// listener still validates on ingest.
func BuildMeasuredShotPacket(opts ShotPacketOpts) ([]byte, error) {
	return buildShotPacket(opts, false)
}

func buildShotPacket(opts ShotPacketOpts, relocate bool) ([]byte, error) {
	rng := opts.Range
	if rng <= 0 {
		rng = 1
	}
	x, y, dist := opts.X, opts.Y, opts.Distance
	if dist == 0 {
		dist = math.Hypot(float64(x), float64(y))
	}
	disc := opts.DiscType
	if disc == "" {
		disc = "LG"
	}
	probe := &state.ShotPayload{
		X: x, Y: y, Distance: dist,
		FullValue: FullValueOf(opts.DecValue),
		DecValue:  opts.DecValue,
		DiscType:  disc,
	}
	if err := ValidateShot(probe); err != nil && relocate {
		x, y, dist = PlaceShotForDisc(disc, opts.DecValue, opts.Range)
	}
	obj := map[string]any{
		"X":         x,
		"Y":         y,
		"Distance":  dist,
		"FullValue": FullValueOf(opts.DecValue),
		"DecValue":  opts.DecValue,
		"Range":     rng,
		"IsWarmup":  opts.IsWarmup,
		"IsHot":     !opts.IsWarmup,
		"DiscType":  disc,
	}
	if !opts.ShotAt.IsZero() {
		obj["ShotDateTime"] = state.FormatOpticScoreTime(opts.ShotAt)
	}
	if opts.Shooter != "" || opts.Lastname != "" || opts.Club != "" || opts.Team != "" || opts.PassNumber != "" || opts.ClubID != "" {
		sh := map[string]any{
			"Firstname": opts.Shooter,
			"Lastname":  opts.Lastname,
		}
		if opts.PassNumber != "" {
			sh["Identification"] = opts.PassNumber
		}
		club := map[string]any{}
		if opts.Club != "" {
			club["Name"] = opts.Club
		}
		if opts.ClubID != "" {
			club["ID"] = opts.ClubID
		}
		if len(club) > 0 {
			sh["Club"] = club
		}
		if opts.Team != "" {
			sh["Team"] = map[string]any{"Name": opts.Team}
		}
		obj["Shooter"] = sh
	}
	if opts.MenuItem != "" {
		obj["MenuItem"] = map[string]any{
			"MenuItemName": opts.MenuItem,
		}
	}
	msg := map[string]any{
		"MessageType": "Event",
		"MessageVerb": "Shot",
		"Ranges":      rng,
		"Objects":     []any{obj},
	}
	return json.Marshal(msg)
}

// SendShotPacket dials UDP and sends one shot packet.
func SendShotPacket(addr string, opts ShotPacketOpts) error {
	data, err := BuildShotPacket(opts)
	if err != nil {
		return err
	}
	return SendRawPacket(addr, data)
}

// SendRawPacket sends pre-built JSON to a UDP host:port (e.g. "127.0.0.1:5000").
func SendRawPacket(addr string, data []byte) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	udpAddr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	conn, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.Write(data)
	return err
}
