package io.github.arthurforster.pulsarium

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HuaweiLoginTest {
    private val login = HuaweiLogin("abc")

    @Test
    fun opensThePageOfHuawei() {
        val url = login.url("de-DE")
        assertTrue(url, url.startsWith("https://oauth-login.cloud.huawei.com/oauth2/v3/authorize?client_id=10414141&"))
        assertTrue(url, url.contains("&redirect_uri=hms%3A%2F%2Fredirect_url&state=abc&lang=de-DE"))
    }

    @Test
    fun takesTheCodeUnchanged() {
        assertEquals("a+b/c=", login.code("hms://redirect_url?code=a%2Bb%2Fc%3D&state=abc"))
        assertEquals("x", login.code("hms://redirect_url/?state=abc&code=x"))
    }

    @Test
    fun refusesOtherAnswers() {
        listOf(
            "hms://redirect_url?code=x&state=other",
            "hms://redirect_url?code=x",
            "hms://redirect_url?error=access_denied&state=abc",
            "hms://redirect_url?code=&state=abc",
            "hms://redirect_url?code=%zz&state=abc",
            "hms://redirect_url",
            "https://example.com/?code=x&state=abc",
        ).forEach { assertNull(it, login.code(it)) }
    }

    @Test
    fun findsTheSiteOfTheAccount() {
        assertEquals("", login.site)
        login.visited("https://oauth-login5.cloud.huawei.com/loginCallback?a=1&siteID=5")
        assertEquals("5", login.site)
        login.visited("https://oauth-login5.cloud.huawei.com/next?siteID=99")
        login.visited("https://oauth-login5.cloud.huawei.com/next")
        login.visited("not an address?siteID=1")
        assertEquals("5", login.site)
    }
}
