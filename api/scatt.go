package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"srdashboard/scattfile"
	"srdashboard/state"
)

const maxScattBody = 32 << 20

// Scatt accepts a training file and serves it back. POST stores the bytes and,
// when the document is ours, attaches every sample to the matching shot.
// GET returns the stored file. With no file on disk it writes one from the
// aim currently on the stand.
func (h *Handlers) Scatt(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.postScatt(w, r)
	case http.MethodGet:
		h.getScatt(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *Handlers) postScatt(w http.ResponseWriter, r *http.Request) {
	rng, ok := scattRange(r)
	if !ok {
		http.Error(w, "bahn fehlt", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxScattBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "datei zu gross", http.StatusRequestEntityTooLarge)
		return
	}
	if len(body) == 0 {
		http.Error(w, "leere datei", http.StatusBadRequest)
		return
	}
	name := safeScattName(r.URL.Query().Get("name"))
	if name == "" {
		kind := scattfile.KindBasic
		if sess, err := scattfile.Unmarshal(body); err == nil {
			kind = sess.Kind
		}
		name = scattfile.FileName(time.Now(), rng, kind)
	}
	dir := filepath.Join(h.scattDir(), strconv.Itoa(rng))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		http.Error(w, "speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		http.Error(w, "speichern fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	if h.State != nil {
		if sess, err := scattfile.Unmarshal(body); err == nil {
			attachScatt(h.State, rng, sess)
		} else if !errors.Is(err, scattfile.ErrVendorTrace) {
			// A vendor SQLite file is stored and served byte for byte.
			// Anything else that is not our document is still kept on disk.
		}
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(name))
}

func (h *Handlers) getScatt(w http.ResponseWriter, r *http.Request) {
	rng, ok := scattRange(r)
	if !ok {
		http.Error(w, "bahn fehlt", http.StatusBadRequest)
		return
	}
	kind := scattfile.KindBasic
	if r.URL.Query().Get("kind") == string(scattfile.KindExpert) {
		kind = scattfile.KindExpert
	}
	fresh := r.URL.Query().Get("fresh") == "1"
	if !fresh {
		if name, body, ok := h.latestScatt(rng); ok {
			writeScatt(w, name, body)
			return
		}
	}
	if h.State == nil {
		http.Error(w, "noch keine spur", http.StatusNotFound)
		return
	}
	sess, ok := sessionFromLive(h.State, rng, kind)
	if !ok {
		http.Error(w, "noch keine spur", http.StatusNotFound)
		return
	}
	body, err := scattfile.Marshal(sess)
	if err != nil {
		http.Error(w, "schreiben fehlgeschlagen", http.StatusInternalServerError)
		return
	}
	// Not stored: the next click rebuilds from the live aim. A file sent by
	// SIDS or the app stays on disk and is what GET returns until then.
	writeScatt(w, scattfile.FileName(time.Now(), rng, kind), body)
}

func writeScatt(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *Handlers) scattDir() string {
	base := "."
	if h != nil && h.ConfigPath != "" {
		base = filepath.Dir(h.ConfigPath)
	}
	return filepath.Join(base, "scatt")
}

func (h *Handlers) latestScatt(rng int) (string, []byte, bool) {
	dir := filepath.Join(h.scattDir(), strconv.Itoa(rng))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, false
	}
	var name string
	var latest time.Time
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if safeScattName(e.Name()) == "" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if name == "" || info.ModTime().After(latest) {
			name = e.Name()
			latest = info.ModTime()
		}
	}
	if name == "" {
		return "", nil, false
	}
	body, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || len(body) == 0 {
		return "", nil, false
	}
	return name, body, true
}

func scattRange(r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.URL.Query().Get("range"))
	if err != nil || n < 1 || n > 999 {
		return 0, false
	}
	return n, true
}

func safeScattName(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "." || base == "" || strings.Contains(base, "..") {
		return ""
	}
	if !strings.HasSuffix(base, ".scatt-basic") && !strings.HasSuffix(base, ".scatt-expert") {
		return ""
	}
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '_':
		default:
			return ""
		}
	}
	return base
}

func attachScatt(ls *state.LiveState, rng int, sess scattfile.Session) {
	for _, sh := range sess.Shots {
		pts := make([]state.AimPoint, len(sh.Points))
		var end time.Time
		start := time.UnixMilli(sh.StartedMs)
		for i, p := range sh.Points {
			pts[i] = state.AimPoint{X: p.X, Y: p.Y}
			if p.TMs > 0 {
				end = time.UnixMilli(p.TMs)
			}
		}
		if end.IsZero() {
			end = start
		}
		ls.AttachFullAim(rng, sh.Gen, start, end, pts)
	}
}

func sessionFromLive(ls *state.LiveState, rng int, kind scattfile.Kind) (scattfile.Session, bool) {
	snap, ok := ls.RangeSnapshot(rng)
	if !ok {
		return scattfile.Session{}, false
	}
	var shots []scattfile.Shot
	seen := map[string]bool{}
	add := func(list []state.Shot) {
		for _, sh := range list {
			if len(sh.AimTrace) == 0 {
				continue
			}
			key := fmt.Sprintf("%d|%d|%d|%t", sh.ReceivedAt.UnixNano(), sh.X, sh.Y, sh.IsWarmup)
			if seen[key] {
				continue
			}
			seen[key] = true
			sc := scattfile.Shot{
				BreakIndex: len(sh.AimTrace) - 1,
				Points:     make([]scattfile.Point, len(sh.AimTrace)),
			}
			if !sh.ReceivedAt.IsZero() {
				sc.StartedMs = sh.ReceivedAt.UnixMilli()
			}
			x := float64(sh.X)
			y := float64(sh.Y)
			sc.BreachX = &x
			sc.BreachY = &y
			for i, p := range sh.AimTrace {
				sc.Points[i] = scattfile.Point{X: p.X, Y: p.Y, Index: i, TMs: sc.StartedMs}
			}
			shots = append(shots, sc)
		}
	}
	add(snap.WarmupShots)
	for _, series := range snap.SeriesShots {
		add(series)
	}
	add(snap.Shots)
	if len(shots) == 0 {
		return scattfile.Session{}, false
	}
	started := shots[0].StartedMs
	return scattfile.Session{
		Kind:       kind,
		Range:      rng,
		SampleRate: 0,
		StartedMs:  started,
		Shots:      shots,
	}, true
}
