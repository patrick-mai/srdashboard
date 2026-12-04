package org.meisterschuetzen.stand

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ExpertSessionTest {
    @Test
    fun classifyBasicAndExpert() {
        assertEquals(SensorModel.Basic, SensorIds.classify(SensorIds.BASIC_PID))
        assertEquals(SensorModel.ExpertOther, SensorIds.classify(0xABCD))
        assertTrue(SensorModel.MX02.isExpert)
        assertFalse(SensorModel.Basic.isExpert)
    }

    @Test
    fun knownPidMapsToModel() {
        ExpertIds.putKnown(0x2F02, SensorModel.MX02)
        ExpertIds.putKnown(0x2F03, SensorModel.MXW2)
        try {
            assertEquals(SensorModel.MX02, ExpertIds.modelFor(0x2F02))
            assertEquals(SensorModel.MXW2, SensorIds.classify(0x2F03))
        } finally {
            ExpertIds.clearKnown()
        }
    }

    @Test
    fun pendingNamesModel() {
        val msg = ExpertSession(SensorModel.MX02, 0x2F02).arm()
        assertTrue(msg.contains("SCATT MX-02"))
        assertTrue(msg.contains("Scatt Expert"))
        val other = ExpertSession(SensorModel.ExpertOther, 0xABCD).pendingMessage()
        assertTrue(other.contains("ABCD"))
        assertTrue(other.contains("1224"))
    }

    @Test
    fun wifiPending() {
        val msg = ExpertSession(SensorModel.MXW2, 0, "192.168.4.1:5001").arm()
        assertTrue(msg.contains("Wi-Fi"))
        assertTrue(msg.contains("192.168.4.1:5001"))
    }

    @Test
    fun parsersStayEmptyUntilFixtures() {
        assertTrue(ExpertSession.parseUsbStream(ByteArray(0)).isEmpty())
        val basic = ByteArray(0x37)
        basic[1] = 5
        assertTrue(ExpertSession.parseUsbStream(basic).isEmpty())
        assertTrue(ExpertSession.parseWifiDatagram(byteArrayOf(1, 2)).isEmpty())
    }

    @Test
    fun busProductNote() {
        assertTrue(SensorIds.busProductNote("USB MX sensor").contains("Bus-Kennung"))
        assertEquals("—", SensorIds.busProductNote(null))
        assertEquals("MX-W2", SensorIds.busProductNote("MX-W2"))
    }
}
