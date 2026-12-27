// Command fakecloud serves artificial data for measurements. The last six
// hours stay hidden until /reveal is called, so that a normal sync finds new
// data.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"
	_ "time/tzdata" // for images without zoneinfo files

	"github.com/arthurforster/pulsarium/internal/xiaomitest"
)

func main() {
	days := flag.Int("days", 366, "days of data")
	addr := flag.String("addr", "127.0.0.1:18900", "address to listen on")
	url := flag.String("url", "http://127.0.0.1:18900", "own URL for the redirect of the login")
	flag.Parse()

	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		log.Fatal(err)
	}
	now := time.Now().Truncate(time.Minute)
	cloud := xiaomitest.New(*url, "bench")
	cloud.Fill(now.AddDate(0, 0, -*days), now, loc)
	cloud.HideFrom(now.Add(-6 * time.Hour))

	mux := http.NewServeMux()
	mux.Handle("/", cloud)
	mux.HandleFunc("/reveal", func(w http.ResponseWriter, _ *http.Request) {
		cloud.HideFrom(time.Time{})
		logins, requests := cloud.Counts()
		fmt.Fprintf(w, "logins: %d, requests: %d\n", logins, requests)
	})
	log.Printf("serving %d days on %s", *days, *addr)
	server := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(server.ListenAndServe())
}
