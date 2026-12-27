@file:OptIn(ExperimentalMindfulnessSessionApi::class)

package io.github.arthurforster.pulsarium

import androidx.health.connect.client.aggregate.AggregateMetric
import androidx.health.connect.client.feature.ExperimentalMindfulnessSessionApi
import androidx.health.connect.client.records.ActiveCaloriesBurnedRecord
import androidx.health.connect.client.records.BasalMetabolicRateRecord
import androidx.health.connect.client.records.BloodGlucoseRecord
import androidx.health.connect.client.records.BloodPressureRecord
import androidx.health.connect.client.records.BodyFatRecord
import androidx.health.connect.client.records.BodyTemperatureRecord
import androidx.health.connect.client.records.BodyWaterMassRecord
import androidx.health.connect.client.records.BoneMassRecord
import androidx.health.connect.client.records.CyclingPedalingCadenceRecord
import androidx.health.connect.client.records.DistanceRecord
import androidx.health.connect.client.records.ElevationGainedRecord
import androidx.health.connect.client.records.ExerciseSessionRecord
import androidx.health.connect.client.records.FloorsClimbedRecord
import androidx.health.connect.client.records.HeartRateRecord
import androidx.health.connect.client.records.HeartRateVariabilityRmssdRecord
import androidx.health.connect.client.records.HeightRecord
import androidx.health.connect.client.records.HydrationRecord
import androidx.health.connect.client.records.LeanBodyMassRecord
import androidx.health.connect.client.records.MindfulnessSessionRecord
import androidx.health.connect.client.records.NutritionRecord
import androidx.health.connect.client.records.OxygenSaturationRecord
import androidx.health.connect.client.records.PowerRecord
import androidx.health.connect.client.records.Record
import androidx.health.connect.client.records.RespiratoryRateRecord
import androidx.health.connect.client.records.RestingHeartRateRecord
import androidx.health.connect.client.records.SkinTemperatureRecord
import androidx.health.connect.client.records.SleepSessionRecord
import androidx.health.connect.client.records.SpeedRecord
import androidx.health.connect.client.records.StepsCadenceRecord
import androidx.health.connect.client.records.StepsRecord
import androidx.health.connect.client.records.TotalCaloriesBurnedRecord
import androidx.health.connect.client.records.Vo2MaxRecord
import androidx.health.connect.client.records.WeightRecord
import androidx.health.connect.client.records.WheelchairPushesRecord
import androidx.health.connect.client.units.Energy
import androidx.health.connect.client.units.Length
import androidx.health.connect.client.units.Mass
import androidx.health.connect.client.units.Power
import androidx.health.connect.client.units.Velocity
import androidx.health.connect.client.units.Volume
import org.json.JSONArray
import org.json.JSONObject
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import java.time.temporal.ChronoUnit
import kotlin.reflect.KClass

/** One entry of an upload. The service expects the format of the app HC Webhook. */
data class Entry(val kind: String, val json: JSONObject)

/** Kinds of which only the total of a day matters. Health Connect counts steps of phone and watch once. */
class Total(val kind: String, vararg fields: Pair<String, AggregateMetric<*>>) {
    val fields = fields.toMap()
}

val totals: Map<KClass<out Record>, Total> = mapOf(
    StepsRecord::class to Total("steps", "count" to StepsRecord.COUNT_TOTAL),
    DistanceRecord::class to Total("distance", "meters" to DistanceRecord.DISTANCE_TOTAL),
    ActiveCaloriesBurnedRecord::class to
        Total("active_calories", "calories" to ActiveCaloriesBurnedRecord.ACTIVE_CALORIES_TOTAL),
    TotalCaloriesBurnedRecord::class to Total("total_calories", "calories" to TotalCaloriesBurnedRecord.ENERGY_TOTAL),
    FloorsClimbedRecord::class to Total("floors", "floors" to FloorsClimbedRecord.FLOORS_CLIMBED_TOTAL),
    ElevationGainedRecord::class to Total("elevation_gained", "meters" to ElevationGainedRecord.ELEVATION_GAINED_TOTAL),
    WheelchairPushesRecord::class to Total("wheelchair_pushes", "count" to WheelchairPushesRecord.COUNT_TOTAL),
    HydrationRecord::class to Total("hydration", "liters" to HydrationRecord.VOLUME_TOTAL),
    // Not "nutrition", which are the single meals of HC Webhook.
    NutritionRecord::class to Total(
        "nutrition_total",
        "calories" to NutritionRecord.ENERGY_TOTAL,
        "protein_grams" to NutritionRecord.PROTEIN_TOTAL,
        "carbs_grams" to NutritionRecord.TOTAL_CARBOHYDRATE_TOTAL,
        "fat_grams" to NutritionRecord.TOTAL_FAT_TOTAL,
        "sugar_grams" to NutritionRecord.SUGAR_TOTAL,
        "dietary_fiber_grams" to NutritionRecord.DIETARY_FIBER_TOTAL,
        "sodium_grams" to NutritionRecord.SODIUM_TOTAL,
    ),
)

