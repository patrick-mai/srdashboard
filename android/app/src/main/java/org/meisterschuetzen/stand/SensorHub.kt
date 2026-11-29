package org.meisterschuetzen.stand

object SensorHub {
    @Volatile
    var text: String = "Sensor wird gesucht"

    @Volatile
    var listener: ((String) -> Unit)? = null

    fun set(value: String) {
        if (text == value) return
        text = value
        listener?.invoke(value)
    }
}
