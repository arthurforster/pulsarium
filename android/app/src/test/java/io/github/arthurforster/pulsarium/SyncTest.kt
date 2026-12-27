package io.github.arthurforster.pulsarium

import androidx.health.connect.client.permission.HealthPermission
import androidx.health.connect.client.records.ExerciseSessionRecord
import androidx.health.connect.client.records.HeartRateRecord
import androidx.health.connect.client.records.Record
import androidx.health.connect.client.records.SleepSessionRecord
import androidx.health.connect.client.records.StepsRecord
import androidx.health.connect.client.records.WeightRecord
import androidx.health.connect.client.records.metadata.Device
import androidx.health.connect.client.records.metadata.Metadata
import androidx.health.connect.client.testing.FakeHealthConnectClient
import androidx.health.connect.client.testing.FakePermissionController
import androidx.health.connect.client.testing.stubs.stub
import androidx.health.connect.client.testing.AggregationResult
import androidx.health.connect.client.units.kilograms
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Clock
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset

class SyncTest {
    private class Memory : State {
        override var token: String? = null
        override var permissions = emptySet<String>()
        override var sentFrom: LocalDate? = null
    }

    private val now = Instant.parse("2026-10-26T12:00:00Z") // The day before had 25 hours.
    private val clock = Clock.fixed(now, ZoneId.of("Europe/Berlin"))
    private val access = FakePermissionController(grantAll = false)
    private val client = FakeHealthConnectClient(clock = clock, permissionController = access)
    private val state = Memory()
    private val sent = mutableListOf<Entry>()
    private var failing = false

    private fun allow(vararg types: kotlin.reflect.KClass<out Record>) {
        access.replaceGrantedPermissions(types.map { HealthPermission.getReadPermission(it) }.toSet())
    }

    private fun allowHistory(vararg types: kotlin.reflect.KClass<out Record>) {
        allow(*types)
        access.grantPermission(HealthPermission.PERMISSION_READ_HEALTH_DATA_HISTORY)
    }

    private fun sync(): List<Entry> = runBlocking {
        sent.clear()
        Sync(client, state, clock) { if (failing) throw UploadException(Problem.UNREACHABLE, "test") else sent += it }.run()
        sent.toList()
    }

    /** The fake client returns records in the order of their insertion, the real one by time. */
    private fun insert(vararg records: Record) = runBlocking { client.insertRecords(records.sortedBy { it.begin() }) }

    private fun metadata(id: String) =
        Metadata.autoRecorded(clientRecordId = id, clientRecordVersion = 1, device = Device(Device.TYPE_WATCH, model = "Venu 4"))

    private fun weight(time: Instant, kilograms: Double) =
        WeightRecord(time, null, kilograms.kilograms, metadata("w$time"))

    @Test
    fun sendsEverythingOnceAndThenOnlyChanges() {
        allow(WeightRecord::class)
        insert(weight(now.minusSeconds(3600), 80.5), weight(now.minusSeconds(40 * 86400), 85.0))
        val first = sync().single()
        assertEquals("weight", first.kind)
        assertEquals(80.5, first.json.getDouble("kilograms"), 0.0)
        assertEquals("2026-10-26T11:00:00Z", first.json.getString("time"))
        assertEquals("Venu 4", first.json.getJSONObject("metadata").getJSONObject("device").getString("model"))
        assertTrue(first.json.getJSONObject("metadata").getString("data_origin").isNotEmpty())

        // A scale that was offline for days delivers late.
        insert(weight(now.minusSeconds(5 * 86400), 81.0))
        assertEquals(81.0, sync().single().json.getDouble("kilograms"), 0.0)
        assertEquals(emptyList<Entry>(), sync())
    }

    private fun weights(entries: List<Entry>) = entries.map { it.json.getDouble("kilograms") }

    @Test
    fun goesBackToTheFirstRecord() {
        allowHistory(WeightRecord::class, SleepSessionRecord::class)
        insert(weight(now.minusSeconds(3600), 80.0), weight(now.minusSeconds(40 * 86400), 81.0), weight(now.minusSeconds(900 * 86400L), 90.0))
        assertEquals(listOf(80.0, 81.0, 90.0), weights(sync())) // The newest come first.
        assertEquals(null, state.sentFrom)
        assertEquals(emptyList<Entry>(), sync())
    }

    @Test
    fun fetchesOlderDataWhenItIsAllowedLater() {
        allow(WeightRecord::class)
        insert(weight(now.minusSeconds(60), 80.0), weight(now.minusSeconds(40 * 86400), 81.0))
        assertEquals(listOf(80.0), weights(sync()))
        allowHistory(WeightRecord::class)
        assertEquals(listOf(80.0, 81.0), weights(sync()))
    }

    @Test
    fun continuesWithOlderDataAfterAnInterruption() {
        allowHistory(WeightRecord::class)
        insert(weight(now.minusSeconds(60), 80.0), weight(now.minusSeconds(40 * 86400), 81.0), weight(now.minusSeconds(100 * 86400), 82.0))
        var uploads = 0
        val sync = Sync(client, state, clock) { if (++uploads == 3) throw UploadException(Problem.UNREACHABLE, "test") }
        assertThrows(UploadException::class.java) { runBlocking { sync.run() } }
        assertEquals(listOf(82.0), weights(sync()))
    }

    /** Health Connect limits how much an app may read. The new values must still count as sent. */
    @Test
    fun triesOlderDataAgainLater() {
        allowHistory(WeightRecord::class)
        insert(weight(now.minusSeconds(60), 80.0), weight(now.minusSeconds(40 * 86400), 81.0))
        var limited = true
        val sending = Sync(client, state, clock) { if (it.any { e -> e.json.getDouble("kilograms") == 81.0 } && limited) error("limit") }
        runBlocking { sending.run() }
        limited = false
        assertEquals(listOf(81.0), weights(sync()))
    }

