package org.meisterschuetzen.stand

import java.io.ByteArrayOutputStream
import java.util.Locale
import java.util.TreeMap
import java.util.zip.Deflater

/**
 * One training as the SQLite file Scatt Basic and Scatt Expert open.
 * The aim is traces.data. The extension is .scatt-basic or .scatt-expert.
 */
internal class ScattSession(
    val kind: String,
    val range: Int,
    val sampleRate: Int,
    val started: Long,
    val shots: List<ScattShot>,
)

internal class ScattShot(
    val breakIndex: Int,
    val started: Long,
    val gen: Int,
    val points: List<ScattPoint>,
    val raw: List<ScattRaw> = emptyList(),
)

internal class ScattPoint(
    val x: Double,
    val y: Double,
    val index: Int,
    val tMs: Long,
    val trigger: Int = 0,
)

internal class ScattRaw(val index: Int, val hex: String)

internal object ScattFile {
    fun extension(kind: String): String =
        if (kind == "expert") ".scatt-expert" else ".scatt-basic"

    fun write(session: ScattSession): ByteArray {
        if (session.kind != "basic" && session.kind != "expert") {
            throw IllegalArgumentException("art")
        }
        if (session.range < 1 || session.shots.isEmpty()) {
            throw IllegalArgumentException("bahn")
        }
        return ScattSqlite.write(session)
    }
}

private object ScattSqlite {
    private const val TARGET = "{26044802-5B13-48d6-A5F8-BE777C9BED82}"
    private val sqlPersons =
        "CREATE TABLE persons (     person_id INTEGER PRIMARY KEY,     name TEXT NOT NULL         CHECK(TYPEOF(name)='text'),     name_uppercase TEXT NOT NULL         CHECK(TYPEOF(name_uppercase)='text'),     UNIQUE (name_uppercase) )"
    private val sqlSessions =
        "CREATE TABLE sessions (    session_id INTEGER PRIMARY KEY,    uuid VARCHAR(38)        NOT NULL        CHECK(TYPEOF(uuid)='text' AND LENGTH(uuid)=38),    person_id INTEGER NOT NULL,    target_uuid VARCHAR(38)        NOT NULL        CHECK(TYPEOF(target_uuid)='text' AND LENGTH(target_uuid)=38),    distanceUnits INTEGER NOT NULL DEFAULT 2,    distance REAL NOT NULL        CHECK(TYPEOF(distance)='real'),    caliberUnits INTEGER NOT NULL DEFAULT 1,    caliber REAL NOT NULL        CHECK(TYPEOF(caliber)='real'),    timer INTEGER NOT NULL        CHECK(TYPEOF(timer)='integer' AND timer>0),    shot_count INTEGER NOT NULL        CHECK(TYPEOF(shot_count)='integer' AND shot_count>=0),    match_shot_count INTEGER NOT NULL        CHECK(TYPEOF(match_shot_count)='integer' AND match_shot_count>=0),    sample_rate INTEGER NOT NULL        CHECK(TYPEOF(sample_rate)='integer' AND sample_rate>=50),    position INTEGER NOT NULL        CHECK(TYPEOF(position)='integer' AND position in (0,1,2,3)),    comments TEXT,    properties BLOB NOT NULL,    result INTEGER        CHECK(TYPEOF(result)='integer'),    F INTEGER NOT NULL DEFAULT 0        CHECK(TYPEOF(F)='integer'),    UNIQUE(uuid),    FOREIGN KEY(person_id) REFERENCES persons (person_id))"
    private val sqlTraces =
        "CREATE TABLE traces (     trace_id INTEGER PRIMARY KEY,     session_id INTEGER NOT NULL,     timer INTEGER NOT NULL         CHECK(TYPEOF(timer)='integer' AND timer>0),     timer_enter INTEGER NOT NULL DEFAULT -1        CHECK(TYPEOF(timer_enter)='integer'),     data BLOB NOT NULL,     properties BLOB NOT NULL,     FOREIGN KEY(session_id) REFERENCES session (session_id) )"
    private val sqlShots =
        "CREATE TABLE shots (     shot_id INTEGER PRIMARY KEY,     trace_id INTEGER NOT NULL,     timer INTEGER NOT NULL         CHECK(TYPEOF(timer)='integer' AND timer>0),     trace_offset INTEGER NOT NULL         CHECK(TYPEOF(trace_offset)='integer' AND trace_offset>=0),     phase REAL         CHECK(phase ISNULL OR (TYPEOF(phase)='real' and phase >= 0 and phase <= 1)),     match_shot INTEGER NOT NULL DEFAULT 1        CHECK(TYPEOF(match_shot)='integer'),     deleted INTEGER NOT NULL DEFAULT 0         CHECK(TYPEOF(deleted)='integer'),     favorite INTEGER NOT NULL DEFAULT 0         CHECK(TYPEOF(favorite)='integer'),     missed INTEGER NOT NULL         CHECK(TYPEOF(missed)='integer'),     comments TEXT,     properties BLOB NOT NULL,     FOREIGN KEY(trace_id) REFERENCES traces (trace_id) )"
    private val sqlPersonsName = "CREATE UNIQUE INDEX persons_name_ix     ON persons (name_uppercase)"
    private val sqlSessionsUUID = "CREATE UNIQUE INDEX sessions_uuid_ix ON sessions (uuid)"
    private val sqlSessionsPerson = "CREATE INDEX sessions_person_id_ix ON sessions (person_id)"
    private val sqlSessionsTimer = "CREATE INDEX sessions_timer_ix ON sessions (timer ASC)"
    private val sqlTracesTimer = "CREATE INDEX traces_timer_ix ON traces (timer ASC)"
    private val sqlTracesSession = "CREATE INDEX traces_session_id_ix ON traces (session_id)"
    private val sqlShotsTimer = "CREATE INDEX shots_timer_ix ON shots (timer ASC)"
    private val sqlShotsTrace = "CREATE INDEX shots_trace_id_ix ON shots (trace_id)"

