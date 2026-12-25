package mpx

import (
	"math"
	"testing"
)

const testHop = 8192

// liveBench runs composite through the same steps as the live loop: 128 ms
// blocks every 32 ms, average, latch.
type liveBench struct {
	fit   *Fitter
	avg   Averager
	bench *Bench
	latch *Latch
	buf   []float64
}

func newLiveBench() *liveBench {
	b := NewBench()
	return &liveBench{fit: NewFitter(testN), avg: Averager{Tau: 0.5}, bench: b, latch: NewLatch(b)}
}

// feed adds samples and calls each after every block.
func (l *liveBench) feed(y []float64, each func()) {
	l.buf = append(l.buf, y...)
	for len(l.buf) >= testN {
		f := l.fit.Fit(l.buf[:testN], testFs, nil)
		r, ok := f.Ratios()
		var a Ratios
		if ok {
			a = l.avg.Add(r, testHop/testFs)
		} else {
			l.avg.Reset()
		}
		l.latch.Add(testHop/testFs, r.Read(ok && f.Stereo, 0), a, l.avg.Tau)
		if l.latch.Mixed() {
			l.avg.Reset()
		}
		l.buf = l.buf[testHop:]
		if each != nil {
			each()
		}
	}
}

func secs(s float64) int { return int(s * testFs) }

func benchSim() (*Sim, SimParams) {
	p := DefaultSim()
	p.L4ErrDeg, p.NetworkDeg, p.LevelDB, p.DelayUs, p.NoiseDB = 0, 45, 0, 2.4, -30
	return NewSim(p, testFs), p
}

// Switching FUNCTION must never put a half-switched block in the bench. The
// switch lands at several places within a block, going both ways.
func TestSwitchingKeepsBenchClean(t *testing.T) {
	t.Parallel()
	s, p := benchSim()
	l := newLiveBench()
	bad := 0
	check := func() {
		m := l.bench.Model()
		for name, v := range map[string]*float64{"L4": m.L4ErrPilot, "left": m.NetLeft, "right": m.NetRight} {
			want := 45.0
			if name == "L4" {
				want = 0
			}
			if v != nil && math.Abs(*v-want) > 0.15 {
				if bad++; bad < 6 {
					t.Errorf("t=%.2f s: %s = %.2f, want %.2f", l.latch.t, name, *v, want)
				}
			}
		}
	}
	for i, m := range []Mode{ModePhase, ModeLeft, ModeRight, ModePhase, ModeRight, ModeLeft, ModePhase} {
		p.Mode = m
		s.SetParams(p)
		l.feed(s.Generate(secs(2.6)+i*1700), check)
	}
	if m := l.bench.Model(); len(m.Have) != 3 || len(m.Stale) != 0 {
		t.Errorf("have %v, stale %v; want all three and none stale", m.Have, m.Stale)
	}
}

// The audio oscillator dying mid-mode must not leave garbage behind.
func TestToneDropoutKeepsBenchClean(t *testing.T) {
	t.Parallel()
	s, p := benchSim()
	l := newLiveBench()
	for _, m := range []Mode{ModeLeft, ModePhase} {
		p.Mode = m
		s.SetParams(p)
		l.feed(s.Generate(secs(2.6)), nil)
	}
	check := func() {
		m := l.bench.Model()
		if m.NetLeft == nil || math.Abs(*m.NetLeft-45) > 0.15 || math.Abs(*m.L4ErrPilot) > 0.15 {
			t.Fatalf("t=%.2f s: bench corrupted: %+v", l.latch.t, m)
		}
	}
	live := p
	dead := p
	// The tone falls to 1/140 while the noise, leak and pilot stay put.
	dead.ToneDev = p.ToneDev / 140
	dead.NoiseDB, dead.LeakDB = p.NoiseDB+43, p.LeakDB+43
	for i := 0; i < 3; i++ {
		s.SetParams(dead)
		l.feed(s.Generate(secs(2)), check)
		s.SetParams(live)
		l.feed(s.Generate(secs(2.6)), check)
	}
}

