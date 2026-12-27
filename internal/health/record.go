// Package health turns the loosely typed records of the cloud into the values
// that the service stores. It never invents values: what is absent stays nil.
package health

import "github.com/arthurforster/pulsarium/internal/xiaomi"

// Sample is one numeric value at one instant.
type Sample struct {
	SourceID string
	Metric   string // "key.field", for example "heart_rate.bpm"
	Time     int64  // Unix seconds
	Value    float64
}

// Sleep is one night or nap. Nil means that the value was not delivered.
type Sleep struct {
	SourceID   string
	RecordTime int64  // orders several versions of the same night
	Start, End int64  // Unix seconds
	Day        string // local date of waking up
	Nap        *bool

	// Minutes.
	Asleep, Deep, Light, REM, Awake *float64

	Score, Efficiency       *float64
	HeartRate, HeartRateMin *float64
	HeartRateMax            *float64
	SpO2, SpO2Min           *float64
	Breath                  *float64
	HRV, HRVMin, HRVMax     *float64

	Raw string // payload as delivered
}

// Report is a daily summary that Xiaomi calculated.
type Report struct {
	SourceID string
	Key      string
	Day      string // local date
	Raw      string // payload as delivered
}

// Workout is the summary of one workout.
type Workout struct {
	SourceID string
	Start    int64 // Unix seconds
	End      int64 // Unix seconds, 0 when unknown
	Type     string
	Day      string // local date of the start
	Raw      string // payload as delivered
}

// Item is a record of the cloud.
type Item = xiaomi.Item
