package org.meisterschuetzen.stand

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class MxSessionTest {
    @Test
    fun a6MatchesCapture() {
        val pairs = listOf(
            0x7640842eu to 0x581b92d1u,
            0x7d3f3bedu to 0x0ab4bbc2u,
            0xdad891cau to 0x88dd5893u,
        )
        for ((inn, out) in pairs) {
            assertEquals(out, a6Token(inn))
        }
        assertEquals(0x4a2c6d0bu, a6Token(0x815f8672u))
        assertEquals(0xadde87a0u, a6Token(0x46477c94u))
    }

    @Test
    fun loggedEmptyFramesStayInCalibration() {
        val link = FakeLink()
        val session = Session(link)
        assertEquals(null, session.arm())
        val armed = link.outs.size
        repeat(40) { link.inbox.add(Io.In(loggedEmpty(flag = 2))) }
        link.inbox.add(Io.In(loggedEmpty(flag = 1)))
        val pull = drive(session, link)
        assertEquals("ende", pull.stop)
        assertEquals(41, pull.packets)
        assertEquals(0, pull.parsed)
        assertEquals(0, pull.finite)
        assertEquals(0, session.emptyRun)
        assertEquals("calibration", session.phase)
        assertEquals(0, session.snapshot().rawCount)
        assertEquals("Kalibrierungsschuss. Auf die Scheibe halten.", session.label())
        assertEquals(armed, link.outs.size)
        assertTrue(parseStream(loggedEmpty(flag = 2)).isEmpty())
    }

    @Test
    fun finiteAimFollowsTheEmptyFrames() {
        val link = FakeLink()
        val session = Session(link)
        assertEquals(null, session.arm())
        repeat(20) { link.inbox.add(Io.In(loggedEmpty(flag = 2))) }
        repeat(5) { link.inbox.add(Io.In(record(510f, 250f))) }
        val pull = drive(session, link)
        assertEquals("ende", pull.stop)
        assertEquals(5, pull.parsed)
        assertEquals(5, pull.finite)
        assertEquals(0, session.emptyRun)
        assertEquals("calibration", session.phase)
        assertEquals("Kalibrierungsschuss", session.label())
        val live = session.snapshot()
        assertEquals(5, live.rawCount)
        assertEquals(9.0, live.points.last().x, 0.001)
        assertEquals(10.0, live.points.last().y, 0.001)
        assertTrue(link.outs.none { it.req == 0xBC && it.data.isNotEmpty() && it.data[0] == 0x02.toByte() })
    }

    @Test
    fun thirtyEmptyFramesSwitchToTheScoredShot() {
        val link = FakeLink()
        val session = Session(link)
        assertEquals(null, session.arm())
        link.inbox.add(Io.In(record(510f, 250f)))
        repeat(29) { link.inbox.add(Io.In(loggedEmpty(flag = 2))) }
        var pull = drive(session, link)
        assertEquals("ende", pull.stop)
        assertEquals("calibration", session.phase)
        assertEquals(29, session.emptyRun)
        link.inbox.add(Io.In(loggedEmpty(flag = 2)))
        pull = drive(session, link)
        assertEquals("ende", pull.stop)
        assertEquals("shot", session.phase)
        assertEquals("Gewerteter Schuss", session.label())
        val bc = link.outs.last { it.req == 0xBC }
        assertEquals(0x02.toByte(), bc.data[0])
        assertEquals(0xf5.toByte(), bc.data[2])
        assertEquals(0x01.toByte(), bc.data[3])
        assertFollows(link, link.trace.indexOfLast { it == "out BC" }, "out BA", "out BA", "in A6", "out A6", "out 80")
    }

    @Test
    fun unplugDuringCommitStopsBeforeCalibration() {
        val link = FakeLink()
        link.goneInReq = 0xA6
        link.goneInNth = 2
        val err = Session(link).arm()
        assertTrue(err!!.contains("IN A6"))
        assertTrue(err.contains("ausgesteckt"))
        assertEquals(1, link.outs.count { it.req == 0xBC })
        assertTrue(link.outs.none { it.req == 0xA6 || it.req == 0x80 || it.req == 0xFF })
    }

    @Test
    fun unplugDuringScoredShotSkipsTheConfirmation() {
        val link = FakeLink()
        val session = Session(link)
        assertEquals(null, session.arm())
        link.goneOutReq = 0xBC
        link.goneOutNth = 3
        link.inbox.add(Io.In(record(510f, 250f)))
        repeat(30) { link.inbox.add(Io.In(loggedEmpty(flag = 2))) }
        val pull = drive(session, link)
        assertEquals("abbruch", pull.stop)
        assertEquals("shot", session.phase)
        assertTrue(session.failed!!.contains("OUT BC"))
        assertEquals(2, link.outs.count { it.req == 0xA6 })
        assertTrue(link.outs.none { it.req == 0xFF })
    }

    @Test
    fun unplugDuringBulkLeavesTheCalibrationShot() {
        val link = FakeLink()
        val session = Session(link)
        assertEquals(null, session.arm())
        val armed = link.outs.size
        repeat(3) { link.inbox.add(Io.In(record(510f, 250f))) }
        link.inbox.add(Io.Gone("ausgesteckt"))
        val pull = drive(session, link)
        assertEquals("ausgesteckt", pull.stop)
        assertEquals(3, pull.finite)
        assertEquals("calibration", session.phase)
        assertEquals(null, session.failed)
        assertEquals(armed, link.outs.size)
    }

    @Test
    fun a6IsReadAfterTheCommandsItConfirms() {
        val link = FakeLink()
        assertEquals(null, Session(link).arm())
        val calBc = link.trace.indexOfLast { it == "out BC" }
        val tablesEnd = link.trace.indexOfLast { it == "out B3" }
        assertTrue(calBc > tablesEnd)
        assertFollows(link, tablesEnd, "in A6", "out A6", "out 80")
        assertFollows(link, calBc, "out BA", "out BA", "in A6", "out A6", "out 80")
    }

    @Test
    fun armNeverResetsTheBus() {
        val link = FakeLink()
        val session = Session(link)
        val err = session.arm()
        assertEquals(null, err)
        assertEquals("calibration", session.phase)
        assertEquals(0x81, link.outs.first().req)
        assertEquals(0xFFFF, link.outs.first().value)
        assertTrue(link.outs.none { it.req == 0xFF })
        val first80 = link.outs.indexOfFirst { it.req == 0x80 }
        val firstA6 = link.outs.indexOfFirst { it.req == 0xA6 }
        assertTrue(firstA6 >= 0 && first80 > firstA6)
        val a6 = link.outs.first { it.req == 0xA6 }
        assertTrue(a6.data.contentEquals(byteArrayOf(0xd1.toByte(), 0x92.toByte(), 0x1b, 0x58)))
    }

    @Test
    fun centerAndRegularShot() {
        val link = FakeLink()
        val session = Session(link)
        assertEquals(null, session.arm())
        session.onPacket(record(510f, 250f), nowMs = 1_000)
        val live = session.snapshot()
        assertEquals(1, live.rawCount)
        assertEquals(9.0, live.points[0].x, 0.001)
        assertEquals(10.0, live.points[0].y, 0.001)
        assertTrue(live.json(2).contains("\"MessageVerb\":\"Trace\""))
        assertTrue(live.json(2).contains("\"Phase\":\"calibration\""))
        assertTrue(live.json(2).contains("\"Range\":2"))
        repeat(30) { session.onPacket(byteArrayOf(0, 1, 2, 3), nowMs = 1_100) }
        assertEquals("shot", session.phase)
        val bc = link.outs.last { it.req == 0xBC }
        assertEquals(0x02.toByte(), bc.data[0])
        assertFollows(link, link.trace.indexOfLast { it == "out BC" }, "out BA", "out BA", "in A6", "out A6", "out 80")
        assertEquals("Gewerteter Schuss", session.label())
    }

    @Test
    fun armNamesTheMissingStep() {
        val link = FakeLink()
        link.failOut = 0xBC
        val err = Session(link).arm()
        assertTrue(err!!.startsWith("Armieren fehlgeschlagen:"))
        assertTrue(err.contains("OUT BC"))
        assertTrue(err.contains("Wert 0001"))
        assertTrue(err.contains("ausgesteckt"))
        assertEquals(0x81, link.outs.first().req)
        assertTrue(link.outs.none { it.req == 0xFF })
        assertTrue(link.outs.none { it.req == 0x80 })
    }

    @Test
    fun softOutKeepsTheSequence() {
        val link = FakeLink()
        link.softOut = 0x84
        val session = Session(link)
        assertEquals(null, session.arm())
        assertEquals("calibration", session.phase)
        assertTrue(link.outs.none { it.req == 0xFF })
        val first80 = link.outs.indexOfFirst { it.req == 0x80 }
        val firstA6 = link.outs.indexOfFirst { it.req == 0xA6 }
        assertTrue(firstA6 >= 0 && first80 > firstA6)
    }

    @Test
    fun decimateKeepsLast() {
        val pts = (0 until 100).map { AimPoint(it.toDouble(), 0.0) }
        val out = decimate(pts, 5, 10)
        assertTrue(out.size <= 11)
        assertEquals(pts.last(), out.last())
    }

    private fun assertFollows(link: FakeLink, after: Int, vararg steps: String) {
        assertTrue(after >= 0)
        val got = link.trace.drop(after + 1).take(steps.size)
        assertEquals(steps.toList(), got)
    }

    private fun drive(session: Session, link: FakeLink, limit: Int = 200): Pull {
        var packets = 0
        var parsed = 0
        var finite = 0
        var steps = 0
        while (steps < limit) {
            steps++
            when (val io = link.bulkIn()) {
                is Io.In -> {
                    packets++
                    val n = session.onPacket(io.data, nowMs = 5_000L + steps * 10L)
                    if (n > 0) parsed++
                    finite += n
                    if (session.failed != null) return Pull("abbruch", packets, parsed, finite)
                }
                is Io.Gone -> return Pull("ausgesteckt", packets, parsed, finite)
                else -> return Pull("ende", packets, parsed, finite)
            }
        }
        return Pull("grenze", packets, parsed, finite)
    }

    private fun loggedEmpty(flag: Int): ByteArray {
        val head = byteArrayOf(
            0x00, 0x05, 0x37, 0x00, 0xa4.toByte(), 0x01, 0xa0.toByte(), 0x00,
            0xed.toByte(), 0x77, 0x50, 0x50, flag.toByte(), 0x00,
            0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0x7f,
            0xff.toByte(), 0xff.toByte(), 0xff.toByte(), 0x7f,
        )
        return ByteArray(0x37).also { head.copyInto(it) }
    }

    private fun record(x: Float, y: Float): ByteArray {
        val b = ByteArray(0x37)
        b[1] = 5
        putF32(b, 0x10, x)
        putF32(b, 0x14, y)
        return b
    }

    private fun putF32(b: ByteArray, off: Int, v: Float) {
        val bits = v.toBits()
        b[off] = (bits and 0xff).toByte()
        b[off + 1] = ((bits ushr 8) and 0xff).toByte()
        b[off + 2] = ((bits ushr 16) and 0xff).toByte()
        b[off + 3] = ((bits ushr 24) and 0xff).toByte()
    }
}

