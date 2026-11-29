//go:build windows

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmGetMinMaxInfo = 0x0024
	wmSetFont       = 0x0030
	wmCommand       = 0x0111
	wmTimer         = 0x0113

	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsClipChildren     = 0x02000000
	wsBorder           = 0x00800000
	wsTabStop          = 0x00010000
	wsGroup            = 0x00020000

	esAutoHScroll = 0x0080
	esNumber      = 0x2000
	esMultiline   = 0x0004
	esReadOnly    = 0x0800
	esAutoVScroll = 0x0040

	bsDefPush      = 0x0001
	bsAutoCheckbox = 0x0003
	bsAutoRadio    = 0x0009
	bnClicked      = 0
	enKillFocus    = 0x0200
	bmGetCheck     = 0x00F0
	bmSetCheck     = 0x00F1
	bstChecked     = 1

	csHRedraw = 0x0002
	csVRedraw = 0x0001

	srcCopy     = 0x00CC0020
	nullPen     = 8
	nullBrush   = 5
	dcBrush     = 18
	transparent = 1
	taCenter    = 6
	taBaseline  = 24
	colorWindow = 5
	idOut       = 101
	idRange     = 102
	idHz        = 103
	idApply     = 104
	idFull      = 105
	idStatus    = 106
	idLG        = 201
	idLP        = 202
	idKK        = 203
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	pRegisterClass      = user32.NewProc("RegisterClassExW")
	pCreateWindowEx     = user32.NewProc("CreateWindowExW")
	pDefWindowProc      = user32.NewProc("DefWindowProcW")
	pGetMessage         = user32.NewProc("GetMessageW")
	pTranslateMessage   = user32.NewProc("TranslateMessage")
	pDispatchMessage    = user32.NewProc("DispatchMessageW")
	pIsDialogMessage    = user32.NewProc("IsDialogMessageW")
	pPostQuitMessage    = user32.NewProc("PostQuitMessage")
	pPostMessage        = user32.NewProc("PostMessageW")
	pShowWindow         = user32.NewProc("ShowWindow")
	pSetForeground      = user32.NewProc("SetForegroundWindow")
	pUpdateWindow       = user32.NewProc("UpdateWindow")
	pInvalidateRect     = user32.NewProc("InvalidateRect")
	pSetTimer           = user32.NewProc("SetTimer")
	pKillTimer          = user32.NewProc("KillTimer")
	pBeginPaint         = user32.NewProc("BeginPaint")
	pEndPaint           = user32.NewProc("EndPaint")
	pGetClientRect      = user32.NewProc("GetClientRect")
	pMoveWindow         = user32.NewProc("MoveWindow")
	pSetWindowText      = user32.NewProc("SetWindowTextW")
	pGetWindowText      = user32.NewProc("GetWindowTextW")
	pGetWindowTextLen   = user32.NewProc("GetWindowTextLengthW")
	pSendMessage        = user32.NewProc("SendMessageW")
	pLoadCursor         = user32.NewProc("LoadCursorW")
	pLoadIcon           = user32.NewProc("LoadIconW")
	pGetSystemMetrics   = user32.NewProc("GetSystemMetrics")
	pGetDpiForSystem    = user32.NewProc("GetDpiForSystem")
	pSetProcessDPIAware = user32.NewProc("SetProcessDPIAware")
	pFillRect           = user32.NewProc("FillRect")

	pCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	pCreateFont       = gdi32.NewProc("CreateFontW")
	pSelectObject     = gdi32.NewProc("SelectObject")
	pDeleteObject     = gdi32.NewProc("DeleteObject")
	pGetStockObject   = gdi32.NewProc("GetStockObject")
	pSetDCBrushColor  = gdi32.NewProc("SetDCBrushColor")
	pEllipse          = gdi32.NewProc("Ellipse")
	pPolyline         = gdi32.NewProc("Polyline")
	pExtCreatePen     = gdi32.NewProc("ExtCreatePen")
	pCreateCompatible = gdi32.NewProc("CreateCompatibleDC")
	pCreateBitmap     = gdi32.NewProc("CreateCompatibleBitmap")
	pDeleteDC         = gdi32.NewProc("DeleteDC")
	pBitBlt           = gdi32.NewProc("BitBlt")
	pSetBkMode        = gdi32.NewProc("SetBkMode")
	pSetTextColor     = gdi32.NewProc("SetTextColor")
	pSetTextAlign     = gdi32.NewProc("SetTextAlign")
	pTextOut          = gdi32.NewProc("TextOutW")
)

