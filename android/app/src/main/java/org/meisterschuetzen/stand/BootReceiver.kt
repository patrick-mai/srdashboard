package org.meisterschuetzen.stand

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED) return
        if (Prefs(context).base.isEmpty()) return
        try {
            StandLog.attach(context)
        } catch (_: Exception) {
        }
        try {
            val svc = Intent(context, SensorService::class.java)
            if (Build.VERSION.SDK_INT >= 26) {
                context.startForegroundService(svc)
            } else {
                context.startService(svc)
            }
        } catch (e: Exception) {
            try {
                StandLog.log("Boot-Dienst: ${e.message ?: e.javaClass.simpleName}")
            } catch (_: Exception) {
            }
        }
        try {
            val launch = Intent(context, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(launch)
        } catch (e: Exception) {
            try {
                StandLog.log("Boot-Anzeige: ${e.message ?: e.javaClass.simpleName}")
            } catch (_: Exception) {
            }
        }
    }
}
