package org.meisterschuetzen.stand

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.hardware.usb.UsbConstants
import android.hardware.usb.UsbDevice
import android.hardware.usb.UsbDeviceConnection
import android.hardware.usb.UsbEndpoint
import android.hardware.usb.UsbInterface
import android.hardware.usb.UsbManager
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import java.net.DatagramSocket

class SensorService : Service() {
    private val usb by lazy { getSystemService(USB_SERVICE) as UsbManager }
    private var thread: Thread? = null
    private var wake: PowerManager.WakeLock? = null

    @Volatile
    private var run = false

    @Volatile
    private var openConn: UsbDeviceConnection? = null

    @Volatile
    private var closer: (() -> Unit)? = null

    private var usbSeen: String? = null
    private var udpError: String? = null
    private var loggedDest: String? = null
    private var loggedUdpError: String? = null
    private var udpSeenOk = false
    private var logFailNoted = false
    private var cachedTargets: List<String> = listOf("255.255.255.255")
    private var targetsAt = 0L

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        StandLog.attach(this)
        startInForeground()
        if (thread?.isAlive != true) {
            run = true
            thread = Thread(this::loop, "scatt-basic").also { it.start() }
        }
        return START_STICKY
    }

    override fun onDestroy() {
        val worker = thread
        thread = null
        run = false
        worker?.interrupt()
        closeConn()
        try {
            worker?.join(2_000)
        } catch (_: InterruptedException) {
        }
        wake?.let { if (it.isHeld) it.release() }
        super.onDestroy()
    }

    private fun startInForeground() {
        val channelId = "sensor"
        if (Build.VERSION.SDK_INT >= 26) {
            val channel = NotificationChannel(channelId, "Basic-Sensor", NotificationManager.IMPORTANCE_LOW)
            getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        }
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val notification = Notification.Builder(this, channelId)
            .setContentTitle("Stand")
            .setContentText("SCATT Basic")
            .setSmallIcon(android.R.drawable.stat_notify_sync)
            .setContentIntent(open)
            .setOngoing(true)
            .build()
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(1, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE)
        } else {
            startForeground(1, notification)
        }
        if (wake == null) {
            val lock = (getSystemService(POWER_SERVICE) as PowerManager)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "stand:basic")
            lock.setReferenceCounted(false)
            lock.acquire()
            wake = lock
        }
    }

    private fun loop() {
        StandLog.log("Dienst gestartet")
        var sender: DatagramSocket? = null
        try {
            while (run) {
                if (sender == null || sender.isClosed) {
                    sender = try {
                        openUdpSocket()
                    } catch (e: Exception) {
                        StandLog.log(
                            "UDP-Socket fehlgeschlagen: ${e.message ?: e.javaClass.simpleName}",
                            dropRepeat = true,
                        )
                        null
                    }
                }
                try {
                    cycle(sender)
                } catch (e: InterruptedException) {
                    run = false
                } catch (e: Exception) {
                    StandLog.logThrowable(e)
                    SensorHub.set("Ausnahme, neuer Versuch: ${e.javaClass.simpleName}")
                    closeConn()
                    if (run) StandLog.log("Neuer Versuch in 1 s")
                    sleep(1000)
                }
            }
        } finally {
            closeConn()
            try {
                sender?.close()
            } catch (_: Exception) {
            }
        }
    }

    private fun cycle(sender: DatagramSocket?) {
        val devices = attachedDevices()
        val other = devices.firstOrNull {
            it.vendorId == SensorIds.VID && it.productId != SensorIds.BASIC_PID
        }
        val dev = devices.firstOrNull {
            it.vendorId == SensorIds.VID && it.productId == SensorIds.BASIC_PID
        }
        if (dev == null) {
            if (other == null) usbSeen = null
            val msg = if (other != null) SensorIds.unsupported(other.productId) else "Sensor wird gesucht"
            SensorHub.set(msg)
            if (other != null) logDevice(other)
            StandLog.log(msg, dropRepeat = true)
            sleep(400)
            return
        }
        logDevice(dev)
        if (!usb.hasPermission(dev)) {
            val msg = "USB-Freigabe am Tablet bestätigen"
            SensorHub.set(msg)
            StandLog.log(msg, dropRepeat = true)
            sleep(500)
            return
        }
        logDevice(dev)
        when (val opened = open(dev)) {
            is Opened.Failed -> {
                SensorHub.set(opened.message)
                StandLog.log(opened.message, dropRepeat = true)
                sleep(1000)
            }
            is Opened.Ready -> {
                openConn = opened.conn
                val retry = try {
                    runSession(opened.link, sender)
                } finally {
                    closeConn()
                }
                if (retry && run) {
                    StandLog.log("Neuer Versuch in 1 s")
                    sleep(1000)
                }
            }
        }
    }

    private fun runSession(link: AndroidLink, sender: DatagramSocket?): Boolean {
        val session = Session(link) { StandLog.log(it) }
        var logMark = StandLog.latestId()
        val err = session.arm()
        if (err != null) {
            StandLog.log(err)
            SensorHub.set(err)
            return true
        }
        var packets = 0
        var timeouts = 0
        var parsed = 0
        var finite = 0
        var detailed = 0
        val byLength = HashMap<Int, Int>()
        var nextSummary = System.currentTimeMillis() + SUMMARY_MS
        var nextSend = 0L
        var nextStatus = 0L
        var nextLogUdp = System.currentTimeMillis() + LOG_UDP_INTERVAL_MS
        var announcedPoint = false
        SensorHub.set(liveStatus(session.label(), session.lastX, session.lastY, packets, udpPhrase()))
        while (run) {
            when (val io = link.bulkIn()) {
                is Io.In -> {
                    packets++
                    val nPts = session.onPacket(io.data)
                    if (session.failed != null) {
                        StandLog.log("Sensor ausgesteckt")
                        SensorHub.set("Sensor ausgesteckt")
                        return true
                    }
                    byLength[io.data.size] = (byLength[io.data.size] ?: 0) + 1
                    if (nPts > 0) parsed++
                    finite += nPts
                    if (detailed < DETAIL_PACKETS) {
                        StandLog.log(bulkPacketLine(io.data.size, io.data, nPts > 0))
                        detailed++
                    }
                    if (nPts > 0 && !announcedPoint) {
                        announcedPoint = true
                        nextStatus = 0L
                    }
                }
                is Io.Gone -> {
                    StandLog.log("Sensor ausgesteckt")
                    SensorHub.set("Sensor ausgesteckt")
                    return true
                }
                else -> timeouts++
            }
            val now = System.currentTimeMillis()
            val heartbeat = detailed >= DETAIL_PACKETS || packets == 0
            if (now >= nextSummary && heartbeat) {
                StandLog.log(
                    bulkSummary(
                        byLength,
                        timeouts,
                        parsed,
                        finite,
                        session.lastX,
                        session.lastY,
                        session.phase,
                        session.emptyRun,
                    ),
                )
                nextSummary = now + SUMMARY_MS
            }
            if (session.phase.isNotEmpty() && now >= nextSend) {
                nextSend = now + 100
                publish(sender, session)
            }
            if (now >= nextLogUdp) {
                nextLogUdp = now + LOG_UDP_INTERVAL_MS
                val fresh = StandLog.freshAfter(logMark)
                if (fresh.text.isNotEmpty()) {
                    val why = sendFreshLog(sender, fresh.text)
                    if (why == null) {
                        logMark = fresh.lastId
                        logFailNoted = false
                    } else if (!logFailNoted) {
                        logFailNoted = true
                        StandLog.log("UDP-Log fehlgeschlagen: $why")
                    }
                }
            }
            if (now >= nextStatus) {
                nextStatus = now + 250
                SensorHub.set(liveStatus(session.label(), session.lastX, session.lastY, packets, udpPhrase()))
            }
        }
        return false
    }

    private fun publish(sender: DatagramSocket?, session: Session) {
        val prefs = Prefs(this)
        val port = prefs.udpPort
        val targets = currentTargets(prefs.udpTarget)
        val dest = udpLabel(prefs.udpTarget, port)
        if (dest != loggedDest) {
            StandLog.log("UDP-Ziel ${targets.joinToString(",") { "$it:$port" }}")
            loggedDest = dest
            udpSeenOk = false
        }
        if (sender == null) {
            noteUdp(dest, "Socket fehlt")
            return
        }
        try {
            val raw = session.snapshot().json(prefs.stand).toByteArray(Charsets.UTF_8)
            val why = sendUdp(sender, port, targets, listOf(raw))
            if (why == null) {
                udpError = null
                if (!udpSeenOk || loggedUdpError != null) {
                    StandLog.log("UDP gesendet an $dest")
                    udpSeenOk = true
                    loggedUdpError = null
                }
            } else {
                noteUdp(dest, why)
            }
        } catch (e: Exception) {
            noteUdp(dest, e.message ?: e.javaClass.simpleName)
        }
    }

    private fun sendFreshLog(sender: DatagramSocket?, text: String): String? {
        val prefs = Prefs(this)
        return try {
            deliverStandLog(sender, prefs.udpPort, prefs.stand, prefs.udpTarget, text)
        } catch (e: Exception) {
            e.message ?: e.javaClass.simpleName
        }
    }

    private fun currentTargets(explicit: String?): List<String> {
        if (explicitUdpHost(explicit ?: "") != null) return udpDestinations(explicit)
        val now = System.currentTimeMillis()
        if (cachedTargets.isNotEmpty() && now - targetsAt < 5000) return cachedTargets
        val next = broadcastHosts()
        cachedTargets = next
        targetsAt = now
        return next
    }

    private fun noteUdp(dest: String, why: String) {
        udpError = why
        val line = "UDP-Sendefehler $dest: $why"
        if (line == loggedUdpError) return
        loggedUdpError = line
        StandLog.log(line)
    }

    private fun udpPhrase(): String {
        val prefs = Prefs(this)
        val label = udpLabel(prefs.udpTarget, prefs.udpPort)
        val err = udpError
        return if (err.isNullOrEmpty()) "UDP $label" else "UDP $label fehlgeschlagen: $err"
    }

    private fun logDevice(device: UsbDevice) {
        val line = describe(device)
        val key = device.deviceName + "\n" + line
        if (key == usbSeen) return
        usbSeen = key
        StandLog.log(line)
    }

    private fun describe(device: UsbDevice): String {
        val faces = ArrayList<Pair<Int, List<Pair<Int, Int>>>>()
        for (i in 0 until device.interfaceCount) {
            val intf = device.getInterface(i)
            val eps = ArrayList<Pair<Int, Int>>()
            for (e in 0 until intf.endpointCount) {
                val ep = intf.getEndpoint(e)
                eps.add(ep.address to ep.maxPacketSize)
            }
            faces.add(intf.interfaceClass to eps)
        }
        return usbDeviceLine(
            device.vendorId,
            device.productId,
            usbText { device.manufacturerName },
            usbText { device.productName },
            usbText { device.serialNumber },
            faces,
        )
    }

    private fun usbText(read: () -> String?): String? {
        return try {
            read()?.takeIf { it.isNotBlank() }
        } catch (_: Exception) {
            null
        }
    }

    private fun open(device: UsbDevice): Opened {
        if (device.interfaceCount < 1) return Opened.Failed("Kein Interface am Gerät")
        val intf = device.getInterface(0)
        var endpoint: UsbEndpoint? = null
        for (i in 0 until intf.endpointCount) {
            val ep = intf.getEndpoint(i)
            if (ep.direction == UsbConstants.USB_DIR_IN && ep.type == UsbConstants.USB_ENDPOINT_XFER_BULK) {
                endpoint = ep
                break
            }
        }
        val ep = endpoint ?: return Opened.Failed("Kein Bulk-IN-Endpunkt")
        val conn = usb.openDevice(device) ?: return Opened.Failed("USB-Verbindung fehlgeschlagen")
        if (!conn.claimInterface(intf, false)) {
            conn.close()
            return Opened.Failed("Schnittstelle belegt, Anspruch fehlgeschlagen")
        }
        val link = AndroidLink(usb, device, conn, intf, ep)
        closer = link::shutdown
        openConn = conn
        link.clearHalt()
        return Opened.Ready(conn, link)
    }

    private fun attachedDevices(): List<UsbDevice> {
        return try {
            usb.deviceList.values.toList()
        } catch (_: Exception) {
            emptyList()
        }
    }

    private fun closeConn() {
        val close = closer
        closer = null
        openConn = null
        try {
            close?.invoke()
        } catch (_: Exception) {
        }
    }

    private fun sleep(ms: Long) {
        if (!run) return
        try {
            Thread.sleep(ms)
        } catch (_: InterruptedException) {
            run = false
        }
    }

    private sealed class Opened {
        class Ready(val conn: UsbDeviceConnection, val link: AndroidLink) : Opened()
        class Failed(val message: String) : Opened()
    }

    companion object {
        private const val DETAIL_PACKETS = 30
        private const val SUMMARY_MS = 3000L
    }
}

