package io.github.arthurforster.pulsarium

import java.net.URI
import java.net.URLDecoder
import java.net.URLEncoder
import java.security.SecureRandom

/**
 * One login on the page of Huawei. It is the login of the app Huawei Health, whose only
 * redirect address is one that no browser can open. This app catches it instead.
 */
class HuaweiLogin(private val state: String = SecureRandom().nextLong().toULong().toString(16)) {
    /** Data center of the account, or empty as long as no address has shown it. */
    var site = ""
        private set

    fun url(language: String) = "https://oauth-login.cloud.huawei.com/oauth2/v3/authorize?" + listOf(
        "client_id" to "10414141",
        "response_type" to "code",
        "access_type" to "offline",
        "display" to "touch",
        "prompt" to "consent",
        "scope" to SCOPES.joinToString(" "),
        "redirect_uri" to REDIRECT,
        "state" to state,
        "lang" to language,
    ).joinToString("&") { (name, value) -> name + "=" + URLEncoder.encode(value, "UTF-8") }

    /** Remembers the site of the account, which the addresses of the login contain. */
    fun visited(url: String) {
        parameter(url, "siteID")?.takeIf { it in SITES }?.let { site = it }
    }

    /** Returns the code of the redirect address, or null if the login was refused. */
    fun code(url: String): String? = when {
        !isRedirect(url) || parameter(url, "state") != state -> null
        else -> parameter(url, "code")?.ifEmpty { null }
    }

    companion object {
        private const val REDIRECT = "hms://redirect_url"

        // The page only knows these. The session can also read sleep, heart rate and stress.
        private val SCOPES = listOf(
            "https://www.huawei.com/auth/account/base.profile",
            "https://www.huawei.com/healthkit/step.both",
            "https://www.huawei.com/healthkit/activityrecord.both",
        )
        private val SITES = setOf("1", "5", "7", "8")

        fun isRedirect(url: String) = url.startsWith(REDIRECT)

        private fun parameter(url: String, name: String): String? = runCatching {
            URI(url).rawQuery.split("&").first { it.startsWith("$name=") }
                .let { URLDecoder.decode(it.substringAfter("="), "UTF-8") }
        }.getOrNull()
    }
}
