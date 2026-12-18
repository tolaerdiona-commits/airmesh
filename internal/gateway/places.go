package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tolaerdiona-commits/airmesh/internal/ratelimit"
	"github.com/tolaerdiona-commits/airmesh/internal/tirana"
)

// PlaceResult is one answer from GET /api/v1/places.
type PlaceResult struct {
	Name   string  `json:"name"`
	Kind   string  `json:"kind"`
	Lat    float64 `json:"lat"`
	Lon    float64 `json:"lon"`
	Source string  `json:"source"` // "list" (built in) or "openstreetmap"
}

// Nominatim searches OpenStreetMap through a Nominatim server, inside the
// service area only. It follows the public server's usage policy: at most
// one request a second for the whole gateway, an identifying User-Agent,
// cached answers, and no search-as-you-type (the dashboard only asks when
// the user presses Enter).
type Nominatim struct {
	Base      *url.URL
	Bounds    Bounds
	UserAgent string
	HTTP      *http.Client

	mu     sync.Mutex
	bucket *ratelimit.Bucket // one request a second, made on first use
	cache  map[string]cacheEntry
}

type cacheEntry struct {
	at  time.Time
	res []PlaceResult
}

const (
	geocodeCacheTTL = 24 * time.Hour
	geocodeCacheMax = 2000
	maxPlaceResults = 8
)

var errGeocoderBusy = errors.New("geocoder busy")

// NewNominatim returns a client for base, which must be an https URL.
func NewNominatim(base string, b Bounds, userAgent string) (*Nominatim, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return nil, errors.New("geocoder URL must be an https URL without a query")
	}
	return &Nominatim{
		Base: u, Bounds: b, UserAgent: userAgent, HTTP: &http.Client{Timeout: 8 * time.Second},
		cache: map[string]cacheEntry{},
	}, nil
}

type nominatimHit struct {
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Type        string `json:"type"`
	AddressType string `json:"addresstype"`
}

// Search looks q up, from the cache when it can.
func (n *Nominatim) Search(ctx context.Context, q string, now time.Time) ([]PlaceResult, error) {
	key := fold(q)
	n.mu.Lock()
	if e, ok := n.cache[key]; ok && now.Sub(e.at) < geocodeCacheTTL {
		n.mu.Unlock()
		return e.res, nil
	}
	if n.bucket == nil {
		n.bucket = ratelimit.NewBucket(1, 1, now)
	}
	if !n.bucket.Allow(now) {
		n.mu.Unlock()
		return nil, errGeocoderBusy
	}
	n.mu.Unlock()

	u := n.Base.JoinPath("search")
	v := url.Values{}
	v.Set("q", q)
	v.Set("format", "jsonv2")
	v.Set("limit", strconv.Itoa(maxPlaceResults))
	v.Set("bounded", "1")
	v.Set("countrycodes", "al")
	v.Set("accept-language", "sq,en")
	b := n.Bounds
	v.Set("viewbox", fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", b.MinLon, b.MaxLat, b.MaxLon, b.MinLat))
	u.RawQuery = v.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", n.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("geocoder status %d", resp.StatusCode)
	}
	var hits []nominatimHit
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&hits); err != nil {
		return nil, fmt.Errorf("geocoder reply: %w", err)
	}
	res := make([]PlaceResult, 0, len(hits))
	for _, h := range hits {
		lat, err1 := strconv.ParseFloat(h.Lat, 64)
		lon, err2 := strconv.ParseFloat(h.Lon, 64)
		if err1 != nil || err2 != nil || !b.Contains(lat, lon) {
			continue
		}
		name := h.Name
		if name == "" {
			name, _, _ = strings.Cut(h.DisplayName, ",")
		}
		kind := h.AddressType
		if kind == "" {
			kind = h.Type
		}
		name, err := cleanText(name, 1, 120, "name")
		if err != nil {
			continue
		}
		if kind, err = cleanText(strings.ReplaceAll(kind, "_", " "), 1, 40, "kind"); err != nil {
			kind = "place"
		}
		res = append(res, PlaceResult{Name: name, Kind: kind, Lat: lat, Lon: lon, Source: "openstreetmap"})
		if len(res) == maxPlaceResults {
			break
		}
	}
	n.mu.Lock()
	if len(n.cache) >= geocodeCacheMax {
		clear(n.cache)
	}
	n.cache[key] = cacheEntry{at: now, res: res}
	n.mu.Unlock()
	return res, nil
}

