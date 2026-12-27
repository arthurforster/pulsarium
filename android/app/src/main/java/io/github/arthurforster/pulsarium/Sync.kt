package io.github.arthurforster.pulsarium

import androidx.health.connect.client.HealthConnectClient
import androidx.health.connect.client.aggregate.AggregateMetric
import androidx.health.connect.client.changes.UpsertionChange
import androidx.health.connect.client.permission.HealthPermission
import androidx.health.connect.client.permission.HealthPermission.Companion.PERMISSION_READ_HEALTH_DATA_HISTORY
import androidx.health.connect.client.records.ExerciseSessionRecord
import androidx.health.connect.client.records.Record
import androidx.health.connect.client.request.AggregateRequest
import androidx.health.connect.client.request.ChangesTokenRequest
import androidx.health.connect.client.request.ReadRecordsRequest
import androidx.health.connect.client.time.TimeRangeFilter
import org.json.JSONObject
import java.time.Clock
import java.time.Instant
import java.time.LocalDate
import kotlin.reflect.KClass

/**
 * Sends what is new in Health Connect. The first time these are the last 30 days,
 * then only changes, also those that a watch delivers late. Everything older
 * follows step by step, the newest first. An interruption only means that something
 * is sent twice, which the service recognizes.
 */
class Sync(
    private val client: HealthConnectClient,
    private val state: State,
    private val clock: Clock,
    private val send: (List<Entry>) -> Unit,
) {
    private val waiting = mutableListOf<Entry>()
    private val changedDays = mutableSetOf<Pair<KClass<out Record>, LocalDate>>()
    private var allowed = emptySet<KClass<out Record>>()
    private var details = emptyMap<String, AggregateMetric<*>>()

    suspend fun run() {
        val granted = client.permissionController.getGrantedPermissions()
        allowed = recordTypes.filterTo(mutableSetOf()) { HealthPermission.getReadPermission(it) in granted }
        if (allowed.isEmpty()) {
            return
        }
        val readable = workoutDetails.filterKeys { HealthPermission.getReadPermission(it) in granted }
        details = readable.values.fold(emptyMap()) { all, fields -> all + fields }
        val history = PERMISSION_READ_HEALTH_DATA_HISTORY in granted
        val permissions = (allowed + readable.keys).mapTo(mutableSetOf()) { HealthPermission.getReadPermission(it) }
        if (history) {
            permissions += PERMISSION_READ_HEALTH_DATA_HISTORY
        }
        val token = state.token
        if (token == null || state.permissions != permissions || !sendChanges(token)) {
            // The token comes first, so that nothing is lost in between.
            val next = client.getChangesToken(ChangesTokenRequest(allowed))
            // Health Connect hides older data without a permission. A day that is only partly visible
            // would get a wrong total.
            val firstDay = LocalDate.now(clock).minusDays(WINDOW_DAYS - 1)
            sendAll(allowed, TimeRangeFilter.after(firstDay.start()), firstDay)
            state.sentFrom = firstDay
            state.permissions = permissions
            state.token = next
        }
        if (history) {
            sendOlder()
        }
    }

    /** Goes back to the first record. The next sync continues if Health Connect limits the access. */
    private suspend fun sendOlder() {
        var end = state.sentFrom ?: return
        val problem = attempt {
            val firstDays = allowed.mapNotNull { type -> firstDay(type, end)?.let { type to it } }
            while (firstDays.any { (_, day) -> day < end }) {
                val start = end.minusDays(WINDOW_DAYS)
                val types = firstDays.filter { (_, day) -> day < end }.map { it.first }
                sendAll(types, TimeRangeFilter.between(start.start(), end.start()), start)
                state.sentFrom = start
                end = start
            }
            state.sentFrom = null
        }
        if (problem != null) {
            waiting.clear()
            changedDays.clear()
            if (problem != Problem.HEALTH_CONNECT) {
                throw UploadException(problem, "older data")
            }
        }
    }

    /** The day of the first record before [end], or null. */
    private suspend fun firstDay(type: KClass<out Record>, end: LocalDate): LocalDate? {
        val first = client.readRecords(ReadRecordsRequest(type, TimeRangeFilter.before(end.start()), pageSize = 1))
        return first.records.firstOrNull()?.begin()?.day()
    }

    private suspend fun sendAll(types: Collection<KClass<out Record>>, range: TimeRangeFilter, firstDay: LocalDate) {
        for (type in types) {
            var page: String? = null
            do {
                val answer = client.readRecords(ReadRecordsRequest(type, range, pageToken = page))
                answer.records.forEach { add(it) }
                page = answer.pageToken
            } while (!page.isNullOrEmpty())
        }
        changedDays.removeAll { (_, day) -> day < firstDay }
        finish()
    }

    /** Returns false if the token is too old. Health Connect keeps changes for 30 days. */
    private suspend fun sendChanges(first: String): Boolean {
        var token = first
        do {
            val answer = client.getChanges(token)
            if (answer.changesTokenExpired) {
                return false
            }
            answer.changes.filterIsInstance<UpsertionChange>().forEach { add(it.record) }
            finish()
            token = answer.nextChangesToken
            state.token = token
        } while (answer.hasMore)
        return true
    }

    private suspend fun add(record: Record) {
        totals.keys.find { it.isInstance(record) }?.let { type ->
            val (start, end) = record.period()
            generateSequence(start.day()) { it.plusDays(1) }.takeWhile { it <= end.day() }
                .forEach { changedDays += type to it }
            return
        }
        val entries = record.entries()
        if (record is ExerciseSessionRecord) {
            addDetails(record, entries.single())
        }
        waiting += entries
        if (waiting.size >= MAX_ENTRIES) {
            flush()
        }
    }

    /** Adds what the app of the watch has measured during a workout. */
    private suspend fun addDetails(workout: ExerciseSessionRecord, entry: Entry) {
        if (details.isEmpty()) {
            return
        }
        val result = client.aggregate(
            AggregateRequest(
                details.values.toSet(),
                TimeRangeFilter.between(workout.startTime, workout.endTime),
                setOf(workout.metadata.dataOrigin),
            ),
        )
        details.forEach { (field, metric) -> result[metric]?.let { entry.json.put(field, number(it)) } }
    }

    private suspend fun finish() {
        // One request per day, because Health Connect limits their number.
        for ((day, types) in changedDays.groupBy({ it.second }, { totals.getValue(it.first) })) {
            val start = day.start()
            val metrics = types.flatMapTo(mutableSetOf()) { it.fields.values }
            val result = client.aggregate(AggregateRequest(metrics, TimeRangeFilter.between(start, day.plusDays(1).start())))
            for (total in types) {
                val values = total.fields.mapNotNull { (field, metric) -> result[metric]?.let { field to number(it) } }
                if (values.isNotEmpty()) {
                    val json = JSONObject().put("start_time", start.toString()).put("day", day.toString())
                    values.forEach { (field, value) -> json.put(field, value) }
                    waiting += Entry(total.kind, json)
                }
            }
        }
        changedDays.clear()
        flush()
    }

    private fun flush() {
        if (waiting.isNotEmpty()) {
            send(waiting)
            waiting.clear()
        }
    }

    private fun Instant.day(): LocalDate = atZone(clock.zone).toLocalDate()

    private fun LocalDate.start(): Instant = atStartOfDay(clock.zone).toInstant()

    private companion object {
        const val WINDOW_DAYS = 30L
        const val MAX_ENTRIES = 5_000 // about 1 MB
    }
}
