// Command probe is a container health check for the distroless images,
// which have no shell or curl. It checks one address on the loopback
// interface and exits 0 if it answers, 1 otherwise.
//
//	probe -http http://127.0.0.1:9101/metrics
//	probe -tcp 127.0.0.1:7443
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"
)

func main() {
	httpURL := flag.String("http", "", "GET this loopback URL and expect a 2xx status")
	tcpAddr := flag.String("tcp", "", "open a TCP connection to this loopback address")
	timeout := flag.Duration("timeout", 2*time.Second, "overall time limit")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	var err error
	switch {
	case *httpURL != "" && *tcpAddr == "":
		err = checkHTTP(ctx, *httpURL)
	case *tcpAddr != "" && *httpURL == "":
		err = checkTCP(ctx, *tcpAddr)
	default:
		err = errors.New("give exactly one of -http or -tcp")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "probe:", err)
		os.Exit(1)
	}
}

// loopbackHost refuses anything but a literal loopback address, so the
// probe cannot be pointed at another host.
func loopbackHost(hostport string) error {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("%q is not a loopback IP", host)
	}
	return nil
}

func checkHTTP(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" {
		return errors.New("only http URLs are supported")
	}
	if err := loopbackHost(u.Host); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

func checkTCP(ctx context.Context, addr string) error {
	if err := loopbackHost(addr); err != nil {
		return err
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	return c.Close()
}
