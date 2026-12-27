"use strict";
// Live view for the IG-37 alignment analyzer. Snapshots arrive over SSE
// (/events); controls POST to /api/control.

const $ = (id) => document.getElementById(id);
const fmt = (v, d = 1) => (v === undefined || v === null || !isFinite(v)) ? "—" : v.toFixed(d);
const sgn = (v, d = 1) => { const s = fmt(v, d); return /^-0\.?0*$/.test(s) ? "+" + s.slice(1) : (v >= 0 ? "+" : "") + s; };

let snap = null, pending = false, gainsSet = false, simBuilt = false;
let connected = false, heard = 0; // connection state, and when the last message came
const hist = []; // {t, mode, err, lvl, sep}
const HIST_MS = 60000;

function post(obj) {
  fetch("/api/control", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(obj) })
    .then(r => { if (!r.ok) r.text().then(t => alert(t)); });
}

function connect() {
  const es = new EventSource("/events");
  es.onopen = () => { connected = true; schedule(); };
  es.onerror = () => { connected = false; schedule(); };
  es.onmessage = (e) => {
    const s = JSON.parse(e.data);
    heard = Date.now();
    // Messages without a spectrum carry no new measurement, only its age.
    if (!s.spectrum && snap) {
      for (const k of ["source", "bench", "blockAgeS", "t", "avgTau", "ppm"]) snap[k] = s[k];
    } else { snap = s; record(s); if (s.scope) trace = unpack(s.scope); }
    schedule();
  };
}

function schedule() {
  if (!pending) { pending = true; requestAnimationFrame(render); }
}
setInterval(schedule, 500); // so that silence shows too

// How far the numbers can be trusted right now: "ok", or why not.
function validity() {
  if (!connected) return "off";
  const age = snap.blockAgeS < 0 ? Infinity : snap.blockAgeS + (Date.now() - heard) / 1000;
  if (age > 0.7) return "wait";
  return snap.avg && snap.avg.poor ? "poor" : "ok";
}

const INVALID = {
  off: ["NOT CONNECTED", "The program has stopped or can't be reached. Nothing here is live. Start it again and this page reconnects."],
  wait: ["NO SIGNAL", "Nothing to measure right now. If the IG-37 is on, check its RF FREQ ADJUST and the pickup, then use Re-find carrier."],
  poor: ["POOR SIGNAL", "Too weak, noisy or distorted to trust, so the readings are hidden. Check for clipping, then the pickup, and that the tone is steady."],
};

function record(s) {
  if (!s.avg || !s.avg.stereo || s.avg.poor) return;
  const a = s.avg;
  hist.push({ t: s.t, mode: a.mode, err: a.pilotErrDeg, lvl: a.levelDB, sep: Math.abs(a.sepDB) });
  while (hist.length && hist[0].t < s.t - HIST_MS) hist.shift();
}

// Better/worse: mean |error| over the last 0.6 s against the 1.2 s before.
function trend(key, mode) {
  if (!hist.length) return 0;
  const now = hist[hist.length - 1].t;
  const pick = (a, b) => hist.filter(h => h.mode === mode && h.t > now - a && h.t <= now - b).map(h => Math.abs(h[key]));
  const mean = (xs) => xs.reduce((p, c) => p + c, 0) / xs.length;
  const recent = pick(600, 0), before = pick(1800, 600);
  if (recent.length < 3 || before.length < 3) return 0;
  return mean(recent) - mean(before);
}

// The mode is worked out from the pilot's phase, so a big enough L4 error looks like another mode.
const FAR = " If FUNCTION isn't set to this, L4 is far off: go back to the manual's calibration.";

const MODE_TEXT = {
  none: ["NO TONE", "No test tone found. FUNCTION on PHASE TEST, LEFT or RIGHT, FREQUENCY on 400, 1000 or 5000 Hz. If the carrier shown above isn't the IG-37, use Re-find carrier."],
  mono: ["MONO", "A tone but no stereo pilot (AUDIO/MONO FM, or PILOT LEVEL turned down)."],
  phase: ["PHASE TEST", "Set L4 here: it rotates the pilot for all three modes at once. Target 0°." + FAR],
  left: ["LEFT", "Separation is what an ideal pilot-locked decoder would get. Zero L4 in PHASE TEST first." + FAR],
  right: ["RIGHT", "Separation is what an ideal pilot-locked decoder would get. Zero L4 in PHASE TEST first." + FAR],
};

