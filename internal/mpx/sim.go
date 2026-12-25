package mpx

import (
	"math"
	"math/rand"
	"sync"
)

// SimParams describes an IG-37-like composite with each error knob separate.
// Units are Hz of FM deviation, so the output can drive an FM modulator.
type SimParams struct {
	Mode        Mode    `json:"mode"`        // left, right, phase
	ToneHz      float64 `json:"toneHz"`      // audio oscillator
	PilotHz     float64 `json:"pilotHz"`     // 19 kHz crystal
	ToneDev     float64 `json:"toneDev"`     // baseband tone amplitude, Hz
	PilotDev    float64 `json:"pilotDev"`    // pilot amplitude, Hz
	L4ErrDeg    float64 `json:"l4ErrDeg"`    // pilot phase error common to all modes (L4), pilot degrees
	NetworkDeg  float64 `json:"networkDeg"`  // FUNCTION-switch pilot shift per side (design 45)
	LevelDB     float64 `json:"levelDB"`     // DSB / baseband
	DelayUs     float64 `json:"delayUs"`     // extra audio delay on the DSB path (gives the audio phase)
	LeakDB      float64 `json:"leakDB"`      // 38 kHz carrier re baseband tone
	HarmonicPct float64 `json:"harmonicPct"` // 2nd harmonic of the tone, %
	NoiseDB     float64 `json:"noiseDB"`     // white noise RMS re tone amplitude
}

// DefaultSim is roughly the IG-37 as first measured, before alignment.
func DefaultSim() SimParams {
	return SimParams{Mode: ModePhase, ToneHz: 1003.9, PilotHz: 19003, ToneDev: 30000, PilotDev: 7000,
		L4ErrDeg: 7.3, NetworkDeg: 51.2, LevelDB: 0.78, DelayUs: 6.4, LeakDB: -30,
		HarmonicPct: 1, NoiseDB: -60}
}

// Sim generates the composite sample by sample with continuous time across
// calls; parameters may change between calls.
type Sim struct {
	mu  sync.Mutex
	p   SimParams
	fs  float64
	n   int64
	rng *rand.Rand
}

func NewSim(p SimParams, fs float64) *Sim {
	return &Sim{p: p, fs: fs, rng: rand.New(rand.NewSource(1))}
}

func (s *Sim) Params() SimParams     { s.mu.Lock(); defer s.mu.Unlock(); return s.p }
func (s *Sim) SetParams(p SimParams) { s.mu.Lock(); s.p = p; s.mu.Unlock() }

// pilotPhase is the pilot's phase offset γ for the mode (radians). The DSB
// carrier is fixed at sin(2ωp t); the decoder regenerates sin(2(ωp t+γ)),
// so the carrier error seen is Δ = -2γ. PHASE TEST sits at Δ = -90° + 2·L4.
func (p SimParams) pilotPhase() float64 {
	g := 45 - p.L4ErrDeg
	switch p.Mode {
	case ModeLeft:
		g -= p.NetworkDeg
	case ModeRight:
		g += p.NetworkDeg
	}
	return g * math.Pi / 180
}

func (s *Sim) Generate(n int) []float64 {
	s.mu.Lock()
	p := s.p
	s.mu.Unlock()
	out := make([]float64, n)
	wa, wp := 2*math.Pi*p.ToneHz, 2*math.Pi*p.PilotHz
	g := math.Pow(10, p.LevelDB/20)
	leak := p.ToneDev * math.Pow(10, p.LeakDB/20)
	noise := p.ToneDev * math.Pow(10, p.NoiseDB/20)
	h := p.HarmonicPct / 100
	gamma := p.pilotPhase()
	tau := p.DelayUs * 1e-6
	for i := range out {
		t := float64(s.n+int64(i)) / s.fs
		tone := func(t float64) float64 { return math.Sin(wa*t) + h*math.Sin(2*wa*t) }
		m := p.ToneDev * tone(t)
		d := g * p.ToneDev * tone(t-tau)
		car := math.Sin(2 * wp * t)
		out[i] = m + d*car + p.PilotDev*math.Sin(wp*t+gamma) + leak*math.Cos(2*wp*t) +
			noise*s.rng.NormFloat64()
	}
	s.n += int64(n)
	return out
}
