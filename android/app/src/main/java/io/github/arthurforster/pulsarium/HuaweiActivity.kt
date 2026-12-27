package io.github.arthurforster.pulsarium

import android.annotation.SuppressLint
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.net.http.SslError
import android.os.Build
import android.os.Bundle
import android.view.View
import android.webkit.ConsoleMessage
import android.webkit.CookieManager
import android.webkit.RenderProcessGoneDetail
import android.webkit.SslErrorHandler
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebStorage
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.FrameLayout
import android.widget.TextView
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.addCallback
import androidx.core.net.toUri
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.util.Locale

/** Logs in at Huawei and hands the login to the service, which then fetches the data itself. */
class HuaweiActivity : ComponentActivity() {
    private val scope = MainScope()
    private val server by lazy { Server(intent.getStringExtra(URL)!!, intent.getStringExtra(KEY)!!) }
    private var report = Report()
    private var page: WebView? = null // only during a login

    override fun onCreate(saved: Bundle?) {
        super.onCreate(saved)
        setContentView(R.layout.huawei)
        findViewById<View>(R.id.root).keepOffBars()
        findViewById<View>(R.id.stop).setOnClickListener { stop() }
        findViewById<View>(R.id.report).setOnClickListener { copyReport() }
        onBackPressedDispatcher.addCallback(this) {
            val page = page
            when {
                page == null -> finish()
                page.canGoBack() -> page.goBack()
                else -> stop()
            }
        }
        show(R.string.huawei_start_title, getString(R.string.huawei_start_text, server.host), R.string.huawei_login, ::logIn)
        findViewById<View>(R.id.report).visibility = View.GONE
    }

    override fun onDestroy() {
        scope.cancel()
        closePage()
        super.onDestroy()
    }

    @SuppressLint("SetJavaScriptEnabled") // The page of Huawei needs it.
    private fun logIn() {
        closePage()
        report = Report()
        report.add("App ${BuildConfig.VERSION_NAME}, Android ${Build.VERSION.RELEASE}, ${Build.MANUFACTURER} ${Build.MODEL}")
        val login = HuaweiLogin()
        val page = try {
            forgetLogin() // Android can have ended the app during the last login.
            WebView(this)
        } catch (e: RuntimeException) { // Android has no better sign that WebView is absent.
            report.add("WebView: $e")
            return fail(getString(R.string.huawei_no_browser))
        }
        this.page = page
        report.add("Browser " + page.settings.userAgentString.replace(Regex(".*(Chrome/[0-9]+).*"), "$1"))
        page.settings.javaScriptEnabled = true
        page.settings.domStorageEnabled = true
        page.settings.allowFileAccess = false
        page.settings.allowContentAccess = false
        CookieManager.getInstance().setAcceptThirdPartyCookies(page, true) // The login spans several hosts.
        page.webViewClient = LoginPage(login)
        page.webChromeClient = object : WebChromeClient() {
            override fun onConsoleMessage(message: ConsoleMessage): Boolean {
                if (message.messageLevel() == ConsoleMessage.MessageLevel.ERROR) {
                    report.add("Console: ${message.message()}")
                }
                return true
            }
        }
        findViewById<FrameLayout>(R.id.page).addView(page)
        findViewById<View>(R.id.home).visibility = View.GONE
        findViewById<View>(R.id.browser).visibility = View.VISIBLE
        page.loadUrl(login.url(Locale.getDefault().toLanguageTag()))
    }

