package io.github.arthurforster.pulsarium

import android.content.Context
import androidx.core.content.edit
import java.net.URI
import java.net.URLDecoder
import java.time.LocalDate

/** Where the data goes. The key can add data but not read any. */
data class Server(val url: String, val key: String) {
    val host: String get() = URI(url).authority

    /** The web interface. */
    val site: String get() = url.removeSuffix("/upload")
}

/** The link of the web interface. For Huawei the app only does the login. */
data class Link(val server: Server, val huawei: Boolean) {
    companion object {
        /** Returns null if the link is not valid. */
        fun parse(link: String): Link? = runCatching {
            val fields = URI(link).rawQuery.split("&").associate {
                it.substringBefore("=") to URLDecoder.decode(it.substringAfter("="), "UTF-8")
            }
            val url = URI(fields.getValue("url"))
            require(url.scheme == "https" && !url.host.isNullOrEmpty() && url.userInfo == null)
            val key = fields.getValue("key")
            require(key.isNotEmpty() && key.all { it in '!'..'~' })
            Link(Server(url.toString(), key), fields["brand"] == "huawei")
        }.getOrNull()
    }
}

/** Why something failed, with the explanation for the user. */
enum class Problem(val text: Int) {
    REFUSED(R.string.problem_refused),
    UNREACHABLE(R.string.problem_unreachable),
    HEALTH_CONNECT(R.string.problem_health_connect),
    LOGIN(R.string.problem_login),
}

/** What a sync has to remember. */
interface State {
    /** Position in the changes of Health Connect, null before the first sync. */
    var token: String?

    /** The permissions that the token stands for. */
    var permissions: Set<String>

    /** The day from which on everything was sent, null if nothing older is missing. */
    var sentFrom: LocalDate?
}

class Settings(context: Context) : State {
    private val store = context.getSharedPreferences("settings", Context.MODE_PRIVATE)

    /** A new server gets everything from the start. */
    var server: Server?
        get() = store.getString("url", null)?.let { Server(it, store.getString("key", "")!!) }
        set(value) = store.edit {
            clear()
            value?.let { putString("url", it.url).putString("key", it.key) }
        }

    /** The service whose connections the app shows. Without Health Connect there is no [server]. */
    var home: Server?
        get() = store.getString("home_url", null)?.let { Server(it, store.getString("home_key", "")!!) } ?: server
        set(value) = store.edit {
            putString("home_url", value?.url).putString("home_key", value?.key)
            remove("sources")
        }

    /** The last answer of the service, so that the screen is never empty. */
    var sources: String?
        get() = store.getString("sources", null)
        set(value) = store.edit { putString("sources", value) }

    override var token: String?
        get() = store.getString("token", null)
        set(value) = store.edit { putString("token", value) }

    override var permissions: Set<String>
        get() = store.getStringSet("permissions", null).orEmpty()
        set(value) = store.edit { putStringSet("permissions", value) }

    override var sentFrom: LocalDate?
        get() = store.getString("sent_from", null)?.let(LocalDate::parse)
        set(value) = store.edit { putString("sent_from", value?.toString()) }

    /** Unix time in milliseconds, 0 if there was none. */
    var lastSync: Long
        get() = store.getLong("last_sync", 0)
        set(value) = store.edit { putLong("last_sync", value) }

    var problem: Problem?
        get() = Problem.entries.find { it.name == store.getString("problem", null) }
        set(value) = store.edit { putString("problem", value?.name) }
}
