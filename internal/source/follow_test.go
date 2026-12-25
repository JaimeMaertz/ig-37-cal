package source

import (
	"errors"
	"math"
	"math/cmplx"
	"math/rand"
	"testing"

	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
)

// fakeDongle plays an FM IG-37 at rf Hz from the requested frequency, and sees
// only what is within its band wherever it is tuned.
type fakeDongle struct {
	rf, centre, ph, amp float64
	sim                 *mpx.Sim
	rng                 *rand.Rand
	tunes               int
}

func newFake(rf float64) *fakeDongle {
	p := mpx.DefaultSim()
	p.NoiseDB, p.Mode = -30, mpx.ModeLeft
	p.L4ErrDeg, p.NetworkDeg, p.LevelDB, p.DelayUs = 0, 45, 0, 2.4
	return &fakeDongle{rf: rf, amp: 0.4, sim: mpx.NewSim(p, rxInRate), rng: rand.New(rand.NewSource(3))}
}

func (d *fakeDongle) tune(offset float64) error { d.centre = offset; d.tunes++; return nil }

func (d *fakeDongle) read() []complex128 {
	iq := make([]complex128, 128000)
	amp := d.amp
	if math.Abs(d.rf-d.centre) > 480e3 {
		amp = 0
	}
	for i, dev := range d.sim.Generate(len(iq)) {
		d.ph += 2 * math.Pi * (d.rf - d.centre + dev) / rxInRate
		v := cmplx.Rect(amp, d.ph)
		// The spike at the dongle's centre is part of the picture.
		iq[i] = complex(quant8(real(v)+0.02+0.005*d.rng.NormFloat64()), quant8(imag(v)+0.02+0.005*d.rng.NormFloat64()))
	}
	return iq
}

func (d *fakeDongle) run(f *Follower, buffers int) (y []float64) {
	for i := 0; i < buffers; i++ {
		if o := f.Feed(d.read()); o == nil {
			y = nil
		} else {
			y = append(y, o...)
		}
	}
	return y
}

// Wherever the carrier is in the search range, on either side, the reading must
// be the true one; outside it there must be none.
func TestFollowerRange(t *testing.T) {
	for _, rel := range []float64{-340, -300, -240, -210, -176, -100, 0, 100, 210, 300, 340} {
		d := newFake(rel * 1e3)
		f := &Follower{RX: NewFMReceiver(), Retune: d.tune}
		y := d.run(f, 20)
		if len(y) < 32768 || !f.Tracking() {
			t.Errorf("%+.0f kHz: no lock (%q)", rel, f.Message)
			continue
		}
		r, ok := mpx.NewFitter(32768).Fit(y[len(y)-32768:], RxOutRate, nil).Ratios()
		o := r.Read(ok, 0)
		if math.Abs(f.Offset()-rel*1e3) > 300 || o.Mode != mpx.ModeLeft || math.Abs(o.LevelDB) > 0.05 || o.SepDB < 41 {
			t.Errorf("%+.0f kHz: tracked to %+.1f kHz, %s, level %+.2f dB, separation %.1f dB", rel, f.Offset()/1e3, o.Mode, o.LevelDB, o.SepDB)
		}
	}
	for _, rel := range []float64{-460, -400, 400, 460, 900} {
		d := newFake(rel * 1e3)
		f := &Follower{RX: NewFMReceiver(), Retune: d.tune}
		if y := d.run(f, 20); f.Tracking() || y != nil {
			t.Errorf("%+.0f kHz: locked at %+.1f kHz, want no lock", rel, f.Offset()/1e3)
		}
	}
}

// Turning RF FREQ ADJUST must be followed, however far it goes within range,
// and a jump must not leave a lock on nothing useful.
func TestFollowerFollowsTheDial(t *testing.T) {
	d := newFake(-100e3)
	f := &Follower{RX: NewFMReceiver(), Retune: d.tune}
	d.run(f, 12)
	for i := 0; i < 40; i++ { // slowly across 300 kHz
		d.rf += 7.5e3
		f.Feed(d.read())
	}
	d.run(f, 25)
	if !f.Tracking() || math.Abs(f.Offset()-d.rf) > 300 {
		t.Errorf("after turning: tracking %v at %+.1f kHz, want %+.1f", f.Tracking(), f.Offset()/1e3, d.rf/1e3)
	}
	d.rf -= 130e3
	d.run(f, 30)
	if !f.Tracking() || math.Abs(f.Offset()-d.rf) > 300 {
		t.Errorf("after a jump: tracking %v at %+.1f kHz, want %+.1f", f.Tracking(), f.Offset()/1e3, d.rf/1e3)
	}
}

func TestFollowerSaysWhy(t *testing.T) {
	d := newFake(0)
	d.amp = 0
	f := &Follower{RX: NewFMReceiver(), Retune: d.tune}
	if d.run(f, 10) != nil || f.Message == "" {
		t.Errorf("no carrier: message %q", f.Message)
	}
	f = &Follower{RX: NewFMReceiver(), Retune: func(float64) error { return errors.New("refused") }}
	if d.run(f, 3) != nil || f.Message != "couldn't tune the dongle: refused" {
		t.Errorf("tuning refused: message %q", f.Message)
	}
}
