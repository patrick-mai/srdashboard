package udp

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"srdashboard/state"
)

func TestBuildShotPacketDISAGShape(t *testing.T) {
	at := time.Date(2026, 6, 17, 14, 30, 0, 200_000_000, time.Local)
	data, err := BuildShotPacket(ShotPacketOpts{
		Range: 2, X: 50, Y: -30, DecValue: 9.8, ShotAt: at, Shooter: "Tester",
	})
	if err != nil {
		t.Fatal(err)
	}
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	if msg.MessageType != "Event" || msg.MessageVerb != "Shot" || msg.Ranges != 2 {
		t.Fatalf("envelope: %+v", msg)
	}
	var shot state.ShotPayload
	if err := json.Unmarshal(msg.Objects[0], &shot); err != nil {
		t.Fatal(err)
	}
	if shot.Range != 2 || shot.DecValue != 9.8 || shot.FullValue != 9 {
		t.Fatalf("shot: %+v", shot)
	}
	parsed, ok := shot.EventTime()
	if !ok || !parsed.Equal(at) {
		t.Fatalf("ShotDateTime: got %v ok=%v", parsed, ok)
	}
}

func TestBuildShotPacketClubAndTeam(t *testing.T) {
	data, err := BuildShotPacket(ShotPacketOpts{
		Range: 1, DecValue: 10.2, Shooter: "Anna", Lastname: "Müller",
		Club: "SV Adler", Team: "Adler I", MenuItem: "LG 40 Schuss",
	})
	if err != nil {
		t.Fatal(err)
	}
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	var shot state.ShotPayload
	if err := json.Unmarshal(msg.Objects[0], &shot); err != nil {
		t.Fatal(err)
	}
	if shot.Shooter == nil || shot.Shooter.Lastname != "Müller" {
		t.Fatalf("name %#v", shot.Shooter)
	}
	if shot.Shooter.Club == nil || shot.Shooter.Club.Name != "SV Adler" {
		t.Fatalf("club %#v", shot.Shooter.Club)
	}
	if shot.Shooter.Team == nil || shot.Shooter.Team.Name != "Adler I" {
		t.Fatalf("team %#v", shot.Shooter.Team)
	}
	if shot.MenuItem == nil || shot.MenuItem.MenuItemName != "LG 40 Schuss" {
		t.Fatalf("menu %#v", shot.MenuItem)
	}
}

func TestBuildShotPacketPassAndClubNumber(t *testing.T) {
	data, err := BuildShotPacket(ShotPacketOpts{
		Range: 1, DecValue: 10.2, Shooter: "Anna", Lastname: "Müller",
		Club: "SV Dinker", Team: "Dinker 1", PassNumber: "10712211", ClubID: "5712",
	})
	if err != nil {
		t.Fatal(err)
	}
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	var shot state.ShotPayload
	if err := json.Unmarshal(msg.Objects[0], &shot); err != nil {
		t.Fatal(err)
	}
	if string(shot.Shooter.Identification) != "10712211" {
		t.Fatalf("pass %q", shot.Shooter.Identification)
	}
	if shot.Shooter.Club == nil || string(shot.Shooter.Club.ID) != "5712" || shot.Shooter.Club.Name != "SV Dinker" {
		t.Fatalf("club %#v", shot.Shooter.Club)
	}
}

func TestBuildShotPacketLPUsesPistolBand(t *testing.T) {
	x, y, d := PlaceShotForDisc("LP", 9.6, 7)
	data, err := BuildShotPacket(ShotPacketOpts{
		Range: 1, X: x, Y: y, Distance: d, DecValue: 9.6, DiscType: "LP", MenuItem: "LP 40 Schuss",
	})
	if err != nil {
		t.Fatal(err)
	}
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	var shot state.ShotPayload
	if err := json.Unmarshal(msg.Objects[0], &shot); err != nil {
		t.Fatal(err)
	}
	if err := ValidateShot(&shot); err != nil {
		t.Fatalf("LP packet invalid: %v D=%.1f", err, shot.Distance)
	}
	if shot.DiscType != "LP" {
		t.Fatalf("disc %q", shot.DiscType)
	}
}

func TestBuildMeasuredShotPacketKeepsCoordinates(t *testing.T) {
	data, err := BuildMeasuredShotPacket(ShotPacketOpts{
		Range: 1, X: 5000, Y: -4000, Distance: math.Hypot(5000, 4000), DecValue: 10.9,
	})
	if err != nil {
		t.Fatal(err)
	}
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	var shot state.ShotPayload
	if err := json.Unmarshal(msg.Objects[0], &shot); err != nil {
		t.Fatal(err)
	}
	if shot.X != 5000 || shot.Y != -4000 {
		t.Fatalf("measured hole moved to %d,%d", shot.X, shot.Y)
	}
}
