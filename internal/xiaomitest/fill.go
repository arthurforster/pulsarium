package xiaomitest

import (
	"math"
	"time"
)

// Fill adds artificial data for [from, to): the heart rate of every minute,
// SpO2 and stress every ten minutes, steps by day, a night with stages, and a
// workout every third day.
func (c *Cloud) Fill(from, to time.Time, loc *time.Location) {
	const source = "band"
	for t := from.In(loc); t.Before(to); t = t.Add(time.Minute) {
		ts := t.Unix()
		wave := 20 * math.Sin(float64(ts)/7000)
		c.Add("heart_rate", source, t, map[string]any{"bpm": 80 + int64(wave) + ts/60%7, "time": ts, "type": 0})
		if t.Minute()%10 == 0 {
			c.Add("spo2", source, t, map[string]any{"spo2": 94 + ts/600%6, "time": ts})
			c.Add("stress", source, t, map[string]any{"stress": 20 + ts/600%50, "time": ts})
		}
		if t.Hour() >= 8 && t.Hour() < 22 && t.Minute()%5 == 0 {
			c.Add("steps", source, t, map[string]any{"steps": 40 + ts/300%60, "distance": 30, "calories": 2, "time": ts})
			c.Add("calories", source, t, map[string]any{"calories": 3, "time": ts})
		}
		if t.Minute() != 0 {
			continue
		}
		if t.Hour() == 7 {
			c.addNight(source, time.Date(t.Year(), t.Month(), t.Day()-1, 23, 30, 0, 0, loc), t)
		}
		if t.Hour() == 18 && t.YearDay()%3 == 0 {
			c.Add(WorkoutKey, source, t, map[string]any{"start_time": ts, "end_time": ts + 3600, "duration": 3600,
				"distance": 10000, "calories": 650, "avg_hrm": 150, "max_hrm": 180})
		}
	}
}

func (c *Cloud) addNight(source string, start, end time.Time) {
	const stage = 20 * 60 // seconds
	states := []int64{3, 2, 3, 4, 3, 5}
	var items []map[string]int64
	for s := start.Unix(); s < end.Unix(); s += stage {
		items = append(items, map[string]int64{"start_time": s, "end_time": s + stage, "state": states[len(items)%len(states)]})
	}
	c.Add("sleep", source, end, map[string]any{
		"bedtime": start.Unix(), "wake_up_time": end.Unix(), "duration": 430,
		"sleep_deep_duration": 90, "sleep_light_duration": 240, "sleep_rem_duration": 100, "sleep_awake_duration": 20,
		"avg_hr": 55, "min_hr": 48, "max_hr": 80, "avg_spo2": 96, "min_spo2": 91, "avg_breath": 14, "avg_hrv": 45, "items": items,
	})
	c.Add(ReportKey("sleep"), source, end, map[string]any{"sleep_score": 80 + end.Unix()/86400%15})
	c.Add("resting_heart_rate", source, end, map[string]any{"bpm": 54, "date_time": end.Unix()})
}
