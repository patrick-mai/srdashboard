package scattfile

import (
	"encoding/binary"
	"errors"
	"math"
)

var errTrace = errors.New("scattfile: spur nicht lesbar")

// traceKey is the byte string Scatt Basic 20.05.31 folds into traces.data
// after qCompress. The same bytes are in Scatt Expert of that version.
var traceKey = []byte{0x43, 0xFD, 0x15, 0xE8, 0x92, 0xAD, 0xE0, 0xAD, 0xF3, 0x96}

const (
	traceMagic = 0x0A0B0C0D
	traceKind  = 0x10000010
)

// encodeTrace writes one aim the way Scatt stores traces.data.
// The third component of each point is Point.Z. The per-sample trigger word
// Scatt sometimes stores is omitted, which is what every local file does.
func encodeTrace(pts []Point) ([]byte, error) {
	if len(pts) > 65535 {
		pts = pts[len(pts)-65535:]
	}
	plain := make([]byte, 0, 15+len(pts)*12)
	plain = appendU32(plain, traceMagic)
	plain = appendU32(plain, traceKind)
	plain = appendU32(plain, 1)
	plain = appendU16(plain, uint16(len(pts)))
	plain = append(plain, 1) // third float is present
	for _, p := range pts {
		plain = appendF32(plain, p.X)
		plain = appendF32(plain, p.Y)
		plain = appendF32(plain, p.Z)
	}
	comp, err := qCompress(plain)
	if err != nil {
		return nil, err
	}
	sum := qChecksum(comp)
	raw := make([]byte, 1+2+len(comp))
	// A leading byte, any value, is mixed in so two equal aims do not
	// produce the same blob. Zero keeps the file deterministic.
	raw[0] = 0
	binary.BigEndian.PutUint16(raw[1:3], sum)
	copy(raw[3:], comp)
	mixed := encryptTrace(raw)
	out := make([]byte, 1+len(mixed))
	out[0] = 1
	copy(out[1:], mixed)
	return out, nil
}

func decodeTrace(b []byte) ([]Point, error) {
	if len(b) < 8 || b[0] != 1 {
		return nil, errTrace
	}
	raw := decryptTrace(b[1:])
	if len(raw) < 8 {
		return nil, errTrace
	}
	raw = raw[1:] // the leading mix byte
	sum := binary.BigEndian.Uint16(raw[:2])
	comp := raw[2:]
	if qChecksum(comp) != sum {
		return nil, errTrace
	}
	plain, err := qUncompress(comp)
	if err != nil {
		return nil, errTrace
	}
	return parseTrace(plain)
}

func parseTrace(plain []byte) ([]Point, error) {
	if len(plain) < 15 {
		return nil, errTrace
	}
	if binary.BigEndian.Uint32(plain[0:4]) != traceMagic {
		return nil, errTrace
	}
	if binary.BigEndian.Uint32(plain[4:8]) != traceKind {
		return nil, errTrace
	}
	if binary.BigEndian.Uint32(plain[8:12]) != 1 {
		return nil, errTrace
	}
	n := int(binary.BigEndian.Uint16(plain[12:14]))
	flags := plain[14]
	o := 15
	pts := make([]Point, 0, n)
	for i := 0; i < n; i++ {
		if o+8 > len(plain) {
			return nil, errTrace
		}
		x := float64(byteOrderF32(plain[o:]))
		y := float64(byteOrderF32(plain[o+4:]))
		o += 8
		var z float64
		if flags&1 != 0 {
			if o+4 > len(plain) {
				return nil, errTrace
			}
			z = float64(byteOrderF32(plain[o:]))
			o += 4
		}
		if flags&2 != 0 {
			if o+2 > len(plain) {
				return nil, errTrace
			}
			o += 2
		}
		pts = append(pts, Point{X: x, Y: y, Z: z, Index: i})
	}
	return pts, nil
}

// encryptTrace folds the key in. Each output byte becomes the state of the
// next byte, which is how Scatt Basic writes the blob.
func encryptTrace(in []byte) []byte {
	out := make([]byte, len(in))
	var state byte
	for i, c := range in {
		out[i] = state ^ traceKey[i%len(traceKey)] ^ c
		state = out[i]
	}
	return out
}

// decryptTrace is the inverse. The state is the previous ciphertext byte.
func decryptTrace(in []byte) []byte {
	out := make([]byte, len(in))
	var state byte
	for i, c := range in {
		out[i] = state ^ traceKey[i%len(traceKey)] ^ c
		state = c
	}
	return out
}

func qChecksum(data []byte) uint16 {
	var tbl = [16]uint16{
		0x0000, 0x1081, 0x2102, 0x3183, 0x4204, 0x5285, 0x6306, 0x7387,
		0x8408, 0x9489, 0xA50A, 0xB58B, 0xC60C, 0xD68D, 0xE70E, 0xF78F,
	}
	crc := uint16(0xFFFF)
	for _, c := range data {
		crc = ((crc >> 4) & 0x0FFF) ^ tbl[((crc^uint16(c))&15)]
		crc = ((crc >> 4) & 0x0FFF) ^ tbl[((crc^uint16(c>>4))&15)]
	}
	return ^crc
}

func appendU32(b []byte, v uint32) []byte {
	var a [4]byte
	binary.BigEndian.PutUint32(a[:], v)
	return append(b, a[:]...)
}

func appendU16(b []byte, v uint16) []byte {
	var a [2]byte
	binary.BigEndian.PutUint16(a[:], v)
	return append(b, a[:]...)
}

func appendF32(b []byte, v float64) []byte {
	var a [4]byte
	binary.BigEndian.PutUint32(a[:], math.Float32bits(float32(v)))
	return append(b, a[:]...)
}

func byteOrderF32(b []byte) float32 {
	return math.Float32frombits(binary.BigEndian.Uint32(b[:4]))
}
