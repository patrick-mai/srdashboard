package org.meisterschuetzen.stand

import android.content.Context
import android.util.Log
import java.io.File
import java.io.FileOutputStream
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

internal class RepeatGate {
    private var last: String? = null

    fun allow(message: String, dropRepeat: Boolean): Boolean {
        if (dropRepeat && message == last) return false
        last = if (dropRepeat) message else null
        return true
    }
}

internal fun formatLogLine(nowMs: Long, message: String, zone: ZoneId = ZoneId.systemDefault()): String {
    val stamp = Instant.ofEpochMilli(nowMs).atZone(zone).format(LOG_TIME)
    return "$stamp $message"
}

internal fun hexPrefix(data: ByteArray, max: Int = 24): String {
    val n = minOf(data.size, max.coerceAtLeast(0))
    val sb = StringBuilder(n * 3 + 8)
    for (i in 0 until n) {
        if (i > 0) sb.append(' ')
        val v = data[i].toInt() and 0xff
        sb.append(HEX[v ushr 4])
        sb.append(HEX[v and 0xf])
    }
    if (data.size > n) sb.append(" …+").append(data.size - n)
    return sb.toString()
}

internal fun controlLine(
    inbound: Boolean,
    req: Int,
    value: Int,
    index: Int,
    byteCount: Int,
    result: Int,
    payload: ByteArray,
): String {
    val dir = if (inbound) "EIN" else "AUS"
    val hex = hexPrefix(payload, 24)
    val tail = if (hex.isEmpty()) "" else " $hex"
    return "Steuerung $dir %02X Wert %04X Index %04X Bytes %d Ergebnis %d%s".format(
        req and 0xff,
        value and 0xffff,
        index and 0xffff,
        byteCount,
        result,
        tail,
    )
}

internal fun bulkPacketLine(length: Int, payload: ByteArray, parsed: Boolean): String {
    val point = if (parsed) "ja" else "nein"
    return "Bulk $length B ${hexPrefix(payload, 24)} Punkt $point"
}

internal fun bulkSummary(
    byLength: Map<Int, Int>,
    timeouts: Int,
    parsed: Int,
    finite: Int,
    lastX: Double?,
    lastY: Double?,
    phase: String,
    emptyRun: Int,
): String {
    val lengths = if (byLength.isEmpty()) {
        "keine"
    } else {
        byLength.entries.sortedBy { it.key }.joinToString(" ") { (len, n) -> "$len×$n" }
    }
    val xy = if (lastX != null && lastY != null && lastX.isFinite() && lastY.isFinite()) {
        "${fmtCoord(lastX)}/${fmtCoord(lastY)}"
    } else {
        "—"
    }
    val ph = phase.ifEmpty { "—" }
    return "Bulk-Summe Längen $lengths Zeitüberschreitungen $timeouts geparst $parsed endlich $finite letzte $xy Phase $ph Leerlauf $emptyRun"
}

internal fun fmtCoord(v: Double): String = String.format(java.util.Locale.US, "%.1f", v)

internal fun liveStatus(
    headline: String,
    x: Double?,
    y: Double?,
    packets: Int?,
    udpNote: String,
): String {
    val sb = StringBuilder(headline)
    if (x != null && y != null && x.isFinite() && y.isFinite()) {
        sb.append(" · x ").append(fmtCoord(x)).append(" y ").append(fmtCoord(y))
    }
    if (packets != null) sb.append(" · ").append(packets).append(" Pakete")
    if (udpNote.isNotEmpty()) sb.append(" · ").append(udpNote)
    return sb.toString()
}

internal fun webErrorLine(host: String, httpStatus: Int?, description: String): String {
    val http = httpStatus?.toString() ?: "—"
    val desc = description.ifBlank { "ohne Beschreibung" }
    return "WebView-Fehler Host $host HTTP $http Beschreibung $desc"
}

internal fun usbDeviceLine(
    vid: Int,
    pid: Int,
    manufacturer: String?,
    product: String?,
    serial: String?,
    interfaces: List<Pair<Int, List<Pair<Int, Int>>>>,
): String {
    fun shown(s: String?) = if (s.isNullOrBlank()) "—" else s.trim()
    val sb = StringBuilder()
    sb.append("USB VID %04X PID %04X".format(vid, pid))
    val model = if (vid == SensorIds.VID) SensorIds.classify(pid) else SensorModel.None
    if (model != SensorModel.None) {
        sb.append(" Modell ").append(model.label)
    }
    sb.append(" Hersteller ").append(shown(manufacturer))
    sb.append(" Produkt ").append(SensorIds.busProductNote(product))
    sb.append(" Serie ").append(shown(serial))
    if (interfaces.isEmpty()) {
        sb.append(" Klasse — kein Endpunkt")
        return sb.toString()
    }
    for ((cls, eps) in interfaces) {
        sb.append(" Klasse %02X".format(cls and 0xff))
        if (eps.isEmpty()) {
            sb.append(" kein Endpunkt")
            continue
        }
        for ((addr, max) in eps) {
            sb.append(" Endpunkt %02X max %d".format(addr and 0xff, max))
        }
    }
    return sb.toString()
}

