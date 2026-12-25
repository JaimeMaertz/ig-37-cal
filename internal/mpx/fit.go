// Package mpx measures an FM-stereo composite (MPX) signal carrying one test
// tone: it fits the tone, its harmonics, the 19 kHz pilot, the 38 kHz carrier
// and the double-sideband pairs around it, then derives what an ideal
// coherent stereo decoder would hear, and the gain/phase errors behind it.
//
// Phasor convention: a component is Re{P·e^{jωt}}, with t = 0 at the centre
// of the block. Only ratios and phase differences that don't depend on where
// the block starts are reported, so readouts from successive blocks can be
// averaged.
package mpx

import (
	"math"
	"math/cmplx"
	"sort"

	"gonum.org/v1/gonum/mat"

	"github.com/JaimeMaertz/ig-37-cal/internal/dsp"
)

const (
	PilotNominal = 19000.0
	maxToneHz    = 16000.0
	minToneHz    = 50.0
)

// Fit is the raw result of fitting one block.
type Fit struct {
	Fs       float64
	N        int
	ToneHz   float64
	PilotHz  float64
	HasTone  bool
	HasPilot bool
	Stereo   bool // pilot and tone both present and the model is solvable

	Tone  complex128    // baseband tone (L+R)/2 ... i.e. M
	Harm  [2]complex128 // 2nd and 3rd harmonic of the tone at baseband
	Pilot complex128
	Car   complex128 // 38 kHz carrier leakage
	Lower complex128 // 2fp - fa
	Upper complex128 // 2fp + fa

	Peak  float64 // max |x - mean|
	Resid float64 // RMS of what the model doesn't explain
	Noise float64 // median spectrum amplitude, a rough floor
}

// Fitter keeps the window and FFT for a fixed block length.
type Fitter struct {
	n    int
	spec *dsp.Spectrum
	win  []float64
}

func NewFitter(n int) *Fitter {
	return &Fitter{n: n, spec: dsp.NewSpectrum(n), win: dsp.BlackmanHarris(n)}
}

// Spectrum returns the amplitude spectrum of the block (for display).
func (f *Fitter) Spectrum(x []float64) []float64 { return f.spec.Amplitude(x) }

// Fit fits one block of exactly N samples at rate fs. amp may be a
// precomputed spectrum of the same block (nil to compute it here).
func (f *Fitter) Fit(x []float64, fs float64, amp []float64) Fit {
	n := f.n
	r := Fit{Fs: fs, N: n}
	if len(x) < n {
		return r
	}
	x = x[:n]
	if amp == nil {
		amp = f.spec.Amplitude(x)
	}
	bin := fs / float64(n)

	mean := 0.0
	for _, v := range x {
		mean += v
	}
	mean /= float64(n)
	xc := make([]float64, n)
	for i, v := range x {
		xc[i] = v - mean
		if a := math.Abs(xc[i]); a > r.Peak {
			r.Peak = a
		}
	}
	r.Noise = medianAmp(amp, int(200/bin), int(math.Min(60000, fs/2)/bin))

	// Coarse tone and pilot from the spectrum, then refined on the DTFT.
	kp, ap := peakIn(amp, bin, PilotNominal-150, PilotNominal+150)
	r.HasPilot = ap > 6*r.Noise && ap > 1e-4*r.Peak
	kt, at := peakIn(amp, bin, minToneHz, maxToneHz)
	r.HasTone = at > 10*r.Noise
	if r.HasPilot {
		r.PilotHz = f.refine(xc, fs, interp(amp, kp)*bin, bin)
	}
	if r.HasTone {
		r.ToneHz = f.refine(xc, fs, interp(amp, kt)*bin, bin)
	}

	// Frequencies in the model. Index meaning is fixed; absent ones are
	// skipped (NaN).
	fa, fp := r.ToneHz, r.PilotHz
	freqs := []float64{fa, 2 * fa, 3 * fa, fp, 2 * fp, 2*fp - fa, 2*fp + fa,
		2*fp - 2*fa, 2*fp + 2*fa, 2*fp - 3*fa, 2*fp + 3*fa}
	if !r.HasTone {
		for i := 0; i < 3; i++ {
			freqs[i] = math.NaN()
		}
		for i := 5; i < len(freqs); i++ {
			freqs[i] = math.NaN()
		}
	}
	if !r.HasPilot {
		for i := 3; i < len(freqs); i++ {
			freqs[i] = math.NaN()
		}
	}
	// Drop components that are out of band or collide with an earlier one
	// (within 2 bins: the fit can't tell them apart).
	core := map[int]bool{0: true, 3: true, 5: true, 6: true}
	r.Stereo = r.HasPilot && r.HasTone
	for i, fq := range freqs {
		if math.IsNaN(fq) {
			continue
		}
		if fq <= 2*bin || fq >= fs/2-2*bin {
			freqs[i] = math.NaN()
			if core[i] {
				r.Stereo = false
			}
			continue
		}
		for j := 0; j < i; j++ {
			if !math.IsNaN(freqs[j]) && math.Abs(freqs[j]-fq) < 2*bin {
				freqs[i] = math.NaN()
				if core[i] {
					r.Stereo = false
				}
				break
			}
		}
	}

	ph, resid := f.lsq(xc, fs, freqs)
	r.Resid = resid
	get := func(i int) complex128 {
		if v, ok := ph[i]; ok {
			return v
		}
		return 0
	}
	r.Tone, r.Harm[0], r.Harm[1] = get(0), get(1), get(2)
	r.Pilot, r.Car, r.Lower, r.Upper = get(3), get(4), get(5), get(6)
	return r
}

