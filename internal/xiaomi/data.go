package xiaomi

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/cloud"
)

const (
	fitnessPath = "/app/v1/data/get_fitness_data_by_time"
	reportPath  = "/app/v1/data/get_aggregated_fitness_data_by_time"
	workoutPath = "/app/v1/data/get_sport_records_by_time"
	sourcePath  = "/app/v1/source/get_source_list"

	maxPages = 500 // per fetch
)

// Item is one record. Its value has a different structure for every key.
type Item struct {
	SourceID   string          `json:"sid"`
	Time       int64           `json:"time"`        // Unix seconds
	ZoneOffset *int            `json:"zone_offset"` // seconds east of UTC
	Key        string          `json:"key"`
	Category   string          `json:"category"`
	Value      json.RawMessage `json:"value"` // object, or a string with JSON
}

// Device is a band, watch or phone that delivers data.
type Device struct{ ID, Name, Model string }

// FitnessData returns the records of one key in [from, to).
func (c *Client) FitnessData(ctx context.Context, key string, from, to time.Time) ([]Item, error) {
	return c.pages(ctx, fitnessPath, map[string]any{
		"start_time": from.Unix(), "end_time": to.Unix(), "key": key,
	})
}

// DailyReports returns Xiaomi's own daily summaries of one key in [from, to).
func (c *Client) DailyReports(ctx context.Context, key string, from, to time.Time) ([]Item, error) {
	return c.pages(ctx, reportPath, map[string]any{
		"start_time": from.Unix(), "end_time": to.Unix(), "key": key, "tag": "daily_report",
	})
}

// Workouts returns the workout summaries in [from, to).
func (c *Client) Workouts(ctx context.Context, from, to time.Time) ([]Item, error) {
	return c.pages(ctx, workoutPath, map[string]any{
		"start_time": from.Unix(), "end_time": to.Unix(),
		"category": "", "reverse": true, "limit": 20, "next_key": "",
	})
}

// pages reads all pages of a query. It fails rather than return a part.
func (c *Client) pages(ctx context.Context, path string, query map[string]any) ([]Item, error) {
	var items []Item
	seen := map[string]bool{}
	for range maxPages {
		var page struct {
			Data     []Item `json:"data_list"`
			Workouts []Item `json:"sport_records"`
			HasMore  bool   `json:"has_more"`
			NextKey  string `json:"next_key"`
		}
		if err := c.call(ctx, path, query, &page); err != nil {
			return nil, err
		}
		items = append(items, page.Data...)
		items = append(items, page.Workouts...)
		if !page.HasMore {
			return items, nil
		}
		if page.NextKey == "" || seen[page.NextKey] {
			return nil, &cloud.RefusedError{Reason: "page cursor is missing or repeats"}
		}
		seen[page.NextKey] = true
		query["next_key"] = page.NextKey
	}
	return nil, &cloud.RefusedError{Reason: "too many pages"}
}

// Devices lists the data sources of the account.
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	type entry struct {
		SID        string `json:"sid"`
		DID        string `json:"did"`
		Identifier string `json:"identifier"`
		Name       string `json:"name"`
		Model      string `json:"model"`
	}
	var reply struct {
		List     []entry `json:"list"`
		DataList []entry `json:"data_list"`
	}
	if err := c.call(ctx, sourcePath, map[string]any{"page_size": 50}, &reply); err != nil {
		return nil, err
	}
	var devices []Device
	for _, e := range append(reply.List, reply.DataList...) {
		for _, id := range []string{e.SID, e.DID, e.Identifier} {
			if id != "" {
				devices = append(devices, Device{ID: id, Name: strings.TrimSpace(e.Name), Model: e.Model})
				break
			}
		}
	}
	return devices, nil
}
