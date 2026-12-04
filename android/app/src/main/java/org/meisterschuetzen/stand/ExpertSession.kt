package org.meisterschuetzen.stand

/**
 * SCATT MX-02 and SCATT MX-W2 (Expert family). Live protocol is filled from
 * Scatt Expert 20.05.31 captures (docs/scatt-expert-usb.md). Until then this
 * path only names the model and refuses to reuse the Basic command list in
 * [Session].
 *
 * The USB product string may read "USB MX sensor"; that is a bus label, not
 * the model. Identify by VID/PID via [SensorIds.classify].
 */
object ExpertIds {
    /** Confirmed Expert PIDs from USBDIAG / capture. Empty until filled. */
    private val known = mutableMapOf<Int, SensorModel>()

    fun modelFor(productId: Int): SensorModel {
        if (productId == SensorIds.BASIC_PID) return SensorModel.Basic
        return known[productId] ?: SensorModel.ExpertOther
    }

    /** Test helper — production fills [known] from capture notes. */
    fun putKnown(productId: Int, model: SensorModel) {
        require(productId != SensorIds.BASIC_PID)
        require(model.isExpert)
        known[productId] = model
    }

    fun clearKnown() {
        known.clear()
    }
}

enum class SensorModel(val label: String, val shortId: String) {
    None("kein Sensor", ""),
    Basic("SCATT Basic", "basic"),
    MX02("SCATT MX-02", "mx02"),
    MXW2("SCATT MX-W2", "mxw2"),
    ExpertOther("SCATT Expert-Sensor", "expert");

    val isExpert: Boolean
        get() = this == MX02 || this == MXW2 || this == ExpertOther
}

/**
 * Placeholder Expert session. [arm] always fails with a clear German message
 * so the Stand app never sends Basic vendor commands to MX-02 / MX-W2.
 */
class ExpertSession(
    private val model: SensorModel,
    private val productId: Int,
    private val wifiHost: String = "",
) {
    fun arm(): String = pendingMessage()

    fun pendingMessage(): String {
        if (wifiHost.isNotBlank() && (model == SensorModel.MXW2 || model == SensorModel.ExpertOther)) {
            return "SCATT MX-W2 Wi-Fi ($wifiHost): Protokoll noch nicht angebunden — Captures mit Scatt Expert 20.05.31 nötig."
        }
        return when (model) {
            SensorModel.MX02, SensorModel.MXW2 ->
                "${model.label} erkannt. Protokoll noch nicht angebunden — Captures mit Scatt Expert 20.05.31 nötig."
            SensorModel.ExpertOther ->
                "SCATT Expert-Sensor erkannt (VID %04X PID %04X). MX-02/MX-W2-Protokoll noch nicht angebunden — Captures mit Scatt Expert 20.05.31 nötig."
                    .format(SensorIds.VID, productId)
            else ->
                "Kein Expert-Sensor."
        }
    }

    companion object {
        /** Reject Basic-shaped USB payloads so they are not treated as Expert. */
        fun parseUsbStream(data: ByteArray): List<AimPoint> {
            if (data.isEmpty()) return emptyList()
            if (looksLikeBasic(data)) return emptyList()
            return emptyList()
        }

        fun parseWifiDatagram(data: ByteArray): List<AimPoint> {
            if (data.isEmpty()) return emptyList()
            return emptyList()
        }

        private fun looksLikeBasic(b: ByteArray): Boolean {
            if (b.size >= 5 && b[0] == 0x88.toByte()) return true
            return b.size >= 0x37 &&
                b[0] == 0.toByte() &&
                (b[1] == 2.toByte() || b[1] == 3.toByte() || b[1] == 5.toByte())
        }
    }
}