    @Test
    fun repeatsWhatDidNotArrive() {
        allow(WeightRecord::class)
        insert(weight(now.minusSeconds(60), 80.0))
        failing = true
        assertThrows(UploadException::class.java) { sync() }
        failing = false
        assertEquals(1, sync().size)

        insert(weight(now.minusSeconds(30), 79.0))
        failing = true
        assertThrows(UploadException::class.java) { sync() }
        failing = false
        assertEquals(79.0, sync().single().json.getDouble("kilograms"), 0.0)
    }

    @Test
    fun startsAgainAfterALongBreakOrWithNewPermissions() {
        allow(WeightRecord::class)
        insert(weight(now.minusSeconds(60), 80.0))
        sync()
        client.expireToken(state.token!!)
        assertEquals(1, sync().size)
        allow(WeightRecord::class, SleepSessionRecord::class)
        assertEquals(1, sync().size)
        assertEquals(0, sync().size)
    }

    @Test
    fun sendsNothingWithoutPermission() {
        insert(weight(now, 80.0))
        assertEquals(emptyList<Entry>(), sync())
        assertEquals(null, state.token)
    }

    @Test
    fun sendsTotalsOfWholeLocalDays() {
        allow(StepsRecord::class)
        client.overrides.aggregate = stub(default = AggregationResult(metrics = mapOf(StepsRecord.COUNT_TOTAL to 8421L)))
        // From 23:30 to 00:30 at the end of the day with 25 hours.
        insert(
            StepsRecord(Instant.parse("2026-10-25T22:30:00Z"), null, Instant.parse("2026-10-25T23:30:00Z"), null, 50, metadata("a")),
            StepsRecord(Instant.parse("2026-10-25T10:00:00Z"), null, Instant.parse("2026-10-25T10:10:00Z"), null, 60, metadata("b")),
        )
        val entries = sync()
        assertEquals(setOf("2026-10-24T22:00:00Z", "2026-10-25T23:00:00Z"), entries.map { it.json.getString("start_time") }.toSet())
        assertEquals(setOf("2026-10-25", "2026-10-26"), entries.map { it.json.getString("day") }.toSet())
        assertEquals(2, entries.size)
        assertEquals(8421, entries[0].json.getInt("count"))
        assertTrue("a total has no source", entries.none { it.json.has("metadata") })
    }

    @Test
    fun sendsNoTotalIfThereIsNone() {
        allow(StepsRecord::class)
        client.overrides.aggregate = stub(default = AggregationResult())
        insert(StepsRecord(now.minusSeconds(600), null, now, null, 50, metadata("a")))
        assertEquals(emptyList<Entry>(), sync())
    }

    @Test
    fun averagesTheHeartRatePerMinute() {
        allow(HeartRateRecord::class)
        val start = Instant.parse("2026-10-26T08:00:00Z")
        val samples = listOf(0L to 60L, 30L to 70L, 60L to 90L).map { (s, bpm) -> HeartRateRecord.Sample(start.plusSeconds(s), bpm) }
        insert(HeartRateRecord(start, null, start.plusSeconds(61), null, samples, metadata("h")))
        assertEquals(
            listOf("2026-10-26T08:00:00Z" to 65.0, "2026-10-26T08:01:00Z" to 90.0),
            sync().map { it.json.getString("time") to it.json.getDouble("bpm") },
        )
    }

    @Test
    fun sendsSleepAcrossMidnightWithItsZone() {
        allow(SleepSessionRecord::class)
        val start = Instant.parse("2026-10-25T21:00:00Z")
        val end = Instant.parse("2026-10-26T05:00:00Z")
        val stage = SleepSessionRecord.Stage(start, end, SleepSessionRecord.STAGE_TYPE_DEEP)
        insert(SleepSessionRecord(start, null, end, ZoneOffset.ofHours(1), metadata("s"), stages = listOf(stage)))
        val json = sync().single().json
        assertEquals("2026-10-26T05:00:00Z", json.getString("session_end_time"))
        assertEquals(8 * 3600, json.getInt("duration_seconds"))
        assertEquals("5", json.getJSONArray("stages").getJSONObject(0).getString("stage"))
        assertEquals(3600, json.getJSONObject("metadata").getInt("end_zone_offset_seconds"))
    }

    @Test
    fun addsHeartRateToWorkouts() {
        allow(ExerciseSessionRecord::class, HeartRateRecord::class)
        client.overrides.aggregate = stub(default = AggregationResult(metrics = mapOf(HeartRateRecord.BPM_AVG to 140L)))
        val start = now.minusSeconds(3600)
        insert(ExerciseSessionRecord(start, null, now.minusSeconds(60), null, metadata("e"), ExerciseSessionRecord.EXERCISE_TYPE_RUNNING))
        val json = sync().single().json
        assertEquals("56", json.getString("type"))
        assertEquals(140, json.getInt("avg_heart_rate_bpm"))
        assertTrue("not measured", !json.has("max_heart_rate_bpm") && !json.has("distance_meters"))
    }

    @Test
    fun tellsAStopFromAProblem() = runBlocking {
        assertEquals(null, attempt { })
        assertEquals(Problem.REFUSED, attempt { throw UploadException(Problem.REFUSED, "") })
        assertEquals(Problem.HEALTH_CONNECT, attempt { throw SecurityException() })
        // Android stops the job, or the user connects another service.
        assertThrows(CancellationException::class.java) { runBlocking { attempt { throw CancellationException() } } }
        Unit
    }
}
