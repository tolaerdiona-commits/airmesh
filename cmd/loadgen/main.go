// Command loadgen simulates many air-quality sensors publishing readings to
// the broker over many connections, and reports real throughput and latency.
//
// Only use it against a broker on localhost or the Docker network.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/sim"
	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
	"github.com/tolaerdiona-commits/airmesh/pkg/client"
)

type options struct {
	addr, ca, serverName, tokenFile, subTokenFile string
	sensors, conns                                int
	rate                                          float64
	duration, spikeEvery                          time.Duration
	seed                                          uint64
	jsonOut                                       bool
}

func main() {
	var o options
	flag.StringVar(&o.addr, "addr", "127.0.0.1:7443", "broker address (localhost or Docker network only)")
	flag.StringVar(&o.ca, "ca", "./certs/ca.crt", "CA certificate that signed the broker certificate")
	flag.StringVar(&o.serverName, "server-name", "localhost", "broker TLS server name")
	flag.StringVar(&o.tokenFile, "token-file", "./tokens/sensors.token", "file with a token allowed to publish to readings")
	flag.StringVar(&o.subTokenFile, "latency-token-file", "", "optional token allowed to subscribe to readings, to measure end-to-end latency")
	flag.IntVar(&o.sensors, "sensors", 1000, "number of simulated sensors")
	flag.IntVar(&o.conns, "conns", 0, "number of connections (default: one per sensor)")
	flag.Float64Var(&o.rate, "rate", 1, "readings per second per sensor; 0 means as fast as acks allow")
	flag.DurationVar(&o.duration, "duration", 30*time.Second, "run time; 0 runs until interrupted")
	flag.DurationVar(&o.spikeEvery, "spike-every", 0, "start a pollution spike around a random sensor at this interval (0 disables)")
	flag.Uint64Var(&o.seed, "seed", 42, "random seed for sensor placement")
	flag.BoolVar(&o.jsonOut, "json", false, "print the result as JSON")
	flag.Parse()
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "loadgen:", err)
		os.Exit(1)
	}
}

