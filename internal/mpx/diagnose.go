package mpx

import (
	"fmt"
	"math"
	"math/cmplx"
)

// Diagnose turns measured readouts into a bench-oriented alignment plan: for each symptom it names the control, what to do, and — crucially —
// whether the *direction* of an adjustment is something the live separation /
// phase readout must arbitrate rather than something predicted from a model.
//
// Grounding: the two days on the bench with one IG-37 (docs/resistor-fix.md).
//   - Order matters. Level and pilot phase follow the audio tone's amplitude,
//     so the tone comes first, then the level, the pilot level, then L4 (L7 and PILOT LEVEL both move it a little).
//   - Level is L7: 0.25 dB of level cost 0.1° of audio phase.
//   - Audio phase is L5/L6/L7 together. It was -2.3° (34 dB) in the October
//     captures of that unit and about -0.85° (42 dB) after the slugs were turned, so it is an
//     adjustment, not a fixed floor.
//   - The per-side pilot shift is the RC network plus an image of the pilot from
//     the diode modulator. On that unit 15k across R27 took LEFT from 54° to 45°.
//   - Carrier leak: T2, T3 and BALANCE haven't been worked through yet, so
//     nothing points at a bad part.

type Status int

const (
	StatusOK     Status = iota // in spec, nothing to do
	StatusAdjust               // off; a known control brings it in
)

func (s Status) String() string {
	switch s {
	case StatusOK:
		return "OK"
	case StatusAdjust:
		return "ADJUST"
	}
	return "?"
}

// Finding is one line of the diagnosis.
type Finding struct {
	Symptom  string
	Measured string
	Status   Status
	Control  string // the knob; "" when none
	Action   string // what to do, bench-oriented
}

// Thresholds. Kept here, named, so they are easy to adjust against the manual
// and the bench. The IG-37 manual: pilot 10% of peak, pilot 19 kHz ±2 Hz,
// tone distortion ≤5%.
const (
	pilotPhaseTolDeg = 0.25 // |pilot phase error| in PHASE TEST; 0.85° left L and R 0.5 dB apart
	levelTolDB       = 0.1  // subcarrier level vs the target; 0.1 dB alone allows 45 dB, 0.3 only 35
	sepGoalDB        = 40.0 // what the audio phase should allow
	shiftTolDeg      = 2.0  // per-side pilot shift vs 45°
	leakGoodDB       = -40  // 38 kHz leak we are happy with
	pilotPctLo       = 9.0  // pilot level in LEFT or RIGHT, % of peak
	pilotPctHi       = 11.0
	thdSpecPct       = 5.0
	pilotHzSpec      = 2.0 // ±Hz of 19000
	imbalanceTolDB   = 0.5
)