type rect struct {
	left, top, right, bottom int32
}

type winPoint struct {
	x, y int32
}

type logBrush struct {
	style uint32
	color uint32
	hatch uintptr
}

type wndClassEx struct {
	cbSize     uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   windows.Handle
	icon       windows.Handle
	cursor     windows.Handle
	background windows.Handle
	menuName   *uint16
	className  *uint16
	iconSm     windows.Handle
}

type minMaxInfo struct {
	reserved    winPoint
	maxSize     winPoint
	maxPosition winPoint
	minTrack    winPoint
	maxTrack    winPoint
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x       int32
	y       int32
}

// sessionState is the sensor the window paints, plus a short error line.
type sessionState struct {
	mu   sync.Mutex
	proc *reader
	note string
}

func (s *sessionState) setReader(r *reader) {
	s.mu.Lock()
	s.proc = r
	s.mu.Unlock()
}

func (s *sessionState) setNote(t string) {
	s.mu.Lock()
	s.note = t
	s.mu.Unlock()
}

func (s *sessionState) get() (*reader, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proc, s.note
}

var (
	mainHWND     uintptr
	targetHWND   uintptr
	uiFont       uintptr
	uiCfg        *liveCfg
	uiSess       *sessionState
	uiReady      bool
	settingsFile string

	edOut, edRange, edHz uintptr
	edStatus             uintptr
	chkFull              uintptr
	radLG, radLP, radKK  uintptr

	framePts   []point
	frameFace  faceSpec
	frameFull  bool
	frameHalf  float64
	heldHalf   float64
	heldFull   bool
	heldFace   string
	haveHold   bool
	lastHead   string
	lastStatus string
	lastStatAt time.Time

	uiCancel func()
)

func configPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "sids.json"
	}
	return filepath.Join(filepath.Dir(exe), "sids.json")
}

