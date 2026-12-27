package mpx

import (
	"math"
	"math/cmplx"

	"github.com/JaimeMaertz/ig-37-cal/internal/dsp"
)

// DecodeM is how far Decode brings the sample rate down.
const DecodeM = 5

// AudioLowPass is the decoder's 15 kHz audio filter, which also removes the
// pilot. It's for composites sampled at about 250 kHz.
func AudioLowPass(fs float64) []float64 { return dsp.KaiserLowPass(15e3, 18.5e3, fs, 80) }

// Decode is an ideal pilot-locked stereo decoder: it returns L+R and L-R as
// audio at fs/DecodeM, on the scale where the test tone's L+R amplitude is
// |M| (so L is half their sum). f is the fit of a block and y a stretch of
// that same block starting at sample start. h is AudioLowPass(fs); its
// settling time is left out, and so is any DC. Without a pilot there is no L-R: diff is zero.
func (f Fit) Decode(y []float64, start int, h []float64) (sum, diff []float64) {
	mix := make([]float64, len(y))
	if f.HasPilot {
		// The regenerated subcarrier a perfect PLL would make: cos(2ωp t + β0),
		// β0 = 2·arg(pilot) + π/2, t from the block centre (the fit's origin).
		w := 2 * math.Pi * 2 * f.PilotHz / f.Fs
		beta0 := 2*cmplx.Phase(f.Pilot) + math.Pi/2
		for i, v := range y {
			mix[i] = 2 * v * math.Cos(w*(float64(start+i)-float64(f.N)/2)+beta0)
		}
	}
	sum = dsp.NewDecimator(h, DecodeM).Process(y)
	diff = dsp.NewDecimator(h, DecodeM).Process(mix)
	skip := min((len(h)-1)/DecodeM+1, len(sum))
	sum, diff = sum[skip:], diff[skip:]
	// 38 kHz leak and mistuning come out as DC, which a receiver's coupling
	// capacitors block.
	removeDC(sum)
	removeDC(diff)
	return sum, diff
}

// removeDC subtracts the mean, weighted by a window so that a part cycle of
// the tone at either end doesn't count as DC.
func removeDC(x []float64) {
	if len(x) == 0 {
		return
	}
	m, k := 0.0, 0.0
	for i, w := range dsp.BlackmanHarris(len(x)) {
		m, k = m+w*x[i], k+w
	}
	m /= k
	for i := range x {
		x[i] -= m
	}
}