// Diagnose builds the alignment plan from one or more mode readouts (ideally a
// PHASE TEST, a LEFT and a RIGHT of the same setting) and the cross-mode bench
// model. Of several readouts in one mode, the last counts.
func Diagnose(rs []Readout, b BenchModel) []Finding {
	var out []Finding
	st := summarize(rs)

	// 1) Tone distortion — spec 5%. First, because setting OSC ADJUST moves the
	// level and the pilot phase.
	if st.haveTHD && st.thd > thdSpecPct {
		out = append(out, Finding{"Tone distortion", fmt.Sprintf("%.1f%% (spec ≤ %.0f%%)", st.thd, thdSpecPct), StatusAdjust,
			"OSC ADJUST",
			"Turn it slightly until this is under 5% and the tone is steady, then redo the manual's MOD ADJUST step. Too low and the oscillator stops. Do this before the steps below: level and L4 both follow the tone."})
	}

	// 2) Audio phase — what separation is left once level and phase are right.
	if st.haveAlpha {
		limit := math.Abs(sepOf(cmplx.Rect(1, rad(st.alpha))))
		us := 0.0
		if st.tone > 0 {
			us = math.Abs(st.alpha) / 360 / st.tone * 1e6
		}
		dir := "lags"
		if st.alpha > 0 {
			dir = "leads"
		}
		measured := fmt.Sprintf("%+.2f° (L−R %s by %.1f µs): allows %.0f dB", st.alpha, dir, us, limit)
		if limit > 80 {
			measured = fmt.Sprintf("%+.2f°: allows over 80 dB", st.alpha)
		}
		if limit >= sepGoalDB {
			out = append(out, Finding{"Audio phase", measured, StatusOK,
				"L5/L6/L7", "Good enough for 40 dB. No need to move L5 or L6."})
		} else {
			out = append(out, Finding{"Audio phase", measured, StatusAdjust,
				"L5/L6/L7",
				"Mark the slugs first. L5 moves this most. L6 moves it too, but one way takes the subcarrier level down hard; on one unit it ended up at or near the end of its travel the other way. Don't force a slug at its end. L7 brings the level back. Small steps, one slug at a time, and judge by the live audio phase and subcarrier level, not by separation: that means little until L4 is zeroed again."})
		}
	}

	// 3) Subcarrier level, to the target the bench computes.
	if b.BestLevelDB != nil && st.haveLevel {
		target := *b.BestLevelDB
		if math.Abs(st.level-target) <= levelTolDB {
			out = append(out, Finding{"Subcarrier level", fmt.Sprintf("%+.2f dB (target %+.2f)", st.level, target), StatusOK,
				"L7", "In range."})
		} else {
			out = append(out, Finding{"Subcarrier level", fmt.Sprintf("%+.2f dB, want %+.2f dB", st.level, target), StatusAdjust,
				"L7",
				"With the unit warm and the tone steady, turn L7 until the live level reaches the target. It barely moves the audio phase. Recheck L4 afterwards."})
		}
	}

	// 4) Pilot level — manual wants ~10% of peak. Before L4: it moves the pilot phase.
	if st.havePilotPct {
		if st.pilotPct >= pilotPctLo && st.pilotPct <= pilotPctHi {
			out = append(out, Finding{"Pilot level", fmt.Sprintf("%.1f%%", st.pilotPct), StatusOK,
				"PILOT LEVEL trimmer (rear)", "In spec (~10%)."})
		} else {
			out = append(out, Finding{"Pilot level", fmt.Sprintf("%.1f%% (want ~10%%)", st.pilotPct), StatusAdjust,
				"PILOT LEVEL trimmer (rear)", "With the front PILOT LEVEL fully clockwise and FUNCTION on LEFT, set the rear trimmer for ~10% of peak. Do it before L4: changing the pilot level can move the pilot phase."})
		}
	}

	// 5) Pilot phase / L4 — after the slugs and the pilot level, which move it a little.
	if b.L4ErrPilot != nil {
		e := *b.L4ErrPilot
		if math.Abs(e) <= pilotPhaseTolDeg {
			out = append(out, Finding{"Pilot phase (L4)", fmt.Sprintf("%+.2f° pilot", e), StatusOK,
				"L4 (V4A plate coil)", "In range."})
		} else {
			out = append(out, Finding{"Pilot phase (L4)", fmt.Sprintf("%+.2f° pilot (%+.1f° at 38 kHz)", e, 2*e), StatusAdjust,
				"L4 (V4A plate coil)",
				"FUNCTION on PHASE TEST, turn L4 until pilot phase reads 0°. Direction: watch the live pilot-phase number and its arrow; turn whichever way shrinks it."})
		}
	}

	// 6) Per-side pilot shift — the RC network plus the modulator's pilot image.
	l4Off := b.L4ErrPilot != nil && math.Abs(*b.L4ErrPilot) > pilotPhaseTolDeg
	side := func(name string, v *float64, control, action string) {
		if v == nil {
			return
		}
		f := Finding{name, fmt.Sprintf("%.1f° (design 45°)", *v), StatusOK, control, "In range."}
		if math.Abs(*v-45) > shiftTolDeg {
			f.Status, f.Action = StatusAdjust, action
			if l4Off {
				f.Action = "Zero L4 first, then read this again: an L4 error moves it too. " + action
			}
		}
		out = append(out, f)
	}
	side("LEFT pilot shift", b.NetLeft, "R27 / C10 (see docs/resistor-fix.md)",
		"Check R27, C10 and their joints first. If they are good and this still reads high, a resistor across R27 lowers it: 15k took one unit from 54° to 45°. docs/resistor-fix.md has other values. If a resistor is already fitted, check it and its joints.")
	side("RIGHT pilot shift", b.NetRight, "R28 / C9 (no tested trim)",
		"Check R28, C9 and their joints. No resistor fix has been tested on this side. 3° costs little separation once the level is set.")

	// 7) 38 kHz carrier leak — BALANCE + T2/T3.
	if st.haveLeak {
		switch {
		case st.leak <= leakGoodDB:
			out = append(out, Finding{"38 kHz carrier leak", fmt.Sprintf("%.0f dB", st.leak), StatusOK,
				"BALANCE (R54) + T2/T3", "In spec."})
		default:
			out = append(out, Finding{"38 kHz carrier leak", fmt.Sprintf("%.0f dB (want < %.0f)", st.leak, float64(leakGoodDB)), StatusAdjust,
				"BALANCE (R54) + T2/T3",
				"Optional: it doesn't affect separation. The manual alternates T2, T3 and BALANCE for the lowest reading, with V1 removed. Only suspect parts if that whole procedure won't bring it down."})
		}
	}

	// 8) Sideband imbalance.
	if st.haveImb && math.Abs(st.imb) > imbalanceTolDB {
		out = append(out, Finding{"Sideband imbalance", fmt.Sprintf("%+.2f dB (upper/lower)", st.imb), StatusAdjust,
			"L5/L6/L7 (likely)",
			"The response across 38 kHz is tilted, most likely by the output filter. No control has been tested for it. Judge by live separation; small values are cosmetic."})
	}

	// 9) Pilot frequency — spec 19 kHz ±2 Hz.
	if st.havePilotHz && math.Abs(st.pilotHz-19000) > pilotHzSpec {
		out = append(out, Finding{"Pilot frequency", fmt.Sprintf("%.1f Hz (spec 19000 ±2)", st.pilotHz), StatusAdjust,
			"19 kHz crystal / trimmer",
			"Out of the ±2 Hz spec. Crystal/trimmer; irrelevant to separation but a spec item."})
	}

	return out
}

