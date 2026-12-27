package wettkampf

import (
	"sort"
	"strconv"
	"strings"

	"srdashboard/state"
)

const (
	wpsShotLimit = 5
	wpsDiceCount = 9
	wpsBestCount = 3

	WpsCategoryMaennlich = "maennlich"
	WpsCategoryWeiblich  = "weiblich"
	WpsCategorySchueler  = "schueler"
)

// WpsShotView is one competition shot for the /wps UI.
type WpsShotView struct {
	FullValue int     `json:"fullValue"`
	DecValue  float64 `json:"decValue"`
}

// WpsRankingEntry is one ranked WPS start for /wps.
// The same shooter can occupy several rows when they shoot more than one Durchgang.
type WpsRankingEntry struct {
	Rank       int           `json:"rank"`
	Key        string        `json:"key"`
	Name       string        `json:"name"`
	Club       string        `json:"club"`
	Category   string        `json:"category"`
	Shots      []WpsShotView `json:"shots"`
	Best3Int   int           `json:"best3Int"`
	Dice       []int         `json:"dice"`
	DiceSum    int           `json:"diceSum"`
	Total      int           `json:"total"`
	HasWertung bool          `json:"hasWertung"`
	Durchgang  int           `json:"durchgang,omitempty"`
	Starts     int           `json:"starts,omitempty"`
}

func normalizeWpsCategory(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case WpsCategoryMaennlich, "m", "männlich":
		return WpsCategoryMaennlich
	case WpsCategoryWeiblich, "w":
		return WpsCategoryWeiblich
	case WpsCategorySchueler, "s", "schüler":
		return WpsCategorySchueler
	default:
		return ""
	}
}

func encodeIntCSV(vals []int) string {
	if len(vals) == 0 {
		return ""
	}
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ",")
}

func encodeFloatCSV(vals []float64) string {
	if len(vals) == 0 {
		return ""
	}
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = strconv.FormatFloat(round1(v), 'f', 1, 64)
	}
	return strings.Join(parts, ",")
}

func decodeIntCSV(s string, max int) []int {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for i, p := range parts {
		if max > 0 && i >= max {
			break
		}
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			out = append(out, 0)
			continue
		}
		out = append(out, n)
	}
	return out
}

func decodeFloatCSV(s string) []float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			out = append(out, 0)
			continue
		}
		out = append(out, round1(n))
	}
	return out
}

func clampDiceValue(v int) int {
	if v < 0 {
		return 0
	}
	if v > 6 {
		return 0
	}
	return v
}

func normalizeDice(vals []int) []int {
	out := make([]int, wpsDiceCount)
	for i := 0; i < wpsDiceCount && i < len(vals); i++ {
		out[i] = clampDiceValue(vals[i])
	}
	return out
}

func diceSum(vals []int) int {
	sum := 0
	for _, v := range vals {
		if v >= 1 && v <= 6 {
			sum += v
		}
	}
	return sum
}

func wpsShotsFromInts(full []int, dec []float64) []WpsShotView {
	n := len(full)
	if n > wpsShotLimit {
		n = wpsShotLimit
	}
	out := make([]WpsShotView, 0, n)
	for i := 0; i < n; i++ {
		d := float64(full[i])
		if i < len(dec) {
			d = dec[i]
		}
		out = append(out, WpsShotView{FullValue: full[i], DecValue: round1(d)})
	}
	return out
}

func best3IntFromFull(full []int) int {
	if len(full) == 0 {
		return 0
	}
	vals := append([]int(nil), full...)
	if len(vals) > wpsShotLimit {
		vals = vals[:wpsShotLimit]
	}
	sort.Slice(vals, func(i, j int) bool { return vals[i] > vals[j] })
	sum := 0
	for i := 0; i < len(vals) && i < wpsBestCount; i++ {
		sum += vals[i]
	}
	return sum
}

func extractWpsShots(snap state.RangeSnapshot) (full []int, dec []float64) {
	shots := competitionShots(snap)
	hotUsed := shotsHaveHot(shots) || shotsHaveHot(snap.WarmupShots)
	for _, s := range shots {
		if s.IsWarmup {
			continue
		}
		if hotUsed && !s.IsHot {
			continue
		}
		full = append(full, s.FullValue)
		dec = append(dec, round1(s.DecValue))
		if len(full) >= wpsShotLimit {
			break
		}
	}
	return full, dec
}

func (e *fileRoster) wpsDiceValues() []int {
	return normalizeDice(decodeIntCSV(e.WpsDice, wpsDiceCount))
}

func (e *fileAttempt) wpsDiceValues() []int {
	return normalizeDice(decodeIntCSV(e.WpsDice, wpsDiceCount))
}

func (e *fileAttempt) wpsShotFull() []int {
	return decodeIntCSV(e.WpsShotInts, wpsShotLimit)
}

func (e *fileAttempt) wpsShotDec() []float64 {
	vals := decodeFloatCSV(e.WpsShotDecs)
	full := e.wpsShotFull()
	if len(vals) == 0 && len(full) > 0 {
		vals = make([]float64, len(full))
		for i, v := range full {
			vals[i] = float64(v)
		}
	}
	if len(vals) > wpsShotLimit {
		vals = vals[:wpsShotLimit]
	}
	return vals
}

