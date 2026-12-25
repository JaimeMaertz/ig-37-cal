package mpx

import (
	"math"
	"math/cmplx"
)

// Mode is what the IG-37's FUNCTION switch appears to be set to, inferred
// from where the 38 kHz carrier sits relative to twice the pilot phase:
// LEFT ≈ 0°, RIGHT ≈ 180°, PHASE TEST ≈ ±90° (the IG-37 always sends the
// same L-only-shaped composite and only moves the pilot; see the manual,
// Circuit Description, "19 kHz Phase Shift").
type Mode string

const (
	ModeNone  Mode = "none"
	ModeMono  Mode = "mono"
	ModeLeft  Mode = "left"
	ModeRight Mode = "right"
	ModePhase Mode = "phase"
)

// Ratios holds the block-invariant quantities: everything is relative to
// the baseband tone or to twice the pilot phase, so it doesn't depend on
// where a block starts and can be averaged across blocks.
type Ratios struct {
	ToneHz, PilotHz float64
	Carrier         complex128 // e^{jΔ}: DSB carrier phase relative to the standard 2×pilot phase
	D               complex128 // DSB envelope (on its own carrier) / M
	Dhat            complex128 // what an ideal pilot-locked decoder recovers as L-R, / M
	Pilot           float64    // |pilot| / |M|
	Leak            float64    // |38 kHz carrier| / |M|
	Imbalance       float64    // |upper| / |lower|
	THD             float64    // tone harmonics (2nd+3rd) / M
	ToneAmp         float64    // |M|, in source units
	PilotAmp        float64    // |pilot|, in source units
	Peak            float64    // composite peak, source units
	SNR             float64    // |M| / residual RMS
}

// Ratios derives the invariants from a fit. ok is false when the block
// isn't a stereo composite with a usable tone.
func (f Fit) Ratios() (Ratios, bool) {
	r := Ratios{ToneHz: f.ToneHz, PilotHz: f.PilotHz, Peak: f.Peak}
	m := cmplx.Abs(f.Tone)
	if !f.HasTone || m == 0 {
		return r, false
	}
	r.ToneAmp = m
	r.PilotAmp = cmplx.Abs(f.Pilot)
	if f.Resid > 0 {
		r.SNR = m / f.Resid
	}
	r.THD = math.Hypot(cmplx.Abs(f.Harm[0]), cmplx.Abs(f.Harm[1])) / m
	if !f.Stereo {
		return r, true
	}
	U, L := f.Upper, f.Lower
	// Standard: pilot sin(θ), subcarrier sin(2θ). With pilot phasor phase φp
	// (cos convention, φp = γ - π/2), the subcarrier's phase is 2φp + π/2.
	beta0 := 2*cmplx.Phase(f.Pilot) + math.Pi/2
	// The DSB's own carrier phase: U·L = ¼|D|²e^{2jβ}, so β = ½ arg(U·L),
	// defined mod π; take the branch where the envelope D is in phase with M
	// (the IG-37 builds both from the same tone).
	beta := cmplx.Phase(U*L) / 2
	D := demod(U, L, beta)
	if real(D*cmplx.Conj(f.Tone)) < 0 {
		beta += math.Pi
		D = -D
	}
	r.Carrier = cmplx.Rect(1, beta-beta0)
	r.D = D / f.Tone
	r.Dhat = demod(U, L, beta0) / f.Tone
	r.Pilot = r.PilotAmp / m
	r.Leak = cmplx.Abs(f.Car) / m
	if cmplx.Abs(L) > 0 {
		r.Imbalance = cmplx.Abs(U) / cmplx.Abs(L)
	}
	return r, true
}

// demod is what a coherent detector with carrier cos(ωc t + phase) recovers
// from the sideband pair (upper U at ωc+ωa, lower L at ωc-ωa), as a phasor
// at ωa.
func demod(U, L complex128, phase float64) complex128 {
	e := cmplx.Rect(1, -phase)
	return e*U + cmplx.Conj(e*L)
}

