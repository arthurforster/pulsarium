package io.github.arthurforster.pulsarium

import org.json.JSONException
import org.json.JSONObject

/** A connection of the service, without any health data. */
data class Source(val vendor: String, val state: State, val last: Long) {
    enum class State { OK, SYNCING, REFUSED, FAILED }

    /** The brand, or null for what comes from a phone. */
    val brand: String? get() = if (vendor == PHONE) null else vendor.replaceFirstChar { it.uppercaseChar() }

    companion object {
        const val PHONE = "phone"
        const val HUAWEI = "huawei"

        /** Reads the answer of the service. Returns null if it is not valid. */
        fun parse(json: String): List<Source>? = try {
            val list = JSONObject(json).getJSONArray("sources")
            List(list.length()) { i ->
                val source = list.getJSONObject(i)
                val state = State.entries.find { it.name.equals(source.getString("state"), ignoreCase = true) }
                Source(source.getString("vendor"), state ?: State.OK, source.getLong("last"))
            }
        } catch (_: JSONException) {
            null
        }
    }
}
