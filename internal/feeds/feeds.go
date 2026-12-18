// Package feeds reads real air quality data for the service area from public
// sources that need no account or key, and turns it into AirMesh readings:
//
//   - Sensor.Community: measurements from volunteer low-cost particle sensors
//     (PM2.5 and PM10), averaged over the last five minutes by the source.
//   - Open-Meteo: the CAMS European air quality model (about 11 km cells),
//     for PM2.5, PM10, NO2 and O3, refreshed hourly.
//
// Every reading keeps its source and kind ("sensor" or "model") so nothing
// downstream can mistake a modelled value for a measurement.
package feeds

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/sim"
)

// Source names, as they appear in readings.
const (
	SourceSensorCommunity = "sensor.community"
	SourceOpenMeteo       = "open-meteo"
)

// MaxBody caps how much of an upstream response is read.
const MaxBody = 4 << 20

const maxConcentration = 10000

// Area is the box readings must fall in.
type Area struct{ MinLat, MaxLat, MinLon, MaxLon float64 }

// Contains reports whether lat, lon is a finite point inside a.
func (a Area) Contains(lat, lon float64) bool {
	return finite(lat) && finite(lon) && lat >= a.MinLat && lat <= a.MaxLat && lon >= a.MinLon && lon <= a.MaxLon
}

// Centre returns the middle of a.
func (a Area) Centre() (lat, lon float64) {
	return (a.MinLat + a.MaxLat) / 2, (a.MinLon + a.MaxLon) / 2
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

func validConc(v float64) bool { return finite(v) && v >= 0 && v <= maxConcentration }

// Reading is what the feeder publishes; it matches sim.Reading's JSON with
// optional gases.
type Reading struct {
	ID     string    `json:"id"`
	Sensor string    `json:"sensor"`
	TS     time.Time `json:"ts"`
	Lat    float64   `json:"lat"`
	Lon    float64   `json:"lon"`
	PM25   float64   `json:"pm25"`
	PM10   float64   `json:"pm10"`
	NO2    *float64  `json:"no2,omitempty"`
	O3     *float64  `json:"o3,omitempty"`
	Source string    `json:"source"`
	Kind   string    `json:"kind"`
}

// Client fetches JSON from an upstream with a timeout, a size cap and an
// identifying User-Agent, as the sources' usage policies ask.
type Client struct {
	HTTP      *http.Client
	UserAgent string
}

var errStatus = errors.New("upstream returned an error status")

func (c Client) get(ctx context.Context, u *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("%w: %s %d", errStatus, u.Host, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxBody {
		return nil, fmt.Errorf("%s: response larger than %d bytes", u.Host, MaxBody)
	}
	return b, nil
}

// KindSensor and KindModel re-export the simulator's kinds.
const (
	KindSensor = sim.KindSensor
	KindModel  = sim.KindModel
)

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func ptr(v float64) *float64 { return &v }