func (e *fileAttempt) refreshWpsTotals() {
	dice := e.wpsDiceValues()
	e.WpsDice = encodeIntCSV(dice)
	e.WpsDiceSum = diceSum(dice)
	full := e.wpsShotFull()
	e.WpsBest3Int = best3IntFromFull(full)
	e.WpsTotal = e.WpsBest3Int + e.WpsDiceSum
}

func (e *fileAttempt) storeWpsShots(full []int, dec []float64) {
	if len(full) > wpsShotLimit {
		full = full[:wpsShotLimit]
	}
	if len(dec) > wpsShotLimit {
		dec = dec[:wpsShotLimit]
	}
	e.WpsShotInts = encodeIntCSV(full)
	e.WpsShotDecs = encodeFloatCSV(dec)
	e.HasWertung = len(full) > 0
	e.refreshWpsTotals()
}

func (e *fileRoster) wpsShotFull() []int {
	return decodeIntCSV(e.WpsShotInts, wpsShotLimit)
}

func (e *fileRoster) wpsShotDec() []float64 {
	vals := decodeFloatCSV(e.WpsShotDecs)
	full := e.wpsShotFull()
	if len(vals) == 0 && len(full) > 0 {
		vals = make([]float64, len(full))
		for i, v := range full {
			vals[i] = float64(v)
		}
	}
	if len(vals) > wpsShotLimit {
		vals = vals[:wpsShotLimit]
	}
	return vals
}

func (e *fileRoster) refreshWpsTotals() {
	dice := e.wpsDiceValues()
	e.WpsDice = encodeIntCSV(dice)
	e.WpsDiceSum = diceSum(dice)
	full := e.wpsShotFull()
	e.WpsBest3Int = best3IntFromFull(full)
	e.WpsTotal = e.WpsBest3Int + e.WpsDiceSum
}

func (e *fileRoster) storeWpsShots(full []int, dec []float64) {
	if len(full) > wpsShotLimit {
		full = full[:wpsShotLimit]
	}
	if len(dec) > wpsShotLimit {
		dec = dec[:wpsShotLimit]
	}
	e.WpsShotInts = encodeIntCSV(full)
	e.WpsShotDecs = encodeFloatCSV(dec)
	e.refreshWpsTotals()
}

func wpsFieldsFrom(e fileRoster) (category string, shots []WpsShotView, dice []int, diceSumVal, best3, total int) {
	category = normalizeWpsCategory(e.WpsCategory)
	dice = e.wpsDiceValues()
	diceSumVal = diceSum(dice)
	full := e.wpsShotFull()
	dec := e.wpsShotDec()
	shots = wpsShotsFromInts(full, dec)
	best3 = best3IntFromFull(full)
	total = best3 + diceSumVal
	return
}

func wpsFieldsFromAttempt(e fileAttempt) (category string, shots []WpsShotView, dice []int, diceSumVal, best3, total int) {
	category = normalizeWpsCategory(e.WpsCategory)
	dice = e.wpsDiceValues()
	diceSumVal = diceSum(dice)
	full := e.wpsShotFull()
	dec := e.wpsShotDec()
	shots = wpsShotsFromInts(full, dec)
	best3 = best3IntFromFull(full)
	total = best3 + diceSumVal
	return
}

func attemptFromRoster(e fileRoster) fileAttempt {
	a := fileAttempt{
		Key:         e.Key,
		PersonKey:   e.Key,
		Name:        e.Name,
		Club:        e.Club,
		RangeNum:    e.RangeNum,
		Durchgang:   1,
		HasWertung:  e.HasWertung,
		WpsCategory: e.WpsCategory,
		WpsDice:     e.WpsDice,
		WpsShotInts: e.WpsShotInts,
		WpsShotDecs: e.WpsShotDecs,
	}
	a.refreshWpsTotals()
	return a
}

func (s *Store) seedAttemptsFromRosterLocked() {
	if s == nil || len(s.state.Attempts) > 0 || len(s.state.Roster) == 0 {
		return
	}
	s.state.Attempts = make([]fileAttempt, 0, len(s.state.Roster))
	for _, e := range s.state.Roster {
		s.state.Attempts = append(s.state.Attempts, attemptFromRoster(e))
	}
}

func (s *Store) rankingAttemptsLocked() []fileAttempt {
	s.seedAttemptsFromRosterLocked()
	if len(s.state.Attempts) > 0 {
		return s.state.Attempts
	}
	return nil
}

func (s *Store) attemptIndex(key string) int {
	for i := range s.state.Attempts {
		if s.state.Attempts[i].Key == key {
			return i
		}
	}
	return -1
}

func (s *Store) attemptIndexByResult(resultID string) int {
	if resultID == "" {
		return -1
	}
	for i := range s.state.Attempts {
		if s.state.Attempts[i].ResultID == resultID {
			return i
		}
	}
	return -1
}

