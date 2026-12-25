package source

import "math"

// The dongle is tuned this far above the IG-37 so the carrier sits away from
// its DC spike; the receiver mixes it back down.
const tuneOffset = 250e3

const (
	// SearchSpan is how far either side of the requested frequency the carrier
	// may be: as much as the dongle passes with the dongle tuned right on it.
	SearchSpan = 350e3
	lockSpan   = 100e3 // after retuning, the carrier must be this close to its place
	settle     = 3     // buffers to drop after a retune: they may hold the old frequency
	maxMean    = 100e3 // Hz the discriminator may sit off centre before it isn't a lock
	maxBad     = 8     // consecutive buffers of that (1 s) before searching again
	maxDrift   = 150e3 // Hz the carrier may drift before the dongle is retuned
)

// Follower finds the IG-37's carrier and keeps the receiver on it. It searches
// with the dongle tuned to the requested frequency, so the range is the same on
// both sides, then retunes to put the carrier clear of the dongle's DC spike.
type Follower struct {
	RX *FMReceiver
	// Retune puts the dongle's centre this many Hz above the requested frequency.
	Retune func(offset float64) error

	state   followState
	skip    int
	bad     int
	centre  float64
	Message string // why there is no signal; "" when locked
}

type followState int

const (
	followStart followState = iota
	followSearch
	followLock
	followTrack
)

func (f *Follower) Restart() { f.state, f.skip, f.bad = followStart, 0, 0; f.RX.Unlock() }

func (f *Follower) Tracking() bool { return f.state == followTrack }

// Offset is the carrier's distance from the requested frequency.
func (f *Follower) Offset() float64 { return f.centre + f.RX.Carrier() }

func (f *Follower) tune(offset float64, next followState) {
	if err := f.Retune(offset); err != nil {
		f.Message = "couldn't tune the dongle: " + err.Error()
		f.state, f.skip = followStart, maxBad
		return
	}
	f.centre, f.state, f.skip = offset, next, settle
}

// Feed takes one buffer of I/Q and returns composite, or nil while there is no
// lock.
func (f *Follower) Feed(iq []complex128) []float64 {
	if f.skip > 0 {
		f.skip--
		return nil
	}
	switch f.state {
	case followStart:
		f.Message = "searching for the carrier"
		f.tune(0, followSearch)
		return nil
	case followSearch:
		if f.RX.Acquire(iq, 0, SearchSpan) {
			f.RX.Unlock()
			f.tune(f.RX.Carrier()+tuneOffset, followLock)
		}
		return nil
	case followLock:
		if !f.RX.Acquire(iq, -tuneOffset, lockSpan) {
			f.Restart()
			return nil
		}
		f.state, f.bad, f.Message = followTrack, 0, ""
	}
	y, mean := f.RX.Process(iq)
	if math.Abs(mean) > maxMean {
		f.bad++
	} else {
		f.bad = 0
	}
	if f.bad >= maxBad || math.Abs(f.RX.Carrier()+tuneOffset) > maxDrift {
		f.Restart()
		return nil
	}
	return y
}
