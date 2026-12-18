// Package tirana holds the service area of AirMesh, Tirana in Albania, and a
// short list of well-known places in it.
//
// The bounds are a box about 13 km east to west and 9 km north to south over
// the city. The place coordinates come from the places' Wikipedia articles
// (see docs/DECISIONS.md D21) and are used for offline search and for naming
// the area an alert is in. Live search uses OpenStreetMap through the gateway.
package tirana

import "math"

// Service area bounds, in degrees.
const (
	MinLat = 41.290 // southern edge
	MaxLat = 41.370 // northern edge
	MinLon = 19.740 // western edge
	MaxLon = 19.900 // eastern edge
)

// Place is a named point.
type Place struct {
	Name string  `json:"name"`
	Kind string  `json:"kind"` // "square", "park", "neighbourhood", "landmark", "lake"
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// Places is a short offline gazetteer. Keep it in step with
// services/ai/src/airmesh_ai/geo.py and dashboard/src/places.ts.
var Places = []Place{
	{"Skanderbeg Square", "square", 41.32833, 19.81833},
	{"New Bazaar (Pazari i Ri)", "landmark", 41.33009, 19.82470},
	{"Fortress of Justinian", "landmark", 41.32639, 19.82194},
	{"Pyramid of Tirana", "landmark", 41.32306, 19.82139},
	{"Mother Teresa Square", "square", 41.31790, 19.82130},
	{"Grand Park of Tirana", "park", 41.31278, 19.82222},
	{"Botanical Gardens", "park", 41.31028, 19.80611},
	{"Tirana Zoo", "park", 41.30781, 19.80939},
	{"Farka Lake", "lake", 41.31472, 19.86056},
	{"Laprakë", "neighbourhood", 41.33944, 19.79444},
	{"Ali Demi", "neighbourhood", 41.32750, 19.82944},
	{"Allias", "neighbourhood", 41.34694, 19.83639},
}

// Contains reports whether lat, lon is a finite point inside the bounds.
func Contains(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) &&
		lat >= MinLat && lat <= MaxLat && lon >= MinLon && lon <= MaxLon
}

// DistanceM is the great-circle distance between two points in metres.
func DistanceM(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6_371_000.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp, dl := p2-p1, (lon2-lon1)*math.Pi/180
	h := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * r * math.Asin(math.Sqrt(math.Min(1, h)))
}
