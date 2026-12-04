// Package scattfile reads and writes a training file for one stand.
//
// The file is the SQLite document Scatt Basic and Scatt Expert open
// (tables persons, sessions, shots, traces, user_version 5). The aim sits in
// traces.data: a version byte, then the bytes Scatt mixes with its key, a
// checksum, and qCompress of the sample list. The extension is .scatt-basic
// or .scatt-expert. Every sample is stored, with its own time reconstructed
// from the trace timer and the sample rate, not the decimated UDP preview.
//
// A document that starts with SRDSCATT1 is the earlier JSON form and is still
// read, so a file saved before this layout still attaches.
package scattfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"time"
)

const Magic = "SRDSCATT1\n"

// Kind selects the file extension. Basic and Expert use the same document.
type Kind string

const (
	KindBasic  Kind = "basic"
	KindExpert Kind = "expert"
)

// ErrVendorTrace means the bytes are a SQLite file whose aim could not be
// read. The caller keeps the original bytes.
var ErrVendorTrace = errors.New("scattfile: Scatt-SQLite, Spur nicht lesbar")

// Point is one aim sample in millimetres from the target centre.
// Z is the third sample Scatt stores next to X and Y.
type Point struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Z       float64 `json:"z,omitempty"`
	Index   int     `json:"i"`
	TMs     int64   `json:"t"`
	Trigger int     `json:"g,omitempty"`
}

// Raw is one sensor record that produced a point. Hex is the raw bytes.
type Raw struct {
	Index int    `json:"i"`
	Hex   string `json:"h"`
}

// Shot is one aim, including the samples after the break.
type Shot struct {
	BreakIndex int      `json:"break"`
	StartedMs  int64    `json:"started"`
	BreachX    *float64 `json:"breachX,omitempty"`
	BreachY    *float64 `json:"breachY,omitempty"`
	Gen        int      `json:"gen,omitempty"`
	Points     []Point  `json:"points"`
	Raw        []Raw    `json:"raw,omitempty"`
}

// Session is one training on one stand.
type Session struct {
	Kind       Kind   `json:"kind"`
	Range      int    `json:"range"`
	SampleRate int    `json:"sampleRate"`
	StartedMs  int64  `json:"started"`
	SensorID   string `json:"sensorId,omitempty"`
	Shots      []Shot `json:"shots"`
}

// Extension is .scatt-basic or .scatt-expert.
func (k Kind) Extension() string {
	if k == KindExpert {
		return ".scatt-expert"
	}
	return ".scatt-basic"
}

// FileName is a stable name for one training. started is the first sample.
func FileName(started time.Time, rangeN int, kind Kind) string {
	if started.IsZero() {
		started = time.Now()
	}
	if rangeN < 1 {
		rangeN = 1
	}
	return started.Format("20060102-150405") + "-bahn" + strconv.Itoa(rangeN) + kind.Extension()
}

// Marshal writes a Scatt SQLite document.
func Marshal(s Session) ([]byte, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	return writeSQLite(s)
}

// Unmarshal reads a Scatt SQLite document. The earlier SRDSCATT1 JSON form is
// still accepted. A SQLite file whose aim blob does not decode returns
// ErrVendorTrace.
func Unmarshal(b []byte) (Session, error) {
	if bytes.HasPrefix(b, []byte("SQLite format 3\x00")) {
		return readSQLite(b)
	}
	rest, ok := bytes.CutPrefix(b, []byte(Magic))
	if !ok {
		return Session{}, errors.New("scattfile: kein Scatt-Dokument")
	}
	var s Session
	if err := json.Unmarshal(rest, &s); err != nil {
		return Session{}, err
	}
	if err := s.validate(); err != nil {
		return Session{}, err
	}
	return s, nil
}

func (s Session) validate() error {
	if s.Kind != KindBasic && s.Kind != KindExpert {
		return errors.New("scattfile: art fehlt")
	}
	if s.Range < 1 {
		return errors.New("scattfile: bahn fehlt")
	}
	if len(s.Shots) == 0 {
		return errors.New("scattfile: keine schüsse")
	}
	for _, sh := range s.Shots {
		if len(sh.Points) == 0 {
			return errors.New("scattfile: schuss ohne punkte")
		}
		for _, p := range sh.Points {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
				return errors.New("scattfile: punkt ungültig")
			}
		}
	}
	return nil
}

// MeasureRate reports the median gap between samples as a whole number of
// hertz. Gaps of zero (several samples in one packet) are ignored. Zero means
// the times do not determine a rate.
func MeasureRate(pts []Point) int {
	if len(pts) < 2 {
		return 0
	}
	dts := make([]float64, 0, len(pts)-1)
	for i := 1; i < len(pts); i++ {
		d := pts[i].TMs - pts[i-1].TMs
		if d > 0 {
			dts = append(dts, float64(d))
		}
	}
	if len(dts) == 0 {
		return 0
	}
	sort.Float64s(dts)
	med := dts[len(dts)/2]
	if med <= 0 {
		return 0
	}
	hz := int(math.Round(1000 / med))
	if hz < 1 {
		return 0
	}
	return hz
}
