package source

import (
	"context"
	"math/rand"
	"time"

	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
)

// Sim feeds the analyzer from mpx.Sim in real time. With RF set, the
// composite goes through an FM modulator, 8-bit quantisation and noise, and
// back through the same FMReceiver the RTL-SDR uses: that exercises the
// whole live chain without hardware.
type Sim struct {
	*mpx.Sim
	RF     bool
	rx     *FMReceiver
	offset float64
}

func NewSim(p mpx.SimParams, rf bool) *Sim {
	s := &Sim{RF: rf}
	if rf {
		s.Sim = mpx.NewSim(p, rxInRate)
		s.rx = NewFMReceiver()
		s.offset = -250e3
	} else {
		s.Sim = mpx.NewSim(p, RxOutRate)
	}
	return s
}

func (s *Sim) Rate() float64 { return RxOutRate }

func (s *Sim) Status() Status {
	st := Status{Kind: "sim", Label: "simulated IG-37", Units: "Hz", Rate: RxOutRate}
	if s.RF {
		st.Label += " through FM"
		st.Offset = s.rx.Carrier()
	}
	return st
}

func (s *Sim) Run(ctx context.Context, out chan<- Chunk) error {
	const dur = 32 * time.Millisecond
	tick := time.NewTicker(dur)
	defer tick.Stop()
	var mod *FMModulator
	rng := rand.New(rand.NewSource(2))
	noise := func() float64 { return 0.01 * rng.NormFloat64() }
	if s.RF {
		mod = NewFMModulator(s.offset, 0.5)
	}
	first := true
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		var y []float64
		if s.RF {
			iq := mod.Modulate(s.Generate(int(rxInRate*dur.Seconds())), noise)
			if !s.rx.Locked() {
				s.rx.Acquire(iq, s.offset, lockSpan)
			}
			y, _ = s.rx.Process(iq)
		} else {
			y = s.Generate(int(RxOutRate * dur.Seconds()))
		}
		select {
		case out <- Chunk{Samples: y, Gap: first}:
			first = false
		default:
		}
	}
}