// Readout is what the UI shows for one (possibly averaged) measurement.
type Readout struct {
	Stereo bool `json:"stereo"`
	Mode   Mode `json:"mode"`
	// Poor marks a tone too weak or too noisy for the numbers to be trusted.
	Poor bool `json:"poor"`

	ToneHz  float64 `json:"toneHz"`
	PilotHz float64 `json:"pilotHz"`

	// Carrier phase relative to the standard 2×pilot phase, degrees (38 kHz).
	CarrierDeg float64 `json:"carrierDeg"`
	// Error for the detected mode: 38 kHz degrees and the pilot-phase
	// equivalent (half). For PHASE TEST this is the L4 error.
	ModeErrDeg  float64 `json:"modeErrDeg"`
	PilotErrDeg float64 `json:"pilotErrDeg"`

	LevelDB       float64 `json:"levelDB"`       // DSB / baseband, 0 = ideal
	AudioPhaseDeg float64 `json:"audioPhaseDeg"` // D vs M audio phase at the tone
	SepDB         float64 `json:"sepDB"`         // ideal-decoder L/R, signed (+ = left louder)
	LeftDB        float64 `json:"leftDB"`        // decoded L re M
	RightDB       float64 `json:"rightDB"`       // decoded R re M
	PilotPct      float64 `json:"pilotPct"`      // pilot peak / composite peak, %
	PilotDev      float64 `json:"pilotDev"`      // pilot amplitude, source units
	ToneAmp       float64 `json:"toneAmp"`       // tone amplitude, source units
	Peak          float64 `json:"peak"`          // composite peak, source units
	LeakDB        float64 `json:"leakDB"`        // 38 kHz carrier re M
	ImbalanceDB   float64 `json:"imbalanceDB"`   // upper/lower sideband
	THDPct        float64 `json:"thdPct"`        // tone 2nd+3rd harmonic, %
	SNRDB         float64 `json:"snrDB"`         // tone / residual
	SepAudioLimit float64 `json:"sepAudioLimit"` // separation with phase and level perfect: the cap the audio phase leaves
}

// Read turns invariants into a readout. ppm corrects frequencies for the
// source's clock error (+ppm = source clock fast, so true = measured/(1+ppm)).
func (r Ratios) Read(stereo bool, ppm float64) Readout {
	k := 1 / (1 + ppm*1e-6)
	o := Readout{Stereo: stereo, ToneHz: r.ToneHz * k, PilotHz: r.PilotHz * k,
		ToneAmp: r.ToneAmp, Peak: r.Peak, PilotDev: r.PilotAmp,
		THDPct: 100 * r.THD, SNRDB: db(r.SNR)}
	o.Poor = r.ToneAmp > 0 && o.SNRDB < MinKeepSNR
	if r.Peak > 0 {
		o.PilotPct = 100 * r.PilotAmp / r.Peak
	}
	if !stereo {
		o.Mode = ModeMono
		if r.ToneAmp == 0 {
			o.Mode = ModeNone
		}
		return o
	}
	c := deg(cmplx.Phase(r.Carrier))
	o.CarrierDeg = c
	switch {
	case math.Abs(c) < 45:
		o.Mode, o.ModeErrDeg = ModeLeft, c
	case math.Abs(c) > 135:
		o.Mode, o.ModeErrDeg = ModeRight, wrap180(c-180)
	case c < 0:
		o.Mode, o.ModeErrDeg = ModePhase, c+90
	default:
		o.Mode, o.ModeErrDeg = ModePhase, c-90
	}
	o.PilotErrDeg = o.ModeErrDeg / 2

	g := cmplx.Abs(r.D)
	o.LevelDB = db(g)
	o.AudioPhaseDeg = deg(cmplx.Phase(r.D))
	o.LeakDB = db(r.Leak)
	o.ImbalanceDB = db(r.Imbalance)

	l, rr := cmplx.Abs(1+r.Dhat)/2, cmplx.Abs(1-r.Dhat)/2
	o.LeftDB, o.RightDB = db(l), db(rr)
	o.SepDB = db(l / rr)

	if o.Mode != ModePhase {
		o.SepAudioLimit = math.Abs(sepOf(cmplx.Rect(1, cmplx.Phase(r.D))))
	}
	return o
}

