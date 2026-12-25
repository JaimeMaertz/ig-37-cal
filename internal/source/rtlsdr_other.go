//go:build !windows

package source

import (
	"context"
	"errors"
)

// RTL is Windows-only (it loads rtlsdr.dll).
type RTL struct{}

func NewRTL(int, float64, float64, bool) (*RTL, error) {
	return nil, errors.New("the RTL-SDR source needs Windows (rtlsdr.dll)")
}

func (*RTL) Close()                                  {}
func (*RTL) Rate() float64                           { return RxOutRate }
func (*RTL) Status() Status                          { return Status{} }
func (*RTL) Run(context.Context, chan<- Chunk) error { return nil }
func (*RTL) SetFrequency(float64) error              { return nil }
func (*RTL) SetGain(float64, bool) error             { return nil }
func (*RTL) Reacquire()                              {}