    fun write(s: ScattSession): ByteArray {
        var rate = s.sampleRate
        if (rate < 50) rate = 100
        var started = s.started
        if (started <= 0) started = 1
        val props = qCompress(propMap(sessionProps(s)))
        val empty = qCompress(propMap(TreeMap()))
        val name = "Bahn ${s.range}"
        val db = Db()
        db.alloc()

        val upper = name.uppercase(Locale.US)
        val person = Cell(1, record(Sql.nul(), Sql.text(name), Sql.text(upper)))
        val personRoot = db.writeTable(listOf(person))
        val nameKey = listOf(record(Sql.text(upper), Sql.int(1)))
        val personIndex = db.writeIndex(nameKey)
        val personNameIndex = db.writeIndex(nameKey)

        val uuid = sessionUUID(s)
        val session = Cell(
            1,
            record(
                Sql.nul(), Sql.text(uuid), Sql.int(1), Sql.text(TARGET),
                Sql.int(2), Sql.real(10.0), Sql.int(6), Sql.real(4.5),
                Sql.int(started), Sql.int(s.shots.size.toLong()), Sql.int(s.shots.size.toLong()),
                Sql.int(rate.toLong()), Sql.int(0), Sql.nul(), Sql.blob(props),
                Sql.int(0), Sql.int(0),
            ),
        )
        val sessionRoot = db.writeTable(listOf(session))
        val uuidKey = listOf(record(Sql.text(uuid), Sql.int(1)))
        val sessionIndex = db.writeIndex(uuidKey)
        val sessionUUIDIndex = db.writeIndex(uuidKey)
        val sessionPersonIndex = db.writeIndex(listOf(record(Sql.int(1), Sql.int(1))))
        val sessionTimerIndex = db.writeIndex(listOf(record(Sql.int(started), Sql.int(1))))

        val traces = ArrayList<Cell>()
        val shots = ArrayList<Cell>()
        val traceTimer = ArrayList<Key2>()
        val shotTimerKey = ArrayList<Key2>()
        val shotTrace = ArrayList<Key2>()
        s.shots.forEachIndexed { i, sh ->
            if (sh.points.isEmpty()) throw IllegalArgumentException("punkte")
            var pts = sh.points
            var br = sh.breakIndex
            if (pts.size > 65535) {
                val drop = pts.size - 65535
                pts = pts.takeLast(65535)
                br -= drop
            }
            if (br < 0) br = pts.size - 1
            val blob = encodeTrace(pts)
            var timer = pts[0].tMs
            if (timer <= 0) timer = sh.started
            if (timer <= 0) timer = started
            var shotTimer = timer
            if (br in pts.indices && pts[br].tMs > 0) shotTimer = pts[br].tMs
            val id = (i + 1).toLong()
            traces.add(Cell(id, record(Sql.nul(), Sql.int(1), Sql.int(timer), Sql.int(timer), Sql.blob(blob), Sql.blob(empty))))
            shots.add(
                Cell(
                    id,
                    record(
                        Sql.nul(), Sql.int(id), Sql.int(shotTimer), Sql.int(br.toLong()),
                        Sql.nul(), Sql.int(1), Sql.int(0), Sql.int(0), Sql.int(0),
                        Sql.nul(), Sql.blob(shotProps(sh)),
                    ),
                ),
            )
            traceTimer.add(Key2(timer, id))
            shotTimerKey.add(Key2(shotTimer, id))
            shotTrace.add(Key2(id, id))
        }
        val traceRoot = db.writeTable(traces)
        val shotRoot = db.writeTable(shots)
        val traceTimerIndex = db.writeIndex(intKeys(traceTimer))
        val traceSessionIndex = db.writeIndex(intKeys((1..traces.size).map { Key2(1, it.toLong()) }))
        val shotTimerIndex = db.writeIndex(intKeys(shotTimerKey))
        val shotTraceIndex = db.writeIndex(intKeys(shotTrace))
        val master = listOf(
            Cell(1, record(Sql.text("table"), Sql.text("persons"), Sql.text("persons"), Sql.int(personRoot.toLong()), Sql.text(sqlPersons))),
            Cell(2, record(Sql.text("index"), Sql.text("sqlite_autoindex_persons_1"), Sql.text("persons"), Sql.int(personIndex.toLong()), Sql.nul())),
            Cell(3, record(Sql.text("index"), Sql.text("persons_name_ix"), Sql.text("persons"), Sql.int(personNameIndex.toLong()), Sql.text(sqlPersonsName))),
            Cell(4, record(Sql.text("table"), Sql.text("sessions"), Sql.text("sessions"), Sql.int(sessionRoot.toLong()), Sql.text(sqlSessions))),
            Cell(5, record(Sql.text("index"), Sql.text("sqlite_autoindex_sessions_1"), Sql.text("sessions"), Sql.int(sessionIndex.toLong()), Sql.nul())),
            Cell(6, record(Sql.text("index"), Sql.text("sessions_uuid_ix"), Sql.text("sessions"), Sql.int(sessionUUIDIndex.toLong()), Sql.text(sqlSessionsUUID))),
            Cell(7, record(Sql.text("index"), Sql.text("sessions_person_id_ix"), Sql.text("sessions"), Sql.int(sessionPersonIndex.toLong()), Sql.text(sqlSessionsPerson))),
            Cell(8, record(Sql.text("index"), Sql.text("sessions_timer_ix"), Sql.text("sessions"), Sql.int(sessionTimerIndex.toLong()), Sql.text(sqlSessionsTimer))),
            Cell(9, record(Sql.text("table"), Sql.text("traces"), Sql.text("traces"), Sql.int(traceRoot.toLong()), Sql.text(sqlTraces))),
            Cell(10, record(Sql.text("index"), Sql.text("traces_timer_ix"), Sql.text("traces"), Sql.int(traceTimerIndex.toLong()), Sql.text(sqlTracesTimer))),
            Cell(11, record(Sql.text("index"), Sql.text("traces_session_id_ix"), Sql.text("traces"), Sql.int(traceSessionIndex.toLong()), Sql.text(sqlTracesSession))),
            Cell(12, record(Sql.text("table"), Sql.text("shots"), Sql.text("shots"), Sql.int(shotRoot.toLong()), Sql.text(sqlShots))),
            Cell(13, record(Sql.text("index"), Sql.text("shots_timer_ix"), Sql.text("shots"), Sql.int(shotTimerIndex.toLong()), Sql.text(sqlShotsTimer))),
            Cell(14, record(Sql.text("index"), Sql.text("shots_trace_id_ix"), Sql.text("shots"), Sql.int(shotTraceIndex.toLong()), Sql.text(sqlShotsTrace))),
        )
        db.placeLeaf(db.pages[0], 100, master)
        return db.bytes()
    }

