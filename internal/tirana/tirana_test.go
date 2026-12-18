package tirana

import "testing"

func TestPlacesAreInside(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Places {
		if !Contains(p.Lat, p.Lon) {
			t.Errorf("%s at %v,%v is outside the bounds", p.Name, p.Lat, p.Lon)
		}
		if seen[p.Name] {
			t.Errorf("duplicate place %s", p.Name)
		}
		seen[p.Name] = true
	}
}

func TestDistance(t *testing.T) {
	// Skanderbeg Square to Mother Teresa Square is about 1.2 km.
	d := DistanceM(41.32833, 19.81833, 41.3179, 19.8213)
	if d < 1100 || d > 1300 {
		t.Fatalf("distance = %.0f m", d)
	}
	if Contains(0.05, 0.07) {
		t.Fatal("the old made-up city must be outside")
	}
}
