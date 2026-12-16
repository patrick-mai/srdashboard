package scattfile

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"sort"
)

// VendorSchema is the SQLite layout of a Scatt Basic storage.dat
// (user_version 5). Scatt Expert uses the same four tables. The aim is
// traces.data; see encodeTrace.
const VendorSchema = `
CREATE TABLE persons (
    person_id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    name_uppercase TEXT NOT NULL,
    UNIQUE (name_uppercase)
);
CREATE TABLE sessions (
    session_id INTEGER PRIMARY KEY,
    uuid VARCHAR(38) NOT NULL,
    person_id INTEGER NOT NULL,
    target_uuid VARCHAR(38) NOT NULL,
    distanceUnits INTEGER NOT NULL DEFAULT 2,
    distance REAL NOT NULL,
    caliberUnits INTEGER NOT NULL DEFAULT 1,
    caliber REAL NOT NULL,
    timer INTEGER NOT NULL,
    shot_count INTEGER NOT NULL,
    match_shot_count INTEGER NOT NULL,
    sample_rate INTEGER NOT NULL,
    position INTEGER NOT NULL,
    comments TEXT,
    properties BLOB NOT NULL,
    result INTEGER,
    F INTEGER NOT NULL DEFAULT 0,
    UNIQUE(uuid),
    FOREIGN KEY(person_id) REFERENCES persons (person_id)
);
CREATE TABLE shots (
    shot_id INTEGER PRIMARY KEY,
    trace_id INTEGER NOT NULL,
    timer INTEGER NOT NULL,
    trace_offset INTEGER NOT NULL,
    phase REAL,
    match_shot INTEGER NOT NULL DEFAULT 1,
    deleted INTEGER NOT NULL DEFAULT 0,
    favorite INTEGER NOT NULL DEFAULT 0,
    missed INTEGER NOT NULL,
    comments TEXT,
    properties BLOB NOT NULL,
    FOREIGN KEY(trace_id) REFERENCES traces (trace_id)
);
CREATE TABLE traces (
    trace_id INTEGER PRIMARY KEY,
    session_id INTEGER NOT NULL,
    timer INTEGER NOT NULL,
    timer_enter INTEGER NOT NULL DEFAULT -1,
    data BLOB NOT NULL,
    properties BLOB NOT NULL,
    FOREIGN KEY(session_id) REFERENCES sessions (session_id)
);
`

// VendorProps is the Qt map stored, zlib-compressed, in the properties blobs.
// Keys seen in Scatt Basic 20.05.31: creator, creator-version,
// creator-platform, creator-platform-version, creator-architecture,
// creator-sensor-id.
type VendorProps map[string]string

// EncodeVendorProps writes the Qt map the way Scatt stores it: qCompress,
// which is the uncompressed size as a big-endian uint32 followed by zlib.
func EncodeVendorProps(p VendorProps) ([]byte, error) {
	plain, err := encodePropMap(p)
	if err != nil {
		return nil, err
	}
	return qCompress(plain)
}

// DecodeVendorProps reads a properties blob written by qCompress.
func DecodeVendorProps(b []byte) (VendorProps, error) {
	plain, err := qUncompress(b)
	if err != nil {
		return nil, err
	}
	return decodePropMap(plain)
}

// qCompress is Qt's qCompress at level 1: four big-endian bytes of the
// uncompressed size, then a zlib stream.
func qCompress(plain []byte) ([]byte, error) {
	var z bytes.Buffer
	w, err := zlib.NewWriterLevel(&z, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(plain); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	out := make([]byte, 4+z.Len())
	binary.BigEndian.PutUint32(out[:4], uint32(len(plain)))
	copy(out[4:], z.Bytes())
	return out, nil
}

func qUncompress(b []byte) ([]byte, error) {
	if len(b) < 4 {
		return nil, fmt.Errorf("scattfile: komprimat zu kurz")
	}
	n := binary.BigEndian.Uint32(b[:4])
	if n > 32<<20 {
		return nil, fmt.Errorf("scattfile: komprimat zu gross")
	}
	r, err := zlib.NewReader(bytes.NewReader(b[4:]))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	plain, err := io.ReadAll(io.LimitReader(r, int64(n)+1))
	if err != nil {
		return nil, err
	}
	if uint32(len(plain)) != n {
		return nil, fmt.Errorf("scattfile: komprimat länge")
	}
	return plain, nil
}

func encodePropMap(p VendorProps) ([]byte, error) {
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	// Qt writes the map in key order.
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.Write([]byte{0x0a, 0x0b, 0x0c, 0x0d})
	putU32(&buf, 15) // QDataStream version written by Scatt Basic 20.05.31
	putU32(&buf, uint32(len(keys)))
	for _, k := range keys {
		if err := putQString(&buf, k); err != nil {
			return nil, err
		}
		putU32(&buf, 10) // QString
		buf.WriteByte(0) // not null
		if err := putQString(&buf, p[k]); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

func decodePropMap(b []byte) (VendorProps, error) {
	if len(b) < 12 || !bytes.Equal(b[:4], []byte{0x0a, 0x0b, 0x0c, 0x0d}) {
		return nil, fmt.Errorf("scattfile: properties kopf")
	}
	o := 4
	if _, err := takeU32(b, &o); err != nil {
		return nil, err
	}
	n, err := takeU32(b, &o)
	if err != nil {
		return nil, err
	}
	out := make(VendorProps, n)
	for i := uint32(0); i < n; i++ {
		key, err := takeQString(b, &o)
		if err != nil {
			return nil, err
		}
		typ, err := takeU32(b, &o)
		if err != nil {
			return nil, err
		}
		if o >= len(b) {
			return nil, fmt.Errorf("scattfile: properties abgeschnitten")
		}
		isnull := b[o]
		o++
		if isnull != 0 {
			continue
		}
		if typ != 10 {
			return nil, fmt.Errorf("scattfile: properties typ %d", typ)
		}
		val, err := takeQString(b, &o)
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

func putQString(buf *bytes.Buffer, s string) error {
	enc := utf16BE(s)
	putU32(buf, uint32(len(enc)))
	buf.Write(enc)
	return nil
}

func takeQString(b []byte, o *int) (string, error) {
	n, err := takeU32(b, o)
	if err != nil {
		return "", err
	}
	if int(n) < 0 || *o+int(n) > len(b) || n%2 != 0 {
		return "", fmt.Errorf("scattfile: zeichenkette")
	}
	s := utf16BEDecode(b[*o : *o+int(n)])
	*o += int(n)
	return s, nil
}

func putU32(buf *bytes.Buffer, v uint32) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	buf.Write(b[:])
}

func takeU32(b []byte, o *int) (uint32, error) {
	if *o+4 > len(b) {
		return 0, fmt.Errorf("scattfile: properties abgeschnitten")
	}
	v := binary.BigEndian.Uint32(b[*o : *o+4])
	*o += 4
	return v, nil
}

func utf16BE(s string) []byte {
	runes := []rune(s)
	out := make([]byte, len(runes)*2)
	for i, r := range runes {
		if r > 0xFFFF {
			r = 0xFFFD
		}
		binary.BigEndian.PutUint16(out[i*2:], uint16(r))
	}
	return out
}

func utf16BEDecode(b []byte) string {
	out := make([]rune, len(b)/2)
	for i := range out {
		out[i] = rune(binary.BigEndian.Uint16(b[i*2:]))
	}
	return string(out)
}
