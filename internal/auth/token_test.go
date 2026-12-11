package auth

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

var testKey = bytes.Repeat([]byte("k"), 32) // test-only-key

func TestMintVerify(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	tok, err := Mint(testKey, Claims{Subject: "sensor-1", Publish: []string{"readings"}, Expires: now.Add(time.Hour).Unix()}, now)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Verify(testKey, tok, now)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "sensor-1" || !c.CanPublish("readings") || c.CanPublish("alerts") || c.CanSubscribe("readings") {
		t.Fatalf("claims: %+v", c)
	}
}

func TestVerifyRejects(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	good, _ := Mint(testKey, Claims{Subject: "s", Expires: now.Add(time.Hour).Unix()}, now)
	payload, sig, _ := strings.Cut(good, ".")
	other := bytes.Repeat([]byte("x"), 32)
	cases := []struct {
		name  string
		token string
		key   []byte
		at    time.Time
		want  error
	}{
		{"empty", "", testKey, now, ErrMalformed},
		{"no dot", payload, testKey, now, ErrMalformed},
		{"two dots", good + ".x", testKey, now, ErrMalformed},
		{"bad base64 sig", payload + ".!!!", testKey, now, ErrMalformed},
		{"wrong key", good, other, now, ErrSignature},
		{"tampered payload", "f" + payload[1:] + "." + sig, testKey, now, ErrSignature},
		{"expired", good, testKey, now.Add(2 * time.Hour), ErrExpired},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Verify(c.key, c.token, c.at); !errors.Is(err, c.want) {
				t.Fatalf("got %v want %v", err, c.want)
			}
		})
	}
}

func TestLifetimeLimits(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	if _, err := Mint(testKey, Claims{Subject: "s", Expires: now.Add(48 * time.Hour).Unix()}, now); !errors.Is(err, ErrLifetime) {
		t.Fatalf("mint long-lived: %v", err)
	}
	// A token minted far in the future (forged clock) is refused at verify.
	tok, _ := Mint(testKey, Claims{Subject: "s", Expires: now.Add(47 * time.Hour).Unix()}, now.Add(24*time.Hour))
	if _, err := Verify(testKey, tok, now); !errors.Is(err, ErrLifetime) {
		t.Fatalf("verify long-lived: %v", err)
	}
	if _, err := Mint([]byte("short"), Claims{Subject: "s", Expires: now.Unix()}, now); err == nil {
		t.Fatal("short key accepted")
	}
}

func TestWildcard(t *testing.T) {
	c := Claims{Subscribe: []string{"read*"}}
	if !c.CanSubscribe("readings") || c.CanSubscribe("alerts") {
		t.Fatal("wildcard match wrong")
	}
}

func TestKeyFromEnv(t *testing.T) {
	t.Setenv("K1", base64.StdEncoding.EncodeToString(testKey))
	if k, err := KeyFromEnv("K1"); err != nil || !bytes.Equal(k, testKey) {
		t.Fatalf("%v", err)
	}
	t.Setenv("K2", base64.StdEncoding.EncodeToString([]byte("short")))
	if _, err := KeyFromEnv("K2"); err == nil {
		t.Fatal("short key accepted")
	}
	t.Setenv("K3", "")
	if _, err := KeyFromEnv("K3"); err == nil {
		t.Fatal("empty key accepted")
	}
}
