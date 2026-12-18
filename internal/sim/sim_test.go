package sim

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSensorsInsideCityAndDeterministic(t *testing.T) {
	a, b := NewSensors(500, 7), NewSensors(500, 7)
	for i, s := range a {
		if s.Lat < MinLat || s.Lat > MaxLat || s.Lon < MinLon || s.Lon > MaxLon {
			t.Fatalf("sensor %s outside city: %v,%v", s.Name, s.Lat, s.Lon)
		}
		if s.Lat != b[i].Lat || s.Lon != b[i].Lon {
			t.Fatal("not deterministic for the same seed")
		}
	}
}

func TestReadingsAndSpike(t *testing.T) {
	s := NewSensors(1, 1)[0]
	now := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	r := s.Next(now)
	if r.PM25 <= 0 || r.PM25 > 40 || r.Sensor != "s-0000" || r.ID != "s-0000-1" || r.Source != "simulated" || r.Kind != "sensor" {
		t.Fatalf("unexpected baseline reading %+v", r)
	}
	s.StartSpike(150, 2)
	if r := s.Next(now); r.PM25 < 140 {
		t.Fatalf("spike not applied: %v", r.PM25)
	}
	s.Next(now)
	if r := s.Next(now); r.PM25 > 60 {
		t.Fatalf("spike did not end: %v", r.PM25)
	}
	var back Reading
	if err := json.Unmarshal(r.JSON(), &back); err != nil || back.ID != r.ID {
		t.Fatalf("json round trip: %v", err)
	}
}
