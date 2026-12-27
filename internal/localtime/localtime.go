// Package localtime does calendar arithmetic in a time zone with clock changes.
package localtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// maxSlots bounds a schedule to one run per hour on average.
const maxSlots = 24

// DayStart returns midnight in loc of the day that is offset days after the
// day of t. The result is correct on days with 23 or 25 hours.
func DayStart(t time.Time, loc *time.Location, offset int) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d+offset, 0, 0, 0, 0, loc)
}

// timeOfDay is a wall clock time.
type timeOfDay struct{ hour, minute int }

// Schedule is a list of wall clock times that repeats every day. The zero
// value has no times.
type Schedule struct {
	times []timeOfDay
	loc   *time.Location
}

// ParseSchedule reads a comma-separated list such as "07:30,13:00". The word
// "off" gives an empty schedule.
func ParseSchedule(s string, loc *time.Location) (Schedule, error) {
	if strings.EqualFold(strings.TrimSpace(s), "off") {
		return Schedule{}, nil
	}
	var times []timeOfDay
	for part := range strings.SplitSeq(s, ",") {
		t, err := time.Parse("15:04", strings.TrimSpace(part))
		if err != nil {
			return Schedule{}, fmt.Errorf("%q is not a time like 07:30", part)
		}
		times = append(times, timeOfDay{t.Hour(), t.Minute()})
	}
	if len(times) > maxSlots {
		return Schedule{}, errors.New("more than 24 times per day")
	}
	return Schedule{times: times, loc: loc}, nil
}

// Len returns the number of times per day.
func (s Schedule) Len() int { return len(s.times) }

// Next returns the first scheduled instant after t. It reports false for an
// empty schedule.
func (s Schedule) Next(t time.Time) (time.Time, bool) {
	for day := range 3 {
		for _, slot := range s.day(t, day) {
			if slot.After(t) {
				return slot, true
			}
		}
	}
	return time.Time{}, false
}

// Previous returns the last scheduled instant that is not after t. It reports
// false for an empty schedule.
func (s Schedule) Previous(t time.Time) (time.Time, bool) {
	for day := range 3 {
		for _, slot := range slices.Backward(s.day(t, -day)) {
			if !slot.After(t) {
				return slot, true
			}
		}
	}
	return time.Time{}, false
}

// day returns the instants on the day of t plus offset days in time order. A
// time that a clock change skips moves by the length of the change.
func (s Schedule) day(t time.Time, offset int) []time.Time {
	if len(s.times) == 0 {
		return nil
	}
	y, m, d := t.In(s.loc).Date()
	slots := make([]time.Time, 0, len(s.times))
	for _, c := range s.times {
		slots = append(slots, time.Date(y, m, d+offset, c.hour, c.minute, 0, 0, s.loc))
	}
	slices.SortFunc(slots, time.Time.Compare)
	return slots
}
