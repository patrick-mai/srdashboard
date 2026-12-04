package scattfile

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const pageSize = 4096

// Table text copied from a Scatt Basic 20.05.31 database (user_version 5).
const (
	sqlPersons        = "CREATE TABLE persons (     person_id INTEGER PRIMARY KEY,     name TEXT NOT NULL         CHECK(TYPEOF(name)='text'),     name_uppercase TEXT NOT NULL         CHECK(TYPEOF(name_uppercase)='text'),     UNIQUE (name_uppercase) )"
	sqlSessions       = "CREATE TABLE sessions (    session_id INTEGER PRIMARY KEY,    uuid VARCHAR(38)        NOT NULL        CHECK(TYPEOF(uuid)='text' AND LENGTH(uuid)=38),    person_id INTEGER NOT NULL,    target_uuid VARCHAR(38)        NOT NULL        CHECK(TYPEOF(target_uuid)='text' AND LENGTH(target_uuid)=38),    distanceUnits INTEGER NOT NULL DEFAULT 2,    distance REAL NOT NULL        CHECK(TYPEOF(distance)='real'),    caliberUnits INTEGER NOT NULL DEFAULT 1,    caliber REAL NOT NULL        CHECK(TYPEOF(caliber)='real'),    timer INTEGER NOT NULL        CHECK(TYPEOF(timer)='integer' AND timer>0),    shot_count INTEGER NOT NULL        CHECK(TYPEOF(shot_count)='integer' AND shot_count>=0),    match_shot_count INTEGER NOT NULL        CHECK(TYPEOF(match_shot_count)='integer' AND match_shot_count>=0),    sample_rate INTEGER NOT NULL        CHECK(TYPEOF(sample_rate)='integer' AND sample_rate>=50),    position INTEGER NOT NULL        CHECK(TYPEOF(position)='integer' AND position in (0,1,2,3)),    comments TEXT,    properties BLOB NOT NULL,    result INTEGER        CHECK(TYPEOF(result)='integer'),    F INTEGER NOT NULL DEFAULT 0        CHECK(TYPEOF(F)='integer'),    UNIQUE(uuid),    FOREIGN KEY(person_id) REFERENCES persons (person_id))"
	sqlTraces         = "CREATE TABLE traces (     trace_id INTEGER PRIMARY KEY,     session_id INTEGER NOT NULL,     timer INTEGER NOT NULL         CHECK(TYPEOF(timer)='integer' AND timer>0),     timer_enter INTEGER NOT NULL DEFAULT -1        CHECK(TYPEOF(timer_enter)='integer'),     data BLOB NOT NULL,     properties BLOB NOT NULL,     FOREIGN KEY(session_id) REFERENCES session (session_id) )"
	sqlShots          = "CREATE TABLE shots (     shot_id INTEGER PRIMARY KEY,     trace_id INTEGER NOT NULL,     timer INTEGER NOT NULL         CHECK(TYPEOF(timer)='integer' AND timer>0),     trace_offset INTEGER NOT NULL         CHECK(TYPEOF(trace_offset)='integer' AND trace_offset>=0),     phase REAL         CHECK(phase ISNULL OR (TYPEOF(phase)='real' and phase >= 0 and phase <= 1)),     match_shot INTEGER NOT NULL DEFAULT 1        CHECK(TYPEOF(match_shot)='integer'),     deleted INTEGER NOT NULL DEFAULT 0         CHECK(TYPEOF(deleted)='integer'),     favorite INTEGER NOT NULL DEFAULT 0         CHECK(TYPEOF(favorite)='integer'),     missed INTEGER NOT NULL         CHECK(TYPEOF(missed)='integer'),     comments TEXT,     properties BLOB NOT NULL,     FOREIGN KEY(trace_id) REFERENCES traces (trace_id) )"
	sqlPersonsName    = "CREATE UNIQUE INDEX persons_name_ix     ON persons (name_uppercase)"
	sqlSessionsUUID   = "CREATE UNIQUE INDEX sessions_uuid_ix ON sessions (uuid)"
	sqlSessionsPerson = "CREATE INDEX sessions_person_id_ix ON sessions (person_id)"
	sqlSessionsTimer  = "CREATE INDEX sessions_timer_ix ON sessions (timer ASC)"
	sqlTracesTimer    = "CREATE INDEX traces_timer_ix ON traces (timer ASC)"
	sqlTracesSession  = "CREATE INDEX traces_session_id_ix ON traces (session_id)"
	sqlShotsTimer     = "CREATE INDEX shots_timer_ix ON shots (timer ASC)"
	sqlShotsTrace     = "CREATE INDEX shots_trace_id_ix ON shots (trace_id)"
)