function render() {
  pending = false;
  if (!snap) return;
  renderSource(snap.source || {});
  const state = validity(), ok = state === "ok";
  $("conn").textContent = connected ? "connected" : "disconnected";
  $("conn").className = "chip " + (connected ? "good" : "bad");
  const a = ok ? snap.avg || {} : {};
  const mode = a.mode || "none";
  const [name, hint] = ok ? MODE_TEXT[mode] || MODE_TEXT.none : INVALID[state];
  $("modeName").textContent = name;
  $("modeName").className = "modeName " + mode;
  $("modeHint").textContent = hint;
  const b = benchNow(ok);
  renderPrimary(a, mode);
  renderLevel(a, mode, b);
  renderSep(a, mode);
  // A poor signal still shows this table: it holds the clues to why.
  renderDetails(state === "poor" ? { ...snap.avg, stereo: false } : a, snap.source || {});
  renderBench(b, ok);
  drawPhasor(a, b);
  if (state === "ok" || state === "poor") { if (snap.spectrum) drawSpectrum(snap.spectrum, snap.avg || {}); }
  else $("spec").getContext("2d").clearRect(0, 0, $("spec").width, $("spec").height);
  if (state === "off" || state === "wait") trace = null;
  drawScope(state);
  drawHistory();
  renderSim(snap.sim);
  $("avgVal").textContent = fmt(snap.avgTau, 1) + " s";
  sync("avg", snap.avgTau); sync("ppm", snap.ppm);
  if (snap.source && snap.source.askedHz) sync("freq", snap.source.askedHz / 1e6);
}

// The bench as last sent, with its ages carried on if nothing has come since.
function benchNow(ok) {
  const b = snap.bench || {};
  if (ok || !b.points) return b;
  const extra = (Date.now() - heard) / 1000, points = {};
  for (const [m, p] of Object.entries(b.points)) points[m] = { ...p, ageS: p.ageS + extra };
  return { ...b, points };
}

// Header controls follow the program's own settings, except while being edited.
const sent = {};
function sync(id, v) {
  if (v === undefined || v === null || document.activeElement === $(id) || sent[id] === v) return;
  sent[id] = v;
  $(id).value = String(Math.round(v * 1e4) / 1e4);
}

function renderSource(s) {
  $("srcLabel").textContent = s.label || "—";
  const rtl = s.kind === "rtl";
  document.querySelectorAll(".rf").forEach(el => el.classList.toggle("hide", !rtl));
  $("srcRF").classList.toggle("hide", !s.tunedHz && !s.offsetHz);
  if (s.tunedHz) $("srcRF").textContent = `carrier ${(s.tunedHz / 1e6).toFixed(4)} MHz (${sgn(s.offsetHz / 1e3, 1)} kHz)`;
  else if (s.offsetHz) $("srcRF").textContent = `carrier ${sgn(s.offsetHz / 1e3, 1)} kHz`;
  $("srcIQ").classList.toggle("hide", !rtl);
  if (rtl) {
    const clip = s.clipPct || 0;
    $("srcIQ").textContent = `I/Q ${fmt(s.iqDBFS, 1)} dBFS` + (clip > 0.01 ? `, ${fmt(clip, 2)}% clipped` : "");
    $("srcIQ").className = "chip " + (clip > 0.1 ? "bad" : (s.iqDBFS < -30 ? "warn" : "good"));
  }
  $("srcDrop").classList.toggle("hide", !s.dropped);
  $("srcDrop").textContent = `${s.dropped} dropped`;
  $("srcMsg").classList.toggle("hide", !s.message);
  $("srcMsg").textContent = s.message || "";
  if (rtl && !gainsSet && s.gains) {
    const sel = $("gain");
    sel.innerHTML = `<option value="auto">auto</option>` + s.gains.map(g => `<option value="${g}">${g} dB</option>`).join("");
    sel.value = s.autoGain ? "auto" : String(s.gainDB);
    gainsSet = true;
  }
}

function setMeter(v, range, unit) {
  const x = Math.max(-1, Math.min(1, v / range));
  $("primNeedle").style.left = (50 + 50 * x) + "%";
  $("primScale").innerHTML = `<span>${-range}${unit}</span><span>0</span><span>+${range}${unit}</span>`;
}

