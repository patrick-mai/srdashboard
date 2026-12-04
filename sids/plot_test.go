package main

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestSeriesAndBahnPNG(t *testing.T) {
	raw := make([]byte, recordSize)
	raw[1] = 3
	binary.LittleEndian.PutUint16(raw[4:], 420)
	binary.LittleEndian.PutUint16(raw[6:], 180)
	binary.LittleEndian.PutUint32(raw[0x10:], math.Float32bits(1.5))
	binary.LittleEndian.PutUint32(raw[0x14:], math.Float32bits(-2.25))
	binary.LittleEndian.PutUint16(raw[0x2a:], 0x800+10)
	binary.LittleEndian.PutUint16(raw[0x2c:], 0x800-4)
	f32s, w4s, angs := seriesFrom([][]byte{raw})
	if len(f32s) != 1 || f32s[0].X != float64(float32(-2.25)) || f32s[0].Y != float64(float32(1.5)) {
		t.Fatalf("f32 %+v", f32s)
	}
	empty := make([]byte, recordSize)
	empty[1] = 5
	binary.LittleEndian.PutUint32(empty[0x10:], 0x7fffffff)
	binary.LittleEndian.PutUint32(empty[0x14:], 0x7fffffff)
	binary.LittleEndian.PutUint16(empty[4:], 999)
	_, w4empty, angEmpty := seriesFrom([][]byte{empty})
	if len(w4empty) != 0 || len(angEmpty) != 0 {
		t.Fatalf("empty record plotted w4 %d ang %d", len(w4empty), len(angEmpty))
	}
	if len(w4s) != 1 || w4s[0].X != 420 || w4s[0].Y != 180 || len(angs) != 1 || angs[0].X != 10 || angs[0].Y != -4 {
		t.Fatalf("w4 %+v ang %+v", w4s, angs)
	}
	path := filepath.Join(t.TempDir(), "sids-bahn.png")
	if err := writeBahnPNG(path, f32s, w4s, angs); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() < 100 {
		t.Fatalf("png %v size %d", err, st.Size())
	}
	if err := writeBahnPNG(path, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
}