    private fun sessionProps(s: ScattSession): TreeMap<String, String> {
        val creator = if (s.kind == "expert") "scattexpert" else "scattbasic"
        return TreeMap(
            mapOf(
                "creator" to creator,
                "creator-version" to "20.05.31",
                "creator-platform" to "windows",
                "creator-platform-version" to "10",
                "creator-architecture" to "i386",
                "srd-range" to s.range.toString(),
            ),
        )
    }

    private fun shotProps(sh: ScattShot): ByteArray {
        val p = TreeMap<String, String>()
        if (sh.gen != 0) p["srd-gen"] = sh.gen.toString()
        return qCompress(propMap(p))
    }

    private fun sessionUUID(s: ScattSession): String {
        fun hex(v: Long, n: Int) = v.toString(16).padStart(n, '0')
        return "{${hex(s.started and 0xffffffffL, 8)}-${hex(s.range.toLong() and 0xffff, 4)}-${hex(s.sampleRate.toLong() and 0xffff, 4)}-${hex(s.shots.size.toLong() and 0xffff, 4)}-${hex(s.started and 0xffffffffffffL, 12)}}"
    }
}

private class Cell(val rowid: Long, val payload: ByteArray)

private class Db {
    val pages = ArrayList<ByteArray>()

    fun alloc(): Int {
        pages.add(ByteArray(4096))
        return pages.size
    }