// sepOf is |L|/|R| in dB for a decoded L-R phasor relative to M.
func sepOf(dhat complex128) float64 {
	return db(cmplx.Abs(1+dhat) / cmplx.Abs(1-dhat))
}

// Averager smooths invariants with an exponential moving average.
type Averager struct {
	Tau  float64 // seconds; 0 = no averaging
	have bool
	r    Ratios
}

func (a *Averager) Reset() { a.have = false }

func (a *Averager) Add(x Ratios, dt float64) Ratios {
	if !a.have || a.Tau <= 0 {
		a.r, a.have = x, true
		return x
	}
	k := 1 - math.Exp(-dt/a.Tau)
	c := complex(k, 0)
	p := &a.r
	p.ToneHz += k * (x.ToneHz - p.ToneHz)
	p.PilotHz += k * (x.PilotHz - p.PilotHz)
	p.Carrier += c * (x.Carrier - p.Carrier)
	p.D += c * (x.D - p.D)
	p.Dhat += c * (x.Dhat - p.Dhat)
	p.Pilot += k * (x.Pilot - p.Pilot)
	p.Leak += k * (x.Leak - p.Leak)
	p.Imbalance += k * (x.Imbalance - p.Imbalance)
	p.THD += k * (x.THD - p.THD)
	p.ToneAmp += k * (x.ToneAmp - p.ToneAmp)
	p.PilotAmp += k * (x.PilotAmp - p.PilotAmp)
	p.Peak += k * (x.Peak - p.Peak)
	p.SNR += k * (x.SNR - p.SNR)
	return a.r
}

// Bench remembers the last steady readout seen in each mode and, once it has
// PHASE TEST plus LEFT and/or RIGHT, works out what the IG-37's knobs would
// buy: the L4 (pilot phase) correction, what the fixed ±45° network actually
// does, and the separation after correcting L4 and the subcarrier level.
//
// It also works out which kept readings no longer describe the unit. A control
// that moved shows up either as a mode reading differently from its own earlier
// reading, or as two modes disagreeing about the level or the audio phase, which
// FUNCTION doesn't change. Everything read before that moment is stale.
type Bench struct {
	seen map[Mode]Ratios
	at   map[Mode]float64    // when each was kept, seconds
	ref  map[Mode]complex128 // LEFT/RIGHT: the PHASE TEST carrier they belong with, if any
	base map[Mode]Ratios     // each mode's first reading since a control last moved

	moved      float64 // when any control last moved
	movedPhase float64 // ... the pilot's phase or level
	movedAudio float64 // ... the audio phase
	clock      float64
}

// How far a reading may differ before it means a control has moved. Untouched
// for 15 minutes, a warm IG-37 wandered 0.07 dB in level, 0.08° in audio phase
// and about 0.25° in pilot phase, before averaging.
const (
	staleLevelDB  = 0.1
	staleDeg38    = 0.6 // 38 kHz degrees
	staleAudioDeg = 0.3
	stalePilotDB  = 0.4
)

type BenchModel struct {
	Have   []Mode              `json:"have"`
	Points map[Mode]BenchPoint `json:"points,omitempty"`
	// L4: PHASE TEST's distance from its ideal ±90°, 38 kHz deg, and pilot deg.
	L4Err38    *float64 `json:"l4Err38,omitempty"`
	L4ErrPilot *float64 `json:"l4ErrPilot,omitempty"`
	// Kept readings that no longer describe the unit.
	Stale []Mode `json:"stale,omitempty"`
	// How far FUNCTION shifts the output pilot per side (design: 45°), from the
	// PHASE TEST reading that goes with it (absent while there isn't one). This is the RC network plus the
	// pilot image the diode modulator returns, not the network alone.
	NetLeft  *float64 `json:"netLeft,omitempty"`
	NetRight *float64 `json:"netRight,omitempty"`
	// Separation now, after fixing L4, and after L4 + best subcarrier level. The
	// last needs both sides.
	Now           map[Mode]float64 `json:"now,omitempty"`
	AfterL4       map[Mode]float64 `json:"afterL4,omitempty"`
	AfterAll      map[Mode]float64 `json:"afterAll,omitempty"`
	BestLevelDB   *float64         `json:"bestLevelDB,omitempty"` // D/M to aim for after the L4 fix
	AudioPhaseDeg *float64         `json:"audioPhaseDeg,omitempty"`
}

