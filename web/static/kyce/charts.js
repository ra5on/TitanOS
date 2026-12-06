// Small charts without a library: lines and bars as SVG, a dashed forecast, hour ticks and the
// theme's colours. Used for the battery (shown at once) and as tiles that open a larger chart.
"use strict";
const SVG = "http://www.w3.org/2000/svg";
function svgEl(tag, attrs = {}, ...kids) {
  const e = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  e.append(...kids);
  return e;
}
// German numbers on axes and in facts: comma, a real minus sign, at most one decimal.
const chartNum = (v) => (v < 0 ? "−" : "") + Math.abs(Math.round(v * 10) / 10).toLocaleString("de-DE");
// Axis steps of 1, 2 or 5 (25 from 10 up): 3 to 5 intervals, as little empty space as possible.
function niceAxis(lo, hi) {
  if (hi - lo < 1e-9) (hi += 1), (lo -= 1);
  const mag = 10 ** Math.floor(Math.log10((hi - lo) / 4));
  let best = null;
  for (const m of [0.1, 0.2, 0.5, 1, 2, 2.5, 5, 10, 20, 50]) {
    if (m === 2.5 && mag < 10) continue;
    const step = m * mag,
      a = Math.floor(lo / step + 1e-9) * step,
      b = Math.ceil(hi / step - 1e-9) * step,
      n = Math.round((b - a) / step);
    if (n < 3 || n > 5) continue;
    const score = (b - a - (hi - lo)) / (b - a) + Math.abs(n - 4) * 0.05;
    if (!best || score < best.score) best = { lo: a, hi: b, step, n, score };
  }
  return best || { lo, hi, step: (hi - lo) / 4, n: 4 };
}
// Temperatures are warm orange, bars (rain) blue, everything else in order of the series.
const seriesColor = (s, i) => s.color ?? (/°C/.test(s.unit || "") ? "t" : s.bars ? "b" : i);