    fun writeTable(cells: List<Cell>): Int {
        if (cells.isEmpty()) {
            val n = alloc()
            val page = pages[n - 1]
            page[0] = 0x0d
            putU16(page, 5, 4096)
            return n
        }
        val leaves = ArrayList<Int>()
        val maxIDs = ArrayList<Long>()
        var group = ArrayList<Cell>()
        var used = 8
        fun flush() {
            if (group.isEmpty()) return
            leaves.add(writeLeaf(group))
            maxIDs.add(group.last().rowid)
            group = ArrayList()
            used = 8
        }
        for (c in cells) {
            val need = 2 + tableCellSize(c)
            if (group.isNotEmpty() && used + need > 4096) flush()
            group.add(c)
            used += need
        }
        flush()
        if (leaves.size == 1) return leaves[0]
        return writeInterior(leaves, maxIDs)
    }

    fun writeIndex(payloads: List<ByteArray>): Int {
        if (payloads.isEmpty() || indexFits(indexCells(payloads))) {
            val n = alloc()
            val page = pages[n - 1]
            page[0] = 0x0a
            if (payloads.isEmpty()) {
                putU16(page, 5, 4096)
                return n
            }
            placeBodies(page, 0, 0x0a, indexCells(payloads))
            return n
        }
        val leaves = ArrayList<List<ByteArray>>()
        val seps = ArrayList<ByteArray>()
        var rest = payloads
        while (rest.isNotEmpty()) {
            val cells = indexCells(rest)
            if (indexFits(cells)) {
                leaves.add(cells)
                break
            }
            var n = 1
            while (n < rest.size - 1 && indexFits(indexCells(rest.subList(0, n + 1)))) n++
            if (n > rest.size - 2) n = rest.size - 2
            if (n < 1) n = 1
            leaves.add(indexCells(rest.subList(0, n)))
            seps.add(rest[n])
            rest = rest.subList(n + 1, rest.size)
        }
        val leafPages = leaves.map { leaf ->
            val pg = alloc()
            placeBodies(pages[pg - 1], 0, 0x0a, leaf)
            pg
        }
        return writeIndexInterior(leafPages, seps)
    }

    private fun writeIndexInterior(leaves: List<Int>, seps: List<ByteArray>): Int {
        val n = alloc()
        val page = pages[n - 1]
        page[0] = 0x02
        putU32(page, 8, leaves.last())
        putU16(page, 3, seps.size)
        var tail = 4096
        for (i in seps.indices.reversed()) {
            val prefix = varint(seps[i].size.toLong())
            val body = ByteArray(4 + prefix.size + seps[i].size)
            putU32(body, 0, leaves[i])
            prefix.copyInto(body, 4)
            seps[i].copyInto(body, 4 + prefix.size)
            tail -= body.size
            body.copyInto(page, tail)
            putU16(page, 12 + 2 * i, tail)
        }
        putU16(page, 5, if (seps.isEmpty()) 4096 else tail)
        return n
    }