// Air-pistol target used by the local Scatt Basic installation.
const defaultTarget = "{26044802-5B13-48d6-A5F8-BE777C9BED82}"

type sqlDB struct {
	pages [][]byte
}

func (d *sqlDB) alloc() (int, []byte) {
	d.pages = append(d.pages, make([]byte, pageSize))
	return len(d.pages), d.pages[len(d.pages)-1]
}

type sqlCell struct {
	rowid   int64
	payload []byte
}

func (d *sqlDB) writeTable(cells []sqlCell) int {
	if len(cells) == 0 {
		n, page := d.alloc()
		page[0] = 0x0d
		binary.BigEndian.PutUint16(page[5:7], pageSize)
		return n
	}
	var leaves []int
	var maxIDs []int64
	var group []sqlCell
	used := 8
	flush := func() {
		if len(group) == 0 {
			return
		}
		leaves = append(leaves, d.writeLeaf(group, 0))
		maxIDs = append(maxIDs, group[len(group)-1].rowid)
		group = nil
		used = 8
	}
	for _, c := range cells {
		need := 2 + tableCellSize(c)
		if len(group) > 0 && used+need > pageSize {
			flush()
		}
		group = append(group, c)
		used += need
	}
	flush()
	if len(leaves) == 1 {
		return leaves[0]
	}
	return d.writeInterior(leaves, maxIDs)
}

func tableCellSize(c sqlCell) int {
	local, overflow := payloadSplit(len(c.payload))
	n := varintLen(uint64(len(c.payload))) + varintLen(uint64(c.rowid)) + local
	if overflow {
		n += 4
	}
	return n
}

func (d *sqlDB) writeLeaf(cells []sqlCell, headerAt int) int {
	n, page := d.alloc()
	d.placeLeaf(page, headerAt, cells)
	return n
}

func (d *sqlDB) placeLeaf(page []byte, headerAt int, cells []sqlCell) {
	bodies := make([][]byte, len(cells))
	for i, c := range cells {
		localN, overflow := payloadSplit(len(c.payload))
		body := make([]byte, 0, localN+12)
		body = appendVarint(body, uint64(len(c.payload)))
		body = appendVarint(body, uint64(c.rowid))
		body = append(body, c.payload[:localN]...)
		if overflow {
			ptr := d.writeOverflow(c.payload[localN:])
			var p [4]byte
			binary.BigEndian.PutUint32(p[:], uint32(ptr))
			body = append(body, p[:]...)
		}
		bodies[i] = body
	}
	placeBodies(page, headerAt, 0x0d, bodies)
}

// writeIndex writes an index btree. payloads are already in index order.
// A key that separates two leaves is stored on the interior page, which is
// where SQLite keeps that entry.
func (d *sqlDB) writeIndex(payloads [][]byte) int {
	if len(payloads) == 0 || indexFits(indexCells(payloads)) {
		n, page := d.alloc()
		page[0] = 0x0a
		if len(payloads) == 0 {
			binary.BigEndian.PutUint16(page[5:], pageSize)
			return n
		}
		placeBodies(page, 0, 0x0a, indexCells(payloads))
		return n
	}
	var leaves [][][]byte
	var seps [][]byte
	rest := payloads
	for len(rest) > 0 {
		cells := indexCells(rest)
		if indexFits(cells) {
			leaves = append(leaves, cells)
			break
		}
		n := 1
		for n < len(rest)-1 && indexFits(indexCells(rest[:n+1])) {
			n++
		}
		if n > len(rest)-2 {
			n = len(rest) - 2
		}
		if n < 1 {
			n = 1
		}
		leaves = append(leaves, indexCells(rest[:n]))
		seps = append(seps, rest[n])
		rest = rest[n+1:]
	}
	pages := make([]int, len(leaves))
	for i, leaf := range leaves {
		pg, page := d.alloc()
		placeBodies(page, 0, 0x0a, leaf)
		pages[i] = pg
	}
	return d.writeIndexInterior(pages, seps)
}

func indexCells(payloads [][]byte) [][]byte {
	out := make([][]byte, len(payloads))
	for i, p := range payloads {
		out[i] = append(appendVarint(nil, uint64(len(p))), p...)
	}
	return out
}

func indexFits(cells [][]byte) bool {
	used := 8
	for _, c := range cells {
		used += 2 + len(c)
		if used > pageSize {
			return false
		}
	}
	return true
}

