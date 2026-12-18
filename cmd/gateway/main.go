// Command gateway serves the AirMesh REST API and live WebSocket stream, and
// bridges them to the AMP broker.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
	"github.com/tolaerdiona-commits/airmesh/internal/gateway"
	"github.com/tolaerdiona-commits/airmesh/internal/metrics"
	"github.com/tolaerdiona-commits/airmesh/internal/tirana"
	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
	"github.com/tolaerdiona-commits/airmesh/pkg/client"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gateway:", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	metricsAddr := flag.String("metrics-addr", "127.0.0.1:9102", "Prometheus metrics address (empty to disable)")
	brokerAddr := flag.String("broker", "127.0.0.1:7443", "broker address")
	ca := flag.String("ca", "./certs/ca.crt", "CA certificate that signed the broker's certificate")
	serverName := flag.String("server-name", "localhost", "broker certificate name to verify")
	tokenFile := flag.String("token-file", "./tokens/gateway.token", "broker token for the gateway role (re-read on every reconnect)")
	tlsCert := flag.String("tls-cert", "", "serve HTTPS with this certificate (TLS 1.3); empty serves plain HTTP")
	tlsKey := flag.String("tls-key", "", "private key for -tls-cert")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	sessionKey, err := auth.KeyFromEnv("AIRMESH_SESSION_KEY")
	if err != nil {
		return err
	}
	var origins []string
	for _, o := range strings.Split(os.Getenv("AIRMESH_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	brokerTLS, err := tlsutil.ClientConfig(*ca, *serverName)
	if err != nil {
		return err
	}
	bc, err := client.New(client.Config{
		Addr: *brokerAddr, TLS: brokerTLS, Name: "gateway", Logger: logger,
		Token: func() (string, error) {
			b, err := os.ReadFile(*tokenFile) //nolint:gosec // operator-supplied path
			return strings.TrimSpace(string(b)), err
		},
	})
	if err != nil {
		return err
	}
	reg := metrics.NewRegistry()
	bounds := gateway.Bounds{MinLat: tirana.MinLat, MaxLat: tirana.MaxLat, MinLon: tirana.MinLon, MaxLon: tirana.MaxLon}
	// Place search adds OpenStreetMap results when a geocoder is set, for
	// example https://nominatim.openstreetmap.org. Off when empty.
	var geocoder *gateway.Nominatim
	if u := strings.TrimSpace(os.Getenv("AIRMESH_GEOCODER_URL")); u != "" {
		ua := strings.TrimSpace(os.Getenv("AIRMESH_USER_AGENT"))
		if ua == "" {
			ua = "AirMesh/0.12 (open-source air quality dashboard for Tirana)"
		}
		if geocoder, err = gateway.NewNominatim(u, bounds, ua); err != nil {
			return err
		}
	}
	gw, err := gateway.New(gateway.Config{
		Bounds:         bounds,
		Geocoder:       geocoder,
		AllowedOrigins: origins,
		SessionKey:     sessionKey,
		Publish:        bc.Publish,
		Logger:         logger,
		Metrics:        reg,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := bc.Subscribe(ctx, gateway.TopicAlerts, "", true, gw.HandleAlert); err != nil {
		return err
	}
	if err := bc.Subscribe(ctx, gateway.TopicReadings, "", false, gw.HandleReading); err != nil {
		return err
	}
	go func() {
		if err := bc.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("broker client stopped", "err", err)
		}
	}()
	go gw.Run(ctx)

	srv := &http.Server{
		Handler:           gw.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	if *tlsCert != "" {
		if srv.TLSConfig, err = tlsutil.ServerConfig(*tlsCert, *tlsKey); err != nil {
			return err
		}
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *addr)
	if err != nil {
		return err
	}
	logger.Info("gateway listening", "addr", ln.Addr().String(), "tls", *tlsCert != "", "origins", origins)

	var metricsSrv *http.Server
	if *metricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("/metrics", reg.Handler())
		metricsSrv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		mln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *metricsAddr)
		if err != nil {
			return err
		}
		go func() { _ = metricsSrv.Serve(mln) }()
	}

	errCh := make(chan error, 1)
	go func() {
		if srv.TLSConfig != nil {
			errCh <- srv.ServeTLS(ln, "", "")
		} else {
			errCh <- srv.Serve(ln)
		}
	}()
	select {
	case <-ctx.Done():
		logger.Info("shutting down")
	case err := <-errCh:
		return err
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if metricsSrv != nil {
		_ = metricsSrv.Shutdown(sctx)
	}
	return srv.Shutdown(sctx)
}
