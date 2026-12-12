package main

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestCheckLocalTarget(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]net.IPAddr, error) {
		switch host {
		case "broker":
			return []net.IPAddr{{IP: net.ParseIP("172.18.0.3")}}, nil
		case "example.com":
			return []net.IPAddr{{IP: net.ParseIP("93.184.215.14")}}, nil
		case "mixed":
			return []net.IPAddr{{IP: net.ParseIP("10.0.0.2")}, {IP: net.ParseIP("8.8.8.8")}}, nil
		}
		return nil, errors.New("no such host")
	}
	for addr, ok := range map[string]bool{
		"127.0.0.1:7443":   true,
		"[::1]:7443":       true,
		"broker:7443":      true,
		"192.168.1.5:7443": true,
		"example.com:7443": false,
		"mixed:7443":       false,
		"8.8.8.8:7443":     false,
		"nowhere:7443":     false,
		"no-port":          false,
	} {
		err := checkLocalTarget(addr, lookup)
		if (err == nil) != ok {
			t.Errorf("%s: err=%v, want ok=%v", addr, err, ok)
		}
	}
}