func runWindow(cfg *liveCfg, sess *sessionState, cancel func()) error {
	uiCfg = cfg
	uiSess = sess
	uiCancel = cancel
	settingsFile = configPath()
	frameFace = faceByID(cfg.Face)
	frameFull = cfg.Full
	frameHalf = fitHalf(frameFace, nil, cfg.Full)

	pSetProcessDPIAware.Call()
	dpi := systemDPI()
	inst, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := pLoadCursor.Call(0, 32512)
	icon, _, _ := pLoadIcon.Call(0, 32512)
	cb := windows.NewCallback(wndProc)

	if err := registerClass("sidsFrame", cb, inst, cursor, icon, uintptr(colorWindow+1)); err != nil {
		return err
	}
	if err := registerClass("sidsTarget", cb, inst, cursor, icon, 0); err != nil {
		return err
	}

	scale := dpi / 96
	if scale < 1 {
		scale = 1
	}
	ww, wh := 1080*scale, 800*scale
	sw, _, _ := pGetSystemMetrics.Call(0)
	sh, _, _ := pGetSystemMetrics.Call(1)
	x := (int(sw) - ww) / 2
	y := (int(sh) - wh) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	title := utf16(fmt.Sprintf("sids · Stand %d", cfg.Range))
	className := utf16("sidsFrame")
	hwnd, _, err := pCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow|wsClipChildren,
		u32(x), u32(y), u32(ww), u32(wh),
		0, 0, inst, 0,
	)
	runtime.KeepAlive(title)
	runtime.KeepAlive(className)
	if hwnd == 0 {
		return fmt.Errorf("fenster: %v", err)
	}
	atomic.StoreUintptr(&mainHWND, hwnd)
	uiFont = createUIFont(dpi)

	targetClass := utf16("sidsTarget")
	targetHWND, _, _ = pCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(targetClass)),
		0,
		wsChild|wsVisible,
		0, 0, 10, 10,
		hwnd, 0, inst, 0,
	)
	runtime.KeepAlive(targetClass)

	const editStyle = wsChild | wsVisible | wsTabStop | wsBorder | esAutoHScroll
	edOut = child("EDIT", cfg.Out, editStyle, 101)
	edRange = child("EDIT", strconv.Itoa(cfg.Range), editStyle|esNumber, idRange)
	edHz = child("EDIT", strconv.Itoa(cfg.Hz), editStyle|esNumber, idHz)
	child("BUTTON", "Übernehmen", wsChild|wsVisible|wsTabStop|bsDefPush, idApply)
	radLG = child("BUTTON", "Luftgewehr", wsChild|wsVisible|wsTabStop|wsGroup|bsAutoRadio, idLG)
	radLP = child("BUTTON", "Luftpistole", wsChild|wsVisible|wsTabStop|bsAutoRadio, idLP)
	radKK = child("BUTTON", "Kleinkaliber", wsChild|wsVisible|wsTabStop|bsAutoRadio, idKK)
	chkFull = child("BUTTON", "Ganze Scheibe", wsChild|wsVisible|wsTabStop|wsGroup|bsAutoCheckbox, idFull)
	edStatus = child("EDIT", "", wsChild|wsVisible|wsBorder|esMultiline|esReadOnly|esAutoVScroll, idStatus)

	switch cfg.Face {
	case "lp":
		check(radLP, true)
	case "kk":
		check(radKK, true)
	default:
		check(radLG, true)
	}
	if cfg.Full {
		check(chkFull, true)
	}
	for _, h := range []uintptr{edOut, edRange, edHz, radLG, radLP, radKK, chkFull, edStatus} {
		send(h, wmSetFont, uiFont, 1)
	}
	// The apply button was created without keeping the handle; set its font via the id.
	applyHWND := findChild(idApply)
	send(applyHWND, wmSetFont, uiFont, 1)

	uiReady = true
	updateFrame()
	refreshStatus()
	layout()
	pShowWindow.Call(hwnd, 5)
	pUpdateWindow.Call(hwnd)
	pUpdateWindow.Call(targetHWND)
	pSetForeground.Call(hwnd)
	pSetTimer.Call(targetHWND, 1, 20, 0)
	hideOwnConsole()

	var m winMsg
	for {
		ret, _, gerr := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			if int32(ret) < 0 {
				return fmt.Errorf("nachricht: %v", gerr)
			}
			return nil
		}
		dlg, _, _ := pIsDialogMessage.Call(hwnd, uintptr(unsafe.Pointer(&m)))
		if dlg != 0 {
			continue
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func findChild(id uintptr) uintptr {
	// GW order is not needed: GetDlgItem is the lookup by id.
	p := user32.NewProc("GetDlgItem")
	h, _, _ := p.Call(atomic.LoadUintptr(&mainHWND), id)
	return h
}

func registerClass(name string, cb, inst, cursor, icon, bg uintptr) error {
	clsName := utf16(name)
	wc := wndClassEx{
		style:      csHRedraw | csVRedraw,
		wndProc:    cb,
		instance:   windows.Handle(inst),
		icon:       windows.Handle(icon),
		cursor:     windows.Handle(cursor),
		background: windows.Handle(bg),
		className:  clsName,
		iconSm:     windows.Handle(icon),
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	atom, _, err := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(clsName)
	runtime.KeepAlive(&wc)
	if atom == 0 {
		return fmt.Errorf("klasse %s: %v", name, err)
	}
	return nil
}

func child(class, title string, style int, id uintptr) uintptr {
	cls := utf16(class)
	name := utf16(title)
	hwnd, _, _ := pCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(name)),
		uintptr(style),
		0, 0, 10, 10,
		atomic.LoadUintptr(&mainHWND),
		id,
		0, 0,
	)
	runtime.KeepAlive(cls)
	runtime.KeepAlive(name)
	return hwnd
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if hwnd == targetHWND && targetHWND != 0 {
		switch msg {
		case wmEraseBkgnd:
			return 1
		case wmTimer:
			updateFrame()
			refreshStatus()
			pInvalidateRect.Call(hwnd, 0, 0)
			return 0
		case wmPaint:
			paintTarget(hwnd)
			return 0
		}
	}
	switch msg {
	case wmDestroy:
		if hwnd == atomic.LoadUintptr(&mainHWND) {
			pKillTimer.Call(targetHWND, 1)
			if uiCfg != nil {
				_ = saveSettings(settingsFile, uiCfg.snapshot())
			}
			if uiCancel != nil {
				uiCancel()
			}
			atomic.StoreUintptr(&mainHWND, 0)
			pPostQuitMessage.Call(0)
			return 0
		}
	case wmSize:
		if hwnd == atomic.LoadUintptr(&mainHWND) {
			layout()
			return 0
		}
	case wmCommand:
		if uiReady {
			onCommand(loword(wParam), hiword(wParam))
		}
		return 0
	case wmGetMinMaxInfo:
		info := (*minMaxInfo)(unsafe.Pointer(lParam))
		dpi := systemDPI()
		scale := dpi / 96
		if scale < 1 {
			scale = 1
		}
		info.minTrack.x = int32(920 * scale)
		info.minTrack.y = int32(640 * scale)
		return 0
	}
	ret, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func onCommand(id, note uint16) {
	switch id {
	case idApply:
		applyFromUI()
	case idOut, idRange, idHz:
		if note == enKillFocus {
			applyFromUI()
		}
	case idLG, idLP, idKK, idFull:
		if note != bnClicked {
			return
		}
		face := "lg"
		switch id {
		case idLP:
			face = "lp"
		case idKK:
			face = "kk"
		default:
			if checked(radLP) {
				face = "lp"
			} else if checked(radKK) {
				face = "kk"
			}
		}
		uiCfg.setView(face, checked(chkFull))
		persist()
		updateFrame()
		pInvalidateRect.Call(targetHWND, 0, 0)
	}
}

func applyFromUI() {
	out := strings.TrimSpace(windowText(edOut))
	rangeN, errR := strconv.Atoi(strings.TrimSpace(windowText(edRange)))
	hz, errH := strconv.Atoi(strings.TrimSpace(windowText(edHz)))
	if errR != nil || rangeN < 1 {
		uiSess.setNote("Stand muss mindestens 1 sein")
		return
	}
	if errH != nil || hz < 1 {
		hz = 1
	}
	if hz > 20 {
		hz = 20
	}
	if _, err := net.ResolveUDPAddr("udp", out); err != nil {
		uiSess.setNote("Adresse ungültig")
		return
	}
	uiCfg.setSend(out, rangeN, hz)
	setText(edHz, strconv.Itoa(hz))
	setText(atomic.LoadUintptr(&mainHWND), fmt.Sprintf("sids · Stand %d", rangeN))
	if _, note := uiSess.get(); strings.HasPrefix(note, "Stand") || strings.HasPrefix(note, "Adresse") || strings.HasPrefix(note, "Speichern") {
		uiSess.setNote("")
	}
	persist()
}

func persist() {
	if err := saveSettings(settingsFile, uiCfg.snapshot()); err != nil {
		uiSess.setNote("Speichern: " + err.Error())
	}
}

func layout() {
	hwnd := atomic.LoadUintptr(&mainHWND)
	if hwnd == 0 || targetHWND == 0 {
		return
	}
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.right)
	h := int(rc.bottom)
	if w < 40 || h < 40 {
		return
	}
	margin := 16
	panel := 280
	side := h - 2*margin
	maxSide := w - panel - 3*margin
	if side > maxSide {
		side = maxSide
	}
	if side < 80 {
		side = 80
	}
	move(targetHWND, margin, margin, side, side)
	x := margin + side + margin
	pw := w - x - margin
	if pw < 80 {
		pw = 80
	}
	y := margin
	y = placeLabeled(x, y, pw, "Dashboard", edOut)
	y = placeLabeled(x, y, pw, "Stand", edRange)
	y = placeLabeled(x, y, pw, "Masterdisplay (Hz)", edHz)
	y = move(findChild(idApply), x, y, pw, 28) + 14
	y = move(radLG, x, y, pw, 22) + 2
	y = move(radLP, x, y, pw, 22) + 2
	y = move(radKK, x, y, pw, 22) + 10
	y = move(chkFull, x, y, pw, 22) + 12
	rest := h - margin - y
	if rest < 40 {
		rest = 40
	}
	move(edStatus, x, y, pw, rest)
}

