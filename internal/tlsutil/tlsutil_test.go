package tlsutil

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGenerateDevAndConfigs(t *testing.T) {
	dir := t.TempDir()
	certs, err := GenerateDev([]string{"localhost", "127.0.0.1", "broker"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := certs.WriteDir(dir); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "server.key"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("server.key mode %v %v", st.Mode().Perm(), err)
	}
	srv, err := ServerConfig(filepath.Join(dir, "server.crt"), filepath.Join(dir, "server.key"))
	if err != nil || srv.MinVersion != tls.VersionTLS13 {
		t.Fatalf("server config: %v", err)
	}
	cli, err := ClientConfig(filepath.Join(dir, "ca.crt"), "broker")
	if err != nil || cli.MinVersion != tls.VersionTLS13 || cli.InsecureSkipVerify {
		t.Fatalf("client config: %v", err)
	}
	block, _ := pem.Decode(certs.ServerCertPEM)
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: cli.RootCAs, DNSName: "broker"}); err != nil {
		t.Fatalf("leaf does not verify for broker: %v", err)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: cli.RootCAs, DNSName: "evil.example"}); err == nil {
		t.Fatal("leaf verified for a name it does not cover")
	}
}
