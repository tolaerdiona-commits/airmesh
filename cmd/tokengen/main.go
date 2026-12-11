// Command tokengen mints short-lived AMP tokens signed with AIRMESH_TOKEN_KEY.
//
// One-shot:  tokengen -sub sensor-1 -pub readings -ttl 1h
// Files:     tokengen -out ./tokens -every 30m   (re-mints the standard role
// tokens into files before they expire; services re-read them on reconnect)
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/auth"
)

// roles are the standard service identities and their topic permissions.
var roles = map[string]auth.Claims{
	"sensors": {Subject: "sensors", Publish: []string{"readings"}},
	"gateway": {Subject: "gateway", Publish: []string{"reports"}, Subscribe: []string{"alerts", "readings"}},
	"ai":      {Subject: "ai", Publish: []string{"alerts"}, Subscribe: []string{"readings", "reports"}},
}

func main() {
	sub := flag.String("sub", "", "subject for a one-shot token")
	pub := flag.String("pub", "", "comma-separated publish topics")
	subs := flag.String("subscribe", "", "comma-separated subscribe topics")
	ttl := flag.Duration("ttl", time.Hour, "token lifetime (max 24h)")
	out := flag.String("out", "", "write role tokens (sensors, gateway, ai) into this directory")
	every := flag.Duration("every", 0, "with -out: keep running and re-mint at this interval")
	flag.Parse()

	key, err := auth.KeyFromEnv("AIRMESH_TOKEN_KEY")
	if err != nil {
		fail(err)
	}
	if *out == "" {
		if *sub == "" {
			fail(fmt.Errorf("-sub or -out is required"))
		}
		c := auth.Claims{Subject: *sub, Publish: split(*pub), Subscribe: split(*subs), Expires: time.Now().Add(*ttl).Unix()}
		tok, err := auth.Mint(key, c, time.Now())
		if err != nil {
			fail(err)
		}
		fmt.Println(tok)
		return
	}
	if err := writeRoles(key, *out, *ttl); err != nil {
		fail(err)
	}
	if *every <= 0 {
		return
	}
	if *every >= *ttl {
		fail(fmt.Errorf("-every must be shorter than -ttl"))
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	t := time.NewTicker(*every)
	defer t.Stop()
	for {
		select {
		case <-sig:
			return
		case <-t.C:
			if err := writeRoles(key, *out, *ttl); err != nil {
				fmt.Fprintln(os.Stderr, "tokengen:", err)
			}
		}
	}
}

func writeRoles(key []byte, dir string, ttl time.Duration) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	now := time.Now()
	for name, c := range roles {
		c.Expires = now.Add(ttl).Unix()
		tok, err := auth.Mint(key, c, now)
		if err != nil {
			return err
		}
		tmp := filepath.Join(dir, name+".token.tmp")
		if err := os.WriteFile(tmp, []byte(tok+"\n"), 0o640); err != nil { //nolint:gosec // readable by the service group in compose
			return err
		}
		if err := os.Rename(tmp, filepath.Join(dir, name+".token")); err != nil {
			return err
		}
	}
	fmt.Printf("tokengen: wrote role tokens to %s, valid %s\n", dir, ttl)
	return nil
}

func split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "tokengen:", err)
	os.Exit(1)
}
