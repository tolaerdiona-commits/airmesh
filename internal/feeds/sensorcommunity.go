package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/tirana"
)

// SensorCommunity reads the latest five-minute averages of the outdoor
// particle sensors near the service area from the Sensor.Community data API.
type SensorCommunity struct {
	Base   *url.URL // e.g. https://data.sensor.community
	Area   Area
	Client Client
}

type scRecord struct {
	Timestamp string `json:"timestamp"`
	Location  struct {
		Latitude  string `json:"latitude"`
		Longitude string `json:"longitude"`
		Indoor    int    `json:"indoor"`
	} `json:"location"`
	Sensor struct {
		ID int64 `json:"id"`
	} `json:"sensor"`
	Values []struct {
		Value     string `json:"value"`
		ValueType string `json:"value_type"`
	} `json:"sensordatavalues"`
}

// radiusKm is a circle around the area's centre that covers the whole box.
func (s SensorCommunity) radiusKm() float64 {
	lat, lon := s.Area.Centre()
	d := tirana.DistanceM(lat, lon, s.Area.MaxLat, s.Area.MaxLon)
	return math.Ceil(d/1000) + 1
}

// URL is the request the feeder makes.
func (s SensorCommunity) URL() *url.URL {
	lat, lon := s.Area.Centre()
	u := *s.Base
	u.Path = strings.TrimRight(u.Path, "/") + fmt.Sprintf("/airrohr/v1/filter/area=%.4f,%.4f,%.0f", lat, lon, s.radiusKm())
	return &u
}

// Fetch returns one reading per particle sensor inside the area.
func (s SensorCommunity) Fetch(ctx context.Context) ([]Reading, error) {
	b, err := s.Client.get(ctx, s.URL())
	if err != nil {
		return nil, err
	}
	return ParseSensorCommunity(b, s.Area)
}

// ParseSensorCommunity turns a data API response into readings. Records that
// are indoors, outside the area, without both PM values or with impossible
// values are skipped. When a sensor appears twice, the newest record wins.
func ParseSensorCommunity(b []byte, area Area) ([]Reading, error) {
	var recs []scRecord
	if err := json.Unmarshal(b, &recs); err != nil {
		return nil, fmt.Errorf("sensor.community: %w", err)
	}
	best := map[int64]Reading{}
	for _, r := range recs {
		if r.Location.Indoor != 0 || r.Sensor.ID <= 0 {
			continue
		}
		lat, err1 := strconv.ParseFloat(r.Location.Latitude, 64)
		lon, err2 := strconv.ParseFloat(r.Location.Longitude, 64)
		if err1 != nil || err2 != nil || !area.Contains(lat, lon) {
			continue
		}
		ts, err := time.Parse(time.DateTime, r.Timestamp)
		if err != nil {
			continue
		}
		pm10, pm25 := math.NaN(), math.NaN()
		for _, v := range r.Values {
			f, err := strconv.ParseFloat(v.Value, 64)
			if err != nil {
				continue
			}
			switch v.ValueType {
			case "P1":
				pm10 = f
			case "P2", "PM2":
				pm25 = f
			}
		}
		if !validConc(pm25) || !validConc(pm10) {
			continue
		}
		if old, ok := best[r.Sensor.ID]; ok && !ts.After(old.TS) {
			continue
		}
		name := fmt.Sprintf("sc-%d", r.Sensor.ID)
		best[r.Sensor.ID] = Reading{
			ID: fmt.Sprintf("%s-%d", name, ts.Unix()), Sensor: name, TS: ts.UTC(),
			Lat: math.Round(lat*1e5) / 1e5, Lon: math.Round(lon*1e5) / 1e5,
			PM25: round1(pm25), PM10: round1(pm10),
			Source: SourceSensorCommunity, Kind: KindSensor,
		}
	}
	out := make([]Reading, 0, len(best))
	for _, r := range best {
		out = append(out, r)
	}
	sortReadings(out)
	return out, nil
}
