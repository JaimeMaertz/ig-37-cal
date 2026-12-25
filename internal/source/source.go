// Package source produces the composite (MPX) signal the analyzer measures:
// live from an RTL-SDR tuned to the IG-37's RF output, replayed from Siglent
// scope captures, or simulated.
package source

import "context"

// Chunk is a piece of composite at the source's Rate. Gap marks a chunk that
// does not continue the previous one (samples were dropped), so the consumer
// can start a fresh analysis block instead of straddling the discontinuity.
type Chunk struct {
	Samples []float64
	Gap     bool
}

// Status is what the UI shows about the source itself.
type Status struct {
	Kind     string    `json:"kind"`
	Label    string    `json:"label"`
	Units    string    `json:"units"` // composite units: "Hz" (FM deviation) or "V"
	Rate     float64   `json:"rate"`
	Tuned    float64   `json:"tunedHz,omitempty"`  // RF frequency the receiver is following
	Offset   float64   `json:"offsetHz,omitempty"` // carrier minus the frequency asked for
	Asked    float64   `json:"askedHz,omitempty"`  // the RF frequency asked for
	Gain     float64   `json:"gainDB"`
	AutoGain bool      `json:"autoGain"`
	IQdBFS   float64   `json:"iqDBFS,omitempty"`
	ClipPct  float64   `json:"clipPct"`
	Dropped  int64     `json:"dropped"`
	Gains    []float64 `json:"gains,omitempty"`
	Message  string    `json:"message,omitempty"`
}

type Source interface {
	Rate() float64
	// Run streams chunks until ctx is done or the source fails.
	Run(ctx context.Context, out chan<- Chunk) error
	Status() Status
}

// Tuner is implemented by sources with an RF front end.
type Tuner interface {
	SetFrequency(hz float64) error
	SetGain(db float64, auto bool) error
	Reacquire()
}