    fun placeLeaf(page: ByteArray, headerAt: Int, cells: List<Cell>) {
        val bodies = cells.map { cellBody(it) }
        placeBodies(page, headerAt, 0x0d, bodies)
    }

    fun bytes(): ByteArray {
        val out = ByteArray(pages.size * 4096)
        pages.forEachIndexed { i, p -> p.copyInto(out, i * 4096) }
        val hdr = "SQLite format 3\u0000".toByteArray(Charsets.ISO_8859_1)
        hdr.copyInto(out, 0)
        putU16(out, 16, 4096)
        out[18] = 1
        out[19] = 1
        out[21] = 64
        out[22] = 32
        out[23] = 32
        putU32(out, 24, 1)
        putU32(out, 28, pages.size)
        putU32(out, 40, 1)
        putU32(out, 44, 4)
        putU32(out, 56, 1)
        putU32(out, 60, 5)
        putU32(out, 92, 1)
        putU32(out, 96, 3049000)
        return out
    }

    private fun writeLeaf(cells: List<Cell>): Int {
        val n = alloc()
        placeLeaf(pages[n - 1], 0, cells)
        return n
    }

    private fun cellBody(c: Cell): ByteArray {
        val (localN, overflow) = payloadSplit(c.payload.size)
        val body = ByteArrayOutputStream()
        body.write(varint(c.payload.size.toLong()))
        body.write(varint(c.rowid))
        body.write(c.payload, 0, localN)
        if (overflow) {
            val ptr = writeOverflow(c.payload.copyOfRange(localN, c.payload.size))
            val p = ByteArray(4)
            putU32(p, 0, ptr)
            body.write(p)
        }
        return body.toByteArray()
    }

    private fun writeOverflow(data: ByteArray): Int {
        var rest = data
        var first = 0
        var prev: ByteArray? = null
        while (rest.isNotEmpty()) {
            val n = minOf(4092, rest.size)
            val pg = alloc()
            val page = pages[pg - 1]
            if (first == 0) first = pg
            prev?.let { putU32(it, 0, pg) }
            rest.copyInto(page, 4, 0, n)
            rest = rest.copyOfRange(n, rest.size)
            prev = page
        }
        return first
    }

    private fun writeInterior(leaves: List<Int>, maxIDs: List<Long>): Int {
        if (leaves.size > 400) {
            val upper = ArrayList<Int>()
            val upperIDs = ArrayList<Long>()
            var i = 0
            while (i < leaves.size) {
                val n = minOf(400, leaves.size - i)
                upper.add(writeInterior(leaves.subList(i, i + n), maxIDs.subList(i, i + n)))
                upperIDs.add(maxIDs[i + n - 1])
                i += n
            }
            return writeInterior(upper, upperIDs)
        }
        val n = alloc()
        val page = pages[n - 1]
        page[0] = 0x05
        putU32(page, 8, leaves.last())
        putU16(page, 3, leaves.size - 1)
        var tail = 4096
        for (i in leaves.size - 2 downTo 0) {
            val body = ByteArrayOutputStream()
            val child = ByteArray(4)
            putU32(child, 0, leaves[i])
            body.write(child)
            body.write(varint(maxIDs[i]))
            val raw = body.toByteArray()
            tail -= raw.size
            raw.copyInto(page, tail)
            putU16(page, 12 + 2 * i, tail)
        }
        val start = if (leaves.size > 1) tail else 4096
        putU16(page, 5, start)
        return n
    }

    private fun tableCellSize(c: Cell): Int {
        val (local, overflow) = payloadSplit(c.payload.size)
        var n = varintLen(c.payload.size.toLong()) + varintLen(c.rowid) + local
        if (overflow) n += 4
        return n
    }
}

private fun placeBodies(page: ByteArray, headerAt: Int, kind: Int, bodies: List<ByteArray>) {
    var tail = 4096
    for (i in bodies.indices.reversed()) {
        tail -= bodies[i].size
        bodies[i].copyInto(page, tail)
        putU16(page, headerAt + 8 + 2 * i, tail)
    }
    page[headerAt] = kind.toByte()
    putU16(page, headerAt + 3, bodies.size)
    putU16(page, headerAt + 5, if (bodies.isEmpty()) 4096 else tail)
}

