package gateway

import (
	"bytes"
	"testing"
	"unicode"
	"unicode/utf8"
)

// FuzzReportInput checks that decoding and validating any request body never
// panics, and that accepted text is valid UTF-8 within the length limits with
// no control or formatting characters.
func FuzzReportInput(f *testing.F) {
	f.Add([]byte(goodReport))
	f.Add([]byte(`{"text":"a` + "\u202e" + `b","lat":41.33,"lon":19.79}`))
	f.Add([]byte(`{"text":"` + "\xff\xfe" + `","lat":1e309,"lon":-0}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		var in ReportInput
		if decodeStrict(bytes.NewReader(body), &in) != nil {
			return
		}
		if in.Validate(testBounds) != nil {
			return
		}
		n := utf8.RuneCountInString(in.Text)
		if !utf8.ValidString(in.Text) || n < MinReportText || n > MaxReportText {
			t.Fatalf("accepted bad text %q", in.Text)
		}
		for _, r := range in.Text {
			if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
				t.Fatalf("accepted control rune %U", r)
			}
		}
		if !testBounds.Contains(in.Lat, in.Lon) {
			t.Fatalf("accepted location %v,%v", in.Lat, in.Lon)
		}
	})
}

// FuzzAlert checks that alert payloads from the broker never panic the
// decoder and that accepted alerts satisfy the bounds the dashboard relies on.
func FuzzAlert(f *testing.F) {
	f.Add(alert("a-1", testNow, "Smoke near the north road").Payload)
	f.Add([]byte(`{"id":"a","sensors":null}`))
	f.Fuzz(func(t *testing.T, p []byte) {
		a, err := decodeAlert(p, testBounds)
		if err != nil {
			return
		}
		if a.AQI < 0 || a.AQI > 500 || len(a.Sensors) > 20 || utf8.RuneCountInString(a.Title) > 120 {
			t.Fatalf("accepted alert %+v", a)
		}
	})
}
