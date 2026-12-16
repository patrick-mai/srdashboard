//go:build windows

package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"srdashboard/scattfile"

	"golang.org/x/sys/windows"
)

const (
	bmVendorOut = 0x40
	bmVendorIn  = 0xC0

	pipeBulk      = 2
	pipeInterrupt = 3

	policyAutoClearStall = 2
	policyTimeout        = 3
	policyRawIO          = 7

	readTimeoutMS = 400
	trackSamples  = 2500
)

// Interface GUID Basic uses for PID 1F01.
var scattGUID = windows.GUID{
	Data1: 0x6DD29847,
	Data2: 0x8B42,
	Data3: 0x4AB4,
	Data4: [8]byte{0xAB, 0x06, 0x4B, 0x9B, 0xF7, 0x51, 0x33, 0x4C},
}

var errNoSensor = errors.New("SCATT Basic (VID 1224 PID 1F01) nicht verbunden")

var (
	setupapi               = windows.NewLazySystemDLL("setupapi.dll")
	procGetClassDevs       = setupapi.NewProc("SetupDiGetClassDevsW")
	procEnumInterfaces     = setupapi.NewProc("SetupDiEnumDeviceInterfaces")
	procGetInterfaceDetail = setupapi.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procDestroyDevInfo     = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	winusb                 = windows.NewLazySystemDLL("winusb.dll")
	procWinUsbInit         = winusb.NewProc("WinUsb_Initialize")
	procWinUsbFree         = winusb.NewProc("WinUsb_Free")
	procWinUsbQueryIface   = winusb.NewProc("WinUsb_QueryInterfaceSettings")
	procWinUsbQueryPipe    = winusb.NewProc("WinUsb_QueryPipe")
	procWinUsbSetPolicy    = winusb.NewProc("WinUsb_SetPipePolicy")
	procWinUsbReset        = winusb.NewProc("WinUsb_ResetPipe")
	procWinUsbAbort        = winusb.NewProc("WinUsb_AbortPipe")
	procWinUsbRead         = winusb.NewProc("WinUsb_ReadPipe")
	procWinUsbOverlapped   = winusb.NewProc("WinUsb_GetOverlappedResult")
	procWinUsbControl      = winusb.NewProc("WinUsb_ControlTransfer")
	procWinUsbGetDesc      = winusb.NewProc("WinUsb_GetDescriptor")
)

type spInterfaceData struct {
	cbSize   uint32
	guid     windows.GUID
	flags    uint32
	reserved uintptr
}

type pipeInfo struct {
	pipeType uint32
	pipeID   byte
	_        byte
	maxPkt   uint16
	interval byte
	_        [3]byte
}

type sensor struct {
	file   windows.Handle
	usb    uintptr
	pipe   byte
	maxPkt int
	path   string
	event  windows.Handle
}

type reader struct {
	dev    *sensor
	mu     sync.Mutex
	pts    []point
	shotAt int // index in pts, -1 until byte 0x35 marks the shot
	epoch  uint64
	last   time.Time
	dead   error
	over   bool
	stop   chan struct{}
	done   chan struct{}
	name   string
	pre    time.Duration
	post   time.Duration
	cmd    func(*sensor) error
	chain  bool
	aim    string
	full   fullAim
	saved  []scattfile.Shot
	scattN uint64
}

type probeStep struct {
	name  string
	pre   time.Duration
	post  time.Duration
	cmd   func(*sensor) error
	chain bool
}

type chainLink struct {
	name string
	req  byte
	n    int
}

func probePlan() []probeStep {
	return []probeStep{
		{"kette", 0, 0, nil, true},
	}
}

func openPhase(step probeStep) (*reader, error) {
	dev, err := openSensor()
	if err != nil {
		return nil, err
	}
	r := &reader{
		dev:   dev,
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
		name:  step.name,
		pre:   step.pre,
		post:  step.post,
		cmd:   step.cmd,
		chain:  step.chain,
		shotAt: -1,
	}
	go r.loop()
	return r, nil
}

func (r *reader) close() {
	if r == nil || r.dev == nil {
		return
	}
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
	_ = r.dev.abort()
	select {
	case <-r.done:
	case <-time.After(2 * time.Second):
	}
	r.dev.close()
	r.dev = nil
}

func (r *reader) alive() bool {
	return r.failure() == nil && r != nil && r.dev != nil
}

func (r *reader) phaseDone() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.over
}

func (r *reader) failure() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dead
}

func (r *reader) current() (run, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pts) == 0 {
		return run{}, false
	}
	pts := append([]point(nil), r.pts...)
	return run{addr: r.epoch + 1, pts: pts}, true
}