func readToken(path string) func() (string, error) {
	return func() (string, error) {
		b, err := os.ReadFile(path) //nolint:gosec // operator-supplied path
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
}

type result struct {
	Sensors       int     `json:"sensors"`
	Connections   int     `json:"connections"`
	RatePerSensor float64 `json:"rate_per_sensor"`
	DurationSec   float64 `json:"duration_sec"`
	Acked         uint64  `json:"acked"`
	Errors        uint64  `json:"errors"`
	MsgsPerSec    float64 `json:"msgs_per_sec"`
	AckP50Ms      float64 `json:"ack_p50_ms"`
	AckP90Ms      float64 `json:"ack_p90_ms"`
	AckP99Ms      float64 `json:"ack_p99_ms"`
	AckMaxMs      float64 `json:"ack_max_ms"`
	E2EP50Ms      float64 `json:"e2e_p50_ms,omitempty"`
	E2EP99Ms      float64 `json:"e2e_p99_ms,omitempty"`
	E2EReceived   uint64  `json:"e2e_received,omitempty"`
	Reconnects    uint64  `json:"reconnects"`
	GoVersion     string  `json:"go_version"`
	CPUs          int     `json:"cpus"`
}

func run(o options) error {
	if o.sensors <= 0 {
		return errors.New("-sensors must be positive")
	}
	if o.conns <= 0 || o.conns > o.sensors {
		o.conns = o.sensors
	}
	if err := checkLocalTarget(o.addr, net.DefaultResolver.LookupIPAddr); err != nil {
		return err
	}
	tlsCfg, err := tlsutil.ClientConfig(o.ca, o.serverName)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	clients := make([]*client.Client, o.conns)
	var runWG sync.WaitGroup
	runCtx, cancelRun := context.WithCancel(context.Background())
	defer func() { cancelRun(); runWG.Wait() }()
	for i := range clients {
		c, err := client.New(client.Config{Addr: o.addr, TLS: tlsCfg, Token: readToken(o.tokenFile), Name: fmt.Sprintf("conn-%d", i), Logger: quiet})
		if err != nil {
			return err
		}
		clients[i] = c
		runWG.Add(1)
		go func() { defer runWG.Done(); _ = c.Run(runCtx) }()
	}

	var e2e latencies
	var e2eCount atomic.Uint64
	if o.subTokenFile != "" {
		sub, err := client.New(client.Config{Addr: o.addr, TLS: tlsCfg, Token: readToken(o.subTokenFile), Name: "latency", Logger: quiet})
		if err != nil {
			return err
		}
		if err := sub.Subscribe(runCtx, "readings", "", false, func(_ context.Context, m client.Message) error {
			var r struct {
				TS time.Time `json:"ts"`
			}
			if json.Unmarshal(m.Payload, &r) == nil && !r.TS.IsZero() {
				e2e.add(time.Since(r.TS))
				e2eCount.Add(1)
			}
			return nil
		}); err != nil {
			return err
		}
		runWG.Add(1)
		go func() { defer runWG.Done(); _ = sub.Run(runCtx) }()
		clients = append(clients, sub)
	}

	// Wait for connections, at most 30 s.
	deadline := time.Now().Add(30 * time.Second)
	for {
		up := 0
		for _, c := range clients {
			if c.Connected() {
				up++
			}
		}
		if up == len(clients) {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("only %d/%d connections established", up, len(clients))
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Fprintf(os.Stderr, "loadgen: %d sensors on %d connections, running\n", o.sensors, o.conns)

	sensors := sim.NewSensors(o.sensors, o.seed)
	var acked, failed atomic.Uint64
	var ack latencies
	loadCtx := ctx
	if o.duration > 0 {
		var cancel context.CancelFunc
		loadCtx, cancel = context.WithTimeout(ctx, o.duration)
		defer cancel()
	}
	if o.spikeEvery > 0 {
		go spikes(loadCtx, sensors, o.spikeEvery)
	}
	start := time.Now()
	var wg sync.WaitGroup
	for i, s := range sensors {
		wg.Add(1)
		go func(i int, s *sim.Sensor) {
			defer wg.Done()
			c := clients[i%o.conns]
			var tick <-chan time.Time
			if o.rate > 0 {
				period := time.Duration(float64(time.Second) / o.rate)
				// Spread sensors across the period so they do not fire together.
				select {
				case <-time.After(time.Duration(rand.Int64N(int64(period)))): //nolint:gosec // jitter
				case <-loadCtx.Done():
					return
				}
				t := time.NewTicker(period)
				defer t.Stop()
				tick = t.C
			}
			for {
				if tick != nil {
					select {
					case <-loadCtx.Done():
						return
					case <-tick:
					}
				} else if loadCtx.Err() != nil {
					return
				}
				payload := s.Next(time.Now()).JSON()
				t0 := time.Now()
				pctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_, err := c.Publish(pctx, "readings", payload)
				cancel()
				if err != nil {
					failed.Add(1)
					continue
				}
				ack.add(time.Since(t0))
				acked.Add(1)
			}
		}(i, s)
	}
	wg.Wait()
	elapsed := time.Since(start)
	time.Sleep(500 * time.Millisecond) // let the latency subscriber drain

	var reconnects uint64
	for _, c := range clients {
		reconnects += c.Reconnects()
	}
	res := result{
		Sensors: o.sensors, Connections: o.conns, RatePerSensor: o.rate,
		DurationSec: round(elapsed.Seconds()), Acked: acked.Load(), Errors: failed.Load(),
		MsgsPerSec: round(float64(acked.Load()) / elapsed.Seconds()),
		AckP50Ms:   ack.pct(50), AckP90Ms: ack.pct(90), AckP99Ms: ack.pct(99), AckMaxMs: ack.pct(100),
		Reconnects: reconnects, GoVersion: runtime.Version(), CPUs: runtime.NumCPU(),
	}
	if o.subTokenFile != "" {
		res.E2EP50Ms, res.E2EP99Ms, res.E2EReceived = e2e.pct(50), e2e.pct(99), e2eCount.Load()
	}
	if o.jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Printf("sensors=%d conns=%d rate=%.2f/s duration=%.1fs\n", res.Sensors, res.Connections, res.RatePerSensor, res.DurationSec)
	fmt.Printf("acked=%d errors=%d throughput=%.0f msg/s reconnects=%d\n", res.Acked, res.Errors, res.MsgsPerSec, res.Reconnects)
	fmt.Printf("publish->PUBACK latency ms: p50=%.2f p90=%.2f p99=%.2f max=%.2f\n", res.AckP50Ms, res.AckP90Ms, res.AckP99Ms, res.AckMaxMs)
	if o.subTokenFile != "" {
		fmt.Printf("publish->delivery latency ms: p50=%.2f p99=%.2f (received %d)\n", res.E2EP50Ms, res.E2EP99Ms, res.E2EReceived)
	}
	return nil
}

func spikes(ctx context.Context, sensors []*sim.Sensor, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			center := sensors[rand.IntN(len(sensors))] //nolint:gosec // simulation
			extra := 60 + rand.Float64()*160           //nolint:gosec // simulation
			for _, s := range sensors {
				if dLat, dLon := s.Lat-center.Lat, s.Lon-center.Lon; dLat*dLat+dLon*dLon < 0.008*0.008 {
					s.StartSpike(extra, 30)
				}
			}
		}
	}
}

type latencies struct {
	mu sync.Mutex
	v  []time.Duration
}

func (l *latencies) add(d time.Duration) {
	l.mu.Lock()
	l.v = append(l.v, d)
	l.mu.Unlock()
}

// pct returns the p-th percentile in milliseconds (nearest rank).
func (l *latencies) pct(p float64) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.v) == 0 {
		return 0
	}
	sort.Slice(l.v, func(i, j int) bool { return l.v[i] < l.v[j] })
	idx := int(p/100*float64(len(l.v))+0.5) - 1
	idx = max(0, min(idx, len(l.v)-1))
	return round(float64(l.v[idx]) / float64(time.Millisecond))
}

func round(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// checkLocalTarget refuses broker addresses outside loopback and private
// networks (which include the Docker network), so the load generator cannot
// be pointed at someone else's server.
func checkLocalTarget(addr string, lookup func(context.Context, string) ([]net.IPAddr, error)) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("bad -addr %q: %w", addr, err)
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		addrs, err := lookup(ctx, host)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", host, err)
		}
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	if len(ips) == 0 {
		return fmt.Errorf("resolve %s: no addresses", host)
	}
	for _, ip := range ips {
		if !ip.IsLoopback() && !ip.IsPrivate() {
			return fmt.Errorf("refusing %s: %s is not a loopback or private address", host, ip)
		}
	}
	return nil
}
