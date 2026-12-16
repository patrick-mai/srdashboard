package org.meisterschuetzen.stand

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.ZoneId

class DebugTextTest {
    @Test
    fun logLineIsTimestamped() {
        val line = formatLogLine(0L, "Sensor wird gesucht", ZoneId.of("UTC"))
        assertEquals("01.01.1970 00:00:00 Sensor wird gesucht", line)
    }

    @Test
    fun repeatGateDropsIdenticalWaitOnly() {
        val gate = RepeatGate()
        assertTrue(gate.allow("Sensor wird gesucht", true))
        assertFalse(gate.allow("Sensor wird gesucht", true))
        assertTrue(gate.allow("Bulk 64 B 00 Punkt nein", false))
        assertTrue(gate.allow("Bulk 64 B 00 Punkt nein", false))
        assertTrue(gate.allow("Sensor wird gesucht", true))
    }

    @Test
    fun controlLineCarriesResultAndPrefix() {
        val payload = ByteArray(30) { it.toByte() }
        val line = controlLine(false, 0xB2, 0x0015, 0x0001, 30, 30, payload)
        assertTrue(line.startsWith("Steuerung AUS B2 Wert 0015 Index 0001 Bytes 30 Ergebnis 30 "))
        assertTrue(line.contains("17 …+6"))
        assertFalse(line.contains(" 18"))
    }

    @Test
    fun bulkSummaryNamesTheFields() {
        val line = bulkSummary(
            mapOf(64 to 10, 512 to 2),
            3,
            8,
            7,
            1.0,
            -2.5,
            "shot",
            4,
        )
        assertEquals(
            "Bulk-Summe Längen 64×10 512×2 Zeitüberschreitungen 3 geparst 8 endlich 7 letzte 1.0/-2.5 Phase shot Leerlauf 4",
            line,
        )
    }

    @Test
    fun bulkPacketSaysWhetherAPointParsed() {
        val line = bulkPacketLine(4, byteArrayOf(0x00, 0x05, 0x11, 0x22), false)
        assertEquals("Bulk 4 B 00 05 11 22 Punkt nein", line)
    }

    @Test
    fun statusLinesForTheTablet() {
        assertEquals(
            "Sensor wird gesucht",
            liveStatus("Sensor wird gesucht", null, null, null, ""),
        )
        val arm = "Armieren fehlgeschlagen: OUT BC Wert 0001 Index 0000: ausgesteckt"
        assertEquals(arm, liveStatus(arm, null, null, null, ""))
        assertEquals(
            "Gewerteter Schuss · x 4.0 y -0.5 · 128 Pakete · UDP Broadcast:5000 fehlgeschlagen: Network is unreachable",
            liveStatus(
                "Gewerteter Schuss",
                4.0,
                -0.5,
                128,
                "UDP Broadcast:5000 fehlgeschlagen: Network is unreachable",
            ),
        )
    }

    @Test
    fun settingNotesSayWhatWasAssumed() {
        assertEquals(
            listOf("Keine Dashboard-Adresse, Anzeige bleibt leer, Sensor läuft weiter"),
            settingNotes("", 1, 5000),
        )
        val notes = settingNotes("10.0.0.8:8080", 0, 70000)
        assertEquals(
            listOf(
                "Schema fehlt, http:// angenommen",
                "Stand ungültig, 1 angenommen",
                "UDP-Port ungültig, 5000 angenommen",
            ),
            notes,
        )
        assertTrue(settingNotes("http://10.0.0.8:8080", null, null).any { it.contains("5000") })
    }

    @Test
    fun webAndUsbLines() {
        assertEquals(
            "WebView-Fehler Host 10.0.0.8 HTTP 404 Beschreibung Not Found",
            webErrorLine("10.0.0.8", 404, "Not Found"),
        )
        assertEquals(
            "WebView-Fehler Host 10.0.0.8 HTTP — Beschreibung net::ERR_CONNECTION_REFUSED",
            webErrorLine("10.0.0.8", null, "net::ERR_CONNECTION_REFUSED"),
        )
        val usb = usbDeviceLine(
            0x1224,
            0x1F01,
            "SCATT",
            "USB MX sensor",
            null,
            listOf(0xFF to listOf(0x81 to 512)),
        )
        assertEquals(
            "USB VID 1224 PID 1F01 Modell SCATT Basic Hersteller SCATT Produkt USB MX sensor (Bus-Kennung, kein Modellname) Serie — Klasse FF Endpunkt 81 max 512",
            usb,
        )
    }
}