// BenchPoint is a kept reading, for drawing.
type BenchPoint struct {
	CarrierDeg float64 `json:"carrierDeg"`
	LevelDB    float64 `json:"levelDB"`
	AgeS       float64 `json:"ageS"`
}

func NewBench() *Bench {
	b := &Bench{}
	b.Reset()
	return b
}

func (b *Bench) Reset() {
	b.seen, b.at = map[Mode]Ratios{}, map[Mode]float64{}
	b.ref, b.base = map[Mode]complex128{}, map[Mode]Ratios{}
	b.moved, b.movedPhase, b.movedAudio = -1, -1, -1
}

// Advance moves the clock on when no signal is arriving, so ages stay true.
func (b *Bench) Advance(dt float64) { b.clock += dt }

// Update stores r under its mode (only stereo readouts in a known mode), for
// captures given one after another. Live readings go through a Latch.
func (b *Bench) Update(m Mode, r Ratios) {
	b.clock++
	b.keep(m, r, b.clock)
}

func (b *Bench) keep(m Mode, r Ratios, t float64) {
	if m != ModeLeft && m != ModeRight && m != ModePhase {
		return
	}
	if m == ModePhase {
		// Sides read since the pilot last moved, with no valid PHASE TEST to go
		// with then, pair with this one.
		for _, s := range []Mode{ModeLeft, ModeRight} {
			if _, have := b.seen[s]; have && b.ref[s] == 0 && b.at[s] >= b.movedPhase {
				b.ref[s] = r.Carrier
			}
		}
	}

	level := func(x, y Ratios) bool {
		return math.Abs(db(cmplx.Abs(x.D))-db(cmplx.Abs(y.D))) > staleLevelDB
	}
	audio := func(x, y Ratios) bool {
		return math.Abs(deg(cmplx.Phase(x.D*cmplx.Conj(y.D)))) > staleAudioDeg
	}
	var anyMoved, phaseMoved, audioMoved bool
	if o, ok := b.base[m]; ok {
		phaseMoved = math.Abs(deg(cmplx.Phase(r.Carrier*cmplx.Conj(o.Carrier)))) > staleDeg38 ||
			math.Abs(db(r.PilotAmp)-db(o.PilotAmp)) > stalePilotDB
		audioMoved = audio(r, o)
		anyMoved = phaseMoved || audioMoved || level(r, o)
	}
	for k, o := range b.seen {
		if k != m && b.at[k] >= b.moved {
			audioMoved = audioMoved || audio(r, o)
			anyMoved = anyMoved || audioMoved || level(r, o)
		}
	}
	if anyMoved {
		b.moved, b.base = t, map[Mode]Ratios{}
		if phaseMoved {
			b.movedPhase = t
		}
		if audioMoved {
			b.movedAudio = t
		}
	}
	if _, ok := b.base[m]; !ok {
		b.base[m] = r
	}

	if m != ModePhase {
		delete(b.ref, m)
		if p, ok := b.seen[ModePhase]; ok && b.at[ModePhase] >= b.movedPhase {
			b.ref[m] = p.Carrier
		}
	}
	b.seen[m], b.at[m] = r, t
}