private class Key2(val a: Long, val id: Long)

private fun intKeys(xs: List<Key2>): List<ByteArray> =
    xs.sortedWith(compareBy({ it.a }, { it.id })).map { record(Sql.int(it.a), Sql.int(it.id)) }

private fun indexCells(payloads: List<ByteArray>): List<ByteArray> = payloads.map { p ->
    val prefix = varint(p.size.toLong())
    val body = ByteArray(prefix.size + p.size)
    prefix.copyInto(body)
    p.copyInto(body, prefix.size)
    body
}

private fun indexFits(cells: List<ByteArray>): Boolean {
    var used = 8
    for (c in cells) {
        used += 2 + c.size
        if (used > 4096) return false
    }
    return true
}

private fun payloadSplit(n: Int): Pair<Int, Boolean> {
    val x = 4096 - 35
    if (n <= x) return n to false
    val m = ((4096 - 12) * 32) / 255 - 23
    val k = m + ((n - m) % (4096 - 4))
    return if (k <= x) k to true else m to true
}

private object Sql {
    fun nul() = Field(0, ByteArray(0))
    fun text(s: String): Field {
        val b = s.toByteArray(Charsets.UTF_8)
        return Field((b.size * 2 + 13).toLong(), b)
    }

    fun blob(b: ByteArray) = Field((b.size * 2 + 12).toLong(), b)
    fun real(v: Double): Field {
        val bits = java.lang.Double.doubleToRawLongBits(v)
        val b = ByteArray(8)
        for (i in 0..7) b[i] = (bits ushr (8 * (7 - i))).toByte()
        return Field(7, b)
    }

    fun int(v: Long): Field {
        if (v == 0L) return Field(8, ByteArray(0))
        if (v == 1L) return Field(9, ByteArray(0))
        val widths = listOf(1 to 1, 2 to 2, 3 to 3, 4 to 4, 5 to 6, 6 to 8)
        for ((serial, n) in widths) {
            if (fitsSigned(v, n)) {
                val b = ByteArray(n)
                var u = v
                for (i in n - 1 downTo 0) {
                    b[i] = u.toByte()
                    u = u ushr 8
                }
                return Field(serial.toLong(), b)
            }
        }
        return Field(0, ByteArray(0))
    }
}

private class Field(val serial: Long, val body: ByteArray)

private fun record(vararg fields: Field): ByteArray {
    val serials = ByteArrayOutputStream()
    val body = ByteArrayOutputStream()
    for (f in fields) {
        serials.write(varint(f.serial))
        body.write(f.body)
    }
    val ser = serials.toByteArray()
    for (width in 1..4) {
        val total = width + ser.size
        if (varintLen(total.toLong()) == width) {
            val out = ByteArrayOutputStream()
            out.write(varint(total.toLong()))
            out.write(ser)
            out.write(body.toByteArray())
            return out.toByteArray()
        }
    }
    val out = ByteArrayOutputStream()
    out.write(varint((ser.size + 1).toLong()))
    out.write(ser)
    out.write(body.toByteArray())
    return out.toByteArray()
}

private fun varint(u0: Long): ByteArray {
    var u = u0
    if (u < 128) return byteArrayOf(u.toByte())
    val buf = ByteArray(9)
    var i = 8
    buf[i] = (u and 0x7f).toByte()
    u = u ushr 7
    while (u > 0) {
        i--
        buf[i] = ((u and 0x7f) or 0x80).toByte()
        u = u ushr 7
    }
    return buf.copyOfRange(i, 9)
}

private fun varintLen(u0: Long): Int {
    var u = u0
    var n = 1
    while (u >= 128) {
        u = u ushr 7
        n++
    }
    return n
}

private fun fitsSigned(v: Long, n: Int): Boolean {
    if (n >= 8) return true
    val bits = n * 8
    val min = -1L shl (bits - 1)
    val max = (1L shl (bits - 1)) - 1
    return v in min..max
}

