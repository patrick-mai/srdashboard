package org.meisterschuetzen.stand

/**
 * SCATT Basic, the small sensor. The command list is the one sids already
 * runs on Windows: open, tables, calibration shot, A6 mix, then the regular
 * shot after 30 empty packets. OUT 0xFF is a bus reset and is never sent.
 * OUT 0x80 goes out only at the end of commitA6, after the tables are loaded.
 *
 * On this firmware the USB product string reads "USB MX sensor". That string
 * is only a bus label — the product is still SCATT Basic. SCATT MX-02 and
 * SCATT MX-W2 need [ExpertSession] and must not use this command list.
 */
object SensorIds {
    const val VID = 0x1224
    const val BASIC_PID = 0x1F01

    fun classify(productId: Int): SensorModel {
        if (productId == BASIC_PID) return SensorModel.Basic
        return ExpertIds.modelFor(productId)
    }

    fun unsupported(productId: Int): String {
        val model = classify(productId)
        return ExpertSession(model, productId).pendingMessage()
    }

    fun busProductNote(product: String?): String {
        val p = product?.trim().orEmpty()
        if (p.isEmpty()) return "—"
        if (p.equals("USB MX sensor", ignoreCase = true)) {
            return "$p (Bus-Kennung, kein Modellname)"
        }
        return p
    }
}

data class AimPoint(val x: Double, val y: Double)

data class Trace(
    val phase: String,
    val gen: Int,
    val rawCount: Int,
    val points: List<AimPoint>,
) {
    fun json(range: Int): String {
        val sb = StringBuilder(96 + points.size * 28)
        sb.append("{\"MessageType\":\"Event\",\"MessageVerb\":\"Trace\",\"Ranges\":")
        sb.append(range)
        sb.append(",\"Objects\":[{\"Range\":")
        sb.append(range)
        sb.append(",\"Gen\":")
        sb.append(gen)
        sb.append(",\"Phase\":\"")
        sb.append(phase)
        sb.append("\",\"Points\":[")
        points.forEachIndexed { i, p ->
            if (i > 0) sb.append(',')
            sb.append("{\"X\":").append(num(p.x)).append(",\"Y\":").append(num(p.y)).append('}')
        }
        sb.append("}]}")
        return sb.toString()
    }

    private fun num(v: Double): String {
        val s = v.toString()
        return if (s.contains('E') || s.contains('e')) java.lang.Double.toString(v) else s
    }
}

sealed class Io {
    data object Ok : Io()
    class In(val data: ByteArray) : Io()
    data object Soft : Io()
    class Gone(val why: String) : Io()
}

interface Link {
    fun vendorOut(req: Int, value: Int, index: Int, data: ByteArray): Io
    fun vendorIn(req: Int, n: Int): Io
    fun bulkIn(): Io
}

class Session(private val link: Link, private val log: (String) -> Unit = {}) {
    var phase: String = ""
        private set

    private val points = ArrayDeque<AimPoint>()
    private val full = ArrayList<ScattPoint>()
    private val fullRaw = ArrayList<ByteArray?>()
    private val closed = ArrayList<ScattShot>()
    private var breakAt = -1
    private var fullStarted = 0L
    var scattGeneration: Int = 0
        private set
    private var centerX = 0.0
    private var centerY = 0.0
    private var haveCenter = false
    private var a3 = ByteArray(0)
    private var seenLock = false
    private var regularSent = false
    var emptyRun: Int = 0
        private set
    var lastX: Double? = null
        private set
    var lastY: Double? = null
        private set
    var failed: String? = null
        private set
    private var lastPointMs = 0L
    private var gen = 0
    private var lastN = 0
    private var haveGen = false

