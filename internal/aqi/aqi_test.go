package aqi

import (
	"math"
	"testing"
)

func TestFromPM25(t *testing.T) {
	cases := []struct {
		c    float64
		aqi  int
		want Category
	}{
		{-1, 0, Good},
		{math.NaN(), 0, Good},
		{0, 0, Good},
		{9.0, 50, Good},
		{9.09, 50, Good}, // truncated to 9.0
		{9.1, 51, Moderate},
		{35.4, 100, Moderate},
		{35.5, 101, SensitiveGroup},
		{55.4, 150, SensitiveGroup},
		{55.5, 151, Unhealthy},
		{125.4, 200, Unhealthy},
		{125.5, 201, VeryUnhealthy},
		{225.4, 300, VeryUnhealthy},
		{225.5, 301, Hazardous},
		{325.4, 500, Hazardous},
		{900, 500, Hazardous},
		{math.Inf(1), 500, Hazardous},
	}
	for _, tc := range cases {
		got, cat := FromPM25(tc.c)
		if got != tc.aqi || cat != tc.want {
			t.Errorf("FromPM25(%v) = %d %s, want %d %s", tc.c, got, cat, tc.aqi, tc.want)
		}
	}
}

func TestMonotonic(t *testing.T) {
	prev := -1
	for c := 0.0; c < 400; c += 0.1 {
		got, _ := FromPM25(c)
		if got < prev {
			t.Fatalf("AQI fell from %d to %d at %.1f", prev, got, c)
		}
		prev = got
	}
}
