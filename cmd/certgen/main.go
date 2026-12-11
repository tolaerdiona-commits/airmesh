// Command certgen writes a throwaway development CA and server certificate.
// The CA private key is discarded; run it again to rotate everything.
package main

import (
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
	skipIfPresent := flag.Bool("skip-if-present", false, "do nothing if server.crt already exists")
	flag.Parse()
	if *skipIfPresent {
		if _, err := os.Stat(*dir + "/server.crt"); err == nil {
			fmt.Println("certgen: certificates present, skipping")
			return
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
