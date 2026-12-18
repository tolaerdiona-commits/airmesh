// Package gateway bridges the AMP broker to the web: a REST API for reports,
// sensors and alerts, and a WebSocket stream of live updates.
package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
	"github.com/tolaerdiona-commits/airmesh/internal/metrics"
	"github.com/tolaerdiona-commits/airmesh/internal/ratelimit"
	"github.com/tolaerdiona-commits/airmesh/pkg/client"
)

// Topics the gateway uses.
const (
	TopicReadings = "readings"
	TopicReports  = "reports"
	TopicAlerts   = "alerts"
)

// PublishFunc publishes a payload and returns its offset.
type PublishFunc func(ctx context.Context, topic string, payload []byte) (uint64, error)

// Config configures a Gateway. Zero values get defaults.
type Config struct {
	Bounds         Bounds      // required
	AllowedOrigins []string    // exact origins, e.g. "http://localhost:8080"
	SessionKey     []byte      // required, at least 32 bytes; signs resident tokens
	Publish        PublishFunc // required

	SessionTTL       time.Duration // default 15m
	SessionRate      float64       // new sessions per second per IP (default 1/60)
	SessionBurst     int           // default 5
	ReportRateIP     float64       // reports per second per IP (default 1/10)
	ReportBurstIP    int           // default 5
	ReportRateToken  float64       // reports per second per session (default 1/20)
	ReportBurstToken int           // default 3
	MaxBody          int64         // default 4096 bytes
	RequestTimeout   time.Duration // read+write deadline for REST calls (default 10s)
	PublishTimeout   time.Duration // default 5s

	MaxWSClients   int           // default 1000
	MaxWSPerIP     int           // default 10
	WSQueue        int           // messages buffered per client (default 64)
	WSWriteTimeout time.Duration // default 5s
	WSPing         time.Duration // default 30s
	SensorFlush    time.Duration // how often sensor changes are pushed (default 1s)
	MaxSensors     int           // default 5000
	MaxAlerts      int           // default 200

	// Geocoder, when set, adds OpenStreetMap results to place search.
	Geocoder     *Nominatim
	PlaceRateIP  float64 // place searches per second per IP (default 1/2)
	PlaceBurstIP int     // default 5

	Logger  *slog.Logger
	Metrics *metrics.Registry
	Now     func() time.Time
}

func (c *Config) withDefaults() error {
	if len(c.SessionKey) < 32 {
		return errors.New("gateway: SessionKey must be at least 32 bytes")
	}
	if c.Publish == nil {
		return errors.New("gateway: Publish is required")
	}
	if c.Bounds == (Bounds{}) {
		return errors.New("gateway: Bounds is required")
	}
	for _, o := range c.AllowedOrigins {
		if _, err := originHost(o); err != nil {
			return err
		}
	}
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	defI := func(d *int, v int) {
		if *d <= 0 {
			*d = v
		}
	}
	defF := func(d *float64, v float64) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&c.SessionTTL, 15*time.Minute)
	defF(&c.SessionRate, 1.0/60)
	defI(&c.SessionBurst, 5)
	defF(&c.ReportRateIP, 1.0/10)
	defI(&c.ReportBurstIP, 5)
	defF(&c.ReportRateToken, 1.0/20)
	defI(&c.ReportBurstToken, 3)
	if c.MaxBody <= 0 {
		c.MaxBody = 4096
	}
	def(&c.RequestTimeout, 10*time.Second)
	def(&c.PublishTimeout, 5*time.Second)
	defI(&c.MaxWSClients, 1000)
	defI(&c.MaxWSPerIP, 10)
	defI(&c.WSQueue, 64)
	def(&c.WSWriteTimeout, 5*time.Second)
	def(&c.WSPing, 30*time.Second)
	def(&c.SensorFlush, time.Second)
	defI(&c.MaxSensors, 5000)
	defI(&c.MaxAlerts, 200)
	defF(&c.PlaceRateIP, 0.5)
	defI(&c.PlaceBurstIP, 5)
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	if c.Metrics == nil {
		c.Metrics = metrics.NewRegistry()
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return nil
}