// series: [{name, unit, points:[[t, v]...], dashed, bars, axis:"right", color}]; opts: {w, h, min, max, mini}
function lineChart(series, opts = {}) {
  const mini = !!opts.mini,
    left = series.filter((s) => s.axis !== "right"),
    right = series.filter((s) => s.axis === "right"),
    units = !mini && (left[0]?.unit || right[0]?.unit);
  const w = opts.w || 340,
    h = opts.h || (mini ? 46 : 222),
    padL = mini ? 2 : 40,
    padR = mini ? 2 : right.length ? 40 : 12,
    padT = mini ? 4 : units ? 38 : 14,
    padB = mini ? 4 : 28;
  const all = series.flatMap((s) => s.points);
  if (!all.length) return make("div", "chart-empty", "Noch keine Messwerte");
  const t0 = Math.min(...all.map((p) => p[0])),
    t1 = Math.max(...all.map((p) => p[0])) || t0 + 1;
  const extent = (list, s) => {
    const vals = list.map((p) => p[1]);
    return [s?.min ?? Math.min(...vals), s?.max ?? Math.max(...vals)];
  };
  // Left axis: round steps; a fixed range (battery 0–100) keeps its ends.
  const axisL = niceAxis(...(opts.min !== undefined ? [opts.min, opts.max] : extent((left.length ? left : right).flatMap((s) => s.points), left[0])));
  const rangeL = [axisL.lo, axisL.hi];
  let rangeR = rangeL,
    ticksR = [];
  if (right.length) {
    const [lo, hi] = extent(right.flatMap((s) => s.points), right[0]),
      even = (hi - lo) / axisL.n;
    // Right values on the same grid lines when that gives round numbers (0–100 in 4 or 5 steps).
    if (right[0].min !== undefined && [5, 10, 20, 25, 50].includes(even)) {
      rangeR = [lo, hi];
      for (let i = 0; i <= axisL.n; i++) ticksR.push(lo + even * i);
    } else {
      const ax = niceAxis(lo, hi);
      rangeR = [ax.lo, ax.hi];
      for (let i = 0; i <= ax.n; i++) ticksR.push(ax.lo + ax.step * i);
    }
  }
  const plotW = w - padL - padR;
  const x = (t) => padL + ((t - t0) / (t1 - t0 || 1)) * plotW;
  const y = (v, r) => padT + (1 - (v - r[0]) / (r[1] - r[0] || 1)) * (h - padT - padB);
  const svg = svgEl("svg", { viewBox: `0 0 ${w} ${h}`, class: "chart" + (mini ? " mini" : ""), role: "img" });
  svg.setAttribute("aria-label", series.map((s) => s.name + (s.unit ? " in " + s.unit : "")).join(", "));
  if (!mini) {
    // Grid with round values on the left (and right), units above the axes, hours below.
    for (let i = 0; i <= axisL.n; i++) {
      const v = axisL.lo + axisL.step * i,
        yy = y(v, rangeL);
      svg.append(svgEl("line", { x1: padL, x2: w - padR, y1: yy, y2: yy, class: "ch-grid" + (i ? "" : " ch-base") }));
      svg.append(svgEl("text", { x: padL - 7, y: yy + 4.5, class: "ch-tick", "text-anchor": "end" }, chartNum(v)));
    }
    for (const v of ticksR) svg.append(svgEl("text", { x: w - padR + 7, y: y(v, rangeR) + 4.5, class: "ch-tick" }, chartNum(v)));
    if (left[0]?.unit) svg.append(svgEl("text", { x: padL - 7, y: padT - 18, class: "ch-tick ch-unit", "text-anchor": "end" }, left[0].unit));
    if (right[0]?.unit) svg.append(svgEl("text", { x: w - padR + 7, y: padT - 18, class: "ch-tick ch-unit" }, right[0].unit));
    // Hour ticks on full local hours ("6 Uhr"), as many as fit without touching; days over 30 h.
    const span = t1 - t0;
    if (span > 36e5 * 30) {
      const d = new Date(t0);
      d.setHours(12, 0, 0, 0);
      for (let t = d.getTime(); t <= t1; t += 864e5)
        if (t >= t0) svg.append(svgEl("text", { x: x(t), y: h - 7, class: "ch-tick", "text-anchor": "middle" }, new Date(t).toLocaleDateString("de-DE", { weekday: "short" })));
    } else {
      const hours = [1, 2, 3, 4, 6, 12].find((s) => ((s * 36e5) / (span || 1)) * plotW >= 58) || 24,
        d = new Date(t0);
      d.setHours(0, 0, 0, 0);
      for (let t = d.getTime(); t <= t1; t += hours * 36e5) {
        const xx = x(t);
        // Not under the axis numbers in the corners.
        if (t < t0 || xx < padL + 18 || xx > w - padR - 18) continue;
        svg.append(svgEl("line", { x1: xx, x2: xx, y1: h - padB, y2: h - padB + 4, class: "ch-grid" }));
        svg.append(svgEl("text", { x: xx, y: h - 7, class: "ch-tick", "text-anchor": "middle" }, new Date(t).getHours() + " Uhr"));
      }
    }
  }
  // Bars first, so lines and the last-value dot stay on top.
  const order = series.map((s, i) => [s, i]).sort((a, b) => !!b[0].bars - !!a[0].bars);
  for (const [s, i] of order) {
    const r = s.axis === "right" ? rangeR : rangeL,
      cls = "ch-s s" + seriesColor(s, i) + (s.dashed ? " ch-dashed" : "");
    if (s.bars) {
      const bw = Math.max(2, (plotW / Math.max(1, s.points.length)) * (mini ? 0.55 : 0.62)),
        base = y(r[0], r);
      for (const [t, v] of s.points) {
        if (!(v > r[0])) continue;
        // Low values stay visible as a short bar instead of a hairline.
        const top = Math.min(y(v, r), base - (mini ? 1.5 : 3));
        svg.append(svgEl("rect", { x: x(t) - bw / 2, y: top, width: bw, height: base - top, rx: Math.min(2, bw / 3), class: cls + " ch-bar" }));
      }
      continue;
    }
    const d = s.points.map((p, k) => (k ? "L" : "M") + x(p[0]).toFixed(1) + " " + y(p[1], r).toFixed(1)).join(" ");
    if (!s.dashed && !mini && s.points.length > 1) {
      const last = s.points[s.points.length - 1],
        first = s.points[0];
      svg.append(svgEl("path", { d: d + ` L${x(last[0]).toFixed(1)} ${y(r[0], r)} L${x(first[0]).toFixed(1)} ${y(r[0], r)} Z`, class: cls + " ch-area" }));
    }
    svg.append(svgEl("path", { d, class: cls + " ch-line" }));
    if (!s.dashed && s.points.length && !mini) {
      const [t, v] = s.points[s.points.length - 1];
      svg.append(svgEl("circle", { cx: x(t), cy: y(v, r), r: 4, class: cls + " ch-dot" }));
    }
  }
  return svg;
}

