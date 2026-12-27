// Package phone receives health data from an app on the phone. The app reads it
// from Health Connect, where nearly every health device stores its data.
// The format is that of HC Webhook, https://github.com/mcnaveen/health-connect-webhook.
package phone

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/store"
)

const (
	maxSession = 2 * 24 * time.Hour // longer sessions are errors
	maxZoneGap = 27 * time.Hour     // more than between any two time zones
	oldest     = 1e9                // Unix time, 2001
	newest     = 1e10               // Unix time, 2286
)

// kcalPerWatt converts the power of Health Connect into kilocalories per day.
const kcalPerWatt = 86400 / 4184.0

// value says where a field of a record is stored.
type value struct {
	field, metric string
	zeroIsValue   bool    // otherwise 0 means "not measured"
	optional      bool    // the record is readable without it
	factor        float64 // to convert the unit, 0 keeps the value
}

// metrics lists the kinds of simple records. They share the names of the metrics
// with the data of the Xiaomi cloud, so that all tools work for both.
var metrics = map[string][]value{
	"steps":             {{field: "count", metric: "steps.steps", zeroIsValue: true}},
	"distance":          {{field: "meters", metric: "steps.distance", zeroIsValue: true}},
	"active_calories":   {{field: "calories", metric: "calories.calories", zeroIsValue: true}},
	"total_calories":    {{field: "calories", metric: "calories.total_calories", zeroIsValue: true}},
	"floors":            {{field: "floors", metric: "floors.floors", zeroIsValue: true}},
	"elevation_gained":  {{field: "meters", metric: "elevation.gained", zeroIsValue: true}},
	"wheelchair_pushes": {{field: "count", metric: "wheelchair.pushes", zeroIsValue: true}},
	"mindfulness":       {{field: "duration_seconds", metric: "mindfulness.duration_s"}},
	"hydration":         {{field: "liters", metric: "hydration.liters"}},
	// The single meals of HC Webhook have another name. Several can have the
	// same time, so that they would replace each other.
	"nutrition_total": {
		{field: "calories", metric: "nutrition.kcal", zeroIsValue: true, optional: true},
		{field: "protein_grams", metric: "nutrition.protein_g", zeroIsValue: true, optional: true},
		{field: "carbs_grams", metric: "nutrition.carbs_g", zeroIsValue: true, optional: true},
		{field: "fat_grams", metric: "nutrition.fat_g", zeroIsValue: true, optional: true},
		{field: "sugar_grams", metric: "nutrition.sugar_g", zeroIsValue: true, optional: true},
		{field: "dietary_fiber_grams", metric: "nutrition.fiber_g", zeroIsValue: true, optional: true},
		{field: "sodium_grams", metric: "nutrition.sodium_g", zeroIsValue: true, optional: true},
	},
	"heart_rate":             {{field: "bpm", metric: "heart_rate.bpm"}},
	"resting_heart_rate":     {{field: "bpm", metric: "resting_heart_rate.bpm"}},
	"heart_rate_variability": {{field: "rmssd_millis", metric: "hrv.rmssd"}},
	"oxygen_saturation":      {{field: "percentage", metric: "spo2.spo2"}},
	"respiratory_rate":       {{field: "rate", metric: "respiratory_rate.rate"}},
	"skin_temperature":       {{field: "delta_celsius", metric: "skin_temperature.delta", zeroIsValue: true}},
	"body_temperature":       {{field: "celsius", metric: "body_temperature.celsius"}},
	"blood_pressure":         {{field: "systolic", metric: "blood_pressure.systolic"}, {field: "diastolic", metric: "blood_pressure.diastolic"}},
	"blood_glucose":          {{field: "mmol_per_liter", metric: "blood_glucose.mmol_per_l"}},
	"weight":                 {{field: "kilograms", metric: health.Weight}},
	"height":                 {{field: "meters", metric: "height.m"}},
	"body_fat":               {{field: "percentage", metric: health.BodyFat}},
	"body_water_mass":        {{field: "kilograms", metric: health.BodyWaterMass}},
	"bone_mass":              {{field: "kilograms", metric: health.BoneMass}},
	"lean_body_mass":         {{field: "kilograms", metric: health.LeanMass}},
	"basal_metabolic_rate":   {{field: "watts", metric: health.BasalMetabolism, factor: kcalPerWatt}},
	"vo2_max":                {{field: "ml_per_kg_per_min", metric: "vo2_max.vo2_max"}},
}

// kinds returns the names of all records that are stored.
func kinds() []string {
	names := append(slices.Collect(maps.Keys(metrics)), "exercise", "sleep")
	slices.Sort(names)
	return names
}

