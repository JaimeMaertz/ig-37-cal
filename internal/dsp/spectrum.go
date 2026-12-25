package dsp

import (
	"math"
	"math/cmplx"

	"gonum.org/v1/gonum/dsp/fourier"
)

// BlackmanHarris returns the 4-term Blackman-Harris window (-92 dB sidelobes).
func BlackmanHarris(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		x := 2 * math.Pi * float64(i) / float64(n)
		w[i] = 0.35875 - 0.48829*math.Cos(x) + 0.14128*math.Cos(2*x) - 0.01168*math.Cos(3*x)
	}
	return w
}

// Spectrum computes a windowed amplitude spectrum: a sinusoid of amplitude A
// that falls on a bin reads A there. Returns amplitude per bin, 0..fs/2.
type Spectrum struct {
	n   int
	win []float64
	cg  float64 // coherent gain of the window
	fft *fourier.FFT
	buf []float64
}

func NewSpectrum(n int) *Spectrum {
	w := BlackmanHarris(n)
	s := 0.0
	for _, v := range w {
		s += v
	}
	return &Spectrum{n: n, win: w, cg: s / float64(n), fft: fourier.NewFFT(n), buf: make([]float64, n)}
}

func (s *Spectrum) Amplitude(x []float64) []float64 {
	mean := 0.0
	for _, v := range x[:s.n] {
		mean += v
	}
	mean /= float64(s.n)
	for i := range s.buf {
		s.buf[i] = (x[i] - mean) * s.win[i]
	}
	c := s.fft.Coefficients(nil, s.buf)
	out := make([]float64, len(c))
	k := 2 / (float64(s.n) * s.cg)
	for i, v := range c {
		out[i] = cmplx.Abs(v) * k
	}
	return out
}
