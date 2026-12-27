package huawei

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/arthurforster/pulsarium/internal/health"
	"github.com/arthurforster/pulsarium/internal/localtime"
)

// SourceID is the source of all values. Huawei itself merges the devices of an
// account and does not name them.
const SourceID = "huawei"

const (
	sportPath   = "/dataQuery/sport/v2/getSportsStat"
	segmentPath = "/dataQuery/sport/getSportsDataByTime"
	dailyPath   = "/dataQuery/health/getHealthStat"
	recordPath  = "/dataQuery/health/getHealthData"

	typeHeartRate = 7
	typeWeight    = 8
	typeSleep     = 9
	typeStress    = 11
	typeHRV       = 500044

	pointHeartRate = "DATA_POINT_DYNAMIC_HEARTRATE"
	pointHRV       = "HEART_RATE_VARIABILITY"
	pointWeight    = "WEIGHT_BODYFAT_BROAD"

	maxGap     = 15 * time.Minute // between two parts of a workout
	maxSession = 2 * 24 * time.Hour
	oldest     = 1e12 // Unix milliseconds, 2001
	newest     = 1e13 // Unix milliseconds, 2286
)

// Records are the values of one answer.
type Records struct {
	Samples    []health.Sample
	Nights     []health.Sleep
	Workouts   []health.Workout
	Unreadable int
}

// add stores a value that was measured. Huawei writes 0 and -1 for others.
func (r *Records) add(metric string, at time.Time, value number) {
	if value > 0 {
		r.Samples = append(r.Samples, health.Sample{SourceID: SourceID, Metric: metric, Time: at.Unix(), Value: float64(value)})
	}
}

// Stream is one kind of data.
type Stream struct {
	Name  string
	Core  bool // every account can read it
	fetch func(c *Client, ctx context.Context, from, to time.Time) (Records, error)
}

// Streams lists everything that the service reads.
var Streams = []Stream{
	{"activity", true, (*Client).activity},
	{"health", true, (*Client).health},
	{"workouts", true, (*Client).workouts},
	{"heart_rate", false, (*Client).heartRate},
	{"hrv", false, (*Client).hrv},
	{"weight", false, (*Client).weight},
}

// Fetch reads a stream in [from, to). Both are the start of a day and at most a
// week apart, because Huawei refuses more than 10 days.
func (c *Client) Fetch(ctx context.Context, s Stream, from, to time.Time) (Records, error) {
	return s.fetch(c, ctx, from, to)
}

// days names a timespan in the way of Huawei, with the last day included.
func (c *Client) days(from, to time.Time) map[string]any {
	return map[string]any{"startTime": c.dayNumber(from), "endTime": c.dayNumber(to.Add(-time.Second))}
}

func (c *Client) dayNumber(t time.Time) int {
	y, m, d := t.In(c.opts.Location).Date()
	return y*10000 + int(m)*100 + d
}

// day is a local date like 20260131, or an instant of it in Unix milliseconds.
type day number

func (d *day) UnmarshalJSON(b []byte) error { return (*number)(d).UnmarshalJSON(b) }

func (d day) start(loc *time.Location) (time.Time, bool) {
	if d >= oldest && d < newest {
		return localtime.DayStart(time.UnixMilli(int64(d)), loc, 0), true
	}
	t, err := time.ParseInLocation("20060102", strconv.Itoa(int(d)), loc)
	return t, err == nil
}

// activity reads the totals of each day.
func (c *Client) activity(ctx context.Context, from, to time.Time) (out Records, err error) {
	type values struct {
		Steps    number `json:"steps"`
		Distance number `json:"distance"` // meters
		Calories number `json:"calorie"`  // 0.001 kcal
		Floors   number `json:"floor"`
	}
	var reply struct {
		Rows []struct {
			Day    day    `json:"recordDay"`
			Sport  number `json:"sportType"`
			Values values `json:"sportBasicInfo"`
		} `json:"sportStat"`
	}
	params := c.days(from, to)
	params["dataSource"] = 2
	if err := c.query(ctx, sportPath, params, &reply); err != nil {
		return out, err
	}
	totals := map[time.Time]values{}
	for _, row := range reply.Rows {
		at, ok := row.Day.start(c.opts.Location)
		if !ok {
			out.Unreadable++
			continue
		}
		// Sport 0 is the total that the app shows, the others are its parts.
		if row.Sport == 0 && row.Values.Steps >= totals[at].Steps {
			totals[at] = row.Values
		}
	}
	for at, v := range totals {
		out.add("steps.steps", at, v.Steps)
		out.add("steps.distance", at, v.Distance)
		out.add("calories.calories", at, v.Calories/1000)
		out.add("floors.floors", at, v.Floors)
	}
	return out, nil
}

