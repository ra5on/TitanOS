"use strict";
// Figure shapes: outlines, colours, the grain texture and the small static figure (lists, pickers).
// The live, animated figure is in motion.js (Motion.mount), which takes these helpers.
const MotionShapes = (() => {
  const clamp = (x, l = 0, h = 1) => Math.max(l, Math.min(h, x)),
    s = (v) => {
      v = clamp(v);
      return v * v * (3 - 2 * v);
    },
    sin = Math.sin,
    mix = (a, b, t) => a + (b - a) * t;

  const grain = document.createElement("canvas");
  grain.width = grain.height = 256;
  const gc = grain.getContext("2d"),
    noise = gc.createImageData(256, 256);
  let seed = 427;
  for (let i = 0; i < noise.data.length; i += 4) {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
    const k = seed >>> 24;
    noise.data[i] = noise.data[i + 1] = noise.data[i + 2] = k > 127 ? 255 : 0;
    noise.data[i + 3] = Math.abs(k - 128) * 0.17;
  }
  gc.putImageData(noise, 0, 0);

  const names = [
    "Woge",
    "Funke",
    "Flamme",
    "Blüte",
    "Blitz",
    "Wolke",
    "Wirbel",
    "Fächer",
    "Komet",
    "Klee",
  ];
  const outlines = [
    "M-54 1 C-51 -12 -44 -34 -28 -37 C-11 -41 -9 -30 -1 -30 C8 -30 13 -45 32 -44 C57 -42 60 -22 54 -1 C51 12 44 34 28 37 C11 41 9 30 1 30 C-8 30 -13 45 -32 44 C-57 42 -60 22 -54 1Z",
    "M-55 0 C-55 -16 -28 -15 -21 -25 C-12 -35 -10 -54 3 -54 C17 -54 13 -30 26 -22 C40 -14 55 -13 55 0 C55 16 28 15 21 25 C12 35 10 54 -3 54 C-17 54 -13 30 -26 22 C-40 14 -55 13 -55 0Z",
    "M-46 0 C-45 -20 -35 -34 -27 -33 C-20 -32 -25 -23 -18 -24 C-7 -27 8 -38 5 -51 C4 -63 27 -50 33 -31 C41 -9 52 -12 45 16 C39 56 -49 60 -46 0Z",
    "",
    "M-49 1 Q-44 -8 3 -46 Q31 -66 24 -39 L20 -24 Q19 -21 31 -21 Q59 -21 49 -1 Q44 8 -3 46 Q-31 66 -24 39 L-20 24 Q-19 21 -31 21 Q-59 21 -49 1Z",
    "M-60 4 Q-58 -16 -39 -19 C-35 -39 -18 -46 -2 -36 C13 -52 37 -39 38 -20 C54 -17 64 -4 58 14 Q52 38 20 36 H-22 Q-62 36 -60 4Z",
    "M-51 3 C-51 -14 -36 -27 -20 -25 C-13 -51 23 -58 35 -44 Q43 -33 25 -26 C54 -21 63 15 48 32 Q38 42 29 26 C17 54 -26 53 -39 35 Q-45 24 -28 21 Q-51 20 -51 3Z",
    "M-54 3 C-65 -16 -50 -34 -35 -32 Q-20 -52 -5 -40 Q14 -54 28 -35 Q51 -38 55 -13 C62 6 35 30 17 40 Q0 52 -16 39 Q-40 23 -54 3Z",
    "M-56 4 C-63 -10 -33 -9 -31 -17 C-29 -24 -58 -27 -52 -36 Q-48 -40 -22 -37 C5 -34 50 -47 55 -2 C57 24 42 40 7 38 L-29 34 Q-43 32 -34 23 C-24 13 -52 16 -56 4Z",
    "M-34 0 C-66 -32 -30 -61 0 -34 C32 -66 61 -30 34 0 C66 32 30 61 0 34 C-32 66 -61 30 -34 0Z",
  ];
  const N = 128,
    curves = outlines.map((d, i) => {
      const line = document.createElementNS(
        "http://www.w3.org/2000/svg",
        "path",
      );
      if (d) line.setAttribute("d", d);
      const len = d ? line.getTotalLength() : 0;
      return Array.from({ length: N }, (_, j) => {
        if (i === 3) {
          const th = Math.PI + (Math.PI * 2 * j) / N,
            r = 44 + 5.7 * Math.cos(8 * th);
          return [r * Math.cos(th), r * sin(th)];
        }
        const a = line.getPointAtLength((j * len) / N);
        return [a.x, a.y];
      });
    });

  const rgb = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
  const hexval = (x) =>
    "#" + x.map((t) => Math.round(t).toString(16).padStart(2, "0")).join("");
  function custom(h) {
    const ch = rgb(h),
      lum = ch.reduce(
        (a, v, i) => a + [0.2126, 0.7152, 0.0722][i] * Math.pow(v / 255, 2.2),
        0,
      );
    return [
      hexval(ch.map((c) => mix(c, 255, 0.18))),
      h,
      hexval(ch.map((c) => mix(c, 0, 0.14))),
      lum > 0.165 ? "#141a26" : "#ffffff",
      // Optional vertical gradient (Darstellung → Farbverlauf): deeper at the feet, lighter on top.
      hexval(ch.map((c) => mix(c, 0, 0.46))),
      hexval(ch.map((c) => mix(c, 255, 0.44))),
    ];
  }

  function upright(c, tone) {
    const v = c.createLinearGradient(0, 50, 0, -48);
    v.addColorStop(0, tone[4]);
    v.addColorStop(0.5, tone[1]);
    v.addColorStop(1, tone[5]);
    return v;
  }
  function small(cv, agent, gradient = false) {
    const c = cv.getContext("2d"),
      shape = new Path2D(),
      tone = custom(agent.color);
    cv.width = cv.height = 128;
    c.setTransform(1, 0, 0, 1, 64, 64);
    curves[agent.shape].forEach(([x, y], i) =>
      i ? shape.lineTo(x, y) : shape.moveTo(x, y),
    );
    shape.closePath();
    c.fillStyle = gradient ? upright(c, tone) : tone[1];
    c.fill(shape);
    c.strokeStyle = "#80828c60";
    c.lineWidth = 2;
    c.stroke(shape);
    c.fillStyle = tone[3];
    for (const side of [-1, 1]) {
      c.beginPath();
      c.roundRect(side * 12 - 5, -10, 10, 20, 5);
      c.fill();
    }
  }
  return { clamp, s, sin, mix, grain, curves, rgb, hexval, custom, upright, small, names };
})();
