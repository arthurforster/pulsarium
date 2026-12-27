package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/arthurforster/pulsarium/internal/config"
)

func getenv(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := config.Load(getenv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Region != "de" || c.Listen != ":8080" || c.DataDir != "/data" || c.Location.String() != "Europe/Berlin" ||
		c.Schedule.Len() != 4 || c.InitialDays != 3650 || c.OverlapDays != 3 || c.DeepDays != 30 ||
		c.MinInterval != 15*time.Minute || c.BackupKeep != 4 {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestLoadValues(t *testing.T) {
	c, err := config.Load(getenv(map[string]string{
		"MI_USER_ID": " 42 ", "MI_PASS_TOKEN": "a$b/c+d==", "MI_REGION": "SG", "TZ": "UTC", "SYNC_TIMES": "off", "BACKUP_KEEP": "0",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.UserID != "42" || c.PassToken != "a$b/c+d==" || c.Region != "sg" || c.Schedule.Len() != 0 || c.BackupKeep != 0 {
		t.Errorf("unexpected values: %+v", c)
	}
}

func TestLoadErrors(t *testing.T) {
	const secret = "very secret"
	for _, tt := range []struct{ name, value string }{
		{"MI_REGION", "de.evil.example/"},
		{"MI_PASS_TOKEN", secret},
		{"TZ", "Mars/Base"},
		{"SYNC_TIMES", "7 o'clock"},
		{"SYNC_TIMES", strings.Repeat("07:30,", 24) + "07:30"},
		{"INITIAL_DAYS", "0"},
		{"INITIAL_DAYS", "3651"},
		{"OVERLAP_DAYS", "x"},
		{"MIN_SYNC_MINUTES", "1"},
	} {
		t.Run(tt.name+"="+tt.value, func(t *testing.T) {
			_, err := config.Load(getenv(map[string]string{tt.name: tt.value}))
			if err == nil {
				t.Fatal("Load() = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.name) || strings.Contains(err.Error(), secret) {
				t.Errorf("Load() = %q, want the name but not a secret", err)
			}
		})
	}
}
