package gateway

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/brokertest"
	"github.com/tolaerdiona-commits/airmesh/pkg/client"
)

func brokerClient(t *testing.T, b *brokertest.Broker, name, tok string) *client.Client {
	t.Helper()
	c, err := client.New(client.Config{
		Addr: b.Addr, TLS: b.ClientTLS(), Name: name,
		Token:      func() (string, error) { return tok, nil },
		MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func runClient(t *testing.T, c *client.Client) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	waitUntil(t, "broker connection", c.Connected)
}

// TestThroughRealBroker runs the gateway against a real broker: a report
// posted over HTTP reaches an AI-role subscriber, and an alert the AI role
// publishes reaches a browser on the stream.
func TestThroughRealBroker(t *testing.T) {
	b := brokertest.Start(t, nil)
	gwc := brokerClient(t, b, "gateway", b.Token("gateway", []string{"reports"}, []string{"alerts", "readings"}))
	g, err := New(Config{
		Bounds: testBounds, AllowedOrigins: []string{allowedOrigin},
		SessionKey: testSessionKey, Publish: gwc.Publish,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := gwc.Subscribe(ctx, TopicAlerts, "", true, g.HandleAlert); err != nil {
		t.Fatal(err)
	}
	runClient(t, gwc)
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	tg := &testGW{Gateway: g, srv: srv}

	ai := brokerClient(t, b, "ai", b.Token("ai", []string{"alerts"}, []string{"reports"}))
	got := make(chan Report, 1)
	if err := ai.Subscribe(ctx, TopicReports, "ai", true, func(_ context.Context, m client.Message) error {
		var r Report
		if err := json.Unmarshal(m.Payload, &r); err != nil {
			return err
		}
		got <- r
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	runClient(t, ai)

	tok := tg.session(t)
	resp, body := tg.report(t, tok, goodReport)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("report: %d %s", resp.StatusCode, body)
	}
	select {
	case r := <-got:
		if !strings.Contains(r.Text, "warehouse fire") {
			t.Fatalf("report %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("report did not reach the AI subscriber")
	}

	ws, _, err := dialWS(t, tg, allowedOrigin)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if m := readMsg(t, ws); string(m["type"]) != `"snapshot"` {
		t.Fatalf("first message %v", m)
	}
	a := alert("a-77", time.Now().UTC(), "Smoke near the warehouse")
	if _, err := ai.Publish(ctx, TopicAlerts, a.Payload); err != nil {
		t.Fatal(err)
	}
	if m := readMsg(t, ws); string(m["type"]) != `"alert"` || !strings.Contains(string(m["alert"]), "a-77") {
		t.Fatalf("stream message %v", m)
	}
}