class AndroidLink(
    private val usb: UsbManager,
    private val device: UsbDevice,
    private val conn: UsbDeviceConnection,
    private val intf: UsbInterface,
    private val endpoint: UsbEndpoint,
) : Link {
    private val gate = UsbGate()
    private val buf = ByteArray(maxOf(endpoint.maxPacketSize, 64))

    fun clearHalt() {
        val empty = ByteArray(0)
        val n = gate.enter {
            conn.controlTransfer(0x02, 0x01, 0, endpoint.address, empty, 0, 200)
        }
        StandLog.log(controlLine(false, 0x01, 0, endpoint.address, 0, n ?: -1, empty))
    }

    fun shutdown() {
        gate.close {
            try {
                conn.releaseInterface(intf)
            } catch (_: Exception) {
            }
            try {
                conn.close()
            } catch (_: Exception) {
            }
        }
    }

    override fun vendorOut(req: Int, value: Int, index: Int, data: ByteArray): Io {
        val n = gate.enter {
            conn.controlTransfer(0x40, req, value, index, data, data.size, 1000)
        } ?: return Io.Gone("ausgesteckt")
        StandLog.log(controlLine(false, req, value, index, data.size, n, data))
        return if (n >= 0) Io.Ok else missingOrSoft()
    }

    override fun vendorIn(req: Int, n: Int): Io {
        val b = ByteArray(n)
        val got = gate.enter {
            conn.controlTransfer(0xC0, req, 0, 0, b, n, 1000)
        } ?: return Io.Gone("ausgesteckt")
        val count = if (got > 0) got.coerceAtMost(b.size) else 0
        val payload = if (count > 0) b.copyOf(count) else ByteArray(0)
        StandLog.log(controlLine(true, req, 0, 0, n, got, payload))
        if (got < 0) return missingOrSoft()
        return Io.In(payload)
    }

    override fun bulkIn(): Io {
        val n = gate.enter {
            conn.bulkTransfer(endpoint, buf, buf.size, 400)
        } ?: return Io.Gone("ausgesteckt")
        if (n < 0) return if (stillThere()) Io.Soft else Io.Gone("ausgesteckt")
        return Io.In(buf.copyOf(n))
    }

    private fun missingOrSoft(): Io = if (stillThere()) Io.Soft else Io.Gone("ausgesteckt")

    private fun stillThere(): Boolean {
        return try {
            usb.deviceList.values.any { it.deviceName == device.deviceName }
        } catch (_: Exception) {
            false
        }
    }
}