func (d *sqlDB) writeIndexInterior(leaves []int, seps [][]byte) int {
	n, page := d.alloc()
	page[0] = 0x02
	binary.BigEndian.PutUint32(page[8:], uint32(leaves[len(leaves)-1]))
	binary.BigEndian.PutUint16(page[3:], uint16(len(seps)))
	tail := pageSize
	for i := len(seps) - 1; i >= 0; i-- {
		body := make([]byte, 4)
		binary.BigEndian.PutUint32(body, uint32(leaves[i]))
		body = appendVarint(body, uint64(len(seps[i])))
		body = append(body, seps[i]...)
		tail -= len(body)
		copy(page[tail:], body)
		binary.BigEndian.PutUint16(page[12+2*i:], uint16(tail))
	}
	start := pageSize
	if len(seps) > 0 {
		start = tail
	}
	binary.BigEndian.PutUint16(page[5:], uint16(start))
	return n
}

func placeBodies(page []byte, headerAt int, kind byte, bodies [][]byte) {
	tail := pageSize
	for i := len(bodies) - 1; i >= 0; i-- {
		tail -= len(bodies[i])
		copy(page[tail:], bodies[i])
		binary.BigEndian.PutUint16(page[headerAt+8+2*i:], uint16(tail))
	}
	page[headerAt] = kind
	binary.BigEndian.PutUint16(page[headerAt+3:], uint16(len(bodies)))
	start := uint16(pageSize)
	if len(bodies) > 0 {
		start = uint16(tail)
	}
	binary.BigEndian.PutUint16(page[headerAt+5:], start)
}

func (d *sqlDB) writeOverflow(data []byte) int {
	chunk := pageSize - 4
	first := 0
	var prev []byte
	for len(data) > 0 {
		n := chunk
		if n > len(data) {
			n = len(data)
		}
		pg, page := d.alloc()
		if first == 0 {
			first = pg
		}
		if prev != nil {
			binary.BigEndian.PutUint32(prev[:4], uint32(pg))
		}
		copy(page[4:], data[:n])
		data = data[n:]
		prev = page
	}
	return first
}

func (d *sqlDB) writeInterior(leaves []int, maxIDs []int64) int {
	// One interior page points at every leaf. A training does not grow past
	// the few hundred child pointers that fit on a page.
	if len(leaves) > 400 {
		var upper []int
		var upperIDs []int64
		for len(leaves) > 0 {
			n := 400
			if n > len(leaves) {
				n = len(leaves)
			}
			upper = append(upper, d.writeInterior(leaves[:n], maxIDs[:n]))
			upperIDs = append(upperIDs, maxIDs[n-1])
			leaves = leaves[n:]
			maxIDs = maxIDs[n:]
		}
		return d.writeInterior(upper, upperIDs)
	}
	n, page := d.alloc()
	page[0] = 0x05
	binary.BigEndian.PutUint32(page[8:], uint32(leaves[len(leaves)-1]))
	binary.BigEndian.PutUint16(page[3:], uint16(len(leaves)-1))
	tail := pageSize
	for i := len(leaves) - 2; i >= 0; i-- {
		body := make([]byte, 4)
		binary.BigEndian.PutUint32(body, uint32(leaves[i]))
		body = appendVarint(body, uint64(maxIDs[i]))
		tail -= len(body)
		copy(page[tail:], body)
		binary.BigEndian.PutUint16(page[12+2*i:], uint16(tail))
	}
	start := pageSize
	if len(leaves) > 1 {
		start = tail
	}
	binary.BigEndian.PutUint16(page[5:], uint16(start))
	return n
}

func (d *sqlDB) bytes() []byte {
	out := make([]byte, 0, len(d.pages)*pageSize)
	for _, p := range d.pages {
		out = append(out, p...)
	}
	hdr := out[:100]
	copy(hdr, "SQLite format 3\x00")
	binary.BigEndian.PutUint16(hdr[16:], pageSize)
	hdr[18] = 1
	hdr[19] = 1
	hdr[21] = 64
	hdr[22] = 32
	hdr[23] = 32
	binary.BigEndian.PutUint32(hdr[24:], 1)
	binary.BigEndian.PutUint32(hdr[28:], uint32(len(d.pages)))
	binary.BigEndian.PutUint32(hdr[40:], 1)
	binary.BigEndian.PutUint32(hdr[44:], 4)
	binary.BigEndian.PutUint32(hdr[56:], 1)
	binary.BigEndian.PutUint32(hdr[60:], 5)
	binary.BigEndian.PutUint32(hdr[92:], 1)
	binary.BigEndian.PutUint32(hdr[96:], 3049000)
	return out
}

