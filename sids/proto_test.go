package main

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"testing"
)

func putF32(b []byte, off int, v float32) {
	binary.LittleEndian.PutUint32(b[off:], math.Float32bits(v))
}

func TestParseRecordFloats(t *testing.T) {
	raw := make([]byte, recordSize)
	raw[1] = 3
	putF32(raw, 0x10, 1.5)
	putF32(raw, 0x14, -2.25)
	got := parseStream(raw)
	if len(got) != 1 || math.Abs(got[0].X-1.5) > 1e-6 || math.Abs(got[0].Y+2.25) > 1e-6 {
		t.Fatalf("got %v", got)
	}
}

func TestParseWrappedFrame(t *testing.T) {
	rec := make([]byte, recordSize)
	rec[1] = 5
	putF32(rec, 0x10, -4)
	putF32(rec, 0x14, 8)
	frame := make([]byte, 5+len(rec))
	frame[0] = 0x88
	binary.LittleEndian.PutUint32(frame[1:], uint32(len(rec)))
	copy(frame[5:], rec)
	got := parseStream(frame)
	if len(got) != 1 || got[0].X != -4 || got[0].Y != 8 {
		t.Fatalf("got %v", got)
	}
}

func TestFormatRecordLabels(t *testing.T) {
	raw := make([]byte, recordSize)
	raw[1] = 3
	binary.LittleEndian.PutUint16(raw[2:], 0x37)
	putF32(raw, 0x10, 1.5)
	putF32(raw, 0x14, -2.25)
	got := formatRecord(raw)
	if !strings.Contains(got, "sub=03") || !strings.Contains(got, "f32=1.5,-2.25") {
		t.Fatalf("got %s", got)
	}
}

func TestAimFrameMatchesLog(t *testing.T) {
	// IN 0xA3 from the 21:05 run, and the first finite point logged over UDP.
	a3, err := hex.DecodeString("ffffffff" + "f501f000" + "0000803f" + "00008041" + "2a2a2a2a2a2a2a2a" + "0300")
	if err != nil {
		t.Fatal(err)
	}
	f := aimFrameFromA3(a3)
	x, y := f.place(507.598, 230.284)
	if math.Abs(x-(230.284-240)) > 1e-9 || math.Abs(y-(507.598-501)) > 1e-9 {
		t.Fatalf("placed %v,%v, want target axes swapped", x, y)
	}
	if math.Abs(x) > 200 || math.Abs(y) > 200 {
		t.Fatalf("placed %v,%v outside the dashboard window", x, y)
	}
	// Extremes from the run summary must fit as well.
	for _, p := range [][2]float64{{414.664, 211.632}, {507.598, 244.934}} {
		x, y = f.place(p[0], p[1])
		if math.Abs(x) > 200 || math.Abs(y) > 200 {
			t.Fatalf("extreme %v placed %v,%v", p, x, y)
		}
	}
}

func TestShotMarkOnByte35(t *testing.T) {
	raw := make([]byte, recordSize)
	raw[1] = 5
	putF32(raw, 0x10, 477.8)
	putF32(raw, 0x14, 216.6)
	raw[0x35] = 0x04
	recs := parseStreamRecords(raw)
	if len(recs) != 1 || !recs[0].shot {
		t.Fatalf("shot %+v", recs)
	}
	raw[0x35] = 0
	recs = parseStreamRecords(raw)
	if len(recs) != 1 || recs[0].shot {
		t.Fatalf("plain %+v", recs)
	}
}

func TestParseIgnoresOtherSubtype(t *testing.T) {
	raw := make([]byte, recordSize)
	raw[1] = 1
	putF32(raw, 0x10, 1)
	putF32(raw, 0x14, 1)
	if got := parseStream(raw); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
