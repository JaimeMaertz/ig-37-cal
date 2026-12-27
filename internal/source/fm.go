package source

import (
	"math"
	"math/cmplx"
	"sort"
	"sync"

	"gonum.org/v1/gonum/dsp/fourier"

	"github.com/JaimeMaertz/ig-37-cal/internal/dsp"
)

// FMReceiver turns 8-bit-style I/Q at 2.048 MS/s into composite in Hz of
// deviation at 256 kS/s:
//
//	mix the carrier to 0 Hz → channel filter ±150 kHz, /4 → discriminator
//	(512 kS/s) → low-pass 60 kHz, /2.
//
// The carrier is kept centred by a slow AFC on the discriminator's mean, so
// the IG-37 drifting (its RF oscillator is a free-running 6AN8) doesn't
// matter; Acquire finds it in the first place.
type FMReceiver struct {
	mu      sync.Mutex
	fsIn    float64
	carrier float64 // carrier frequency relative to the dongle centre, Hz
	phase   float64
	chanDec *dsp.ComplexDecimator
	audDec  *dsp.Decimator
	prev    complex128
	locked  bool
}

const (
	// Twice what the signal needs. The dongle's response falls off towards the
	// edges of its band, and at 1.024 MS/s that lowered the measured subcarrier
	// level by 0.02 dB with the carrier in its usual place, and by 0.13 dB once
	// it had drifted 60 kHz further out (2026-12-27).
	rxInRate  = 2.048e6
	rxMidRate = 512e3
	RxOutRate = 256e3
)

func NewFMReceiver() *FMReceiver {
	return &FMReceiver{
		fsIn:    rxInRate,
		chanDec: dsp.NewComplexDecimator(dsp.KaiserLowPass(150e3, rxMidRate-150e3, rxInRate, 60), rxInRate/rxMidRate),
		// The discriminator measures phase change per sample, i.e. averages
		// the frequency over one sample: -0.08 dB at 38 kHz. InvSinc puts it back.
		audDec: dsp.NewDecimator(dsp.Convolve(dsp.KaiserLowPass(60e3, RxOutRate-60e3, rxMidRate, 80), dsp.InvSinc), 2),
	}
}

// Carrier is where the receiver thinks the carrier is, relative to the
// dongle's centre frequency.
func (r *FMReceiver) Carrier() float64 { r.mu.Lock(); defer r.mu.Unlock(); return r.carrier }

func (r *FMReceiver) SetCarrier(hz float64) {
	r.mu.Lock()
	r.carrier = hz
	r.locked = true
	r.mu.Unlock()
}

func (r *FMReceiver) Locked() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.locked }

func (r *FMReceiver) Unlock() { r.mu.Lock(); r.locked = false; r.mu.Unlock() }

// Acquire finds the FM carrier in a block of I/Q: the strongest signal whose
// centre is within span of around (both relative to the dongle's centre).
// Only ±430 kHz is searched, because of the dongle's anti-alias roll-off.
// Returns false if nothing stands out, or if the strongest signal is centred
// outside the span.
func (r *FMReceiver) Acquire(iq []complex128, around, span float64) bool {
	const n = 1 << 14
	if len(iq) < n {
		return false
	}
	fft := fourier.NewCmplxFFT(n)
	win := dsp.BlackmanHarris(n)
	pw := make([]float64, n)
	for off := 0; off+n <= len(iq); off += n {
		buf := make([]complex128, n)
		for i := range buf {
			buf[i] = iq[off+i] * complex(win[i], 0)
		}
		c := fft.Coefficients(nil, buf)
		for i, v := range c {
			a := cmplx.Abs(v)
			pw[i] += a * a
		}
	}
	bin := r.fsIn / n
	// Power in frequency order, DC at n/2.
	sp := make([]float64, n)
	for i := range pw {
		sp[fft.ShiftIdx(i)] = pw[i]
	}
	// Suppress the dongle's DC spike.
	for i := n/2 - 5; i <= n/2+5; i++ {
		sp[i] = 0
	}
	w := int(250e3 / bin)
	lo := int(math.Max(-430e3, around-span-125e3)/bin) + n/2
	hi := int(math.Min(430e3, around+span+125e3)/bin) + n/2
	best, at, sum := 0.0, 0, 0.0
	for i := lo; i < lo+w; i++ {
		sum += sp[i]
	}
	for i := lo; i+w < hi; i++ {
		if sum > best {
			best, at = sum, i+w/2
		}
		sum += sp[i+w] - sp[i]
	}
	// Compare with the median window: a carrier stands well above noise.
	med := append([]float64(nil), sp[lo:hi]...)
	sort.Float64s(med)
	floor := med[len(med)/2]
	if best < 20*floor*float64(w) {
		return false
	}
	// A narrow signal fills many windows equally well, so its centre is the
	// centre of its power, not of the window.
	for pass := 0; pass < 3; pass++ {
		var p, m float64
		for i := max(lo, at-w/2); i < min(hi, at+w/2); i++ {
			if e := sp[i] - floor; e > 0 {
				p += e
				m += e * float64(i)
			}
		}
		if p > 0 {
			at = int(math.Round(m / p))
		}
	}
	c := float64(at-n/2) * bin
	if math.Abs(c-around) > span {
		return false
	}
	r.SetCarrier(c)
	return true
}

