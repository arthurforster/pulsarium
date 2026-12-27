@file:OptIn(ExperimentalMindfulnessSessionApi::class)

package io.github.arthurforster.pulsarium

import android.content.ActivityNotFoundException
import android.content.Intent
import android.os.Bundle
import android.text.format.DateUtils
import android.view.View
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.core.net.toUri
import androidx.health.connect.client.HealthConnectClient
import androidx.health.connect.client.HealthConnectFeatures
import androidx.health.connect.client.PermissionController
import androidx.health.connect.client.feature.ExperimentalMindfulnessSessionApi
import androidx.health.connect.client.permission.HealthPermission
import androidx.health.connect.client.permission.HealthPermission.Companion.PERMISSION_READ_HEALTH_DATA_HISTORY
import androidx.health.connect.client.permission.HealthPermission.Companion.PERMISSION_READ_HEALTH_DATA_IN_BACKGROUND
import androidx.health.connect.client.records.MindfulnessSessionRecord
import androidx.health.connect.client.records.SkinTemperatureRecord
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Connects the phone with the service and shows whether it works. */
class MainActivity : ComponentActivity() {
    private val scope = MainScope()
    private val settings by lazy { Settings(this) }
    private var work: Job? = null

    /** Server of a link that the user has not confirmed yet. */
    private var asked: Server? = null
    private var denied = false

    /** The user has just opened the screen or connected a service. */
    private var fresh = false

    private val permissions = registerForActivityResult(PermissionController.createRequestPermissionResultContract()) {
        denied = it.isEmpty() // Android does not ask again after two refusals.
        if (!denied) {
            sync()
        }
    }

