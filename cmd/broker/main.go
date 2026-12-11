// Command broker runs the AirMesh AMP broker.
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
	"syscall"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
	"github.com/tolaerdiona-commits/airmesh/internal/broker"
	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "broker:", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:7443", "AMP listen address")
	metricsAddr := flag.String("metrics-addr", "127.0.0.1:9101", "Prometheus metrics address (empty to disable)")
	dataDir := flag.String("data", "./data/broker", "directory for topic logs and cursors")
	cert := flag.String("tls-cert", "./certs/server.crt", "TLS certificate")
	key := flag.String("tls-key", "./certs/server.key", "TLS private key")
	connsPerIP := flag.Int("max-conns-per-ip", 64, "connection limit per client IP")
	rate := flag.Float64("publish-rate", 500, "publishes per second per connection")
	burst := flag.Int("publish-burst", 1000, "publish burst per connection")
	fsync := flag.Duration("fsync-interval", 100*time.Millisecond, "fsync interval for topic logs; negative fsyncs every message")
	heartbeat := flag.Duration("heartbeat", 10*time.Second, "heartbeat interval")
	flag.Parse()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	tokenKey, err := auth.KeyFromEnv("AIRMESH_TOKEN_KEY")
	if err != nil {
		return err
	}
	tlsCfg, err := tlsutil.ServerConfig(*cert, *key)
	if err != nil {
		return err
	}
	srv, err := broker.New(broker.Config{
		TLS: tlsCfg, DataDir: *dataDir, TokenKey: tokenKey,
		MaxConnsPerIP: *connsPerIP, PublishRate: *rate, PublishBurst: *burst,
		FsyncInterval: *fsync, Heartbeat: *heartbeat, Logger: logger,
	})
	if err != nil {
		return err
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", *addr)
	if err != nil {
		return err
	}
	logger.Info("broker listening", "addr", ln.Addr().String(), "data", *dataDir)

	var metricsSrv *http.Server
	if *metricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("/metrics", srv.Metrics().Handler())
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
		metricsSrv = &http.Server{Addr: *metricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func() {
			if err := metricsSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("metrics server", "err", err)
			}
		}()
	}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case s := <-sig:
		logger.Info("shutting down", "signal", s.String())
	case err := <-errCh:
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if metricsSrv != nil {
		_ = metricsSrv.Shutdown(ctx)
	}
	return srv.Shutdown(ctx)
}