func payloadSplit(n int) (local int, overflow bool) {
	// Table-leaf overflow split from the SQLite file format.
	// X is the usable page size minus 35. K is compared with X, not with
	// the smaller index-page limit.
	const u = pageSize
	x := u - 35
	if n <= x {
		return n, false
	}
	m := ((u-12)*32)/255 - 23
	k := m + ((n - m) % (u - 4))
	if k <= x {
		return k, true
	}
	return m, true
}

func writeSQLite(s Session) ([]byte, error) {
	rate := s.SampleRate
	if rate < 50 {
		rate = 100
	}
	started := s.StartedMs
	if started <= 0 {
		started = 1
	}
	props, err := EncodeVendorProps(sessionProps(s))
	if err != nil {
		return nil, err
	}
	empty, err := EncodeVendorProps(VendorProps{})
	if err != nil {
		return nil, err
	}
	name := "Bahn " + strconv.Itoa(s.Range)
	if s.Range < 1 {
		name = "Bahn 1"
	}
	d := &sqlDB{}
	d.alloc() // page 1, filled once the other roots are known

	person := sqlCell{rowid: 1, payload: record(
		sqlNull(),
		sqlText(name),
		sqlText(strings.ToUpper(name)),
	)}
	personRoot := d.writeTable([]sqlCell{person})
	upper := strings.ToUpper(name)
	nameKey := [][]byte{record(sqlText(upper), sqlInt(1))}
	personIndex := d.writeIndex(nameKey)
	personNameIndex := d.writeIndex(nameKey)

	uuid := sessionUUID(s)
	session := sqlCell{rowid: 1, payload: record(
		sqlNull(),
		sqlText(uuid),
		sqlInt(1),
		sqlText(defaultTarget),
		sqlInt(2),
		sqlReal(10),
		sqlInt(6),
		sqlReal(4.5),
		sqlInt(started),
		sqlInt(int64(len(s.Shots))),
		sqlInt(int64(len(s.Shots))),
		sqlInt(int64(rate)),
		sqlInt(0),
		sqlNull(),
		sqlBlob(props),
		sqlInt(0),
		sqlInt(0),
	)}
	sessionRoot := d.writeTable([]sqlCell{session})
	uuidKey := [][]byte{record(sqlText(uuid), sqlInt(1))}
	sessionIndex := d.writeIndex(uuidKey)
	sessionUUIDIndex := d.writeIndex(uuidKey)
	sessionPersonIndex := d.writeIndex([][]byte{record(sqlInt(1), sqlInt(1))})
	sessionTimerIndex := d.writeIndex([][]byte{record(sqlInt(started), sqlInt(1))})

	var traces []sqlCell
	var shots []sqlCell
	var traceTimer, shotTimerKey, shotTrace [][2]int64
	for i, sh := range s.Shots {
		pts := sh.Points
		br := sh.BreakIndex
		if len(pts) > 65535 {
			drop := len(pts) - 65535
			pts = pts[drop:]
			br -= drop
		}
		if br < 0 {
			br = len(pts) - 1
		}
		blob, err := encodeTrace(pts)
		if err != nil {
			return nil, err
		}
		timer := pts[0].TMs
		if timer <= 0 {
			timer = sh.StartedMs
		}
		if timer <= 0 {
			timer = started
		}
		shotTimer := timer
		if br >= 0 && br < len(pts) && pts[br].TMs > 0 {
			shotTimer = pts[br].TMs
		}
		id := int64(i + 1)
		traces = append(traces, sqlCell{rowid: id, payload: record(
			sqlNull(),
			sqlInt(1),
			sqlInt(timer),
			sqlInt(timer),
			sqlBlob(blob),
			sqlBlob(empty),
		)})
		shots = append(shots, sqlCell{rowid: id, payload: record(
			sqlNull(),
			sqlInt(id),
			sqlInt(shotTimer),
			sqlInt(int64(br)),
			sqlNull(),
			sqlInt(1),
			sqlInt(0),
			sqlInt(0),
			sqlInt(0),
			sqlNull(),
			sqlBlob(shotProps(sh)),
		)})
		traceTimer = append(traceTimer, [2]int64{timer, id})
		shotTimerKey = append(shotTimerKey, [2]int64{shotTimer, id})
		shotTrace = append(shotTrace, [2]int64{id, id})
	}
	traceRoot := d.writeTable(traces)
	shotRoot := d.writeTable(shots)
	traceTimerIndex := d.writeIndex(intKeys(traceTimer))
	traceSessionIndex := d.writeIndex(intKeys(sameKey(len(traces), 1)))
	shotTimerIndex := d.writeIndex(intKeys(shotTimerKey))
	shotTraceIndex := d.writeIndex(intKeys(shotTrace))

	master := []sqlCell{
		{rowid: 1, payload: record(sqlText("table"), sqlText("persons"), sqlText("persons"), sqlInt(int64(personRoot)), sqlText(sqlPersons))},
		{rowid: 2, payload: record(sqlText("index"), sqlText("sqlite_autoindex_persons_1"), sqlText("persons"), sqlInt(int64(personIndex)), sqlNull())},
		{rowid: 3, payload: record(sqlText("index"), sqlText("persons_name_ix"), sqlText("persons"), sqlInt(int64(personNameIndex)), sqlText(sqlPersonsName))},
		{rowid: 4, payload: record(sqlText("table"), sqlText("sessions"), sqlText("sessions"), sqlInt(int64(sessionRoot)), sqlText(sqlSessions))},
		{rowid: 5, payload: record(sqlText("index"), sqlText("sqlite_autoindex_sessions_1"), sqlText("sessions"), sqlInt(int64(sessionIndex)), sqlNull())},
		{rowid: 6, payload: record(sqlText("index"), sqlText("sessions_uuid_ix"), sqlText("sessions"), sqlInt(int64(sessionUUIDIndex)), sqlText(sqlSessionsUUID))},
		{rowid: 7, payload: record(sqlText("index"), sqlText("sessions_person_id_ix"), sqlText("sessions"), sqlInt(int64(sessionPersonIndex)), sqlText(sqlSessionsPerson))},
		{rowid: 8, payload: record(sqlText("index"), sqlText("sessions_timer_ix"), sqlText("sessions"), sqlInt(int64(sessionTimerIndex)), sqlText(sqlSessionsTimer))},
		{rowid: 9, payload: record(sqlText("table"), sqlText("traces"), sqlText("traces"), sqlInt(int64(traceRoot)), sqlText(sqlTraces))},
		{rowid: 10, payload: record(sqlText("index"), sqlText("traces_timer_ix"), sqlText("traces"), sqlInt(int64(traceTimerIndex)), sqlText(sqlTracesTimer))},
		{rowid: 11, payload: record(sqlText("index"), sqlText("traces_session_id_ix"), sqlText("traces"), sqlInt(int64(traceSessionIndex)), sqlText(sqlTracesSession))},
		{rowid: 12, payload: record(sqlText("table"), sqlText("shots"), sqlText("shots"), sqlInt(int64(shotRoot)), sqlText(sqlShots))},
		{rowid: 13, payload: record(sqlText("index"), sqlText("shots_timer_ix"), sqlText("shots"), sqlInt(int64(shotTimerIndex)), sqlText(sqlShotsTimer))},
		{rowid: 14, payload: record(sqlText("index"), sqlText("shots_trace_id_ix"), sqlText("shots"), sqlInt(int64(shotTraceIndex)), sqlText(sqlShotsTrace))},
	}
	d.placeLeaf(d.pages[0], 100, master)
	return d.bytes(), nil
}