// originHost returns the host[:port] of an exact origin like
// "https://example.org:8443", rejecting anything with a path or wildcard.
func originHost(o string) (string, error) {
	u, err := url.Parse(o)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil || strings.ContainsAny(u.Host, "*?[") {
		return "", fmt.Errorf("gateway: bad allowed origin %q (want scheme://host[:port])", o)
	}
	return strings.ToLower(u.Host), nil
}

type gwMetrics struct {
	requests     *metrics.CounterVec
	rejected     *metrics.CounterVec
	latency      *metrics.Histogram
	published    *metrics.Counter
	wsClients    *metrics.Gauge
	wsDropped    *metrics.Counter
	badEvents    *metrics.CounterVec
	eventsIn     *metrics.CounterVec
	sessionsMade *metrics.Counter
}

// Gateway serves the HTTP API.
type Gateway struct {
	cfg         Config
	log         *slog.Logger
	m           gwMetrics
	st          *state
	hub         *hub
	origins     map[string]bool
	originHosts []string
	sessIP      *ratelimit.Keyed
	repIP       *ratelimit.Keyed
	repTok      *ratelimit.Keyed
	placeIP     *ratelimit.Keyed
	mux         *http.ServeMux
}

// New returns a Gateway. Call Run to push sensor updates and Handler to serve.
func New(cfg Config) (*Gateway, error) {
	if err := cfg.withDefaults(); err != nil {
		return nil, err
	}
	r := cfg.Metrics
	g := &Gateway{
		cfg: cfg, log: cfg.Logger,
		m: gwMetrics{
			requests:     r.NewCounterVec("gateway_http_requests_total", "HTTP requests by route.", "route"),
			rejected:     r.NewCounterVec("gateway_http_rejected_total", "Requests rejected, by reason.", "reason"),
			latency:      r.NewHistogram("gateway_http_request_seconds", "REST request latency.", metrics.LatencyBuckets),
			published:    r.NewCounter("gateway_reports_published_total", "Reports published to the broker."),
			wsClients:    r.NewGauge("gateway_ws_clients", "Connected WebSocket clients."),
			wsDropped:    r.NewCounter("gateway_ws_slow_dropped_total", "WebSocket clients dropped for falling behind."),
			badEvents:    r.NewCounterVec("gateway_events_invalid_total", "Broker messages that failed validation.", "topic"),
			eventsIn:     r.NewCounterVec("gateway_events_total", "Broker messages accepted.", "topic"),
			sessionsMade: r.NewCounter("gateway_sessions_total", "Resident session tokens issued."),
		},
		st:      newState(cfg.MaxSensors, cfg.MaxAlerts),
		hub:     newHub(cfg.MaxWSClients, cfg.MaxWSPerIP),
		origins: map[string]bool{},
		sessIP:  ratelimit.NewKeyed(cfg.SessionRate, cfg.SessionBurst, 10*time.Minute, 100000),
		repIP:   ratelimit.NewKeyed(cfg.ReportRateIP, cfg.ReportBurstIP, 10*time.Minute, 100000),
		repTok:  ratelimit.NewKeyed(cfg.ReportRateToken, cfg.ReportBurstToken, 2*cfg.SessionTTL, 100000),
		placeIP: ratelimit.NewKeyed(cfg.PlaceRateIP, cfg.PlaceBurstIP, 10*time.Minute, 100000),
		mux:     http.NewServeMux(),
	}
	for _, o := range cfg.AllowedOrigins {
		g.origins[o] = true
		h, _ := originHost(o)
		g.originHosts = append(g.originHosts, h)
	}
	g.route("POST /api/v1/session", "session", g.handleSession)
	g.route("POST /api/v1/reports", "reports", g.handleReport)
	g.route("GET /api/v1/sensors", "sensors", g.handleSensors)
	g.route("GET /api/v1/alerts", "alerts", g.handleAlerts)
	g.route("GET /api/v1/places", "places", g.handlePlaces)
	g.route("GET /healthz", "healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	g.mux.HandleFunc("GET /api/v1/stream", func(w http.ResponseWriter, r *http.Request) {
		g.m.requests.Inc("stream")
		g.handleStream(w, r)
	})
	g.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		g.m.requests.Inc("not_found")
		writeError(w, http.StatusNotFound, "not found")
	})
	return g, nil
}