func (r *reader) shotAtIndex() int {
	if r == nil {
		return -1
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.shotAt
}

func (r *reader) loop() {
	defer close(r.done)
	tal := &runTally{}
	defer tal.report()
	buf := make([]byte, r.dev.maxPkt)
	if len(buf) < recordSize {
		buf = make([]byte, 512)
	}
	traceLog.printf("schritt %s, pipe %02x, puffer %d byte", r.name, r.dev.pipe, len(buf))
	var reads, timeouts, parsed, unparsed, badLogged, badReads, emptyRun int
	var lastSum, progress time.Time
	tr := bahnTrack{breakAt: -1, holdBreak: -1}
	seenMove := false
	shotHeld := false
	shotNoted := false
	start := time.Now()
	limit := r.pre + r.post
	sent := r.cmd == nil
	links := []chainLink{
		{"in-44", 0x44, 4},
		{"in-fe", 0xFE, 4},
		{"in-40", 0x40, 8},
		{"in-45", 0x45, 4},
		{"in-a2", 0xA2, 2},
		{"in-a3", 0xA3, 0},
		{"in-d0", 0xD0, 2},
		{"in-41", 0x41, 1},
		{"in-a6", 0xA6, 4},
	}
	if r.chain {
		if err := r.prepare(links); err != nil {
			traceLog.printf("vorbereitung: %s", errText(err))
			if deviceGone(err) {
				r.mu.Lock()
				r.dead = err
				r.mu.Unlock()
				return
			}
		}
		log.Printf("Lesen läuft, bis das Fenster geschlossen wird.")
	}
	for {
		select {
		case <-r.stop:
			r.logReadStats(reads, timeouts, parsed, unparsed, "stop")
			return
		default:
		}
		if !r.chain {
			if time.Since(start) >= limit {
				r.mu.Lock()
				r.over = true
				r.mu.Unlock()
				r.logReadStats(reads, timeouts, parsed, unparsed, "schritt-ende")
				return
			}
			if !sent && time.Since(start) >= r.pre {
				sent = true
				log.Printf("Schritt %s: Befehl jetzt", r.name)
				traceLog.printf("schritt %s befehl", r.name)
				if err := r.cmd(r.dev); err != nil {
					log.Printf("Schritt %s: %s", r.name, errText(err))
					traceLog.printf("schritt %s: %s", r.name, errText(err))
					if deviceGone(err) {
						r.mu.Lock()
						r.dead = err
						r.mu.Unlock()
						return
					}
				}
			}
		}
		n, err := r.dev.read(buf)
		if err != nil {
			if errors.Is(err, errTimeout) {
				timeouts++
				badReads = 0
				r.maybeReadStats(&lastSum, reads, timeouts, parsed, unparsed)
				continue
			}
			select {
			case <-r.stop:
				r.logReadStats(reads, timeouts, parsed, unparsed, "stop")
				return
			default:
			}
			badReads++
			traceLog.printf("lesen: %s nach reads=%d timeouts=%d parsed=%d unparsed=%d fehler=%d", errText(err), reads, timeouts, parsed, unparsed, badReads)
			if deviceGone(err) || badReads >= 20 {
				r.mu.Lock()
				r.dead = err
				r.mu.Unlock()
				return
			}
			continue
		}
		badReads = 0
		reads++
		recs := parseStreamRecords(buf[:n])
		pts := make([]point, len(recs))
		raws := make([][]byte, len(recs))
		shot := make([]bool, len(recs))
		for i, rec := range recs {
			pts[i] = rec.p
			raws[i] = rec.raw
			shot[i] = rec.shot
		}
		pts = placePoints(pts)
		if len(pts) > 0 {
			emptyRun = 0
		} else if seenMove && !shotHeld {
			emptyRun++
			if emptyRun >= 30 {
				shotHeld = true
				seenMove = false
				emptyRun = 0
				tr.shot = true
			}
		}
		tal.add(buf[:n], pts)
		r.keep(buf[:n], pts)
		if r.chain && (progress.IsZero() || time.Since(progress) >= 5*time.Second) {
			progress = time.Now()
			log.Printf("pakete %d, koordinaten %d", reads, tal.finite)
			traceLog.printf("pakete=%d koordinaten=%d", reads, tal.finite)
		}
		if len(pts) == 0 {
			unparsed++
		} else {
			parsed += len(pts)
		}
		if reads <= 40 || (len(pts) == 0 && badLogged < 16) {
			if reads > 40 {
				badLogged++
			}
			traceLog.printf("schritt %s paket %d n=%d punkte=%d %s | %s", r.name, reads, n, len(pts), formatRecord(buf[:n]), hexSpaced(buf[:n], 192))
		}
		if len(pts) == 0 {
			r.maybeReadStats(&lastSum, reads, timeouts, parsed, unparsed)
			continue
		}
		now := time.Now()
		r.mu.Lock()
		gap := !r.last.IsZero() && now.Sub(r.last) > 300*time.Millisecond
		before := len(tr.pts)
		prevBreak := tr.breakAt
		replaced := tr.add(pts, shot, gap)
		newShot := tr.breakAt >= 0 && (replaced || prevBreak < 0)
		gen := int(r.epoch) + 1
		if replaced {
			r.full.closeInto(&r.saved)
			r.epoch++
			gen = int(r.epoch) + 1
			shotNoted = false
		}
		if sh, ok := r.full.append(pts, raws, shot, now.UnixMilli(), gen); ok {
			r.saved = append(r.saved, sh)
		}
		r.scattN++
		r.pts = append([]point(nil), tr.pts...)
		r.shotAt = tr.breakAt
		if len(r.pts) > trackSamples {
			drop := len(r.pts) - trackSamples
			r.pts = append([]point(nil), r.pts[drop:]...)
			tr.pts = append([]point(nil), r.pts...)
			if tr.breakAt >= 0 {
				tr.breakAt -= drop
				if tr.breakAt < 0 {
					tr.breakAt = -1
				}
			}
			r.shotAt = tr.breakAt
		}
		r.last = now
		r.mu.Unlock()
		if newShot && !shotNoted {
			shotNoted = true
			tr.shot = true
			r.setAim("shot")
			log.Printf("Schuss.")
			traceLog.printf("schuss")
		}
		if spread(tr.pts) >= bahnMove {
			seenMove = true
		}
		if replaced {
			shotHeld = false
			r.setAim("calibration")
			traceLog.printf("pause, bahn neu, bisher %d punkte", before)
		}
		r.maybeReadStats(&lastSum, reads, timeouts, parsed, unparsed)
	}
}

func (r *reader) prepare(links []chainLink) error {
	a3len := 0
	var a3 []byte
	for _, lk := range links {
		n := lk.n
		if lk.req == 0xA3 {
			n = a3len
		}
		if n <= 0 || n > 64 {
			log.Printf("%s übersprungen, Länge %d", lk.name, n)
			traceLog.printf("%s übersprungen len=%d", lk.name, n)
			continue
		}
		log.Printf("%s", lk.name)
		got, err := r.dev.vendorIn(lk.req, n)
		if lk.req == 0x44 && len(got) >= 4 {
			lo := binary.LittleEndian.Uint16(got[0:2])
			hi := binary.LittleEndian.Uint16(got[2:4])
			log.Printf("in-44 wort=%d zahl=%d", lo, hi)
			traceLog.printf("in-44 wort=%d zahl=%d", lo, hi)
		}
		if lk.req == 0xA2 && len(got) >= 2 {
			a3len = int(binary.LittleEndian.Uint16(got[0:2]))
			log.Printf("in-a2 Länge für in-a3: %d", a3len)
			traceLog.printf("in-a2 a3len=%d", a3len)
		}
		if lk.req == 0xA3 && len(got) > 0 {
			a3 = append([]byte(nil), got...)
			liveAim = aimFrameFromA3(a3)
			liveA3 = append([]byte(nil), a3...)
			log.Printf("Zentrum %.0f,%.0f", liveAim.x, liveAim.y)
			traceLog.printf("zentrum %.0f %.0f", liveAim.x, liveAim.y)
		}
		if err != nil {
			log.Printf("%s fehlgeschlagen: %s", lk.name, errText(err))
			if deviceGone(err) {
				return err
			}
			continue
		}
	}
	log.Printf("Kette fertig. Öffnen, dann Kalibrierungsschuss.")
	traceLog.printf("arm start a3=%d", len(a3))
	if err := r.dev.openStandard(); err != nil {
		log.Printf("Öffnen unvollständig: %s", errText(err))
		if deviceGone(err) {
			return err
		}
	}
	if err := r.dev.loadTables(); err != nil {
		log.Printf("Tabellen unvollständig: %s", errText(err))
		if deviceGone(err) {
			return err
		}
	}
	if err := r.dev.calibrationShot(a3); err != nil {
		log.Printf("Kalibrierungsschuss unvollständig: %s", errText(err))
		if deviceGone(err) {
			return err
		}
	}
	r.setAim("calibration")
	log.Printf("Auf die Scheibe halten.")
	traceLog.printf("bahn lesen phase=calibration")
	return nil
}

func (r *reader) setAim(phase string) {
	r.mu.Lock()
	r.aim = phase
	r.mu.Unlock()
}

func (r *reader) aimPhase() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.aim
}

