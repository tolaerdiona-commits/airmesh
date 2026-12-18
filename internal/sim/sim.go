// Package sim generates synthetic air-quality sensor readings for the
// simulated mode. The sensors and their values are made up; they are placed
// over the Tirana service area and every reading is marked with the source
// "simulated", so the dashboard can say plainly that they are not real.
package sim

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/tirana"
)

// Area the simulated sensors are spread over: the Tirana service area.
const (
	MinLat = tirana.MinLat
	MaxLat = tirana.MaxLat
	MinLon = tirana.MinLon
	MaxLon = tirana.MaxLon
)

// Reading sources and kinds. A "sensor" reading is a measurement at a point;
// a "model" reading is a modelled value for the area around a point.
const (
	SourceSimulated = "simulated"
	KindSensor      = "sensor"
	KindModel       = "model"
)

// Reading is one sensor sample. Concentrations are in µg/m³.
type Reading struct {
	ID     string    `json:"id"`
	Sensor string    `json:"sensor"`
	TS     time.Time `json:"ts"`
	Lat    float64   `json:"lat"`
	Lon    float64   `json:"lon"`
	PM25   float64   `json:"pm25"`
	PM10   float64   `json:"pm10"`
	NO2    float64   `json:"no2"`
	O3     float64   `json:"o3"`
	Source string    `json:"source"`
	Kind   string    `json:"kind"`
}

// Sensor is a simulated station. Its methods are safe for concurrent use.
type Sensor struct {
	mu       sync.Mutex
	Name     string
	Lat, Lon float64
	base     [4]float64
	seq      uint64
	spike    float64 // extra PM2.5 while a spike lasts
	spikeTTL int
	rng      *rand.Rand
}

// NewSensors places n sensors on a jittered grid, deterministically for seed.
func NewSensors(n int, seed uint64) []*Sensor {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) //nolint:gosec // simulation only
	cols := int(math.Ceil(math.Sqrt(float64(n) * 1.5)))
	rows := (n + cols - 1) / cols
	out := make([]*Sensor, n)
	for i := range out {
		r, c := i/cols, i%cols
		lat := MinLat + (float64(r)+0.5+0.3*(rng.Float64()-0.5))*(MaxLat-MinLat)/float64(rows)
		lon := MinLon + (float64(c)+0.5+0.3*(rng.Float64()-0.5))*(MaxLon-MinLon)/float64(cols)
		out[i] = &Sensor{
			Name: fmt.Sprintf("s-%04d", i), Lat: round(lat, 5), Lon: round(lon, 5),
			base: [4]float64{6 + rng.Float64()*8, 12 + rng.Float64()*14, 10 + rng.Float64()*25, 30 + rng.Float64()*40},
			rng:  rand.New(rand.NewPCG(seed+uint64(i)+1, uint64(i))), //nolint:gosec // simulation only
		}
	}
	return out
}

// StartSpike raises this sensor's PM2.5 by extra µg/m³ for the next n readings.
func (s *Sensor) StartSpike(extra float64, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spike, s.spikeTTL = extra, n
}

// Next returns the next reading at time now.
func (s *Sensor) Next(now time.Time) Reading {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	hour := float64(now.Hour()) + float64(now.Minute())/60
	// Two traffic peaks a day for PM and NO2; ozone peaks in the afternoon.
	traffic := 1 + 0.35*math.Exp(-sq(hour-8.5)/3) + 0.3*math.Exp(-sq(hour-18)/3)
	sun := 1 + 0.4*math.Exp(-sq(hour-15)/6)
	noise := func() float64 { return 1 + 0.08*s.rng.NormFloat64() }
	pm25 := s.base[0]*traffic*noise() + s.spike
	pm10 := s.base[1]*traffic*noise() + s.spike*1.3
	if s.spikeTTL > 0 {
		s.spikeTTL--
		if s.spikeTTL == 0 {
			s.spike = 0
		}
	}
	return Reading{
		ID: fmt.Sprintf("%s-%d", s.Name, s.seq), Sensor: s.Name, TS: now.UTC(),
		Lat: s.Lat, Lon: s.Lon,
		PM25: round(math.Max(0, pm25), 1), PM10: round(math.Max(0, pm10), 1),
		NO2: round(math.Max(0, s.base[2]*traffic*noise()), 1), O3: round(math.Max(0, s.base[3]*sun*noise()), 1),
		Source: SourceSimulated, Kind: KindSensor,
	}
}

// JSON encodes r.
func (r Reading) JSON() []byte {
	b, _ := json.Marshal(r) //nolint:errchkjson // plain struct, cannot fail
	return b
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func sq(x float64) float64 { return x * x }