func intKeys(xs [][2]int64) [][]byte {
	sort.Slice(xs, func(i, j int) bool {
		if xs[i][0] != xs[j][0] {
			return xs[i][0] < xs[j][0]
		}
		return xs[i][1] < xs[j][1]
	})
	out := make([][]byte, len(xs))
	for i, x := range xs {
		out[i] = record(sqlInt(x[0]), sqlInt(x[1]))
	}
	return out
}

func sameKey(n int, key int64) [][2]int64 {
	out := make([][2]int64, n)
	for i := range out {
		out[i] = [2]int64{key, int64(i + 1)}
	}
	return out
}

func sessionProps(s Session) VendorProps {
	creator := "scattbasic"
	if s.Kind == KindExpert {
		creator = "scattexpert"
	}
	p := VendorProps{
		"creator":                  creator,
		"creator-version":          "20.05.31",
		"creator-platform":         "windows",
		"creator-platform-version": "10",
		"creator-architecture":     "i386",
		"srd-range":                strconv.Itoa(s.Range),
	}
	if s.SensorID != "" {
		p["creator-sensor-id"] = s.SensorID
	}
	return p
}

func shotProps(sh Shot) []byte {
	p := VendorProps{}
	if sh.Gen != 0 {
		p["srd-gen"] = strconv.Itoa(sh.Gen)
	}
	if sh.BreachX != nil {
		p["srd-breach-x"] = strconv.FormatFloat(*sh.BreachX, 'g', -1, 64)
	}
	if sh.BreachY != nil {
		p["srd-breach-y"] = strconv.FormatFloat(*sh.BreachY, 'g', -1, 64)
	}
	b, err := EncodeVendorProps(p)
	if err != nil {
		return []byte{}
	}
	return b
}