type runTally struct {
	byLen                  map[int]int
	bySub                  map[int]int
	finite                 int
	minX, maxX, minY, maxY float64
	have                   bool
}

func (t *runTally) add(raw []byte, pts []point) {
	if t.byLen == nil {
		t.byLen = map[int]int{}
		t.bySub = map[int]int{}
	}
	t.byLen[len(raw)]++
	if len(raw) >= 2 && raw[0] == 0 {
		t.bySub[int(raw[1])]++
	}
	for _, p := range pts {
		if !t.have || p.X < t.minX {
			t.minX = p.X
		}
		if !t.have || p.X > t.maxX {
			t.maxX = p.X
		}
		if !t.have || p.Y < t.minY {
			t.minY = p.Y
		}
		if !t.have || p.Y > t.maxY {
			t.maxY = p.Y
		}
		t.have = true
		t.finite++
	}
}

func (t *runTally) report() {
	if t == nil || t.byLen == nil {
		log.Printf("Zusammenfassung: keine Pakete.")
		traceLog.printf("zusammenfassung keine pakete")
		return
	}
	other := 0
	for n, c := range t.byLen {
		if n != 38 && n != 55 && n != 64 {
			other += c
		}
	}
	log.Printf("Zusammenfassung: 38=%d 55=%d 64=%d andere=%d, subtyp 2=%d 5=%d",
		t.byLen[38], t.byLen[55], t.byLen[64], other, t.bySub[2], t.bySub[5])
	traceLog.printf("zusammenfassung 38=%d 55=%d 64=%d andere=%d sub2=%d sub5=%d",
		t.byLen[38], t.byLen[55], t.byLen[64], other, t.bySub[2], t.bySub[5])
	if !t.have {
		log.Printf("Koordinaten 0. Die Pakete hatten keinen endlichen Zielpunkt.")
		traceLog.printf("zusammenfassung koordinaten 0")
		return
	}
	log.Printf("Koordinaten %d, x %.1f..%.1f, y %.1f..%.1f", t.finite, t.minX, t.maxX, t.minY, t.maxY)
	traceLog.printf("zusammenfassung koordinaten %d x %.3f..%.3f y %.3f..%.3f", t.finite, t.minX, t.maxX, t.minY, t.maxY)
}

func (r *reader) maybeReadStats(last *time.Time, reads, timeouts, parsed, unparsed int) {
	gap := time.Second
	if reads == 0 {
		gap = 5 * time.Second
	}
	if !last.IsZero() && time.Since(*last) < gap {
		return
	}
	*last = time.Now()
	r.logReadStats(reads, timeouts, parsed, unparsed, "lauf")
}

var cycleShots struct {
	sync.Mutex
	raw [][]byte
}