// Process demodulates a chunk. It returns composite in Hz and the residual
// carrier offset it saw (already fed to the AFC).
func (r *FMReceiver) Process(iq []complex128) ([]float64, float64) {
	r.mu.Lock()
	f := r.carrier
	r.mu.Unlock()

	dw := -2 * math.Pi * f / r.fsIn
	mixed := make([]complex128, len(iq))
	for i, v := range iq {
		mixed[i] = v * cmplx.Rect(1, r.phase)
		r.phase += dw
	}
	r.phase = math.Mod(r.phase, 2*math.Pi)

	ch := r.chanDec.Process(mixed)
	disc := make([]float64, len(ch))
	k := rxMidRate / (2 * math.Pi)
	mean := 0.0
	for i, v := range ch {
		disc[i] = cmplx.Phase(v*cmplx.Conj(r.prev)) * k
		r.prev = v
		mean += disc[i]
	}
	if len(disc) > 0 {
		mean /= float64(len(disc))
	}
	// AFC: a slow loop so it never follows the modulation (whose mean is 0).
	r.mu.Lock()
	if math.Abs(mean) < 120e3 {
		r.carrier += 0.2 * mean
	}
	r.mu.Unlock()
	return r.audDec.Process(disc), mean
}

// FMModulator is the inverse, for the simulator: composite (Hz) at 2.048 MS/s
// in, carrier at offset Hz, 8-bit quantised I/Q out, like a dongle.
type FMModulator struct {
	fs, offset, amp float64
	phase           float64
}

func NewFMModulator(offset, amp float64) *FMModulator {
	return &FMModulator{fs: rxInRate, offset: offset, amp: amp}
}

func (m *FMModulator) Modulate(dev []float64, noise func() float64) []complex128 {
	out := make([]complex128, len(dev))
	for i, d := range dev {
		m.phase += 2 * math.Pi * (m.offset + d) / m.fs
		v := cmplx.Rect(m.amp, m.phase)
		re := quant8(real(v) + noise())
		im := quant8(imag(v) + noise())
		out[i] = complex(re, im)
	}
	m.phase = math.Mod(m.phase, 2*math.Pi)
	return out
}

// quant8 mimics the RTL2832's 8-bit unsigned samples mapped back to ±1.
func quant8(x float64) float64 {
	b := math.Round(x*127.5 + 127.5)
	b = math.Max(0, math.Min(255, b))
	return (b - 127.5) / 127.5
}

// BytesToIQ converts the dongle's interleaved unsigned bytes to ±1 I/Q and
// reports the RMS level and the fraction of samples at the rails.
func BytesToIQ(buf []byte) (iq []complex128, rms, clip float64) {
	iq = make([]complex128, len(buf)/2)
	s, c := 0.0, 0
	for i := range iq {
		a, b := buf[2*i], buf[2*i+1]
		if a == 0 || a == 255 || b == 0 || b == 255 {
			c++
		}
		re := (float64(a) - 127.5) / 127.5
		im := (float64(b) - 127.5) / 127.5
		iq[i] = complex(re, im)
		s += re*re + im*im
	}
	if len(iq) > 0 {
		rms = math.Sqrt(s / float64(len(iq)))
		clip = float64(c) / float64(len(iq))
	}
	return iq, rms, clip
}
