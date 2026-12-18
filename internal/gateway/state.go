package gateway

import (
	"slices"
	"sync"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/aqi"
)

// SensorView is the latest state of one sensor as shown to browsers.
type SensorView struct {
	Sensor   string       `json:"sensor"`
	TS       time.Time    `json:"ts"`
	Lat      float64      `json:"lat"`
	Lon      float64      `json:"lon"`
	PM25     float64      `json:"pm25"`
	PM10     float64      `json:"pm10"`
	NO2      *float64     `json:"no2,omitempty"`
	O3       *float64     `json:"o3,omitempty"`
	AQI      int          `json:"aqi"`
	Category aqi.Category `json:"category"`
	Source   string       `json:"source"`
	Kind     string       `json:"kind"`
}

// state holds the latest sensor values and recent alerts in memory.
type state struct {
	mu         sync.Mutex
	maxSensors int
	maxAlerts  int
	sensors    map[string]*SensorView
	dirty      map[string]struct{}
	alerts     map[string]*Alert
}

func newState(maxSensors, maxAlerts int) *state {
	return &state{
		maxSensors: maxSensors, maxAlerts: maxAlerts,
		sensors: map[string]*SensorView{}, dirty: map[string]struct{}{}, alerts: map[string]*Alert{},
	}
}

// putReading records r. It reports false if r is older than what is stored
// or the sensor table is full.
func (s *state) putReading(r *Reading) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.sensors[r.Sensor]
	if ok && !r.TS.After(cur.TS) {
		return false
	}
	if !ok && len(s.sensors) >= s.maxSensors {
		return false
	}
	idx, cat := aqi.FromPM25(r.PM25)
	s.sensors[r.Sensor] = &SensorView{
		Sensor: r.Sensor, TS: r.TS, Lat: r.Lat, Lon: r.Lon,
		PM25: r.PM25, PM10: r.PM10, NO2: r.NO2, O3: r.O3, AQI: idx, Category: cat,
		Source: r.Source, Kind: r.Kind,
	}
	s.dirty[r.Sensor] = struct{}{}
	return true
}

// takeDirty returns the sensors that changed since the last call.
func (s *state) takeDirty() []SensorView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SensorView, 0, len(s.dirty))
	for id := range s.dirty {
		out = append(out, *s.sensors[id])
	}
	clear(s.dirty)
	slices.SortFunc(out, func(a, b SensorView) int { return compareStrings(a.Sensor, b.Sensor) })
	return out
}

// putAlert stores a, replacing an older version with the same id. It reports
// whether anything changed. When full, the least recently updated alert goes.
func (s *state) putAlert(a *Alert) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.alerts[a.ID]; ok && !a.Updated.After(cur.Updated) {
		return false
	}
	s.alerts[a.ID] = a
	for len(s.alerts) > s.maxAlerts {
		var oldest *Alert
		for _, x := range s.alerts {
			if oldest == nil || x.Updated.Before(oldest.Updated) {
				oldest = x
			}
		}
		delete(s.alerts, oldest.ID)
		if oldest == a {
			return false
		}
	}
	return true
}

func (s *state) sensorList() []SensorView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SensorView, 0, len(s.sensors))
	for _, v := range s.sensors {
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b SensorView) int { return compareStrings(a.Sensor, b.Sensor) })
	return out
}

// alertList returns up to limit alerts, most recently updated first.
func (s *state) alertList(limit int) []Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Alert, 0, len(s.alerts))
	for _, a := range s.alerts {
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b Alert) int {
		if c := b.Updated.Compare(a.Updated); c != 0 {
			return c
		}
		return compareStrings(a.ID, b.ID)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