private fun encodeTrace(pts0: List<ScattPoint>): ByteArray {
    val pts = if (pts0.size > 65535) pts0.takeLast(65535) else pts0
    val plain = ByteArrayOutputStream()
    plain.u32(0x0A0B0C0D)
    plain.u32(0x10000010)
    plain.u32(1)
    plain.u16(pts.size)
    plain.write(1)
    for (p in pts) {
        plain.f32(p.x)
        plain.f32(p.y)
        plain.f32(0.0)
    }
    val comp = qCompress(plain.toByteArray())
    val sum = qChecksum(comp)
    val raw = ByteArray(1 + 2 + comp.size)
    raw[0] = 0
    raw[1] = (sum shr 8).toByte()
    raw[2] = sum.toByte()
    comp.copyInto(raw, 3)
    val mixed = encryptTrace(raw)
    val out = ByteArray(1 + mixed.size)
    out[0] = 1
    mixed.copyInto(out, 1)
    return out
}

private fun encryptTrace(input: ByteArray): ByteArray {
    val key = byteArrayOf(
        0x43, 0xFD.toByte(), 0x15, 0xE8.toByte(), 0x92.toByte(),
        0xAD.toByte(), 0xE0.toByte(), 0xAD.toByte(), 0xF3.toByte(), 0x96.toByte(),
    )
    val out = ByteArray(input.size)
    var state = 0
    for (i in input.indices) {
        val c = input[i].toInt() and 0xFF
        val o = state xor (key[i % key.size].toInt() and 0xFF) xor c
        out[i] = o.toByte()
        state = o
    }
    return out
}

private val crcTable = intArrayOf(
    0x0000, 0x1081, 0x2102, 0x3183, 0x4204, 0x5285, 0x6306, 0x7387,
    0x8408, 0x9489, 0xA50A, 0xB58B, 0xC60C, 0xD68D, 0xE70E, 0xF78F,
)

private fun qChecksum(data: ByteArray): Int {
    var crc = 0xFFFF
    for (b in data) {
        val c = b.toInt() and 0xFF
        crc = ((crc shr 4) and 0x0FFF) xor crcTable[(crc xor c) and 15]
        crc = ((crc shr 4) and 0x0FFF) xor crcTable[(crc xor (c shr 4)) and 15]
    }
    return crc.inv() and 0xFFFF
}

private fun qCompress(plain: ByteArray): ByteArray {
    val def = Deflater(Deflater.BEST_SPEED)
    def.setInput(plain)
    def.finish()
    val z = ByteArrayOutputStream()
    val buf = ByteArray(1024)
    while (!def.finished()) {
        val n = def.deflate(buf)
        if (n > 0) z.write(buf, 0, n)
    }
    def.end()
    val compressed = z.toByteArray()
    val out = ByteArray(4 + compressed.size)
    putU32(out, 0, plain.size)
    compressed.copyInto(out, 4)
    return out
}

private fun propMap(p: TreeMap<String, String>): ByteArray {
    val buf = ByteArrayOutputStream()
    buf.write(byteArrayOf(0x0a, 0x0b, 0x0c, 0x0d))
    buf.u32(15)
    buf.u32(p.size)
    for ((k, v) in p) {
        buf.qstring(k)
        buf.u32(10)
        buf.write(0)
        buf.qstring(v)
    }
    return buf.toByteArray()
}

private fun ByteArrayOutputStream.qstring(s: String) {
    val chars = s.toCharArray()
    u32(chars.size * 2)
    for (ch in chars) {
        write(ch.code shr 8)
        write(ch.code and 0xFF)
    }
}

private fun ByteArrayOutputStream.u32(v: Int) {
    write(v ushr 24)
    write(v ushr 16)
    write(v ushr 8)
    write(v)
}

private fun ByteArrayOutputStream.u16(v: Int) {
    write(v ushr 8)
    write(v)
}

private fun ByteArrayOutputStream.f32(v: Double) {
    u32(java.lang.Float.floatToIntBits(v.toFloat()))
}

private fun putU16(page: ByteArray, at: Int, v: Int) {
    page[at] = (v ushr 8).toByte()
    page[at + 1] = v.toByte()
}

private fun putU32(page: ByteArray, at: Int, v: Int) {
    page[at] = (v ushr 24).toByte()
    page[at + 1] = (v ushr 16).toByte()
    page[at + 2] = (v ushr 8).toByte()
    page[at + 3] = v.toByte()
}
