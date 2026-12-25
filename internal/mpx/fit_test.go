package mpx

import (
	"math"
	"testing"
)

const testFs = 256000.0
const testN = 32768

func measure(t *testing.T, p SimParams) (Readout, Ratios) {
	t.Helper()
	s := NewSim(p, testFs)
	s.Generate(5000) // start mid-stream: phases must not depend on block start
	f := NewFitter(testN).Fit(s.Generate(testN), testFs, nil)
	r, ok := f.Ratios()
	if !ok || !f.Stereo {
		t.Fatalf("no stereo fit: %+v", f)
	}
	return r.Read(true, 0), r
}

func near(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.4f, want %.4f ± %g", name, got, want, tol)
	}
}

func TestRecoversPlantedErrors(t *testing.T) {
	p := DefaultSim()
	p.NoiseDB = -80
	wantAlpha := -360 * p.ToneHz * p.DelayUs * 1e-6
	for _, tc := range []struct {
		mode Mode
		err  float64 // expected mode error, 38 kHz deg
	}{
		{ModePhase, 2 * p.L4ErrDeg},
		{ModeLeft, 2 * (p.L4ErrDeg + p.NetworkDeg - 45)},
		{ModeRight, 2 * (p.L4ErrDeg - p.NetworkDeg + 45)},
	} {
		p.Mode = tc.mode
		o, _ := measure(t, p)
		if o.Mode != tc.mode {
			t.Fatalf("%s: detected %s (carrier %.1f°)", tc.mode, o.Mode, o.CarrierDeg)
		}
		t.Logf("%s: carrier %.3f° modeErr %.3f° level %.4f dB α %.3f° sep %.2f dB leak %.2f thd %.3f%% pilot %.1f%%", o.Mode, o.CarrierDeg, o.ModeErrDeg, o.LevelDB, o.AudioPhaseDeg, o.SepDB, o.LeakDB, o.THDPct, o.PilotPct)
		near(t, string(tc.mode)+" modeErr", o.ModeErrDeg, tc.err, 0.05)
		near(t, string(tc.mode)+" level", o.LevelDB, p.LevelDB, 0.01)
		near(t, string(tc.mode)+" audioPhase", o.AudioPhaseDeg, wantAlpha, 0.05)
		near(t, string(tc.mode)+" leak", o.LeakDB, p.LeakDB, 0.1)
		near(t, string(tc.mode)+" pilotHz", o.PilotHz, p.PilotHz, 0.01)
		near(t, string(tc.mode)+" toneHz", o.ToneHz, p.ToneHz, 0.01)
		near(t, string(tc.mode)+" thd", o.THDPct, p.HarmonicPct, 0.02)
	}
}

func TestIdealLeftOnlyIsClean(t *testing.T) {
	p := SimParams{Mode: ModeLeft, ToneHz: 1000, PilotHz: 19000, ToneDev: 30000, PilotDev: 7000,
		NetworkDeg: 45, LeakDB: -200, NoiseDB: -200}
	o, _ := measure(t, p)
	if o.SepDB < 80 {
		t.Errorf("ideal L-only separation %.1f dB, want > 80", o.SepDB)
	}
	near(t, "modeErr", o.ModeErrDeg, 0, 0.01)
	near(t, "level", o.LevelDB, 0, 0.001)
}

// The bench model should recover L4 and the network from three modes and
// predict the separation the analysis of the set-7 captures gave (~34 dB).
func TestBenchModel(t *testing.T) {
	p := DefaultSim()
	p.NoiseDB = -80
	b := NewBench()
	for _, m := range []Mode{ModePhase, ModeLeft, ModeRight} {
		p.Mode = m
		o, r := measure(t, p)
		b.Update(o.Mode, r)
	}
	bm := b.Model()
	if bm.L4ErrPilot == nil || bm.NetLeft == nil || bm.NetRight == nil {
		t.Fatalf("incomplete model: %+v", bm)
	}
	t.Logf("bench: L4 %.3f net %.3f/%.3f now %v afterL4 %v afterAll %v level %.3f", *bm.L4ErrPilot, *bm.NetLeft, *bm.NetRight, bm.Now, bm.AfterL4, bm.AfterAll, *bm.BestLevelDB)
	near(t, "L4 pilot err", *bm.L4ErrPilot, p.L4ErrDeg, 0.05)
	near(t, "net left", *bm.NetLeft, p.NetworkDeg, 0.05)
	near(t, "net right", *bm.NetRight, p.NetworkDeg, 0.05)
	// After fixing L4 and level, only the audio phase (2.3°) limits: ~34 dB.
	for _, m := range []Mode{ModeLeft, ModeRight} {
		near(t, "afterAll "+string(m), bm.AfterAll[m], 33.9, 0.3)
	}
}
