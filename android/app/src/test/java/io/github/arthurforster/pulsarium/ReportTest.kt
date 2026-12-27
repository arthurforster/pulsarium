package io.github.arthurforster.pulsarium

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ReportTest {
    @Test
    fun leavesOutEverythingPrivate() {
        assertEquals("Open hms://redirect_url?…", Report.clean("Open hms://redirect_url?code=secret&state=1"))
        assertEquals("Failed to launch 'hms://redirect_url?…' because", Report.clean("Failed to launch 'hms://redirect_url?code=secret' because"))
        assertFalse(Report.clean("user jane.doe@example.com failed").contains("jane"))
        assertFalse(Report.clean("ticket 7ST-592088-wadZfWUVBTN5w1elAC5kQSC").contains("wadZ"))
        assertFalse(Report.clean("phone +49 170 1234567").contains("1234567"))
        assertFalse(Report.clean("""{"code":"DQEBAKq3x%2Fabcdef0123456789"}""").contains("abcdef"))
    }

    @Test
    fun keepsWhatHelps() {
        listOf(
            "Service: status 422, Huawei error code 20020001",
            "Console: Uncaught TypeError: x is undefined",
        ).forEach { assertEquals(it, Report.clean(it)) }
    }

    @Test
    fun staysSmall() {
        val report = Report()
        repeat(500) {
            report.add("line $it")
            report.add("line $it")
        }
        val lines = report.toString().lines()
        assertEquals(200, lines.size)
        assertEquals("line 499", lines.last())
        assertTrue(Report.clean("word ".repeat(500)).length <= 301)
    }
}
