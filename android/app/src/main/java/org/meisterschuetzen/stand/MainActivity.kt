package org.meisterschuetzen.stand

import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.hardware.usb.UsbDevice
import android.hardware.usb.UsbManager
import android.os.Build
import android.os.Bundle
import android.view.WindowInsets
import android.view.WindowInsetsController
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.view.View
import java.net.URI

class MainActivity : Activity() {
    private lateinit var prefs: Prefs
    private lateinit var status: TextView
    private lateinit var assumed: TextView
    private lateinit var settings: LinearLayout
    private lateinit var logPanel: LinearLayout
    private lateinit var logToggle: Button
    private lateinit var logPath: TextView
    private lateinit var logView: TextView
    private lateinit var logScroll: ScrollView
    private lateinit var qrBlock: LinearLayout
    private lateinit var qrHint: TextView
    private lateinit var qrImage: ImageView
    private lateinit var qrSlice: TextView
    private lateinit var qrNext: Button
    private lateinit var web: WebView
    private lateinit var webError: TextView
    private var receiverOn = false
    private var pageFailed = false
    private var qrSlices: List<LogQrSlice> = emptyList()
    private var qrIndex = 0
    private var qrGen = 0

    private val usbPermission = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.action != ACTION_USB_PERMISSION) return
            val granted = intent.getBooleanExtra(UsbManager.EXTRA_PERMISSION_GRANTED, false)
            if (granted) {
                StandLog.log("USB-Freigabe erteilt")
                startSensor()
            } else {
                ui { status.text = "USB-Zugriff abgelehnt" }
                StandLog.log("USB-Zugriff abgelehnt")
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        prefs = Prefs(this)
        try {
            StandLog.attach(this)
        } catch (e: Exception) {
            android.util.Log.e("stand", "Log", e)
        }
        try {
            setContentView(R.layout.activity_main)
        } catch (t: Throwable) {
            // Missing System-WebView on some tablets kills inflate; keep a usable shell.
            val fallback = TextView(this)
            fallback.text = "Anzeige-Layout fehlgeschlagen: ${t.message ?: t.javaClass.simpleName}. Sensor kann trotzdem laufen."
            fallback.setTextColor(0xFFFFFFFF.toInt())
            fallback.setBackgroundColor(0xFF000000.toInt())
            fallback.setPadding(32, 32, 32, 32)
            setContentView(fallback)
            StandLog.log("Layout fehlgeschlagen: ${t.message ?: t.javaClass.simpleName}")
            startSensor()
            return
        }
        status = findViewById(R.id.status)
        assumed = findViewById(R.id.assumed)
        settings = findViewById(R.id.settings)
        logPanel = findViewById(R.id.logPanel)
        logToggle = findViewById(R.id.logToggle)
        logPath = findViewById(R.id.logPath)
        logView = findViewById(R.id.log)
        logScroll = findViewById(R.id.logScroll)
        qrBlock = findViewById(R.id.qrBlock)
        qrHint = findViewById(R.id.qrHint)
        qrImage = findViewById(R.id.qrImage)
        qrSlice = findViewById(R.id.qrSlice)
        qrNext = findViewById(R.id.qrNext)
        web = findViewById(R.id.web)
        webError = findViewById(R.id.webError)
        bindWeb()
        window.addFlags(android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)

        val base = findViewById<EditText>(R.id.base)
        val stand = findViewById<EditText>(R.id.stand)
        val udpHost = findViewById<EditText>(R.id.udpHost)
        val udp = findViewById<EditText>(R.id.udp)
        val notes = settingNotes(prefs.storedBase(), prefs.storedStand(), prefs.storedPort()).toMutableList()
        notes += correctStored()
        base.setText(prefs.base)
        stand.setText(prefs.stand.toString())
        udpHost.setText(prefs.udpTarget)
        udp.setText(prefs.udpPort.toString())
        showNotes(notes)

        status.setOnClickListener {
            val show = settings.visibility != View.VISIBLE
            settings.visibility = if (show) View.VISIBLE else View.GONE
            if (show) showBars() else hideBars()
        }
        logToggle.setOnClickListener {
            val show = logPanel.visibility != View.VISIBLE
            if (show) {
                showLogText()
                logPanel.visibility = View.VISIBLE
                logToggle.text = "Log ausblenden"
            } else {
                logPanel.visibility = View.GONE
                logToggle.text = "Log einblenden"
            }
        }
        findViewById<Button>(R.id.logQr).setOnClickListener {
            if (qrBlock.visibility == View.VISIBLE) showLogText() else showQr()
        }
        findViewById<Button>(R.id.logSend).setOnClickListener { sendLogNow() }
        qrNext.setOnClickListener {
            if (qrSlices.isEmpty()) return@setOnClickListener
            qrIndex = (qrIndex + 1) % qrSlices.size
            paintQr()
        }
        findViewById<Button>(R.id.save).setOnClickListener {
            val rawBase = base.text.toString()
            val rawStand = stand.text.toString().toIntOrNull()
            val rawPort = udp.text.toString().toIntOrNull()
            val corrections = settingNotes(rawBase, rawStand, rawPort)
            prefs.base = rawBase
            prefs.stand = rawStand ?: 1
            prefs.udpPort = rawPort ?: 0
            prefs.udpTarget = udpHost.text.toString()
            base.setText(prefs.base)
            stand.setText(prefs.stand.toString())
            udpHost.setText(prefs.udpTarget)
            udp.setText(prefs.udpPort.toString())
            showNotes(corrections)
            settings.visibility = View.GONE
            hideBars()
            loadPage()
            startSensor()
        }

        if (prefs.base.isEmpty()) {
            settings.visibility = View.VISIBLE
            showBars()
        } else {
            hideBars()
        }
        loadPage()
        renderLog()
        if (Build.VERSION.SDK_INT >= 33) {
            try {
                requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), 1)
            } catch (e: Exception) {
                StandLog.log("Benachrichtigung: ${e.message ?: e.javaClass.simpleName}")
            }
        }
    }

    override fun onStart() {
        super.onStart()
        if (!::status.isInitialized) {
            startSensor()
            return
        }
        try {
            val filter = IntentFilter(ACTION_USB_PERMISSION)
            if (Build.VERSION.SDK_INT >= 33) {
                registerReceiver(usbPermission, filter, RECEIVER_NOT_EXPORTED)
            } else {
                registerReceiver(usbPermission, filter)
            }
            receiverOn = true
        } catch (e: Exception) {
            StandLog.log("USB-Empfänger: ${e.message ?: e.javaClass.simpleName}")
        }
        SensorHub.listener = { text -> ui { status.text = text } }
        status.text = SensorHub.text
        StandLog.listener = { ui { renderLog() } }
        renderLog()
        considerUsb()
        startSensor()
    }

    override fun onStop() {
        SensorHub.listener = null
        StandLog.listener = null
        if (receiverOn) {
            try {
                unregisterReceiver(usbPermission)
            } catch (_: Exception) {
            }
            receiverOn = false
        }
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        considerUsb()
    }

    private fun correctStored(): List<String> {
        val extra = ArrayList<String>(1)
        val base = prefs.rawBase()
        if (base != null && base.isNotEmpty() && !base.startsWith("http://") && !base.startsWith("https://")) {
            prefs.base = base
        }
        if (prefs.storedStand() < 1) prefs.stand = 1
        val port = prefs.storedPort()
        if (prefs.hasStoredPort() && !prefs.udpPortChosen() && port == LEGACY_UDP_PORT) {
            prefs.udpPort = DEFAULT_UDP_PORT
            extra.add("UDP-Port 30169 war der alte Standard, 5000 wird benutzt")
        } else if (port !in 1..65535) {
            prefs.udpPort = port
        }
        return extra
    }

    private fun showLogText() {
        qrGen++
        qrBlock.visibility = View.GONE
        logScroll.visibility = View.VISIBLE
        renderLog()
    }

    private fun showQr() {
        val gen = ++qrGen
        val button = findViewById<Button>(R.id.logQr)
        button.isEnabled = false
        val text = StandLog.dump()
        Thread {
            val built = try {
                packLogQr(text) to null
            } catch (e: Exception) {
                emptyList<LogQrSlice>() to (e.message ?: e.javaClass.simpleName)
            }
            ui {
                button.isEnabled = true
                if (gen != qrGen) return@ui
                val err = built.second
                if (err != null || built.first.isEmpty()) {
                    StandLog.log("QR fehlgeschlagen: ${err ?: "leer"}")
                    return@ui
                }
                qrSlices = built.first
                qrIndex = 0
                logPanel.visibility = View.VISIBLE
                logToggle.text = "Log ausblenden"
                logScroll.visibility = View.GONE
                qrBlock.visibility = View.VISIBLE
                paintQr()
            }
        }.start()
    }

    private fun paintQr() {
        val slice = qrSlices.getOrNull(qrIndex) ?: return
        try {
            val size = (resources.displayMetrics.widthPixels * 0.8f).toInt().coerceIn(320, 900)
            qrImage.setImageBitmap(logQrBitmap(slice.bytes, size))
            qrSlice.text = "Teil ${slice.index} von ${slice.count}"
            qrHint.text = "Kein Link. Nutzlast ist das Log als ${slice.codec}, Kopfzeile SRLOG ${slice.codec} Teil/Anzahl Länge."
            qrNext.visibility = if (qrSlices.size > 1) View.VISIBLE else View.GONE
        } catch (t: Throwable) {
            StandLog.log("QR-Anzeige fehlgeschlagen: ${t.message ?: t.javaClass.simpleName}")
            showLogText()
        }
    }

    private fun sendLogNow() {
        val text = StandLog.dump()
        val port = prefs.udpPort
        val stand = prefs.stand
        val target = prefs.udpTarget
        Thread {
            val why = try {
                openUdpSocket().use { socket ->
                    deliverStandLog(socket, port, stand, target, text)
                }
            } catch (e: Exception) {
                e.message ?: e.javaClass.simpleName
            }
            val line = if (why == null) {
                "UDP-Log gesendet an ${udpLabel(target, port)}"
            } else {
                "UDP-Log fehlgeschlagen: $why"
            }
            StandLog.log(line)
        }.start()
    }

    private fun showNotes(notes: List<String>) {
        if (notes.isEmpty()) {
            assumed.text = ""
            assumed.visibility = View.GONE
            return
        }
        assumed.text = notes.joinToString("\n")
        assumed.visibility = View.VISIBLE
        notes.forEach { StandLog.log(it) }
    }

    private fun renderLog() {
        if (!::logView.isInitialized) return
        try {
            logPath.text = "Logdatei: ${StandLog.path}"
            logView.text = StandLog.dump()
            logScroll.post {
                if (!alive()) return@post
                try {
                    logScroll.fullScroll(View.FOCUS_DOWN)
                } catch (_: Exception) {
                }
            }
        } catch (e: Exception) {
            StandLog.log("Log-Anzeige: ${e.message ?: e.javaClass.simpleName}")
        }
    }

    private fun loadPage() {
        if (!::web.isInitialized) return
        val url = prefs.pageUrl()
        if (url.isEmpty()) {
            pageFailed = true
            showWebError("Keine Dashboard-Adresse, Anzeige bleibt leer, Sensor läuft weiter", log = false)
            return
        }
        try {
            if (web.url != url || webError.visibility == View.VISIBLE) {
                pageFailed = false
                web.loadUrl(url)
            }
        } catch (e: Exception) {
            val host = runCatching { URI(url).host }.getOrNull() ?: url
            showWebError(webErrorLine(host, null, e.message ?: e.javaClass.simpleName))
        }
    }

    private fun showWebError(line: String, log: Boolean = true) {
        if (!::webError.isInitialized) {
            if (log) StandLog.log(line)
            return
        }
        webError.text = line
        webError.visibility = View.VISIBLE
        if (log) StandLog.log(line)
    }

    private fun considerUsb() {
        try {
            val manager = getSystemService(USB_SERVICE) as? UsbManager ?: return
            val devices = try {
                manager.deviceList.values
            } catch (_: Exception) {
                return
            }
            val dev = devices.firstOrNull { it.vendorId == SensorIds.VID } ?: return
            if (SensorIds.classify(dev.productId).isExpert) {
                ui { status.text = SensorIds.unsupported(dev.productId) }
                return
            }
            if (dev.productId != SensorIds.BASIC_PID) {
                ui { status.text = SensorIds.unsupported(dev.productId) }
                return
            }
            if (manager.hasPermission(dev)) {
                startSensor()
                return
            }
            val pending = PendingIntent.getBroadcast(
                this,
                0,
                Intent(ACTION_USB_PERMISSION).setPackage(packageName),
                PendingIntent.FLAG_MUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            manager.requestPermission(dev, pending)
        } catch (e: Exception) {
            StandLog.log("USB-Prüfung: ${e.message ?: e.javaClass.simpleName}")
        }
    }

    private fun startSensor() {
        try {
            val intent = Intent(this, SensorService::class.java)
            if (Build.VERSION.SDK_INT >= 26) {
                startForegroundService(intent)
            } else {
                startService(intent)
            }
        } catch (e: Exception) {
            StandLog.log("Sensordienst: ${e.message ?: e.javaClass.simpleName}")
            ui {
                if (::status.isInitialized) {
                    status.text = "Sensordienst nicht gestartet: ${e.javaClass.simpleName}"
                }
            }
        }
    }

    private fun bindWeb() {
        try {
            web.settings.javaScriptEnabled = true
            web.settings.domStorageEnabled = true
            web.settings.useWideViewPort = true
            web.settings.loadWithOverviewMode = true
            web.setBackgroundColor(0xFF000000.toInt())
            web.webViewClient = object : WebViewClient() {
                override fun onPageStarted(view: WebView?, url: String?, favicon: android.graphics.Bitmap?) {
                    pageFailed = false
                    ui { webError.visibility = View.GONE }
                }

                override fun onPageFinished(view: WebView?, url: String?) {
                    if (!pageFailed) ui { webError.visibility = View.GONE }
                }

                override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                    if (!request.isForMainFrame) return
                    pageFailed = true
                    val host = request.url?.host ?: request.url?.toString() ?: "?"
                    val desc = error.description?.toString().orEmpty().ifBlank { "Code ${error.errorCode}" }
                    ui { showWebError(webErrorLine(host, null, desc)) }
                }

                override fun onReceivedHttpError(
                    view: WebView,
                    request: WebResourceRequest,
                    errorResponse: WebResourceResponse,
                ) {
                    if (!request.isForMainFrame) return
                    val code = errorResponse.statusCode
                    if (code < 400) return
                    pageFailed = true
                    val host = request.url?.host ?: request.url?.toString() ?: "?"
                    ui { showWebError(webErrorLine(host, code, errorResponse.reasonPhrase ?: "")) }
                }
            }
        } catch (t: Throwable) {
            pageFailed = true
            showWebError("WebView nicht nutzbar: ${t.message ?: t.javaClass.simpleName}")
        }
    }

    private fun alive(): Boolean = !isFinishing && !isDestroyed

    private fun ui(block: () -> Unit) {
        if (!alive()) return
        runOnUiThread {
            if (!alive()) return@runOnUiThread
            try {
                block()
            } catch (e: Exception) {
                StandLog.log("UI: ${e.message ?: e.javaClass.simpleName}")
            }
        }
    }

    private fun hideBars() {
        try {
            if (Build.VERSION.SDK_INT >= 30) {
                window.insetsController?.let { c ->
                    c.hide(WindowInsets.Type.statusBars() or WindowInsets.Type.navigationBars())
                    c.systemBarsBehavior = WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                }
            } else {
                @Suppress("DEPRECATION")
                window.decorView.systemUiVisibility = (
                    View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                        or View.SYSTEM_UI_FLAG_FULLSCREEN
                        or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                        or View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                        or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                        or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                    )
            }
        } catch (_: Exception) {
        }
    }

    private fun showBars() {
        try {
            if (Build.VERSION.SDK_INT >= 30) {
                window.insetsController?.show(WindowInsets.Type.statusBars() or WindowInsets.Type.navigationBars())
            } else {
                @Suppress("DEPRECATION")
                window.decorView.systemUiVisibility = View.SYSTEM_UI_FLAG_LAYOUT_STABLE
            }
        } catch (_: Exception) {
        }
    }

    companion object {
        const val ACTION_USB_PERMISSION = "org.meisterschuetzen.stand.USB_PERMISSION"
    }
}

fun findBasic(usb: UsbManager): UsbDevice? {
    return usb.deviceList.values.firstOrNull {
        it.vendorId == SensorIds.VID && it.productId == SensorIds.BASIC_PID
    }
}
