package scattfile

import (
	"bytes"
	"errors"
	"math"
	"os"
	"testing"
)

// Points observed on scattdb file 9431 (Basic, 200 Hz, break at sample 1628)
// and file 12852 (Expert, 240 Hz, break at sample 242).

func TestBasicPointsRoundTrip(t *testing.T) {
	s := Session{
		Kind:       KindBasic,
		Range:      1,
		SampleRate: 200,
		StartedMs:  1672531200000,
		Shots: []Shot{{
			BreakIndex: 1628,
			StartedMs:  1672531200000,
			Points: []Point{
				{X: 58.25, Y: -11.78, Index: 0, TMs: 1672531200000},
				{X: 58.12, Y: -11.77, Index: 1, TMs: 1672531200005},
				{X: 57.61, Y: -11.73, Index: 2, TMs: 1672531200010},
			},
		}},
	}
	b, err := Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("SQLite format 3\x00")) {
		t.Fatalf("header: %q", b[:16])
	}
	got, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindBasic || got.SampleRate != 200 || got.Shots[0].BreakIndex != 1628 {
		t.Fatalf("session %+v", got)
	}
	p := got.Shots[0].Points[0]
	if float32(p.X) != float32(58.25) || float32(p.Y) != float32(-11.78) || p.Index != 0 {
		t.Fatalf("first point %+v", p)
	}
	if float32(got.Shots[0].Points[2].X) != float32(57.61) || float32(got.Shots[0].Points[2].Y) != float32(-11.73) {
		t.Fatalf("third point %+v", got.Shots[0].Points[2])
	}
	if got.Kind.Extension() != ".scatt-basic" {
		t.Fatal(got.Kind.Extension())
	}
}

func TestExpertPointsRoundTrip(t *testing.T) {
	s := Session{
		Kind:       KindExpert,
		Range:      2,
		SampleRate: 240,
		StartedMs:  1764191322000,
		Shots: []Shot{{
			BreakIndex: 242,
			StartedMs:  1764191322000,
			Points: []Point{
				{X: 324.27, Y: 380.35, Index: 0, TMs: 1764191322000},
			},
		}},
	}
	b, err := Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindExpert || got.Kind.Extension() != ".scatt-expert" {
		t.Fatalf("kind %s %s", got.Kind, got.Kind.Extension())
	}
	if got.SampleRate != 240 || got.Shots[0].BreakIndex != 242 {
		t.Fatalf("%+v", got)
	}
	p := got.Shots[0].Points[0]
	if float32(p.X) != float32(324.27) || float32(p.Y) != float32(380.35) {
		t.Fatalf("point %+v", p)
	}
}

func TestTraceOverflowRoundTrip(t *testing.T) {
	pts := make([]Point, 2000)
	for i := range pts {
		pts[i] = Point{X: float64(i) / 10, Y: float64(i%17) - 8, TMs: 1_700_000_000_000 + int64(i)*5}
	}
	s := Session{
		Kind: KindBasic, Range: 1, SampleRate: 200, StartedMs: pts[0].TMs,
		Shots: []Shot{{BreakIndex: 1500, StartedMs: pts[0].TMs, Points: pts}},
	}
	b, err := Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Shots) != 1 || len(got.Shots[0].Points) != 2000 || got.Shots[0].BreakIndex != 1500 {
		t.Fatalf("shots %d break %d", len(got.Shots[0].Points), got.Shots[0].BreakIndex)
	}
	last := got.Shots[0].Points[1999]
	if float32(last.X) != float32(pts[1999].X) || float32(last.Y) != float32(pts[1999].Y) {
		t.Fatalf("last %+v", last)
	}
}

func TestVendorSQLiteDoesNotYieldPoints(t *testing.T) {
	// A real traces.data starts with 0x01. The known Basic coordinates are
	// appended so a mistaken text scan would still be visible.
	blob := append([]byte("SQLite format 3\x00"), 0x01)
	blob = append(blob, []byte(`{"x":58.25,"y":-11.78}`)...)
	_, err := Unmarshal(blob)
	if !errors.Is(err, ErrVendorTrace) {
		t.Fatalf("err %v", err)
	}
}

func TestInstalledBasicDecodes(t *testing.T) {
	p := os.ExpandEnv(`${LOCALAPPDATA}\SCATT Electronics\Scatt Basic\storage.dat`)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skip(err)
	}
	sess, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Shots) == 0 || sess.SampleRate < 50 {
		t.Fatalf("shots %d rate %d", len(sess.Shots), sess.SampleRate)
	}
	pt := sess.Shots[0].Points[0]
	if math.IsNaN(pt.X) || math.IsNaN(pt.Y) || math.IsInf(pt.X, 0) || math.IsInf(pt.Y, 0) {
		t.Fatalf("point %+v", pt)
	}
}

func TestPmaiShotListIsTheSixtyAims(t *testing.T) {
	b, err := os.ReadFile(`C:\src\private\pmai.scatt-basic`)
	if err != nil {
		t.Skip(err)
	}
	sess, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Kind != KindBasic || sess.SampleRate != 100 || len(sess.Shots) != 60 {
		t.Fatalf("kind %s rate %d shots %d", sess.Kind, sess.SampleRate, len(sess.Shots))
	}
	for i, sh := range sess.Shots {
		if len(sh.Points) < 100 || sh.BreakIndex < 0 || sh.BreakIndex >= len(sh.Points) {
			t.Fatalf("shot %d points %d break %d", i+1, len(sh.Points), sh.BreakIndex)
		}
	}
	hole := sess.Shots[0].Points[sess.Shots[0].BreakIndex]
	if math.Hypot(hole.X, hole.Y) > 5 {
		t.Fatalf("first hole %+v", hole)
	}
}

func TestMeasureRateIgnoresSamePacket(t *testing.T) {
	pts := []Point{
		{TMs: 1000},
		{TMs: 1000},
		{TMs: 1010},
		{TMs: 1010},
		{TMs: 1020},
	}
	if got := MeasureRate(pts); got != 100 {
		t.Fatalf("rate %d", got)
	}
}

func TestVendorPropsRoundTrip(t *testing.T) {
	in := VendorProps{
		"creator":                  "scattbasic",
		"creator-version":          "20.05.31",
		"creator-platform":         "windows",
		"creator-platform-version": "10",
		"creator-architecture":     "i386",
		"creator-sensor-id":        "ECBDBC1D",
	}
	raw, err := EncodeVendorProps(in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeVendorProps(raw)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range in {
		if got[k] != v {
			t.Fatalf("%s = %q", k, got[k])
		}
	}
	if !bytes.Contains([]byte(VendorSchema), []byte("traces")) || !bytes.Contains([]byte(VendorSchema), []byte("data BLOB")) {
		t.Fatal("schema missing trace blob")
	}
}
