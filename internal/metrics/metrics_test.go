package metrics

import (
	"bytes"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	r := NewRegistry()
	c := r.NewCounter("amp_x_total", "x")
	cv := r.NewCounterVec("amp_y_total", "y", "reason")
	g := r.NewGauge("amp_g", "g")
	h := r.NewHistogram("amp_h_seconds", "h", []float64{0.1, 1})
	c.Add(3)
	cv.Inc("auth")
	cv.Inc("auth")
	cv.Inc("a\"b")
	g.Set(7)
	h.Observe(0.05)
	h.Observe(0.5)
	h.Observe(5)
	var buf bytes.Buffer
	r.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		"# TYPE amp_x_total counter\namp_x_total 3\n",
		`amp_y_total{reason="auth"} 2`,
		`amp_y_total{reason="a\"b"} 1`,
		"amp_g 7\n",
		`amp_h_seconds_bucket{le="0.1"} 1`,
		`amp_h_seconds_bucket{le="1"} 2`,
		`amp_h_seconds_bucket{le="+Inf"} 3`,
		"amp_h_seconds_count 3\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if cv.Value("auth") != 2 || c.Value() != 3 {
		t.Fatal("values wrong")
	}
}