// Turning L4 after LEFT was read must not change LEFT's shift, and must mark
// the old LEFT reading; the same for a level change.
func TestStaleReadings(t *testing.T) {
	t.Parallel()
	read := func(l4, level float64, m Mode) Ratios {
		_, p := benchSim()
		p.L4ErrDeg, p.LevelDB, p.Mode = l4, level, m
		_, r := measure(t, p)
		return r
	}
	b := NewBench()
	step := func(m Mode, r Ratios) BenchModel { b.Update(m, r); return b.Model() }
	step(ModePhase, read(6, 0, ModePhase))
	if m := step(ModeLeft, read(6, 0, ModeLeft)); len(m.Stale) != 0 {
		t.Fatalf("fresh LEFT marked stale")
	}
	m := step(ModePhase, read(0, 0, ModePhase))
	near(t, "LEFT shift after L4 moved", *m.NetLeft, 45, 0.1)
	near(t, "L4", *m.L4ErrPilot, 0, 0.1)
	if len(m.Stale) != 1 || m.Stale[0] != ModeLeft {
		t.Errorf("stale = %v after L4 moved, want [left]", m.Stale)
	}
	if m = step(ModeLeft, read(0, 0, ModeLeft)); len(m.Stale) != 0 {
		t.Errorf("stale = %v after re-reading LEFT", m.Stale)
	}
	if m = step(ModeRight, read(0, 0.25, ModeRight)); len(m.Stale) != 2 {
		t.Errorf("stale = %v after the level moved, want [phase left]", m.Stale)
	}
}

// A control turned in LEFT leaves the PHASE TEST reading out of date. Until it's
// read again there must be no L4 error and no shift built on it, and afterwards
// the shift must be right again.
func TestControlsMovedInLeft(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		turn  func(*SimParams)
		phase bool // the pilot moved, so L4 and the shifts are unknown until re-read
	}{
		{"L4 by 4°", func(p *SimParams) { p.L4ErrDeg = 4 }, true},
		{"L4 by 0.5°", func(p *SimParams) { p.L4ErrDeg = 0.5 }, true},
		{"L7 by 1 dB", func(p *SimParams) { p.LevelDB = 1 }, false},
		{"L5 to -3°", func(p *SimParams) { p.DelayUs = 8.3 }, false},
		{"PILOT LEVEL by 10%", func(p *SimParams) { p.PilotDev *= 1.1 }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, p := benchSim()
			l := newLiveBench()
			in := func(m Mode) BenchModel {
				p.Mode = m
				s.SetParams(p)
				l.feed(s.Generate(secs(2.8)), nil)
				return l.bench.Model()
			}
			in(ModePhase)
			in(ModeRight)
			if m := in(ModeLeft); len(m.Stale) != 0 || m.NetLeft == nil || m.BestLevelDB == nil {
				t.Fatalf("untouched: stale %v, model %+v", m.Stale, m)
			}
			c.turn(&p)
			m := in(ModeLeft)
			if len(m.Stale) != 2 || m.Stale[0] != ModePhase || m.Stale[1] != ModeRight {
				t.Errorf("stale = %v, want [phase right]", m.Stale)
			}
			if c.phase && (m.L4ErrPilot != nil || m.NetLeft != nil) {
				t.Errorf("L4 error or LEFT shift still shown from the old PHASE TEST")
			}
			m = in(ModePhase)
			near(t, "L4", *m.L4ErrPilot, p.L4ErrDeg, 0.1)
			near(t, "LEFT shift", *m.NetLeft, 45, 0.15)
			if len(m.Stale) != 1 || m.Stale[0] != ModeRight {
				t.Errorf("stale = %v after PHASE TEST, want [right]", m.Stale)
			}
			if m = in(ModeRight); len(m.Stale) != 0 || m.BestLevelDB == nil {
				t.Errorf("stale = %v after RIGHT, want none", m.Stale)
			}
			near(t, "RIGHT shift", *m.NetRight, 45, 0.15)
			near(t, "audio phase", *m.AudioPhaseDeg, -360*p.ToneHz*p.DelayUs*1e-6, 0.1)
		})
	}
}

// The level target is absolute, however far off the level is now.
func TestLevelTargetIsAbsolute(t *testing.T) {
	t.Parallel()
	for _, level := range []float64{-7, -4, 0, 4} {
		b := NewBench()
		for _, m := range []Mode{ModePhase, ModeLeft, ModeRight} {
			_, p := benchSim()
			p.LevelDB, p.Mode = level, m
			_, r := measure(t, p)
			b.Update(m, r)
		}
		near(t, "target", *b.Model().BestLevelDB, 0, 0.03)
	}
}