// appNames translates the package names of common apps.
var appNames = map[string]string{
	"com.fitbit.FitbitMobile":               "Fitbit",
	"com.garmin.android.apps.connectmobile": "Garmin Connect",
	"com.google.android.apps.fitness":       "Google Fit",
	"com.huami.watch.hmwatchmanager":        "Zepp",
	"com.ouraring.oura":                     "Oura",
	"com.sec.android.app.shealth":           "Samsung Health",
	"com.whoop.android":                     "WHOOP",
	"com.withings.wiscale2":                 "Withings",
	"com.xiaomi.hm.health":                  "Zepp Life",
	"nl.appyhapps.healthsync":               "Health Sync",
	"nodomain.freeyourgadget.gadgetbridge":  "Gadgetbridge",
	"com.xiaomi.wearable":                   "Mi Fitness",
	"fi.polar.polarflow":                    "Polar Flow",
}

// source is the app and the device that a record comes from.
type source struct{ id, name, model string }

// record is one entry of an upload.
type record struct {
	health.Payload
	metadata health.Payload // nil for a total that Health Connect calculated
}

func parseRecord(raw json.RawMessage) (record, error) {
	p, err := health.ParsePayload(string(raw))
	if err != nil {
		return record{}, err
	}
	m, _ := p["metadata"].(map[string]any)
	return record{p, m}, nil
}

func text(p health.Payload, field string) string {
	s, _ := p[field].(string)
	return s
}

func (r record) source() source {
	app := text(r.metadata, "data_origin")
	if app == "" {
		return source{id: store.PhoneSource, name: "Phone total"}
	}
	device, _ := r.metadata["device"].(map[string]any)
	model := text(device, "model")
	name := cmp.Or(appNames[app], app)
	if model != "" {
		name += " (" + model + ")"
	}
	return source{store.PhoneSource + app + "/" + model, name, model}
}

// instant reads a time. ok is false if it is absent or not plausible.
func instant(p health.Payload, field string) (t time.Time, ok bool) {
	t, err := time.Parse(time.RFC3339, text(p, field))
	return t, err == nil && t.Unix() >= oldest && t.Unix() < newest
}

// day returns the local date of t. The offset in the record wins over loc.
func (r record) day(t time.Time, offset string, loc *time.Location) string {
	if s := r.metadata.Number(offset); s != nil && *s >= -86400 && *s <= 86400 {
		loc = time.FixedZone("", int(*s))
	}
	return t.In(loc).Format(time.DateOnly)
}

func (r record) samples(kind string, loc *time.Location) ([]health.Sample, error) {
	at, ok := instant(r.Payload, "time")
	if !ok {
		if at, ok = instant(r.Payload, "start_time"); !ok {
			return nil, health.ErrUnreadable
		}
		// Abroad, midnight on the phone is in the middle of a day at home.
		if day, err := time.ParseInLocation(time.DateOnly, text(r.Payload, "day"), loc); err == nil && day.Sub(at).Abs() < maxZoneGap {
			at = day
		}
		// The app calculates totals per day. The first day of its window is cut
		// off at an odd time. That part would count twice next to the whole day.
		if r.metadata == nil && !at.Equal(at.Truncate(time.Minute)) {
			return nil, nil
		}
	}
	var out []health.Sample
	for _, v := range metrics[kind] {
		n := r.Number(v.field)
		switch {
		case n == nil && v.optional:
		case n == nil:
			return nil, health.ErrUnreadable
		case *n != 0 || v.zeroIsValue:
			out = append(out, health.Sample{SourceID: r.source().id, Metric: v.metric, Time: at.Unix(), Value: *n * cmp.Or(v.factor, 1)})
		}
	}
	return out, nil
}

// stageNames translates the codes of Health Connect. The app can also send names.
var stageNames = map[string]string{
	"0": "unknown", "1": "awake", "2": "asleep", "3": "out_of_bed", "4": "light", "5": "deep", "6": "rem", "7": "awake",
	"sleeping": "asleep", "awake_in_bed": "awake",
}

type stage struct {
	Start int64  `json:"start_time"`
	End   int64  `json:"end_time"`
	Name  string `json:"state"`
}

