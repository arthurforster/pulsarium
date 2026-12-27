package io.github.arthurforster.pulsarium

import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Rule
import org.junit.Test

class UploadTest {
    @get:Rule
    val web = MockWebServer()
    private val upload by lazy { Upload(Server(web.url("/upload").toString(), "the-key")) }

    @Test
    fun groupsTheEntries() {
        web.enqueue(MockResponse().setResponseCode(204))
        upload.send(listOf("a", "b", "a").mapIndexed { i, kind -> Entry(kind, JSONObject().put("n", i)) })
        val request = web.takeRequest()
        assertEquals("the-key", request.getHeader("X-Api-Key"))
        val body = JSONObject(request.body.readUtf8())
        assertEquals("""[{"n":0},{"n":2}]""", body.getJSONArray("a").toString())
        assertEquals("""[{"n":1}]""", body.getJSONArray("b").toString())
    }

    @Test
    fun handsOverTheLoginAtHuawei() {
        web.enqueue(MockResponse().setResponseCode(204))
        upload.huawei("a+b/c=", "7")
        val request = web.takeRequest()
        assertEquals("/upload/huawei", request.path)
        assertEquals("the-key", request.getHeader("X-Api-Key"))
        val body = JSONObject(request.body.readUtf8())
        assertEquals("a+b/c=", body.getString("code"))
        assertEquals("7", body.getString("site"))

        web.enqueue(MockResponse().setResponseCode(422).setBody("Huawei error code 5"))
        val error = assertThrows(UploadException::class.java) { upload.huawei("x", "") }
        assertEquals(Problem.LOGIN, error.problem)
        assertEquals("status 422, Huawei error code 5", error.message)
    }

    @Test
    fun asksWhatIsConnected() {
        web.enqueue(MockResponse().setBody("""{"sources":[]}"""))
        assertEquals("""{"sources":[]}""", upload.sources())
        val request = web.takeRequest()
        assertEquals("GET /upload HTTP/1.1", request.requestLine)
        assertEquals("the-key", request.getHeader("X-Api-Key"))
    }

    @Test
    fun reportsProblems() {
        for ((status, problem) in listOf(401 to Problem.REFUSED, 500 to Problem.UNREACHABLE, 302 to Problem.UNREACHABLE)) {
            web.enqueue(MockResponse().setResponseCode(status).setHeader("Location", web.url("/other")))
            assertEquals(problem, assertThrows(UploadException::class.java) { upload.test() }.problem)
        }
        assertEquals("the key follows no redirect", 3, web.requestCount)
        web.shutdown()
        assertEquals(Problem.UNREACHABLE, assertThrows(UploadException::class.java) { upload.test() }.problem)
    }
}
