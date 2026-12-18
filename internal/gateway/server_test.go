package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
	"github.com/tolaerdiona-commits/airmesh/pkg/client"
)

var (
	testSessionKey = bytes.Repeat([]byte("s"), 32) // test-only-key
	testBounds     = Bounds{MinLat: 41.29, MaxLat: 41.37, MinLon: 19.74, MaxLon: 19.90}
	allowedOrigin  = "http://localhost:5173"
	testNow        = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
)

type published struct {
	topic   string
	payload []byte
}

type fakeBroker struct {
	mu   sync.Mutex
	msgs []published
	err  error
}

func (f *fakeBroker) publish(_ context.Context, topic string, p []byte) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	f.msgs = append(f.msgs, published{topic, append([]byte(nil), p...)})
	return uint64(len(f.msgs) - 1), nil
}

func (f *fakeBroker) all() []published {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]published(nil), f.msgs...)
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type testGW struct {
	*Gateway
	srv   *httptest.Server
	fb    *fakeBroker
	clock *clock
}

func newTestGW(t *testing.T, mod func(*Config)) *testGW {
	t.Helper()
	fb := &fakeBroker{}
	ck := &clock{t: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	cfg := Config{
		Bounds: testBounds, AllowedOrigins: []string{allowedOrigin},
		SessionKey: testSessionKey, Publish: fb.publish, Now: ck.now,
		SessionBurst: 100, ReportBurstIP: 100, ReportBurstToken: 100, PlaceBurstIP: 100,
	}
	if mod != nil {
		mod(&cfg)
	}
	g, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	return &testGW{Gateway: g, srv: srv, fb: fb, clock: ck}
}

func (g *testGW) do(t *testing.T, method, path string, body string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, g.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (g *testGW) session(t *testing.T) string {
	t.Helper()
	resp, body := g.do(t, "POST", "/api/v1/session", "", nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("session: %d %s", resp.StatusCode, body)
	}
	var s SessionResponse
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	return s.Token
}

func (g *testGW) report(t *testing.T, tok, body string) (*http.Response, string) {
	t.Helper()
	return g.do(t, "POST", "/api/v1/reports", body, map[string]string{
		"Authorization": "Bearer " + tok, "Content-Type": "application/json",
	})
}

const goodReport = `{"text":"Thick smoke from the warehouse fire on the north road","lat":41.33,"lon":19.82}`

func TestReportHappyPath(t *testing.T) {
	g := newTestGW(t, nil)
	tok := g.session(t)
	resp, body := g.report(t, tok, goodReport)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	msgs := g.fb.all()
	if len(msgs) != 1 || msgs[0].topic != TopicReports {
		t.Fatalf("published %+v", msgs)
	}
	var rep Report
	if err := json.Unmarshal(msgs[0].payload, &rep); err != nil {
		t.Fatal(err)
	}
	claims, _ := auth.Verify(testSessionKey, tok, g.clock.now())
	if rep.Reporter != claims.Subject || !strings.HasPrefix(rep.ID, "r-") || rep.Lat != 41.33 {
		t.Fatalf("report %+v", rep)
	}
	if strings.Contains(string(msgs[0].payload), "127.0.0.1") {
		t.Fatal("client IP leaked into the published report")
	}
}

func TestReportAuth(t *testing.T) {
	g := newTestGW(t, nil)
	other, _ := auth.Mint(bytes.Repeat([]byte("o"), 32), auth.Claims{Subject: "x", Publish: []string{"reports"}, Expires: g.clock.now().Add(time.Minute).Unix()}, g.clock.now())
	noPub, _ := auth.Mint(testSessionKey, auth.Claims{Subject: "x", Publish: []string{"alerts"}, Expires: g.clock.now().Add(time.Minute).Unix()}, g.clock.now())
	cases := map[string]map[string]string{
		"missing":    {"Content-Type": "application/json"},
		"not bearer": {"Authorization": "Basic abc", "Content-Type": "application/json"},
		"garbage":    {"Authorization": "Bearer abc.def", "Content-Type": "application/json"},
		"other key":  {"Authorization": "Bearer " + other, "Content-Type": "application/json"},
		"wrong acl":  {"Authorization": "Bearer " + noPub, "Content-Type": "application/json"},
	}
	for name, hdr := range cases {
		resp, _ := g.do(t, "POST", "/api/v1/reports", goodReport, hdr)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: got %d", name, resp.StatusCode)
		}
	}
	tok := g.session(t)
	g.clock.add(18 * time.Minute) // TTL 15m plus 2m allowed clock skew
	if resp, _ := g.report(t, tok, goodReport); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expired: got %d", resp.StatusCode)
	}
	if n := len(g.fb.all()); n != 0 {
		t.Fatalf("%d reports published without valid auth", n)
	}
}