func (r *reader) keep(raw []byte, _ []point) {
	cp := append([]byte(nil), raw...)
	cycleShots.Lock()
	defer cycleShots.Unlock()
	cycleShots.raw = append(cycleShots.raw, cp)
	if len(cycleShots.raw) > 8000 {
		cycleShots.raw = cycleShots.raw[len(cycleShots.raw)-8000:]
	}
}

func picturePath() string {
	dir := "."
	if traceLog != nil && traceLog.path != "" {
		dir = filepath.Dir(traceLog.path)
	}
	return filepath.Join(dir, "sids-bahn.png")
}

func saveCyclePicture() bool {
	cycleShots.Lock()
	raw := append([][]byte(nil), cycleShots.raw...)
	cycleShots.Unlock()
	if len(raw) == 0 {
		return false
	}
	f32s, i16s, angs := seriesFrom(raw)
	if err := writeBahnPNG(picturePath(), f32s, i16s, angs); err != nil {
		traceLog.printf("bild: %s", errText(err))
		return false
	}
	return true
}

// openStandard is the first host burst after the IN chain.
// The window 0x0178/0x00F0 and the suffix 0x50 are the constructor
// constants in scattbasic.exe, and they are the bytes in the capture.
func (s *sensor) openStandard() error {
	bc := []byte{0x01, 0x01, 0x78, 0x01, 0xf0, 0x00, 0x50, 0x00}
	return s.vendorSteps([]struct {
		req  byte
		val  uint16
		idx  uint16
		data []byte
	}{
		{0xBC, 0x0001, 0x0000, bc},
		{0x8C, 0x0178, 0x00F0, nil},
		{0x84, 0x0000, 0x0000, nil},
		{0x9D, 0x0000, 0x0000, nil},
		{0xBA, 0x00C8, 0x0001, nil},
		{0xBA, 0x00FF, 0x0002, nil},
		{0xBA, 0x0001, 0x0016, nil},
		{0xBA, 0x0001, 0x0017, nil},
		{0xBA, 0x0000, 0x0012, nil},
		{0xBA, 0x0001, 0x0004, nil},
		{0xBA, 0x0000, 0x0005, nil},
		{0xBA, 0x0064, 0x0015, nil},
		{0xBA, 0x00F0, 0x0006, nil},
		{0x82, 0x001E, 0x0000, nil},
		{0x8B, 0x0040, 0x0000, nil},
		{0x92, 0x0001, 0x0000, nil},
		{0x9E, 0x0000, 0x0000, nil},
		{0x9F, 0x0000, 0x0000, nil},
		{0xB1, 0x0000, 0x0001, nil},
		{0xB1, 0x0000, 0x0002, nil},
		{0xB1, 0x0000, 0x0004, nil},
		{0xBA, 0x0001, 0x000F, nil},
		{0xBA, 0x0400, 0x0010, nil},
		{0x81, 0x0000, 0x0000, nil},
	})
}

// loadTables sends the table block from the two-shot capture.
// The coordinate pair in that block (0x0219/0x00DF) is the exercise
// loaded by the SCATT window, so it is not sent here.
func (s *sensor) loadTables() error {
	must := func(h string) []byte {
		b, err := hex.DecodeString(h)
		if err != nil {
			panic(err)
		}
		return b
	}
	if err := s.vendorSteps([]struct {
		req  byte
		val  uint16
		idx  uint16
		data []byte
	}{
		{0xBA, 0x0002, 0x0004, nil},
		{0x9E, 0x0001, 0x0000, nil},
		{0x9F, 0x0001, 0x0000, nil},
		{0xBA, 0x0000, 0x0016, nil},
		{0xBA, 0x0000, 0x0017, nil},
		{0xBA, 0x0002, 0x0005, nil},
		{0xBA, 0x000C, 0x0006, nil},
		{0xB1, 0x0000, 0x0001, nil},
		{0xB2, 0x0015, 0x0001, must("000001080000fe0001f8000002000100080000fe0100f800000201050500ffff01fbfb00010101fb050001ff0105fb00ff0101070300f9fd00030700fdf900")},
		{0xB2, 0x0004, 0x0001, must("fd070003f900f9030007fd00")},
		{0xB3, 0x0000, 0x0001, nil},
		{0xB1, 0x0000, 0x0002, nil},
		{0xB2, 0x0015, 0x0002, must("00000100040001000101fd00000101040000010101fd010001040002040003030004020004010004ff0003fe0002fd0000fd00fffd00fefe00fdff00fd0000")},
		{0xB2, 0x0003, 0x0002, must("fd0200fe0300ff0400")},
		{0xB3, 0x0000, 0x0002, nil},
	}); err != nil {
		return err
	}
	return s.commitA6()
}

// calibrationShot is the short switch before the subtype-5 trace.
// Bytes 2..5 of the BC payload are the center from IN 0xA3.
func (s *sensor) calibrationShot(a3 []byte) error {
	bc := []byte{0x01, 0x02, 0xf5, 0x01, 0xf0, 0x00, 0x50, 0x00}
	if len(a3) >= 8 {
		copy(bc[2:6], a3[4:8])
	}
	if err := s.vendorSteps([]struct {
		req  byte
		val  uint16
		idx  uint16
		data []byte
	}{
		{0x81, 0x0000, 0x0000, nil},
		{0xBC, 0x0001, 0x0000, bc},
		{0xBA, 0x0001, 0x0017, nil},
		{0xBA, 0x0000, 0x0006, nil},
	}); err != nil {
		return err
	}
	return s.commitA6()
}

