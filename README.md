# ig-37-cal

Calibrates the stereo section of a **Heathkit IG-37** FM stereo generator, using a cheap RTL-SDR dongle and a web browser. It receives the IG-37's own RF output and shows live what each adjustment does: pilot phase, subcarrier level and the separation a perfect receiver would get.

It took one IG-37 from **28 / 33 dB** of separation to **42.7 / 41.4 dB** (LEFT / RIGHT; the final figures measured live at the RF output, warm, covers on), with PHASE TEST equal within 0.05 dB. That included one added part: a **15k resistor across R27**. See [the resistor fix](docs/resistor-fix.md) for why, and how to tell whether yours needs it. Re-aligned two days later with v0.1.1, which fixes a small error in the level reading, it measured 41.3 / 39.9 dB.

![The live view, running on the built-in simulator](docs/live-view.png)

*The live view, running on the built-in simulator.*

**This has been used on one IG-37 so far.** The measurements apply to any unit. The advice on which slug does what comes from that one.

> **Do the full factory calibration first.** Follow the entire calibration procedure in the Heathkit manual, start to finish, before using this tool. It fine-tunes the stereo section of a working, calibrated IG-37; it doesn't replace the manual or cover the rest of the instrument.

## What you need

- A Heathkit IG-37, already calibrated by the manual's full procedure
- The manual
- An RTL-SDR dongle
- A Windows PC for live use (on other systems, only the simulator and the scope-capture commands work)
- A non-metallic alignment tool that fits the slugs

> **Danger: high voltage.** The adjustments are made with the IG-37 open and running. It has mains wiring, including on the back of the front PILOT LEVEL control (the power switch), and up to about 150 V on the chassis. Its supply capacitors can stay charged after it's switched off. If you're not used to working on tube equipment, ask someone who is.

## Install

