package source

import (
	"math"
	"math/rand"
	"testing"

	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
)

// The whole live chain minus the dongle: IG-37 composite → FM at 75 kHz-ish
// deviation, carrier 37 kHz off where we tuned, 8-bit I/Q with noise →
// acquire, AFC, demodulate → fit. Must read what the direct composite reads.
func TestFMChainPreservesReadout(t *testing.T) {
	p := mpx.DefaultSim()
	p.NoiseDB = -200
	sim := mpx.NewSim(p, rxInRate)
	mod := NewFMModulator(-250e3+37e3, 0.5)
	rng := rand.New(rand.NewSource(3))
	noise := func() float64 { return 0.005 * rng.NormFloat64() }

	rx := NewFMReceiver()
	var y []float64
	for i := 0; i < 12; i++ { // 12 × 50 ms
		iq := mod.Modulate(sim.Generate(51200), noise)
		if !rx.Locked() && !rx.Acquire(iq, -250e3, 100e3) {
			t.Fatal("no acquisition")
		}
		out, _ := rx.Process(iq)
		y = append(y, out...)
	}
	t.Logf("carrier at %.0f Hz (true %.0f)", rx.Carrier(), -250e3+37e3)
	if math.Abs(rx.Carrier()-(-250e3+37e3)) > 50 {
		t.Errorf("AFC did not settle: %.0f", rx.Carrier())
	}
	const n = 32768
	f := mpx.NewFitter(n).Fit(y[len(y)-n:], RxOutRate, nil)
	r, ok := f.Ratios()
	if !ok || !f.Stereo {
		t.Fatal("no stereo fit")
	}
	o := r.Read(true, 0)
	t.Logf("%s err %.3f° level %.3f dB α %.3f° sep %.2f dB leak %.1f dB snr %.0f dB",
		o.Mode, o.ModeErrDeg, o.LevelDB, o.AudioPhaseDeg, o.SepDB, o.LeakDB, o.SNRDB)
	if o.Mode != mpx.ModePhase {
		t.Fatalf("mode %s", o.Mode)
	}
	check := func(name string, got, want, tol float64) {
		if math.Abs(got-want) > tol {
			t.Errorf("%s = %.3f, want %.3f ± %g", name, got, want, tol)
		}
	}
	check("modeErr", o.ModeErrDeg, 2*p.L4ErrDeg, 0.2)
	check("level", o.LevelDB, p.LevelDB, 0.03)
	check("audio phase", o.AudioPhaseDeg, -360*p.ToneHz*p.DelayUs*1e-6, 0.2)
	check("pilotHz", o.PilotHz, p.PilotHz, 0.05)
}