func sessionUUID(s Session) string {
	// 38 characters, the length Scatt's CHECK requires, stable for one session.
	return fmt.Sprintf("{%08x-%04x-%04x-%04x-%012x}",
		uint32(s.StartedMs),
		uint16(s.Range),
		uint16(s.SampleRate),
		uint16(len(s.Shots)),
		uint64(s.StartedMs)&0xffffffffffff,
	)
}

type sqlField struct {
	serial uint64
	body   []byte
}

func sqlNull() sqlField { return sqlField{serial: 0} }
func sqlText(s string) sqlField {
	b := []byte(s)
	return sqlField{serial: uint64(len(b)*2 + 13), body: b}
}
func sqlBlob(b []byte) sqlField {
	if b == nil {
		b = []byte{}
	}
	return sqlField{serial: uint64(len(b)*2 + 12), body: b}
}
func sqlReal(v float64) sqlField {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], math.Float64bits(v))
	return sqlField{serial: 7, body: b[:]}
}
func sqlInt(v int64) sqlField {
	switch {
	case v == 0:
		return sqlField{serial: 8}
	case v == 1:
		return sqlField{serial: 9}
	}
	widths := []struct {
		serial uint64
		n      int
	}{{1, 1}, {2, 2}, {3, 3}, {4, 4}, {5, 6}, {6, 8}}
	for _, w := range widths {
		if fitsSigned(v, w.n) {
			b := make([]byte, w.n)
			u := uint64(v)
			for i := w.n - 1; i >= 0; i-- {
				b[i] = byte(u)
				u >>= 8
			}
			return sqlField{serial: w.serial, body: b}
		}
	}
	return sqlField{}
}

func fitsSigned(v int64, n int) bool {
	bits := n * 8
	min := int64(-1) << (bits - 1)
	max := int64(^uint64(0) >> (64 - bits + 1))
	if bits >= 64 {
		return true
	}
	return v >= min && v <= max
}

func record(fields ...sqlField) []byte {
	serials := make([]byte, 0, len(fields)*2)
	body := make([]byte, 0, 64)
	for _, f := range fields {
		serials = appendVarint(serials, f.serial)
		body = append(body, f.body...)
	}
	for width := 1; width <= 4; width++ {
		total := width + len(serials)
		if varintLen(uint64(total)) == width {
			out := appendVarint(nil, uint64(total))
			out = append(out, serials...)
			return append(out, body...)
		}
	}
	out := appendVarint(nil, uint64(len(serials)+1))
	out = append(out, serials...)
	return append(out, body...)
}

func appendVarint(b []byte, u uint64) []byte {
	if u < 128 {
		return append(b, byte(u))
	}
	var buf [9]byte
	i := 8
	buf[i] = byte(u & 0x7f)
	u >>= 7
	for u > 0 {
		i--
		buf[i] = byte(u&0x7f) | 0x80
		u >>= 7
	}
	return append(b, buf[i:]...)
}

func varintLen(u uint64) int {
	n := 1
	for u >= 128 {
		u >>= 7
		n++
	}
	return n
}

