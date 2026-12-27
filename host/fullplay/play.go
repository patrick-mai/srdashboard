package fullplay

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"srdashboard/state"
	"srdashboard/udp"
)

func playClassicRange(t *testing.T, h *Host) {
	t.Helper()
	for i := 1; i <= h.NumRanges; i++ {
		h.Fire(i, 10.4)
	}
	h.requireBothRangesPaint()
	vm := h.VM(1)
	if vm["kind"] != "display" {
		t.Fatalf("classic-range kind=%v", vm["kind"])
	}
}

func playAnalyse(t *testing.T, h *Host) {
	t.Helper()
	fireAnna := func(dec float64) {
		h.firePacket(1, dec, udp.ShotPacketOpts{
			Shooter:  "Anna",
			Lastname: "Müller",
			MenuItem: "LG 2 Schuss",
		})
	}
	fireAnna(10.4)
	fireAnna(9.2)
	first := h.Live.SessionResults()
	if len(first) != 1 || !first[0].Live || first[0].ShotNumber != 2 {
		t.Fatalf("first Analyse start = %+v", first)
	}
	oldID := first[0].ID

	fireAnna(8.0)
	list := h.Live.SessionResults()
	if len(list) != 2 {
		t.Fatalf("same shooter new start should archive, got %+v", list)
	}
	if !list[0].Live || list[0].ID == oldID || list[0].ShotNumber != 1 {
		t.Fatalf("new live = %+v (old %s)", list[0], oldID)
	}
	if list[1].Live || list[1].ID != oldID || list[1].ShotNumber != 2 {
		t.Fatalf("archived first start = %+v, want id %s", list[1], oldID)
	}
	_, snap, ok := h.Live.SessionResult(oldID)
	if !ok || snap.ShotNumber != 2 {
		t.Fatalf("SessionResult(%s) = ok=%v snap=%+v", oldID, ok, snap)
	}
	info, liveSnap, ok := h.Live.SessionResult("live-1")
	if !ok || !info.Live || info.ID == oldID || liveSnap.ShotNumber != 1 {
		t.Fatalf("live-1 alias = ok=%v info=%+v snap=%+v", ok, info, liveSnap)
	}

	h.Fire(2, 10.4)
	h.requireBothRangesPaint()
	if h.VM(1)["kind"] != "display" {
		t.Fatalf("analyse kind=%v", h.VM(1)["kind"])
	}
}

func playMunitionstest(t *testing.T, h *Host) {
	t.Helper()
	// Site overrides live in a gitignored config.xml. Snapshot it so the
	// scenario starts from an empty catalog and the Masterdisplay file is unchanged.
	cfg := filepath.Join(pluginsRoot(t), "munitionstest", "config.xml")
	original, readErr := os.ReadFile(cfg)
	t.Cleanup(func() {
		if readErr != nil {
			_ = os.Remove(cfg)
			return
		}
		_ = os.WriteFile(cfg, original, 0644)
	})
	for _, lot := range asSlice(h.VM(1)["lots"]) {
		pm, _ := lot.(map[string]any)
		if pm == nil {
			continue
		}
		h.Control("removeLot", map[string]any{"lotId": asInt(pm["id"])})
	}
	if h.VM(1)["mode"] != "per-range" {
		t.Fatalf("mode %v", h.VM(1)["mode"])
	}
	h.Control("addLot", map[string]any{"name": "R50", "rangeNum": 1})
	lots := asSlice(h.VM(2)["lots"])
	if len(lots) != 1 {
		t.Fatalf("range 2 lots = %v", h.VM(2)["lots"])
	}
	added, _ := lots[0].(map[string]any)
	lotID := asInt(added["id"])
	h.Control("selectLot", map[string]any{"rangeNum": 1, "lotId": lotID})
	h.Control("setWeapon", map[string]any{"rangeNum": 1, "lotId": lotID, "weapon": "Anschütz"})
	h.Fire(1, 10.5)
	h.Fire(2, 10.5)
	active := nest(h.VM(1), "active")
	if active == nil || asInt(active["shotCount"]) != 1 || asInt(active["abortSteps"]) != 0 {
		t.Fatalf("range 1 active = %#v", active)
	}
	if asString(active["weapon"]) != "Anschütz" {
		t.Fatalf("weapon %v", active["weapon"])
	}
	if h.VM(2)["active"] != nil {
		t.Fatalf("range 2 should not share the group: %#v", h.VM(2)["active"])
	}
	if asString(active["name"]) == "" || active["hasAbort"] != true {
		t.Fatalf("abort button missing: %#v", active)
	}
}

