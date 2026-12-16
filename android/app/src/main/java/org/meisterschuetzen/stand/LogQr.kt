package org.meisterschuetzen.stand

import org.apache.commons.compress.archivers.sevenz.SevenZArchiveEntry
import org.apache.commons.compress.archivers.sevenz.SevenZFile
import org.apache.commons.compress.archivers.sevenz.SevenZMethod
import org.apache.commons.compress.archivers.sevenz.SevenZOutputFile
import org.apache.commons.compress.utils.SeekableInMemoryByteChannel

internal const val LOG_QR_BUDGET = 1600
internal const val LOG_QR_MAX_SLICES = 8
internal const val LOG_QR_CODEC = "7z"

internal data class LogQrSlice(
    val index: Int,
    val count: Int,
    val compressedLength: Int,
    val codec: String,
    val bytes: ByteArray,
)

internal data class ParsedLogQr(
    val codec: String,
    val index: Int,
    val count: Int,
    val compressedLength: Int,
    val data: ByteArray,
)

internal fun packLogQr(
    text: String,
    budget: Int = LOG_QR_BUDGET,
    maxSlices: Int = LOG_QR_MAX_SLICES,
): List<LogQrSlice> {
    val compressed = fitCompressed(text, budget, maxSlices)
    return chunkCompressed(LOG_QR_CODEC, compressed, budget)
}

internal fun chunkCompressed(codec: String, compressed: ByteArray, budget: Int = LOG_QR_BUDGET): List<LogQrSlice> {
    val headerLen = logQrHeader(codec, 99, 99, compressed.size.coerceAtLeast(999999)).size
    val room = (budget - headerLen).coerceAtLeast(1)
    if (compressed.isEmpty()) {
        val header = logQrHeader(codec, 1, 1, 0)
        return listOf(LogQrSlice(1, 1, 0, codec, header))
    }
    val count = (compressed.size + room - 1) / room
    val slices = ArrayList<LogQrSlice>(count)
    var off = 0
    var index = 1
    while (off < compressed.size) {
        val n = minOf(room, compressed.size - off)
        val header = logQrHeader(codec, index, count, compressed.size)
        val payload = ByteArray(header.size + n)
        header.copyInto(payload)
        compressed.copyInto(payload, header.size, off, off + n)
        slices.add(LogQrSlice(index, count, compressed.size, codec, payload))
        off += n
        index++
    }
    return slices
}

internal fun logQrHeader(codec: String, index: Int, count: Int, total: Int): ByteArray {
    return "SRLOG $codec $index/$count $total\n".toByteArray(Charsets.US_ASCII)
}

internal fun parseLogQr(payload: ByteArray): ParsedLogQr {
    val nl = payload.indexOf('\n'.code.toByte())
    require(nl > 0) { "Kopfzeile fehlt" }
    val head = payload.copyOfRange(0, nl).toString(Charsets.US_ASCII)
    val parts = head.split(' ')
    require(parts.size == 4 && parts[0] == "SRLOG") { head }
    val frac = parts[2].split('/')
    require(frac.size == 2)
    return ParsedLogQr(
        parts[1],
        frac[0].toInt(),
        frac[1].toInt(),
        parts[3].toInt(),
        payload.copyOfRange(nl + 1, payload.size),
    )
}

internal fun compressLog7z(text: String): ByteArray {
    val channel = SeekableInMemoryByteChannel()
    SevenZOutputFile(channel).use { out ->
        out.setContentCompression(SevenZMethod.LZMA2)
        val entry = SevenZArchiveEntry()
        entry.name = "stand.log"
        out.putArchiveEntry(entry)
        out.write(text.toByteArray(Charsets.UTF_8))
        out.closeArchiveEntry()
    }
    val n = channel.size().toInt()
    return channel.array().copyOf(n)
}

internal fun decompressLog7z(bytes: ByteArray): String {
    SeekableInMemoryByteChannel(bytes).use { channel ->
        SevenZFile(channel).use { archive ->
            archive.nextEntry ?: error("leeres 7z")
            val out = java.io.ByteArrayOutputStream()
            val buf = ByteArray(8192)
            while (true) {
                val n = archive.read(buf)
                if (n < 0) break
                if (n > 0) out.write(buf, 0, n)
            }
            return out.toString(Charsets.UTF_8)
        }
    }
}

private fun fitCompressed(text: String, budget: Int, maxSlices: Int): ByteArray {
    val room = (budget - 40).coerceAtLeast(200)
    val limit = room * maxSlices.coerceAtLeast(1)
    val source = if (text.isBlank()) "Noch keine Meldung." else text
    val lines = source.split('\n')
    fun pack(start: Int): ByteArray {
        val body = lines.subList(start, lines.size).joinToString("\n")
        val marked = if (start > 0) "[gekürzt, neuester Teil]\n$body" else body
        return compressLog7z(marked)
    }
    if (pack(0).size <= limit) return pack(0)
    var low = 1
    var high = lines.lastIndex
    var best = pack(lines.lastIndex)
    while (low <= high) {
        val mid = (low + high) ushr 1
        val z = pack(mid)
        if (z.size <= limit) {
            best = z
            high = mid - 1
        } else {
            low = mid + 1
        }
    }
    return best
}
