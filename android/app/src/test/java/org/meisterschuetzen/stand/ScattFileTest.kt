package org.meisterschuetzen.stand

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class ScattFileTest {
    @Test
    fun basicIsScattSqlite() {
        val session = ScattSession(
            kind = "basic",
            range = 1,
            sampleRate = 200,
            started = 1672531200000L,
            shots = listOf(
                ScattShot(
                    breakIndex = 1628,
                    started = 1672531200000L,
                    gen = 0,
                    points = listOf(
                        ScattPoint(58.25, -11.78, 0, 1672531200000L),
                        ScattPoint(58.12, -11.77, 1, 1672531200005L),
                        ScattPoint(57.61, -11.73, 2, 1672531200010L),
                    ),
                ),
            ),
        )
        val got = ScattFile.write(session)
        assertSqlite(got)
        File("build/scatt-kt").mkdirs()
        File("build/scatt-kt/basic.scatt-basic").writeBytes(got)
        assertEquals(".scatt-basic", ScattFile.extension("basic"))
    }

    @Test
    fun expertIsScattSqlite() {
        val session = ScattSession(
            kind = "expert",
            range = 2,
            sampleRate = 240,
            started = 1764191322000L,
            shots = listOf(
                ScattShot(
                    breakIndex = 242,
                    started = 1764191322000L,
                    gen = 0,
                    points = listOf(ScattPoint(324.27, 380.35, 0, 1764191322000L)),
                ),
            ),
        )
        val got = ScattFile.write(session)
        assertSqlite(got)
        File("build/scatt-kt").mkdirs()
        File("build/scatt-kt/expert.scatt-expert").writeBytes(got)
        assertEquals(".scatt-expert", ScattFile.extension("expert"))
    }

    private fun assertSqlite(got: ByteArray) {
        val magic = "SQLite format 3\u0000".toByteArray(Charsets.ISO_8859_1)
        assertTrue(got.size > magic.size && got.copyOf(magic.size).contentEquals(magic))
        assertEquals(0, got.size % 4096)
        val userVersion = ((got[60].toInt() and 0xFF) shl 24) or
            ((got[61].toInt() and 0xFF) shl 16) or
            ((got[62].toInt() and 0xFF) shl 8) or
            (got[63].toInt() and 0xFF)
        assertEquals(5, userVersion)
    }
}
