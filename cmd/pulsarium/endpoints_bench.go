//go:build bench

package main

import (
	"net/http"
	"os"
	"time"

	"github.com/arthurforster/pulsarium/internal/syncer"
	"github.com/arthurforster/pulsarium/internal/xiaomi"
)

// Builds with the tag "bench" talk to the artificial cloud at BENCH_URL.
// Normal builds do not contain this file and can only talk to Xiaomi.
func init() {
	url := os.Getenv("BENCH_URL")
	syncerOptions = append(syncerOptions, syncer.WithXiaomi(func(o *xiaomi.Options) {
		o.LoginURL, o.DataURL = url+"/pass/serviceLogin", url
		o.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}))
}