func (s *Store) latestAttemptIndex(person string, rangeNum int) int {
	found := -1
	for i := range s.state.Attempts {
		a := s.state.Attempts[i]
		if a.PersonKey != person {
			continue
		}
		if rangeNum > 0 && a.RangeNum > 0 && a.RangeNum != rangeNum {
			continue
		}
		found = i
	}
	if found >= 0 {
		return found
	}
	// Same shooter may have moved to another lane for the next Durchgang.
	for i := range s.state.Attempts {
		if s.state.Attempts[i].PersonKey == person {
			found = i
		}
	}
	return found
}

func (s *Store) attemptCount(person string) int {
	n := 0
	for _, a := range s.state.Attempts {
		if a.PersonKey == person {
			n++
		}
	}
	return n
}

func (s *Store) previousCategory(person string) string {
	cat := ""
	for _, a := range s.state.Attempts {
		if a.PersonKey == person {
			if c := normalizeWpsCategory(a.WpsCategory); c != "" {
				cat = c
			}
		}
	}
	return cat
}

func wpsAttemptIsNewStart(a fileAttempt, snap state.RangeSnapshot, full []int, resultID string) bool {
	if resultID != "" && a.ResultID != "" && a.ResultID != resultID {
		return true
	}
	prevN := len(a.wpsShotFull())
	if prevN >= wpsShotLimit && len(full) < prevN {
		return true
	}
	if prevN >= wpsShotLimit && snap.IsWarmup && len(full) == 0 && (resultID == "" || a.ResultID == "" || a.ResultID != resultID) {
		return true
	}
	return false
}

func (s *Store) updateAttemptLocked(i int, snap state.RangeSnapshot, name, club string, full []int, dec []float64) {
	a := &s.state.Attempts[i]
	a.Name = name
	if club != "" {
		a.Club = club
	}
	if snap.RangeNum > 0 {
		a.RangeNum = snap.RangeNum
	}
	if id := strings.TrimSpace(snap.ResultID); id != "" {
		a.ResultID = id
	}
	if len(full) > 0 {
		a.storeWpsShots(full, dec)
	} else {
		a.refreshWpsTotals()
	}
}

func (s *Store) observeWpsAttemptLocked(snap state.RangeSnapshot, name, club string) {
	s.seedAttemptsFromRosterLocked()
	person := RosterKey(name, club)
	resultID := strings.TrimSpace(snap.ResultID)
	full, dec := extractWpsShots(snap)

	if i := s.attemptIndexByResult(resultID); i >= 0 {
		s.updateAttemptLocked(i, snap, name, club, full, dec)
		return
	}
	if i := s.latestAttemptIndex(person, snap.RangeNum); i >= 0 && !wpsAttemptIsNewStart(s.state.Attempts[i], snap, full, resultID) {
		s.updateAttemptLocked(i, snap, name, club, full, dec)
		return
	}

	n := s.attemptCount(person) + 1
	key := person
	if n > 1 {
		key = person + keySep + "d" + strconv.Itoa(n)
		if resultID != "" {
			key += keySep + resultID
		}
	}
	a := fileAttempt{
		Key:         key,
		PersonKey:   person,
		Name:        name,
		Club:        club,
		ResultID:    resultID,
		RangeNum:    snap.RangeNum,
		Durchgang:   n,
		WpsCategory: s.previousCategory(person),
	}
	if len(full) > 0 {
		a.storeWpsShots(full, dec)
	} else {
		a.refreshWpsTotals()
	}
	s.state.Attempts = append(s.state.Attempts, a)
}

func buildWpsRanking(attempts []fileAttempt) []WpsRankingEntry {
	starts := make(map[string]int, len(attempts))
	for _, e := range attempts {
		person := e.PersonKey
		if person == "" {
			person = RosterKey(e.Name, e.Club)
		}
		starts[person]++
	}
	entries := make([]WpsRankingEntry, 0, len(attempts))
	for _, e := range attempts {
		cat, shots, dice, dSum, best3, total := wpsFieldsFromAttempt(e)
		person := e.PersonKey
		if person == "" {
			person = RosterKey(e.Name, e.Club)
		}
		durchgang := e.Durchgang
		if durchgang < 1 {
			durchgang = 1
		}
		entries = append(entries, WpsRankingEntry{
			Key:        e.Key,
			Name:       e.Name,
			Club:       e.Club,
			Category:   cat,
			Shots:      shots,
			Best3Int:   best3,
			Dice:       dice,
			DiceSum:    dSum,
			Total:      total,
			HasWertung: e.HasWertung,
			Durchgang:  durchgang,
			Starts:     starts[person],
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Total != entries[j].Total {
			return entries[i].Total > entries[j].Total
		}
		if entries[i].Best3Int != entries[j].Best3Int {
			return entries[i].Best3Int > entries[j].Best3Int
		}
		if entries[i].Name != entries[j].Name {
			return entries[i].Name < entries[j].Name
		}
		if entries[i].Club != entries[j].Club {
			return entries[i].Club < entries[j].Club
		}
		return entries[i].Durchgang < entries[j].Durchgang
	})
	for i := range entries {
		entries[i].Rank = i + 1
	}
	return entries
}