function renderPrimary(a, mode) {
  const tr = $("trend");
  tr.className = "trend"; tr.textContent = "";
  if (!a.stereo) {
    $("primTitle").textContent = "Pilot phase";
    $("primVal").textContent = "—"; $("primUnit").textContent = "";
    $("primSub").textContent = ""; $("primNote").textContent = "";
    setMeter(0, 20, "°");
    return;
  }
  const isP = mode === "phase";
  $("primTitle").textContent = isP ? "L4: pilot phase error" : `Pilot phase error in ${mode.toUpperCase()}`;
  $("primVal").textContent = sgn(a.pilotErrDeg, 2);
  $("primUnit").textContent = "°";
  $("primSub").textContent = `${sgn(a.modeErrDeg, 1)}° at 38 kHz · target 0°` + (isP ? "" : ` · ideal is ${mode === "left" ? "0°" : "180°"} from 2× pilot`);
  setMeter(a.pilotErrDeg, 20, "°");
  const d = trend("err", mode);
  if (Math.abs(d) > 0.05) {
    tr.className = "trend " + (d < 0 ? "better" : "worse");
    tr.textContent = d < 0 ? "▼ better" : "▲ worse";
  }
  $("primNote").textContent = isP
    ? "L4 is the 19 kHz buffer's plate coil (V4A), on top of the chassis. Turn it slowly; the arrow says whether the last turn helped."
    : "Zero L4 in PHASE TEST, not here. What's left in this mode is how far its pilot shift is from 45°.";
}

function renderLevel(a, mode, b) {
  if (!a.stereo) { $("lvlVal").textContent = "—"; $("lvlNote").textContent = ""; return; }
  $("lvlVal").textContent = sgn(a.levelDB, 2);
  const span = 3; // ±3 dB on the bar
  const pos = (v) => 50 + 50 * Math.max(-1, Math.min(1, v / span));
  const p = pos(a.levelDB), z = 50;
  $("lvlBar").style.left = Math.min(p, z) + "%";
  $("lvlBar").style.width = Math.abs(p - z) + "%";
  const best = b.bestLevelDB !== undefined && b.bestLevelDB !== null;
  const target = best ? b.bestLevelDB : 0;
  const why = best ? `Target ${sgn(target, 2)} dB: the best compromise between the LEFT and RIGHT kept in the Bench model.`
    : "Aim for 0 dB for now. Once PHASE TEST, LEFT and RIGHT have all been read, this shows the best target.";
  $("lvlTarget").style.left = pos(target) + "%";
  $("lvlNote").textContent = why + " Trim it with L7, warm and with the tone steady, then recheck L4.";
}

function renderSep(a, mode) {
  if (!a.stereo) { ["sepL", "sepR", "sepV"].forEach(id => $(id).textContent = "—"); $("sepNote").textContent = ""; return; }
  $("sepL").textContent = fmt(a.leftDB, 1) + " dB";
  $("sepR").textContent = fmt(a.rightDB, 1) + " dB";
  const s = mode === "right" ? -a.sepDB : a.sepDB;
  $("sepV").textContent = (mode === "phase" ? sgn(a.sepDB, 1) : fmt(s, 1)) + " dB";
  $("sepV").className = "lrv big " + (mode === "phase" ? (Math.abs(a.sepDB) < 0.5 ? "good" : "okc")
    : (s > 30 ? "good" : s > 20 ? "okc" : "badc"));
  $("sepNote").textContent = mode === "phase"
    ? "In PHASE TEST, L and R should come out equal (0 dB). The residual is the L4 error."
    : `Ceiling from the audio phase alone (${fmt(a.audioPhaseDeg, 2)}°): ${fmt(a.sepAudioLimit, 1)} dB with phase and level perfect. L5 moves it most, L6 moves it and the level together, L7 mostly the level.`;
}

function row(label, value, cls, why) {
  return `<tr><td>${label}</td><td class="v ${cls || ""}">${value}</td><td class="why">${why || ""}</td></tr>`;
}

