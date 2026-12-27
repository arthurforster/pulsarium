// Package config reads the settings of the service from environment variables.
package config

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // The container image has no zoneinfo files.

	"github.com/arthurforster/pulsarium/internal/localtime"
)

// MinTokenLength is the shortest accepted MCP token.
const MinTokenLength = 32

// Regions lists the data centers of Xiaomi.
var Regions = []string{"de", "cn", "ru", "i2", "sg", "us"}

// Config holds all settings.
type Config struct {
	UserID    string // Xiaomi account ID
	PassToken string // long-lived Xiaomi login token
	Region    string // Xiaomi data center

	MCPToken string // bearer token of the owner, optional
	Secret   string // source of all keys, see people.Prepare
	Listen   string // address of the HTTP server
	DataDir  string // directory for all files that the service writes

	Location    *time.Location     // zone that defines a day
	Schedule    localtime.Schedule // times of the automatic syncs
	InitialDays int                // days to go back for older data
	OverlapDays int                // days to fetch again at every sync
	DeepDays    int                // days to fetch again once a week
	MinInterval time.Duration      // shortest time between two syncs
	BackupKeep  int                // number of weekly backups, 0 disables them
}

// Load reads the configuration with getenv, which is os.Getenv in production.
// Errors name the variable but never its value.
func Load(getenv func(string) string) (Config, error) {
	get := func(name, fallback string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		return fallback
	}
	c := Config{
		UserID:    get("MI_USER_ID", ""),
		PassToken: get("MI_PASS_TOKEN", ""),
		Region:    strings.ToLower(get("MI_REGION", "de")),
		MCPToken:  get("MCP_TOKEN", ""),
		Listen:    get("LISTEN", ":8080"),
		DataDir:   get("DATA_DIR", "/data"),
	}
	if !slices.Contains(Regions, c.Region) {
		return Config{}, fmt.Errorf("MI_REGION must be one of %s", strings.Join(Regions, ", "))
	}
	if strings.ContainsAny(c.UserID+c.PassToken, "; \t\r\n") {
		return Config{}, errors.New("MI_USER_ID and MI_PASS_TOKEN must not contain spaces or semicolons")
	}

	var err error
	if c.Location, err = time.LoadLocation(get("TZ", "Europe/Berlin")); err != nil {
		return Config{}, fmt.Errorf("TZ: %w", err)
	}
	if c.Schedule, err = localtime.ParseSchedule(get("SYNC_TIMES", "07:30,13:00,18:00,22:30"), c.Location); err != nil {
		return Config{}, fmt.Errorf("SYNC_TIMES: %w", err)
	}

	var minutes int
	for _, v := range []struct {
		name               string
		dst                *int
		fallback, min, max int
	}{
		{"INITIAL_DAYS", &c.InitialDays, 3650, 1, 3650},
		{"OVERLAP_DAYS", &c.OverlapDays, 3, 1, 30},
		{"DEEP_DAYS", &c.DeepDays, 30, 1, 365},
		{"MIN_SYNC_MINUTES", &minutes, 15, 5, 1440},
		{"BACKUP_KEEP", &c.BackupKeep, 4, 0, 100},
	} {
		n, err := strconv.Atoi(get(v.name, strconv.Itoa(v.fallback)))
		if err != nil || n < v.min || n > v.max {
			return Config{}, fmt.Errorf("%s must be a whole number from %d to %d", v.name, v.min, v.max)
		}
		*v.dst = n
	}
	c.MinInterval = time.Duration(minutes) * time.Minute
	return c, nil
}