function legend(series) {
  const box = make("div", "chart-legend");
  series.forEach((s, i) => {
    const key = make("span", "key s" + seriesColor(s, i) + (s.dashed ? " ch-dashed" : "") + (s.bars ? " bars" : ""));
    box.append(make("span", "", key, s.name + (s.unit ? " (" + s.unit + ")" : "")));
  });
  return box;
}
// Label left (muted), value right (text colour): the numbers behind a chart in words.
function chartFacts(rows) {
  const box = make("div", "chart-facts");
  for (const [label, value] of rows) if (value) box.append(make("span", "", label), make("b", "", value));
  return box.children.length ? box : null;
}
function seriesFacts(series) {
  return series
    .filter((s) => !s.dashed && s.points.length)
    .map((s) => {
      const vals = s.points.map((p) => p[1]),
        lo = Math.min(...vals),
        hi = Math.max(...vals),
        u = s.unit ? " " + s.unit : "";
      return [s.name, s.bars ? (hi > 0 ? "bis " + chartNum(hi) + u : "keine") : lo === hi ? chartNum(lo) + u : chartNum(lo) + " bis " + chartNum(hi) + u];
    });
}

// A tile under an answer: title and a small curve; a tap opens the large chart.
function chartTile(c) {
  const tile = btn("", () => {
    sheet(c.title);
    C.append(make("div", "chart-wrap", lineChart(c.series)), legend(c.series));
    const f = chartFacts(seriesFacts(c.series));
    if (f) C.append(f);
    if (c.note) C.append(sub(c.note));
  }, "chart-tile");
  tile.append(make("div", "grow", make("b", "", c.title), make("small", "", "Antippen für das Diagramm")), lineChart(c.series.slice(0, 1), { mini: true, w: 120, h: 40 }));
  return tile;
}

// Battery: shown at once in the chat, with history, forecast and the numbers.
function batteryCard() {
  const card = make("div", "battery-card");
  card.append(make("small", "", "Akku wird geladen …"));
  api("battery")
    .then((b) => {
      const n = b.now,
        series = [{ name: "Verlauf", unit: "%", points: b.points.length ? b.points : [[n.time, n.level]] }];
      if (b.forecast?.length > 1) series.push({ name: n.charging ? "Bis voll" : "Prognose", points: b.forecast, dashed: true, color: 1 });
      const head = make(
        "div",
        "battery-head",
        make("b", "battery-level", n.level + " %"),
        make("span", "", n.charging ? "Wird geladen" + (n.plugged ? " · " + n.plugged : "") : "Akkubetrieb"),
      );
      card.replaceChildren(
        head,
        make("div", "chart-wrap", lineChart(series, { min: 0, max: 100 })),
        legend(series),
        b.text ? make("p", "card-text", b.text) : "",
        chartFacts([["Temperatur", n.temp ? chartNum(n.temp) + " °C" : ""]]) || "",
      );
    })
    .catch(() => card.replaceChildren(sub("Akkudaten nicht lesbar.")));
  return card;
}