function renderDetails(a, s) {
  const fm = s.units === "Hz";
  const amp = (v) => fm ? fmt(v / 1000, 2) + " kHz" : fmt(v * 1000, 0) + " mV";
  let h = "";
  if (a.pilotHz) {
    const e = a.pilotHz - 19000;
    h += row("Pilot frequency", fmt(a.pilotHz, 2) + " Hz", Math.abs(e) <= 2 ? "good" : "badc", "spec 19 kHz ± 2 Hz (crystal)");
    const side = a.mode === "left" || a.mode === "right";
    h += row("Pilot level", fmt(a.pilotPct, 1) + " %", !side ? "" : a.pilotPct >= 9 && a.pilotPct <= 11 ? "good" : "okc",
      `of composite peak (${amp(a.pilotDev)}); ` + (side ? "manual: 10%, PILOT LEVEL trimmer (rear)" : "set it in LEFT: it reads lower here"));
  }
  if (fm && a.peak) h += row("Peak deviation", fmt(a.peak / 1000, 1) + " kHz", a.peak <= 75000 ? "good" : "badc", "75 kHz = 100% (MOD ADJUST)");
  if (a.toneHz) h += row("Test tone", fmt(a.toneHz, 1) + " Hz", "", amp(a.toneAmp) + " (L+R part)");
  if (a.toneHz) h += row("Tone distortion", fmt(a.thdPct, 2) + " %", a.thdPct < 5 ? "good" : "badc", "2nd + 3rd harmonic; spec ≤ 5%");
  if (a.stereo) {
    h += row("38 kHz carrier leak", fmt(a.leakDB, 1) + " dB", a.leakDB < -40 ? "good" : a.leakDB < -26 ? "okc" : "badc", "re tone; null with BALANCE (rear) and T2/T3");
    h += row("Audio phase, L−R vs L+R", sgn(a.audioPhaseDeg, 2) + "°", Math.abs(a.audioPhaseDeg) < 1 ? "good" : "okc", "set by L5–L7, mostly L5; under 1° allows about 41 dB or better");
    h += row("Sideband imbalance", sgn(a.imbalanceDB, 2) + " dB", Math.abs(a.imbalanceDB) < 0.3 ? "good" : "okc", "upper vs lower; nonzero = some quadrature content");
    h += row("Carrier phase (raw)", sgn(a.carrierDeg, 1) + "°", "", "re 2× pilot: LEFT 0°, RIGHT 180°, PHASE TEST −90°");
  }
  if (a.snrDB) h += row("Fit SNR", fmt(a.snrDB, 0) + " dB", a.snrDB > 40 ? "good" : a.snrDB > 25 ? "okc" : "badc", "tone vs what the model doesn't explain");
  $("details").innerHTML = h;
}

function renderBench(b, ok) {
  const have = new Set(b.have || []);
  const tick = (m) => have.has(m) ? `<span class="good">✓</span>` : `<span class="okc">–</span>`;
  const age = (m) => {
    const p = (b.points || {})[m];
    if (!p || p.ageS === undefined) return null;
    return ok && p.ageS < 3 ? "live" : p.ageS < 90 ? `${Math.round(p.ageS)} s ago` : `${Math.round(p.ageS / 60)} min ago`;
  };
  const ages = [["P", "phase"], ["L", "left"], ["R", "right"]].filter(([, m]) => age(m)).map(([k, m]) => `${k} ${age(m)}`).join(", ");
  const stale = (m) => (b.stale || []).includes(m);
  let h = row("Kept", `P ${tick("phase")} L ${tick("left")} R ${tick("right")}`, "", ages);
  if (b.stale && b.stale.length) h += row("Read again", b.stale.map(m => m === "phase" ? "PHASE TEST" : m.toUpperCase()).join(", "), "badc", "a control has moved since this was read");
  if (b.l4ErrPilot !== undefined) h += row("L4 error", sgn(b.l4ErrPilot, 2) + "° pilot", stale("phase") ? "" : Math.abs(b.l4ErrPilot) < 0.25 ? "good" : "okc", `${sgn(b.l4Err38, 1)}° at 38 kHz`);
  if (b.netLeft !== undefined) h += row("Pilot shift, LEFT", fmt(b.netLeft, 1) + "°", stale("left") ? "" : Math.abs(b.netLeft - 45) < 2 ? "good" : "okc", "from PHASE TEST; design 45°. Well above 45° = see docs/resistor-fix.md");
  if (b.netRight !== undefined) h += row("Pilot shift, RIGHT", fmt(b.netRight, 1) + "°", stale("right") ? "" : Math.abs(b.netRight - 45) < 2 ? "good" : "okc", "from PHASE TEST; design 45°");
  const lr = (m) => m ? ["left", "right"].map(k => m[k] !== undefined ? `${k[0].toUpperCase()} ${fmt(m[k], 1)}` : null).filter(Boolean).join(" / ") : "";
  if (b.now && Object.keys(b.now).length) h += row("Separation when read", lr(b.now) + " dB", "", "kept readings");
  if (b.afterL4) h += row("…after L4 fix", lr(b.afterL4) + " dB", "", "predicted");
  if (b.afterAll) h += row("…and level", lr(b.afterAll) + " dB", "good", b.bestLevelDB !== undefined ? `predicted, subcarrier at ${sgn(b.bestLevelDB, 2)} dB` : "predicted");
  if (b.audioPhaseDeg !== undefined) h += row("Audio phase", sgn(b.audioPhaseDeg, 2) + "°", "", "what limits the last line");
  $("bench").innerHTML = h;
}

