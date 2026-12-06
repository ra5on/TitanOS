"use strict";
// The live figure: scenes, eyes, morphing and the animation loop. Shapes and colours: motion-shapes.js.
const Motion = (() => {
  const { clamp, s, sin, mix, grain, curves, rgb, hexval, custom, upright, small, names } =
    MotionShapes;
  function mount(cv) {
    const g = cv.getContext("2d"),
      cfg = { size: 100, grain: true, gradient: false },
      reduced = { matches: false };
    let shade,
      ink,
      bubble,
      night = false,
      idx = 0,
      seq = false,
      stop = false,
      t = 0,
      clk = 0,
      last = 0,
      raf = 0,
      idleTimer = 0,
      calm = false;
    let u = [1, 0, 0, 0, 0, 0, 0, 0, 0],
      from = u.slice(),
      pos = [0, 0],
      goal = [0, 0],
      watch = false,
      parts = [0, 0],
      spring = 0;

    let agents = Array.from({ length: 3 }, () => ({
        model: 0,
        color: "#544cf2",
        col: 3,
      })),
      edit = 0,
      outcome = "",
      shapes = agents.map((v) => curves[v.model]),
      prev = shapes.slice(),
      morph = 1,
      level = 0,
      volume = 0,
      active = 0;
    const tones = agents.map((a) => custom(a.color)),
      paint = (i) => tones[i];
    function dot(x, y, r, c, ry = r) {
      g.fillStyle = c;
      g.beginPath();
      g.ellipse(x, y, r, ry, 0, 0, 7);
      g.fill();
    }
    function mark(d, color, line, width = 1) {
      let a = new Path2D(d);
      if (color) {
        g.fillStyle = color;
        g.fill(a);
      }
      if (line) {
        g.strokeStyle = line;
        g.lineWidth = width;
        g.stroke(a);
      }
    }

    function blend(v) {
      morph = Math.min(1, v);
      shapes = agents.map((a, j) => {
        const end = curves[a.model];
        return morph === 1 || end === prev[j]
          ? end
          : end.map(([x, y], k) => [
              mix(prev[j][k][0], x, s(morph)),
              mix(prev[j][k][1], y, s(morph)),
            ]);
      });
    }
    // Reuse the outline at sub-pixel increments once a shape has settled.
    const outlines = new WeakMap();
    function silhouette(bend, who, raw) {
      let cache;
      if (!raw && morph === 1) {
        const stable = shapes[who];
        cache = outlines.get(stable);
        if (!cache) {
          cache = new Map();
          outlines.set(stable, cache);
        }
        bend = Math.round(bend * 5) / 5;
        if (cache.has(bend)) return cache.get(bend);
      }
      const curve = raw || shapes[who],
        a = new Path2D();
      curve.forEach(([x, y], j) => {
        const dy = (sin(x / 26) * bend * y) / 44;
        if (j) a.lineTo(x, y + dy);
        else a.moveTo(x, y + dy);
      });
      a.closePath();
      if (cache) {
        if (cache.size > 144) cache.clear();
        cache.set(bend, a);
      }
      return a;
    }

    const blink = (x) =>
      Math.max(
        ...[0.55, 2.4, 4.62, 5.08, 8.27].map((a) =>
          s(1 - Math.abs(a - x) / (x < a ? 0.127 : 0.218)),
        ),
      );
    function form(who, tone, bend, lookX, lookY, lid, rest, happy, eyes = 1) {
      const shape = silhouette(bend, who),
        grad = g.createLinearGradient(-12, -47, 9, 49);
      grad.addColorStop(0, tone[0]);
      grad.addColorStop(0.64, tone[1]);
      grad.addColorStop(1, tone[2]);
      g.fillStyle = cfg.gradient ? upright(g, tone) : cfg.grain ? grad : tone[1];
      g.fill(shape);
      if (agents[who].col === 3) {
        g.save();
        g.globalAlpha *= 0.22;
        g.lineWidth = 1.5;
        g.strokeStyle = ink;
        g.stroke(shape);
        g.restore();
      }
      g.save();
      g.clip(shape);
      if (cfg.grain) g.drawImage(grain, -65, -64, 130, 128);
      g.globalAlpha = eyes;
      for (const side of [-1, 1]) {
        const tight = [1, 4, 8].includes(agents[who].model) || morph < 1;
        const x =
            lookX * (tight ? 0.48 : 0.83) +
            side * (11.7 - Math.abs(lookX) * 0.065),
          y = lookY * (tight ? 0.45 : 0.78),
          curve = Math.max(rest, happy);
        g.save();
        g.translate(x, y);
        g.rotate(-lookX * 0.007);
        if (curve > 0.5)
          mark(
            "M-5 0 Q0 " + 7 * (rest - happy) * s((curve - 0.5) * 2) + " 5 0",
            null,
            tone[3],
            3.35,
          );
        else {
          let h = 1.65 + 8.5 * (1 - lid) * (1 - s(curve * 2)),
            w = 5.15 + 0.65 * lid;
          g.beginPath();
          g.roundRect(-w, -h, 2 * w, 2 * h, Math.min(w, h));
          g.fillStyle = tone[3];
          g.fill();
        }
        g.restore();
      }
      g.restore();
    }
    function computer(a, tap, key) {
      let appear = s(a / 0.57),
        flap = s((a - 0.3) / 0.7),
        angle = flap * 1.78;
      g.save();
      g.translate(14 - 43 * (1 - appear), 36 - 11 * (1 - appear));
      g.scale(appear, appear);
      const base = "M-37 3 L6 -14 L65 -5 L22 12 Z";
      g.save();
      g.translate(0, 3);
      mark(base, "#7a859b", "#7a859b", 4);
      g.restore();
      mark(base, "#d8dfed", "#d8dfed", 3.5);
      const enter = s((a - 0.7) / 0.3),
        motion = reduced.matches ? 0 : 1;
      const pucks = [0, 1].map((i) => {
        let beat = key * 0.5 + i * 0.5,
          r = 0.86 + 0.74 * Math.cos(beat * 2.31),
          c = 1 + 4 * i + 0.7 * sin(beat * 1.74 + i);
        return { r, c, lift: (0.5 - 0.5 * Math.cos(beat * 6.283)) * motion };
      });
      for (let r = 0; r < 4; r++)
        for (let c = 0; c < 7; c++) {
          const on =
            enter > 0.99 &&
            pucks.some(
              (k) =>
                k.lift < 0.17 && Math.round(k.c) === c && Math.round(k.r) === r,
            );
          let x = -15 + 7 * r + 5 * c,
            y = 3 + 1.06 * r - 1.98 * c;
          mark(
            "M" + x + " " + y + "l5 .76 4.2 -1.66 -5 -.76 Z",
            on ? shade[1] : "#808ca8",
            on ? shade[1] : null,
            1.2,
          );
        }
      if (enter > 0)
        for (let i = 1; i >= 0; i--) {
          let { r, c, lift } = pucks[i],
            x = -10.4 + 7 * r + 5 * c - 21 * (1 - enter),
            y = 2.55 + 1.06 * r - 1.98 * c - 16 * (1 - enter);
          let h = (7 + lift) * enter,
            b = y - h - 12 * lift * enter;
          g.globalAlpha = 0.25 - 0.1 * lift;
          dot(x, y, 8 * enter, "#162039", 2 * enter);
          g.globalAlpha = 1;
          const fill = g.createLinearGradient(x, b - h, x, b + h);
          fill.addColorStop(0, shade[0]);
          fill.addColorStop(1, shade[2]);
          dot(x, b, (8.3 - 0.6 * lift) * enter, fill, h);
          g.strokeStyle = bubble;
          g.lineWidth = 1.1;
          g.stroke();
        }
      const dx = -59 * Math.cos(angle),
        dy = -9 * Math.cos(angle) - 45 * sin(angle);
      const lid = "M22 12 L65 -5 l" + dx + " " + dy + " l-43 17Z";
      mark(lid, "#737d92", "#737d92", 5);
      g.translate(1.5, 0);
      mark(lid, "#b6c2dc", "#b6c2dc", 3.7);
      g.translate(43.5 + dx * 0.5, 3.5 + dy * 0.5);
      g.transform(0.078, -0.03, -0.01, 0.08 * flap + 0.022, 0, 0);
      g.fillStyle = "#f2f5ff";
      g.fill(silhouette(0, 0));
      g.restore();
    }
    function draw() {
      const [idle, hear, think, team, search, write, waiting, done, sleep] = u,
        move = reduced.matches ? 0 : 1,
        v = reduced.matches ? 0 : clk;
      const z = Math.min(cv.height / 168, cv.width / 263);
      g.setTransform(1, 0, 0, 1, 0, 0);
      g.clearRect(0, 0, cv.width, cv.height);
      g.setTransform(z, 0, 0, z, cv.width * 0.5, cv.height * 0.535);
      g.lineCap = g.lineJoin = "round";
      const energy =
        hear * move * Math.max(0.08, volume) * (0.82 + 0.18 * sin(v * 9.4));
      const key = v * 5.7 + 0.48 * sin(v * 4),
        tap =
          write *
          s((write - 0.85) / 0.15) *
          move *
          (0.5 - 0.5 * Math.cos(key * 6.283));
      const together = Math.max(...parts),
        wave = move * sin(v * 2.76);
      const scan = watch
        ? pos[0]
        : pos[0] +
          move *
            (6 * s((t - 0.22) / 0.28) -
              10 * s((t - 1.14) / 0.29) +
              4 * s((t - 1.73) / 0.22));
      const gather =
        0 * s((t - 4.55) / 0.19) * (1 - s((t - 5.2) / 0.24)) * move;
      const compare = -Math.cos(v * 3.26),
        fx =
          search * 16 * compare +
          (idle + hear + waiting) * scan +
          12.8 * think +
          16 * write +
          team * 10 * (parts[1] - parts[0] + 0.64 * together * sin(v * 4)) +
          3 * sleep;
      const fy =
        waiting * 7 +
        search * 5 * sin(v * 7) +
        pos[1] * (idle + hear) -
        9 * think +
        9 * write +
        2.3 * tap +
        3 * sleep;
      const dx = -15 * think - 24 * write,
        dy = 4 * think - 5 * write + 9 * sleep;
      if (think > 0.003) {
        g.save();
        // In the small header figure the bubble sits further out so it never touches the head.
        // The header figure reaches above the visible bar, so there the bubble sits beside the
        // head instead of above it.
        const tight = cv.clientHeight <= 110;
        g.translate(tight ? 46 : 24, tight ? 8 : -22);
        g.scale(think * (tight ? 0.82 : 1), think * (tight ? 0.82 : 1));
        dot(6, -4, 3, bubble);
        dot(14, -13, 4.7, bubble);
        g.beginPath();
        g.roundRect(11, -54, 62, 33, 16.5);
        g.fillStyle = bubble;
        g.fill();
        for (let i = 0; i < 3; i++)
          dot(
            29 + i * 13,
            -37 - 3.3 * move * Math.max(0, sin(v * 5.9 - i)),
            3,
            ink,
          );
        g.restore();
      }
      parts.forEach((a, j) => {
        if (a < 0.003) return;
        const f = 2 * j - 1,
          X = f * 90 * a,
          Y = -18 * sin(a * Math.PI) + 2 * wave * f;
        let fade = s((a - 0.4) / 0.55),
          tone = paint(j + 1);
        if (a < 0.86) {
          const thick = 18 * (1 - s((a - 0.39) / 0.47));
          mark(
            "M" +
              f * 20 +
              " 0 Q" +
              X * 0.65 +
              " " +
              Y * 0.8 +
              " " +
              X +
              " " +
              Y,
            null,
            shade[1],
            Math.max(0.1, thick),
          );
        }
        g.save();
        g.translate(X, Y);
        g.rotate(f * (0.12 + 0.02 * wave));
        const size = edit === j + 1 ? 0.64 : 0.55;
        g.scale(size, size);
        form(j + 1, shade, 0, 0, 0, 0, 0, 0, 0);
        g.globalAlpha = fade;
        form(
          j + 1,
          tone,
          0,
          -f * (8 + 3 * sin(v * 5) * move),
          0,
          blink(t - 0.18 * j) * move,
          0,
          idx === 3 ? 0 : 0.98,
          fade,
        );
        g.restore();
      });
      if (write > 0.003 && write < 0.3) computer(write, tap, key);
      const small =
        1 - 0.23 * together - 0.17 * write - 0.16 * search - 0.06 * hear;
      const bend =
        4.5 * think -
        3 * write +
        Math.min(7, 13 * energy) * sin(v * 9) +
        2 * wave +
        0.12 * fx +
        tap * (Math.floor(key) % 2 ? 2.3 : -2.3);
      const pulse =
        move * spring +
        0.016 * (idle + done + waiting) * move * (calm ? 0 : 1) * sin(v * 1.7) +
        0.012 * wave +
        0.1 * energy -
        0.023 * tap -
        0.177 * sleep +
        0.035 * sleep * wave;
      g.save();
      // Breathing bob in calm scenes, a small happy hop now and then after "Fertig", and an
      // impatient little rock while an approval is open.
      const life = calm ? 0 : move,
        hop = done * life * -7 * Math.pow(Math.max(0, sin(v * 1.55)), 10),
        rock = waiting * life * 1.6 * sin(v * 4.2);
      g.translate(dx + rock, dy + 0.8 * tap + 1.8 * (idle + done) * life * sin(v * 1.25) + hop);
      g.rotate(
        0.004 * fx -
          0.25 * think +
          0.105 * write +
          0.09 * sleep +
          0.13 * waiting -
          0.11 * hear,
      );
      g.scale(small * (1 - 0.48 * pulse), small * (1 + pulse));
      form(
        0,
        shade,
        bend,
        fx,
        fy,
        blink(t % 10) * move,
        sleep,
        Math.max(gather, done * (outcome === "Entwurf verworfen" ? 0 : 0.99)),
      );
      g.restore();
      if (write >= 0.3) computer(write, tap, key);
      if (search > 0.006)
        for (let j of [-1, 1]) {
          const focus = 0.5 + j * 0.5 * compare,
            sc = search * (0.83 + 0.17 * focus);
          g.save();
          g.translate(j * (22 + 63 * search), 9 - 14 * focus);
          g.scale(sc, sc);
          g.rotate(0.09 * j);
          g.fillStyle = bubble;
          g.beginPath();
          g.roundRect(-24, -32, 48, 64, 9);
          g.fill();
          g.globalAlpha = 0.38;
          mark("M-14 -20h20", null, ink, 3.4);
          for (let row = 0; row < 4; row++) {
            const y = -8 + 9 * row,
              active = row === Math.floor(((v * 0.975 + 0.1) % 1) * 4);
            g.globalAlpha = active ? 0.98 : 0.24;
            mark(
              "M-14 " + y + "h" + [28, 22, 27, 16][row],
              null,
              active ? shade[1] : ink,
              active ? 4 : 2.8,
            );
          }
          g.restore();
        }
      if (hear > 0.005)
        for (const f of [-1, 1]) {
          for (let j = 0; j < 3; j++) {
            g.save();
            g.globalAlpha = hear * [0.17, 0.42, 1][j];
            g.beginPath();
            for (let i = 0; i <= 70; i++) {
              let k = i / 70,
                ph = k * 10.2 + v * 9.2 + j * 1.25 + f * 0.4;
              let x = f * (57 + 68 * k),
                y =
                  sin(Math.PI * k) ** 1.7 *
                  (8 + 34 * energy) *
                  (0.74 * sin(ph) + 0.29 * sin(ph * 1.68 + j * 2)) *
                  hear;
              if (i) g.lineTo(x, y);
              else g.moveTo(x, y);
            }
            g.lineWidth = j === 2 ? 2.9 : 1.8;
            g.strokeStyle =
              agents[0].col === 3
                ? hexval(rgb(shade[1]).map((c) => mix(c, night ? 255 : 0, 0.3)))
                : shade[night ? 0 : 1];
            g.stroke();
            g.restore();
          }
        }
      if (sleep > 0.01)
        for (let i = 0; i < 3; i++) {
          const phase = ((reduced.matches ? 0 : t) * 0.355 + i / 3 + 0.14) % 1;
          const scale = sleep * (0.48 + 0.75 * phase),
            a = phase * Math.PI;
          g.save();
          g.globalAlpha = s(phase / 0.16) * s((1 - phase) / 0.22) * sleep;
          g.translate(43 + 52 * phase + 4 * sin(a * 2), -22 - 51 * phase);
          g.rotate(0.21 * Math.cos(a * 2));
          g.scale(scale, scale);
          mark("M-6 -6 h12 l-12 12 h12", null, ink, 2.7);
          g.restore();
        }
      if (waiting > 0.003) {
        // Approval pending: a speech bubble with a bobbing question mark, drawn after the figure
        // and beside the head (where the think bubble sits) so nothing covers it.
        const tight = cv.clientHeight <= 110,
          k = waiting * (tight ? 0.82 : 1),
          beat = (v * 0.62) % 1;
        g.save();
        g.translate((tight ? 46 : 24) + rock, tight ? 8 : -22);
        g.scale(k, k);
        dot(6, -4, 3, bubble);
        dot(14, -13, 4.7, bubble);
        if (move) {
          g.globalAlpha = 0.45 * (1 - beat) * waiting;
          g.beginPath();
          g.arc(36, -38, 19 + 11 * beat, 0, 6.283);
          g.strokeStyle = bubble;
          g.lineWidth = 2.2;
          g.stroke();
          g.globalAlpha = 1;
        }
        dot(36, -38, 19, bubble);
        g.translate(36, -38 - 3 * move * Math.abs(sin(v * 3.1)));
        g.rotate(0.16 * move * sin(v * 2.2));
        g.fillStyle = ink;
        g.font = "800 24px system-ui, sans-serif";
        g.textAlign = "center";
        g.textBaseline = "middle";
        g.fillText("?", 0, 1.5);
        g.restore();
      }
    }

    function wake() {
      if (!raf && cv.isConnected && !document.hidden)
        raf = requestAnimationFrame(update);
    }
    function update(now) {
      raf = 0;
      if (idleTimer) clearTimeout(idleTimer);
      idleTimer = 0;
      if (
        !cv.isConnected ||
        document.hidden ||
        !cv.clientHeight ||
        (cv.id === "avatar" && document.querySelector("dialog[open]"))
      ) {
        last = 0;
        return;
      }
      const dt = last ? clamp((now - last) / 1000, 0, 0.06) : 1 / 60;
      last = now;
      t += dt;
      clk += dt;
      const rm = reduced.matches,
        e = rm ? 1 : s(t / (idx === 5 || from[5] > 0.9 ? 0.84 : 0.5)),
        d = rm ? 1 : 1 - Math.exp(-14 * dt);
      u = from.map((v, i) => mix(v, +(idx === i), e));
      spring = rm ? 0 : 0.067 * Math.exp(-4 * t) * sin(14 * t);
      volume = mix(volume, level, d);
      // Idle: the eyes drift slowly around instead of freezing.
      if (idx === 0 && !watch && !rm && !calm)
        goal = [
          7 * sin(clk * 0.31) + 4 * sin(clk * 0.83 + 1.3),
          3.5 * sin(clk * 0.47 + 0.6),
        ];
      for (let j = 0; j < 2; j++) {
        pos[j] = mix(pos[j], goal[j], idx === 0 && !watch && !rm ? 1 - Math.exp(-3 * dt) : d);
        const dest =
          idx === 3 && j < active
            ? rm
              ? 1
              : s((t - 0.12 - 0.33 * j) / 0.71)
            : 0;
        parts[j] = mix(parts[j], dest, rm ? 1 : 1 - Math.exp(-8 * dt));
      }
      if (morph < 1) blend(rm ? 1 : morph + dt / 0.45);
      draw();
      if (
        !rm &&
        (t < 10 ||
          [1, 2, 3, 4, 5, 8].includes(idx) ||
          !calm ||
          morph < 1 ||
          pos.some((v, j) => Math.abs(v - goal[j]) > 0.02))
      ) {
        // Idle keeps living at about 30 fps on a timer instead of waking on every display
        // refresh (120 Hz on a Pixel); scenes with action run at full rate.
        // Calm scenes (idle, done, approval) keep living on a 33 ms timer.
        if (![1, 2, 3, 4, 5, 8].includes(idx) && t > 10 && !watch) {
          if (!idleTimer) idleTimer = setTimeout(() => ((idleTimer = 0), wake()), 33);
        } else wake();
      }
      else last = 0;
    }
    let key = "";
    function size() {
      if (!cv.clientHeight) return;
      const d = Math.min(2, window.devicePixelRatio || 1),
        w = Math.round(cv.clientWidth * d),
        h = Math.round(cv.clientHeight * d);
      if (cv.width !== w) cv.width = w;
      if (cv.height !== h) cv.height = h;
      bubble = getComputedStyle(cv).color;
      ink = getComputedStyle(document.body).color;
      night = document.body.classList.contains("night");
      shade = tones[0];
      draw();
      wake();
    }
    let lastConfig;
    function show(list, scene, prefs) {
      let code = JSON.stringify(list.map((a) => [a.color, a.shape]));
      const config = [
        code,
        scene,
        prefs.reduced,
        prefs.motion,
        prefs.grain,
        prefs.gradient,
        document.body.classList.contains("night"),
        matchMedia("(prefers-reduced-motion: reduce)").matches,
      ].join("|");
      if (config === lastConfig) return;
      lastConfig = config;
      active = list.length - 1;
      reduced.matches =
        prefs.reduced || matchMedia("(prefers-reduced-motion: reduce)").matches;
      calm = prefs.motion === "calm";
      cfg.grain = prefs.grain !== false;
      cfg.gradient = !!prefs.gradient;
      if (key !== code) {
        prev = shapes.slice();
        list.slice(0, 3).forEach((a, i) => {
          agents[i] = { model: a.shape, color: a.color, col: 3 };
          tones[i] = custom(a.color);
        });
        blend(key && !reduced.matches ? 0 : 1);
        key = code;
      }
      if (scene !== idx) {
        if (!watch) goal = [0, 0]; // Idle wander must not leave the eyes to one side.
        idx = scene;
        from = u.slice();
        last = t = 0;
      }
      size();
    }
    function aim(ev) {
      const r = cv.getBoundingClientRect();
      goal = [
        14 * clamp((ev.clientX - r.x - r.width / 2) / 62, -1, 1),
        10 * clamp((ev.clientY - r.y - r.height / 2) / 48, -1, 1),
      ];
      watch = true;
      wake();
    }
    cv.onpointermove = aim;
    cv.onpointerdown = (e) => {
      if (idx === 0) t = 0;
      aim(e);
    };
    cv.onpointerleave = cv.onpointercancel = () => {
      watch = false;
      goal = [0, 0];
      wake();
    };
    const observer = new ResizeObserver(size);
    observer.observe(cv);
    return {
      show,
      resume: wake,
      level: (v) => {
        level = v;
        wake();
      },
      destroy: () => {
        observer.disconnect();
        cancelAnimationFrame(raf);
      },
    };
  }
  return { small, mount, names };
})();
