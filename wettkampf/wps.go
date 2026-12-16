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

// WpsRankingEntry is one ranked shooter for /wps.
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

func buildWpsRanking(roster []fileRoster) []WpsRankingEntry {
	entries := make([]WpsRankingEntry, 0, len(roster))
	for _, e := range roster {
		cat, shots, dice, dSum, best3, total := wpsFieldsFrom(e)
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
		return entries[i].Club < entries[j].Club
	})
	for i := range entries {
		entries[i].Rank = i + 1
	}
	return entries
}