function drawPhasor(a, b) {
  const c = $("phasor"), g = c.getContext("2d");
  const W = c.width, H = c.height, cx = W / 2, cy = H / 2, R = W * 0.36;
  g.clearRect(0, 0, W, H);
  g.strokeStyle = "#2a313c"; g.lineWidth = 1;
  [0.5, 1, 1.25].forEach(k => { g.beginPath(); g.arc(cx, cy, R * k, 0, 2 * Math.PI); g.stroke(); });
  g.beginPath(); g.moveTo(cx - R * 1.3, cy); g.lineTo(cx + R * 1.3, cy); g.moveTo(cx, cy - R * 1.3); g.lineTo(cx, cy + R * 1.3); g.stroke();
  // angle: 0° (LEFT) to the right, +90° up; screen y is down.
  const pt = (deg, r) => [cx + r * Math.cos(deg * Math.PI / 180), cy - r * Math.sin(deg * Math.PI / 180)];
  const marks = [[0, "LEFT", "#58a6ff"], [180, "RIGHT", "#58a6ff"], [-90, "PHASE TEST", "#bc8cff"]];
  g.font = "12px system-ui"; g.textAlign = "center"; g.textBaseline = "middle";
  for (const [d, label, col] of marks) {
    const [x1, y1] = pt(d, R * 0.92), [x2, y2] = pt(d, R * 1.08), [tx, ty] = pt(d, R * 1.22);
    g.strokeStyle = col; g.lineWidth = 3; g.beginPath(); g.moveTo(x1, y1); g.lineTo(x2, y2); g.stroke();
    g.fillStyle = col; g.fillText(label, tx, ty);
  }
  const len = (lvl) => R * Math.min(1.25, Math.pow(10, (lvl || 0) / 20));
  for (const [m, p] of Object.entries(b.points || {})) {
    const [x, y] = pt(p.carrierDeg, len(p.levelDB));
    g.strokeStyle = m === "phase" ? "#bc8cff" : "#58a6ff"; g.lineWidth = 2;
    g.beginPath(); g.arc(x, y, 6, 0, 2 * Math.PI); g.stroke();
  }
  if (a.stereo) {
    const [x, y] = pt(a.carrierDeg, len(a.levelDB));
    g.strokeStyle = "#fff"; g.lineWidth = 3;
    g.beginPath(); g.moveTo(cx, cy); g.lineTo(x, y); g.stroke();
    g.fillStyle = "#fff"; g.beginPath(); g.arc(x, y, 5, 0, 2 * Math.PI); g.fill();
    g.fillStyle = "#8892a0"; g.textAlign = "left";
    g.fillText(`${sgn(a.carrierDeg, 1)}°`, 8, H - 12);
  }
}

function drawSpectrum(sp, a) {
  const c = $("spec"), g = c.getContext("2d");
  const W = c.width, H = c.height, L = 44, B = 22;
  g.clearRect(0, 0, W, H);
  $("specRef").textContent = "(dB re " + sp.ref + ")";
  const db = sp.db, fMax = db.length * sp.binHz;
  let top = Math.ceil(Math.max(...db) / 10) * 10 + 5, bot = top - 110;
  const x = (f) => L + (W - L - 6) * f / fMax, y = (d) => 4 + (H - B - 8) * (top - d) / (top - bot);
  g.strokeStyle = "#1f252e"; g.fillStyle = "#8892a0"; g.font = "11px system-ui"; g.lineWidth = 1;
  for (let d = Math.floor(top / 20) * 20; d >= bot; d -= 20) { g.beginPath(); g.moveTo(L, y(d)); g.lineTo(W, y(d)); g.stroke(); g.textAlign = "right"; g.fillText(d, L - 4, y(d) + 4); }
  for (let f = 0; f <= fMax; f += 5000) { g.beginPath(); g.moveTo(x(f), 4); g.lineTo(x(f), H - B); g.stroke(); g.textAlign = "center"; g.fillText(f / 1000 + "k", x(f), H - 6); }
  const mark = (f, col) => { if (!f || f > fMax) return; g.strokeStyle = col; g.setLineDash([3, 4]); g.beginPath(); g.moveTo(x(f), 4); g.lineTo(x(f), H - B); g.stroke(); g.setLineDash([]); };
  if (a.toneHz) mark(a.toneHz, "#f0883e");
  if (a.pilotHz) { mark(a.pilotHz, "#bc8cff"); mark(2 * a.pilotHz, "#58a6ff"); if (a.toneHz) { mark(2 * a.pilotHz - a.toneHz, "#f0883e"); mark(2 * a.pilotHz + a.toneHz, "#f0883e"); } }
  g.strokeStyle = "#d7dde5"; g.lineWidth = 1.2; g.beginPath();
  db.forEach((d, i) => { const px = x((i + 0.5) * sp.binHz), py = y(Math.max(bot, d)); i ? g.lineTo(px, py) : g.moveTo(px, py); });
  g.stroke();
}