func TestReportValidation(t *testing.T) {
	g := newTestGW(t, nil)
	tok := g.session(t)
	long := strings.Repeat("a", MaxReportText+1)
	cases := []struct {
		name string
		body string
		code int
	}{
		{"not json", `text=hi`, 400},
		{"unknown field", `{"text":"smoke here","lat":41.33,"lon":19.79,"admin":true}`, 400},
		{"trailing", goodReport + `{}`, 400},
		{"wrong type", `{"text":"smoke here","lat":"0.05","lon":19.79}`, 400},
		{"too short", `{"text":"  a ","lat":41.33,"lon":19.79}`, 422},
		{"too long", `{"text":"` + long + `","lat":41.33,"lon":19.79}`, 422},
		{"body over 4 KB", `{"text":"` + strings.Repeat("a", 5000) + `","lat":41.33,"lon":19.79}`, 413},
		{"control char", `{"text":"smoke\u0007here","lat":41.33,"lon":19.79}`, 422},
		{"zero width", `{"text":"smoke` + "\u200b" + `here","lat":41.33,"lon":19.79}`, 422},
		{"bidi override", `{"text":"smoke` + "\u202e" + `here","lat":41.33,"lon":19.79}`, 422},
		{"invalid utf8", "{\"text\":\"smoke \xff here\",\"lat\":41.33,\"lon\":19.79}", 422},
		{"outside area (Durrës)", `{"text":"smoke here","lat":41.32,"lon":19.45}`, 422},
		{"missing location", `{"text":"smoke here"}`, 422},
	}
	for _, tc := range cases {
		resp, body := g.report(t, tok, tc.body)
		if resp.StatusCode != tc.code {
			t.Errorf("%s: got %d %s, want %d", tc.name, resp.StatusCode, body, tc.code)
		}
	}
	resp, _ := g.do(t, "POST", "/api/v1/reports", goodReport, map[string]string{
		"Authorization": "Bearer " + tok, "Content-Type": "text/plain",
	})
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("content type: got %d", resp.StatusCode)
	}
	resp, _ = g.report(t, tok, `{"text":"`+strings.Repeat("x", 499)+`","lat":41.33,"lon":19.79}`)
	if resp.StatusCode != http.StatusAccepted {
		t.Errorf("499 chars: got %d", resp.StatusCode)
	}
	resp, _ = g.report(t, tok, `{"text":"Dym i dendur pranë urës, sytë më djegin 😷","lat":41.33,"lon":19.79}`)
	if resp.StatusCode != http.StatusAccepted {
		t.Errorf("non-ASCII text: got %d", resp.StatusCode)
	}
	if n := len(g.fb.all()); n != 2 {
		t.Fatalf("published %d, want 2", n)
	}
}

func TestRateLimits(t *testing.T) {
	t.Run("session per IP", func(t *testing.T) {
		g := newTestGW(t, func(c *Config) { c.SessionBurst = 2 })
		g.session(t)
		g.session(t)
		resp, _ := g.do(t, "POST", "/api/v1/session", "", nil)
		if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
			t.Fatalf("got %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
		}
		g.clock.add(time.Minute)
		g.session(t)
	})
	t.Run("report per token", func(t *testing.T) {
		g := newTestGW(t, func(c *Config) { c.ReportBurstToken = 2 })
		a, b := g.session(t), g.session(t)
		for i := 0; i < 2; i++ {
			if resp, _ := g.report(t, a, goodReport); resp.StatusCode != http.StatusAccepted {
				t.Fatalf("report %d: %d", i, resp.StatusCode)
			}
		}
		if resp, _ := g.report(t, a, goodReport); resp.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("third report on one token: %d", resp.StatusCode)
		}
		if resp, _ := g.report(t, b, goodReport); resp.StatusCode != http.StatusAccepted {
			t.Fatalf("other token limited too: %d", resp.StatusCode)
		}
	})
	t.Run("report per IP", func(t *testing.T) {
		g := newTestGW(t, func(c *Config) { c.ReportBurstIP = 3 })
		toks := []string{g.session(t), g.session(t), g.session(t), g.session(t)}
		for i, tok := range toks {
			resp, _ := g.report(t, tok, goodReport)
			want := http.StatusAccepted
			if i == 3 {
				want = http.StatusTooManyRequests
			}
			if resp.StatusCode != want {
				t.Fatalf("report %d with a fresh token: %d, want %d", i, resp.StatusCode, want)
			}
		}
	})
}