// placeLabeled draws a static caption above the field. The caption window is
// created on the first call and kept on the field via GWLP? We create captions
// once and find them by storing handles. See captionOf.
func placeLabeled(x, y, w int, caption string, field uintptr) int {
	cap := captionOf(field, caption)
	y = move(cap, x, y, w, 18) + 2
	return move(field, x, y, w, 26) + 12
}

var captions = map[uintptr]uintptr{}

func captionOf(field uintptr, text string) uintptr {
	if h := captions[field]; h != 0 {
		return h
	}
	h := child("STATIC", text, wsChild|wsVisible, 0)
	send(h, wmSetFont, uiFont, 1)
	captions[field] = h
	return h
}

func move(hwnd uintptr, x, y, w, h int) int {
	if hwnd != 0 {
		pMoveWindow.Call(hwnd, u32(x), u32(y), u32(w), u32(h), 1)
	}
	return y + h
}

func updateFrame() (n int, phase string, open bool) {
	if uiCfg == nil {
		return 0, "", false
	}
	id, full := uiCfg.view()
	frameFace = faceByID(id)
	frameFull = full
	proc, _ := uiSess.get()
	if proc != nil {
		open = true
		phase = proc.aimPhase()
		if live, ok := proc.current(); ok {
			n = len(live.pts)
			framePts = decimate(visiblePoints(live.pts), 1, 1200)
		} else {
			framePts = nil
		}
	}
	want := fitHalf(frameFace, framePts, full)
	if !haveHold || full != heldFull || frameFace.ID != heldFace || len(framePts) == 0 {
		heldHalf = want
		heldFull = full
		heldFace = frameFace.ID
		haveHold = true
	} else if want > heldHalf {
		heldHalf = want
	}
	frameHalf = heldHalf
	return n, phase, open
}

