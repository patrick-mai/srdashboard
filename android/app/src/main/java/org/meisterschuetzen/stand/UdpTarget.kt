package org.meisterschuetzen.stand

import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.NetworkInterface

internal fun explicitUdpHost(target: String): String? {
    val t = target.trim()
    if (t.isEmpty()) return null
    if (t.equals("broadcast", ignoreCase = true)) return null
    if (t == "*" || t == "255.255.255.255") return null
    return t
}

internal fun udpDestinations(explicitTarget: String?): List<String> {
    val one = explicitUdpHost(explicitTarget ?: "")
    if (one != null) return listOf(one)
    return broadcastHosts()
}

internal fun udpLabel(explicitTarget: String?, port: Int): String {
    val one = explicitUdpHost(explicitTarget ?: "")
    return if (one != null) "$one:$port" else "Broadcast:$port"
}

/** Limited broadcast plus each up interface's subnet broadcast. */
internal fun broadcastHosts(): List<String> {
    val out = LinkedHashSet<String>()
    out.add("255.255.255.255")
    try {
        val ifaces = NetworkInterface.getNetworkInterfaces() ?: return out.toList()
        while (ifaces.hasMoreElements()) {
            val nif = ifaces.nextElement()
            if (!nif.isUp || nif.isLoopback) continue
            for (ia in nif.interfaceAddresses) {
                val host = ia.broadcast?.hostAddress ?: continue
                if (host.isNotBlank() && !host.contains(':')) out.add(host)
            }
        }
    } catch (_: Exception) {
    }
    return out.toList()
}

internal fun openUdpSocket(): DatagramSocket = DatagramSocket().also { it.broadcast = true }

/**
 * Sends every packet to every target. Returns null when at least one datagram
 * left the socket, otherwise a short reason.
 */
internal fun sendUdp(socket: DatagramSocket, port: Int, targets: List<String>, packets: List<ByteArray>): String? {
    if (packets.isEmpty()) return null
    if (targets.isEmpty()) return "kein Ziel"
    socket.broadcast = true
    var sent = 0
    var last: String? = null
    for (host in targets) {
        val addr = try {
            InetAddress.getByName(host)
        } catch (e: Exception) {
            last = e.message ?: e.javaClass.simpleName
            continue
        }
        for (pkt in packets) {
            try {
                socket.send(DatagramPacket(pkt, pkt.size, addr, port))
                sent++
            } catch (e: Exception) {
                last = e.message ?: e.javaClass.simpleName
            }
        }
    }
    return if (sent > 0) null else (last ?: "nicht gesendet")
}
