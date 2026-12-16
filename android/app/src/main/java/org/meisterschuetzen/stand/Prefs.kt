package org.meisterschuetzen.stand

import android.content.Context

internal const val DEFAULT_PAGE = "http://192.168.0.101:8080"
internal const val DEFAULT_UDP_PORT = 5000
internal const val LEGACY_UDP_PORT = 30169

class Prefs(ctx: Context) {
    private val p = ctx.getSharedPreferences("stand", Context.MODE_PRIVATE)

    var base: String
        get() {
            if (!p.contains(KEY_BASE)) return DEFAULT_PAGE
            return normalizeBase(p.getString(KEY_BASE, "") ?: "")
        }
        set(value) {
            p.edit().putString(KEY_BASE, normalizeBase(value)).apply()
        }

    var stand: Int
        get() = p.getInt(KEY_STAND, 1).coerceAtLeast(1)
        set(value) {
            p.edit().putInt(KEY_STAND, value.coerceAtLeast(1)).apply()
        }

    var udpPort: Int
        get() = effectiveUdpPort(storedPort(), udpPortChosen())
        set(value) {
            val v = if (value in 1..65535) value else DEFAULT_UDP_PORT
            p.edit().putInt(KEY_UDP, v).putBoolean(KEY_UDP_SET, true).apply()
        }

    /** Empty means broadcast. An explicit host is used instead of 255.255.255.255. */
    var udpTarget: String
        get() = (p.getString(KEY_UDP_HOST, "") ?: "").trim()
        set(value) {
            p.edit().putString(KEY_UDP_HOST, value.trim()).apply()
        }

    fun storedBase(): String = if (!p.contains(KEY_BASE)) DEFAULT_PAGE else (p.getString(KEY_BASE, "") ?: "")

    fun rawBase(): String? = if (p.contains(KEY_BASE)) p.getString(KEY_BASE, "") ?: "" else null

    fun storedStand(): Int = p.getInt(KEY_STAND, 1)

    fun storedPort(): Int = if (p.contains(KEY_UDP)) p.getInt(KEY_UDP, DEFAULT_UDP_PORT) else DEFAULT_UDP_PORT

    fun hasStoredPort(): Boolean = p.contains(KEY_UDP)

    fun udpPortChosen(): Boolean = p.getBoolean(KEY_UDP_SET, false)

    fun pageUrl(): String {
        if (base.isEmpty()) return ""
        return "$base/$stand"
    }

    companion object {
        private const val KEY_BASE = "base"
        private const val KEY_STAND = "stand"
        private const val KEY_UDP = "udp"
        private const val KEY_UDP_SET = "udp_set"
        private const val KEY_UDP_HOST = "udp_host"
    }
}

internal fun normalizeBase(value: String): String {
    var v = value.trim()
    if (v.isNotEmpty() && !v.startsWith("http://") && !v.startsWith("https://")) {
        v = "http://$v"
    }
    return v.trimEnd('/')
}

internal fun effectiveUdpPort(stored: Int, explicitlySet: Boolean): Int {
    if (stored !in 1..65535) return DEFAULT_UDP_PORT
    if (!explicitlySet && stored == LEGACY_UDP_PORT) return DEFAULT_UDP_PORT
    return stored
}

internal fun settingNotes(rawBase: String, rawStand: Int?, rawPort: Int?): List<String> {
    val notes = ArrayList<String>(3)
    val base = rawBase.trim()
    when {
        base.isEmpty() ->
            notes.add("Keine Dashboard-Adresse, Anzeige bleibt leer, Sensor läuft weiter")
        !base.startsWith("http://") && !base.startsWith("https://") ->
            notes.add("Schema fehlt, http:// angenommen")
    }
    if (rawStand == null || rawStand < 1) notes.add("Stand ungültig, 1 angenommen")
    if (rawPort == null || rawPort !in 1..65535) notes.add("UDP-Port ungültig, 5000 angenommen")
    return notes
}
