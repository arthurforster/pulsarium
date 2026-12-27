package health

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"time"
)

// Plausible Unix times lie between 2001 and 2286. Other numbers are not times.
const (
	minEpoch = 1e9
	maxEpoch = 1e10
)

// ErrUnreadable means that a record does not have the expected structure.
var ErrUnreadable = errors.New("unreadable record")

// Payload is the decoded value of a record.
type Payload map[string]any

// ParsePayload decodes a JSON object.
func ParsePayload(raw string) (Payload, error) {
	var p Payload
	if json.Unmarshal([]byte(raw), &p) != nil || p == nil {
		return nil, ErrUnreadable
	}
	return p, nil
}

// payloadOf decodes the value of a record, which arrives as an object or as a
// string that contains one. It also returns the JSON text.
func payloadOf(it Item) (Payload, string, error) {
	raw := string(it.Value)
	if len(raw) > 0 && raw[0] == '"' {
		if json.Unmarshal(it.Value, &raw) != nil {
			return nil, "", ErrUnreadable
		}
	}
	p, err := ParsePayload(raw)
	return p, raw, err
}

// Number returns a field as a finite number, or nil.
func (p Payload) Number(field string) *float64 {
	var f float64
	switch v := p[field].(type) {
	case float64:
		f = v
	case string:
		parsed, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil
		}
		f = parsed
	case bool:
		if v {
			f = 1
		}
	default:
		return nil
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// Positive returns a field only if it is greater than 0. It is meant for
// values such as a heart rate, where 0 stands for "not measured".
func (p Payload) Positive(field string) *float64 {
	if v := p.Number(field); v != nil && *v > 0 {
		return v
	}
	return nil
}

// Epoch returns the first of the fields that holds a plausible Unix time, or 0.
func (p Payload) Epoch(fields ...string) int64 {
	for _, f := range fields {
		if v := p.Number(f); v != nil && *v >= minEpoch && *v < maxEpoch {
			return int64(*v)
		}
	}
	return 0
}

// Scalars returns the fields that are numbers, strings or booleans.
func (p Payload) Scalars() Payload {
	out := Payload{}
	for k, v := range p {
		switch v.(type) {
		case float64, string, bool:
			out[k] = v
		}
	}
	return out
}

// localDay returns the local date of ts. The offset in the record wins over
// the one in the payload (quarter hours) and over the configured zone.
func localDay(ts int64, it Item, p Payload, loc *time.Location) string {
	const maxQuarters = 14 * 4
	t := time.Unix(ts, 0)
	if it.ZoneOffset != nil {
		return t.UTC().Add(time.Duration(*it.ZoneOffset) * time.Second).Format(time.DateOnly)
	}
	if q := p.Number("timezone"); q != nil && math.Abs(*q) <= maxQuarters {
		return t.UTC().Add(time.Duration(*q * float64(15*time.Minute))).Format(time.DateOnly)
	}
	return t.In(loc).Format(time.DateOnly)
}
