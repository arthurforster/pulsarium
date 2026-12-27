package io.github.arthurforster.pulsarium

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class LinkTest {
    private fun parse(query: String) = Link.parse("pulsarium://connect?$query")

    @Test
    fun readsTheLinkOfTheWebInterface() {
        val link = "url=https%3A%2F%2Fhealth.example.com%3A8443%2Fupload&key=a%2Bb"
        val server = Server("https://health.example.com:8443/upload", "a+b")
        assertEquals(Link(server, huawei = false), parse(link))
        assertEquals(Link(server, huawei = true), parse("brand=huawei&$link"))
        assertEquals("health.example.com:8443", server.host)
    }

    @Test
    fun refusesOtherLinks() {
        listOf(
            "url=http%3A%2F%2Fhealth.example.com%2Fupload&key=a", // would send health data in plain text
            "url=https%3A%2F%2Fhealth.example.com%40evil.example%2Fupload&key=a", // shows another name
            "url=https%3A%2F%2F%2Fupload&key=a",
            "url=https%3A%2F%2Fhealth.example.com%2Fupload&key=",
            "url=https%3A%2F%2Fhealth.example.com%2Fupload&key=a%0Ab",
            "url=https%3A%2F%2Fhealth.example.com%2Fupload",
            "key=a", "", "url=%zz&key=a",
        ).forEach { assertNull(it, parse(it)) }
        assertNull(Link.parse("pulsarium://connect"))
    }
}
