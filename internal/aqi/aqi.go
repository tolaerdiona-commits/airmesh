// Package aqi converts a PM2.5 concentration to the US EPA Air Quality Index.
//
// Breakpoints are the 2024 revision (40 CFR Part 58, Appendix G, Table 2,
// effective 2024-05-06). The regulation lists the Hazardous band as "225.5 and
// above"; the upper end used here (AQI 500 at 325.4 µg/m³) follows EPA's
// technical assistance document and is documented in docs/DECISIONS.md.
//
// The index is computed from whatever concentration it is given. EPA's AQI is
// defined on 24-hour averages; AirMesh shows it on the latest reading as an
// indication only, and says so in the dashboard.
package aqi

import "math"

// Category is an AQI band.
type Category string

// AQI categories.
const (
	Good           Category = "good"
	Moderate       Category = "moderate"
	SensitiveGroup Category = "unhealthy_sensitive"
	Unhealthy      Category = "unhealthy"
	VeryUnhealthy  Category = "very_unhealthy"
	Hazardous      Category = "hazardous"
)

type band struct {
	cLo, cHi float64
	iLo, iHi int
	cat      Category
}

var pm25 = []band{
	{0.0, 9.0, 0, 50, Good},
	{9.1, 35.4, 51, 100, Moderate},
	{35.5, 55.4, 101, 150, SensitiveGroup},
	{55.5, 125.4, 151, 200, Unhealthy},
	{125.5, 225.4, 201, 300, VeryUnhealthy},
	{225.5, 325.4, 301, 500, Hazardous},
}

// FromPM25 returns the AQI and category for a PM2.5 concentration in µg/m³.
// The concentration is truncated to one decimal as the regulation requires.
// Negative or non-finite input returns 0 and Good; values above the table
// return 500 and Hazardous.
func FromPM25(c float64) (int, Category) {
	if math.IsNaN(c) || c <= 0 {
		return 0, Good
	}
	if math.IsInf(c, 1) {
		return 500, Hazardous
	}
	c = math.Trunc(c*10) / 10
	for _, b := range pm25 {
		if c <= b.cHi {
			if c < b.cLo { // cannot happen after truncation, kept for safety
				c = b.cLo
			}
			i := float64(b.iHi-b.iLo)/(b.cHi-b.cLo)*(c-b.cLo) + float64(b.iLo)
			return int(math.Round(i)), b.cat
		}
	}
	return 500, Hazardous
}
