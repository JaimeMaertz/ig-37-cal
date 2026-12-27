// Package live runs the measurement loop: it gathers composite from a
// source into overlapping blocks, fits each one, smooths the readout, keeps
// the bench model, and publishes snapshots for the UI.
package live

import (
	"context"
	"encoding/binary"
	"math"
	"sync"
	"time"

	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
	"github.com/JaimeMaertz/ig-37-cal/internal/source"
)

const (
	BlockN = 32768 // 128 ms at 256 kS/s: 7.8 Hz bins
	HopN   = 8192  // a new readout every 32 ms
)

// Snapshot is one update for the UI.
type Snapshot struct {
	T        int64          `json:"t"` // unix ms
	Source   source.Status  `json:"source"`
	Avg      mpx.Readout    `json:"avg"`
	Now      mpx.Readout    `json:"now"`
	Bench    mpx.BenchModel `json:"bench"`
	BlockAge float64        `json:"blockAgeS"` // seconds since the readings were measured; -1 = none yet
	Spectrum *Spectrum      `json:"spectrum,omitempty"`
	Scope    *Scope         `json:"scope,omitempty"` // with every second new measurement
	AvgTau   float64        `json:"avgTau"`
	PPM      float64        `json:"ppm"`
	Sim      *mpx.SimParams `json:"sim,omitempty"`
}

// Spectrum is the composite spectrum, max-held per display bin, in dB
// relative to Ref (75 kHz deviation for FM sources, 1 V for the scope).
type Spectrum struct {
	BinHz float64   `json:"binHz"`
	DB    []float32 `json:"db"`
	Ref   string    `json:"ref"`
}

// Scope is a stretch of decoded left and right audio, as an ideal receiver
// would hear it. L and R are little-endian int16 (base64 in JSON); full
// scale is Peak, in source units.
type Scope struct {
	Rate float64 `json:"rate"`
	Peak float64 `json:"peak"`
	L    []byte  `json:"l"`
	R    []byte  `json:"r"`
}

// scopeS is how much audio a Scope holds: the longest sweep (50 ms) and room
// to find the trigger in.
const scopeS = 0.062

type Analyzer struct {
	src source.Source
	fit *mpx.Fitter

	mu     sync.Mutex
	avg    mpx.Averager
	bench  *mpx.Bench
	latch  *mpx.Latch
	block  time.Time // when the last block was measured
	clock  time.Time // how far the bench's clock has been brought
	ppm    float64
	sim    *source.Sim
	latest Snapshot
	subs   map[chan Snapshot]struct{}
}

func New(src source.Source, avgTau, ppm float64) *Analyzer {
	a := &Analyzer{src: src, fit: mpx.NewFitter(BlockN), bench: mpx.NewBench(), ppm: ppm,
		subs: map[chan Snapshot]struct{}{}}
	a.avg.Tau = avgTau
	a.latch = mpx.NewLatch(a.bench)
	if s, ok := src.(*source.Sim); ok {
		a.sim = s
	}
	return a
}

func (a *Analyzer) Source() source.Source { return a.src }

func (a *Analyzer) SetAveraging(tau float64) {
	a.mu.Lock()
	a.avg.Tau = tau
	a.avg.Reset()
	a.mu.Unlock()
}

func (a *Analyzer) SetPPM(ppm float64) { a.mu.Lock(); a.ppm = ppm; a.mu.Unlock() }

func (a *Analyzer) ResetBench() { a.mu.Lock(); a.bench.Reset(); a.latch.Reset(); a.mu.Unlock() }

func (a *Analyzer) Sim() *source.Sim { return a.sim }

// Subscribe returns a channel of snapshots; slow readers miss updates
// rather than holding the loop up.
func (a *Analyzer) Subscribe() (chan Snapshot, func()) {
	c := make(chan Snapshot, 4)
	a.mu.Lock()
	a.subs[c] = struct{}{}
	a.mu.Unlock()
	return c, func() {
		a.mu.Lock()
		delete(a.subs, c)
		a.mu.Unlock()
	}
}

// idleAfter is how long without a new block means the signal has stopped.
const idleAfter = 700 * time.Millisecond

// Latest is the last measurement with its age and the source's present state.
func (a *Analyzer) Latest() Snapshot {
	st := a.src.Status()
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	s := a.latest
	s.T, s.Source, s.AvgTau, s.PPM, s.BlockAge = now.UnixMilli(), st, a.avg.Tau, a.ppm, -1
	if !a.block.IsZero() {
		s.BlockAge = now.Sub(a.block).Seconds()
		if now.Sub(a.block) > idleAfter {
			// Nothing is arriving: keep the ages true, and don't let readings from
			// either side of the interruption mix.
			a.bench.Advance(now.Sub(a.clock).Seconds())
			a.clock = now
			a.latch.Reset()
			a.avg.Reset()
		}
	}
	s.Bench = a.bench.Model()
	return s
}

