(() => {
  if (globalThis.__winuseKit) return;

  const MARK = "data-winuse";
  const IDLE_FADE_MS = 3000;
  const SVG = "http://www.w3.org/2000/svg";
  const HOP_MS = 90;
  const PLAIN_MS = 120;
  const SHRINK = 0.8;
  const SHRINK_MS = 20;
  const REST = 17;
  const NEEDLE_MAX = 100;
  const STRETCH = 6;
  const THIN = 0.55;
  const TAIL = 0.35;
  const SPEED_FULL = 6000;
  const DOT_R = 3.9;
  const LAND_FROM = 0.45;
  const HOLD_MS = 160;
  const REGROW_MS = 600;
  const UNROUND_MS = 90;
  const DAMPING = 0.43;
  const FREQ = 6.96;

  let host = null;
  let layer = null;
  let cursor = null;
  let arrow = null;
  let dot = null;
  let needle = null;
  let bar = null;
  let color = "#1a73e8";
  let pos = null;
  let fadeTimer = 0;
  let handedBack = false;
  let flight = 0;
  let hop = null;
  let landAt = -1;
  let ticking = false;

  function el(tag, cls, parent) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (parent) parent.appendChild(e);
    return e;
  }

  const STYLE = `
    .layer { position: fixed; inset: 0; pointer-events: none; overflow: hidden; font: 13px/1.4 system-ui, "Segoe UI", sans-serif; }
    @media print { .layer { display: none; } }
    .cursor { position: absolute; left: 0; top: 0; width: 1px; height: 1px; overflow: visible; opacity: 0; transition: opacity 240ms ease; will-change: transform;
              filter: drop-shadow(0.5px 1px 1.1px rgba(0,0,0,.32)); }
    .cursor.on { opacity: 1; }
    .cursor path, .cursor circle { fill: currentColor; stroke: #fff; stroke-width: 2.4px; paint-order: stroke; stroke-linejoin: round; }
    .ring { position: absolute; width: 56px; height: 56px; margin: -28px 0 0 -28px; box-sizing: border-box; border: 1.2px solid; border-radius: 50%;
            animation: ring 260ms cubic-bezier(.33,1,.68,1) forwards; }
    @keyframes ring { from { transform: scale(0.32); opacity: 0.55; } to { transform: scale(1); opacity: 0; } }
    .bar { position: absolute; top: 12px; left: 50%; transform: translateX(-50%); max-width: min(640px, calc(100vw - 24px)); display: flex; gap: 12px; align-items: center;
           padding: 10px 12px 10px 16px; border-radius: 10px; background: #202124; color: #fff; box-shadow: 0 6px 24px rgba(0,0,0,.3); pointer-events: auto; }
    .bar .text { flex: 1; min-width: 0; }
    .bar .why { opacity: .8; display: block; overflow-wrap: anywhere; }
    .bar button { all: unset; cursor: pointer; padding: 6px 12px; border-radius: 6px; color: #fff; font-weight: 600; white-space: nowrap; }
    .bar button:focus-visible { outline: 2px solid #fff; outline-offset: 2px; }
  `;

  function mount() {
    if (host && host.isConnected) return;
    if (!host) {
      host = document.createElement("winuse-overlay");
      host.setAttribute(MARK, "");
      host.setAttribute("aria-hidden", "true");
      host.style.cssText = "all: initial; position: fixed; inset: 0; pointer-events: none; z-index: 2147483647; display: block;";
      const root = host.attachShadow({ mode: "closed" });
      el("style", "", root).textContent = STYLE;
      layer = el("div", "layer", root);
      cursor = document.createElementNS(SVG, "svg");
      cursor.setAttribute("class", "cursor");
      layer.appendChild(cursor);
      needle = document.createElementNS(SVG, "path");
      arrow = document.createElementNS(SVG, "path");
      arrow.setAttribute("d", arrowPath());
      dot = document.createElementNS(SVG, "circle");
      dot.setAttribute("r", DOT_R);
      cursor.append(needle, arrow, dot);
      draw({ size: 1, round: 0, needle: 0 });
      paint();
    }
    (document.documentElement || document.body).appendChild(host);
  }

  const remountWhenRemoved = new MutationObserver(() => {
    if (host && !host.isConnected && (pos || bar)) mount();
  });
  if (document.documentElement) remountWhenRemoved.observe(document.documentElement, { childList: true });

  function paint() {
    if (cursor) cursor.style.color = color;
    if (bar) bar.querySelector("button").style.background = color;
  }

  function arrowPath() {
    const toward = (v, q, r) => {
      const l = Math.hypot(q.x - v.x, q.y - v.y);
      return { x: v.x + ((q.x - v.x) / l) * r, y: v.y + ((q.y - v.y) / l) * r };
    };
    const tip = { x: 0, y: 0 };
    const a = { x: 17, y: 6.5 };
    const b = { x: 6.5, y: 17 };
    const back = toward({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, tip, 5.2);
    const at = (q) => `${q.x.toFixed(2)} ${q.y.toFixed(2)}`;
    return `M${at(toward(tip, b, 2.2))}Q${at(tip)} ${at(toward(tip, a, 2.2))}L${at(toward(a, tip, 3.4))}` +
      `Q${at(a)} ${at(toward(a, back, 3.4))}Q${at(back)} ${at(toward(b, back, 3.4))}Q${at(b)} ${at(toward(b, tip, 3.4))}Z`;
  }

  function needlePath(len, width, angle) {
    const h = width / 2;
    const span = Math.max(len - h - TAIL, 0);
    const c = Math.cos(angle);
    const sn = Math.sin(angle);
    const at = (x, y) => `${(x * c - y * sn).toFixed(2)} ${(x * sn + y * c).toFixed(2)}`;
    return `M${at(0, -h)}L${at(-span, -TAIL)}A${TAIL} ${TAIL} 0 0 0 ${at(-span, TAIL)}L${at(0, h)}A${h} ${h} 0 0 0 ${at(0, -h)}Z`;
  }

  function draw(f) {
    const body = 1 - f.needle;
    arrow.style.transform = `scale(${f.size})`;
    arrow.style.opacity = body * (1 - f.round);
    dot.style.opacity = body * f.round;
    needle.style.opacity = f.needle;
    needle.setAttribute("d", f.needle > 0 ? needlePath(f.len, f.width, f.angle) : "");
  }

  function place(x, y) {
    cursor.style.transform = `translate(${x}px, ${y}px)`;
  }

  function wake() {
    cursor.classList.add("on");
    clearTimeout(fadeTimer);
    fadeTimer = setTimeout(() => cursor.classList.remove("on"), IDLE_FADE_MS);
  }

  const smooth = (t) => {
    t = Math.min(1, Math.max(0, t));
    return t * t * (3 - 2 * t);
  };
  const ease = (t) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);
  const easeRate = (t) => (t < 0.5 ? 12 * t * t : 3 * Math.pow(2 - 2 * t, 2));
  const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

  function spring(t) {
    if (t <= 0) return 0;
    if (t >= 1) return 1;
    const wd = FREQ * Math.sqrt(1 - DAMPING * DAMPING);
    const x = (u) => 1 - Math.exp(-DAMPING * FREQ * u) * (Math.cos(wd * u) + (DAMPING / Math.sqrt(1 - DAMPING * DAMPING)) * Math.sin(wd * u));
    return x(t) + (1 - x(1)) * smooth(t);
  }

  function landing(el) {
    if (el < HOLD_MS) return { size: LAND_FROM, round: 1, needle: 0, done: false };
    const r = el - HOLD_MS;
    if (r >= REGROW_MS) return { size: 1, round: 0, needle: 0, done: true };
    return { size: LAND_FROM + (1 - LAND_FROM) * spring(r / REGROW_MS), round: 1 - smooth(r / UNROUND_MS), needle: 0, done: false };
  }

  function hopAt(h, now) {
    const el = now - h.t0;
    const t = Math.min(1, el / h.ms);
    const e = h.plain ? smooth(t) : ease(t);
    const x = h.from.x + (h.to.x - h.from.x) * e;
    const y = h.from.y + (h.to.y - h.from.y) * e;
    if (h.plain) return { x, y, t, size: 1, round: 0, needle: 0 };
    const dist = Math.hypot(h.to.x - h.from.x, h.to.y - h.from.y);
    const s = Math.min(1, ((dist / h.ms) * 1000 * easeRate(t)) / SPEED_FULL);
    return {
      x, y, t,
      size: 1 - (1 - SHRINK) * Math.min(1, el / SHRINK_MS),
      round: smooth((t - 0.3) / 0.45),
      needle: smooth((s - 0.12) / 0.38),
      len: Math.min(REST * (1 + STRETCH * s), NEEDLE_MAX, Math.hypot(x - h.from.x, y - h.from.y) + REST / 2),
      width: REST * (1 - THIN * s),
      angle: Math.atan2(h.to.y - h.from.y, h.to.x - h.from.x),
    };
  }

  function tick(now) {
    ticking = false;
    if (!cursor) return;
    let f = { size: 1, round: 0, needle: 0 };
    if (hop) {
      f = hopAt(hop, now);
      pos = { x: f.x, y: f.y };
      place(f.x, f.y);
      if (f.t >= 1) {
        const h = hop;
        hop = null;
        if (!h.plain) landAt = Math.max(landAt, now);
        h.done();
        if (!h.plain) f = landing(now - landAt);
      }
    } else if (landAt >= 0) {
      f = landing(now - landAt);
      if (f.done) landAt = -1;
    }
    draw(f);
    if (hop || landAt >= 0) run();
  }

  function run() {
    if (ticking) return;
    ticking = true;
    requestAnimationFrame(tick);
  }

  function press(x, y) {
    if (reduced()) return;
    landAt = performance.now();
    run();
    const ring = el("div", "ring", layer);
    ring.style.left = x + "px";
    ring.style.top = y + "px";
    ring.style.borderColor = color;
    setTimeout(() => ring.remove(), 320);
  }

  function move(x, y, pressed, c, quick) {
    if (c) setColor(c);
    mount();
    wake();
    const id = ++flight;
    const from = pos || { x: x - 48, y: y - 32 };
    const dist = Math.hypot(x - from.x, y - from.y);
    if (quick || document.visibilityState !== "visible" || dist < 3) {
      hop = null;
      pos = { x, y };
      place(x, y);
      if (pressed) press(x, y);
      return Promise.resolve(true);
    }
    const plain = reduced();
    const ms = plain ? PLAIN_MS : HOP_MS;
    return new Promise((resolve) => {
      // An occluded window may stop drawing frames mid-flight: the cursor
      // lands anyway.
      const fallback = setTimeout(() => {
        if (id !== flight || !hop) return;
        hop = null;
        pos = { x, y };
        place(x, y);
        if (pressed) press(x, y);
        resolve(true);
      }, ms + 150);
      if (hop) hop.done(false);
      landAt = -1;
      hop = {
        from, to: { x, y }, t0: performance.now(), ms, plain,
        done: (ok = true) => {
          clearTimeout(fallback);
          if (!ok) return resolve(false);
          pos = { x, y };
          wake();
          if (pressed) press(x, y);
          resolve(true);
        },
      };
      run();
    });
  }

  function setColor(c) {
    if (/^#[0-9a-f]{6}$/i.test(c || "")) color = c;
    paint();
  }

  function hide(on) {
    if (!host) return Promise.resolve(true);
    host.style.visibility = on ? "hidden" : "";
    return new Promise((resolve) => {
      const done = () => resolve(true);
      setTimeout(done, 60);
      requestAnimationFrame(() => requestAnimationFrame(done));
    });
  }

  let badgeState = "";
  let ourIcon = null;
  let siteIcons = [];
  let keepOurIconOnTop = null;

  function siteIconURL() {
    for (const l of document.querySelectorAll('link[rel~="icon"]')) {
      if (!l.hasAttribute(MARK) && l.href) return l.href;
    }
    return /^https?:$/.test(location.protocol) ? location.origin + "/favicon.ico" : "";
  }

  function loadImage(src) {
    return new Promise((resolve) => {
      if (!src) return resolve(null);
      const img = new Image();
      img.crossOrigin = "anonymous";
      img.onload = () => resolve(img);
      img.onerror = () => resolve(null);
      setTimeout(() => resolve(null), 1500);
      img.src = src;
    });
  }

  async function iconFor(state, c) {
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 32;
    const g = canvas.getContext("2d");
    const img = await loadImage(siteIconURL());
    let drew = false;
    if (img) {
      try {
        g.drawImage(img, 0, 0, 32, 32);
        canvas.toDataURL();
        drew = true;
      } catch (_) {
        g.clearRect(0, 0, 32, 32);
      }
    }
    if (!drew) {
      g.fillStyle = "#9aa0a6";
      g.beginPath();
      g.roundRect(2, 2, 24, 24, 6);
      g.fill();
    }
    g.fillStyle = "#fff";
    g.beginPath();
    g.arc(23, 23, 9, 0, Math.PI * 2);
    g.fill();
    g.fillStyle = c;
    g.beginPath();
    g.arc(23, 23, 7, 0, Math.PI * 2);
    g.fill();
    g.strokeStyle = "#fff";
    g.fillStyle = "#fff";
    g.lineWidth = 2;
    g.lineCap = "round";
    if (state === "kept") {
      g.beginPath();
      g.moveTo(19.5, 23);
      g.lineTo(22, 25.5);
      g.lineTo(26.5, 20.5);
      g.stroke();
    } else if (state === "handover") {
      g.fillRect(20, 19.5, 2, 7);
      g.fillRect(24, 19.5, 2, 7);
    }
    return canvas.toDataURL("image/png");
  }

  function showIcon(url) {
    const head = document.head || document.documentElement;
    for (const l of document.querySelectorAll('link[rel~="icon"]')) {
      if (l.hasAttribute(MARK)) continue;
      siteIcons.push(l);
      l.remove();
    }
    if (!ourIcon) {
      ourIcon = document.createElement("link");
      ourIcon.rel = "icon";
      ourIcon.setAttribute(MARK, "");
    }
    ourIcon.href = url;
    head.appendChild(ourIcon);
    if (!keepOurIconOnTop) {
      keepOurIconOnTop = new MutationObserver(() => {
        if (!badgeState) return;
        for (const l of document.querySelectorAll('link[rel~="icon"]')) {
          if (l.hasAttribute(MARK)) continue;
          siteIcons.push(l);
          l.remove();
        }
        if (!ourIcon.isConnected) head.appendChild(ourIcon);
      });
      keepOurIconOnTop.observe(head, { childList: true });
    }
  }

  function restoreIcons() {
    if (keepOurIconOnTop) keepOurIconOnTop.disconnect();
    keepOurIconOnTop = null;
    if (ourIcon) ourIcon.remove();
    const head = document.head || document.documentElement;
    for (const l of siteIcons) head.appendChild(l);
    siteIcons = [];
  }

  let badgeColor = "";

  async function badge(state, c) {
    if (c) setColor(c);
    if ((state || "") === badgeState && color === badgeColor && (!state || (ourIcon && ourIcon.isConnected))) return true;
    badgeState = state || "";
    badgeColor = color;
    if (!badgeState) {
      restoreIcons();
      return true;
    }
    const url = await iconFor(badgeState, color);
    if (badgeState === state) showIcon(url);
    return true;
  }

  function handover(name, why, c) {
    if (c) setColor(c);
    mount();
    handedBack = false;
    if (bar) bar.remove();
    bar = el("div", "bar", layer);
    const text = el("div", "text", bar);
    el("strong", "", text).textContent = `${name} handed this tab to you`;
    if (why) el("span", "why", text).textContent = why;
    const button = el("button", "", bar);
    button.type = "button";
    button.textContent = `Hand back to ${name}`;
    button.addEventListener("click", (e) => {
      if (!e.isTrusted) return;
      handedBack = true;
      endHandover();
    });
    paint();
    return true;
  }

  function pollHandover(name, why, c) {
    if (handedBack) return true;
    if (!bar || !bar.isConnected) handover(name, why, c);
    return false;
  }

  function endHandover() {
    if (bar) bar.remove();
    bar = null;
    return true;
  }

  function clear() {
    endHandover();
    restoreIcons();
    badgeState = "";
    pos = null;
    clearTimeout(fadeTimer);
    remountWhenRemoved.disconnect();
    if (host) host.remove();
    host = null;
    delete globalThis.__winuseKit;
    return true;
  }

  globalThis.__winuseKit = { move, hide, badge, handover, pollHandover, endHandover, clear, setColor };
})();