    fun arm(): String? {
        val start = link.vendorOut(0x81, 0xFFFF, 0, ByteArray(0))
        if (start is Io.Gone) return fail("OUT 81 Wert FFFF Index 0000: ${start.why}")
        if (start !is Io.Ok) return fail("OUT 81 Wert FFFF Index 0000")
        var a3len = 0
        for ((req, n) in IN_CHAIN) {
            val len = if (req == 0xA3) a3len else n
            if (len <= 0 || len > 64) {
                log("IN %02X übersprungen, Länge %d".format(req, len))
                continue
            }
            when (val got = link.vendorIn(req, len)) {
                is Io.Gone -> return fail("IN %02X: ${got.why}".format(req))
                is Io.In -> {
                    if (req == 0xA2 && got.data.size >= 2) {
                        a3len = u16(got.data, 0)
                        log("in-a2 Länge $a3len")
                    }
                    if (req == 0xA3 && got.data.isNotEmpty()) {
                        a3 = got.data.copyOf()
                        val frame = aimFrame(a3)
                        centerX = frame.first
                        centerY = frame.second
                        haveCenter = true
                        log("Zentrum %.0f,%.0f".format(centerX, centerY))
                    }
                }
                else -> log("IN %02X ohne Antwort".format(req))
            }
        }
        runSteps(outSteps(OPEN_STANDARD))?.let { return fail(it) }
        runSteps(outSteps(LOAD_TABLES))?.let { return fail(it) }
        // A6 is a challenge for the commands just sent. Reading it while the
        // OUT list is built answers the previous state and leaves the shot empty.
        runSteps(commitA6())?.let { return fail(it) }
        runSteps(calibration())?.let { return fail(it) }
        runSteps(commitA6())?.let { return fail(it) }
        setPhase("calibration")
        log("Auf die Scheibe halten.")
        return null
    }

    fun onPacket(raw: ByteArray, nowMs: Long = System.currentTimeMillis()): Int {
        val pts = place(parseStream(raw))
        if (pts.isNotEmpty()) {
            seenLock = true
            emptyRun = 0
        } else if (seenLock && !regularSent) {
            emptyRun++
            if (emptyRun >= 30) {
                regularSent = true
                setPhase("shot")
                markBreak()
                log("Regulärer Schuss.")
                val step = runSteps(regular()) ?: runSteps(commitA6())
                if (step != null) {
                    log("Regulärer Schuss unvollständig: $step")
                    failed = step
                }
            }
        }
        if (pts.isEmpty()) return 0
        if (lastPointMs != 0L && nowMs - lastPointMs > 300) {
            closeFull()
            points.clear()
        }
        points.addAll(pts)
        while (points.size > TRACK_SAMPLES) points.removeFirst()
        rememberFull(pts, raw, nowMs)
        lastPointMs = nowMs
        lastX = pts.last().x
        lastY = pts.last().y
        return pts.size
    }

    /** Training file for this sensor run, including the aim still open. */
    internal fun scattSession(range: Int): ScattSession? {
        val shots = ArrayList<ScattShot>(closed.size + 1)
        shots.addAll(closed)
        openShot()?.let { shots.add(it) }
        if (shots.isEmpty() || range < 1) return null
        val started = shots[0].started
        return ScattSession("basic", range, measureRate(shots), started, shots)
    }

    private fun rememberFull(pts: List<AimPoint>, raw: ByteArray, nowMs: Long) {
        if (full.isEmpty()) {
            fullStarted = nowMs
            breakAt = -1
        }
        val records = parseStreamRecords(raw)
        pts.forEachIndexed { i, p ->
            if (full.size >= FULL_CAP) closeFull()
            if (full.isEmpty()) {
                fullStarted = nowMs
                breakAt = -1
            }
            val rec = if (i < records.size) records[i].raw else null
            full.add(ScattPoint(p.x, p.y, full.size, nowMs))
            fullRaw.add(rec)
        }
        scattGeneration++
    }

    private fun markBreak() {
        if (full.isEmpty() || breakAt >= 0) return
        breakAt = full.lastIndex
        scattGeneration++
    }

    private fun closeFull() {
        val shot = openShot() ?: return
        closed.add(shot)
        full.clear()
        fullRaw.clear()
        breakAt = -1
        scattGeneration++
    }

    private fun openShot(): ScattShot? {
        if (full.isEmpty()) return null
        val raws = ArrayList<ScattRaw>()
        full.forEachIndexed { i, _ ->
            val rec = fullRaw.getOrNull(i)
            if (rec != null && rec.isNotEmpty()) {
                raws.add(ScattRaw(i, rec.joinToString("") { b -> "%02x".format(b.toInt() and 0xff) }))
            }
        }
        return ScattShot(breakAt, fullStarted, if (haveGen) gen else 0, full.toList(), raws)
    }