/** What a workout gets from other records of its time. */
val workoutDetails: Map<KClass<out Record>, Map<String, AggregateMetric<*>>> = mapOf(
    DistanceRecord::class to mapOf("distance_meters" to DistanceRecord.DISTANCE_TOTAL),
    HeartRateRecord::class to
        mapOf("avg_heart_rate_bpm" to HeartRateRecord.BPM_AVG, "max_heart_rate_bpm" to HeartRateRecord.BPM_MAX),
    ActiveCaloriesBurnedRecord::class to mapOf("active_calories" to ActiveCaloriesBurnedRecord.ACTIVE_CALORIES_TOTAL),
    StepsRecord::class to mapOf("steps" to StepsRecord.COUNT_TOTAL),
    ElevationGainedRecord::class to mapOf("elevation_meters" to ElevationGainedRecord.ELEVATION_GAINED_TOTAL),
    SpeedRecord::class to mapOf("max_speed_mps" to SpeedRecord.SPEED_MAX),
    PowerRecord::class to mapOf("avg_power_watts" to PowerRecord.POWER_AVG, "max_power_watts" to PowerRecord.POWER_MAX),
    StepsCadenceRecord::class to
        mapOf("avg_cadence_spm" to StepsCadenceRecord.RATE_AVG, "max_cadence_spm" to StepsCadenceRecord.RATE_MAX),
    CyclingPedalingCadenceRecord::class to
        mapOf("avg_cadence_rpm" to CyclingPedalingCadenceRecord.RPM_AVG, "max_cadence_rpm" to CyclingPedalingCadenceRecord.RPM_MAX),
)

/** All kinds of records that the app sends. */
val recordTypes: Set<KClass<out Record>> = totals.keys + setOf(
    BasalMetabolicRateRecord::class, BloodGlucoseRecord::class, BloodPressureRecord::class, BodyFatRecord::class,
    BodyTemperatureRecord::class, BodyWaterMassRecord::class, BoneMassRecord::class, ExerciseSessionRecord::class,
    HeartRateRecord::class, HeartRateVariabilityRmssdRecord::class, HeightRecord::class, LeanBodyMassRecord::class,
    MindfulnessSessionRecord::class, // Android 14 and later cannot add them up.
    OxygenSaturationRecord::class, RespiratoryRateRecord::class, RestingHeartRateRecord::class,
    SkinTemperatureRecord::class, SleepSessionRecord::class, Vo2MaxRecord::class, WeightRecord::class,
)

/** Converts an aggregated value to the unit of the service. */
fun number(value: Any): Number = when (value) {
    is Length -> value.inMeters
    is Energy -> value.inKilocalories
    is Mass -> value.inGrams
    is Volume -> value.inLiters
    is Power -> value.inWatts
    is Velocity -> value.inMetersPerSecond
    else -> value as Number
}

/** The time of a record of [totals]. */
fun Record.period(): Pair<Instant, Instant> = when (this) {
    is StepsRecord -> startTime to endTime
    is DistanceRecord -> startTime to endTime
    is ActiveCaloriesBurnedRecord -> startTime to endTime
    is TotalCaloriesBurnedRecord -> startTime to endTime
    is FloorsClimbedRecord -> startTime to endTime
    is ElevationGainedRecord -> startTime to endTime
    is WheelchairPushesRecord -> startTime to endTime
    is HydrationRecord -> startTime to endTime
    is NutritionRecord -> startTime to endTime
    else -> throw IllegalArgumentException("no total")
}

/** When a record begins. */
fun Record.begin(): Instant = when (this) {
    is HeartRateRecord -> startTime
    is SkinTemperatureRecord -> startTime
    is MindfulnessSessionRecord -> startTime
    is SleepSessionRecord -> startTime
    is ExerciseSessionRecord -> startTime
    else -> if (totals.keys.any { it.isInstance(this) }) {
        period().first
    } else {
        Instant.parse(entries().single().json.getString("time")) // All others are single values.
    }
}

