package mpx

import (
	"math"
	"testing"
)

// The decoded waveforms and the fitted separation are worked out separately
// from the same block, so they have to agree, errors and all.
func TestDecodeMatchesReadout(t *testing.T) {
	const fs, n = 256000.0, 32768
	h := AudioLowPass(fs)
	ideal := SimParams{ToneHz: 1003.9, PilotHz: 19003, ToneDev: 30000, PilotDev: 7000, NetworkDeg: 45, LeakDB: -30, NoiseDB: -100}
	bad := ideal
	bad.L4ErrDeg, bad.NetworkDeg, bad.LevelDB, bad.DelayUs = 7.3, 51.2, 0.78, 6.4
	for _, c := range []struct {
		name string
		p    SimParams
	}{{"ideal", ideal}, {"misaligned", bad}} {
		for _, m := range []Mode{ModeLeft, ModeRight, ModePhase} {
			p := c.p
			p.Mode = m
			x := NewSim(p, fs).Generate(n)
			f := NewFitter(n).Fit(x, fs, nil)
			r, ok := f.Ratios()
			if !ok || !f.Stereo {
				t.Fatalf("%s %s: no stereo fit", c.name, m)
			}
			o := r.Read(true, 0)
			const start, used = 6000, 20000
			sum, diff := f.Decode(x[start:start+used], start, h)
			// A whole number of tone cycles, so RMS is steady.
			k := int(math.Round(60 / p.ToneHz * fs / DecodeM))
			var l, rr float64
			for i := 0; i < k; i++ {
				a, b := (sum[i]+diff[i])/2, (sum[i]-diff[i])/2
				l, rr = l+a*a, rr+b*b
			}
			sep := 10 * math.Log10(l/rr)
			if c.name == "ideal" && m != ModePhase {
				if math.Abs(sep) < 60 || (sep > 0) != (m == ModeLeft) {
					t.Errorf("ideal %s: decoded separation %.1f dB", m, sep)
				}
				continue
			}
			if math.Abs(sep-o.SepDB) > 0.1 {
				t.Errorf("%s %s: decoded %.2f dB, readout %.2f dB", c.name, m, sep, o.SepDB)
			}
			if lv := 10*math.Log10(2*l/float64(k)) - 20*math.Log10(o.ToneAmp); math.Abs(lv-o.LeftDB) > 0.1 {
				t.Errorf("%s %s: decoded left %.2f dB, readout %.2f dB", c.name, m, lv, o.LeftDB)
			}
		}
	}
}

// With no pilot there is nothing to decode L-R with: both sides are the tone.
func TestDecodeMono(t *testing.T) {
	const fs, n = 256000.0, 32768
	x := make([]float64, n)
	for i := range x {
		x[i] = 30000 * math.Sin(2*math.Pi*1000*float64(i)/fs)
	}
	f := NewFitter(n).Fit(x, fs, nil)
	if f.HasPilot {
		t.Fatal("found a pilot in a plain tone")
	}
	sum, diff := f.Decode(x, 0, AudioLowPass(fs))
	pk := 0.0
	for i := range sum {
		pk = math.Max(pk, math.Abs(sum[i]))
		if diff[i] != 0 {
			t.Fatal("L-R without a pilot")
		}
	}
	if math.Abs(pk-30000) > 100 {
		t.Errorf("tone amplitude %.0f, want 30000", pk)
	}
}