1. Download `ig-37-cal.exe` from this repo's **Releases** page and put it in a folder of its own.
2. The program needs the RTL-SDR driver library, which isn't included because it has its own license (GPL-2.0). Download the [RTL-SDR Blog driver release](https://github.com/rtlsdrblog/rtl-sdr-blog/releases) and copy **`rtlsdr.dll` from its `x64` folder** beside `ig-37-cal.exe` (tested with V1.4.1). RTL-SDR Blog **V4** dongles need this version. Older releases also need the other DLLs from that folder.
3. If the dongle has never been used on this PC, install its WinUSB driver with Zadig, following the [RTL-SDR quick start guide](https://www.rtl-sdr.com/rtl-sdr-quick-start-guide/).

To build it yourself, install [Go](https://go.dev/dl/) 1.26.3 or later and run `go install github.com/JaimeMaertz/ig-37-cal@latest`. The program goes in the `go\bin` folder under your user folder, and `rtlsdr.dll` goes there with it.

To look around without hardware, run `ig-37-cal -src sim`. It simulates an IG-37, with a slider for each error.

## Connecting

Set the IG-37's FREQUENCY switch to 1000 Hz, turn the front PILOT LEVEL control and FUNCTION LEVEL fully clockwise, and set FUNCTION to PHASE TEST.

Couple its **RF output** loosely to the dongle, with no direct connection. This is the setup it was developed with:

- **On the dongle:** a piece of speaker cable into a 9:1 balun, and the balun into the dongle's antenna input.
- **On the IG-37:** its factory RF output lead, with the alligator clip closed **around the outside of the speaker cable's insulation**, not on the bare wire.

A short insulated wire straight into the dongle will probably work too, but hasn't been tried. Either way, the header should show a steady carrier and no clipping. Keep the wire short, so the signal stays on your bench and doesn't reach anyone else's radio.

```
ig-37-cal                         # 100 MHz, opens http://localhost:8037
ig-37-cal -freq 100.3 -gain 32.8  # another frequency, fixed gain in dB
```

Check two things in the page's header:

- **The carrier is your IG-37**, not a broadcast station. Turn the front-panel RF FREQ ADJUST slightly: the carrier reading should follow. The program takes the strongest carrier within 350 kHz of `-freq`. RF FREQ ADJUST covers a much wider range, so if the page says it's searching, turn the control until it locks, in a spot with no station.
- **No clipping.** If it clips, switch in the front-panel RF ATTENUATOR first. Then lower the gain or move the clip away from the cable.

## Aligning the IG-37

The manual's full calibration comes first; these steps refine it.

![The adjustments on top of the chassis](docs/topside-labelled.jpg)

The PILOT LEVEL **trimmer** and BALANCE are on the rear panel.

**Warm it up for 45 minutes with the covers on before setting L4.** On the unit tested, from cold, the pilot phase moved about 6° in the first 35 minutes without being touched, and was still moving 0.04° a minute after 45. The subcarrier level settles much sooner. Mark each slug before you move it, and count your turns.

Work in this order, because each step affects the ones after it:

| | Control | FUNCTION | Set it for |
|---|---|---|---|
| 1 | OSC ADJUST (R12) | any | Leave it where the manual's procedure put it. Only if **Tone distortion** is over 5%, or the tone wanders or drops out, move it slightly, then redo the manual's MOD ADJUST step. Lower distortion is fine. Too low a setting stops the oscillator. |
| 2 | L5 and L6, then L7 | LEFT and RIGHT | **Audio phase** within about 1° of zero, without losing subcarrier level. Skip this if it already is. See [L5, L6 and L7](#l5-l6-and-l7). |
| 3 | L7 | PHASE TEST | **Subcarrier level** 0 dB for now. Step 6 may change the target. |
| 4 | PILOT LEVEL trimmer (rear) | LEFT | **Pilot level** 10%, with the front PILOT LEVEL fully clockwise. Do this before L4, because it moves the pilot phase. |
| 5 | L4 | PHASE TEST | **Pilot phase error** 0°, within 0.25 |
| 6 | – | LEFT, then RIGHT | Read the **separation**, and the **pilot shift** for each side in the Bench model. If its *…and level* row asks for a subcarrier level more than about 0.05 dB from yours, set that with L7 and repeat from step 4. The target is close to 0 dB when both shifts are near 45°. |
| 7 | Resistor across R27 | – | Only if the LEFT pilot shift is well above 45°: [the resistor fix](docs/resistor-fix.md) |

Then close it up, let it warm again and re-check steps 3 to 6. It settles slightly differently with the covers on.

**Mistakes that are easy to make**

- **Setting OSC ADJUST by the separation number.** The tone's amplitude also moves the level and the pilot phase, and two errors can cancel and look good. Judge the tone by its distortion and steadiness.
- **Looking for high separation in PHASE TEST.** Left and right should be *equal* there, so the right answer is 0 dB.
- **Tuning for LEFT alone.** Setting L4 for the best LEFT makes RIGHT and PHASE TEST worse.
- **Moving the front PILOT LEVEL control after setting L4.** Even fully warm, it shifts the pilot phase a little. It's also the power switch, so switching off loses its position. Leave it fully clockwise when aligning and when using the unit, and that position is easy to return to. The rear trimmer shifts it too: on the unit tested, going from 13.5% to 10% moved the pilot phase by about 1°. After changing either one, check L4 again.
- **Chasing an audio phase of exactly 0° with L6.** It can get there, but the subcarrier level collapses and takes the separation with it. Watch both.

If separation stays low with L4 and the level set, look at **Audio phase**: it sets the limit. 1° allows about 41 dB, and 2.3° only 34 dB.

### L5, L6 and L7

The manual adjusts these three together for the waveform in its Figure 5. Do that first; this is the fine adjustment afterwards. Turn one at a time, in small steps.

**Judge L5 and L6 by the audio phase and the subcarrier level, not by separation.** They also move the pilot phase, so separation misleads until L4 is zeroed again. What they did on the unit tested:

| Slug | Effect |
|---|---|
| **L5** | Moves the audio phase most: 2.5° in one adjustment. |
| **L6** | Moves audio phase and level together. One way, the audio phase reached 0° but the level fell 7 dB, leaving 8 dB of separation. The other way, LEFT improved to the end of the slug's travel, but RIGHT fell to 25 dB until L7 was adjusted. In the final alignment it's believed to be at or near that end. |
| **L7** | Moves the level, with little effect on audio phase. It brought RIGHT back up after L5 and L6 had been set. |

Don't force a slug that stops turning freely: that can crack the core or the coil form.

**What isn't covered:** 38 kHz carrier leak (BALANCE, T2 and T3) is displayed, but doesn't affect separation and hasn't been worked through. The manual has the procedure. Both outputs can't be perfect at once either: on the unit tested, the subcarrier at the composite jack was about 0.5 dB stronger than at the RF output, so align for the one you use.

## The Bench model

Switch through PHASE TEST, LEFT and RIGHT, a few seconds each, and the page keeps a reading from each. From those it works out the L4 error, each side's pilot shift, and what separation fixing L4 and the level should give. Rows marked *predicted* are calculations; the separation panel is the live measurement. **Read again** names any mode read before a control last moved. If L4 or the pilot level moved while in LEFT or RIGHT, the L4 error and that side's pilot shift disappear until PHASE TEST has been read again.

When the signal stops or is too poor to trust, the readings are hidden rather than left on screen.

## Left and right

A triggered oscilloscope view of the audio a perfect receiver would decode, both sides on one graph, with a stereo image beside it. The lines are marked in level on the left and in dB on the right (0 dB = 75 kHz, full modulation), and a dashed line marks each side's peak. The peak includes noise and distortion, so the difference reads smaller than the separation figure, which counts only the tone. A single side alone draws a diagonal line, and equal sides draw a vertical one. With good separation the quiet side looks flat: **Quiet side ×10** or **×100** magnifies it, to show whether what's left is tone, distortion or noise. Hold freezes the picture. DC is removed, as a receiver's coupling capacitors would.

## Scope captures

`ig-37-cal fit`, `diagnose` and `decode` work on CSV files saved by a Siglent SDS1000X-E scope from the composite output, with no dongle. Give `fit` and `diagnose` a PHASE TEST, a LEFT and a RIGHT capture of the same setting.

## How it measures

The receiver demodulates the FM carrier, then fits the tone, its harmonics, the pilot, the 38 kHz residue and the sidebands together by least squares, about 31 times a second. The separation is calculated from those, for a receiver with no errors of its own. So it shows what the IG-37 sends, and a real receiver will read lower.

`go test ./...` needs no hardware. It plants known errors in a simulated signal and checks they are recovered, both directly and through a simulated FM and 8-bit dongle chain. On the real unit, the pilot phase agreed with an oscilloscope to about 1°.

## License

Source-available, not open source: an MIT-based license with no-resale and no-bundling conditions ([LICENSE](LICENSE)). Use it, modify it and share it free of charge, for any work including paid work; don't sell it or ship it inside something that's sold without written permission.

Not affiliated with Heathkit.
