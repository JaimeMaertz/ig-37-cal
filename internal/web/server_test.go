package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JaimeMaertz/ig-37-cal/internal/live"
	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
	"github.com/JaimeMaertz/ig-37-cal/internal/source"
)

func TestControlAccessAndRanges(t *testing.T) {
	h := New(live.New(source.NewSim(mpx.DefaultSim(), false), 0.5, 0)).Handler()
	for _, c := range []struct {
		name, host, origin, body string
		want                     int
	}{
		{"own page", "localhost:8037", "http://localhost:8037", `{"ppm":3}`, 204},
		{"own page by address", "127.0.0.1:8037", "http://127.0.0.1:8037", `{"ppm":3}`, 204},
		{"over the LAN", "192.168.1.5:8037", "http://192.168.1.5:8037", `{"ppm":3}`, 204},
		{"IPv6", "[::1]:8037", "http://[::1]:8037", `{"ppm":3}`, 204},
		{"a script", "localhost:8037", "", `{"ppm":3}`, 204},
		{"another site", "localhost:8037", "http://example.com", `{"ppm":3}`, 403},
		{"a rebound name", "example.com:8037", "http://example.com:8037", `{"ppm":3}`, 403},
		{"ppm out of range", "localhost:8037", "", `{"ppm":-1000000}`, 400},
		{"negative frequency", "localhost:8037", "", `{"freqMHz":-5}`, 400},
		{"negative averaging", "localhost:8037", "", `{"avgTau":-1}`, 400},
	} {
		r := httptest.NewRequest("POST", "http://"+c.host+"/api/control", strings.NewReader(c.body))
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
		}
	}
}
