package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func places(t *testing.T, g *testGW, q string) (int, PlacesResponse) {
	t.Helper()
	resp, body := g.do(t, "GET", "/api/v1/places?q="+url.QueryEscape(q), "", nil)
	var pr PlacesResponse
	_ = json.Unmarshal([]byte(body), &pr)
	return resp.StatusCode, pr
}

func TestPlacesFromTheBuiltInList(t *testing.T) {
	g := newTestGW(t, nil)
	code, pr := places(t, g, "laprake")
	if code != 200 || len(pr.Places) != 1 || pr.Places[0].Name != "Laprakë" || pr.Places[0].Source != "list" || pr.Online {
		t.Fatalf("%d %+v", code, pr)
	}
	if pr.Note == "" {
		t.Fatal("no note that OpenStreetMap search is off")
	}
	_, pr = places(t, g, "square")
	if len(pr.Places) != 2 || pr.Places[0].Name != "Mother Teresa Square" {
		t.Fatalf("word match: %+v", pr.Places)
	}
	for _, q := range []string{"", "a", "x\u0007y", string(make([]byte, 70))} {
		if code, _ := places(t, g, q); code != http.StatusUnprocessableEntity {
			t.Errorf("q=%q: %d", q, code)
		}
	}
}

func TestPlacesFromOpenStreetMap(t *testing.T) {
	var calls atomic.Int32
	var lastQuery url.Values
	var lastUA string
	osm := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		lastQuery, lastUA = r.URL.Query(), r.UserAgent()
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[
		 {"lat":"41.3270","lon":"19.8180","name":"Rruga Ibrahim Rugova","display_name":"Rruga Ibrahim Rugova, Tirana","addresstype":"road"},
		 {"lat":"41.3150","lon":"19.4500","name":"Somewhere in Durrës","display_name":"Durrës","addresstype":"road"},
		 {"lat":"41.3290","lon":"19.8200","name":"","display_name":"Kafe Flora, Rruga X, Tirana","type":"cafe"},
		 {"lat":"bad","lon":"19.8","name":"Broken"},
		 {"lat":"41.33","lon":"19.82","name":"bad\u202ename"}
		]`))
	}))
	defer osm.Close()
	nm, err := NewNominatim(osm.URL, testBounds, "AirMesh-test/1")
	if err != nil {
		t.Fatal(err)
	}
	nm.HTTP = osm.Client()
	g := newTestGW(t, func(c *Config) { c.Geocoder = nm })

	code, pr := places(t, g, "Rruga")
	if code != 200 || !pr.Online || len(pr.Places) != 2 {
		t.Fatalf("%d %+v", code, pr)
	}
	if p := pr.Places[0]; p.Name != "Rruga Ibrahim Rugova" || p.Kind != "road" || p.Source != "openstreetmap" {
		t.Fatalf("first %+v", p)
	}
	if p := pr.Places[1]; p.Name != "Kafe Flora" || p.Kind != "cafe" {
		t.Fatalf("name from display_name: %+v", p)
	}
	if lastQuery.Get("bounded") != "1" || lastQuery.Get("viewbox") != "19.7400,41.3700,19.9000,41.2900" ||
		lastQuery.Get("countrycodes") != "al" || lastUA != "AirMesh-test/1" {
		t.Fatalf("query %v ua %q", lastQuery, lastUA)
	}

	// The same search again is answered from the cache.
	if _, pr = places(t, g, "  rruga "); !pr.Online || calls.Load() != 1 {
		t.Fatalf("cache: calls=%d %+v", calls.Load(), pr)
	}
	// A second new search in the same second is not sent upstream.
	_, pr = places(t, g, "Skanderbeg")
	if pr.Online || calls.Load() != 1 || len(pr.Places) != 1 || pr.Note == "" {
		t.Fatalf("rate limit: calls=%d %+v", calls.Load(), pr)
	}
	g.clock.add(1100 * time.Millisecond)
	if _, pr = places(t, g, "Skanderbeg"); !pr.Online || calls.Load() != 2 {
		t.Fatalf("after a second: calls=%d %+v", calls.Load(), pr)
	}
	// The built-in place comes first and is not repeated from OpenStreetMap.
	if pr.Places[0].Source != "list" {
		t.Fatalf("%+v", pr.Places)
	}
}

func TestPlaceSearchRateLimitPerIP(t *testing.T) {
	g := newTestGW(t, func(c *Config) { c.PlaceBurstIP = 2 })
	places(t, g, "park")
	places(t, g, "park")
	if code, _ := places(t, g, "park"); code != http.StatusTooManyRequests {
		t.Fatalf("third search got %d", code)
	}
}

func TestNominatimURLMustBeHTTPS(t *testing.T) {
	for _, u := range []string{"http://nominatim.openstreetmap.org", "https://x/?q=1", "nominatim.openstreetmap.org", "https://u:p@x"} {
		if _, err := NewNominatim(u, testBounds, "x"); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
}