// accents maps the accented Latin letters used in Albanian and nearby
// languages to plain ones, so "laprake" finds "Laprakë" without pulling in a
// Unicode normalisation library.
var accents = strings.NewReplacer(
	"ë", "e", "ç", "c", "é", "e", "è", "e", "ê", "e", "á", "a", "à", "a", "â", "a", "ä", "a",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ñ", "n", "š", "s", "ž", "z", "č", "c", "ć", "c",
)

// fold lower-cases s, strips accents and turns punctuation into spaces.
func fold(s string) string {
	var b strings.Builder
	for _, r := range accents.Replace(strings.ToLower(strings.TrimSpace(s))) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// listPlaces searches the built-in list: names that start with q first,
// then names with a word that starts with q, then names that contain it.
func listPlaces(q string) []PlaceResult {
	fq := fold(q)
	type scored struct {
		score int
		p     tirana.Place
	}
	var hits []scored
	for _, p := range tirana.Places {
		name := fold(p.Name)
		switch {
		case strings.HasPrefix(name, fq):
			hits = append(hits, scored{0, p})
		case strings.Contains(" "+name, " "+fq):
			hits = append(hits, scored{1, p})
		case strings.Contains(name, fq):
			hits = append(hits, scored{2, p})
		}
	}
	slices.SortStableFunc(hits, func(a, b scored) int {
		if a.score != b.score {
			return a.score - b.score
		}
		return strings.Compare(a.p.Name, b.p.Name)
	})
	out := make([]PlaceResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, PlaceResult{Name: h.p.Name, Kind: h.p.Kind, Lat: h.p.Lat, Lon: h.p.Lon, Source: "list"})
	}
	return out
}

// PlacesResponse is the body of GET /api/v1/places.
type PlacesResponse struct {
	Places []PlaceResult `json:"places"`
	// Online is true when OpenStreetMap was searched; Note says why not.
	Online bool   `json:"online"`
	Note   string `json:"note,omitempty"`
}

func (g *Gateway) handlePlaces(w http.ResponseWriter, r *http.Request) {
	if !g.placeIP.Allow(clientIP(r), g.cfg.Now()) {
		g.tooMany(w, "places_ip", g.cfg.PlaceRateIP)
		return
	}
	q, err := cleanText(r.URL.Query().Get("q"), 2, 60, "q")
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	out := PlacesResponse{Places: listPlaces(q)}
	if g.cfg.Geocoder == nil {
		out.Note = "Searching OpenStreetMap is off, so only the built-in list of places was searched."
	} else {
		res, err := g.cfg.Geocoder.Search(r.Context(), q, g.cfg.Now())
		switch {
		case errors.Is(err, errGeocoderBusy):
			out.Note = "OpenStreetMap search is busy; try again in a second."
		case err != nil:
			g.log.Warn("geocoder failed", "err", err)
			out.Note = "OpenStreetMap search did not answer, so only the built-in list was searched."
		default:
			out.Online = true
			seen := map[string]bool{}
			for _, p := range out.Places {
				seen[fold(p.Name)] = true
			}
			for _, p := range res {
				if !seen[fold(p.Name)] {
					out.Places = append(out.Places, p)
				}
			}
		}
	}
	if len(out.Places) > maxPlaceResults {
		out.Places = out.Places[:maxPlaceResults]
	}
	writeJSON(w, http.StatusOK, out)
}
