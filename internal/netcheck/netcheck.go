// Package netcheck refuses broker addresses that are not on this machine or
// a private network, so tools that publish load or data cannot be pointed at
// someone else's server by mistake.
package netcheck

import (
	"context"
	"fmt"
	"net"
	"time"
)

// LocalTarget checks that addr (host:port) resolves only to loopback or
// private addresses.
func LocalTarget(addr string, lookup func(context.Context, string) ([]net.IPAddr, error)) error {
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