func playLudo(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	game := nest(h.VM(1), "game")
	if game == nil {
		t.Fatal("missing game view model")
	}
	arms := asInt(game["boardArms"])
	ring := asInt(game["ringSize"])
	if h.NumRanges < 4 {
		if arms != 4 {
			t.Fatalf("2/3-player Ludo boardArms=%d want 4 (classic cross, not a 2-point star)", arms)
		}
		if ring < 40 {
			t.Fatalf("2-player Ludo ringSize=%d want >= 40 fields", ring)
		}
	} else if ring < h.NumRanges*8 {
		t.Fatalf("Ludo ringSize=%d too small for %d players", ring, h.NumRanges)
	}
	h.requireBothRangesPaint()

	h.Fire(1, 10.0)
	for i := 0; i < 80 && h.phase([]string{"game", "phase"}) != "finished"; i++ {
		h.Fire(1, 10.5)
	}
	h.requirePhase([]string{"game", "phase"}, "finished")
	if asInt(nest(h.VM(1), "game")["winnerRange"]) != 1 {
		t.Fatalf("winner=%v want stand 1", nest(h.VM(1), "game")["winnerRange"])
	}
}

func playBarrikade(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	h.requireBothRangesPaint()
	prev := -1
	for i := 0; i < 80 && h.phase([]string{"game", "phase"}) != "finished"; i++ {
		game := nest(h.VM(1), "game")
		cell := 0
		for _, p := range asSlice(game["players"]) {
			pm, _ := p.(map[string]any)
			if asInt(pm["rangeNum"]) == 1 {
				cell = asInt(pm["cell"])
				break
			}
		}
		if cell == prev {
			h.Fire(1, 10.0)
		} else {
			h.Fire(1, 10.5)
		}
		prev = cell
	}
	h.requirePhase([]string{"game", "phase"}, "finished")
}

func playBingo(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	h.requireBothRangesPaint()
	vals := bingoCardValues(nest(h.VM(1), "game"))
	if len(vals) < 5 {
		t.Fatalf("bingo card values=%d want 25", len(vals))
	}
	for _, v := range vals[:5] {
		h.Fire(1, v)
	}
	h.requirePhase([]string{"game", "phase"}, "finished")
}

func bingoCardValues(game map[string]any) []float64 {
	if game == nil {
		return nil
	}
	switch t := game["cardValues"].(type) {
	case []float64:
		return t
	case []any:
		out := make([]float64, 0, len(t))
		for _, x := range t {
			switch n := x.(type) {
			case float64:
				out = append(out, n)
			case int:
				out = append(out, float64(n))
			}
		}
		return out
	default:
		return nil
	}
}

var tannebaumClear = []float64{
	3, 4, 5,
	6.0, 6.5, 7.0, 7.5, 8.0, 8.5, 9.0, 9.5, 10.0,
	6, 7, 8, 9, 10,
	10.5, 10.6, 10.7, 10.8, 10.9,
}

func playTannebaumEinzel(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	tree := nest(h.VM(1), "tree")
	if tree == nil {
		t.Fatal("missing tree view model")
	}
	if n := len(asSlice(tree["contenders"])); n != h.NumRanges {
		t.Fatalf("einzel contenders=%d want %d (Masterdisplay gallery needs every stand)", n, h.NumRanges)
	}
	h.requireBothRangesPaint()
	for _, v := range tannebaumClear {
		h.Fire(1, v)
	}
	h.requirePhase([]string{"tree", "phase"}, "finished")
}

func playTannebaumTeam(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	tree := nest(h.VM(1), "tree")
	if n := len(asSlice(tree["contenders"])); n != 2 {
		t.Fatalf("team contenders=%d want 2", n)
	}
	h.requireBothRangesPaint()
	for _, v := range tannebaumClear {
		h.Fire(1, v)
	}
	h.requirePhase([]string{"tree", "phase"}, "finished")
}

func playFox(t *testing.T, h *Host) {
	t.Helper()
	for i := 0; i < 5; i++ {
		for r := 1; r <= h.NumRanges; r++ {
			h.Fire(r, 8.0)
		}
	}
	if h.phase([]string{"hunt", "phase"}) != "opening" && h.phase([]string{"hunt", "phase"}) != "chase" {
		h.Start()
	}
	h.requireBothRangesPaint()
	for i := 0; i < 400 && h.phase([]string{"hunt", "phase"}) != "finished"; i++ {
		hunt := nest(h.VM(1), "hunt")
		turn := asInt(hunt["turnRange"])
		fox := asInt(hunt["currentFox"])
		if turn < 1 {
			h.Start()
			continue
		}
		val := 10.0
		if turn == fox {
			val = 1.2
		}
		h.Fire(turn, val)
	}
	h.requirePhase([]string{"hunt", "phase"}, "finished")
	shots := asSlice(nest(h.VM(1), "hunt")["recentShots"])
	if len(shots) == 0 {
		t.Fatal("fox finished without shots on the disc")
	}
	last, _ := shots[len(shots)-1].(map[string]any)
	if last == nil || (asInt(last["x"]) == 0 && asInt(last["y"]) == 0) {
		t.Fatalf("fox disc shots missing coordinates: %#v", last)
	}
}