// regularShot is the short switch from the two-shot capture.
// The four window bytes are the A3 center, not the exercise pair
// da 01 f1 00 from that recording.
func (s *sensor) regularShot(a3 []byte) error {
	bc := []byte{0x02, 0x01, 0xf5, 0x01, 0xf0, 0x00, 0x29, 0x00}
	if len(a3) >= 8 {
		copy(bc[2:6], a3[4:8])
	}
	if err := s.vendorSteps([]struct {
		req  byte
		val  uint16
		idx  uint16
		data []byte
	}{
		{0x81, 0x0000, 0x0000, nil},
		{0xBC, 0x0001, 0x0000, bc},
		{0xBA, 0x0000, 0x0017, nil},
		{0xBA, 0x000C, 0x0006, nil},
	}); err != nil {
		return err
	}
	return s.commitA6()
}

var liveA3 []byte

func (s *sensor) commitA6() error {
	got, err := s.vendorIn(0xA6, 4)
	if err != nil {
		if deviceGone(err) {
			return err
		}
		log.Printf("A6 lesen fehlgeschlagen, OUT 0xA6 entfällt")
		return nil
	}
	if len(got) < 4 {
		log.Printf("A6 zu kurz, OUT 0xA6 entfällt")
		return nil
	}
	in := binary.LittleEndian.Uint32(got[:4])
	out := a6Token(in)
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], out)
	log.Printf("A6 in=%08x out=%08x", in, out)
	traceLog.printf("a6 in=%08x out=%08x", in, out)
	return s.vendorSteps([]struct {
		req  byte
		val  uint16
		idx  uint16
		data []byte
	}{
		{0xA6, 0x0000, 0x0000, buf[:]},
		{0x80, 0x0000, 0x0000, nil},
	})
}

func (s *sensor) vendorSteps(steps []struct {
	req  byte
	val  uint16
	idx  uint16
	data []byte
}) error {
	for _, st := range steps {
		err := s.vendor(bmVendorOut, st.req, st.val, st.idx, st.data)
		if err != nil {
			log.Printf("OUT %02x val=%04x idx=%04x: %s", st.req, st.val, st.idx, errText(err))
			if deviceGone(err) {
				return err
			}
			continue
		}
		log.Printf("OUT %02x val=%04x idx=%04x n=%d", st.req, st.val, st.idx, len(st.data))
	}
	return nil
}

func (s *sensor) vendorIn(req byte, n int) ([]byte, error) {
	buf := make([]byte, n)
	got, err := s.control(bmVendorIn, req, 0, 0, buf)
	data := ""
	if err == nil && got > 0 && got <= len(buf) {
		data = " data=" + hexSpaced(buf[:got], 64)
	}
	traceLog.printf("control IN req=%02x value=0000 index=0000 len=%d -> %s n=%d%s",
		req, n, errText(err), got, data)
	if err != nil {
		log.Printf("IN %02x: %s", req, errText(err))
		return nil, err
	}
	if got > len(buf) {
		got = len(buf)
	}
	log.Printf("IN %02x: %s", req, hexSpaced(buf[:got], 64))
	return buf[:got], nil
}

func deviceGone(err error) bool {
	var en syscall.Errno
	if !errors.As(err, &en) {
		return false
	}
	switch uint32(en) {
	case 22, 31, 433, 1167:
		return true
	default:
		return false
	}
}

func (r *reader) logReadStats(reads, timeouts, parsed, unparsed int, why string) {
	r.mu.Lock()
	n := len(r.pts)
	var last point
	if n > 0 {
		last = r.pts[n-1]
	}
	r.mu.Unlock()
	traceLog.printf("statistik %s reads=%d timeouts=%d parsed=%d unparsed=%d bahn=%d letzter=%.4f,%.4f",
		why, reads, timeouts, parsed, unparsed, n, last.X, last.Y)
}

func openSensor() (*sensor, error) {
	path, err := findSensorPath()
	if err != nil {
		return nil, err
	}
	traceLog.printf("gerät %s", path)
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	file, err := windows.CreateFile(
		name,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		traceLog.printf("CreateFile: %s", errText(err))
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, fmt.Errorf("kein Zugriff auf den SCATT-Sensor (liegt er schon in scattbasic.exe offen?): %w", err)
		}
		return nil, fmt.Errorf("SCATT-Sensor öffnen: %w", err)
	}
	traceLog.printf("CreateFile: ok")
	dev := &sensor{file: file, path: path}
	if err := dev.start(); err != nil {
		traceLog.printf("start: %s", errText(err))
		dev.close()
		return nil, err
	}
	return dev, nil
}

