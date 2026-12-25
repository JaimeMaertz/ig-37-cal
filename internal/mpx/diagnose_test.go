package mpx

import "testing"

func f64(v float64) *float64 { return &v }

// find returns the finding for a symptom, or a zero Finding.
func find(fs []Finding, symptom string) Finding {
	for _, f := range fs {
		if f.Symptom == symptom {
			return f
		}
	}
	return Finding{}
}

func TestDiagnoseClassifies(t *testing.T) {
	// Three stereo readouts (PHASE/LEFT/RIGHT) plus a bench model. Values chosen
	// to exercise each status.
	mk := func(mode Mode, level, alpha, leak, imb, pilotPct, thd, pilotHz float64) Readout {
		return Readout{Stereo: true, Mode: mode, ToneHz: 1000, PilotHz: pilotHz,
			LevelDB: level, AudioPhaseDeg: alpha, LeakDB: leak, ImbalanceDB: imb,
			PilotPct: pilotPct, THDPct: thd}
	}

	cases := []struct {
		name            string
		l4, level, leak float64
		alpha, left     float64
		pilotPct        float64
		want            map[string]Status
	}{
		{
			name: "October set 7",
			l4:   7.3, level: 0.79, leak: -29, alpha: -2.28, left: 51.8, pilotPct: 10,
			want: map[string]Status{
				"Pilot phase (L4)":    StatusAdjust,
				"Subcarrier level":    StatusAdjust,
				"Audio phase":         StatusAdjust, // 34 dB: adjustable, not a floor
				"LEFT pilot shift":    StatusAdjust,
				"38 kHz carrier leak": StatusAdjust,
				"Pilot level":         StatusOK,
			},
		},
		{
			name: "as aligned, 15k fitted",
			l4:   0.02, level: 0.02, leak: -23, alpha: -0.85, left: 45.2, pilotPct: 9.6,
			want: map[string]Status{
				"Pilot phase (L4)":    StatusOK,
				"Subcarrier level":    StatusOK,
				"Audio phase":         StatusOK,
				"LEFT pilot shift":    StatusOK,
				"38 kHz carrier leak": StatusAdjust,
				"Pilot level":         StatusOK,
			},
		},
		{
			name: "before the L7 trim: 36 dB, so not OK",
			l4:   0.85, level: 0.25, leak: -46, alpha: -0.75, left: 45.2, pilotPct: 5.8,
			want: map[string]Status{
				"Pilot phase (L4)":    StatusAdjust,
				"Subcarrier level":    StatusAdjust,
				"38 kHz carrier leak": StatusOK,
				"Pilot level":         StatusAdjust,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rs := []Readout{
				mk(ModePhase, c.level, c.alpha, c.leak, 0.2, c.pilotPct, 4.8, 19000.5),
				mk(ModeLeft, c.level, c.alpha, c.leak, 0.2, c.pilotPct, 4.8, 19000.5),
				mk(ModeRight, c.level, c.alpha, c.leak, 0.2, c.pilotPct, 4.8, 19000.5),
			}
			b := BenchModel{
				L4ErrPilot:  f64(c.l4),
				L4Err38:     f64(2 * c.l4),
				NetLeft:     f64(c.left),
				BestLevelDB: f64(0.01),
			}
			got := Diagnose(rs, b)
			for sym, want := range c.want {
				f := find(got, sym)
				if f.Symptom == "" {
					t.Errorf("%s: no finding for %q", c.name, sym)
					continue
				}
				if f.Status != want {
					t.Errorf("%s: %q status = %v, want %v (measured %q)", c.name, sym, f.Status, want, f.Measured)
				}
			}
		})
	}
}

// Level and pilot phase follow the tone, so a tone fault must be listed first.
func TestToneComesFirst(t *testing.T) {
	rs := []Readout{{Stereo: true, Mode: ModeLeft, ToneHz: 1000, AudioPhaseDeg: -2.28, THDPct: 6.4}}
	fs := Diagnose(rs, BenchModel{L4ErrPilot: f64(3), BestLevelDB: f64(0)})
	if len(fs) == 0 || fs[0].Symptom != "Tone distortion" {
		t.Fatalf("first finding = %+v, want Tone distortion", fs)
	}
}