func readSQLite(b []byte) (Session, error) {
	if len(b) < 16 || string(b[:16]) != "SQLite format 3\x00" {
		return Session{}, fmt.Errorf("scattfile: kein sqlite")
	}
	if len(b) < pageSize {
		return Session{}, ErrVendorTrace
	}
	ps := int(binary.BigEndian.Uint16(b[16:18]))
	if ps == 1 {
		ps = 65536
	}
	if ps < 512 || len(b)%ps != 0 {
		return Session{}, ErrVendorTrace
	}
	f := &sqlFile{b: b, ps: ps}
	var personsRoot, sessionsRoot, tracesRoot, shotsRoot int
	f.walk(1, 100, func(rowid int64, rec []byte) {
		vals := parseRecord(rec)
		if len(vals) < 5 || vals[0].text != "table" {
			return
		}
		switch vals[1].text {
		case "persons":
			personsRoot = int(vals[3].i)
		case "sessions":
			sessionsRoot = int(vals[3].i)
		case "traces":
			tracesRoot = int(vals[3].i)
		case "shots":
			shotsRoot = int(vals[3].i)
		}
		_ = rowid
	})
	if tracesRoot == 0 || sessionsRoot == 0 {
		return Session{}, ErrVendorTrace
	}
	_ = personsRoot
	var sess Session
	var rate int
	var sessionStart int64
	f.walk(sessionsRoot, 0, func(rowid int64, rec []byte) {
		v := parseRecord(rec)
		if len(v) < 16 {
			return
		}
		if sessionStart == 0 {
			sessionStart = v[8].i
			rate = int(v[11].i)
			props, err := DecodeVendorProps(v[14].blob)
			if err == nil {
				if strings.Contains(strings.ToLower(props["creator"]), "expert") {
					sess.Kind = KindExpert
				} else {
					sess.Kind = KindBasic
				}
				if n, err := strconv.Atoi(props["srd-range"]); err == nil {
					sess.Range = n
				}
				sess.SensorID = props["creator-sensor-id"]
			}
		}
	})
	if sess.Kind == "" {
		sess.Kind = KindBasic
	}
	sess.SampleRate = rate
	sess.StartedMs = sessionStart

	type aim struct {
		timer int64
		pts   []Point
	}
	aims := map[int64]aim{}
	f.walk(tracesRoot, 0, func(rowid int64, rec []byte) {
		v := parseRecord(rec)
		if len(v) < 5 {
			return
		}
		id := rowid
		if !v[0].null {
			id = v[0].i
		}
		pts, err := decodeTrace(v[4].blob)
		if err != nil {
			return
		}
		timer := v[2].i
		step := 0.0
		if rate > 0 {
			step = 1000 / float64(rate)
		}
		for i := range pts {
			pts[i].Index = i
			if step > 0 && timer > 0 {
				pts[i].TMs = timer + int64(math.Round(float64(i)*step))
			} else if timer > 0 {
				pts[i].TMs = timer
			}
		}
		aims[id] = aim{timer: timer, pts: pts}
	})
	if shotsRoot != 0 {
		f.walk(shotsRoot, 0, func(rowid int64, rec []byte) {
			v := parseRecord(rec)
			if len(v) < 11 {
				return
			}
			traceID := v[1].i
			a, ok := aims[traceID]
			if !ok {
				return
			}
			sh := Shot{
				BreakIndex: int(v[3].i),
				StartedMs:  a.timer,
				Points:     a.pts,
			}
			if props, err := DecodeVendorProps(v[10].blob); err == nil {
				if g, err := strconv.Atoi(props["srd-gen"]); err == nil {
					sh.Gen = g
				}
				if x, err := strconv.ParseFloat(props["srd-breach-x"], 64); err == nil {
					sh.BreachX = &x
				}
				if y, err := strconv.ParseFloat(props["srd-breach-y"], 64); err == nil {
					sh.BreachY = &y
				}
			}
			sess.Shots = append(sess.Shots, sh)
			delete(aims, traceID)
		})
	}
	// A Scatt file keeps spare traces that belong to no shot: short scraps
	// from an aim that was replaced. The shot list is the shots table.
	// Only a file with traces and no shots falls back to those traces.
	if len(sess.Shots) == 0 {
		ids := make([]int64, 0, len(aims))
		for id := range aims {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			a := aims[id]
			sess.Shots = append(sess.Shots, Shot{
				BreakIndex: len(a.pts) - 1,
				StartedMs:  a.timer,
				Points:     a.pts,
			})
		}
	}
	if len(sess.Shots) == 0 {
		return Session{}, ErrVendorTrace
	}
	if sess.Range < 1 {
		sess.Range = 1
	}
	return sess, nil
}

type sqlFile struct {
	b  []byte
	ps int
}

func (f *sqlFile) page(n int) []byte {
	if n < 1 {
		return nil
	}
	off := (n - 1) * f.ps
	if off+f.ps > len(f.b) {
		return nil
	}
	return f.b[off : off+f.ps]
}

func (f *sqlFile) walk(page, headerAt int, fn func(int64, []byte)) {
	p := f.page(page)
	if p == nil || headerAt+8 > len(p) {
		return
	}
	typ := p[headerAt]
	ncell := int(binary.BigEndian.Uint16(p[headerAt+3:]))
	switch typ {
	case 0x0d:
		base := headerAt + 8
		for i := 0; i < ncell; i++ {
			if base+2 > len(p) {
				return
			}
			off := int(binary.BigEndian.Uint16(p[base:]))
			base += 2
			rowid, rec := f.tableCell(p, off)
			if rec != nil {
				fn(rowid, rec)
			}
		}
	case 0x05:
		base := headerAt + 12
		right := int(binary.BigEndian.Uint32(p[headerAt+8:]))
		for i := 0; i < ncell; i++ {
			if base+2 > len(p) {
				return
			}
			off := int(binary.BigEndian.Uint16(p[base:]))
			base += 2
			if off+4 > len(p) {
				return
			}
			child := int(binary.BigEndian.Uint32(p[off:]))
			f.walk(child, 0, fn)
		}
		f.walk(right, 0, fn)
	}
}