func (s *sensor) start() error {
	var usb uintptr
	if err := winBool(procWinUsbInit.Addr(), uintptr(s.file), uintptr(unsafe.Pointer(&usb))); err != nil {
		return fmt.Errorf("WinUsb_Initialize: %w", err)
	}
	s.usb = usb
	s.logDescriptors()
	var iface [9]byte
	if err := winBool(procWinUsbQueryIface.Addr(), s.usb, 0, uintptr(unsafe.Pointer(&iface[0]))); err != nil {
		return fmt.Errorf("WinUsb_QueryInterfaceSettings: %w", err)
	}
	traceLog.printf("interface %s", hexSpaced(iface[:], 0))
	if iface[0] >= 9 {
		traceLog.printf("interface nr=%d alt=%d endpunkte=%d class=%02x sub=%02x proto=%02x",
			iface[2], iface[3], iface[4], iface[5], iface[6], iface[7])
	}
	n := int(iface[4])
	var chosen pipeInfo
	found := false
	for i := 0; i < n; i++ {
		var info pipeInfo
		if err := winBool(procWinUsbQueryPipe.Addr(), s.usb, 0, uintptr(i), uintptr(unsafe.Pointer(&info))); err != nil {
			traceLog.printf("pipe[%d]: %s", i, errText(err))
			continue
		}
		in := info.pipeID&0x80 != 0
		bulkOrIRQ := info.pipeType == pipeBulk || info.pipeType == pipeInterrupt
		use := ""
		if in && bulkOrIRQ && !found {
			chosen = info
			found = true
			use = " gewählt"
		}
		traceLog.printf("pipe[%d] typ=%d id=%02x max=%d interval=%d%s", i, info.pipeType, info.pipeID, info.maxPkt, info.interval, use)
	}
	if !found {
		return errors.New("SCATT-Sensor hat keine lesbare Pipe")
	}
	s.pipe = chosen.pipeID
	s.maxPkt = int(chosen.maxPkt)
	if s.maxPkt < 64 {
		s.maxPkt = 64
	}
	if err := s.setPolicy(policyAutoClearStall, uint16(1)); err != nil {
		return err
	}
	if err := s.setPolicy(policyRawIO, uint16(1)); err != nil {
		return err
	}
	if err := s.setPolicy(policyTimeout, uint32(readTimeoutMS)); err != nil {
		return err
	}
	err := winBool(procWinUsbReset.Addr(), s.usb, uintptr(s.pipe))
	traceLog.printf("ResetPipe %02x: %s", s.pipe, errText(err))
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return fmt.Errorf("CreateEvent: %w", err)
	}
	s.event = ev
	// Basic starts this firmware with one vendor OUT: request 0x81, value 0xFFFF.
	// OUT 0xFF is a reset. It returns success and the sensor leaves the bus.
	if err := s.vendor(bmVendorOut, 0x81, 0xFFFF, 0, nil); err != nil {
		return fmt.Errorf("Startbefehl 0x81: %w", err)
	}
	return nil
}

func (s *sensor) logDescriptors() {
	dev, err := s.readDescriptor(1, 0, 0, make([]byte, 18))
	if err != nil {
		traceLog.printf("device descriptor: %s", errText(err))
	} else {
		traceLog.printf("device descriptor (%d) %s", len(dev), hexSpaced(dev, 0))
		if len(dev) >= 18 {
			traceLog.printf("idVendor=%04x idProduct=%04x bcdDevice=%04x class=%02x maxPacket0=%d configs=%d",
				binary.LittleEndian.Uint16(dev[8:10]),
				binary.LittleEndian.Uint16(dev[10:12]),
				binary.LittleEndian.Uint16(dev[12:14]),
				dev[4], dev[7], dev[17])
			s.logString(dev[14], "manufacturer")
			s.logString(dev[15], "product")
			s.logString(dev[16], "serial")
		}
	}
	cfg, err := s.readDescriptor(2, 0, 0, make([]byte, 9))
	if err != nil {
		traceLog.printf("config descriptor: %s", errText(err))
		return
	}
	if len(cfg) >= 4 {
		total := int(binary.LittleEndian.Uint16(cfg[2:4]))
		if total > len(cfg) && total <= 1024 {
			if full, err := s.readDescriptor(2, 0, 0, make([]byte, total)); err == nil {
				cfg = full
			}
		}
	}
	traceLog.printf("config descriptor (%d) %s", len(cfg), hexSpaced(cfg, 256))
}

func (s *sensor) logString(index byte, name string) {
	if index == 0 {
		return
	}
	buf, err := s.readDescriptor(3, index, 0x0409, make([]byte, 255))
	if err != nil {
		traceLog.printf("string %s: %s", name, errText(err))
		return
	}
	if len(buf) < 2 || buf[0] < 2 {
		traceLog.printf("string %s: %s", name, hexSpaced(buf, 0))
		return
	}
	n := int(buf[0])
	if n > len(buf) {
		n = len(buf)
	}
	raw := buf[2:n]
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	traceLog.printf("string %s: %s", name, windows.UTF16ToString(u))
}

func (s *sensor) readDescriptor(kind, index byte, lang uint16, buf []byte) ([]byte, error) {
	var got uint32
	err := winBool(procWinUsbGetDesc.Addr(),
		s.usb,
		uintptr(kind),
		uintptr(index),
		uintptr(lang),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&got)),
	)
	if err != nil {
		return nil, err
	}
	if int(got) > len(buf) {
		got = uint32(len(buf))
	}
	return buf[:got], nil
}

func (s *sensor) setPolicy(kind uint32, value any) error {
	var bits []byte
	switch v := value.(type) {
	case uint16:
		bits = binary.LittleEndian.AppendUint16(nil, v)
	case uint32:
		bits = binary.LittleEndian.AppendUint32(nil, v)
	default:
		return fmt.Errorf("pipe policy %d", kind)
	}
	err := winBool(procWinUsbSetPolicy.Addr(),
		s.usb,
		uintptr(s.pipe),
		uintptr(kind),
		uintptr(len(bits)),
		uintptr(unsafe.Pointer(&bits[0])),
	)
	if err != nil {
		traceLog.printf("pipe policy %d: %s", kind, errText(err))
		return fmt.Errorf("WinUsb_SetPipePolicy %d: %w", kind, err)
	}
	traceLog.printf("pipe policy %d: ok (%d byte)", kind, len(bits))
	return nil
}

func (s *sensor) reset() error {
	if s == nil || s.usb == 0 {
		return nil
	}
	err := winBool(procWinUsbReset.Addr(), s.usb, uintptr(s.pipe))
	traceLog.printf("ResetPipe %02x: %s", s.pipe, errText(err))
	return err
}