    private fun measureRate(shots: List<ScattShot>): Int {
        val dts = ArrayList<Long>()
        var prev = 0L
        var have = false
        for (sh in shots) {
            for (p in sh.points) {
                if (have && p.tMs > prev) dts.add(p.tMs - prev)
                prev = p.tMs
                have = true
            }
        }
        if (dts.isEmpty()) return 0
        dts.sort()
        val med = dts[dts.size / 2]
        if (med <= 0L) return 0
        return kotlin.math.round(1000.0 / med).toInt().coerceAtLeast(1)
    }

    fun snapshot(): Trace {
        val raw = points.toList()
        val g = if (raw.isNotEmpty()) observe(raw.size) else if (gen == 0) 1 else gen
        return Trace(phase, if (phase.isEmpty()) 0 else g, raw.size, decimate(raw, 5, 400))
    }

    fun label(): String {
        val n = points.size
        return when (phase) {
            "calibration" -> if (n > 0) "Kalibrierungsschuss" else "Kalibrierungsschuss. Auf die Scheibe halten."
            "shot" -> "Gewerteter Schuss"
            else -> "Sensor offen"
        }
    }

    private fun fail(step: String) = "Armieren fehlgeschlagen: $step"

    private fun setPhase(value: String) {
        if (phase == value) return
        phase = value
        log("Phase $value")
    }

    private fun observe(n: Int): Int {
        if (!haveGen || (lastN > 30 && n + 10 < lastN)) {
            gen++
            haveGen = true
        }
        lastN = n
        return gen
    }

    private fun calibration(): List<Out> {
        val bc = byteArrayOf(0x01, 0x02, 0xf5.toByte(), 0x01, 0xf0.toByte(), 0x00, 0x50, 0x00)
        if (a3.size >= 8) {
            a3.copyInto(bc, 2, 4, 8)
        }
        return listOf(
            Out(0x81, 0x0000, 0x0000),
            Out(0xBC, 0x0001, 0x0000, bc),
            Out(0xBA, 0x0001, 0x0017),
            Out(0xBA, 0x0000, 0x0006),
        )
    }

    private fun regular(): List<Out> {
        val bc = byteArrayOf(0x02, 0x01, 0xf5.toByte(), 0x01, 0xf0.toByte(), 0x00, 0x29, 0x00)
        if (a3.size >= 8) {
            a3.copyInto(bc, 2, 4, 8)
        }
        return listOf(
            Out(0x81, 0x0000, 0x0000),
            Out(0xBC, 0x0001, 0x0000, bc),
            Out(0xBA, 0x0000, 0x0017),
            Out(0xBA, 0x000C, 0x0006),
        )
    }

    private fun commitA6(): List<Out> {
        val got = link.vendorIn(0xA6, 4)
        if (got is Io.Gone) return listOf(Out.gone(got.why))
        if (got !is Io.In || got.data.size < 4) {
            log("A6 lesen fehlgeschlagen, OUT 0xA6 entfällt")
            return emptyList()
        }
        val token = a6Token(u32(got.data, 0))
        return listOf(
            Out(0xA6, 0, 0, u32le(token)),
            Out(0x80, 0, 0),
        )
    }

    private fun runSteps(steps: List<Out>): String? {
        val dead = steps.firstOrNull { it.gone }
        if (dead != null) return "IN A6: ${dead.goneWhy.ifEmpty { "Sensor weg" }}"
        for (st in steps) {
            val io = link.vendorOut(st.req, st.value, st.index, st.data)
            if (io is Io.Gone) {
                return "OUT %02X Wert %04X Index %04X: ${io.why}".format(st.req, st.value, st.index)
            }
        }
        return null
    }

    private fun place(pts: List<AimPoint>): List<AimPoint> {
        if (!haveCenter) return pts
        return pts.map { AimPoint(it.x - centerX, it.y - centerY) }
    }
}