// route registers a REST handler with deadlines, a metric and a latency timer.
func (g *Gateway) route(pattern, name string, h http.HandlerFunc) {
	g.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		g.m.requests.Inc(name)
		rc := http.NewResponseController(w)
		deadline := time.Now().Add(g.cfg.RequestTimeout)
		_ = rc.SetReadDeadline(deadline)
		_ = rc.SetWriteDeadline(deadline)
		h(w, r)
		g.m.latency.Observe(time.Since(start).Seconds())
	})
}

// Handler returns the HTTP handler with security headers and CORS applied.
func (g *Gateway) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-site")
		h.Set("Cache-Control", "no-store")

		origin := r.Header.Get("Origin")
		allowed := origin != "" && g.origins[origin]
		if allowed {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Methods", "GET, POST")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600")
		}
		h.Add("Vary", "Origin")
		if r.Method == http.MethodOptions {
			if !allowed {
				g.m.rejected.Inc("origin")
				writeError(w, http.StatusForbidden, "origin not allowed")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// A browser sends Origin on cross-site POSTs and WebSocket upgrades.
		// Refuse those from origins outside the allowlist outright.
		if origin != "" && !allowed && (r.Method != http.MethodGet || isUpgrade(r)) {
			g.m.rejected.Inc("origin")
			writeError(w, http.StatusForbidden, "origin not allowed")
			return
		}
		g.mux.ServeHTTP(w, r)
	})
}

func isUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, errorBody{Error: msg})
}

func (g *Gateway) tooMany(w http.ResponseWriter, reason string, rate float64) {
	g.m.rejected.Inc(reason)
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(1/rate))))
	writeError(w, http.StatusTooManyRequests, "rate limited")
}

func randomID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails on supported platforms
	return prefix + hex.EncodeToString(b[:])
}

// SessionResponse is returned by POST /api/v1/session.
type SessionResponse struct {
	Token   string    `json:"token"`
	Expires time.Time `json:"expires"`
}

