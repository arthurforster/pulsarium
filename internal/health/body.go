package health

import (
	"maps"
)

// Metrics of the body that scales and phones share.
const (
	Weight             = "weight.weight"
	BMI                = "weight.bmi"
	BodyFat            = "body_fat.percentage"
	BodyWater          = "body_water.percentage"
	BodyWaterMass      = "body_water.kg"
	BoneMass           = "bone_mass.kg"
	LeanMass           = "lean_mass.kg"
	SkeletalMuscleMass = "skeletal_muscle_mass.kg"
	VisceralFat        = "visceral_fat.level"
	BasalMetabolism    = "basal_metabolism.kcal"
	BodyAge            = "body_age.years"
	BodyScore          = "body_score.points"
	SingleHeartRate    = "single_heart_rate.bpm"
)

// weightKey is the stream of the scales in Mi Fitness.
const weightKey = "weight"

// bodyFields lists what scales measure, with the names of the fields in Mi
// Fitness and in Xiaomi Home. The values are the same whichever way they take.
var bodyFields = []struct{ metric, fitness, home string }{
	{Weight, "weight", "weight"},
	{BMI, "bmi", "bmi"},
	{BodyFat, "body_fat_rate", "bfp"},
	{BodyWater, "moisture_rate", "bwp"},
	{BodyWaterMass, "body_moisture_mass", "bwm"},
	{BoneMass, "bone_mass", "bmc"},
	{LeanMass, "fat_free_body", "ffm"},
	{"muscle_mass.kg", "muscle_mass", "slm"},
	{SkeletalMuscleMass, "skeletal_muscle_mass", "smm"},
	{"protein.percentage", "protein_rate", "pp"},
	{VisceralFat, "visceral_fat", "vfl"},
	{BasalMetabolism, "basal_metabolism", "bmr"},
	{BodyAge, "body_age", "ma"},
	{BodyScore, "body_score", "sbc"},
	{SingleHeartRate, "bpm", "heartRate"},
}

// bodyMetric returns the metric for a field of the weight stream, or "".
func bodyMetric(field string) string {
	for _, f := range bodyFields {
		if f.fitness == field {
			return f.metric
		}
	}
	return ""
}

// ParseWeighing reads a measurement of a scale in Xiaomi Home. The record has to
// carry its time, because the one in the payload comes in different units.
func ParseWeighing(it Item) ([]Sample, error) {
	p, _, err := payloadOf(it)
	if err != nil {
		return nil, err
	}
	// Some scales put the composition of the body into a second object.
	if text, _ := p["bodyResData"].(string); text != "" {
		body, err := ParsePayload(text)
		if err != nil {
			return nil, err
		}
		weight := p["weight"]
		maps.Copy(p, body)
		p["weight"] = weight
	}
	if p.Positive("weight") == nil || it.Time < minEpoch || it.Time >= maxEpoch {
		return nil, ErrUnreadable
	}
	var samples []Sample
	for _, f := range bodyFields {
		// 0 means that the scale could not measure it, for example through socks.
		if v := p.Positive(f.home); v != nil {
			samples = append(samples, Sample{SourceID: it.SourceID, Metric: f.metric, Time: it.Time, Value: *v})
		}
	}
	return samples, nil
}
