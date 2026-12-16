package org.meisterschuetzen.stand

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LogUdpTest {
    @Test
    fun broadcastIncludesLimitedBroadcast() {
        val hosts = broadcastHosts()
        assertEquals("255.255.255.255", hosts.first())
        assertEquals(hosts.toSet().size, hosts.size)
    }

    @Test
    fun explicitHostOverridesBroadcast() {
        assertNull(explicitUdpHost(""))
        assertNull(explicitUdpHost(" broadcast "))
        assertNull(explicitUdpHost("255.255.255.255"))
        assertEquals("192.168.0.50", explicitUdpHost(" 192.168.0.50 "))
        assertEquals(listOf("192.168.0.50"), udpDestinations("192.168.0.50"))
        assertEquals("Broadcast:5000", udpLabel("", 5000))
        assertEquals("192.168.0.50:5000", udpLabel("192.168.0.50", 5000))
    }

    @Test
    fun legacyPortIsNotTheDefault() {
        assertEquals(5000, DEFAULT_UDP_PORT)
        assertEquals("http://192.168.0.101:8080", DEFAULT_PAGE)
        assertEquals(5000, effectiveUdpPort(30169, false))
        assertEquals(30169, effectiveUdpPort(30169, true))
        assertEquals(5000, effectiveUdpPort(0, true))
        assertEquals(4000, effectiveUdpPort(4000, false))
        assertEquals(4000L, LOG_UDP_INTERVAL_MS)
    }

    @Test
    fun datagramStaysOnePacketAndIsNotAShot() {
        val text = (1..20).joinToString("\n") { "Zeile $it mit \"Zitat\" und \\Pfad" }
        val packets = buildLogUdpPackets(2, text, seqStart = 5)
        assertTrue(packets.isNotEmpty())
        assertTrue(packets.size <= LOG_UDP_MAX_PARTS)
        packets.forEachIndexed { i, raw ->
            assertTrue("size ${raw.size}", raw.size <= LOG_UDP_MAX_BYTES)
            val s = raw.toString(Charsets.UTF_8)
            assertTrue(s.contains("\"MessageType\":\"Event\""))
            assertTrue(s.contains("\"MessageVerb\":\"Log\""))
            assertFalse(s.contains("\"MessageVerb\":\"Shot\""))
            assertFalse(s.contains("\"MessageVerb\":\"Trace\""))
            assertTrue(s.contains("\"Stand\":2"))
            assertTrue(s.contains("\"Seq\":${5 + i}"))
            assertTrue(s.contains("\"Part\":${i + 1}"))
            assertTrue(s.contains("\"Parts\":${packets.size}"))
        }
        val joined = packets.joinToString("\n") { extractJsonStringField(it.toString(Charsets.UTF_8), "Text") }
        assertTrue(joined.contains("Zeile 20"))
        assertTrue(joined.contains("\"Zitat\""))
        assertTrue(joined.contains("\\Pfad"))
    }

    @Test
    fun longLogKeepsTheNewestLines() {
        val lines = (1..400).map { "Zeile $it " + "x".repeat(40) }
        val packets = buildLogUdpPackets(1, lines.joinToString("\n"), seqStart = 1)
        assertTrue(packets.isNotEmpty())
        assertTrue(packets.size <= LOG_UDP_MAX_PARTS)
        val text = packets.joinToString("\n") { extractJsonStringField(it.toString(Charsets.UTF_8), "Text") }
        assertTrue(text.contains("Zeile 400"))
        assertFalse(text.contains("Zeile 1 "))
        packets.forEach { assertTrue(it.size <= LOG_UDP_MAX_BYTES) }
    }

    @Test
    fun blankLogSendsNothing() {
        assertTrue(buildLogUdpPackets(1, "  \n", seqStart = 1).isEmpty())
    }
}

internal fun extractJsonStringField(json: String, field: String): String {
    val key = "\"$field\":"
    val at = json.indexOf(key)
    require(at >= 0) { json }
    var i = at + key.length
    require(json[i] == '"')
    i++
    val sb = StringBuilder()
    while (i < json.length) {
        val c = json[i]
        if (c == '"') return sb.toString()
        if (c == '\\') {
            i++
            when (val e = json[i]) {
                'n' -> sb.append('\n')
                'r' -> sb.append('\r')
                't' -> sb.append('\t')
                '\\', '"' -> sb.append(e)
                'u' -> {
                    sb.append(json.substring(i + 1, i + 5).toInt(16).toChar())
                    i += 4
                }
                else -> sb.append(e)
            }
        } else {
            sb.append(c)
        }
        i++
    }
    error("unterminated")
}