func (f *sqlFile) tableCell(page []byte, off int) (int64, []byte) {
	if off < 0 || off >= len(page) {
		return 0, nil
	}
	payLen, n := readVarint(page[off:])
	if n == 0 {
		return 0, nil
	}
	off += n
	rowid, n := readVarint(page[off:])
	if n == 0 {
		return 0, nil
	}
	off += n
	local, overflow := payloadSplit(int(payLen))
	if off+local > len(page) {
		return 0, nil
	}
	buf := append([]byte(nil), page[off:off+local]...)
	if overflow {
		if off+local+4 > len(page) {
			return 0, nil
		}
		ptr := int(binary.BigEndian.Uint32(page[off+local:]))
		rest := f.readOverflow(ptr, int(payLen)-local)
		buf = append(buf, rest...)
	}
	if len(buf) > int(payLen) {
		buf = buf[:payLen]
	}
	return int64(rowid), buf
}

func (f *sqlFile) readOverflow(page, n int) []byte {
	out := make([]byte, 0, n)
	for page != 0 && len(out) < n {
		p := f.page(page)
		if p == nil {
			break
		}
		next := int(binary.BigEndian.Uint32(p[:4]))
		take := f.ps - 4
		if take > n-len(out) {
			take = n - len(out)
		}
		out = append(out, p[4:4+take]...)
		page = next
	}
	return out
}

func readVarint(b []byte) (uint64, int) {
	var u uint64
	for i := 0; i < 8 && i < len(b); i++ {
		u = (u << 7) | uint64(b[i]&0x7f)
		if b[i] < 0x80 {
			return u, i + 1
		}
	}
	if len(b) >= 9 {
		u = (u << 8) | uint64(b[8])
		return u, 9
	}
	return 0, 0
}

type sqlVal struct {
	null bool
	i    int64
	f    float64
	text string
	blob []byte
}

func parseRecord(rec []byte) []sqlVal {
	if len(rec) == 0 {
		return nil
	}
	hsz, n := readVarint(rec)
	if n == 0 || int(hsz) > len(rec) || int(hsz) < n {
		return nil
	}
	head := rec[n:hsz]
	body := rec[hsz:]
	var types []uint64
	for len(head) > 0 {
		t, k := readVarint(head)
		if k == 0 {
			return nil
		}
		types = append(types, t)
		head = head[k:]
	}
	out := make([]sqlVal, len(types))
	for i, t := range types {
		w := serialWidth(t)
		if w < 0 || w > len(body) {
			return out[:i]
		}
		chunk := body[:w]
		body = body[w:]
		out[i] = decodeSerial(t, chunk)
	}
	return out
}

func serialWidth(t uint64) int {
	switch t {
	case 0, 8, 9, 10, 11:
		return 0
	case 1:
		return 1
	case 2:
		return 2
	case 3:
		return 3
	case 4:
		return 4
	case 5:
		return 6
	case 6, 7:
		return 8
	}
	if t >= 12 && t%2 == 0 {
		return int((t - 12) / 2)
	}
	if t >= 13 {
		return int((t - 13) / 2)
	}
	return -1
}

func decodeSerial(t uint64, b []byte) sqlVal {
	switch t {
	case 0, 10, 11:
		return sqlVal{null: true}
	case 8:
		return sqlVal{i: 0}
	case 9:
		return sqlVal{i: 1}
	case 7:
		return sqlVal{f: math.Float64frombits(binary.BigEndian.Uint64(b))}
	case 1, 2, 3, 4, 5, 6:
		return sqlVal{i: readSigned(b)}
	}
	if t >= 12 && t%2 == 0 {
		return sqlVal{blob: append([]byte(nil), b...)}
	}
	return sqlVal{text: string(b)}
}

func readSigned(b []byte) int64 {
	if len(b) == 0 {
		return 0
	}
	u := uint64(0)
	for _, c := range b {
		u = (u << 8) | uint64(c)
	}
	bits := len(b) * 8
	if b[0]&0x80 != 0 && bits < 64 {
		u |= ^uint64(0) << bits
	}
	return int64(u)
}
