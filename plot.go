package main

import (
	"math"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/vg"

	"github.com/JaimeMaertz/ig-37-cal/internal/dsp"
)

// PlotSpectrum writes a PNG of the windowed (Blackman-Harris) amplitude
// spectrum of x between start and end Hz, in dB re ref.
func PlotSpectrum(fileName, title string, x []float64, fs, start, end, ref float64) error {
	amp := dsp.NewSpectrum(len(x)).Amplitude(x)
	bin := fs / float64(len(x))
	i1, i2 := int(start/bin), int(math.Min(end/bin, float64(len(amp))))

	pts := make(plotter.XYs, 0, i2-i1)
	for i := i1; i < i2; i++ {
		pts = append(pts, plotter.XY{X: float64(i) * bin, Y: 20 * math.Log10(math.Max(amp[i]/ref, 1e-9))})
	}
	p := plot.New()
	p.Title.Text = title
	p.X.Label.Text = "Frequency (Hz)"
	p.Y.Label.Text = "dB"
	line, err := plotter.NewLine(pts)
	if err != nil {
		return err
	}
	p.Add(line)
	return p.Save(12*vg.Inch, 5*vg.Inch, fileName+".png")
}