func (s *sensor) vendor(reqType, req byte, value, index uint16, buf []byte) error {
	n, err := s.control(reqType, req, value, index, buf)
	dir := "OUT"
	if reqType&0x80 != 0 {
		dir = "IN"
	}
	data := ""
	if err == nil && n > 0 && n <= len(buf) {
		data = " data=" + hexSpaced(buf[:n], 64)
	}
	traceLog.printf("control %s req=%02x value=%04x index=%04x len=%d -> %s n=%d%s",
		dir, req, value, index, len(buf), errText(err), n, data)
	return err
}

func (s *sensor) control(reqType, req byte, value, index uint16, buf []byte) (int, error) {
	var pkt [8]byte
	pkt[0] = reqType
	pkt[1] = req
	binary.LittleEndian.PutUint16(pkt[2:], value)
	binary.LittleEndian.PutUint16(pkt[4:], index)
	binary.LittleEndian.PutUint16(pkt[6:], uint16(len(buf)))
	setup := binary.LittleEndian.Uint64(pkt[:])
	var got uint32
	var pbuf uintptr
	if len(buf) > 0 {
		pbuf = uintptr(unsafe.Pointer(&buf[0]))
	}
	err := winBool(procWinUsbControl.Addr(),
		s.usb,
		uintptr(setup),
		pbuf,
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&got)),
		0,
	)
	if err != nil {
		return 0, err
	}
	return int(got), nil
}

var errTimeout = errors.New("timeout")

var timeoutOnce sync.Once

func (s *sensor) read(buf []byte) (int, error) {
	if s.event == 0 {
		return s.readSync(buf)
	}
	var ov windows.Overlapped
	ov.HEvent = s.event
	_ = windows.ResetEvent(s.event)
	var got uint32
	err := winBool(procWinUsbRead.Addr(),
		s.usb,
		uintptr(s.pipe),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&got)),
		uintptr(unsafe.Pointer(&ov)),
	)
	if err == nil {
		return int(got), nil
	}
	var en syscall.Errno
	if !errors.As(err, &en) || en != windows.ERROR_IO_PENDING {
		if errors.Is(err, syscall.Errno(windows.ERROR_SEM_TIMEOUT)) || errors.Is(err, windows.ERROR_TIMEOUT) {
			return 0, errTimeout
		}
		return 0, err
	}
	wait, waitErr := windows.WaitForSingleObject(s.event, readTimeoutMS+200)
	if wait == uint32(windows.WAIT_TIMEOUT) {
		traceLog.printf("lesen: Transfer ohne Abschluss, Pipe abbrechen")
		_ = s.abort()
		_, _ = windows.WaitForSingleObject(s.event, 200)
		return 0, errTimeout
	}
	var n uint32
	ovErr := winBool(procWinUsbOverlapped.Addr(),
		s.usb,
		uintptr(unsafe.Pointer(&ov)),
		uintptr(unsafe.Pointer(&n)),
		0,
	)
	if waitErr != nil {
		return 0, waitErr
	}
	if ovErr != nil {
		if errors.Is(ovErr, syscall.Errno(windows.ERROR_SEM_TIMEOUT)) || errors.Is(ovErr, windows.ERROR_TIMEOUT) || errors.Is(ovErr, windows.ERROR_OPERATION_ABORTED) {
			timeoutOnce.Do(func() {
				traceLog.printf("erstes Leseende ohne Daten: %s", errText(ovErr))
			})
			return 0, errTimeout
		}
		return 0, ovErr
	}
	return int(n), nil
}

func (s *sensor) readSync(buf []byte) (int, error) {
	var got uint32
	err := winBool(procWinUsbRead.Addr(),
		s.usb,
		uintptr(s.pipe),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&got)),
		0,
	)
	if err != nil {
		if errors.Is(err, syscall.Errno(windows.ERROR_SEM_TIMEOUT)) || errors.Is(err, windows.ERROR_TIMEOUT) {
			return 0, errTimeout
		}
		return 0, err
	}
	return int(got), nil
}

func (s *sensor) abort() error {
	if s == nil || s.usb == 0 {
		return nil
	}
	return winBool(procWinUsbAbort.Addr(), s.usb, uintptr(s.pipe))
}

func (s *sensor) close() {
	if s == nil {
		return
	}
	if s.usb != 0 {
		_, _, _ = syscall.SyscallN(procWinUsbFree.Addr(), s.usb)
		s.usb = 0
	}
	if s.file != 0 {
		windows.CloseHandle(s.file)
		s.file = 0
	}
	if s.event != 0 {
		windows.CloseHandle(s.event)
		s.event = 0
	}
}

var (
	enumMu   sync.Mutex
	enumNext time.Time
)

func enumVerbose() bool {
	enumMu.Lock()
	defer enumMu.Unlock()
	now := time.Now()
	if now.Before(enumNext) {
		return false
	}
	enumNext = now.Add(30 * time.Second)
	return true
}