func refreshStatus() {
	if edStatus == 0 || uiCfg == nil {
		return
	}
	n, phase, open := 0, "", false
	proc, note := uiSess.get()
	if proc != nil {
		open = true
		phase = proc.aimPhase()
		if live, ok := proc.current(); ok {
			n = len(live.pts)
		}
	}
	out, rangeN, hz := uiCfg.send()
	head := note + "|" + phaseLabel(phase, n, open) + "|" + out + "|" + strconv.Itoa(rangeN) + "|" + strconv.Itoa(hz)
	now := time.Now()
	if head == lastHead && now.Sub(lastStatAt) < 250*time.Millisecond {
		return
	}
	lastHead = head
	lastStatAt = now
	var b strings.Builder
	if note != "" {
		b.WriteString(note)
		b.WriteString("\r\n")
	}
	b.WriteString(phaseLabel(phase, n, open))
	fmt.Fprintf(&b, "\r\nStand %d · %s · %d Hz · %d Punkte\r\n\r\nDie Linie hier kommt direkt vom Sensor.\r\nHz gilt nur für das Masterdisplay.",
		rangeN, out, hz, n)
	text := b.String()
	if text == lastStatus {
		return
	}
	lastStatus = text
	setText(edStatus, text)
}

func phaseLabel(phase string, n int, open bool) string {
	switch phase {
	case "calibration":
		if n > 0 {
			return "Kalibrierungsschuss"
		}
		return "Kalibrierungsschuss. Auf die Scheibe halten."
	case "shot":
		return "Gewerteter Schuss"
	default:
		if open {
			return "Sensor offen"
		}
		return "Sensor wird gesucht"
	}
}

