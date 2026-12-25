//go:build windows

package source

import (
	"context"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// librtlsdr through rtlsdr.dll, beside the exe.
var (
	rtlOnce sync.Once
	rtlErr  error

	procCount, procOpen, procClose, procSetRate, procSetFreq, procGainMode,
	procSetGain, procGetGains, procAGC, procReset, procReadAsync,
	procCancelAsync *windows.Proc
)

func loadRTL() error {
	rtlOnce.Do(func() {
		dll, err := windows.LoadDLL("rtlsdr.dll")
		if err != nil {
			rtlErr = fmt.Errorf("load rtlsdr.dll (it goes in the same folder as this program; see Install in the README): %w", err)
			return
		}
		find := func(name string) *windows.Proc {
			p, err := dll.FindProc(name)
			if err != nil && rtlErr == nil {
				rtlErr = err
			}
			return p
		}
		procCount = find("rtlsdr_get_device_count")
		procOpen = find("rtlsdr_open")
		procClose = find("rtlsdr_close")
		procSetRate = find("rtlsdr_set_sample_rate")
		procSetFreq = find("rtlsdr_set_center_freq")
		procGainMode = find("rtlsdr_set_tuner_gain_mode")
		procSetGain = find("rtlsdr_set_tuner_gain")
		procGetGains = find("rtlsdr_get_tuner_gains")
		procAGC = find("rtlsdr_set_agc_mode")
		procReset = find("rtlsdr_reset_buffer")
		procReadAsync = find("rtlsdr_read_async")
		procCancelAsync = find("rtlsdr_cancel_async")
	})
	return rtlErr
}

func call(p *windows.Proc, name string, args ...uintptr) error {
	r, _, _ := p.Call(args...)
	if int32(r) < 0 {
		return fmt.Errorf("%s failed: %d", name, int32(r))
	}
	return nil
}

// RTL streams I/Q from an RTL-SDR with the async API (continuous; the old
// read_sync loop dropped samples between calls) and demodulates it.
type RTL struct {
	index int
	dev   uintptr
	fol   *Follower

	mu       sync.Mutex
	rfHz     float64 // the IG-37 frequency the user asked for
	gain     float64
	autoGain bool
	gains    []float64
	rms      float64
	clip     float64
	dropped  atomic.Int64
	msg      string
	tuned    float64 // carrier's RF frequency, 0 when not locked
	reacq    atomic.Bool
}

func NewRTL(index int, rfHz, gainDB float64, auto bool) (*RTL, error) {
	if err := loadRTL(); err != nil {
		return nil, err
	}
	if n, _, _ := procCount.Call(); n == 0 {
		return nil, fmt.Errorf("no RTL-SDR found (is it plugged in, with the WinUSB driver from Zadig?)")
	}
	r := &RTL{index: index, msg: "starting", rfHz: rfHz, gain: gainDB, autoGain: auto}
	if err := call(procOpen, "rtlsdr_open", uintptr(unsafe.Pointer(&r.dev)), uintptr(index)); err != nil {
		return nil, err
	}
	if err := call(procSetRate, "set_sample_rate", r.dev, uintptr(uint32(rxInRate))); err != nil {
		r.Close()
		return nil, err
	}
	call(procAGC, "set_agc_mode", r.dev, 0)
	r.gains = r.tunerGains()
	r.fol = &Follower{RX: NewFMReceiver(), Retune: r.tune}
	if err := r.tune(0); err != nil {
		r.Close()
		return nil, err
	}
	if err := r.SetGain(gainDB, auto); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func (r *RTL) tunerGains() []float64 {
	n, _, _ := procGetGains.Call(r.dev, 0)
	if int32(n) <= 0 {
		return nil
	}
	g := make([]int32, n)
	procGetGains.Call(r.dev, uintptr(unsafe.Pointer(&g[0])))
	out := make([]float64, n)
	for i, v := range g {
		out[i] = float64(v) / 10
	}
	return out
}

func (r *RTL) Close() {
	if r.dev != 0 {
		procClose.Call(r.dev)
		r.dev = 0
	}
}

func (r *RTL) Rate() float64 { return RxOutRate }

// tune puts the dongle's centre offset Hz above the requested frequency.
func (r *RTL) tune(offset float64) error {
	r.mu.Lock()
	hz := r.rfHz + offset
	r.mu.Unlock()
	return call(procSetFreq, "set_center_freq", r.dev, uintptr(uint32(math.Round(hz))))
}

// SetFrequency starts a new search around hz; Run does the tuning.
func (r *RTL) SetFrequency(hz float64) error {
	r.mu.Lock()
	r.rfHz = hz
	r.mu.Unlock()
	r.reacq.Store(true)
	return nil
}

func (r *RTL) SetGain(db float64, auto bool) error {
	if auto {
		if err := call(procGainMode, "set_tuner_gain_mode", r.dev, 0); err != nil {
			return err
		}
	} else {
		if err := call(procGainMode, "set_tuner_gain_mode", r.dev, 1); err != nil {
			return err
		}
		if err := call(procSetGain, "set_tuner_gain", r.dev, uintptr(int32(math.Round(db*10)))); err != nil {
			return err
		}
	}
	r.mu.Lock()
	r.gain, r.autoGain = db, auto
	r.mu.Unlock()
	return nil
}

func (r *RTL) Reacquire() { r.reacq.Store(true) }

func (r *RTL) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := Status{Kind: "rtl", Label: fmt.Sprintf("RTL-SDR #%d", r.index), Units: "Hz", Rate: RxOutRate,
		Asked: r.rfHz, Tuned: r.tuned, Gain: r.gain, AutoGain: r.autoGain,
		ClipPct: 100 * r.clip, Dropped: r.dropped.Load(), Gains: r.gains, Message: r.msg}
	if r.tuned > 0 {
		st.Offset = r.tuned - r.rfHz
	}
	if r.rms > 0 {
		st.IQdBFS = 20 * math.Log10(r.rms)
	}
	return st
}

func (r *RTL) Run(ctx context.Context, out chan<- Chunk) error {
	type buffer struct {
		b   []byte
		seq int64
	}
	raw := make(chan buffer, 16)
	seq := int64(0)
	cb := windows.NewCallback(func(buf *byte, n uint32, _ uintptr) uintptr {
		seq++
		b := make([]byte, n)
		copy(b, unsafe.Slice(buf, n))
		select {
		case raw <- buffer{b, seq}:
		default:
			r.dropped.Add(1) // the analyzer fell behind; the numbering shows the gap
		}
		return 0
	})
	call(procReset, "reset_buffer", r.dev)
	done := make(chan error, 1)
	go func() {
		// 12 × 256 KiB buffers: 125 ms each at 1.024 MS/s.
		rc, _, _ := procReadAsync.Call(r.dev, cb, 0, 12, 256*1024)
		if ctx.Err() != nil {
			done <- nil
		} else {
			done <- fmt.Errorf("the dongle stopped responding (unplugged?); rtlsdr_read_async returned %d", int32(rc))
		}
	}()
	go func() {
		<-ctx.Done()
		procCancelAsync.Call(r.dev)
	}()

	gap := true
	last := int64(0)
	for {
		select {
		case err := <-done:
			return err
		case b := <-raw:
			if b.seq != last+1 {
				gap = true
			}
			last = b.seq
			iq, rms, clip := BytesToIQ(b.b)
			r.mu.Lock()
			r.rms, r.clip = rms, clip
			r.mu.Unlock()
			if r.reacq.Swap(false) {
				r.fol.Restart()
			}
			y := r.fol.Feed(iq)
			r.mu.Lock()
			r.msg, r.tuned = r.fol.Message, 0
			if r.fol.Tracking() {
				r.tuned = r.rfHz + r.fol.Offset()
			}
			r.mu.Unlock()
			if y == nil {
				gap = true
				continue
			}
			select {
			case out <- Chunk{Samples: y, Gap: gap}:
				gap = false
			default:
				r.dropped.Add(1)
				gap = true
			}
		}
	}
}
