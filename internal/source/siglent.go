package source

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/JaimeMaertz/ig-37-cal/internal/dsp"
)

// LoadSiglent streams a Siglent SDS1000X-E CSV dump ("Record Length",
// "Sample Interval", ... then "Second,Value" rows) and returns the voltage
// samples and the sample interval read from the header.
func LoadSiglent(path string) ([]float64, float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)

	dt := 0.0
	var x []float64
	inData := false
	for sc.Scan() {
		line := sc.Text()
		if !inData {
			if strings.HasPrefix(line, "Record Length") {
				if n, err := headerValue(line); err == nil && n > 0 && n <= 2e8 { // only a size hint; don't trust it blindly
					x = make([]float64, 0, int(n))
				}
			}
			if strings.HasPrefix(line, "Sample Interval") {
				if v, err := headerValue(line); err == nil {
					dt = v
				}
			}
			if strings.HasPrefix(line, "Second") {
				inData = true
			}
			continue
		}
		comma := strings.IndexByte(line, ',')
		if comma < 0 {
			continue
		}
		val := line[comma+1:]
		if c := strings.IndexByte(val, ','); c >= 0 {
			val = val[:c]
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil {
			continue
		}
		x = append(x, v)
	}
	if err := sc.Err(); err != nil {
		return nil, 0, err
	}
	if dt <= 0 {
		return nil, 0, fmt.Errorf("%s: no Sample Interval in header", path)
	}
	if len(x) == 0 {
		return nil, 0, fmt.Errorf("%s: no data rows", path)
	}
	return x, dt, nil
}

// "Sample Interval,Analog:1.000000E-08," -> 1e-8
func headerValue(line string) (float64, error) {
	i := strings.IndexByte(line, ':')
	if i < 0 {
		return 0, fmt.Errorf("no value")
	}
	v := strings.TrimRight(line[i+1:], ", ")
	return strconv.ParseFloat(v, 64)
}

// CompositeFromSiglent loads a capture and brings it to about 250 kS/s with
// a proper anti-alias chain (pass band to 60 kHz, 90 dB), so the scope's
// 8-bit quantisation noise above the band is filtered out rather than folded
// in. The settling samples at the start are dropped.
func CompositeFromSiglent(path string) ([]float64, float64, error) {
	x, dt, err := LoadSiglent(path)
	if err != nil {
		return nil, 0, err
	}
	fs := 1 / dt
	factors := planFactors(fs, 250e3)
	ch := dsp.NewChain(fs, factors, 60e3, 90)
	y := ch.Process(x)
	if t := ch.Transient(); t < len(y) {
		y = y[t:]
	}
	return y, fs / float64(ch.Factor()), nil
}

// planFactors picks decimation stages (10s, then 5/4/2) down to no lower
// than target.
func planFactors(fs, target float64) []int {
	var f []int
	for _, m := range []int{10, 10, 10, 10, 5, 4, 2} {
		if fs/float64(m) >= target {
			f = append(f, m)
			fs /= float64(m)
		}
	}
	return f
}

// Replay loops one or more captures in real time, dwelling on each so the
// bench model fills as if the FUNCTION switch were being turned.
type Replay struct {
	files []string
	data  [][]float64
	rate  float64
	dwell time.Duration
	cur   atomic.Int32
}

// minReplay is one analysis block (live.BlockN).
const minReplay = 32768

func NewReplay(files []string, dwell time.Duration) (*Replay, error) {
	r := &Replay{files: files, dwell: dwell}
	for _, f := range files {
		y, fs, err := CompositeFromSiglent(f)
		if err != nil {
			return nil, err
		}
		if r.rate != 0 && fs != r.rate {
			return nil, fmt.Errorf("%s: rate %g differs from %g", f, fs, r.rate)
		}
		if len(y) < minReplay {
			return nil, fmt.Errorf("%s: only %.0f ms long; replay needs %.0f ms", f, 1000*float64(len(y))/fs, 1000*float64(minReplay)/fs)
		}
		r.rate = fs
		r.data = append(r.data, y)
	}
	return r, nil
}

func (r *Replay) Rate() float64 { return r.rate }

func (r *Replay) Status() Status {
	return Status{Kind: "csv", Label: "replay " + filepath.Base(r.files[r.cur.Load()]), Units: "V", Rate: r.rate}
}

func (r *Replay) Run(ctx context.Context, out chan<- Chunk) error {
	const piece = 4096
	tick := time.NewTicker(time.Duration(float64(piece) / r.rate * float64(time.Second)))
	defer tick.Stop()
	start := time.Now()
	pos := 0
	gap := true
	cur := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		if len(r.files) > 1 && time.Since(start) > r.dwell {
			cur = (cur + 1) % len(r.files)
			r.cur.Store(int32(cur))
			start, pos, gap = time.Now(), 0, true
		}
		y := r.data[cur]
		if pos+piece > len(y) { // a capture is ~140 ms: wrap, marking the seam
			pos, gap = 0, true
		}
		c := Chunk{Samples: y[pos : pos+piece], Gap: gap}
		gap = false
		pos += piece
		select {
		case out <- c:
		default:
		}
	}
}
