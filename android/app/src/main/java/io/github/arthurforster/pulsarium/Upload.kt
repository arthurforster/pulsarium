package io.github.arthurforster.pulsarium

import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

/** The service did not take the data. */
class UploadException(val problem: Problem, message: String, cause: Throwable? = null) : IOException(message, cause)

/** Sends entries to the service. */
class Upload(private val server: Server) {
    /** Checks address and key without storing anything. */
    fun test() = post(JSONObject().put("test", true))

    fun send(entries: List<Entry>) = post(
        JSONObject(entries.groupBy({ it.kind }, { it.json }).mapValues { JSONArray(it.value) }),
    )

    /** Hands over a login at Huawei. site is empty if it is not known. */
    fun huawei(code: String, site: String) = post(JSONObject().put("code", code).put("site", site), "/huawei")

    /** Returns what is connected with the service, see [Source.parse]. */
    fun sources(): String = request("GET")

    private fun post(body: JSONObject, path: String = "") {
        request("POST", path, body.toString())
    }

    private fun request(method: String, path: String = "", body: String? = null): String {
        val connection = URL(server.url + path).openConnection() as HttpURLConnection
        try {
            connection.connectTimeout = TIMEOUT
            connection.readTimeout = TIMEOUT
            connection.instanceFollowRedirects = false // The key is only for this address.
            connection.requestMethod = method
            connection.setRequestProperty("X-Api-Key", server.key)
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json")
                connection.outputStream.use { it.write(body.toByteArray()) }
            }
            return when (val status = connection.responseCode) {
                HttpURLConnection.HTTP_OK, HttpURLConnection.HTTP_NO_CONTENT -> connection.inputStream.reader().use { it.readText() }
                HttpURLConnection.HTTP_UNAUTHORIZED -> throw UploadException(Problem.REFUSED, "the service refuses the key")
                UNPROCESSABLE -> throw UploadException(Problem.LOGIN, "status $status, " + connection.errorStream?.reader()?.use { it.readText() })
                else -> throw UploadException(Problem.UNREACHABLE, "status $status")
            }
        } catch (e: UploadException) {
            throw e
        } catch (e: IOException) {
            throw UploadException(Problem.UNREACHABLE, "no connection", e)
        } finally {
            connection.disconnect()
        }
    }

    private companion object {
        const val TIMEOUT = 60_000
        const val UNPROCESSABLE = 422
    }
}