func (r record) sleep(loc *time.Location) (health.Sleep, error) {
	end, ok := instant(r.Payload, "session_end_time")
	seconds := r.Positive("duration_seconds")
	if !ok || seconds == nil || *seconds > maxSession.Seconds() {
		return health.Sleep{}, health.ErrUnreadable
	}
	s := health.Sleep{SourceID: r.source().id, RecordTime: end.Unix(), Start: end.Unix() - int64(*seconds), End: end.Unix(),
		Day: r.day(end, "end_zone_offset_seconds", loc)}
	if changed, ok := instant(r.metadata, "last_modified_time"); ok {
		s.RecordTime = changed.Unix()
	}

	stages := []stage{}
	minutes := map[string]float64{}
	items, _ := r.Payload["stages"].([]any)
	for _, i := range items {
		p, _ := i.(map[string]any)
		from, ok1 := instant(p, "start_time")
		to, ok2 := instant(p, "end_time")
		if !ok1 || !ok2 || to.Before(from) {
			return health.Sleep{}, health.ErrUnreadable
		}
		code := strings.ToLower(text(p, "stage"))
		st := stage{from.Unix(), to.Unix(), cmp.Or(stageNames[code], code, "unknown")}
		stages = append(stages, st)
		minutes[st.Name] += float64(st.End-st.Start) / 60
	}
	raw, err := json.Marshal(map[string]any{"items": stages})
	if err != nil {
		return health.Sleep{}, fmt.Errorf("encode stages: %w", err)
	}
	s.Raw = string(raw)

	// A stage without minutes can mean that the device does not detect it.
	measured := func(v float64) *float64 {
		if v == 0 {
			return nil
		}
		return &v
	}
	s.Deep, s.Light, s.REM, s.Awake = measured(minutes["deep"]), measured(minutes["light"]), measured(minutes["rem"]), measured(minutes["awake"])
	s.Asleep = measured(minutes["deep"] + minutes["light"] + minutes["rem"] + minutes["asleep"])
	return s, nil
}

// workoutFields maps fields to the names that the Xiaomi cloud uses.
var workoutFields = map[string]string{
	"duration_seconds": "duration", "distance_meters": "distance",
	"avg_heart_rate_bpm": "avg_hrm", "max_heart_rate_bpm": "max_hrm",
	"active_calories": "calories", "elevation_meters": "elevation_gained",
}

func (r record) workout(loc *time.Location) (health.Workout, error) {
	start, ok1 := instant(r.Payload, "start_time")
	end, ok2 := instant(r.Payload, "end_time")
	if !ok1 || !ok2 || end.Before(start) || end.Sub(start) > maxSession {
		return health.Workout{}, health.ErrUnreadable
	}
	fields := map[string]any{}
	for name, v := range r.Payload {
		switch name {
		case "type", "start_time", "end_time", "metadata":
		default:
			fields[cmp.Or(workoutFields[name], name)] = v
		}
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return health.Workout{}, fmt.Errorf("encode workout: %w", err)
	}
	code := strings.ToLower(text(r.Payload, "type"))
	return health.Workout{SourceID: r.source().id, Start: start.Unix(), End: end.Unix(),
		Type: cmp.Or(workoutTypes[code], code, "unknown"),
		Day:  r.day(start, "start_zone_offset_seconds", loc), Raw: string(raw)}, nil
}

// workoutTypes translates the codes of Health Connect (ExerciseSessionRecord).
var workoutTypes = map[string]string{
	"0": "other", "2": "badminton", "4": "baseball", "5": "basketball", "8": "biking", "9": "biking_stationary",
	"10": "boot_camp", "11": "boxing", "13": "calisthenics", "14": "cricket", "16": "dancing", "25": "elliptical",
	"26": "exercise_class", "27": "fencing", "28": "football_american", "29": "football_australian", "31": "frisbee_disc",
	"32": "golf", "33": "guided_breathing", "34": "gymnastics", "35": "handball", "36": "high_intensity_interval_training",
	"37": "hiking", "38": "ice_hockey", "39": "ice_skating", "44": "martial_arts", "46": "paddling", "47": "paragliding",
	"48": "pilates", "50": "racquetball", "51": "rock_climbing", "52": "roller_hockey", "53": "rowing",
	"54": "rowing_machine", "55": "rugby", "56": "running", "57": "running_treadmill", "58": "sailing",
	"59": "scuba_diving", "60": "skating", "61": "skiing", "62": "snowboarding", "63": "snowshoeing", "64": "soccer",
	"65": "softball", "66": "squash", "68": "stair_climbing", "69": "stair_climbing_machine", "70": "strength_training",
	"71": "stretching", "72": "surfing", "73": "swimming_open_water", "74": "swimming_pool", "75": "table_tennis",
	"76": "tennis", "78": "volleyball", "79": "walking", "80": "water_polo", "81": "weightlifting", "82": "wheelchair",
	"83": "yoga",
}
