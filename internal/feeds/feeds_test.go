package feeds

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

var area = Area{MinLat: 41.29, MaxLat: 41.37, MinLon: 19.74, MaxLon: 19.90}

// A trimmed Sensor.Community response: an outdoor PM sensor, the same sensor
// with an older record, an indoor one, one outside the area, a weather-only
// sensor and one with a broken value.
const scBody = `[
 {"id":1,"timestamp":"2026-12-18 20:55:01","location":{"latitude":"41.3301","longitude":"19.8172","indoor":0},
  "sensor":{"id":7001,"sensor_type":{"name":"SDS011"}},
  "sensordatavalues":[{"value":"31.40","value_type":"P1"},{"value":"18.27","value_type":"P2"}]},
 {"id":2,"timestamp":"2026-12-18 20:50:01","location":{"latitude":"41.3301","longitude":"19.8172","indoor":0},
  "sensor":{"id":7001,"sensor_type":{"name":"SDS011"}},
  "sensordatavalues":[{"value":"5","value_type":"P1"},{"value":"3","value_type":"P2"}]},
 {"id":3,"timestamp":"2026-12-18 20:55:02","location":{"latitude":"41.3200","longitude":"19.8100","indoor":1},
  "sensor":{"id":7002},"sensordatavalues":[{"value":"9","value_type":"P1"},{"value":"4","value_type":"P2"}]},
 {"id":4,"timestamp":"2026-12-18 20:55:03","location":{"latitude":"41.3200","longitude":"19.4500","indoor":0},
  "sensor":{"id":7003},"sensordatavalues":[{"value":"9","value_type":"P1"},{"value":"4","value_type":"P2"}]},
 {"id":5,"timestamp":"2026-12-18 20:55:04","location":{"latitude":"41.3400","longitude":"19.8000","indoor":0},
  "sensor":{"id":7004},"sensordatavalues":[{"value":"12.1","value_type":"temperature"}]},
 {"id":6,"timestamp":"2026-12-18 20:55:05","location":{"latitude":"41.3400","longitude":"19.8000","indoor":0},
  "sensor":{"id":7005},"sensordatavalues":[{"value":"-4","value_type":"P1"},{"value":"NaN","value_type":"P2"}]}
]`

func TestParseSensorCommunity(t *testing.T) {
	rs, err := ParseSensorCommunity([]byte(scBody), area)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 {
		t.Fatalf("got %d readings, want 1: %+v", len(rs), rs)
	}
	r := rs[0]
	want := time.Date(2026, 12, 18, 20, 55, 1, 0, time.UTC)
	if r.Sensor != "sc-7001" || r.ID != "sc-7001-1797627301" || !r.TS.Equal(want) || r.PM25 != 18.3 ||
		r.PM10 != 31.4 || r.NO2 != nil || r.Source != "sensor.community" || r.Kind != "sensor" {
		t.Fatalf("reading %+v", r)
	}
	if _, err := ParseSensorCommunity([]byte(`{"oops":1}`), area); err == nil {
		t.Fatal("accepted an object")
	}
}

// Open-Meteo answers a list for several points.
const omBody = `[
 {"latitude":41.3,"longitude":19.8,"current":{"time":"2026-12-18T20:00","interval":3600,
   "pm2_5":21.4,"pm10":30.2,"nitrogen_dioxide":25.06,"ozone":31}},
 {"latitude":41.3,"longitude":19.9,"current":{"time":"2026-12-18T20:00","interval":3600,
   "pm2_5":null,"pm10":28,"nitrogen_dioxide":20,"ozone":33}},
 {"latitude":41.4,"longitude":19.8,"current":{"time":"2026-12-18T20:00","interval":3600,
   "pm2_5":12,"pm10":18}}
]`

func TestParseOpenMeteo(t *testing.T) {
	o := OpenMeteo{Area: area, Rows: 1, Cols: 3}
	rs, err := ParseOpenMeteo([]byte(omBody), o.Grid())
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 {
		t.Fatalf("got %d, want 2 (one has no PM2.5): %+v", len(rs), rs)
	}
	a, b := rs[0], rs[1]
	if a.Sensor != "om-r0c0" || a.Kind != "model" || a.Source != "open-meteo" || a.PM25 != 21.4 ||
		a.NO2 == nil || *a.NO2 != 25.1 || a.O3 == nil || *a.O3 != 31 || !area.Contains(a.Lat, a.Lon) {
		t.Fatalf("first %+v", a)
	}
	if b.Sensor != "om-r0c2" || b.NO2 != nil || b.O3 != nil {
		t.Fatalf("third %+v", b)
	}
	// The grid point is used for placement, not the model cell's centre.
	if a.Lat != o.Grid()[0].Lat {
		t.Fatal("placed at the cell centre")
	}
	one := OpenMeteo{Area: area, Rows: 1, Cols: 1}
	if rs, err := ParseOpenMeteo([]byte(`{"current":{"time":"2026-12-18T20:00","pm2_5":5,"pm10":7}}`), one.Grid()); err != nil || len(rs) != 1 {
		t.Fatalf("single object: %v %v", rs, err)
	}
	if _, err := ParseOpenMeteo([]byte(omBody), one.Grid()); err == nil {
		t.Fatal("accepted a count mismatch")
	}
}

func TestRequestsAndUserAgent(t *testing.T) {
	var paths, queries, agents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.RawQuery)
		agents = append(agents, r.UserAgent())
		if strings.HasPrefix(r.URL.Path, "/airrohr/") {
			_, _ = w.Write([]byte(scBody))
			return
		}
		if r.URL.Path == "/v1/air-quality" {
			_, _ = w.Write([]byte(omBody))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	c := Client{HTTP: srv.Client(), UserAgent: "AirMesh-test/1"}

	sc := SensorCommunity{Base: base, Area: area, Client: c}
	rs, err := sc.Fetch(t.Context())
	if err != nil || len(rs) != 1 {
		t.Fatalf("sensor.community fetch: %v %v", rs, err)
	}
	om := OpenMeteo{Base: base, Area: area, Rows: 1, Cols: 3, Client: c}
	if rs, err = om.Fetch(t.Context()); err != nil || len(rs) != 2 {
		t.Fatalf("open-meteo fetch: %v %v", rs, err)
	}
	if paths[0] != "/airrohr/v1/filter/area=41.3300,19.8200,10" {
		t.Errorf("sensor.community path %s", paths[0])
	}
	q, _ := url.ParseQuery(queries[1])
	if q.Get("latitude") != "41.3300,41.3300,41.3300" || q.Get("longitude") != "19.7667,19.8200,19.8733" ||
		q.Get("current") != "pm2_5,pm10,nitrogen_dioxide,ozone" {
		t.Errorf("open-meteo query %v", q)
	}
	for _, a := range agents {
		if a != "AirMesh-test/1" {
			t.Errorf("user agent %q", a)
		}
	}

	bad := OpenMeteo{Base: base, Area: area, Rows: 1, Cols: 1, Client: c}
	bad.Base = base.JoinPath("missing")
	if _, err := bad.Fetch(t.Context()); err == nil {
		t.Error("a 404 was not an error")
	}
}