// health reads the resting heart rate, the stress and the night of each day.
func (c *Client) health(ctx context.Context, from, to time.Time) (out Records, err error) {
	var reply struct {
		Heart []struct {
			Day    day `json:"recordDay"`
			Values struct {
				Resting number `json:"lastRestHeartRate"`
				Min     number `json:"minHeartRate"`
				Max     number `json:"maxHeartRate"`
			} `json:"heartRateBasic"`
		} `json:"heartRateTotal"`
		Stress []struct {
			Day    day `json:"recordDay"`
			Values struct {
				Mean number `json:"meanScore"`
				Min  number `json:"minScore"`
				Max  number `json:"maxScore"`
			} `json:"stressBasic"`
		} `json:"stressTotal"`
		Nights []struct {
			Day    day             `json:"recordDay"`
			Values json.RawMessage `json:"professionalSleep"`
		} `json:"professionalSleepTotal"`
	}
	params := c.days(from, to)
	params["dataSource"], params["deviceCode"] = 2, 0
	params["types"] = []int{typeHeartRate, typeSleep, typeStress}
	if err := c.query(ctx, dailyPath, params, &reply); err != nil {
		return out, err
	}
	for _, row := range reply.Heart {
		if at, ok := row.Day.start(c.opts.Location); ok {
			out.add("resting_heart_rate.bpm", at, row.Values.Resting)
			out.add("daily_heart_rate.min", at, row.Values.Min)
			out.add("daily_heart_rate.max", at, row.Values.Max)
		} else {
			out.Unreadable++
		}
	}
	for _, row := range reply.Stress {
		if at, ok := row.Day.start(c.opts.Location); ok {
			out.add("stress.stress", at, row.Values.Mean)
			out.add("daily_stress.min", at, row.Values.Min)
			out.add("daily_stress.max", at, row.Values.Max)
		} else {
			out.Unreadable++
		}
	}
	for _, row := range reply.Nights {
		at, ok := row.Day.start(c.opts.Location)
		night, measured := parseNight(row.Values)
		switch {
		case !ok || measured && night.Start == 0:
			out.Unreadable++
		case measured:
			night.Day = at.Format(time.DateOnly)
			out.Nights = append(out.Nights, night)
		}
	}
	return out, nil
}

