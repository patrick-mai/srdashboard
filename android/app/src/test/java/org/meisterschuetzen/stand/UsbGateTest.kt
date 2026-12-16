package org.meisterschuetzen.stand

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

class UsbGateTest {
    @Test
    fun closeWaitsUntilTheTransferReturns() {
        val gate = UsbGate()
        val entered = CountDownLatch(1)
        val releaseCall = CountDownLatch(1)
        val transfers = AtomicInteger()
        val worker = Thread {
            gate.enter {
                transfers.incrementAndGet()
                entered.countDown()
                assertTrue(releaseCall.await(2, TimeUnit.SECONDS))
                "bulk"
            }
        }
        worker.start()
        assertTrue(entered.await(2, TimeUnit.SECONDS))
        var released = 0
        val closer = Thread {
            gate.close { released++ }
        }
        closer.start()
        Thread.sleep(150)
        assertEquals(0, released)
        releaseCall.countDown()
        closer.join(2_000)
        worker.join(2_000)
        assertEquals(1, released)
        assertEquals(1, transfers.get())
        assertNull(gate.enter { transfers.incrementAndGet() })
        assertEquals(1, transfers.get())
        gate.close { released++ }
        assertEquals(1, released)
    }

    @Test
    fun closeSurvivesInterruptWhileWaiting() {
        val gate = UsbGate()
        val entered = CountDownLatch(1)
        val hold = CountDownLatch(1)
        val worker = Thread {
            gate.enter {
                entered.countDown()
                hold.await(2, TimeUnit.SECONDS)
                "bulk"
            }
        }
        worker.start()
        assertTrue(entered.await(2, TimeUnit.SECONDS))
        var released = 0
        val closer = Thread {
            gate.close { released++ }
        }
        closer.start()
        Thread.sleep(80)
        closer.interrupt()
        hold.countDown()
        closer.join(2_000)
        worker.join(2_000)
        assertEquals(1, released)
        assertNull(gate.enter { "late" })
    }
}
