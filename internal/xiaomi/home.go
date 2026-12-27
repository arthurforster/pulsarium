package xiaomi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const (
	devicesPath      = "/home/device_list"
	scalePath        = "/eco/common/scale/getUserDataByPage"
	chineseScalePath = "/eco/scale/getData"
	scalePageSize    = 20
	latestSeconds    = 1e11 // larger times are in milliseconds
	modelHeader      = "MIOT-REQUEST-MODEL"
	noID             = "0"
)

// Home reads scales from the cloud of the app Xiaomi Home. The account is the
// same as for Mi Fitness, but the session, the servers and the format are not.
type Home struct{ *Client }

// NewHome returns a client. It does not connect.
func NewHome(opts Options) Home { return Home{newClient(xiaomiHome, opts)} }

func (h Home) call(ctx context.Context, region, path string, header http.Header, payload, result any) error {
	if err := h.ensureLogin(ctx); err != nil {
		return err
	}
	base := "https://" + region + ".api.io.mi.com"
	switch {
	case h.opts.DataURL != "":
		base = h.opts.DataURL + "/" + region
	case region == "cn":
		base = "https://api.io.mi.com"
	}
	return h.post(ctx, base+"/app", path, header, payload, result)
}

// Scales lists the scales that are registered in a region.
func (h Home) Scales(ctx context.Context, region string) ([]Device, error) {
	var reply struct {
		List []struct {
			DID   string `json:"did"`
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"list"`
	}
	// The second parameter also asks for devices of the partner Huami, such as older scales.
	if err := h.call(ctx, region, devicesPath, nil, map[string]any{"getVirtualModel": false, "getHuamiDevices": 1}, &reply); err != nil {
		return nil, err
	}
	var scales []Device
	for _, d := range reply.List {
		// Models are called vendor.kind.number, for example yunmai.scales.ms104.
		if parts := strings.Split(d.Model, "."); len(parts) == 3 && (parts[1] == "scales" || parts[1] == "scale") && d.DID != "" {
			scales = append(scales, Device{ID: d.DID, Name: strings.TrimSpace(d.Name), Model: d.Model})
		}
	}
	return scales, nil
}

// id is a number that also arrives as a string. Absent, null and 0 are "".
type id string

func (i *id) UnmarshalJSON(b []byte) error {
	*i = id(strings.Trim(string(b), `"`))
	if *i == "null" || *i == noID {
		*i = ""
	}
	return nil
}

type weighing struct {
	Account id              `json:"accountId"`
	Created id              `json:"createTime"`
	Data    json.RawMessage `json:"data"` // object, or a string with JSON
}

// Weighings returns the measurements of the account's owner in [from, to). The
// second result counts those of other people on the same scale and those that
// nobody has claimed in the app. They are left out: this is not their database.
func (h Home) Weighings(ctx context.Context, region string, scale Device, from, to time.Time) (items []Item, others int, err error) {
	if err := h.ensureLogin(ctx); err != nil {
		return nil, 0, err
	}
	owner := json.Number(h.userID)
	header := http.Header{modelHeader: {scale.Model}}
	// Pages go back in time.
	for before := to.UnixMilli() - 1; before >= from.UnixMilli(); {
		page := map[string]any{"beginTime": before, "endTime": from.UnixMilli(), "pageSize": scalePageSize}
		path, query := scalePath, page
		if region == "cn" {
			page["filter"], page["filterTime"], page["filterMode"] = 0, 0, 3
			path, query = chineseScalePath, map[string]any{"param": page, "uid": owner}
		} else {
			query["uid"] = h.userID
		}
		query["accountId"], query["did"], query["model"] = owner, scale.ID, scale.Model

		var rows []weighing
		if err := h.call(ctx, region, path, header, query, &rows); err != nil {
			return nil, 0, err
		}
		oldest := before
		for _, row := range rows {
			created, _ := json.Number(row.Created).Int64()
			if created < latestSeconds {
				created *= 1000
			}
			if created < from.UnixMilli() || created > before {
				continue
			}
			oldest = min(oldest, created-1)
			if !row.belongsTo(id(h.userID)) {
				others++
				continue
			}
			items = append(items, Item{SourceID: scale.ID, Time: created / 1000, Value: row.Data})
		}
		if len(rows) < scalePageSize || oldest == before {
			return items, others, nil
		}
		before = oldest
	}
	return items, others, nil
}

// belongsTo reports whether the record names this person and nobody else.
func (w weighing) belongsTo(owner id) bool {
	raw := w.Data
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	var data struct {
		User struct {
			Account id `json:"accountId"`
		} `json:"user"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return w.Account == owner // The reader of the values reports the damage.
	}
	inner := data.User.Account
	return (w.Account == owner || w.Account == "" && inner == owner) && (inner == owner || inner == "")
}