// lsq solves the window-weighted least-squares fit of cos/sin pairs at the
// given frequencies (NaN = skip). Returns phasors by index and the weighted
// RMS residual.
func (f *Fitter) lsq(x []float64, fs float64, freqs []float64) (map[int]complex128, float64) {
	n := len(x)
	var idx []int
	for i, fq := range freqs {
		if !math.IsNaN(fq) {
			idx = append(idx, i)
		}
	}
	out := map[int]complex128{}
	if len(idx) == 0 {
		return out, rms(x)
	}
	k := 2 * len(idx)
	cols := make([][]float64, k)
	t0 := -float64(n) / 2
	for c, i := range idx {
		cs, sn := make([]float64, n), make([]float64, n)
		w := 2 * math.Pi * freqs[i] / fs
		rot := complex(math.Cos(w), math.Sin(w))
		z := cmplx.Rect(1, w*t0)
		for s := 0; s < n; s++ {
			if s&1023 == 0 { // re-anchor to stop the recurrence drifting
				z = cmplx.Rect(1, w*(t0+float64(s)))
			}
			cs[s], sn[s] = real(z), imag(z)
			z *= rot
		}
		cols[2*c], cols[2*c+1] = cs, sn
	}
	ata := mat.NewSymDense(k, nil)
	atb := mat.NewVecDense(k, nil)
	for a := 0; a < k; a++ {
		ca := cols[a]
		s := 0.0
		for i := 0; i < n; i++ {
			s += f.win[i] * ca[i] * x[i]
		}
		atb.SetVec(a, s)
		for b := a; b < k; b++ {
			cb := cols[b]
			s := 0.0
			for i := 0; i < n; i++ {
				s += f.win[i] * ca[i] * cb[i]
			}
			ata.SetSym(a, b, s)
		}
	}
	var coef mat.VecDense
	var ch mat.Cholesky
	if ch.Factorize(ata) {
		if err := ch.SolveVecTo(&coef, atb); err != nil {
			return out, rms(x)
		}
	} else if err := coef.SolveVec(ata, atb); err != nil {
		return out, rms(x)
	}
	for c, i := range idx {
		a, b := coef.AtVec(2*c), coef.AtVec(2*c+1)
		out[i] = complex(a, -b) // a·cos + b·sin = Re{(a - jb) e^{jωt}}
	}
	// Weighted residual RMS.
	num, den := 0.0, 0.0
	for i := 0; i < n; i++ {
		m := 0.0
		for c := 0; c < k; c++ {
			m += coef.AtVec(c) * cols[c][i]
		}
		e := x[i] - m
		num += f.win[i] * e * e
		den += f.win[i]
	}
	return out, math.Sqrt(num / den)
}

// refine maximises the windowed DTFT magnitude around f0 (golden section
// over ±half a bin).
func (f *Fitter) refine(x []float64, fs, f0, bin float64) float64 {
	g := func(fq float64) float64 {
		w := 2 * math.Pi * fq / fs
		rot := cmplx.Rect(1, -w)
		z := complex(1, 0)
		var acc complex128
		for i, v := range x {
			if i&1023 == 0 {
				z = cmplx.Rect(1, -w*float64(i))
			}
			acc += complex(v*f.win[i], 0) * z
			z *= rot
		}
		return cmplx.Abs(acc)
	}
	a, b := f0-0.6*bin, f0+0.6*bin
	const gr = 0.6180339887498949
	c, d := b-gr*(b-a), a+gr*(b-a)
	gc, gd := g(c), g(d)
	for b-a > 1e-4 {
		if gc > gd {
			b, d, gd = d, c, gc
			c = b - gr*(b-a)
			gc = g(c)
		} else {
			a, c, gc = c, d, gd
			d = a + gr*(b-a)
			gd = g(d)
		}
	}
	return (a + b) / 2
}

func peakIn(amp []float64, bin, lo, hi float64) (int, float64) {
	i1, i2 := int(lo/bin), int(hi/bin)
	if i1 < 1 {
		i1 = 1
	}
	if i2 > len(amp)-2 {
		i2 = len(amp) - 2
	}
	best, k := 0.0, i1
	for i := i1; i <= i2; i++ {
		if amp[i] > best {
			best, k = amp[i], i
		}
	}
	return k, best
}

// interp refines a peak bin by a parabola through the log amplitudes.
func interp(amp []float64, k int) float64 {
	if k < 1 || k >= len(amp)-1 || amp[k-1] <= 0 || amp[k+1] <= 0 {
		return float64(k)
	}
	a, b, c := math.Log(amp[k-1]), math.Log(amp[k]), math.Log(amp[k+1])
	den := a - 2*b + c
	if den == 0 {
		return float64(k)
	}
	return float64(k) + 0.5*(a-c)/den
}

func medianAmp(amp []float64, i1, i2 int) float64 {
	if i1 < 1 {
		i1 = 1
	}
	if i2 > len(amp) {
		i2 = len(amp)
	}
	if i2 <= i1 {
		return 0
	}
	s := append([]float64(nil), amp[i1:i2]...)
	// nth_element would do; a full sort of a few thousand values is cheap.
	sort.Float64s(s)
	return s[len(s)/2]
}

func rms(x []float64) float64 {
	s := 0.0
	for _, v := range x {
		s += v * v
	}
	return math.Sqrt(s / float64(len(x)))
}