private data class Pull(val stop: String, val packets: Int, val parsed: Int, val finite: Int)

private class FakeLink : Link {
    data class OutCall(val req: Int, val value: Int, val index: Int, val data: ByteArray)
    val outs = ArrayList<OutCall>()
    val trace = ArrayList<String>()
    val inbox = ArrayDeque<Io>()
    var failOut: Int? = null
    var softOut: Int? = null
    var goneOutReq: Int? = null
    var goneOutNth = 1
    var goneInReq: Int? = null
    var goneInNth = 1
    private val seenOut = HashMap<Int, Int>()
    private val seenIn = HashMap<Int, Int>()

    override fun vendorOut(req: Int, value: Int, index: Int, data: ByteArray): Io {
        outs.add(OutCall(req, value, index, data.copyOf()))
        trace.add("out %02X".format(req))
        val n = (seenOut[req] ?: 0) + 1
        seenOut[req] = n
        if (req == goneOutReq && n == goneOutNth) return Io.Gone("ausgesteckt")
        if (req == failOut) return Io.Gone("ausgesteckt")
        if (req == softOut) return Io.Soft
        return Io.Ok
    }

    override fun vendorIn(req: Int, n: Int): Io {
        trace.add("in %02X".format(req))
        val seen = (seenIn[req] ?: 0) + 1
        seenIn[req] = seen
        if (req == goneInReq && seen == goneInNth) return Io.Gone("ausgesteckt")
        val body = when (req) {
            0xA2 -> byteArrayOf(26, 0)
            0xA3 -> ByteArray(26).also {
                it[4] = 0xf5.toByte()
                it[5] = 0x01
                it[6] = 0xf0.toByte()
                it[7] = 0x00
            }
            0xA6 -> byteArrayOf(0x2e, 0x84.toByte(), 0x40, 0x76)
            else -> ByteArray(n)
        }
        return Io.In(body.copyOf(n.coerceAtMost(body.size)))
    }

    override fun bulkIn(): Io = if (inbox.isEmpty()) Io.Soft else inbox.removeFirst()
}
