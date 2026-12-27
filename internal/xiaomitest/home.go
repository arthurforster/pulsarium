package xiaomitest

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"time"
)

const (
	homeApp      = "xiaomiio"
	homePageSize = 20
)

// Scale is a scale in the app Xiaomi Home.
type Scale struct {
	ID, Name, Model string
	Weighings       []Weighing
}

// Weighing is one measurement. The owner of the account has the number 42, 0
// means that nobody claimed it.
type Weighing struct {
	Account int
	At      time.Time
	Data    any // sent as string with JSON
}

type homeQuery struct {
	Param *homeQuery  `json:"param"` // the region China nests a part
	From  int64       `json:"endTime"`
	Until int64       `json:"beginTime"`
	DID   string      `json:"did"`
	User  json.Number `json:"accountId"`
}

// SetScale adds or replaces a scale.
func (c *Cloud) SetScale(region string, scale Scale) {
	c.update(func() {
		c.scales[region] = append(slices.DeleteFunc(c.scales[region], func(s Scale) bool { return s.ID == scale.ID }), scale)
	})
}

// RefuseHome refuses the login for Xiaomi Home, that for Mi Fitness works.
func (c *Cloud) RefuseHome() { c.update(func() { c.noHome = true }) }

func (c *Cloud) answerHome(r *http.Request, region, path string, query dataQuery) string {
	encode := func(result any) string {
		text, _ := json.Marshal(map[string]any{"code": 0, "message": "ok", "result": result}) // Cannot fail, see serveLogin.
		return string(text)
	}
	scales := c.scales[region]
	if path == "/home/device_list" {
		list := []map[string]string{{"did": "1", "name": "Lamp", "model": "test.light.one"}}
		for _, s := range scales {
			list = append(list, map[string]string{"did": s.ID, "name": s.Name, "model": s.Model})
		}
		return encode(map[string]any{"list": list})
	}
	page := &query.homeQuery
	want := "/eco/common/scale/getUserDataByPage"
	if region == "cn" {
		want, page = "/eco/scale/getData", query.Param
	}
	i := slices.IndexFunc(scales, func(s Scale) bool { return s.ID == query.DID })
	if path != want || page == nil || i < 0 || r.Header.Get("MIOT-REQUEST-MODEL") != scales[i].Model || query.User != "42" {
		return `{"code":-8,"message":"data type not valid"}`
	}
	weighings := slices.Clone(scales[i].Weighings)
	slices.SortFunc(weighings, func(a, b Weighing) int { return cmp.Compare(b.At.UnixMilli(), a.At.UnixMilli()) })
	rows := []map[string]any{}
	for _, w := range weighings {
		if ms := w.At.UnixMilli(); ms >= page.From && ms <= page.Until && len(rows) < homePageSize {
			data, _ := json.Marshal(w.Data)
			rows = append(rows, map[string]any{"accountId": w.Account, "uid": 42, "createTime": ms, "data": string(data)})
		}
	}
	return encode(rows)
}
