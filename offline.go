package main

import (
	"flag"
	"fmt"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-audio/audio"
	"github.com/go-audio/wav"

	"github.com/JaimeMaertz/ig-37-cal/internal/dsp"
	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
	"github.com/JaimeMaertz/ig-37-cal/internal/source"
)

// runFit prints the readout for each capture and, across them, the bench
// model (give it a PHASE TEST, LEFT and RIGHT capture of the same setting).
func runFit(args []string) error {
	fl := flag.NewFlagSet("fit", flag.ExitOnError)
	ppm := fl.Float64("ppm", 0, "scope clock error, ppm")
	fl.Parse(args)
	if fl.NArg() == 0 {
		return fmt.Errorf("usage: fit FILE.csv...")
	}
	bench := mpx.NewBench()
	for _, path := range fl.Args() {
		y, fs, err := source.CompositeFromSiglent(path)
		if err != nil {
			return err
		}
		f := mpx.NewFitter(len(y)).Fit(y, fs, nil)
		r, ok := f.Ratios()
		o := r.Read(ok && f.Stereo, *ppm)
		fmt.Printf("%-12s %-5s carrier %+7.2f°  err %+6.2f° (pilot %+6.2f°)  level %+5.2f dB  α %+5.2f°  sep %+6.1f dB  L %5.1f R %5.1f dB  leak %5.1f dB  imb %+5.2f dB  thd %.2f%%  pilot %.3f Hz %.1f%%  snr %.0f dB\n",
			filepath.Base(path), o.Mode, o.CarrierDeg, o.ModeErrDeg, o.PilotErrDeg, o.LevelDB, o.AudioPhaseDeg, o.SepDB,
			o.LeftDB, o.RightDB, o.LeakDB, o.ImbalanceDB, o.THDPct, o.PilotHz, o.PilotPct, o.SNRDB)
		if o.Stereo {
			bench.Update(o.Mode, r)
		}
	}
	b := bench.Model()
	warnStale(b)
	if b.L4ErrPilot != nil {
		fmt.Printf("\nbench: L4 error %+.2f° pilot (%+.1f° at 38 kHz)", *b.L4ErrPilot, *b.L4Err38)
		if b.NetLeft != nil {
			fmt.Printf("; pilot shift L %.1f°", *b.NetLeft)
		}
		if b.NetRight != nil {
			fmt.Printf(" R %.1f°", *b.NetRight)
		}
		fmt.Println(" (design 45°)")
		show := func(name string, m map[mpx.Mode]float64) {
			if len(m) > 0 {
				fmt.Printf("  %-22s L %5.1f  R %5.1f dB\n", name, m[mpx.ModeLeft], m[mpx.ModeRight])
			}
		}
		show("separation now", b.Now)
		show("after L4 fix", b.AfterL4)
		show("after L4 + level", b.AfterAll)
		if b.BestLevelDB != nil {
			fmt.Printf("  target subcarrier level %+.2f dB\n", *b.BestLevelDB)
		}
	}
	return nil
}

// warnStale says when the captures can't all be of one setting.
func warnStale(b mpx.BenchModel) {
	if len(b.Stale) == 0 {
		return
	}
	names := make([]string, len(b.Stale))
	for i, m := range b.Stale {
		names[i] = string(m)
	}
	fmt.Printf("\nNote: a control moved between these captures; the %s reading is from before that.\n", strings.Join(names, " and "))
}

// runDiagnose prints a bench-oriented alignment plan from a set of
// captures (ideally a PHASE TEST, LEFT and RIGHT of the same setting). It is the
// `fit` measurements turned into symptom → control → action.
func runDiagnose(args []string) error {
	fl := flag.NewFlagSet("diagnose", flag.ExitOnError)
	ppm := fl.Float64("ppm", 0, "scope clock error, ppm")
	fl.Parse(args)
	if fl.NArg() == 0 {
		return fmt.Errorf("usage: diagnose FILE.csv... (give PHASE TEST, LEFT and RIGHT of one setting)")
	}
	bench := mpx.NewBench()
	var rs []mpx.Readout
	for _, path := range fl.Args() {
		y, fs, err := source.CompositeFromSiglent(path)
		if err != nil {
			return err
		}
		f := mpx.NewFitter(len(y)).Fit(y, fs, nil)
		r, ok := f.Ratios()
		o := r.Read(ok && f.Stereo, *ppm)
		rs = append(rs, o)
		if o.Stereo {
			bench.Update(o.Mode, r)
		}
	}
	b := bench.Model()
	warnStale(b)
	findings := mpx.Diagnose(rs, b)
	if len(findings) == 0 {
		fmt.Println("No stereo readout to diagnose (need PHASE TEST / LEFT / RIGHT captures).")
		return nil
	}
	fmt.Println("IG-37 alignment diagnosis")
	fmt.Println("=========================")
	for _, f := range findings {
		fmt.Printf("\n[%s] %s — %s\n", f.Status, f.Symptom, f.Measured)
		if f.Control != "" {
			fmt.Printf("  control: %s\n", f.Control)
		}
		fmt.Printf("  %s\n", wrapText(f.Action, 72, "  "))
	}
	fmt.Println("\nWhich way to turn a control: watch its own reading live.")
	return nil
}