type frame struct {
	left, top, size int
	half            float64
}

func (f frame) scale() float64 {
	if f.half <= 0 {
		return 1
	}
	return float64(f.size) / (2 * f.half)
}

func (f frame) px(x, y float64) (int, int) {
	s := f.scale()
	cx := f.left + f.size/2
	cy := f.top + f.size/2
	return cx + int(round(x*s)), cy - int(round(y*s))
}

func (f frame) rad(mm float64) int {
	r := int(round(mm * f.scale()))
	if r < 1 {
		return 1
	}
	return r
}

func round(v float64) float64 {
	if v < 0 {
		return v - 0.5
	}
	return v + 0.5
}

func paintTarget(hwnd uintptr) {
	var ps [80]byte
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps[0])))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps[0])))
	if hdc == 0 {
		return
	}
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.right)
	h := int(rc.bottom)
	if w < 2 || h < 2 {
		return
	}
	mem, _, _ := pCreateCompatible.Call(hdc)
	bmp, _, _ := pCreateBitmap.Call(hdc, uintptr(w), uintptr(h))
	if mem == 0 || bmp == 0 {
		if mem != 0 {
			pDeleteDC.Call(mem)
		}
		if bmp != 0 {
			pDeleteObject.Call(bmp)
		}
		return
	}
	oldBmp, _, _ := pSelectObject.Call(mem, bmp)
	fillDC(mem, rect{0, 0, int32(w), int32(h)}, cref(236, 239, 241))

	pad := 10
	side := w
	if h < w {
		side = h
	}
	side -= 2 * pad
	if side > 20 && frameHalf > 0 {
		fr := frame{left: (w - side) / 2, top: (h - side) / 2, size: side, half: frameHalf}
		paintFace(mem, fr, frameFace)
		paintTrace(mem, fr, framePts)
	}
	pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, srcCopy)
	pSelectObject.Call(mem, oldBmp)
	pDeleteObject.Call(bmp)
	pDeleteDC.Call(mem)
}

func paintFace(hdc uintptr, fr frame, face faceSpec) {
	cx, cy := fr.px(0, 0)
	fillEllipse(hdc, cx, cy, fr.rad(face.Outer()), cref(255, 255, 255))
	fillEllipse(hdc, cx, cy, fr.rad(face.BlackR()), cref(0, 0, 0))
	white := makePen(cref(255, 255, 255), penPx(face.Stroke, fr.scale(), 1, 6))
	black := makePen(cref(20, 20, 20), penPx(face.Stroke, fr.scale(), 1, 6))
	defer func() {
		if white != 0 {
			pDeleteObject.Call(white)
		}
		if black != 0 {
			pDeleteObject.Call(black)
		}
	}()
	for ring := 1; ring <= 10; ring++ {
		rmm := face.Radius(ring)
		if ring == 10 && face.InnerTen >= rmm-0.01 {
			continue
		}
		pen := black
		if ring >= face.BlackFrom {
			pen = white
		}
		strokeEllipse(hdc, cx, cy, fr.rad(rmm), pen)
	}
	if face.InnerTen > 0 {
		fillEllipse(hdc, cx, cy, fr.rad(face.InnerTen), cref(255, 255, 255))
	}
	drawRingNumbers(hdc, fr, face)
}