func findSensorPath() (string, error) {
	verbose := enumVerbose()
	r1, _, err := syscall.SyscallN(procGetClassDevs.Addr(),
		uintptr(unsafe.Pointer(&scattGUID)),
		0,
		0,
		uintptr(windows.DIGCF_PRESENT|windows.DIGCF_DEVICEINTERFACE),
	)
	if syscall.Handle(r1) == syscall.InvalidHandle {
		if verbose {
			if err != 0 {
				traceLog.printf("SetupDiGetClassDevs: %s", errText(err))
			} else {
				traceLog.printf("SetupDiGetClassDevs: kein Gerät")
			}
		}
		if err != 0 {
			return "", err
		}
		return "", errNoSensor
	}
	set := syscall.Handle(r1)
	defer syscall.SyscallN(procDestroyDevInfo.Addr(), uintptr(set))
	if verbose {
		traceLog.printf("SetupDiGetClassDevs: ok, GUID {%08X-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
			scattGUID.Data1, scattGUID.Data2, scattGUID.Data3,
			scattGUID.Data4[0], scattGUID.Data4[1], scattGUID.Data4[2], scattGUID.Data4[3],
			scattGUID.Data4[4], scattGUID.Data4[5], scattGUID.Data4[6], scattGUID.Data4[7])
	}

	seen := 0
	for i := uintptr(0); ; i++ {
		data := spInterfaceData{cbSize: uint32(unsafe.Sizeof(spInterfaceData{}))}
		r1, _, enumErr := syscall.SyscallN(procEnumInterfaces.Addr(),
			uintptr(set),
			0,
			uintptr(unsafe.Pointer(&scattGUID)),
			i,
			uintptr(unsafe.Pointer(&data)),
		)
		if r1 == 0 {
			if verbose && seen == 0 {
				traceLog.printf("SetupDiEnumDeviceInterfaces: keine Schnittstelle (%s)", errText(enumErr))
			}
			break
		}
		seen++
		var need uint32
		_, _, callErr := syscall.SyscallN(procGetInterfaceDetail.Addr(),
			uintptr(set),
			uintptr(unsafe.Pointer(&data)),
			0,
			0,
			uintptr(unsafe.Pointer(&need)),
			0,
		)
		if callErr != windows.ERROR_INSUFFICIENT_BUFFER || need < 8 {
			if verbose {
				traceLog.printf("interface[%d] detail: win32 %d need=%d", i, uint32(callErr), need)
			}
			continue
		}
		buf := make([]byte, need)
		cb := uint32(8)
		if unsafe.Sizeof(uintptr(0)) == 4 {
			cb = 6
		}
		*(*uint32)(unsafe.Pointer(&buf[0])) = cb
		r1, _, detailErr := syscall.SyscallN(procGetInterfaceDetail.Addr(),
			uintptr(set),
			uintptr(unsafe.Pointer(&data)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(need),
			uintptr(unsafe.Pointer(&need)),
			0,
		)
		if r1 == 0 {
			if verbose {
				traceLog.printf("interface[%d] detail lesen: %s", i, errText(detailErr))
			}
			continue
		}
		path := windows.UTF16PtrToString((*uint16)(unsafe.Pointer(&buf[4])))
		match := sensorPath(path)
		if verbose {
			traceLog.printf("interface[%d] passt=%v %s", i, match, path)
		}
		if match {
			return path, nil
		}
	}
	if verbose {
		traceLog.printf("kein SCATT Basic VID 1224 PID 1F01, %d Schnittstellen gesehen", seen)
	}
	return "", errNoSensor
}

func sensorPath(path string) bool {
	_, pid, model, ok := classifyPath(path)
	return ok && model == ModelBasic && pid == basicPID
}

type scattUSBDevice struct {
	Path  string
	VID   uint16
	PID   uint16
	Model Model
}

// listScattUSB walks WinUSB interfaces registered under the Basic GUID and
// classifies every VID 1224 path. Expert sensors may use another GUID; until
// captures fill that in, only devices on this interface list are visible.
func listScattUSB() []scattUSBDevice {
	r1, _, _ := syscall.SyscallN(procGetClassDevs.Addr(),
		uintptr(unsafe.Pointer(&scattGUID)),
		0,
		0,
		uintptr(windows.DIGCF_PRESENT|windows.DIGCF_DEVICEINTERFACE),
	)
	if syscall.Handle(r1) == syscall.InvalidHandle {
		return nil
	}
	set := syscall.Handle(r1)
	defer syscall.SyscallN(procDestroyDevInfo.Addr(), uintptr(set))

	var out []scattUSBDevice
	for i := uintptr(0); ; i++ {
		data := spInterfaceData{cbSize: uint32(unsafe.Sizeof(spInterfaceData{}))}
		enumOK, _, _ := syscall.SyscallN(procEnumInterfaces.Addr(),
			uintptr(set),
			0,
			uintptr(unsafe.Pointer(&scattGUID)),
			i,
			uintptr(unsafe.Pointer(&data)),
		)
		if enumOK == 0 {
			break
		}
		var need uint32
		_, _, callErr := syscall.SyscallN(procGetInterfaceDetail.Addr(),
			uintptr(set),
			uintptr(unsafe.Pointer(&data)),
			0,
			0,
			uintptr(unsafe.Pointer(&need)),
			0,
		)
		if callErr != windows.ERROR_INSUFFICIENT_BUFFER || need < 8 {
			continue
		}
		buf := make([]byte, need)
		cb := uint32(8)
		if unsafe.Sizeof(uintptr(0)) == 4 {
			cb = 6
		}
		*(*uint32)(unsafe.Pointer(&buf[0])) = cb
		r1, _, _ := syscall.SyscallN(procGetInterfaceDetail.Addr(),
			uintptr(set),
			uintptr(unsafe.Pointer(&data)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(need),
			uintptr(unsafe.Pointer(&need)),
			0,
		)
		if r1 == 0 {
			continue
		}
		path := windows.UTF16PtrToString((*uint16)(unsafe.Pointer(&buf[4])))
		vid, pid, model, match := classifyPath(path)
		if !match {
			continue
		}
		out = append(out, scattUSBDevice{Path: path, VID: vid, PID: pid, Model: model})
	}
	return out
}

func winBool(proc uintptr, args ...uintptr) error {
	r1, _, err := syscall.SyscallN(proc, args...)
	if r1 == 0 {
		if err != 0 {
			return err
		}
		return syscall.EINVAL
	}
	return nil
}