// ---- left and right ----
const LEFT = "#58a6ff", RIGHT = "#f0883e";
let trace = null, held = null; // decoded audio: the latest, and the one on hold
let autoScale = 0, peaks = null;  // the automatic full scale, and each side's smoothed peak

function unpack(s) {
  const ch = (b) => {
    const raw = atob(b), v = new DataView(Uint8Array.from(raw, c => c.charCodeAt(0)).buffer), out = new Float32Array(raw.length / 2);
    for (let i = 0; i < out.length; i++) out[i] = v.getInt16(2 * i, true) / 32767 * s.peak;
    return out;
  };
  return { rate: s.rate, L: ch(s.l), R: ch(s.r) };
}

// The next round full-scale value, chosen so a fifth of it is round too.
function roundUp(v) {
  if (!(v > 0)) return 1;
  const d = Math.pow(10, Math.floor(Math.log10(v)));
  return d * [1, 1.5, 2, 2.5, 3, 4, 5, 6, 7.5, 10].find(k => k * d >= v * 0.99999);
}

function drawScope(state) {
  const c = $("scope"), g = c.getContext("2d"), W = c.width, H = c.height;
  const x2 = $("xy"), q = x2.getContext("2d"), S = x2.width;
  g.clearRect(0, 0, W, H); q.clearRect(0, 0, S, S);
  const T = held || trace;
  $("scopeNote").textContent = held ? "On hold: not live" : state === "poor" && T ? "Poor signal" : "";
  $("scopeNote").style.color = held || state === "poor" ? "var(--ok)" : "";
  if (!T) return;
  const { L, R, rate } = T, fm = (snap.source || {}).units === "Hz";
  const peak = (a) => a.reduce((p, v) => Math.max(p, Math.abs(v)), 0);
  const now = [peak(L), peak(R)], pk = Math.max(...now), louder = now[1] > now[0] ? 1 : 0, quieter = 1 - louder;
  // Smoothed so the figures can be read; a big change shows at once.
  peaks = peaks && !held && now.every((v, k) => Math.abs(v - peaks[k]) < 0.2 * pk) ? now.map((v, k) => peaks[k] + 0.05 * (v - peaks[k])) : now;
  // Trigger: the louder side rising through zero, after going well below it.
  const ms = +$("tb").value, n = Math.min(L.length - 2, Math.round(ms / 1000 * rate)), A = louder ? R : L;
  let t = 0, armed = false, at = 0;
  for (let i = 1; i < L.length - n; i++) {
    if (A[i] < -pk * 0.15) armed = true;
    if (armed && A[i - 1] < 0 && A[i] >= 0) { t = i; at = A[i] / (A[i] - A[i - 1]); break; } // at: how long ago it crossed, in samples
  }
  // Automatic scale: a round number, kept until the signal clearly needs another.
  if (pk * 1.03 > autoScale || roundUp(pk * 1.15) < autoScale) autoScale = roundUp(pk * 1.05);
  // Fixed unless "auto" is chosen; captures in volts have no usual size, so they are always automatic.
  $("vs").disabled = !fm;
  const full = fm ? 75000 : 1, scale = fm && $("vs").value * 1000 || autoScale;
  const mag = +$("quiet").value, gain = [1, 1];
  gain[quieter] = mag;
  const COL = [LEFT, RIGHT], NAME = ["L", "R"];
  const num = (v) => { const u = fm ? v / 1000 : v * 1000; return String(+u.toPrecision(3)); }, unit = fm ? "kHz" : "mV";

  // Both sides share one graph. Left axis and lines: level. Right axis: dB
  // below full modulation, for the quiet side if it's magnified.
  const x0 = 64, x1 = W - 74, y0 = 26, y1 = H - 26, mid = (y0 + y1) / 2, half = (y1 - y0) / 2;
  const X = (i) => x0 + (x1 - x0) * i / n, Y = (v) => mid - Math.max(-1, Math.min(1, v / scale)) * half;
  g.font = "13px system-ui"; g.textBaseline = "middle"; g.lineWidth = 1;
  for (let i = -10; i <= 10; i++) {
    const v = scale * i / 10, y = Y(v), major = i % 2 === 0;
    g.strokeStyle = i === 0 ? "#6b7685" : major ? "#333c49" : "#1f252e";
    g.beginPath(); g.moveTo(x0, y); g.lineTo(x1, y); g.stroke();
    if (!major) continue;
    g.fillStyle = "#a9b3c0"; g.textAlign = "right"; g.fillText((i > 0 ? "+" : i < 0 ? "−" : "") + num(Math.abs(v)), x0 - 6, y);
  }
  // The dB gauge hangs on a fixed level, never on the signal, so its marks stay put.
  g.textAlign = "left"; g.fillStyle = g.strokeStyle = mag > 1 ? COL[quieter] : "#a9b3c0";
  let lastY = -99;
  for (const d of [0, -1, -2, -3, -4, -5, -6, -8, -10, -12, -15, -18, -20, -22, -25, -30, -35, -40]) {
    const v = full * Math.pow(10, d / 20), y = Y(v);
    if (v > scale * 1.001 || y - lastY < 15 || mid - y < 9) continue;
    lastY = y;
    for (const yy of [y, 2 * mid - y]) {
      g.beginPath(); g.moveTo(x1, yy); g.lineTo(x1 + 7, yy); g.stroke();
      g.fillText(`${d - 20 * Math.log10(mag)}`.replace("-", "−") + " dB", x1 + 11, yy);
    }
  }
  g.fillStyle = "#a9b3c0"; g.textAlign = "right"; g.fillText(unit, x0 - 6, 9);
  g.textAlign = "left"; g.fillStyle = mag > 1 ? COL[quieter] : "#a9b3c0"; g.fillText(mag > 1 ? `${NAME[quieter]} ×${mag}` : "dB", x1 + 11, 9);
  for (let i = 0; i <= 10; i++) {
    const x = x0 + (x1 - x0) * i / 10;
    g.strokeStyle = "#1f252e"; g.beginPath(); g.moveTo(x, y0); g.lineTo(x, y1); g.stroke();
    g.fillStyle = "#a9b3c0"; g.textAlign = "center"; g.fillText(+(ms * i / 10).toFixed(2) + (i === 10 ? " ms" : ""), x, H - 9);
  }
  // Louder side first, so the quiet one stays visible on top of it.
  for (const k of [louder, quieter]) {
    const a = k ? R : L;
    g.strokeStyle = COL[k]; g.lineWidth = 2; g.beginPath();
    for (let i = 0; i <= n + 1 && t + i < a.length && i + at <= n; i++) {
      const x = X(i + at), y = Y(a[t + i] * gain[k]);
      i ? g.lineTo(x, y) : g.moveTo(x, y);
    }
    g.stroke();
    const y = Y(peaks[k] * gain[k]);
    g.lineWidth = 1; g.setLineDash([6, 5]); g.beginPath(); g.moveTo(x0, y); g.lineTo(x1, y); g.stroke(); g.setLineDash([]);
    g.fillStyle = COL[k]; g.textAlign = "left";
    g.fillText(`${NAME[k]} peak ${num(peaks[k])} ${unit}` + (gain[k] > 1 ? ` (shown ×${gain[k]})` : ""), x0 + (k ? 330 : 8), 9);
  }
  g.fillStyle = "#d7dde5"; g.textAlign = "right";
  const diff = 20 * Math.log10(peaks[louder] / Math.max(peaks[quieter], 1e-9));
  g.fillText(diff < 0.05 ? "L and R equal" : `${NAME[quieter]} is ${fmt(diff, 1)} dB lower, noise included`, x1, 9);
  // Stereo image: up = both sides alike, along the diagonals = one side only.
  const m = S / 2, r = S / 2 - 14, s = Math.max(pk, 1e-9) * 1.65;
  q.strokeStyle = "#2a313c"; q.beginPath();
  q.moveTo(m - r * 0.8, m - r * 0.8); q.lineTo(m + r * 0.8, m + r * 0.8); q.moveTo(m + r * 0.8, m - r * 0.8); q.lineTo(m - r * 0.8, m + r * 0.8); q.stroke();
  q.font = "12px system-ui"; q.textAlign = "center";
  q.fillStyle = LEFT; q.fillText("L", m - r * 0.9, m - r * 0.84); q.fillStyle = RIGHT; q.fillText("R", m + r * 0.9, m - r * 0.84);
  q.fillStyle = "rgba(215,221,229,.6)";
  for (let i = 0; i < L.length; i++) q.fillRect(m + (R[i] - L[i]) / s * r, m - (R[i] + L[i]) / s * r, 1.5, 1.5);
}