private data class Out(
    val req: Int,
    val value: Int,
    val index: Int,
    val data: ByteArray = ByteArray(0),
    val gone: Boolean = false,
    val goneWhy: String = "",
) {
    companion object {
        fun gone(why: String) = Out(0, 0, 0, ByteArray(0), true, why)
    }
}

private fun outSteps(rows: List<Out>): List<Out> = rows

private val IN_CHAIN = listOf(
    0x44 to 4,
    0xFE to 4,
    0x40 to 8,
    0x45 to 4,
    0xA2 to 2,
    0xA3 to 0,
    0xD0 to 2,
    0x41 to 1,
    0xA6 to 4,
)

private val OPEN_STANDARD = listOf(
    Out(0xBC, 0x0001, 0x0000, byteArrayOf(0x01, 0x01, 0x78, 0x01, 0xf0.toByte(), 0x00, 0x50, 0x00)),
    Out(0x8C, 0x0178, 0x00F0),
    Out(0x84, 0x0000, 0x0000),
    Out(0x9D, 0x0000, 0x0000),
    Out(0xBA, 0x00C8, 0x0001),
    Out(0xBA, 0x00FF, 0x0002),
    Out(0xBA, 0x0001, 0x0016),
    Out(0xBA, 0x0001, 0x0017),
    Out(0xBA, 0x0000, 0x0012),
    Out(0xBA, 0x0001, 0x0004),
    Out(0xBA, 0x0000, 0x0005),
    Out(0xBA, 0x0064, 0x0015),
    Out(0xBA, 0x00F0, 0x0006),
    Out(0x82, 0x001E, 0x0000),
    Out(0x8B, 0x0040, 0x0000),
    Out(0x92, 0x0001, 0x0000),
    Out(0x9E, 0x0000, 0x0000),
    Out(0x9F, 0x0000, 0x0000),
    Out(0xB1, 0x0000, 0x0001),
    Out(0xB1, 0x0000, 0x0002),
    Out(0xB1, 0x0000, 0x0004),
    Out(0xBA, 0x0001, 0x000F),
    Out(0xBA, 0x0400, 0x0010),
    Out(0x81, 0x0000, 0x0000),
)

private val LOAD_TABLES = listOf(
    Out(0xBA, 0x0002, 0x0004),
    Out(0x9E, 0x0001, 0x0000),
    Out(0x9F, 0x0001, 0x0000),
    Out(0xBA, 0x0000, 0x0016),
    Out(0xBA, 0x0000, 0x0017),
    Out(0xBA, 0x0002, 0x0005),
    Out(0xBA, 0x000C, 0x0006),
    Out(0xB1, 0x0000, 0x0001),
    Out(0xB2, 0x0015, 0x0001, hex("000001080000fe0001f8000002000100080000fe0100f800000201050500ffff01fbfb00010101fb050001ff0105fb00ff0101070300f9fd00030700fdf900")),
    Out(0xB2, 0x0004, 0x0001, hex("fd070003f900f9030007fd00")),
    Out(0xB3, 0x0000, 0x0001),
    Out(0xB1, 0x0000, 0x0002),
    Out(0xB2, 0x0015, 0x0002, hex("00000100040001000101fd00000101040000010101fd010001040002040003030004020004010004ff0003fe0002fd0000fd00fffd00fefe00fdff00fd0000")),
    Out(0xB2, 0x0003, 0x0002, hex("fd0200fe0300ff0400")),
    Out(0xB3, 0x0000, 0x0002),
)

private const val RECORD = 0x37
private const val TRACK_SAMPLES = 2500
private const val FULL_CAP = 120000

internal class RawAim(val point: AimPoint, val raw: ByteArray)

internal fun a6Token(input: UInt): UInt {
    val delta = 0x61c88647u
    val end = 0xc6ef3720u
    val k0 = 0x3f8591a7u
    val k1 = 0xf69be74cu
    val k2 = 0x2f94ec7bu
    val k3 = 0xde739f2au
    var sum = 0u
    var v0 = input
    var v1 = input
    while (true) {
        sum -= delta
        var d = (v0 shl 4) + k0
        d = d xor ((v0 shr 5) + k1)
        d = d xor (sum + v0)
        v1 += d
        d = (v1 shl 4) + k2
        d = d xor ((v1 shr 5) + k3)
        d = d xor (sum + v1)
        v0 += d
        if (sum == end) return v0 xor v1
    }
}

