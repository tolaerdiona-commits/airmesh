package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/feeds"
)

func TestPublishesEachReadingOnce(t *testing.T) {
	var got [][]byte
	p := &publisher{
		pub: func(_ context.Context, topic string, b []byte) (uint64, error) {
			if topic != "readings" {
				t.Fatalf("topic %s", topic)
			}
			got = append(got, b)
			return uint64(len(got)), nil
		},
		log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		last: map[string]time.Time{},
	}
	t0 := time.Date(2026, 12, 18, 20, 55, 0, 0, time.UTC)
	r := feeds.Reading{ID: "sc-1-1", Sensor: "sc-1", TS: t0, Lat: 41.33, Lon: 19.82, PM25: 10, PM10: 15,
		Source: "sensor.community", Kind: "sensor"}
	if n := p.publish(t.Context(), []feeds.Reading{r}); n != 1 {
		t.Fatalf("published %d", n)
	}
	if n := p.publish(t.Context(), []feeds.Reading{r}); n != 0 {
		t.Fatalf("published the same reading again")
	}
	r.TS = t0.Add(5 * time.Minute)
	if n := p.publish(t.Context(), []feeds.Reading{r}); n != 1 {
		t.Fatalf("a newer reading was not published")
	}
	var back map[string]any
	if err := json.Unmarshal(got[0], &back); err != nil || back["source"] != "sensor.community" || back["kind"] != "sensor" {
		t.Fatalf("payload %s", got[0])
	}
	if _, ok := back["no2"]; ok {
		t.Fatal("a missing gas must be left out, not sent as 0")
	}
}

func TestOptionChecks(t *testing.T) {
	base := options{addr: "127.0.0.1:7443", scEvery: 5 * time.Minute, omEvery: 30 * time.Minute, rows: 3, cols: 4,
		scURL: "https://data.sensor.community", omURL: "https://air-quality-api.open-meteo.com"}
	for name, change := range map[string]func(*options){
		"plain http":    func(o *options) { o.scURL = "http://data.sensor.community" },
		"query in url":  func(o *options) { o.omURL = "https://air-quality-api.open-meteo.com/?x=1" },
		"too fast":      func(o *options) { o.scEvery = time.Minute },
		"too many grid": func(o *options) { o.rows, o.cols = 10, 10 },
		"both disabled": func(o *options) { o.scURL, o.omURL = "", "" },
		"public broker": func(o *options) { o.addr = "8.8.8.8:7443" },
	} {
		o := base
		change(&o)
		err := run(o)
		if err == nil || strings.Contains(err.Error(), "certificate") {
			t.Errorf("%s: err = %v, want an option error", name, err)
		}
	}
}