function drawHistory() {
  const c = $("hist"), g = c.getContext("2d");
  const W = c.width, H = c.height, L = 110;
  g.clearRect(0, 0, W, H);
  if (!hist.length) return;
  const now = Math.max(snap.t, hist[hist.length - 1].t);
  const strips = [
    ["pilot phase err °", "err", -20, 20, true],
    ["level dB", "lvl", -3, 3, true],
    ["separation dB", "sep", 0, 50, false],
  ];
  const sh = H / strips.length;
  const x = (t) => L + (W - L - 4) * (1 - (now - t) / HIST_MS);
  const colour = { phase: "#bc8cff", left: "#58a6ff", right: "#3fb950" };
  strips.forEach(([label, key, lo, hi, zero], k) => {
    const y0 = k * sh + 4, h = sh - 10;
    const y = (v) => y0 + h * (hi - Math.max(lo, Math.min(hi, v))) / (hi - lo);
    g.fillStyle = "#8892a0"; g.font = "11px system-ui"; g.textAlign = "left";
    g.fillText(label, 4, y0 + 12); g.fillText(hi, 4, y0 + 26); g.fillText(lo, 4, y0 + h);
    g.strokeStyle = "#1f252e"; g.strokeRect(L, y0, W - L - 4, h);
    if (zero) { g.strokeStyle = "#2a313c"; g.beginPath(); g.moveTo(L, y(0)); g.lineTo(W - 4, y(0)); g.stroke(); }
    let prev = null;
    g.lineWidth = 1.5;
    for (const p of hist) {
      if (prev && prev.mode === p.mode && p.t - prev.t < 500) {
        g.strokeStyle = colour[p.mode] || "#888";
        g.beginPath(); g.moveTo(x(prev.t), y(prev[key])); g.lineTo(x(p.t), y(p[key])); g.stroke();
      }
      prev = p;
    }
    const last = hist[hist.length - 1];
    g.fillStyle = "#d7dde5"; g.textAlign = "right"; if (now - last.t < 1000) g.fillText(fmt(last[key], key === "sep" ? 1 : 2), W - 8, y0 + 12);
  });
}