func (g *Gateway) handleSession(w http.ResponseWriter, r *http.Request) {
	now := g.cfg.Now()
	if !g.sessIP.Allow(clientIP(r), now) {
		g.tooMany(w, "session_ip", g.cfg.SessionRate)
		return
	}
	exp := now.Add(g.cfg.SessionTTL)
	tok, err := auth.Mint(g.cfg.SessionKey, auth.Claims{
		Subject: randomID("res-"), Publish: []string{TopicReports}, Expires: exp.Unix(),
	}, now)
	if err != nil {
		g.log.Error("mint session token", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	g.m.sessionsMade.Inc()
	writeJSON(w, http.StatusCreated, SessionResponse{Token: tok, Expires: time.Unix(exp.Unix(), 0).UTC()})
}

// ReportResponse is returned by POST /api/v1/reports.
type ReportResponse struct {
	ID string `json:"id"`
}

func (g *Gateway) handleReport(w http.ResponseWriter, r *http.Request) {
	now := g.cfg.Now()
	ip := clientIP(r)
	if !g.repIP.Allow(ip, now) {
		g.tooMany(w, "report_ip", g.cfg.ReportRateIP)
		return
	}
	authz := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(authz, "Bearer ")
	if !ok || tok == "" {
		g.m.rejected.Inc("unauthorized")
		w.Header().Set("WWW-Authenticate", `Bearer realm="airmesh"`)
		writeError(w, http.StatusUnauthorized, "missing session token")
		return
	}
	claims, err := auth.Verify(g.cfg.SessionKey, tok, now)
	if err != nil || !claims.CanPublish(TopicReports) {
		g.m.rejected.Inc("unauthorized")
		w.Header().Set("WWW-Authenticate", `Bearer realm="airmesh", error="invalid_token"`)
		writeError(w, http.StatusUnauthorized, "invalid or expired session token")
		return
	}
	if !g.repTok.Allow(claims.Subject, now) {
		g.tooMany(w, "report_token", g.cfg.ReportRateToken)
		return
	}
	mt := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if mt != "application/json" {
		g.m.rejected.Inc("content_type")
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, g.cfg.MaxBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			g.m.rejected.Inc("too_large")
			writeError(w, http.StatusRequestEntityTooLarge, "body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "could not read body")
		return
	}
	var in ReportInput
	if err := decodeStrict(bytes.NewReader(body), &in); err != nil {
		g.m.rejected.Inc("invalid")
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := in.Validate(g.cfg.Bounds); err != nil {
		g.m.rejected.Inc("invalid")
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	rep := Report{
		ID: randomID("r-"), TS: now.UTC(), Lat: in.Lat, Lon: in.Lon,
		Text: in.Text, Reporter: claims.Subject,
	}
	ctx, cancel := context.WithTimeout(r.Context(), g.cfg.PublishTimeout)
	defer cancel()
	if _, err := g.cfg.Publish(ctx, TopicReports, mustJSON(rep)); err != nil {
		g.log.Warn("publish report", "err", err)
		g.m.rejected.Inc("broker")
		writeError(w, http.StatusServiceUnavailable, "could not accept the report right now, try again later")
		return
	}
	g.m.published.Inc()
	writeJSON(w, http.StatusAccepted, ReportResponse{ID: rep.ID})
}

func (g *Gateway) handleSensors(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"sensors": g.st.sensorList()})
}

func (g *Gateway) handleAlerts(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > g.cfg.MaxAlerts {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("limit must be 1 to %d", g.cfg.MaxAlerts))
			return
		}
		limit = n
	}
	writeJSON(w, http.StatusOK, map[string]any{"alerts": g.st.alertList(limit)})
}

func (g *Gateway) handleStream(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !g.hub.reserve(ip) {
		g.m.rejected.Inc("ws_limit")
		writeError(w, http.StatusTooManyRequests, "too many live connections")
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: g.originHosts})
	if err != nil {
		g.hub.release(ip)
		return // Accept has written the response
	}
	conn.SetReadLimit(512)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &wsClient{ip: ip, send: make(chan []byte, g.cfg.WSQueue), cancel: cancel}
	g.hub.add(c, func() []byte {
		return mustJSON(snapshotMsg{Type: "snapshot", Sensors: g.st.sensorList(), Alerts: g.st.alertList(g.cfg.MaxAlerts)})
	})
	g.m.wsClients.Set(int64(g.hub.count()))
	defer func() {
		g.hub.remove(c)
		g.m.wsClients.Set(int64(g.hub.count()))
	}()
	// The stream is one-way; CloseRead handles control frames and cancels
	// rctx when the browser goes away or sends data.
	rctx := conn.CloseRead(ctx)
	_ = writeLoop(rctx, conn, c, g.cfg.WSWriteTimeout, g.cfg.WSPing)
	if c.slow.Load() {
		_ = conn.Close(websocket.StatusPolicyViolation, "client too slow")
		return
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// HandleReading is a client.Handler for the readings topic.
func (g *Gateway) HandleReading(_ context.Context, m client.Message) error {
	rd, err := decodeReading(m.Payload, g.cfg.Bounds)
	if err != nil {
		g.m.badEvents.Inc(TopicReadings)
		return err
	}
	g.m.eventsIn.Inc(TopicReadings)
	g.st.putReading(rd)
	return nil
}

// HandleAlert is a client.Handler for the alerts topic.
func (g *Gateway) HandleAlert(_ context.Context, m client.Message) error {
	a, err := decodeAlert(m.Payload, g.cfg.Bounds)
	if err != nil {
		g.m.badEvents.Inc(TopicAlerts)
		return err
	}
	g.m.eventsIn.Inc(TopicAlerts)
	if g.st.putAlert(a) {
		g.wsDrop(g.hub.broadcast(mustJSON(alertMsg{Type: "alert", Alert: *a})))
	}
	return nil
}

func (g *Gateway) wsDrop(n int) {
	if n > 0 {
		g.m.wsDropped.Add(uint64(n))
	}
}

// Run pushes changed sensors to stream clients every SensorFlush until ctx
// ends.
func (g *Gateway) Run(ctx context.Context) {
	t := time.NewTicker(g.cfg.SensorFlush)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if changed := g.st.takeDirty(); len(changed) > 0 {
				g.wsDrop(g.hub.broadcast(mustJSON(sensorsMsg{Type: "sensors", Sensors: changed})))
			}
		}
	}
}
