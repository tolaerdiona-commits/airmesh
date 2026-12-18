package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Bounds is the area the gateway accepts locations in.
type Bounds struct {
	MinLat, MaxLat, MinLon, MaxLon float64
}

// Contains reports whether lat, lon is a finite point inside b.
func (b Bounds) Contains(lat, lon float64) bool {
	return finite(lat) && finite(lon) &&
		lat >= b.MinLat && lat <= b.MaxLat && lon >= b.MinLon && lon <= b.MaxLon
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// Limits on report text, in characters (runes).
const (
	MinReportText = 3
	MaxReportText = 500
)

// ReportInput is the body of POST /api/v1/reports.
type ReportInput struct {
	Text string  `json:"text"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// Report is what the gateway publishes on the reports topic.
type Report struct {
	ID       string    `json:"id"`
	TS       time.Time `json:"ts"`
	Lat      float64   `json:"lat"`
	Lon      float64   `json:"lon"`
	Text     string    `json:"text"`
	Reporter string    `json:"reporter"` // anonymous session subject, never an IP
}

var errValidation = errors.New("invalid input")

// validationError carries a message that is safe to show the client.
type validationError struct{ msg string }

func (e validationError) Error() string { return e.msg }
func (e validationError) Unwrap() error { return errValidation }

func invalid(format string, args ...any) error {
	return validationError{fmt.Sprintf(format, args...)}
}

// decodeStrict decodes exactly one JSON value into v, rejecting unknown
// fields and trailing data.
func decodeStrict(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return invalid("body is not valid JSON for this endpoint")
	}
	if dec.More() {
		return invalid("body has trailing data")
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return invalid("body has trailing data")
	}
	return nil
}

// cleanText trims and validates free text. It allows letters, marks, numbers,
// punctuation, symbols, spaces and newlines, and nothing else.
func cleanText(s string, minLen, maxLen int, field string) (string, error) {
	if !utf8.ValidString(s) {
		return "", invalid("%s is not valid UTF-8", field)
	}
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < minLen || n > maxLen {
		return "", invalid("%s must be %d to %d characters", field, minLen, maxLen)
	}
	for _, r := range s {
		switch {
		case r == '\n', r == ' ':
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == utf8.RuneError:
			return "", invalid("%s contains a control or formatting character", field)
		case unicode.IsSpace(r), unicode.IsPrint(r):
		default:
			return "", invalid("%s contains a character that is not allowed", field)
		}
	}
	return s, nil
}

// Validate checks a report submission.
func (in *ReportInput) Validate(b Bounds) error {
	t, err := cleanText(in.Text, MinReportText, MaxReportText, "text")
	if err != nil {
		return err
	}
	in.Text = t
	if !b.Contains(in.Lat, in.Lon) {
		return invalid("location is outside the service area")
	}
	return nil
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

// Reading is a sensor sample received from the broker. NO2 and O3 are
// optional because low-cost particle sensors do not measure them.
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
	Source string    `json:"source,omitempty"` // empty means "simulated"
	Kind   string    `json:"kind,omitempty"`   // empty means "sensor"
}

const maxConcentration = 10000 // µg/m³; anything above is a broken sensor

// Where readings may come from, and what they are.
var (
	readingSources = map[string]bool{"simulated": true, "sensor.community": true, "open-meteo": true}
	readingKinds   = map[string]bool{"sensor": true, "model": true}
)

func (r *Reading) validate(b Bounds) error {
	if !idRe.MatchString(r.ID) || !idRe.MatchString(r.Sensor) {
		return invalid("bad id")
	}
	if r.TS.IsZero() || !b.Contains(r.Lat, r.Lon) {
		return invalid("bad time or location")
	}
	if r.Source == "" {
		r.Source = "simulated"
	}
	if r.Kind == "" {
		r.Kind = "sensor"
	}
	if !readingSources[r.Source] || !readingKinds[r.Kind] {
		return invalid("bad source or kind")
	}
	for _, v := range []*float64{&r.PM25, &r.PM10, r.NO2, r.O3} {
		if v == nil {
			continue
		}
		if !finite(*v) || *v < 0 || *v > maxConcentration {
			return invalid("bad concentration")
		}
	}
	return nil
}

// Alert categories and severities produced by the AI service.
var (
	alertCategories = map[string]bool{
		"traffic": true, "industrial": true, "smoke": true, "dust": true,
		"odor": true, "pollen": true, "other": true,
	}
	alertSeverities = map[string]bool{"low": true, "moderate": true, "high": true, "severe": true}
	alertSources    = map[string]bool{"sensor": true, "report": true, "mixed": true}
	alertStatuses   = map[string]bool{"active": true, "cleared": true}
)

// Alert is a classified, de-duplicated incident from the AI service.
type Alert struct {
	ID       string    `json:"id"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
	Lat      float64   `json:"lat"`
	Lon      float64   `json:"lon"`
	Category string    `json:"category"`
	Severity string    `json:"severity"`
	Source   string    `json:"source"`
	Status   string    `json:"status"` // "active" or "cleared"; empty means active
	AQI      int       `json:"aqi"`
	Title    string    `json:"title"`
	Summary  string    `json:"summary"`
	Reports  int       `json:"reports"`
	Sensors  []string  `json:"sensors"`
}

func (a *Alert) validate(b Bounds) error {
	if !idRe.MatchString(a.ID) || a.Created.IsZero() || a.Updated.Before(a.Created) {
		return invalid("bad id or times")
	}
	if !b.Contains(a.Lat, a.Lon) {
		return invalid("bad location")
	}
	if !alertCategories[a.Category] || !alertSeverities[a.Severity] || !alertSources[a.Source] {
		return invalid("bad category, severity or source")
	}
	if a.Status == "" {
		a.Status = "active"
	}
	if !alertStatuses[a.Status] {
		return invalid("bad status")
	}
	if a.AQI < 0 || a.AQI > 500 || a.Reports < 0 || a.Reports > 100000 || len(a.Sensors) > 20 {
		return invalid("bad counts")
	}
	for _, s := range a.Sensors {
		if !idRe.MatchString(s) {
			return invalid("bad sensor id")
		}
	}
	var err error
	if a.Title, err = cleanText(a.Title, 1, 120, "title"); err != nil {
		return err
	}
	if a.Summary, err = cleanText(a.Summary, 0, 600, "summary"); err != nil {
		return err
	}
	return nil
}

// decodeAlert parses and validates an alert payload from the broker.
func decodeAlert(p []byte, b Bounds) (*Alert, error) {
	var a Alert
	if err := decodeStrict(bytes.NewReader(p), &a); err != nil {
		return nil, err
	}
	if a.Sensors == nil {
		a.Sensors = []string{}
	}
	return &a, a.validate(b)
}

// decodeReading parses and validates a reading payload from the broker.
func decodeReading(p []byte, b Bounds) (*Reading, error) {
	var r Reading
	if err := decodeStrict(bytes.NewReader(p), &r); err != nil {
		return nil, err
	}
	return &r, r.validate(b)
}