// parseNight returns whether there was any sleep. The start is 0 if the times
// make no sense.
func parseNight(raw json.RawMessage) (night health.Sleep, measured bool) {
	var v struct {
		Asleep     number `json:"allSleepTime"` // minutes, like the next ones
		Deep       number `json:"deepSleepTime"`
		Light      number `json:"lightSleepTime"`
		REM        number `json:"dreamTime"`
		Awake      number `json:"awakeTime"`
		Start      number `json:"fallAsleepTime"` // Unix milliseconds
		End        number `json:"wakeupTime"`
		Score      number `json:"sleepScore"`
		Efficiency number `json:"sleepEfficiency"`
		HeartRate  number `json:"lastAvgHeartrate"`
		HRV        number `json:"lastAvgHrv"`
		SpO2       number `json:"lastAvgSpO2"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Asleep <= 0 {
		return health.Sleep{}, false
	}
	night = health.Sleep{
		SourceID: SourceID, RecordTime: seconds(v.End), Raw: string(raw),
		Asleep: v.Asleep.measured(), Deep: v.Deep.measured(), Light: v.Light.measured(), REM: v.REM.measured(), Awake: v.Awake.measured(),
		Score: v.Score.measured(), Efficiency: v.Efficiency.measured(),
		HeartRate: v.HeartRate.measured(), HRV: v.HRV.measured(), SpO2: v.SpO2.measured(),
	}
	if plausible(v.Start, v.End) {
		night.Start, night.End = seconds(v.Start), seconds(v.End)
	}
	return night, true
}

func (n number) measured() *float64 {
	if n <= 0 {
		return nil
	}
	v := float64(n)
	return &v
}

func seconds(ms number) int64 { return int64(ms) / 1000 }

// plausible checks a timespan in milliseconds.
func plausible(start, end number) bool {
	return start >= oldest && end < newest && start < end && end-start <= number(maxSession.Milliseconds())
}

// sports names the workouts. The missing numbers are the walking of the whole
// day and the sleep.
var sports = map[number]string{
	1: "stair_climbing", 2: "hiking", 3: "biking", 4: "running", 9: "swimming", 10: "other", 14: "unknown",
}

type segment struct {
	Start  number          `json:"startTime"` // Unix milliseconds
	End    number          `json:"endTime"`
	Sport  number          `json:"sportType"`
	Values []segmentValues `json:"sportBasicInfos"`
}

type segmentValues struct {
	Distance number `json:"distance"` // meters
	Steps    number `json:"steps"`
	Calories number `json:"calorie"`  // 0.001 kcal
	Duration number `json:"duration"` // minutes
}

// fuller orders the copies of a minute that several devices have uploaded.
func (v segmentValues) fuller(other segmentValues) int {
	return cmp.Or(cmp.Compare(v.Distance, other.Distance), cmp.Compare(v.Steps, other.Steps), cmp.Compare(v.Calories, other.Calories))
}

// workouts reads the parts of all workouts, which are about a minute long, and
// joins them. It starts a day earlier, so that no workout is cut off.
func (c *Client) workouts(ctx context.Context, from, to time.Time) (out Records, err error) {
	params := c.days(from.AddDate(0, 0, -1), to)
	params["queryType"], params["dataType"] = 1, 2
	params["sportTypes"] = slices.Sorted(maps.Keys(sports))
	var reply recordsReply[segment]
	if err := c.query(ctx, segmentPath, params, &reply); err != nil {
		return out, err
	}
	type minute struct{ sport, start number }
	best := map[minute]segment{}
	for _, s := range reply.all() {
		if !plausible(s.Start, s.End) || len(s.Values) == 0 || sports[s.Sport] == "" {
			out.Unreadable++
			continue
		}
		key := minute{s.Sport, number(int64(s.Start) / 60_000)}
		if old, ok := best[key]; !ok || s.Values[0].fuller(old.Values[0]) > 0 {
			best[key] = s
		}
	}
	var joined []segment
	for _, s := range slices.SortedFunc(maps.Values(best), func(a, b segment) int {
		return cmp.Or(cmp.Compare(a.Sport, b.Sport), cmp.Compare(a.Start, b.Start))
	}) {
		v := s.Values[0]
		if last := len(joined) - 1; last >= 0 && joined[last].Sport == s.Sport && s.Start-joined[last].End <= number(maxGap.Milliseconds()) {
			w := &joined[last]
			sum := &w.Values[0]
			w.End = max(w.End, s.End)
			sum.Distance, sum.Steps = sum.Distance+max(v.Distance, 0), sum.Steps+max(v.Steps, 0)
			sum.Calories, sum.Duration = sum.Calories+max(v.Calories, 0), sum.Duration+max(v.Duration, 0)
			continue
		}
		s.Values = []segmentValues{v}
		joined = append(joined, s)
	}
	for _, s := range joined {
		if seconds(s.End) > from.Unix() {
			out.Workouts = append(out.Workouts, s.workout(c.opts.Location))
		}
	}
	return out, nil
}

func (s segment) workout(loc *time.Location) health.Workout {
	v := s.Values[0]
	fields := map[string]number{}
	for name, value := range map[string]number{
		"duration": v.Duration * 60, "distance": v.Distance, "steps": v.Steps, "calories": v.Calories / 1000,
	} {
		if value > 0 {
			fields[name] = value
		}
	}
	raw, _ := json.Marshal(fields) // Finite numbers cannot fail.
	return health.Workout{
		SourceID: SourceID, Start: seconds(s.Start), End: seconds(s.End), Type: sports[s.Sport],
		Day: time.UnixMilli(int64(s.Start)).In(loc).Format(time.DateOnly), Raw: string(raw),
	}
}

// recordsReply is an answer with single records. Huawei groups them by a key or
// not, depending on the request.
type recordsReply[T any] struct {
	Groups map[string][]T `json:"data"`
	List   []T            `json:"detailInfos"`
}

func (r recordsReply[T]) all() []T {
	return slices.Concat(append(slices.Collect(maps.Values(r.Groups)), r.List)...)
}

type record struct {
	Start  number `json:"startTime"` // Unix milliseconds
	Points []struct {
		Start number `json:"startTime"`
		Key   string `json:"key"`
		Value text   `json:"value"`
	} `json:"samplePoints"`
}

// points calls f for each value with this key and counts those without a time
// and those that f does not understand.
func points(records []record, key string, f func(at time.Time, value string) bool) (unreadable int) {
	for _, r := range records {
		for _, p := range r.Points {
			if p.Key != key {
				continue
			}
			ms := p.Start
			if ms <= 0 {
				ms = r.Start
			}
			if ms < oldest || ms >= newest || !f(time.UnixMilli(int64(ms)), string(p.Value)) {
				unreadable++
			}
		}
	}
	return unreadable
}

// heartRate reads the single measurements.
func (c *Client) heartRate(ctx context.Context, from, to time.Time) (out Records, err error) {
	records, err := c.measurements(ctx, typeHeartRate, from, to)
	if err != nil {
		return out, err
	}
	out.Unreadable = points(records, pointHeartRate, func(at time.Time, value string) bool {
		var bpm number
		err := json.Unmarshal([]byte(value), &bpm)
		out.add("heart_rate.bpm", at, bpm)
		return err == nil
	})
	return out, nil
}

// hrv reads the single values of the heart rate variability.
func (c *Client) hrv(ctx context.Context, from, to time.Time) (out Records, err error) {
	records, err := c.measurements(ctx, typeHRV, from, to)
	if err != nil {
		return out, err
	}
	out.Unreadable = points(records, pointHRV, func(at time.Time, value string) bool {
		var v struct {
			RMSSD *number `json:"heartRateVariabilityRMSSD"` // milliseconds
		}
		if json.Unmarshal([]byte(value), &v) != nil || v.RMSSD == nil {
			return false
		}
		out.add("hrv.rmssd", at, *v.RMSSD)
		return true
	})
	return out, nil
}

// measurements reads the records of one type by their exact time.
func (c *Client) measurements(ctx context.Context, typ int, from, to time.Time) ([]record, error) {
	var reply recordsReply[record]
	err := c.query(ctx, recordPath, map[string]any{
		"type": typ, "queryType": 2, "dataType": 2, "deviceCode": 0,
		"startTime": from.UnixMilli(), "endTime": to.UnixMilli() - 1,
	}, &reply)
	return reply.all(), err
}

// nobody marks a weighing that the scale could not assign to a person.
const nobody = 3

// weight reads the weighings of a scale.
func (c *Client) weight(ctx context.Context, from, to time.Time) (out Records, err error) {
	params := c.days(from, to)
	params["type"], params["queryType"], params["dataType"] = typeWeight, 1, 2
	var reply recordsReply[record]
	if err := c.query(ctx, recordPath, params, &reply); err != nil {
		return out, err
	}
	out.Unreadable = points(reply.all(), pointWeight, func(at time.Time, value string) bool {
		var v struct {
			Weight      number `json:"bodyWeight"`
			BMI         number `json:"bmi"`
			FatRate     number `json:"bodyFatRate"`
			WaterRate   number `json:"moistureRate"`
			Water       number `json:"moisture"`
			Muscle      number `json:"skeletalMusclelMass"` // spelled like this
			Protein     number `json:"proteinRate"`         // kilograms despite its name
			Bone        number `json:"boneSalt"`
			VisceralFat number `json:"visceralFatLevel"`
			Metabolism  number `json:"basalMetabolism"`
			Age         number `json:"bodyAge"`
			Score       number `json:"bodyScore"`
			HeartRate   number `json:"heartRate"`
			Conflict    number `json:"conflictFlag"`
		}
		if json.Unmarshal([]byte(value), &v) != nil || v.Weight <= 0 {
			return false
		}
		if v.Conflict == nobody {
			return true
		}
		for _, m := range []struct {
			metric string
			value  number
		}{
			{health.Weight, v.Weight}, {health.BMI, v.BMI}, {health.BodyFat, v.FatRate},
			{health.BodyWater, v.WaterRate}, {health.BodyWaterMass, v.Water}, {health.SkeletalMuscleMass, v.Muscle},
			{"protein.kg", v.Protein}, {health.BoneMass, v.Bone}, {health.VisceralFat, v.VisceralFat},
			{health.BasalMetabolism, v.Metabolism}, {health.BodyAge, v.Age}, {health.BodyScore, v.Score},
			{health.SingleHeartRate, v.HeartRate},
		} {
			out.add(m.metric, at, m.value)
		}
		return true
	})
	return out, nil
}
