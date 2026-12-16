package org.meisterschuetzen.stand

/**
 * Serializes USB transfers with the one close. Closing the connection while
 * bulkTransfer or controlTransfer is still inside the native host stack faults
 * that stack and takes other USB clients down with it. Close waits until the
 * current transfer has returned, then runs release once. A transfer that
 * arrives after that does not touch the device.
 */
internal class UsbGate {
    private val lock = Object()
    private var closed = false
    private var busy = 0

    fun <T> enter(call: () -> T): T? {
        synchronized(lock) {
            if (closed) return null
            busy++
        }
        try {
            return call()
        } finally {
            synchronized(lock) {
                busy--
                lock.notifyAll()
            }
        }
    }

    fun close(release: () -> Unit) {
        synchronized(lock) {
            if (closed) return
            closed = true
            val deadline = System.currentTimeMillis() + 2_000
            while (busy > 0 && System.currentTimeMillis() < deadline) {
                val left = deadline - System.currentTimeMillis()
                if (left <= 0) break
                try {
                    lock.wait(left)
                } catch (_: InterruptedException) {
                    Thread.currentThread().interrupt()
                    break
                }
            }
            try {
                release()
            } catch (_: Exception) {
            }
        }
    }
}
