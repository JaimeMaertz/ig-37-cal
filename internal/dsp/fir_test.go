package dsp

import (
	"math"
	"math/cmplx"
	"testing"
)

// Feeding a stream in uneven pieces must give exactly the same output as
// feeding it whole: that's what removes per-block transients.
func TestDecimatorChunkInvariant(t *testing.T) {
	h := KaiserLowPass(20e3, 60e3, 256e3, 70)
	x := make([]float64, 10007)
	for i := range x {
		x[i] = math.Sin(float64(i)*0.37) + 0.3*math.Cos(float64(i)*1.9)
	}
	whole := NewDecimator(h, 3).Process(x)
	d := NewDecimator(h, 3)
	var parts []float64
	for i, step := 0, 1; i < len(x); i, step = i+step, step*2+1 {
		end := min(i+step, len(x))
		parts = append(parts, d.Process(x[i:end])...)
	}
	if len(parts) != len(whole) {
		t.Fatalf("len %d vs %d", len(parts), len(whole))
	}
	for i := range whole {
		if parts[i] != whole[i] {
			t.Fatalf("sample %d differs: %g vs %g", i, parts[i], whole[i])
		}
	}
}

func TestKaiserMeetsSpec(t *testing.T) {
	fs, pass, stop, att := 1e6, 60e3, 190e3, 80.0
	h := KaiserLowPass(pass, stop, fs, att)
	if len(h)%2 == 0 {
		t.Fatal("even length")
	}
	resp := func(f float64) float64 {
		var acc complex128
		for i, c := range h {
			acc += complex(c, 0) * cmplx.Rect(1, -2*math.Pi*f/fs*float64(i))
		}
		return 20 * math.Log10(cmplx.Abs(acc))
	}
	for f := 0.0; f <= pass; f += 5e3 {
		if r := resp(f); math.Abs(r) > 0.01 {
			t.Errorf("passband %g Hz: %.4f dB", f, r)
		}
	}
	for f := stop; f < fs/2; f += 7e3 {
		if r := resp(f); r > -att+1 {
			t.Errorf("stopband %g Hz: %.1f dB", f, r)
		}
	}
}
