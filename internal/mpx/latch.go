package mpx

import "math"

// Latch decides which live readings the bench may keep. A measurement block
// is 128 ms long, so while the FUNCTION switch is turning, a block holds part
// of the old mode and part of the new one. It still reads as the old mode, but
// its phase is wrong. A dying audio tone does the same. On the bench that put
// a LEFT shift of 18° and an L4 error of 0.77° on the page (really 45° and
// 0.02°).
//
// So a reading is kept only once the mode has lasted HoldS beyond it, and any
// mode change or loss of tone throws away what was waiting.
type Latch struct {
	Bench *Bench

	t       float64 // signal time, seconds
	since   float64 // when the current mode began
	mode    Mode
	waiting []waitingReading
}

type waitingReading struct {
	t float64
	r Ratios
}

const (
	HoldS      = 0.4  // how long a mode must outlast a reading
	MixedS     = 0.2  // after a change, blocks may still straddle it (128 ms + a hop)
	MinKeepSNR = 15.0 // dB, tone over residual; a healthy IG-37 reads 28-30
)

func NewLatch(b *Bench) *Latch { return &Latch{Bench: b, mode: ModeNone} }

// Reset forgets what was waiting and starts the current mode afresh.
func (l *Latch) Reset() { l.mode, l.since, l.waiting = ModeNone, l.t, nil }

// Mixed reports whether blocks may still straddle the last mode change, so
// the averager should not carry them forward.
func (l *Latch) Mixed() bool { return l.t-l.since < MixedS }

// Add takes one block: dt seconds of new signal, the unaveraged readout, the
// averaged ratios, and the averager's time constant.
func (l *Latch) Add(dt float64, now Readout, avg Ratios, tau float64) {
	l.t += dt
	l.Bench.clock += dt
	usable := now.Stereo && now.SNRDB >= MinKeepSNR
	if now.Mode != l.mode || !usable {
		l.mode, l.since, l.waiting = now.Mode, l.t, nil
		return
	}
	if l.t-l.since >= MixedS+math.Max(0.5, 3*tau) {
		l.waiting = append(l.waiting, waitingReading{l.t, avg})
	}
	n := 0
	for n < len(l.waiting) && l.t-l.waiting[n].t >= HoldS {
		n++
	}
	if n > 0 {
		w := l.waiting[n-1]
		l.Bench.keep(l.mode, w.r, l.Bench.clock-(l.t-w.t))
		l.waiting = l.waiting[n:]
	}
}
