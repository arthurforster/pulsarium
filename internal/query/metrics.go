package query

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// aliases gives common metrics a readable name. All others are available under
// the name that the store uses, "key.field".
var aliases = map[string]string{
	"heart_rate":         "heart_rate.bpm",
	"heart_rate_manual":  "single_heart_rate.bpm",
	"heart_rate_alert":   "abnormal_heart_rate.bpm",
	"resting_heart_rate": "resting_heart_rate.bpm",
	"hrv":                "hrv.rmssd",
	"respiratory_rate":   "respiratory_rate.rate",
	"skin_temperature":   "skin_temperature.delta",
	"body_temperature":   "body_temperature.celsius",
	"blood_glucose":      "blood_glucose.mmol_per_l",
	"systolic":           "blood_pressure.systolic",
	"diastolic":          "blood_pressure.diastolic",
	"bmi":                "weight.bmi",
	"body_fat":           "body_fat.percentage",
	"body_water":         "body_water.percentage",
	"muscle_mass":        "muscle_mass.kg",
	"bone_mass":          "bone_mass.kg",
	"lean_mass":          "lean_mass.kg",
	"visceral_fat":       "visceral_fat.level",
	"basal_metabolism":   "basal_metabolism.kcal",
	"spo2":               "spo2.spo2",
	"spo2_manual":        "single_spo2.spo2",
	"stress":             "stress.stress",
	"stress_manual":      "single_stress.stress",
	"steps":              "steps.steps",
	"distance":           "steps.distance",
	"calories_active":    "calories.calories",
	"calories_total":     "calories.total_calories",
	"floors":             "floors.floors",
	"elevation_gained":   "elevation.gained",
	"wheelchair_pushes":  "wheelchair.pushes",
	"mindfulness":        "mindfulness.duration_s",
	"water":              "hydration.liters",
	"calories_eaten":     "nutrition.kcal",
	"protein_eaten":      "nutrition.protein_g",
	"carbs_eaten":        "nutrition.carbs_g",
	"fat_eaten":          "nutrition.fat_g",
	"sugar_eaten":        "nutrition.sugar_g",
	"fiber_eaten":        "nutrition.fiber_g",
	"sodium_eaten":       "nutrition.sodium_g",
	"height":             "height.m",
	"vo2_max":            "vo2_max.vo2_max",
	"training_load":      "training_load.wtl_sum",
	"pai":                "pai.total_pai",
	"vitality":           "vitality.latest_accumulated_vitality",
	"weight":             "weight.weight",
}

// metric identifies a stored metric. Its ID is 0 if there is no data yet.
type metric struct {
	id       int64
	additive bool // sums make sense, averages do not
}

func (q *Querier) metric(ctx context.Context, name string) (metric, error) {
	stored, known := aliases[name]
	if !known {
		stored = name
	}
	m := metric{additive: isAdditive(stored)}
	err := q.db.QueryRowContext(ctx, "SELECT id FROM metric WHERE name=?", stored).Scan(&m.id)
	if errors.Is(err, sql.ErrNoRows) {
		if known {
			return m, nil
		}
		return metric{}, fmt.Errorf("unknown metric %q, the status tool lists all metrics", name)
	}
	return m, err
}

func isAdditive(stored string) bool {
	key, field, _ := strings.Cut(stored, ".")
	switch key {
	case "steps", "calories", "floors", "elevation", "wheelchair", "hydration", "nutrition":
		return true
	}
	return field == "duration_s" || field == "event"
}