func TestBrokerUnavailable(t *testing.T) {
	g := newTestGW(t, nil)
	g.fb.err = errors.New("not connected")
	tok := g.session(t)
	if resp, _ := g.report(t, tok, goodReport); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("got %d", resp.StatusCode)
	}
}

func TestCORSAndHeaders(t *testing.T) {
	g := newTestGW(t, nil)
	resp, _ := g.do(t, "GET", "/api/v1/sensors", "", map[string]string{"Origin": allowedOrigin})
	if resp.Header.Get("Access-Control-Allow-Origin") != allowedOrigin {
		t.Errorf("allowed origin not echoed: %q", resp.Header.Get("Access-Control-Allow-Origin"))
	}
	resp, _ = g.do(t, "GET", "/api/v1/sensors", "", map[string]string{"Origin": "https://evil.example"})
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("disallowed origin got CORS header")
	}
	resp, _ = g.do(t, "OPTIONS", "/api/v1/reports", "", map[string]string{"Origin": allowedOrigin, "Access-Control-Request-Method": "POST"})
	if resp.StatusCode != http.StatusNoContent || !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Errorf("preflight allowed: %d %v", resp.StatusCode, resp.Header)
	}
	resp, _ = g.do(t, "OPTIONS", "/api/v1/reports", "", map[string]string{"Origin": "https://evil.example"})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("preflight disallowed: %d", resp.StatusCode)
	}
	tok := g.session(t)
	resp, _ = g.do(t, "POST", "/api/v1/reports", goodReport, map[string]string{
		"Origin": "https://evil.example", "Authorization": "Bearer " + tok, "Content-Type": "application/json",
	})
	if resp.StatusCode != http.StatusForbidden || len(g.fb.all()) != 0 {
		t.Errorf("cross-origin POST: %d", resp.StatusCode)
	}
	for _, path := range []string{"/api/v1/sensors", "/nope"} {
		resp, _ = g.do(t, "GET", path, "", nil)
		for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy"} {
			if resp.Header.Get(h) == "" {
				t.Errorf("%s: missing %s", path, h)
			}
		}
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown path: %d", resp.StatusCode)
	}
}

func TestBadOriginConfig(t *testing.T) {
	for _, o := range []string{"*", "localhost:5173", "http://*.example.com", "http://x.org/path", ""} {
		_, err := New(Config{Bounds: testBounds, SessionKey: testSessionKey, Publish: (&fakeBroker{}).publish, AllowedOrigins: []string{o}})
		if err == nil {
			t.Errorf("origin %q accepted", o)
		}
	}
}

func reading(sensor string, ts time.Time, pm25 float64) client.Message {
	return client.Message{Topic: TopicReadings, Payload: []byte(fmt.Sprintf(
		`{"id":"%s-1","sensor":"%s","ts":%q,"lat":41.33,"lon":19.79,"pm25":%g,"pm10":20,"no2":10,"o3":30}`,
		sensor, sensor, ts.Format(time.RFC3339Nano), pm25))}
}

func alert(id string, updated time.Time, title string) client.Message {
	a := Alert{
		ID: id, Created: updated.Add(-time.Minute), Updated: updated, Lat: 41.33, Lon: 19.79,
		Category: "smoke", Severity: "high", Source: "mixed", AQI: 160, Title: title,
		Summary: "Several residents report smoke; sensor s-0001 shows PM2.5 at 70.", Reports: 3, Sensors: []string{"s-0001"},
	}
	return client.Message{Topic: TopicAlerts, Payload: mustJSON(a)}
}

