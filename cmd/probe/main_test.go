package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLoopbackHost(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:80", "[::1]:80"} {
		if err := loopbackHost(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"localhost:80", "10.0.0.1:80", "8.8.8.8:53", "example.com:80", "127.0.0.1"} {
		if err := loopbackHost(bad); err == nil {
			t.Errorf("%s: expected refusal", bad)
		}
	}
}

func TestChecks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer ok.Close()
	if err := checkHTTP(ctx, ok.URL); err != nil {
		t.Fatalf("healthy server: %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer bad.Close()
	if err := checkHTTP(ctx, bad.URL); err == nil {
		t.Fatal("503 should fail")
	}
	if err := checkHTTP(ctx, "https://127.0.0.1:1/"); err == nil {
		t.Fatal("https should be refused")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := checkTCP(ctx, addr); err != nil {
		t.Fatalf("open port: %v", err)
	}
	ln.Close()
	if err := checkTCP(ctx, addr); err == nil {
		t.Fatal("closed port should fail")
	}
}
