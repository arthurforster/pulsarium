package localtime_test

import (
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/localtime"
)

const layout = "2006-01-02T15:04"

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func parse(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation(layout, s, berlin(t))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDayStart(t *testing.T) {
	for _, tt := range []struct {
		name, day string
		want      time.Duration
	}{
		{"clock goes forward", "2026-03-29T12:00", 23 * time.Hour},
		{"clock goes back", "2026-10-25T12:00", 25 * time.Hour},
		{"normal day", "2026-06-01T12:00", 24 * time.Hour},
		{"last day of the year", "2026-12-31T23:59", 24 * time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			day := parse(t, tt.day)
			got := localtime.DayStart(day, berlin(t), 1).Sub(localtime.DayStart(day, berlin(t), 0))
			if got != tt.want {
				t.Errorf("length of %s = %v, want %v", tt.day, got, tt.want)
			}
		})
	}
}

func TestSchedule(t *testing.T) {
	s, err := localtime.ParseSchedule(" 22:30, 07:30,02:30 ", berlin(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, now, previous, next string }{
		{"before a time", "2026-12-25T07:29", "2026-12-25T02:30", "2026-12-25T07:30"},
		{"exactly at a time", "2026-12-25T07:30", "2026-12-25T07:30", "2026-12-25T22:30"},
		{"after the last time", "2026-12-25T23:00", "2026-12-25T22:30", "2026-12-26T02:30"},
		{"before the first time", "2026-12-25T01:00", "2026-12-24T22:30", "2026-12-25T02:30"},
		{"time that does not exist", "2026-03-28T23:00", "2026-03-28T22:30", "2026-03-29T03:30"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := parse(t, tt.now)
			if got, _ := s.Next(now); got.Format(layout) != tt.next {
				t.Errorf("Next(%s) = %s, want %s", tt.now, got.Format(layout), tt.next)
			}
			if got, _ := s.Previous(now); got.Format(layout) != tt.previous {
				t.Errorf("Previous(%s) = %s, want %s", tt.now, got.Format(layout), tt.previous)
			}
		})
	}
}

func TestEmptySchedule(t *testing.T) {
	s, err := localtime.ParseSchedule("off", berlin(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Next(time.Now()); ok || s.Len() != 0 {
		t.Error("empty schedule has a next time")
	}
	if _, ok := s.Previous(time.Now()); ok {
		t.Error("empty schedule has a previous time")
	}
}

func FuzzParseSchedule(f *testing.F) {
	for _, s := range []string{"07:30,13:00", "off", "", "25:00", "7", ",,"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		schedule, err := localtime.ParseSchedule(s, time.UTC)
		if err != nil || schedule.Len() == 0 {
			return
		}
		now := time.Unix(1.75e9, 0)
		if next, ok := schedule.Next(now); !ok || !next.After(now) || next.Sub(now) > 24*time.Hour {
			t.Errorf("ParseSchedule(%q).Next() = %v, %v, want a time within a day", s, next, ok)
		}
	})
}