func TestEventsIntoState(t *testing.T) {
	g := newTestGW(t, nil)
	t0 := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	ctx := t.Context()
	if err := g.HandleReading(ctx, reading("s-0001", t0, 40)); err != nil {
		t.Fatal(err)
	}
	_ = g.HandleReading(ctx, reading("s-0001", t0.Add(-time.Second), 5)) // older: ignored
	bad := []string{
		`{"id":"x","sensor":"s-1","ts":"2026-03-01T12:00:00Z","lat":41.33,"lon":19.79,"pm25":-1,"pm10":1,"no2":1,"o3":1}`,
		`{"id":"x","sensor":"S 1","ts":"2026-03-01T12:00:00Z","lat":41.33,"lon":19.79,"pm25":1,"pm10":1,"no2":1,"o3":1}`,
		`{"id":"x","sensor":"s-1","ts":"2026-03-01T12:00:00Z","lat":50,"lon":19.79,"pm25":1,"pm10":1,"no2":1,"o3":1}`,
		`{"id":"x","sensor":"s-1","ts":"2026-03-01T12:00:00Z","lat":0.05,"lon":0.07,"pm25":1,"pm10":1,"no2":1,"o3":1}`,
		`{"id":"x","sensor":"s-1","ts":"2026-03-01T12:00:00Z","lat":41.33,"lon":19.79,"pm25":1,"pm10":1,"source":"somewhere"}`,
		`{"id":"x","sensor":"s-1","ts":"2026-03-01T12:00:00Z","lat":41.33,"lon":19.79,"pm25":1,"pm10":1,"kind":"guess"}`,
		`{"id":"x","sensor":"s-1","ts":"2026-03-01T12:00:00Z","lat":41.33,"lon":19.79,"pm25":1,"pm10":1,"no2":-3}`,
		`not json`,
	}
	for _, p := range bad {
		if err := g.HandleReading(ctx, client.Message{Payload: []byte(p)}); err == nil {
			t.Errorf("accepted bad reading %s", p)
		}
	}
	_, body := g.do(t, "GET", "/api/v1/sensors", "", nil)
	var sv struct{ Sensors []SensorView }
	_ = json.Unmarshal([]byte(body), &sv)
	if len(sv.Sensors) != 1 || sv.Sensors[0].PM25 != 40 || sv.Sensors[0].AQI != 112 || sv.Sensors[0].Category != "unhealthy_sensitive" {
		t.Fatalf("sensors %+v", sv.Sensors)
	}
	if sv.Sensors[0].Source != "simulated" || sv.Sensors[0].Kind != "sensor" {
		t.Fatalf("a reading without a source must count as simulated: %+v", sv.Sensors[0])
	}

	for i := 0; i < 5; i++ {
		if err := g.HandleAlert(ctx, alert(fmt.Sprintf("a-%d", i), t0.Add(time.Duration(i)*time.Minute), "Smoke near the north road")); err != nil {
			t.Fatal(err)
		}
	}
	_ = g.HandleAlert(ctx, alert("a-0", t0.Add(-time.Hour), "stale update")) // ignored
	badAlerts := []string{
		strings.Replace(string(alert("a-9", t0, "x").Payload), `"smoke"`, `"aliens"`, 1),
		strings.Replace(string(alert("a-9", t0, "x").Payload), `"aqi":160`, `"aqi":9000`, 1),
		strings.Replace(string(alert("a-9", t0, "x").Payload), `"title":"x"`, `"title":"<script>\u0000"`, 1),
		strings.Replace(string(alert("a-9", t0, "x").Payload), `"status":""`, `"status":"resolved"`, 1),
	}
	for _, p := range badAlerts {
		if err := g.HandleAlert(ctx, client.Message{Payload: []byte(p)}); err == nil {
			t.Errorf("accepted bad alert %s", p)
		}
	}
	_, body = g.do(t, "GET", "/api/v1/alerts?limit=3", "", nil)
	var al struct{ Alerts []Alert }
	_ = json.Unmarshal([]byte(body), &al)
	if len(al.Alerts) != 3 || al.Alerts[0].ID != "a-4" || al.Alerts[2].ID != "a-2" {
		t.Fatalf("alerts %+v", al.Alerts)
	}
	if al.Alerts[0].Status != "active" {
		t.Errorf("missing status should read as active, got %q", al.Alerts[0].Status)
	}
	cleared := strings.Replace(string(alert("a-4", t0.Add(10*time.Minute), "Smoke near the north road").Payload), `"status":""`, `"status":"cleared"`, 1)
	if err := g.HandleAlert(ctx, client.Message{Payload: []byte(cleared)}); err != nil {
		t.Fatalf("cleared alert refused: %v", err)
	}
	_, body = g.do(t, "GET", "/api/v1/alerts?limit=1", "", nil)
	_ = json.Unmarshal([]byte(body), &al)
	if len(al.Alerts) != 1 || al.Alerts[0].ID != "a-4" || al.Alerts[0].Status != "cleared" {
		t.Fatalf("cleared alert not stored: %+v", al.Alerts)
	}
	if resp, _ := g.do(t, "GET", "/api/v1/alerts?limit=0", "", nil); resp.StatusCode != 400 {
		t.Errorf("limit=0: %d", resp.StatusCode)
	}
}

func TestAlertCapacity(t *testing.T) {
	g := newTestGW(t, func(c *Config) { c.MaxAlerts = 3 })
	t0 := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		_ = g.HandleAlert(t.Context(), alert(fmt.Sprintf("a-%d", i), t0.Add(time.Duration(i)*time.Second), "t"))
	}
	if got := g.st.alertList(100); len(got) != 3 || got[0].ID != "a-9" {
		t.Fatalf("kept %d alerts, first %v", len(got), got)
	}
}