internal fun parseStream(b: ByteArray): List<AimPoint> =
    parseStreamRecords(b).map { it.point }

internal fun parseStreamRecords(b: ByteArray): List<RawAim> {
    val out = ArrayList<RawAim>()
    var i = 0
    while (i < b.size) {
        if (b[i] == 0x88.toByte() && b.size - i >= 5) {
            val n = u32(b, i + 1).toInt()
            if (n < 0 || i + 5 + n > b.size) break
            val p = parseRecord(b, i + 5, n)
            if (p != null) out.add(RawAim(p, b.copyOfRange(i + 5, i + 5 + n)))
            i += 5 + n
            continue
        }
        val p = parseRecord(b, i, b.size - i)
        if (p == null) break
        val n = minOf(RECORD, b.size - i)
        out.add(RawAim(p, b.copyOfRange(i, i + n)))
        if (b.size - i < RECORD) break
        i += RECORD
    }
    return out
}

internal fun decimate(pts: List<AimPoint>, keepEvery: Int, maxN: Int): List<AimPoint> {
    if (pts.isEmpty()) return emptyList()
    val step = if (keepEvery < 1) 1 else keepEvery
    val out = ArrayList<AimPoint>(pts.size / step + 1)
    var i = 0
    while (i < pts.size) {
        out.add(pts[i])
        i += step
    }
    val last = pts.last()
    if (out.last() != last) out.add(last)
    if (maxN > 1 && out.size > maxN) {
        var stride = (out.size + maxN - 1) / maxN
        if (stride < 1) stride = 1
        val slim = ArrayList<AimPoint>(maxN)
        var j = 0
        while (j < out.size) {
            slim.add(out[j])
            j += stride
        }
        if (slim.last() != last) slim.add(last)
        return slim
    }
    return out
}

private fun parseRecord(b: ByteArray, off: Int, len: Int): AimPoint? {
    if (len < RECORD || b[off] != 0.toByte()) return null
    when (b[off + 1].toInt() and 0xff) {
        2, 3, 5 -> Unit
        else -> return null
    }
    val x = f32(b, off + 0x10)
    val y = f32(b, off + 0x14)
    if (x.isNaN() || y.isNaN() || x.isInfinite() || y.isInfinite()) return null
    return AimPoint(x.toDouble(), y.toDouble())
}

private fun aimFrame(a3: ByteArray): Pair<Double, Double> {
    var x = 0x01F5.toDouble()
    var y = 0x00F0.toDouble()
    if (a3.size >= 8) {
        x = u16(a3, 4).toDouble()
        y = u16(a3, 6).toDouble()
    }
    return x to y
}

private fun hex(s: String): ByteArray {
    val out = ByteArray(s.length / 2)
    for (i in out.indices) {
        out[i] = s.substring(i * 2, i * 2 + 2).toInt(16).toByte()
    }
    return out
}

private fun u16(b: ByteArray, off: Int): Int {
    return (b[off].toInt() and 0xff) or ((b[off + 1].toInt() and 0xff) shl 8)
}

private fun u32(b: ByteArray, off: Int): UInt {
    val x = (b[off].toInt() and 0xff) or
        ((b[off + 1].toInt() and 0xff) shl 8) or
        ((b[off + 2].toInt() and 0xff) shl 16) or
        ((b[off + 3].toInt() and 0xff) shl 24)
    return x.toUInt()
}

private fun u32le(v: UInt): ByteArray {
    val x = v.toInt()
    return byteArrayOf(
        (x and 0xff).toByte(),
        ((x ushr 8) and 0xff).toByte(),
        ((x ushr 16) and 0xff).toByte(),
        ((x ushr 24) and 0xff).toByte(),
    )
}

private fun f32(b: ByteArray, off: Int): Float = Float.fromBits(u32(b, off).toInt())
