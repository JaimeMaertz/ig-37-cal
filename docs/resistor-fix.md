# The LEFT channel resistor fix

A resistor across **R27** in the Heathkit IG-37 corrects a LEFT pilot shift that is too large. On the unit this was worked out on, **15 kΩ** took the shift from 54° to 45° and let LEFT, RIGHT and PHASE TEST all be right at the same L4 setting.

**This comes from one IG-37.** Yours may not have the same error, or may need a different value. Measure first ([below](#does-yours-need-it)).

**The resistors in this unit had already been replaced with 1% metal film types** before any of these measurements. So the 54° wasn't caused by old resistors that had drifted, and new ones alone didn't cure it. If yours still has its original resistors, check them first: drifted values will add their own error, and the resistor you need may be different.

## What it gained

At the RF output, 1 kHz tone. The last row is 6-second medians of the live reading; the first two were noted during the session and are rougher:

| | LEFT | RIGHT | PHASE TEST |
|---|---|---|---|
| As found, with L4 zeroed | 28 dB | 33 dB | equal |
| Slugs adjusted, L4 zeroed, no resistor | 36 dB | 36 dB | equal |
| **15k fitted, level (L7) and L4 set, warm, covers on** | **42.7 dB** | **41.4 dB** | **equal within 0.05 dB** |

Two things to take from this:

- **Alignment comes first.** The first improvement needed no new parts. If your separation is in the 20s, do the manual's full calibration, then follow the [README](../README.md#aligning-the-ig-37).
- **Without the resistor you can still get about 42 dB on both sides, but only by setting L4 about 4° off.** That makes PHASE TEST wrong, and PHASE TEST is what you use to set a receiver's 19 kHz phase.

## Why it works

The IG-37 has no left/right matrix. The FUNCTION switch only moves the phase of the 19 kHz pilot: PHASE TEST is the reference, and LEFT and RIGHT should each sit 45° from it, on opposite sides. LEFT gets its 45° from R27 (4700 Ω) and C10 (1800 pF).

On this unit those parts were fine. A scope showed 45.6° at their junction, but the pilot at the **output** had moved 54°. The rest is added later: with the pilot switched into the mix, the diode modulator returns a small image of it (roughly 10%, estimated from the scope readings), and the sum lands at the wrong angle. LEFT came out about 9° too far, and RIGHT was close to correct.

The test that pointed to the modulator: with its 38 kHz drive shorted out, the LEFT shift at the output fell from 54° to 45.5°, with nothing else changed.

An error of 9° at 19 kHz is 18° at 38 kHz. That costs LEFT about 0.4 dB of recovered L−R, and RIGHT nothing, so no single subcarrier level suits both sides: at 0 dB this unit would give about 31 / 43 dB, and at the best compromise about 36 / 36.

A resistor in parallel with R27 makes the network shift *less* than 45°, so that the output comes out *at* 45°. It compensates for the modulator; it doesn't repair a faulty part.

## Does yours need it?

The slugs move this reading too, so align first.

1. Do steps 1 to 6 of [Aligning the IG-37](../README.md#aligning-the-ig-37), including the manual's full calibration and the 25-minute warm-up.
2. With L4 zeroed, read **Pilot shift, LEFT** and **Pilot shift, RIGHT** in the Bench model panel.

| LEFT shift reads | Do this |
|---|---|
| 43–47° | Nothing. You don't need the resistor. |
| Above 47° | Check R27, C10 and their solder joints with the power off, and replace R27 if it has drifted from 4700 Ω. If they're good and the shift is still high, choose a value below. |
| Below 43° | Don't fit it: it would make this worse. Check R27 and C10. |

If RIGHT is the side that's off, check R28 and C9. No resistor fix has been tested there.

## Choosing the value

| Resistor across R27 | R27 becomes | LEFT output shift drops by about |
|---|---|---|
| 10k | 3197 Ω | 13° |
| 12k | 3377 Ω | 11° |
| **15k** | **3579 Ω** | **9° (measured)** |
| 18k | 3727 Ω | 8° |
| 22k | 3873 Ω | 6.5° |
| 33k | 4114 Ω | 4.5° |

Only the 15k row was measured. The others are calculated from the RC network and scaled to match that measurement, so treat them as a starting point. Clip the resistor in and read the shift before soldering it. Aim for 45°; within 2° is fine.

Use a ¼ W metal film resistor, 1%.

## Fitting it

> **Danger: high voltage.** The IG-37 is a tube instrument with mains wiring and up to about 150 V on the chassis, and its supply capacitors can stay charged after it's switched off. **Unplug it and wait. Then measure C42, C43 and C44 to chassis with a DC voltmeter** (the manual's Figure 18 shows their terminals: 154, 133 and 104 V when running) **and don't touch anything inside until all three read close to 0 V.** Attach and remove clip leads only with it unplugged. If you're not used to working on tube equipment, ask someone who is.

![Where the resistor goes: from the FEED lug to the LEFT joint, in parallel with R27](resistor-fix.jpg)

The parts are on top of the chassis, just behind the front panel, on the terminal strip between the OSC ADJUST and V5 markings. This unit's strip has newer resistors on it, so **yours will look different: follow the connections, not the picture.**

- **End 1, the FEED lug:** where R27 meets the wire that brings in the 19 kHz pilot. C9 connects here too.
- **End 2, the LEFT joint:** where R27, C10 and the wire to the FUNCTION switch meet.

R27 stays in place. The new resistor is soldered directly to the same two lugs.

**Confirm the two points with an ohmmeter first**, with the unit unplugged and discharged. R25 and R28 are also 4700 Ω, so the value alone doesn't identify R27:

| Measure | Should read |
|---|---|
| FEED lug to chassis | about 8.0k |
| LEFT joint to chassis | about 12.7k (about 11.6k with 15k fitted) |
| FEED lug to LEFT joint | about 4.7k (about 3.6k with 15k fitted) |

If one end of your 4700 Ω resistor goes to chassis, it's R25 or R28, not R27.

1. Clip the resistor in, keeping its leads clear of the chassis and other lugs.
2. Power up, warm up, zero L4 in PHASE TEST and read the LEFT shift again.
3. When it reads close to 45°, unplug the unit, check again that it's discharged, and solder the resistor in.
4. Set the subcarrier level, pilot level and L4 again (the resistor raises the LEFT pilot by roughly 10%), following the [README](../README.md#aligning-the-ig-37).

To undo the change, remove the resistor.

## If you try it

Reports from other units would show whether this error is common to the design or particular to this one. Please open an issue with:

- LEFT and RIGHT shift before and after, with L4 zeroed
- the resistor value
- separation in LEFT and RIGHT before and after
- whether R25–R28, C9 and C10 are original