func drawRingNumbers(hdc uintptr, fr frame, face faceSpec) {
	px := penPx(face.Step*0.42, fr.scale(), 0, 28)
	if px < 11 {
		return
	}
	font := makeFont(px)
	if font == 0 {
		return
	}
	old, _, _ := pSelectObject.Call(hdc, font)
	pSetBkMode.Call(hdc, transparent)
	pSetTextAlign.Call(hdc, taCenter|taBaseline)
	for ring := 1; ring <= 8; ring++ {
		mid := (face.Radius(ring) + face.Radius(ring+1)) / 2
		if fr.rad(mid) > fr.size/2-4 {
			continue
		}
		col := cref(20, 20, 20)
		if ring >= face.BlackFrom {
			col = cref(255, 255, 255)
		}
		pSetTextColor.Call(hdc, uintptr(col))
		label := utf16(strconv.Itoa(ring))
		for _, d := range [][2]float64{{0, mid}, {0, -mid}, {mid, 0}, {-mid, 0}} {
			x, y := fr.px(d[0], d[1])
			pTextOut.Call(hdc, u32(x), u32(y-px/3), uintptr(unsafe.Pointer(label)), uintptr(len(strconv.Itoa(ring))))
		}
		runtime.KeepAlive(label)
	}
	pSelectObject.Call(hdc, old)
	pDeleteObject.Call(font)
}

func paintTrace(hdc uintptr, fr frame, pts []point) {
	if len(pts) == 0 {
		return
	}
	pix := make([]winPoint, 0, len(pts))
	var lx, ly int = -99999, -99999
	for _, p := range pts {
		x, y := fr.px(p.X, p.Y)
		if x == lx && y == ly {
			continue
		}
		pix = append(pix, winPoint{int32(x), int32(y)})
		lx, ly = x, y
	}
	if len(pix) == 0 {
		return
	}
	if len(pix) >= 2 {
		strokePoly(hdc, pix, cref(244, 247, 248), penPx(0.55, fr.scale(), 3, 10))
		strokePoly(hdc, pix, cref(0x14, 0x7a, 0x3d), penPx(0.28, fr.scale(), 2, 8))
	}
	end := pix[len(pix)-1]
	dot := penPx(0.55, fr.scale(), 4, 14)
	fillEllipse(hdc, int(end.x), int(end.y), dot+penPx(0.15, fr.scale(), 1, 4), cref(244, 247, 248))
	fillEllipse(hdc, int(end.x), int(end.y), dot, cref(0x14, 0x7a, 0x3d))
}

func strokePoly(hdc uintptr, pts []winPoint, col uint32, width int) {
	pen := makePen(col, width)
	if pen == 0 || len(pts) < 2 {
		if pen != 0 {
			pDeleteObject.Call(pen)
		}
		return
	}
	old, _, _ := pSelectObject.Call(hdc, pen)
	pPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	runtime.KeepAlive(pts)
	pSelectObject.Call(hdc, old)
	pDeleteObject.Call(pen)
}

func fillEllipse(hdc uintptr, cx, cy, rad int, col uint32) {
	if rad < 1 {
		return
	}
	brush, _, _ := pGetStockObject.Call(dcBrush)
	pen, _, _ := pGetStockObject.Call(nullPen)
	pSetDCBrushColor.Call(hdc, uintptr(col))
	oldB, _, _ := pSelectObject.Call(hdc, brush)
	oldP, _, _ := pSelectObject.Call(hdc, pen)
	pEllipse.Call(hdc, u32(cx-rad), u32(cy-rad), u32(cx+rad), u32(cy+rad))
	pSelectObject.Call(hdc, oldB)
	pSelectObject.Call(hdc, oldP)
}