func dialWS(t *testing.T, g *testGW, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(g.srv.URL, "http") + "/api/v1/stream"
	opts := &websocket.DialOptions{HTTPHeader: http.Header{}}
	if origin != "" {
		opts.HTTPHeader.Set("Origin", origin)
	}
	return websocket.Dial(ctx, url, opts)
}

func readMsg(t *testing.T, c *websocket.Conn) map[string]json.RawMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStream(t *testing.T) {
	g := newTestGW(t, func(c *Config) { c.SensorFlush = 20 * time.Millisecond })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go g.Run(ctx)
	t0 := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	_ = g.HandleAlert(ctx, alert("a-1", t0, "Smoke near the north road"))

	c, _, err := dialWS(t, g, allowedOrigin)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	m := readMsg(t, c)
	if string(m["type"]) != `"snapshot"` || !strings.Contains(string(m["alerts"]), `"a-1"`) {
		t.Fatalf("first message %v", m)
	}
	_ = g.HandleAlert(ctx, alert("a-2", t0.Add(time.Minute), "Dust from the quarry"))
	if m = readMsg(t, c); string(m["type"]) != `"alert"` || !strings.Contains(string(m["alert"]), `"a-2"`) {
		t.Fatalf("alert message %v", m)
	}
	_ = g.HandleReading(ctx, reading("s-0007", t0, 12))
	if m = readMsg(t, c); string(m["type"]) != `"sensors"` || !strings.Contains(string(m["sensors"]), `"s-0007"`) {
		t.Fatalf("sensors message %v", m)
	}

	// A client without an Origin header (not a browser) is allowed.
	c2, _, err := dialWS(t, g, "")
	if err != nil {
		t.Fatal(err)
	}
	c2.CloseNow()
}

func TestStreamOriginAndLimits(t *testing.T) {
	g := newTestGW(t, func(c *Config) { c.MaxWSPerIP = 1 })
	if _, resp, err := dialWS(t, g, "https://evil.example"); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad origin: err %v resp %v", err, resp)
	}
	c, _, err := dialWS(t, g, allowedOrigin)
	if err != nil {
		t.Fatal(err)
	}
	if _, resp, err := dialWS(t, g, allowedOrigin); err == nil || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second connection: err %v resp %v", err, resp)
	}
	c.CloseNow()
	waitUntil(t, "slot freed", func() bool { return g.hub.count() == 0 })
	c, _, err = dialWS(t, g, allowedOrigin)
	if err != nil {
		t.Fatalf("after close: %v", err)
	}
	c.CloseNow()
}

func TestSlowStreamClientDropped(t *testing.T) {
	g := newTestGW(t, func(c *Config) { c.WSQueue = 2 })
	c, _, err := dialWS(t, g, allowedOrigin)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	waitUntil(t, "client registered", func() bool { return g.hub.count() == 1 })
	big := bytes.Repeat([]byte("x"), 64<<10)
	dropped := 0
	for i := 0; i < 2000 && dropped == 0; i++ {
		dropped = g.hub.broadcast(big) // the test never reads, so the queue fills
	}
	if dropped == 0 {
		t.Fatal("slow client was not dropped")
	}
	waitUntil(t, "client removed", func() bool { return g.hub.count() == 0 })
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRealReadingWithoutGases(t *testing.T) {
	g := newTestGW(t, nil)
	p := `{"id":"sc-123-1","sensor":"sc-123","ts":"2026-03-01T12:00:00Z","lat":41.33,"lon":19.81,` +
		`"pm25":12.5,"pm10":20,"source":"sensor.community","kind":"sensor"}`
	if err := g.HandleReading(t.Context(), client.Message{Payload: []byte(p)}); err != nil {
		t.Fatal(err)
	}
	m := `{"id":"om-r1c2-1","sensor":"om-r1c2","ts":"2026-03-01T12:00:00Z","lat":41.31,"lon":19.85,` +
		`"pm25":8,"pm10":14,"no2":11,"o3":40,"source":"open-meteo","kind":"model"}`
	if err := g.HandleReading(t.Context(), client.Message{Payload: []byte(m)}); err != nil {
		t.Fatal(err)
	}
	_, body := g.do(t, "GET", "/api/v1/sensors", "", nil)
	if strings.Contains(body, `"no2":0`) || !strings.Contains(body, `"source":"sensor.community"`) ||
		!strings.Contains(body, `"kind":"model"`) {
		t.Fatalf("sensors body %s", body)
	}
}