func playAutorennen(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	if p := h.phase([]string{"race", "phase"}); p != "racing" && p != "finished" {
		t.Fatalf("autorennen after start phase=%q", p)
	}
	h.requireBothRangesPaint()
	budget := h.totalShots
	if budget < 1 {
		budget = 10
	}
	for n := 0; n < budget; n++ {
		if h.phase([]string{"race", "phase"}) == "finished" {
			break
		}
		for r := 1; r <= h.NumRanges; r++ {
			h.Fire(r, 10.3)
		}
	}
	h.requirePhase([]string{"race", "phase"}, "finished")
}

func playUntilFinished(t *testing.T, h *Host, fire func(round int)) {
	t.Helper()
	h.Start()
	h.requireBothRangesPaint()
	path := []string{"game", "phase"}
	for i := 0; i < 500 && h.phase(path) != "finished"; i++ {
		fire(i)
	}
	h.requirePhase(path, "finished")
}

func playHighValueProgram(t *testing.T, h *Host) {
	t.Helper()
	playUntilFinished(t, h, func(round int) {
		for r := 1; r <= h.NumRanges; r++ {
			if h.phase([]string{"game", "phase"}) == "finished" {
				return
			}
			h.Fire(r, 10.9)
		}
	})
}

func playTauziehen(t *testing.T, h *Host) {
	t.Helper()
	playUntilFinished(t, h, func(round int) {
		h.Fire(1, 10.9)
		if h.NumRanges >= 2 && h.phase([]string{"game", "phase"}) != "finished" {
			h.Fire(2, 5.0)
		}
	})
	if asString(nest(h.VM(1), "game")["winnerTeam"]) != "A" {
		t.Fatalf("tauziehen winnerTeam=%v want A", nest(h.VM(1), "game")["winnerTeam"])
	}
}

func playKoPokal(t *testing.T, h *Host) {
	t.Helper()
	playUntilFinished(t, h, func(round int) {
		h.Fire(1, 10.9)
		if h.NumRanges >= 2 && h.phase([]string{"game", "phase"}) != "finished" {
			h.Fire(2, 8.0)
		}
	})
}

func playBankOderRisiko(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	h.requireBothRangesPaint()
	path := []string{"game", "phase"}
	for i := 0; i < 80 && h.phase(path) != "finished"; i++ {
		for r := 1; r <= h.NumRanges; r++ {
			if h.phase(path) == "finished" {
				break
			}
			h.Fire(r, 10.9)
			if i%4 == 3 {
				h.Control("bank", map[string]any{"rangeNum": r})
			}
		}
	}
	h.requirePhase(path, "finished")
}

func playDarts(t *testing.T, h *Host) {
	t.Helper()
	h.Start()
	h.requireBothRangesPaint()
	game := nest(h.VM(1), "game")
	if asString(game["rulesLabel"]) != "501" {
		t.Fatalf("rules %v", game["rulesLabel"])
	}
	if remainingOf(game, 1) != 501 {
		t.Fatalf("remaining %d", remainingOf(game, 1))
	}
	if asInt(game["activeRange"]) != 1 {
		t.Fatalf("active %v", game["activeRange"])
	}
	// 501, no double-out. Six T20 leave 141, then T20 T20 S20 leave 1, then S1.
	// Lane 2 throws three misses whenever the turn is not lane 1.
	t20 := [2]int{0, 3960}
	s20 := [2]int{0, 2000}
	rad := 18 * math.Pi / 180
	s1 := [2]int{int(math.Round(math.Sin(rad) * 2000)), int(math.Round(math.Cos(rad) * 2000))}
	lane1 := [][2]int{t20, t20, t20, t20, t20, t20, t20, t20, s20, s1}
	n1 := 0
	for n1 < len(lane1) {
		game = nest(h.VM(1), "game")
		if asString(game["phase"]) == "finished" {
			break
		}
		active := asInt(game["activeRange"])
		if active == 0 {
			active = asInt(game["nextRange"])
		}
		if active == 1 {
			h.shotIndex[1]++
			h.PS.OnShot(1, state.Shot{X: lane1[n1][0], Y: lane1[n1][1], DecValue: 8, FullValue: 8}, h.shotIndex[1])
			n1++
			continue
		}
		if active < 1 {
			t.Fatalf("no active lane after %d lane-1 darts", n1)
		}
		for dart := 0; dart < 3; dart++ {
			h.shotIndex[active]++
			h.PS.OnShot(active, state.Shot{X: 0, Y: 8600, DecValue: 0, FullValue: 0}, h.shotIndex[active])
		}
	}
	h.requirePhase([]string{"game", "phase"}, "finished")
	if asInt(nest(h.VM(1), "game")["winnerRange"]) != 1 {
		t.Fatalf("winner %v", nest(h.VM(1), "game")["winnerRange"])
	}
}

func remainingOf(game map[string]any, rn int) int {
	for _, p := range asSlice(game["players"]) {
		pm, _ := p.(map[string]any)
		if asInt(pm["rangeNum"]) == rn {
			return asInt(pm["remaining"])
		}
	}
	return -1
}