    override fun onCreate(saved: Bundle?) {
        super.onCreate(saved)
        setContentView(R.layout.main)
        findViewById<View>(R.id.root).keepOffBars()
        if (saved == null) {
            read(intent)
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        read(intent)
    }

    override fun onResume() {
        super.onResume()
        fresh = true
        if (work?.isActive != true) {
            work = scope.launch { showState() }
        }
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    private fun read(intent: Intent) {
        val link = intent.data ?: return
        val parsed = Link.parse(link.toString())
        when {
            parsed == null -> work = scope.launch { show(R.string.link_title, getString(R.string.link_text, getString(R.string.app_name))) }
            parsed.huawei -> { // Its screen asks for the confirmation itself.
                startActivity(HuaweiActivity.intent(this, parsed.server))
                finish()
            }
            else -> asked = parsed.server
        }
    }

    private suspend fun showState() {
        val new = asked
        when {
            // Another app or website can open such a link. It must not redirect the data by itself.
            new != null -> show(
                R.string.ask_title, getString(R.string.ask_text, new.host),
                R.string.connect to { connect(new) },
                R.string.cancel to { asked = null; refresh() },
            )
            settings.home == null -> show(R.string.start_title, getString(R.string.start_text, getString(R.string.app_name)))
            settings.server == null -> showHome()
            else -> showConnection()
        }
    }

    /** Shows what the service fetches itself, for example from Huawei. */
    private suspend fun showHome() {
        val home = settings.home!!
        fun draw(problem: Problem? = null) {
            val sources = settings.sources?.let(Source::parse)
            val (title, text) = when {
                problem == Problem.UNREACHABLE -> R.string.problem_title to getString(R.string.home_unreachable, home.host)
                problem != null -> R.string.problem_title to getString(problem.text)
                sources?.isEmpty() == true ->
                    R.string.nothing_title to getString(R.string.start_text, getString(R.string.app_name))
                else -> R.string.connected_title to getString(R.string.home_text, home.host)
            }
            val expired = sources.orEmpty().any { it.vendor == Source.HUAWEI && it.state == Source.State.REFUSED }
            val logIn = R.string.huawei_login to { startActivity(HuaweiActivity.intent(this, home)) }
            show(
                title, text,
                logIn.takeIf { expired }, R.string.open_site to { open(Intent(Intent.ACTION_VIEW, home.site.toUri())) },
                R.string.forget to { disconnect() },
            )
            showSources(sources.orEmpty())
        }
        draw()
        draw(loadSources(home))
    }

    /** Asks the service what is connected. Returns why that failed, or null. */
    private suspend fun loadSources(home: Server): Problem? = try {
        val answer = withContext(Dispatchers.IO) { Upload(home).sources() }
        if (Source.parse(answer) == null) {
            Problem.UNREACHABLE
        } else {
            settings.sources = answer
            null
        }
    } catch (e: UploadException) {
        e.problem
    }

    private fun showSources(sources: List<Source>) {
        val list = findViewById<LinearLayout>(R.id.sources)
        list.removeAllViews()
        for (source in sources) {
            val row = layoutInflater.inflate(R.layout.source, list, false)
            row.findViewById<TextView>(R.id.name).text = source.brand ?: getString(R.string.health_connect)
            row.findViewById<TextView>(R.id.detail).text = when {
                source.state == Source.State.REFUSED -> getString(R.string.source_refused)
                source.state == Source.State.FAILED -> getString(R.string.source_failed)
                source.state == Source.State.SYNCING -> getString(R.string.source_syncing)
                source.last == 0L -> getString(R.string.source_empty)
                else -> getString(
                    R.string.last_sync,
                    DateUtils.formatDateTime(this, source.last * 1000, DateUtils.FORMAT_SHOW_TIME or DateUtils.FORMAT_SHOW_DATE),
                )
            }
            if (source.state == Source.State.REFUSED || source.state == Source.State.FAILED) {
                row.findViewById<View>(R.id.dot).background.mutate().setTint(getColor(R.color.pulse))
            }
            list.addView(row)
        }
    }

    private suspend fun showConnection() {
        when (HealthConnectClient.getSdkStatus(this)) {
            HealthConnectClient.SDK_AVAILABLE -> Unit
            HealthConnectClient.SDK_UNAVAILABLE_PROVIDER_UPDATE_REQUIRED -> return show(
                R.string.install_title, getString(R.string.install_text),
                R.string.install to { openStore() }, R.string.disconnect to { disconnect() },
            )
            else -> return show(
                R.string.unavailable_title, getString(R.string.unavailable_text), null, R.string.disconnect to { disconnect() },
            )
        }
        val client = HealthConnectClient.getOrCreate(this)
        val granted = client.permissionController.getGrantedPermissions()
        val background = PERMISSION_READ_HEALTH_DATA_IN_BACKGROUND in granted
        if ((granted - extras.keys).isEmpty()) {
            val request = if (denied) this::openHealthConnect else { -> permissions.launch(wanted(client)) }
            return show(
                R.string.access_title, getString(if (denied) R.string.denied_text else R.string.access_text),
                R.string.allow to request, R.string.disconnect to { disconnect() },
            )
        }
        SyncJob.schedule(this, background)
        if (fresh && (settings.lastSync == 0L || !background)) {
            return sync()
        }
        val problem = settings.problem?.text
        val text = listOfNotNull(
            problem?.let(::getString),
            getString(R.string.connected_text, settings.server!!.host),
            getString(if (background) R.string.background_on else R.string.background_off),
        )
        show(
            if (problem == null) R.string.connected_title else R.string.problem_title, text.joinToString("\n\n"),
            R.string.send to { sync() }, R.string.disconnect to { disconnect() }, R.string.change_access to { openHealthConnect() },
        )
        // The app knows best when this phone was checked. The service only knows when it got something.
        val phone = Source(Source.PHONE, if (problem == null) Source.State.OK else Source.State.FAILED, settings.lastSync / 1000)
        fun draw() = showSources(listOf(phone) + settings.sources?.let(Source::parse).orEmpty().filter { it.brand != null })
        draw()
        if (loadSources(settings.home!!) == null) {
            draw()
        }
    }

    private fun wanted(client: HealthConnectClient): Set<String> {
        val available = { feature: Int -> client.features.getFeatureStatus(feature) == HealthConnectFeatures.FEATURE_STATUS_AVAILABLE }
        val types = (recordTypes + workoutDetails.keys).filter { type -> newerTypes[type]?.let(available) ?: true }
        return types.map { HealthPermission.getReadPermission(it) }.toSet() + extras.filterValues(available).keys
    }

    private fun connect(server: Server): Unit = busy {
        try {
            withContext(Dispatchers.IO) { Upload(server).test() }
        } catch (e: UploadException) {
            return@busy show(
                R.string.problem_title, getString(e.problem.text),
                R.string.again to { connect(server) }, R.string.cancel to { asked = null; refresh() },
            )
        }
        SyncJob.connect(applicationContext, server)
        asked = null
        fresh = true
        showState()
    }

    private fun sync(): Unit = busy {
        fresh = false
        SyncJob.syncNow(applicationContext)
        showState()
    }

    private fun disconnect(): Unit = busy {
        SyncJob.schedule(this, false)
        SyncJob.connect(applicationContext, null)
        showState()
    }

    private fun refresh() {
        work = scope.launch { showState() }
    }

    private fun busy(action: suspend () -> Unit) {
        work?.cancel()
        work = scope.launch {
            show(R.string.busy_title, getString(R.string.busy_text))
            findViewById<View>(R.id.progress).visibility = View.VISIBLE
            action()
        }
    }

    private fun openHealthConnect() = open(HealthConnectClient.getHealthConnectManageDataIntent(this))

    private fun openStore() = open(Intent(Intent.ACTION_VIEW, "market://details?id=com.google.android.apps.healthdata".toUri()))

    private fun open(intent: Intent) {
        try {
            startActivity(intent)
        } catch (_: ActivityNotFoundException) {
            show(R.string.unavailable_title, getString(R.string.unavailable_text))
        }
    }

    private fun show(title: Int, text: String, vararg actions: Pair<Int, () -> Unit>?) {
        findViewById<TextView>(R.id.title).setText(title)
        findViewById<TextView>(R.id.text).text = text
        findViewById<View>(R.id.progress).visibility = View.GONE
        showSources(emptyList())
        listOf(R.id.first, R.id.second, R.id.third).forEachIndexed { i, id ->
            val button = findViewById<Button>(id)
            val action = actions.getOrNull(i)
            button.visibility = if (action == null) View.GONE else View.VISIBLE
            if (action != null) {
                button.setText(action.first)
                button.setOnClickListener { action.second() }
            }
        }
    }

    private companion object {
        /** Kinds of records that not every phone knows, with the feature they need. */
        val newerTypes = mapOf(
            MindfulnessSessionRecord::class to HealthConnectFeatures.FEATURE_MINDFULNESS_SESSION,
            SkinTemperatureRecord::class to HealthConnectFeatures.FEATURE_SKIN_TEMPERATURE,
        )

        /** Permissions that improve the sync, but give access to no data, with the feature they need. */
        val extras = mapOf(
            PERMISSION_READ_HEALTH_DATA_IN_BACKGROUND to HealthConnectFeatures.FEATURE_READ_HEALTH_DATA_IN_BACKGROUND,
            PERMISSION_READ_HEALTH_DATA_HISTORY to HealthConnectFeatures.FEATURE_READ_HEALTH_DATA_HISTORY,
        )
    }
}
