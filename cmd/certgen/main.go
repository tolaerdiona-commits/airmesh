// Command certgen writes a throwaway development CA and server certificate.
// The CA private key is discarded; run it again to rotate everything.
package main

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
)

func main() {
	dir := flag.String("out", "./certs", "output directory")
	hosts := flag.String("hosts", "localhost,127.0.0.1,::1,broker", "comma-separated DNS names and IPs")
	validFor := flag.Duration("valid-for", 30*24*time.Hour, "certificate lifetime")
	skipIfPresent := flag.Bool("skip-if-present", false, "do nothing if server.crt exists and is valid for at least -min-remaining")
	minRemaining := flag.Duration("min-remaining", 7*24*time.Hour, "with -skip-if-present: regenerate when the certificate expires sooner than this")
	flag.Parse()
	if *skipIfPresent {
		left, err := remaining(*dir+"/server.crt", time.Now())
		switch {
		case err == nil && left >= *minRemaining:
			fmt.Println("certgen: certificates present, skipping")
			return
		case err == nil:
			fmt.Println("certgen: certificate expires soon, regenerating")
		case !errors.Is(err, os.ErrNotExist):
			fmt.Println("certgen: existing certificate unusable, regenerating:", err)
		}
	}
	certs, err := tlsutil.GenerateDev(strings.Split(*hosts, ","), *validFor)
	if err == nil {
		err = certs.WriteDir(*dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "certgen:", err)
		os.Exit(1)
	}
	fmt.Println("certgen: wrote", *dir)
}

// remaining reports how long the certificate in path stays valid.
func remaining(path string, now time.Time) (time.Duration, error) {
	data, err := os.ReadFile(path) //nolint:gosec // path comes from the operator's -out flag
	if err != nil {
		return 0, err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return 0, errors.New("no PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return 0, err
	}
	return cert.NotAfter.Sub(now), nil
}