func (b *Bench) Model() BenchModel {
	var out BenchModel
	out.Points = map[Mode]BenchPoint{}
	for _, m := range []Mode{ModePhase, ModeLeft, ModeRight} {
		if r, ok := b.seen[m]; ok {
			out.Have = append(out.Have, m)
			out.Points[m] = BenchPoint{deg(cmplx.Phase(r.Carrier)), db(cmplx.Abs(r.D)), b.clock - b.at[m]}
			if b.at[m] < b.moved {
				out.Stale = append(out.Stale, m)
			}
		}
	}
	ph := func(m Mode) float64 { return deg(cmplx.Phase(b.seen[m].Carrier)) }
	_, okP := b.seen[ModePhase]
	if len(out.Have) > 0 {
		newest := out.Have[0]
		for _, m := range out.Have {
			if b.at[m] > b.at[newest] {
				newest = m
			}
		}
		a := deg(cmplx.Phase(b.seen[newest].D))
		out.AudioPhaseDeg = &a
	}
	out.Now = map[Mode]float64{}
	for _, m := range []Mode{ModeLeft, ModeRight} {
		if r, ok := b.seen[m]; ok {
			out.Now[m] = math.Abs(sepOf(r.Dhat))
		}
	}
	if !okP {
		return out
	}
	p := ph(ModePhase)
	target := -90.0
	if p > 0 {
		target = 90
	}
	e := wrap180(p - target)
	ep := e / 2
	if b.at[ModePhase] >= b.movedPhase {
		out.L4Err38, out.L4ErrPilot = &e, &ep
	}
	// Each side is compared with its own PHASE TEST reading, so turning L4
	// afterwards doesn't change the shift it reports.
	refDeg := func(m Mode) float64 { return deg(cmplx.Phase(b.ref[m])) }
	if b.ref[ModeLeft] != 0 {
		v := math.Abs(wrap180(ph(ModeLeft)-refDeg(ModeLeft))) / 2
		out.NetLeft = &v
	}
	if b.ref[ModeRight] != 0 {
		v := math.Abs(wrap180(ph(ModeRight)-refDeg(ModeRight))) / 2
		out.NetRight = &v
	}

	// Predictions: rotate each mode's carrier by -e (the L4 fix), keep the
	// measured D (level and audio phase); then also pick the level that
	// maximises the worse of L and R.
	type pt struct {
		m   Mode
		err float64 // 38 kHz phase error after L4 fix, rad
		d   complex128
	}
	var pts []pt
	for _, m := range []Mode{ModeLeft, ModeRight} {
		r, ok := b.seen[m]
		if !ok || b.ref[m] == 0 || b.at[m] < b.movedAudio {
			continue
		}
		c := ph(m) - wrap180(refDeg(m)-target)
		if m == ModeRight {
			c -= 180
		}
		pts = append(pts, pt{m, rad(wrap180(c)), r.D})
	}
	if len(pts) == 0 {
		return out
	}
	out.AfterL4 = map[Mode]float64{}
	sepAt := func(q pt, levelDB float64) float64 {
		dh := cmplx.Rect(math.Pow(10, levelDB/20)*math.Cos(q.err), cmplx.Phase(q.d))
		return math.Abs(sepOf(dh))
	}
	for _, q := range pts {
		out.AfterL4[q.m] = sepAt(q, db(cmplx.Abs(q.d)))
	}
	if len(pts) < 2 {
		return out // one side alone would set the level at the other's expense
	}
	// The best level is absolute: it doesn't depend on where the level is now.
	best, bestMin := 0.0, -1.0
	for g := -3.0; g <= 3.0; g += 0.01 {
		mn := math.Inf(1)
		for _, q := range pts {
			mn = math.Min(mn, sepAt(q, g))
		}
		if mn > bestMin {
			bestMin, best = mn, g
		}
	}
	out.AfterAll = map[Mode]float64{}
	for _, q := range pts {
		out.AfterAll[q.m] = sepAt(q, best)
	}
	out.BestLevelDB = &best
	return out
}

func db(x float64) float64 {
	if x <= 0 {
		return -200
	}
	return 20 * math.Log10(x)
}
func deg(r float64) float64 { return r * 180 / math.Pi }
func rad(d float64) float64 { return d * math.Pi / 180 }
func wrap180(d float64) float64 {
	d = math.Mod(d+180, 360)
	if d < 0 {
		d += 360
	}
	return d - 180
}