type stats struct {
	tone, level, alpha, leak, imb, pilotPct, thd, pilotHz                       float64
	haveLevel, haveAlpha, haveLeak, haveImb, havePilotPct, haveTHD, havePilotHz bool
}

// summarize averages the quantities over the last stereo readout of each mode.
// The pilot level counts only in LEFT and RIGHT: PHASE TEST reads lower.
func summarize(rs []Readout) stats {
	var s stats
	var n, nl, na, nk, ni, np, nt, nf float64
	last := map[Mode]int{}
	for i, r := range rs {
		if r.Stereo {
			last[r.Mode] = i
		}
	}
	for i, r := range rs {
		if !r.Stereo || last[r.Mode] != i {
			continue
		}
		n++
		if r.ToneHz > 0 {
			s.tone = r.ToneHz
		}
		s.level += r.LevelDB
		nl++
		s.alpha += r.AudioPhaseDeg
		na++
		if r.LeakDB != 0 {
			s.leak += r.LeakDB
			nk++
		}
		s.imb += r.ImbalanceDB
		ni++
		if r.PilotPct > 0 && r.Mode != ModePhase {
			s.pilotPct += r.PilotPct
			np++
		}
		if r.THDPct > 0 {
			s.thd += r.THDPct
			nt++
		}
		if r.PilotHz > 0 {
			s.pilotHz += r.PilotHz
			nf++
		}
	}
	avg := func(sum, cnt float64) (float64, bool) {
		if cnt == 0 {
			return 0, false
		}
		return sum / cnt, true
	}
	s.level, s.haveLevel = avg(s.level, nl)
	s.alpha, s.haveAlpha = avg(s.alpha, na)
	s.leak, s.haveLeak = avg(s.leak, nk)
	s.imb, s.haveImb = avg(s.imb, ni)
	s.pilotPct, s.havePilotPct = avg(s.pilotPct, np)
	s.thd, s.haveTHD = avg(s.thd, nt)
	s.pilotHz, s.havePilotHz = avg(s.pilotHz, nf)
	return s
}