// wrapText wraps s to width columns, indenting continuation lines with pad.
func wrapText(s string, width int, pad string) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}
	var b strings.Builder
	line := words[0]
	for _, w := range words[1:] {
		if len(line)+1+len(w) > width {
			b.WriteString(line + "\n" + pad)
			line = w
		} else {
			line += " " + w
		}
	}
	b.WriteString(line)
	return b.String()
}

// runDecode writes, per capture, what an ideal pilot-locked stereo decoder
// would output (stereo WAV, whole capture) plus composite and L/R spectra.
func runDecode(args []string) error {
	fl := flag.NewFlagSet("decode", flag.ExitOnError)
	out := fl.String("out", ".", "output directory")
	fl.Parse(args)
	if fl.NArg() == 0 {
		return fmt.Errorf("usage: decode [-out DIR] FILE.csv...")
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	for _, path := range fl.Args() {
		if err := decodeOne(path, *out); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}

func decodeOne(path, outDir string) error {
	y, fs, err := source.CompositeFromSiglent(path)
	if err != nil {
		return err
	}
	n := len(y)
	f := mpx.NewFitter(n).Fit(y, fs, nil)
	if !f.HasPilot {
		return fmt.Errorf("no pilot found")
	}
	// The regenerated subcarrier a perfect PLL would make: cos(2ωp t + β0),
	// β0 = 2·arg(pilot) + π/2, t from the block centre (the fit's origin).
	w := 2 * math.Pi * f.PilotHz / fs
	beta0 := 2*cmplx.Phase(f.Pilot) + math.Pi/2
	mix := make([]float64, n)
	for i, v := range y {
		mix[i] = 2 * v * math.Cos(2*w*(float64(i)-float64(n)/2)+beta0)
	}
	// 15 kHz audio low-pass that also removes the pilot, then /5 → 50 kHz.
	h := dsp.KaiserLowPass(15e3, 18.5e3, fs, 80)
	const m = 5
	sum := dsp.NewDecimator(h, m).Process(y)
	diff := dsp.NewDecimator(h, m).Process(mix)
	skip := (len(h)-1)/m + 1 // filter settling
	sum, diff = sum[skip:], diff[skip:]
	left, right := make([]float64, len(sum)), make([]float64, len(sum))
	peak := 0.0
	for i := range sum {
		left[i], right[i] = sum[i]+diff[i], sum[i]-diff[i]
		peak = math.Max(peak, math.Max(math.Abs(left[i]), math.Abs(right[i])))
	}
	rate := int(math.Round(fs / m))

	base := filepath.Join(outDir, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if err := writeWav(base+"-decoded.wav", left, right, peak, rate); err != nil {
		return err
	}
	ref := cmplx.Abs(f.Tone)
	if err := PlotSpectrum(base+"-composite", "Composite (dB re tone)", y, fs, 0, 60e3, ref); err != nil {
		return err
	}
	if err := PlotSpectrum(base+"-left", "Decoded left (dB re tone)", left, float64(rate), 0, 16e3, ref); err != nil {
		return err
	}
	if err := PlotSpectrum(base+"-right", "Decoded right (dB re tone)", right, float64(rate), 0, 16e3, ref); err != nil {
		return err
	}
	fmt.Printf("%s → %s-decoded.wav (%d Hz, %.0f ms)\n", filepath.Base(path), base, rate, 1000*float64(len(left))/float64(rate))
	return nil
}

func writeWav(path string, l, r []float64, peak float64, rate int) error {
	fo, err := os.Create(path)
	if err != nil {
		return err
	}
	defer fo.Close()
	if peak == 0 {
		peak = 1
	}
	k := 32767 / peak
	data := make([]int, 2*len(l))
	for i := range l {
		data[2*i], data[2*i+1] = int(math.Round(l[i]*k)), int(math.Round(r[i]*k))
	}
	enc := wav.NewEncoder(fo, rate, 16, 2, 1)
	if err := enc.Write(&audio.IntBuffer{Format: &audio.Format{NumChannels: 2, SampleRate: rate}, Data: data, SourceBitDepth: 16}); err != nil {
		return err
	}
	return enc.Close()
}
