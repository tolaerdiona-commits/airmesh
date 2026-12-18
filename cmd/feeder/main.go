// Command feeder publishes real air quality data for Tirana to the broker.
//
// It polls two public sources that need no account or key (see
// internal/feeds): Sensor.Community particle sensors every five minutes and
// the CAMS model through Open-Meteo every 30 minutes. Each value is published
// once, as a reading that names its source and whether it is a measurement
// ("sensor") or a model estimate ("model").
//
// The broker must be on localhost or a private network. Upstream sources
// must use HTTPS.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/feeds"
	"github.com/tolaerdiona-commits/airmesh/internal/netcheck"
	"github.com/tolaerdiona-commits/airmesh/internal/tirana"
	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
	"github.com/tolaerdiona-commits/airmesh/pkg/client"
)

const defaultUserAgent = "AirMesh/0.12 (open-source air quality dashboard for Tirana)"

type options struct {
	addr, ca, serverName, tokenFile string
	scURL, omURL, userAgent         string
	scEvery, omEvery                time.Duration
	rows, cols                      int
	once                            bool
}

func main() {
	var o options
	flag.StringVar(&o.addr, "addr", "127.0.0.1:7443", "broker address (localhost or private network only)")
	flag.StringVar(&o.ca, "ca", "./certs/ca.crt", "CA certificate that signed the broker certificate")
	flag.StringVar(&o.serverName, "server-name", "localhost", "broker TLS server name")
	flag.StringVar(&o.tokenFile, "token-file", "./tokens/sensors.token", "file with a token allowed to publish to readings")
	flag.StringVar(&o.scURL, "sensor-community-url", "https://data.sensor.community", "Sensor.Community data API (empty disables)")
	flag.StringVar(&o.omURL, "open-meteo-url", "https://air-quality-api.open-meteo.com", "Open-Meteo air quality API (empty disables)")
	flag.DurationVar(&o.scEvery, "sensor-community-every", 5*time.Minute, "how often to read Sensor.Community (at least 5m)")
	flag.DurationVar(&o.omEvery, "open-meteo-every", 30*time.Minute, "how often to read Open-Meteo (at least 15m)")
	flag.IntVar(&o.rows, "grid-rows", 3, "model grid rows over the area")
	flag.IntVar(&o.cols, "grid-cols", 4, "model grid columns over the area")
	flag.BoolVar(&o.once, "once", false, "read each source once, publish, and exit")
	flag.Parse()
	o.userAgent = strings.TrimSpace(os.Getenv("AIRMESH_USER_AGENT"))
	if o.userAgent == "" {
		o.userAgent = defaultUserAgent
	}
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "feeder:", err)
		os.Exit(1)
	}
}

func httpsURL(s, flagName string) (*url.URL, error) {
	if s == "" {
		return nil, nil
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return nil, fmt.Errorf("-%s must be an https URL without a query", flagName)
	}
	return u, nil
}

func run(o options) error {
	if o.scEvery < 5*time.Minute || o.omEvery < 15*time.Minute {
		return errors.New("polling faster than every 5m (Sensor.Community) or 15m (Open-Meteo) is not allowed")
	}
	if o.rows < 1 || o.cols < 1 || o.rows*o.cols > 50 {
		return errors.New("the model grid must have 1 to 50 points")
	}
	scBase, err := httpsURL(o.scURL, "sensor-community-url")
	if err != nil {
		return err
	}
	omBase, err := httpsURL(o.omURL, "open-meteo-url")
	if err != nil {
		return err
	}
	if scBase == nil && omBase == nil {
		return errors.New("both sources are disabled")
	}
	if err := netcheck.LocalTarget(o.addr, net.DefaultResolver.LookupIPAddr); err != nil {
		return err
	}
	tlsCfg, err := tlsutil.ClientConfig(o.ca, o.serverName)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	bc, err := client.New(client.Config{
		Addr: o.addr, TLS: tlsCfg, Name: "feeder", Logger: logger,
		Token: func() (string, error) {
			b, err := os.ReadFile(o.tokenFile) //nolint:gosec // operator-supplied path
			return strings.TrimSpace(string(b)), err
		},
	})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	runCtx, cancelRun := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = bc.Run(runCtx) }()
	defer func() { cancelRun(); wg.Wait() }()

	area := feeds.Area{MinLat: tirana.MinLat, MaxLat: tirana.MaxLat, MinLon: tirana.MinLon, MaxLon: tirana.MaxLon}
	hc := feeds.Client{HTTP: &http.Client{Timeout: 20 * time.Second}, UserAgent: o.userAgent}
	p := &publisher{pub: bc.Publish, log: logger, last: map[string]time.Time{}}
	var jobs []job
	if scBase != nil {
		jobs = append(jobs, job{name: feeds.SourceSensorCommunity, every: o.scEvery,
			fetch: feeds.SensorCommunity{Base: scBase, Area: area, Client: hc}.Fetch})
	}
	if omBase != nil {
		jobs = append(jobs, job{name: feeds.SourceOpenMeteo, every: o.omEvery,
			fetch: feeds.OpenMeteo{Base: omBase, Area: area, Rows: o.rows, Cols: o.cols, Client: hc}.Fetch})
	}
	var jw sync.WaitGroup
	for _, j := range jobs {
		jw.Add(1)
		go func() { defer jw.Done(); j.loop(ctx, p, o.once) }()
	}
	jw.Wait()
	return nil
}

type job struct {
	name  string
	every time.Duration
	fetch func(context.Context) ([]feeds.Reading, error)
}

func (j job) loop(ctx context.Context, p *publisher, once bool) {
	t := time.NewTicker(j.every)
	defer t.Stop()
	for {
		fctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		rs, err := j.fetch(fctx)
		cancel()
		if err != nil {
			p.log.Warn("fetch failed", "source", j.name, "err", err)
		} else {
			n := p.publish(ctx, rs)
			p.log.Info("fetched", "source", j.name, "readings", len(rs), "published", n)
		}
		if once {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// publisher sends each sensor's reading once per timestamp.
type publisher struct {
	pub  func(context.Context, string, []byte) (uint64, error)
	log  *slog.Logger
	mu   sync.Mutex
	last map[string]time.Time
}

func (p *publisher) publish(ctx context.Context, rs []feeds.Reading) int {
	n := 0
	for _, r := range rs {
		p.mu.Lock()
		seen := !r.TS.After(p.last[r.Sensor])
		p.mu.Unlock()
		if seen {
			continue
		}
		b, err := json.Marshal(r)
		if err != nil {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err = p.pub(pctx, "readings", b)
		cancel()
		if err != nil {
			p.log.Warn("publish failed", "sensor", r.Sensor, "err", err)
			continue
		}
		p.mu.Lock()
		p.last[r.Sensor] = r.TS
		p.mu.Unlock()
		n++
	}
	return n
}