    private inner class LoginPage(private val login: HuaweiLogin) : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            val url = request.url.toString()
            report.add("Open $url")
            login.visited(url)
            caught(view, url)
            return request.url.scheme != "https"
        }

        /** Ends the login if this is the redirect address. */
        private fun caught(view: WebView, url: String) {
            if (HuaweiLogin.isRedirect(url)) {
                view.post { // The page must not be closed while it calls the app.
                    if (view === page) { // It can report the address twice.
                        finishLogin(login, url)
                    }
                }
            }
        }

        override fun onPageStarted(view: WebView, url: String, icon: Bitmap?) {
            login.visited(url)
            findViewById<TextView>(R.id.host).text = url.toUri().host
            report.add("Page $url")
        }

        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            report.add("Error ${error.errorCode} ${error.description} ${request.url}")
            caught(view, request.url.toString()) // A redirect after a form arrives here.
        }

        override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, response: WebResourceResponse) =
            report.add("Status ${response.statusCode} ${request.url}")

        override fun onReceivedSslError(view: WebView, handler: SslErrorHandler, error: SslError) {
            report.add("Certificate error ${error.primaryError} ${error.url}")
            handler.cancel()
        }

        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
            report.add("The browser has crashed")
            closePage()
            fail(getString(R.string.huawei_no_browser))
            return true
        }
    }

    private fun finishLogin(login: HuaweiLogin, url: String) {
        closePage()
        val code = login.code(url)
        report.add("Site ${login.site}, code " + if (code == null) "absent" else "received")
        if (code == null) {
            return fail(getString(R.string.problem_login))
        }
        show(R.string.busy_title, getString(R.string.huawei_busy_text))
        scope.launch {
            try {
                withContext(Dispatchers.IO) { Upload(server).huawei(code, login.site) }
                Settings(this@HuaweiActivity).home = server
                show(R.string.huawei_done_title, getString(R.string.huawei_done_text), R.string.huawei_done, ::showConnections)
                findViewById<View>(R.id.report).visibility = View.GONE
            } catch (e: UploadException) {
                report.add("Service: ${e.message}")
                fail(getString(if (e.problem == Problem.UNREACHABLE) R.string.huawei_unreachable else e.problem.text))
            }
        }
    }

    private fun showConnections() {
        startActivity(Intent(this, MainActivity::class.java))
        finish()
    }

    private fun stop() {
        report.add("Ended by the user")
        closePage()
        show(R.string.huawei_start_title, getString(R.string.huawei_stopped_text), R.string.again, ::logIn)
    }

    private fun fail(reason: String) =
        show(R.string.problem_title, reason + "\n\n" + getString(R.string.huawei_failed_text), R.string.again, ::logIn)

    /** Without an action the screen shows that something is going on. */
    private fun show(title: Int, text: String, name: Int = 0, action: (() -> Unit)? = null) {
        findViewById<TextView>(R.id.title).setText(title)
        findViewById<TextView>(R.id.text).text = text
        findViewById<View>(R.id.progress).visibility = if (action == null) View.VISIBLE else View.GONE
        findViewById<View>(R.id.report).visibility = if (action == null) View.GONE else View.VISIBLE
        val button = findViewById<Button>(R.id.action)
        button.visibility = if (action == null) View.GONE else View.VISIBLE
        if (action != null) {
            button.setText(name)
            button.setOnClickListener { action() }
        }
        findViewById<View>(R.id.browser).visibility = View.GONE
        findViewById<View>(R.id.home).visibility = View.VISIBLE
    }

    /** Removes the page and everything that it has stored. */
    private fun closePage() {
        val old = page ?: return
        page = null
        findViewById<FrameLayout>(R.id.page).removeView(old)
        old.stopLoading()
        old.clearCache(true)
        old.destroy()
        forgetLogin()
    }

    private fun forgetLogin() {
        CookieManager.getInstance().removeAllCookies(null)
        WebStorage.getInstance().deleteAllData()
    }

    private fun copyReport() {
        getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("report", report.toString()))
        Toast.makeText(this, R.string.huawei_report_copied, Toast.LENGTH_LONG).show()
    }

    companion object {
        private const val URL = "url"
        private const val KEY = "key"

        fun intent(context: Context, server: Server): Intent =
            Intent(context, HuaweiActivity::class.java).putExtra(URL, server.url).putExtra(KEY, server.key)
    }
}
