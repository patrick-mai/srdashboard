package org.meisterschuetzen.stand

import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.EncodeHintType
import com.google.zxing.LuminanceSource
import com.google.zxing.common.GlobalHistogramBinarizer
import com.google.zxing.qrcode.QRCodeReader
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayOutputStream

class LogQrTest {
    @Test
    fun sevenZRoundTripsAndFitsOneQr() {
        val text = (1..30).joinToString("\n") { "01.01.2026 12:00:00 Zeile $it Sensor" }
        val slices = packLogQr(text)
        assertEquals(1, slices.size)
        assertEquals(LOG_QR_CODEC, slices[0].codec)
        assertTrue(slices[0].bytes.size <= LOG_QR_BUDGET)
        val parsed = parseLogQr(slices[0].bytes)
        assertEquals("7z", parsed.codec)
        assertEquals(1, parsed.index)
        assertEquals(1, parsed.count)
        assertEquals(parsed.data.size, parsed.compressedLength)
        assertEquals(text, decompressLog7z(parsed.data))
        val scanned = decodeQr(slices[0].bytes)
        assertTrue(scanned.toString(Charsets.ISO_8859_1).startsWith("SRLOG 7z 1/1 "))
        assertEquals(text, decompressLog7z(parseLogQr(scanned).data))
    }

    @Test
    fun chunksCarryIndexCountAndLength() {
        val blob = ByteArray(5000) { (it * 17).toByte() }
        val slices = chunkCompressed("7z", blob, budget = 1600)
        assertTrue(slices.size >= 3)
        val joined = ByteArrayOutputStream()
        slices.forEachIndexed { i, slice ->
            assertTrue(slice.bytes.size <= 1600)
            val parsed = parseLogQr(slice.bytes)
            assertEquals(i + 1, parsed.index)
            assertEquals(slices.size, parsed.count)
            assertEquals(blob.size, parsed.compressedLength)
            assertEquals("7z", parsed.codec)
            joined.write(parsed.data)
        }
        assertTrue(blob.contentEquals(joined.toByteArray()))
    }

    @Test
    fun hugeLogKeepsNewestPart() {
        val junk = (0 until 3000).joinToString("") { "%02x".format((it * 17 + 3) and 0xff) }
        val slices = packLogQr("Zeile 1 alt\n$junk\nZeile 40 neu", budget = 220, maxSlices = 1)
        assertTrue(slices.size <= 3)
        val parsed = slices.map { parseLogQr(it.bytes) }
        val blob = ByteArrayOutputStream()
        parsed.forEach { blob.write(it.data) }
        val text = decompressLog7z(blob.toByteArray())
        assertTrue(text.contains("Zeile 40"))
        assertTrue(text.contains("gekürzt"))
        assertFalse(text.contains("Zeile 1 "))
    }
}

private fun decodeQr(payload: ByteArray): ByteArray {
    val hints = hashMapOf<EncodeHintType, Any>(
        EncodeHintType.CHARACTER_SET to "ISO-8859-1",
        EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.M,
        EncodeHintType.MARGIN to 4,
    )
    val matrix = QRCodeWriter().encode(
        String(payload, Charsets.ISO_8859_1),
        BarcodeFormat.QR_CODE,
        0,
        0,
        hints,
    )
    val scale = 4
    val source = object : LuminanceSource(matrix.width * scale, matrix.height * scale) {
        override fun getRow(y: Int, row: ByteArray?): ByteArray {
            val out = if (row == null || row.size < width) ByteArray(width) else row
            val my = (y / scale).coerceAtMost(matrix.height - 1)
            for (x in 0 until width) {
                val mx = (x / scale).coerceAtMost(matrix.width - 1)
                out[x] = if (matrix.get(mx, my)) 0 else 0xFF.toByte()
            }
            return out
        }

        override fun getMatrix(): ByteArray {
            val out = ByteArray(width * height)
            for (y in 0 until height) getRow(y, null).copyInto(out, y * width)
            return out
        }
    }
    val result = QRCodeReader().decode(
        BinaryBitmap(GlobalHistogramBinarizer(source)),
        mapOf(DecodeHintType.CHARACTER_SET to "ISO-8859-1"),
    )
    return result.text.toByteArray(Charsets.ISO_8859_1)
}