func (a *Analyzer) Run(ctx context.Context) error {
	chunks := make(chan source.Chunk, 64)
	errc := make(chan error, 1)
	go func() { errc <- a.src.Run(ctx, chunks) }()

	fs := a.src.Rate()
	lowPass := mpx.AudioLowPass(fs)
	blocks := 0
	var buf []float64
	var total, done int // samples received, and measured up to
	status := time.NewTicker(250 * time.Millisecond)
	defer status.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errc:
			return err
		case <-status.C:
			// Keep the UI's source panel alive even with no signal.
			a.publish(a.Latest(), false)
		case c := <-chunks:
			if c.Gap {
				buf = buf[:0]
			}
			buf = append(buf, c.Samples...)
			total += len(c.Samples)
			for len(buf) >= BlockN {
				block := buf[:BlockN]
				amp := a.fit.Spectrum(block)
				f := a.fit.Fit(block, fs, amp)
				r, ok := f.Ratios()
				stereo := ok && f.Stereo
				// New signal since the last block: usually one hop, more after a gap.
				end := total - (len(buf) - BlockN)
				dt := float64(end-done) / fs
				done = end

				// The page draws at about 15 frames a second: every second block.
				var scope *Scope
				if blocks++; blocks%2 == 0 {
					scope = decodeScope(f, block, lowPass)
				}

				a.mu.Lock()
				var avgR mpx.Ratios
				if ok {
					avgR = a.avg.Add(r, dt)
				} else {
					a.avg.Reset()
				}
				ppm := a.ppm
				now := r.Read(stereo, ppm)
				avg := avgR.Read(stereo, ppm)
				// The latch keeps only readings that a steady mode has
				// outlasted; blocks that straddle a switch aren't averaged on.
				a.latch.Add(dt, now, avgR, a.avg.Tau)
				if a.latch.Mixed() {
					a.avg.Reset()
				}
				snap := Snapshot{T: time.Now().UnixMilli(), Source: a.src.Status(), Avg: avg, Now: now,
					Bench: a.bench.Model(), AvgTau: a.avg.Tau, PPM: ppm,
					Spectrum: displaySpectrum(amp, fs/float64(BlockN), a.src.Status().Units), Scope: scope}
				if a.sim != nil {
					p := a.sim.Params()
					snap.Sim = &p
				}
				a.latest = snap
				a.block = time.Now()
				a.clock = a.block
				a.mu.Unlock()
				a.publish(snap, true)

				buf = buf[HopN:]
			}
			// Don't let a backlog build: keep at most one block's worth.
			if len(buf) > 2*BlockN {
				buf = buf[len(buf)-BlockN:]
			}
		}
	}
}

func (a *Analyzer) publish(s Snapshot, full bool) {
	if !full {
		s.Spectrum, s.Scope = nil, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for c := range a.subs {
		select {
		case c <- s:
		default:
		}
	}
}

// decodeScope decodes the middle of a block, where its fit is most exact.
func decodeScope(f mpx.Fit, block, lowPass []float64) *Scope {
	if !f.HasTone {
		return nil
	}
	n := min(int(scopeS*f.Fs)+len(lowPass), len(block))
	start := (len(block) - n) / 2
	sum, diff := f.Decode(block[start:start+n], start, lowPass)
	s := &Scope{Rate: f.Fs / mpx.DecodeM, L: make([]byte, 0, 2*len(sum)), R: make([]byte, 0, 2*len(sum))}
	for i := range sum {
		s.Peak = math.Max(s.Peak, (math.Abs(sum[i])+math.Abs(diff[i]))/2)
	}
	if s.Peak == 0 {
		return nil
	}
	k := 32767 / s.Peak / 2
	for i := range sum {
		s.L = binary.LittleEndian.AppendUint16(s.L, uint16(int16(math.Round((sum[i]+diff[i])*k))))
		s.R = binary.LittleEndian.AppendUint16(s.R, uint16(int16(math.Round((sum[i]-diff[i])*k))))
	}
	return s
}

// displaySpectrum max-holds the amplitude spectrum into ~60 Hz display bins
// up to 60 kHz, in dB.
func displaySpectrum(amp []float64, bin float64, units string) *Spectrum {
	ref, label := 1.0, "1 V"
	if units == "Hz" {
		ref, label = 75000, "75 kHz deviation"
	}
	top := int(math.Min(60000/bin, float64(len(amp))))
	per := int(math.Max(1, math.Round(60/bin)))
	out := make([]float32, 0, top/per+1)
	for i := 0; i < top; i += per {
		m := 0.0
		for j := i; j < i+per && j < top; j++ {
			m = math.Max(m, amp[j])
		}
		d := -160.0
		if m > 0 {
			d = math.Max(-160, 20*math.Log10(m/ref))
		}
		out = append(out, float32(math.Round(d*10)/10))
	}
	return &Spectrum{BinHz: bin * float64(per), DB: out, Ref: label}
}
