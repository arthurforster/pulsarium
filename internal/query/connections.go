package query

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/arthurforster/pulsarium/internal/store"
)

// Connection describes where data comes from, for the web interface.
type Connection struct {
	Devices []string // names of the devices and apps
	Last    int64    // Unix time of the last successful transfer, 0 means never
}

// PhoneConnection is the key of the phone in the result of Connections. The
// other keys are the IDs of the Xiaomi accounts.
const PhoneConnection = "phone"

// recentTime limits the devices to those in use. Xiaomi also lists old phones and
// apps, of which most never deliver anything.
const recentTime = 7 * 24 * time.Hour

const recentSources = `
WITH recent(src) AS (
  SELECT DISTINCT s.src FROM metric m CROSS JOIN sample s ON s.metric=m.id AND s.ts>=?1
  UNION SELECT src FROM sleep WHERE start>=?1
  UNION SELECT src FROM workout WHERE start>=?1)
SELECT sid, coalesce(nullif(name,''), model) AS label, id IN (SELECT src FROM recent) FROM source WHERE label<>'' ORDER BY label`

// Connections returns the connections that delivered something, with the devices
// in use. A scale is always one of them, because nobody needs it every day.
func (q *Querier) Connections(ctx context.Context) (map[string]Connection, error) {
	out := map[string]Connection{}
	err := q.each(ctx, "SELECT name, last_ok FROM stream WHERE last_ok IS NOT NULL", nil, func(rows *sql.Rows) error {
		var name string
		var last int64
		if err := rows.Scan(&name, &last); err != nil {
			return err
		}
		key := connectionOf(name, store.PhoneStream)
		c := out[key]
		c.Last = max(c.Last, last)
		out[key] = c
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = q.each(ctx, recentSources, []any{q.now().Add(-recentTime).Unix()},
		func(rows *sql.Rows) error {
			var sid, name string
			var recent bool
			if err := rows.Scan(&sid, &name, &recent); err != nil {
				return err
			}
			if !recent && !store.IsScale(sid) {
				return nil
			}
			key := connectionOf(sid, store.PhoneSource)
			if c := out[key]; sid != store.PhoneSource && !slices.Contains(c.Devices, name) {
				c.Devices = append(c.Devices, name)
				out[key] = c
			}
			return nil
		})
	return out, err
}

func connectionOf(name, phonePrefix string) string {
	if strings.HasPrefix(name, phonePrefix) {
		return PhoneConnection
	}
	return store.AccountOf(name)
}
