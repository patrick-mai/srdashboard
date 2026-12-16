package main

import (
	"encoding/binary"
	"fmt"
	"math"
)

const recordSize = 0x37

// parseStream turns one bulk read into aim points.
// SCATT Basic wraps some firmware versions as 0x88 plus a little-endian
// length. The sensor record itself is 55 bytes: type 0, subtype 2, 3 or 5.
// The float32 pair at offset 16 is the aim Basic copies into the sample.
type rawPoint struct {
	p    point
	raw  []byte
	shot bool
}

func parseStream(b []byte) []point {
	recs := parseStreamRecords(b)
	out := make([]point, len(recs))
	for i, rec := range recs {
		out[i] = rec.p
	}
	return out
}

func parseStreamRecords(b []byte) []rawPoint {
	var out []rawPoint
	for len(b) > 0 {
		if b[0] == 0x88 && len(b) >= 5 {
			n := int(binary.LittleEndian.Uint32(b[1:5]))
			if n < 0 || 5+n > len(b) {
				break
			}
			if p, ok := parseRecord(b[5 : 5+n]); ok {
				rec := b[5 : 5+n]
				out = append(out, rawPoint{p: p, raw: append([]byte(nil), rec...), shot: shotMark(rec)})
			}
			b = b[5+n:]
			continue
		}
		if p, ok := parseRecord(b); ok {
			n := recordSize
			if len(b) < n {
				n = len(b)
			}
			out = append(out, rawPoint{p: p, raw: append([]byte(nil), b[:n]...), shot: shotMark(b[:n])})
			if len(b) < recordSize {
				break
			}
			b = b[recordSize:]
			continue
		}
		break
	}
	return out
}

// aimFrame is the optical center Basic takes from IN 0xA3 (words at
// offset 4 and 6) and publishes as opticalCenter. The sample float is
// copied unchanged. The point on the target is the offset from that center.
type aimFrame struct {
	x, y float64
}

func aimFrameFromA3(a3 []byte) aimFrame {
	f := aimFrame{x: float64(0x01F5), y: float64(0x00F0)}
	if len(a3) >= 8 {
		f.x = float64(binary.LittleEndian.Uint16(a3[4:6]))
		f.y = float64(binary.LittleEndian.Uint16(a3[6:8]))
	}
	return f
}

// place centers the sample and turns it onto the target. The sensor pair is
// rotated against the target: moving left draws downward and moving up draws
// to the right. Target X is the centered second float, target Y the first.
func (f aimFrame) place(x, y float64) (float64, float64) {
	return y - f.y, x - f.x
}

// liveAim is set from the sensor's A3 reply before points are stored.
// The zero frame leaves coordinates unchanged, which the tests rely on.
var liveAim aimFrame

func placePoints(pts []point) []point {
	if liveAim.x == 0 && liveAim.y == 0 {
		return pts
	}
	for i := range pts {
		pts[i].X, pts[i].Y = liveAim.place(pts[i].X, pts[i].Y)
	}
	return pts
}

func parseRecord(b []byte) (point, bool) {
	if len(b) < recordSize || b[0] != 0 {
		return point{}, false
	}
	switch b[1] {
	case 2, 3, 5:
	default:
		return point{}, false
	}
	x := math.Float32frombits(binary.LittleEndian.Uint32(b[0x10:0x14]))
	y := math.Float32frombits(binary.LittleEndian.Uint32(b[0x14:0x18]))
	if math.IsNaN(float64(x)) || math.IsNaN(float64(y)) || math.IsInf(float64(x), 0) || math.IsInf(float64(y), 0) {
		return point{}, false
	}
	return point{X: float64(x), Y: float64(y)}, true
}

// shotMark is the sample Basic treats as the shot. Byte 0x35 is 4 for one
// or two samples while the aim float stays valid and the trace continues.
func shotMark(b []byte) bool {
	return len(b) > 0x35 && b[0x35] == 0x04
}

// formatRecord labels the fields Basic reads from one sensor packet.
// The hex dump next to it is the raw bytes; these names are the working guess.
func formatRecord(b []byte) string {
	if len(b) == 0 {
		return "leer"
	}
	note := ""
	head := b
	if b[0] == 0x88 && len(b) >= 5 {
		n := int(binary.LittleEndian.Uint32(b[1:5]))
		note = fmt.Sprintf("rahmen88 len=%d ", n)
		head = b[5:]
	}
	if len(head) < recordSize {
		return fmt.Sprintf("%slen=%d erste=%02x", note, len(b), b[0])
	}
	x := math.Float32frombits(binary.LittleEndian.Uint32(head[0x10:0x14]))
	y := math.Float32frombits(binary.LittleEndian.Uint32(head[0x14:0x18]))
	w2a := int(binary.LittleEndian.Uint16(head[0x2a:0x2c])) - 0x800
	w2c := int(binary.LittleEndian.Uint16(head[0x2c:0x2e])) - 0x800
	return fmt.Sprintf("%styp=%02x sub=%02x b12=%d wort2=%d wortA=%d f32=%g,%g w2a=%d w2c=%d",
		note,
		head[0], head[1], head[12],
		binary.LittleEndian.Uint16(head[2:4]),
		binary.LittleEndian.Uint16(head[0x0a:0x0c]),
		x, y, w2a, w2c)
}
