package org.meisterschuetzen.stand

import java.net.DatagramSocket

internal const val LOG_UDP_MAX_BYTES = 1100
internal const val LOG_UDP_MAX_PARTS = 8
internal const val LOG_UDP_INTERVAL_MS = 4000L

internal object LogSeq {
    private val lock = Any()
    private var next = 1

    fun take(n: Int): Int = synchronized(lock) {
        val start = next
        next += n.coerceAtLeast(0)
        start
    }
}

internal fun deliverStandLog(
    socket: DatagramSocket?,
    port: Int,
    stand: Int,
    explicitTarget: String?,
    text: String,
): String? {
    if (socket == null) return "Socket fehlt"
    val packets = buildLogUdpPackets(stand, text)
    if (packets.isEmpty()) return null
    return sendUdp(socket, port, udpDestinations(explicitTarget), packets)
}

internal fun buildLogUdpPackets(
    stand: Int,
    text: String,
    seqStart: Int? = null,
    maxBytes: Int = LOG_UDP_MAX_BYTES,
    maxParts: Int = LOG_UDP_MAX_PARTS,
): List<ByteArray> {
    val parts = splitLogText(text, stand, maxBytes, maxParts)
    if (parts.isEmpty()) return emptyList()
    val seq = seqStart ?: LogSeq.take(parts.size)
    return parts.mapIndexed { i, chunk ->
        logUdpJson(stand, seq + i, i + 1, parts.size, chunk).toByteArray(Charsets.UTF_8)
    }
}

internal fun logUdpJson(stand: Int, seq: Int, part: Int, parts: Int, text: String): String {
    return "{\"MessageType\":\"Event\",\"MessageVerb\":\"Log\",\"Stand\":$stand,\"Seq\":$seq,\"Part\":$part,\"Parts\":$parts,\"Text\":${jsonString(text)}}"
}

internal fun jsonString(s: String): String {
    val sb = StringBuilder(s.length + 2)
    sb.append('"')
    for (ch in s) {
        when (ch) {
            '\\' -> sb.append("\\\\")
            '"' -> sb.append("\\\"")
            '\n' -> sb.append("\\n")
            '\r' -> sb.append("\\r")
            '\t' -> sb.append("\\t")
            else -> if (ch.code < 0x20) sb.append("\\u%04x".format(ch.code)) else sb.append(ch)
        }
    }
    sb.append('"')
    return sb.toString()
}

internal fun splitLogText(text: String, stand: Int, maxBytes: Int, maxParts: Int): List<String> {
    val cleaned = text.trim('\n', '\r')
    if (cleaned.isBlank() || maxParts < 1) return emptyList()
    val overhead = logUdpJson(stand, Int.MAX_VALUE, maxParts.coerceAtLeast(99), maxParts.coerceAtLeast(99), "")
        .toByteArray(Charsets.UTF_8).size
    val room = (maxBytes - overhead).coerceAtLeast(80)
    val lines = cleaned.split('\n')
    val chunks = ArrayDeque<String>()
    var current = StringBuilder()
    var bytes = 0
    for (index in lines.indices.reversed()) {
        var line = lines[index]
        var raw = line.toByteArray(Charsets.UTF_8)
        if (raw.size > room) {
            if (current.isNotEmpty()) {
                chunks.addFirst(current.toString())
                if (chunks.size >= maxParts) return chunks.toList()
            }
            raw = trimUtf8Start(raw.copyOfRange(raw.size - room, raw.size))
            line = String(raw, Charsets.UTF_8)
            chunks.addFirst(line)
            return chunks.toList()
        }
        val need = raw.size + if (current.isEmpty()) 0 else 1
        if (current.isNotEmpty() && bytes + need > room) {
            chunks.addFirst(current.toString())
            if (chunks.size >= maxParts) return chunks.toList()
            current = StringBuilder()
            bytes = 0
        }
        if (current.isNotEmpty()) current.insert(0, '\n')
        current.insert(0, line)
        bytes += need
    }
    if (current.isNotEmpty() && chunks.size < maxParts) chunks.addFirst(current.toString())
    return chunks.toList()
}

private fun utf8Len(cp: Int): Int = when {
    cp <= 0x7F -> 1
    cp <= 0x7FF -> 2
    cp <= 0xFFFF -> 3
    else -> 4
}

private fun trimUtf8Start(raw: ByteArray): ByteArray {
    var i = 0
    while (i < raw.size && i < 4) {
        val b = raw[i].toInt() and 0xFF
        if (b and 0xC0 != 0x80) break
        i++
    }
    return if (i == 0) raw else raw.copyOfRange(i, raw.size)
}
