package feeds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// OpenMeteo reads the CAMS model's current values on a grid of points over
// the area from the Open-Meteo air quality API.
type OpenMeteo struct {
	Base       *url.URL // e.g. https://air-quality-api.open-meteo.com
	Area       Area
	Rows, Cols int
	Client     Client
}

// Point is one grid point with its sensor name.
type Point struct {
	Name     string
	Lat, Lon float64
}

// Grid returns the points, at the centres of Rows by Cols cells.
func (o OpenMeteo) Grid() []Point {
	out := make([]Point, 0, o.Rows*o.Cols)
	for r := range o.Rows {
		for c := range o.Cols {
			lat := o.Area.MinLat + (float64(r)+0.5)*(o.Area.MaxLat-o.Area.MinLat)/float64(o.Rows)
			lon := o.Area.MinLon + (float64(c)+0.5)*(o.Area.MaxLon-o.Area.MinLon)/float64(o.Cols)
			out = append(out, Point{
				Name: fmt.Sprintf("om-r%dc%d", r, c),
				Lat:  math.Round(lat*1e4) / 1e4, Lon: math.Round(lon*1e4) / 1e4,
			})
		}
	}
	return out
}

// URL is the request the feeder makes: every grid point in one call.
func (o OpenMeteo) URL() *url.URL {
	var lats, lons []string
	for _, p := range o.Grid() {
		lats = append(lats, strconv.FormatFloat(p.Lat, 'f', 4, 64))
		lons = append(lons, strconv.FormatFloat(p.Lon, 'f', 4, 64))
	}
	u := *o.Base
	u.Path = strings.TrimRight(u.Path, "/") + "/v1/air-quality"
	q := url.Values{}
	q.Set("latitude", strings.Join(lats, ","))
	q.Set("longitude", strings.Join(lons, ","))
	q.Set("current", "pm2_5,pm10,nitrogen_dioxide,ozone")
	q.Set("timezone", "GMT")
	u.RawQuery = q.Encode()
	return &u
}

type omLocation struct {
	Current map[string]json.RawMessage `json:"current"`
}

// Fetch returns one model reading per grid point.
func (o OpenMeteo) Fetch(ctx context.Context) ([]Reading, error) {
	b, err := o.Client.get(ctx, o.URL())
	if err != nil {
		return nil, err
	}
	return ParseOpenMeteo(b, o.Grid())
}

// ParseOpenMeteo turns a response into readings, in the order of grid. The
// API answers a list for several points and a single object for one. A
// point with a missing PM value is skipped; missing gases are left out.
func ParseOpenMeteo(b []byte, grid []Point) ([]Reading, error) {
	var locs []omLocation
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		var one omLocation
		if err := json.Unmarshal(b, &one); err != nil {
			return nil, fmt.Errorf("open-meteo: %w", err)
		}
		locs = []omLocation{one}
	} else if err := json.Unmarshal(b, &locs); err != nil {
		return nil, fmt.Errorf("open-meteo: %w", err)
	}
	if len(locs) != len(grid) {
		return nil, fmt.Errorf("open-meteo: %d locations for %d points", len(locs), len(grid))
	}
	var out []Reading
	for i, l := range locs {
		var tsRaw string
		if err := json.Unmarshal(l.Current["time"], &tsRaw); err != nil {
			continue
		}
		ts, err := time.Parse("2006-01-02T15:04", tsRaw)
		if err != nil {
			continue
		}
		num := func(k string) (float64, bool) {
			var v *float64
			if json.Unmarshal(l.Current[k], &v) != nil || v == nil || !validConc(*v) {
				return 0, false
			}
			return *v, true
		}
		pm25, ok1 := num("pm2_5")
		pm10, ok2 := num("pm10")
		if !ok1 || !ok2 {
			continue
		}
		p := grid[i]
		r := Reading{
			ID: fmt.Sprintf("%s-%d", p.Name, ts.Unix()), Sensor: p.Name, TS: ts.UTC(),
			Lat: p.Lat, Lon: p.Lon, PM25: round1(pm25), PM10: round1(pm10),
			Source: SourceOpenMeteo, Kind: KindModel,
		}
		if v, ok := num("nitrogen_dioxide"); ok {
			r.NO2 = ptr(round1(v))
		}
		if v, ok := num("ozone"); ok {
			r.O3 = ptr(round1(v))
		}
		out = append(out, r)
	}
	return out, nil
}

func sortReadings(rs []Reading) {
	slices.SortFunc(rs, func(a, b Reading) int { return strings.Compare(a.Sensor, b.Sensor) })
}
