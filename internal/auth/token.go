// Package auth mints and verifies short-lived HMAC-SHA256 signed tokens with
// topic permissions. See docs/PROTOCOL.md, section Tokens.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// MaxLifetime is the longest validity a token may have.
const MaxLifetime = 24 * time.Hour

// MinKeyLen is the minimum signing key length in bytes.
const MinKeyLen = 32

// clockSkew is tolerated between minting and verifying hosts.
const clockSkew = 2 * time.Minute

// Errors returned by Verify.
var (
	ErrMalformed = errors.New("auth: malformed token")
	ErrSignature = errors.New("auth: bad signature")
	ErrExpired   = errors.New("auth: token expired")
	ErrLifetime  = errors.New("auth: token lifetime too long")
)

// Claims are the signed contents of a token.
type Claims struct {
	Subject   string   `json:"sub"`
	Publish   []string `json:"pub,omitempty"`
	Subscribe []string `json:"sub_topics,omitempty"`
	Expires   int64    `json:"exp"`
}

var b64 = base64.RawURLEncoding

// KeyFromEnv reads a base64 signing key from the named environment variable.
func KeyFromEnv(name string) ([]byte, error) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return nil, fmt.Errorf("auth: %s is not set", name)
	}
	key, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, fmt.Errorf("auth: %s is not valid base64: %w", name, err)
	}
	if len(key) < MinKeyLen {
		return nil, fmt.Errorf("auth: %s must decode to at least %d bytes", name, MinKeyLen)
	}
	return key, nil
}

// Mint signs claims. It refuses keys that are too short and lifetimes above
// MaxLifetime.
func Mint(key []byte, c Claims, now time.Time) (string, error) {
	if len(key) < MinKeyLen {
		return "", errors.New("auth: signing key too short")
	}
	if c.Subject == "" {
		return "", errors.New("auth: empty subject")
	}
	if time.Unix(c.Expires, 0).Sub(now) > MaxLifetime {
		return "", ErrLifetime
	}
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	payload := b64.EncodeToString(body)
	return payload + "." + b64.EncodeToString(sign(key, payload)), nil
}

func sign(key []byte, payload string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// Verify checks the signature in constant time, then the expiry and maximum
// lifetime, and returns the claims.
func Verify(key []byte, token string, now time.Time) (Claims, error) {
	payload, sigText, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sigText == "" || strings.Contains(sigText, ".") {
		return Claims{}, ErrMalformed
	}
	sig, err := b64.DecodeString(sigText)
	if err != nil {
		return Claims{}, ErrMalformed
	}
	if !hmac.Equal(sig, sign(key, payload)) {
		return Claims{}, ErrSignature
	}
	body, err := b64.DecodeString(payload)
	if err != nil {
		return Claims{}, ErrMalformed
	}
	var c Claims
	if err := json.Unmarshal(body, &c); err != nil || c.Subject == "" {
		return Claims{}, ErrMalformed
	}
	exp := time.Unix(c.Expires, 0)
	if !now.Before(exp.Add(clockSkew)) {
		return Claims{}, ErrExpired
	}
	if exp.Sub(now) > MaxLifetime+clockSkew {
		return Claims{}, ErrLifetime
	}
	return c, nil
}

// CanPublish reports whether the claims allow publishing to topic.
func (c Claims) CanPublish(topic string) bool { return match(c.Publish, topic) }

// CanSubscribe reports whether the claims allow subscribing to topic.
func (c Claims) CanSubscribe(topic string) bool { return match(c.Subscribe, topic) }

func match(patterns []string, topic string) bool {
	for _, p := range patterns {
		if prefix, ok := strings.CutSuffix(p, "*"); ok {
			if strings.HasPrefix(topic, prefix) {
				return true
			}
		} else if p == topic {
			return true
		}
	}
	return false
}