func strokeEllipse(hdc uintptr, cx, cy, rad int, pen uintptr) {
	if pen == 0 || rad < 1 {
		return
	}
	brush, _, _ := pGetStockObject.Call(nullBrush)
	oldB, _, _ := pSelectObject.Call(hdc, brush)
	oldP, _, _ := pSelectObject.Call(hdc, pen)
	pEllipse.Call(hdc, u32(cx-rad), u32(cy-rad), u32(cx+rad), u32(cy+rad))
	pSelectObject.Call(hdc, oldB)
	pSelectObject.Call(hdc, oldP)
}

func fillDC(hdc uintptr, r rect, col uint32) {
	br, _, _ := pCreateSolidBrush.Call(uintptr(col))
	if br == 0 {
		return
	}
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), br)
	pDeleteObject.Call(br)
}

func makePen(col uint32, width int) uintptr {
	if width < 1 {
		width = 1
	}
	lb := logBrush{color: col}
	h, _, _ := pExtCreatePen.Call(0x00010000, uintptr(width), uintptr(unsafe.Pointer(&lb)), 0, 0)
	runtime.KeepAlive(&lb)
	return h
}

func makeFont(height int) uintptr {
	name := utf16("Arial")
	h, _, _ := pCreateFont.Call(
		u32(-height), 0, 0, 0,
		400, 0, 0, 0,
		1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(name)),
	)
	runtime.KeepAlive(name)
	return h
}

func createUIFont(dpi int) uintptr {
	height := -(dpi * 11) / 72
	if height > -12 {
		height = -12
	}
	name := utf16("Segoe UI")
	h, _, _ := pCreateFont.Call(
		u32(height), 0, 0, 0,
		400, 0, 0, 0,
		1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(name)),
	)
	runtime.KeepAlive(name)
	return h
}

func systemDPI() int {
	if pGetDpiForSystem.Find() == nil {
		v, _, _ := pGetDpiForSystem.Call()
		if v >= 96 {
			return int(v)
		}
	}
	return 96
}

func cref(r, g, b uint32) uint32 {
	return r | g<<8 | b<<16
}

func u32(v int) uintptr {
	return uintptr(int32(v))
}

func loword(v uintptr) uint16 { return uint16(v & 0xffff) }
func hiword(v uintptr) uint16 { return uint16((v >> 16) & 0xffff) }

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

func setText(hwnd uintptr, s string) {
	if hwnd == 0 {
		return
	}
	p := utf16(s)
	pSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

func windowText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	n, _, _ := pGetWindowTextLen.Call(hwnd)
	buf := make([]uint16, n+1)
	pGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}

func send(hwnd, msg, w, l uintptr) uintptr {
	r, _, _ := pSendMessage.Call(hwnd, msg, w, l)
	return r
}

func check(hwnd uintptr, on bool) {
	v := uintptr(0)
	if on {
		v = bstChecked
	}
	send(hwnd, bmSetCheck, v, 0)
}

func checked(hwnd uintptr) bool {
	return send(hwnd, bmGetCheck, 0, 0) == bstChecked
}

func postClose() bool {
	h := atomic.LoadUintptr(&mainHWND)
	if h == 0 {
		return false
	}
	pPostMessage.Call(h, wmClose, 0, 0)
	return true
}

func hideOwnConsole() {
	k := windows.NewLazySystemDLL("kernel32.dll")
	getList := k.NewProc("GetConsoleProcessList")
	var ids [8]uint32
	n, _, _ := getList.Call(uintptr(unsafe.Pointer(&ids[0])), 8)
	if n != 1 {
		return
	}
	getWnd := k.NewProc("GetConsoleWindow")
	hwnd, _, _ := getWnd.Call()
	if hwnd != 0 {
		pShowWindow.Call(hwnd, 0)
	}
}