internal data class FreshLog(val text: String, val lastId: Long)

object StandLog {
    private const val CAP = 300
    private const val FILE_CAP = 256 * 1024
    private val lock = Any()
    private val lines = ArrayDeque<LogEntry>()
    private val repeats = RepeatGate()
    private var sink: File? = null
    private var fileBroken: String? = null
    private var nextId = 1L

    @Volatile
    var path: String = ""

    @Volatile
    var listener: (() -> Unit)? = null

    fun attach(context: Context) {
        val dir = context.getExternalFilesDir(null) ?: context.filesDir
        val f = File(dir, "stand.log")
        synchronized(lock) {
            val first = sink == null
            sink = f
            path = f.absolutePath
            if (first && lines.isEmpty()) {
                readTail(f).forEach { lines.addLast(LogEntry(nextId++, it)) }
                while (lines.size > CAP) lines.removeFirst()
            }
        }
        listener?.invoke()
    }

    internal fun latestId(): Long = synchronized(lock) { lines.lastOrNull()?.id ?: 0L }

    internal fun freshAfter(afterId: Long): FreshLog = synchronized(lock) {
        val sb = StringBuilder()
        var last = afterId
        for (entry in lines) {
            if (entry.id <= afterId) continue
            if (sb.isNotEmpty()) sb.append('\n')
            sb.append(entry.line)
            last = entry.id
        }
        FreshLog(sb.toString(), last)
    }

    fun log(message: String, dropRepeat: Boolean = false, nowMs: Long = System.currentTimeMillis()) {
        val notify = synchronized(lock) {
            if (!repeats.allow(message, dropRepeat)) return
            lines.addLast(LogEntry(nextId++, formatLogLine(nowMs, message)))
            while (lines.size > CAP) lines.removeFirst()
            writeLine(lines.last().line)
            true
        }
        if (notify) {
            Log.i(TAG, message)
            listener?.invoke()
        }
    }

    fun logThrowable(t: Throwable) {
        Log.e(TAG, "usb thread", t)
        log("Ausnahme im USB-Thread: ${t.javaClass.simpleName}: ${t.message ?: "ohne Text"}")
        val trace = t.stackTrace.take(6)
        if (trace.isEmpty()) return
        log(trace.joinToString(" | ") { "${it.className}.${it.methodName}:${it.lineNumber}" })
    }

    fun dump(): String = synchronized(lock) {
        if (lines.isEmpty()) "Noch keine Meldung." else lines.joinToString("\n") { it.line }
    }

    private fun writeLine(line: String) {
        val f = sink ?: return
        try {
            FileOutputStream(f, true).use { out ->
                out.write(line.toByteArray(Charsets.UTF_8))
                out.write('\n'.code)
            }
            if (f.length() > FILE_CAP) {
                f.writeText(lines.joinToString("\n", postfix = "\n") { it.line }, Charsets.UTF_8)
            }
        } catch (e: Exception) {
            val m = "Logdatei nicht schreibbar: ${e.message ?: e.javaClass.simpleName}"
            if (m != fileBroken) {
                fileBroken = m
                lines.addLast(LogEntry(nextId++, formatLogLine(System.currentTimeMillis(), m)))
                while (lines.size > CAP) lines.removeFirst()
            }
        }
    }

    private fun readTail(f: File): List<String> {
        if (!f.exists()) return emptyList()
        return try {
            val out = ArrayDeque<String>()
            f.bufferedReader(Charsets.UTF_8).use { reader ->
                while (true) {
                    val line = reader.readLine() ?: break
                    if (line.isEmpty()) continue
                    out.addLast(line)
                    if (out.size > CAP) out.removeFirst()
                }
            }
            out.toList()
        } catch (_: Exception) {
            emptyList()
        }
    }

    private const val TAG = "stand"
}

private data class LogEntry(val id: Long, val line: String)

private val LOG_TIME: DateTimeFormatter = DateTimeFormatter.ofPattern("dd.MM.yyyy HH:mm:ss")
private val HEX = "0123456789abcdef".toCharArray()