// ---- simulator ----
const SIM = [
  ["l4ErrDeg", "L4 error (pilot °)", -30, 30, 0.1],
  ["networkDeg", "Network (° per side)", 35, 60, 0.1],
  ["levelDB", "Subcarrier level dB", -3, 3, 0.01],
  ["delayUs", "L−R group delay µs", 0, 30, 0.1],
  ["leakDB", "38 kHz leak dB", -80, -10, 1],
  ["pilotDev", "Pilot dev Hz", 0, 15000, 100],
  ["toneHz", "Tone Hz", 100, 15000, 0.1],
  ["harmonicPct", "Tone 2nd harmonic %", 0, 5, 0.1],
  ["noiseDB", "Noise dB", -100, -20, 1],
];

function renderSim(p) {
  $("simPanel").classList.toggle("hide", !p);
  if (!p) return;
  if (!simBuilt) {
    $("simSliders").innerHTML = SIM.map(([k, label, lo, hi, st]) =>
      `<label><span>${label}</span><b id="sv_${k}"></b><input type="range" data-k="${k}" min="${lo}" max="${hi}" step="${st}"></label>`).join("");
    document.querySelectorAll("#simSliders input").forEach(inp => {
      inp.addEventListener("input", () => {
        const cur = Object.assign({}, snap.sim, { [inp.dataset.k]: parseFloat(inp.value) });
        snap.sim = cur;
        post({ sim: cur });
      });
    });
    document.querySelectorAll("#simPanel button[data-mode]").forEach(b =>
      b.addEventListener("click", () => { snap.sim = Object.assign({}, snap.sim, { mode: b.dataset.mode }); post({ sim: snap.sim }); }));
    simBuilt = true;
  }
  for (const [k, , , , st] of SIM) {
    const inp = document.querySelector(`#simSliders input[data-k="${k}"]`);
    if (document.activeElement !== inp) inp.value = p[k];
    const dec = st >= 1 ? 0 : Math.round(-Math.log10(st));
    $("sv_" + k).textContent = Number(p[k]).toFixed(dec);
  }
  document.querySelectorAll("#simPanel button[data-mode]").forEach(b => b.classList.toggle("on", b.dataset.mode === p.mode));
}

// ---- controls ----
$("avg").addEventListener("change", e => post({ avgTau: parseFloat(e.target.value) }));
$("avg").addEventListener("input", e => $("avgVal").textContent = parseFloat(e.target.value).toFixed(1) + " s");
$("ppm").addEventListener("change", e => post({ ppm: parseFloat(e.target.value) }));
$("freq").addEventListener("change", e => post({ freqMHz: parseFloat(e.target.value) }));
$("gain").addEventListener("change", e => e.target.value === "auto" ? post({ autoGain: true }) : post({ autoGain: false, gainDB: parseFloat(e.target.value) }));
$("reacq").addEventListener("click", () => post({ reacquire: true }));
["tb", "vs", "quiet"].forEach(id => $(id).addEventListener("change", schedule));
$("hold").addEventListener("click", () => { held = held ? null : trace; $("hold").classList.toggle("on", !!held); schedule(); });
$("resetBench").addEventListener("click", () => post({ resetBench: true }));

connect();
