// Package dsp holds the filtering building blocks: Kaiser-window FIR design
// and streaming decimators whose state carries across calls, so a signal fed
// in pieces comes out identical to the same signal fed whole (no per-block
// start-up transients).
package dsp

import "math"

// KaiserLowPass designs a linear-phase low-pass FIR by the Kaiser window
// method. pass and stop are the band edges in Hz, atten the stop-band
// attenuation in dB. The length is always odd, so the group delay is a whole
// number of samples, (len-1)/2. Taps are normalised to unity gain at DC.
func KaiserLowPass(pass, stop, fs, atten float64) []float64 {
	dw := 2 * math.Pi * (stop - pass) / fs
	n := int(math.Ceil((atten-8)/(2.285*dw))) + 1
	if n%2 == 0 {
		n++
	}
	if n < 3 {
		n = 3
	}
	var beta float64
	switch {
	case atten > 50:
		beta = 0.1102 * (atten - 8.7)
	case atten >= 21:
		beta = 0.5842*math.Pow(atten-21, 0.4) + 0.07886*(atten-21)
	}

	fc := (pass + stop) / 2 / fs // cutoff in cycles/sample, mid-transition
	m := float64(n-1) / 2
	i0b := besselI0(beta)
	h := make([]float64, n)
	sum := 0.0
	for i := range h {
		x := float64(i) - m
		s := 2 * fc
		if x != 0 {
			s = math.Sin(2*math.Pi*fc*x) / (math.Pi * x)
		}
		r := x / m
		h[i] = s * besselI0(beta*math.Sqrt(math.Max(0, 1-r*r))) / i0b
		sum += h[i]
	}
	for i := range h {
		h[i] /= sum
	}
	return h
}

func besselI0(x float64) float64 {
	sum, term := 1.0, 1.0
	for k := 1; k < 64; k++ {
		f := x / (2 * float64(k))
		term *= f * f
		sum += term
		if term < 1e-14*sum {
			break
		}
	}
	return sum
}

// Decimator low-pass filters a real stream and keeps every m-th output,
// computing only the outputs it keeps.
type Decimator struct {
	h    []float64
	m    int
	buf  []float64
	next int // start in buf of the next output's window
}

func NewDecimator(h []float64, m int) *Decimator {
	return &Decimator{h: h, m: m, buf: make([]float64, len(h)-1)}
}

func (d *Decimator) Process(in []float64) []float64 {
	d.buf = append(d.buf, in...)
	n := len(d.h)
	out := make([]float64, 0, len(in)/d.m+1)
	i := d.next
	for ; i+n <= len(d.buf); i += d.m {
		w := d.buf[i : i+n]
		acc := 0.0
		for k, c := range d.h {
			acc += c * w[n-1-k]
		}
		out = append(out, acc)
	}
	drop := len(d.buf) - (n - 1)
	d.next = i - drop
	copy(d.buf, d.buf[drop:])
	d.buf = d.buf[:n-1]
	return out
}

// ComplexDecimator is Decimator for complex (I/Q) streams with real taps.
type ComplexDecimator struct {
	h    []float64
	m    int
	buf  []complex128
	next int
}

func NewComplexDecimator(h []float64, m int) *ComplexDecimator {
	return &ComplexDecimator{h: h, m: m, buf: make([]complex128, len(h)-1)}
}

func (d *ComplexDecimator) Process(in []complex128) []complex128 {
	d.buf = append(d.buf, in...)
	n := len(d.h)
	out := make([]complex128, 0, len(in)/d.m+1)
	i := d.next
	for ; i+n <= len(d.buf); i += d.m {
		w := d.buf[i : i+n]
		var re, im float64
		for k, c := range d.h {
			v := w[n-1-k]
			re += c * real(v)
			im += c * imag(v)
		}
		out = append(out, complex(re, im))
	}
	drop := len(d.buf) - (n - 1)
	d.next = i - drop
	copy(d.buf, d.buf[drop:])
	d.buf = d.buf[:n-1]
	return out
}

// Chain runs real decimators in series.
type Chain []*Decimator

func (c Chain) Process(in []float64) []float64 {
	for _, d := range c {
		in = d.Process(in)
	}
	return in
}

// Factor is the total decimation of the chain.
func (c Chain) Factor() int {
	f := 1
	for _, d := range c {
		f *= d.m
	}
	return f
}

// NewChain builds a multi-stage decimator from rate fs by the given factors,
// each stage keeping [0, pass] clean: its stop band starts where aliases
// would fold back onto the pass band (stage output rate - pass).
func NewChain(fs float64, factors []int, pass, atten float64) Chain {
	var c Chain
	for _, m := range factors {
		out := fs / float64(m)
		c = append(c, NewDecimator(KaiserLowPass(pass, out-pass, fs, atten), m))
		fs = out
	}
	return c
}

// Transient is how many output samples at the start are still settling
// (zero-initialised filter history).
func (c Chain) Transient() int {
	in, f := 0.0, 1.0
	for _, d := range c {
		in += float64(len(d.h)-1) * f
		f *= float64(d.m)
	}
	return int(in/f) + 1
}

// Convolve returns the cascade of two FIRs.
func Convolve(a, b []float64) []float64 {
	out := make([]float64, len(a)+len(b)-1)
	for i, x := range a {
		for j, y := range b {
			out[i+j] += x * y
		}
	}
	return out
}

// InvSinc undoes the sin(πf/fs)/(πf/fs) droop of a one-sample average (such
// as a phase-difference FM discriminator) to within ~1e-5 up to fs/7.
var InvSinc = []float64{-1.0 / 24, 1 + 1.0/12, -1.0 / 24}
