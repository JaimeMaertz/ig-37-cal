// Package web serves the live view: a single page that receives snapshots
// over Server-Sent Events and posts control changes back.
package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/JaimeMaertz/ig-37-cal/internal/live"
	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
	"github.com/JaimeMaertz/ig-37-cal/internal/source"
)

//go:embed static
var static embed.FS

type Server struct {
	a *live.Analyzer
}

func New(a *live.Analyzer) *Server { return &Server{a: a} }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, "static")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/events", s.events)
	mux.HandleFunc("/api/control", s.control)
	return localOnly(mux)
}

// localOnly keeps other web pages open in the same browser away from the
// controls: requests must name this server by address (which DNS rebinding
// can't do), and come from its own page.
func localOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if n, _, err := net.SplitHostPort(host); err == nil {
			host = n
		}
		name, _ := os.Hostname()
		ok := strings.EqualFold(host, "localhost") || net.ParseIP(strings.Trim(host, "[]")) != nil ||
			(name != "" && strings.EqualFold(host, name))
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			ok = false
		}
		if !ok {
			http.Error(w, "open this page by its own address", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	c, cancel := s.a.Subscribe()
	defer cancel()
	send := func(snap live.Snapshot) error {
		b, err := json.Marshal(snap)
		if err != nil {
			return nil // unencodable (an infinity somewhere): skip this one
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return err
		}
		fl.Flush()
		return nil
	}
	if err := send(s.a.Latest()); err != nil {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case snap := <-c:
			if err := send(snap); err != nil {
				return
			}
		}
	}
}

// Control is what the page posts; nil fields are left alone.
type Control struct {
	AvgTau     *float64       `json:"avgTau"`
	PPM        *float64       `json:"ppm"`
	FreqMHz    *float64       `json:"freqMHz"`
	GainDB     *float64       `json:"gainDB"`
	AutoGain   *bool          `json:"autoGain"`
	Reacquire  bool           `json:"reacquire"`
	ResetBench bool           `json:"resetBench"`
	Sim        *mpx.SimParams `json:"sim"`
}

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var c Control
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	for _, x := range []struct {
		name   string
		v      *float64
		lo, hi float64
	}{{"averaging", c.AvgTau, 0, 10}, {"ppm", c.PPM, -1000, 1000}, {"frequency (MHz)", c.FreqMHz, 24, 1766}, {"gain (dB)", c.GainDB, -10, 60}} {
		if x.v != nil && !(*x.v >= x.lo && *x.v <= x.hi) {
			http.Error(w, fmt.Sprintf("%s must be %g to %g", x.name, x.lo, x.hi), http.StatusBadRequest)
			return
		}
	}
	if c.AvgTau != nil {
		s.a.SetAveraging(*c.AvgTau)
	}
	if c.PPM != nil {
		s.a.SetPPM(*c.PPM)
	}
	if c.ResetBench {
		s.a.ResetBench()
	}
	if t, ok := s.a.Source().(source.Tuner); ok {
		if c.FreqMHz != nil {
			if err := t.SetFrequency(*c.FreqMHz * 1e6); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		if c.GainDB != nil || c.AutoGain != nil {
			st := s.a.Source().Status()
			g, auto := st.Gain, st.AutoGain
			if c.GainDB != nil {
				g = *c.GainDB
			}
			if c.AutoGain != nil {
				auto = *c.AutoGain
			}
			if err := t.SetGain(g, auto); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		if c.Reacquire {
			t.Reacquire()
		}
	}
	if c.Sim != nil && s.a.Sim() != nil {
		s.a.Sim().SetParams(*c.Sim)
	}
	w.WriteHeader(http.StatusNoContent)
}
