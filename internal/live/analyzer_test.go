package live

import (
	"context"
	"testing"
	"time"

	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
	"github.com/JaimeMaertz/ig-37-cal/internal/source"
)

// stopping plays the simulator, then goes silent without ending, like a
// receiver that has lost its carrier.
type stopping struct {
	*source.Sim
	chunks int
}

func (s *stopping) Run(ctx context.Context, out chan<- source.Chunk) error {
	for i := 0; i < s.chunks; i++ {
		out <- source.Chunk{Samples: s.Generate(8192), Gap: i == 0}
	}
	<-ctx.Done()
	return nil
}

// Once samples stop, snapshots must say how old the reading is, the kept
// readings must go on ageing, and a reset must leave nothing behind.
func TestSilenceAges(t *testing.T) {
	p := mpx.DefaultSim()
	p.Mode = mpx.ModeLeft
	a := New(&stopping{source.NewSim(p, false), 110}, 0.1, 0)
	if g := a.Latest().BlockAge; g != -1 {
		t.Errorf("age before any block = %g, want -1", g)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	deadline := time.Now().Add(20 * time.Second)
	for len(a.Latest().Bench.Have) == 0 || a.Latest().BlockAge < 1 {
		if time.Now().After(deadline) {
			t.Fatalf("no kept reading, or its age never grew: %+v", a.Latest().BlockAge)
		}
		time.Sleep(20 * time.Millisecond)
	}
	s1 := a.Latest()
	time.Sleep(500 * time.Millisecond)
	s2 := a.Latest()
	grew := s2.Bench.Points[mpx.ModeLeft].AgeS - s1.Bench.Points[mpx.ModeLeft].AgeS
	if grew < 0.4 || grew > 1.5 {
		t.Errorf("in half a second the kept reading aged %.2f s", grew)
	}
	a.ResetBench()
	if h := a.Latest().Bench.Have; len(h) != 0 {
		t.Errorf("after a reset the bench still has %v", h)
	}
}