/** Converts a record. Workouts lack what [Sync] adds, and totals have no entries. */
fun Record.entries(): List<Entry> = when (this) {
    is HeartRateRecord -> samples.groupBy { it.time.truncatedTo(ChronoUnit.MINUTES) }.map { (minute, values) ->
        entry("heart_rate", minute, "bpm" to values.map { it.beatsPerMinute }.average())
    }
    is SkinTemperatureRecord -> deltas.map {
        entry("skin_temperature", it.time, "delta_celsius" to it.delta.inCelsius)
    }
    is RestingHeartRateRecord -> listOf(entry("resting_heart_rate", time, "bpm" to beatsPerMinute))
    is HeartRateVariabilityRmssdRecord ->
        listOf(entry("heart_rate_variability", time, "rmssd_millis" to heartRateVariabilityMillis))
    is OxygenSaturationRecord -> listOf(entry("oxygen_saturation", time, "percentage" to percentage.value))
    is RespiratoryRateRecord -> listOf(entry("respiratory_rate", time, "rate" to rate))
    is BodyTemperatureRecord -> listOf(entry("body_temperature", time, "celsius" to temperature.inCelsius))
    is BloodPressureRecord -> listOf(
        entry("blood_pressure", time,
            "systolic" to systolic.inMillimetersOfMercury, "diastolic" to diastolic.inMillimetersOfMercury),
    )
    is BloodGlucoseRecord -> listOf(entry("blood_glucose", time, "mmol_per_liter" to level.inMillimolesPerLiter))
    is WeightRecord -> listOf(entry("weight", time, "kilograms" to weight.inKilograms))
    is HeightRecord -> listOf(entry("height", time, "meters" to height.inMeters))
    is BodyFatRecord -> listOf(entry("body_fat", time, "percentage" to percentage.value))
    is BodyWaterMassRecord -> listOf(entry("body_water_mass", time, "kilograms" to mass.inKilograms))
    is BoneMassRecord -> listOf(entry("bone_mass", time, "kilograms" to mass.inKilograms))
    is LeanBodyMassRecord -> listOf(entry("lean_body_mass", time, "kilograms" to mass.inKilograms))
    is BasalMetabolicRateRecord -> listOf(entry("basal_metabolic_rate", time, "watts" to basalMetabolicRate.inWatts))
    is Vo2MaxRecord -> listOf(entry("vo2_max", time, "ml_per_kg_per_min" to vo2MillilitersPerMinuteKilogram))
    is MindfulnessSessionRecord -> listOf(
        Entry("mindfulness", JSONObject()
            .put("start_time", startTime.toString())
            .put("duration_seconds", Duration.between(startTime, endTime).seconds)
            .put("metadata", origin())),
    )
    is SleepSessionRecord -> listOf(
        Entry("sleep", JSONObject()
            .put("session_end_time", endTime.toString())
            .put("duration_seconds", Duration.between(startTime, endTime).seconds)
            .put("stages", JSONArray(stages.map {
                JSONObject().put("stage", it.stage.toString())
                    .put("start_time", it.startTime.toString()).put("end_time", it.endTime.toString())
            }))
            .put("metadata", origin(end = endZoneOffset))),
    )
    is ExerciseSessionRecord -> listOf(
        Entry("exercise", JSONObject()
            .put("type", exerciseType.toString())
            .put("start_time", startTime.toString()).put("end_time", endTime.toString())
            .put("duration_seconds", Duration.between(startTime, endTime).seconds)
            .put("metadata", origin(start = startZoneOffset))),
    )
    else -> emptyList()
}

private fun Record.entry(kind: String, time: Instant, vararg values: Pair<String, Number>): Entry {
    val json = JSONObject().put("time", time.toString()).put("metadata", origin())
    values.forEach { (name, value) -> json.put(name, value) }
    return Entry(kind, json)
}

/** Says where a record comes from. */
private fun Record.origin(start: ZoneOffset? = null, end: ZoneOffset? = null) = JSONObject()
    .put("data_origin", metadata.dataOrigin.packageName)
    .put("last_modified_time", metadata.lastModifiedTime.toString())
    .putOpt("start_zone_offset_seconds", start?.totalSeconds)
    .putOpt("end_zone_offset_seconds", end?.totalSeconds)
    .putOpt("device", metadata.device?.model?.let { JSONObject().put("model", it) })
