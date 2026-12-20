// pagekit.js: what winuse draws inside an agent's tab. background.js runs
// it with Runtime.evaluate in an isolated world of the tab's main frame
// (Page.createIsolatedWorld), so it needs no content script and no host
// permission, and the page's own scripts cannot reach it. It draws:
//
//   - the agent's cursor, gliding on a curve to where each mouse event
//     lands, pressing on a click, and fading out when idle;
//   - a badge over the tab's favicon while an agent works in the tab, has
//     kept it for the user, or has handed it over;
//   - the hand-over bar, whose button hands the tab back to the agent.
//
// Everything lives in a closed shadow root of one element under <html>,
// fixed over the viewport, click-through, hidden from assistive tech and
// from printing. background.js hides it around Page.captureScreenshot.
(() => {
  if (globalThis.__winuseKit) return;

  const MARK = "data-winuse";
  const IDLE_FADE_MS = 3000;
  const SVG = "http://www.w3.org/2000/svg";

  let host = null;
  let layer = null;
  let cursor = null;
  let arrow = null;
  let halo = null;
  let bar = null;
  let color = "#1a73e8";
  let pos = null;
  let fadeTimer = 0;
  let handedBack = false;
  let flight = 0;

  function el(tag, cls, parent) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (parent) parent.appendChild(e);
    return e;
  }

  const STYLE = `
    .layer { position: fixed; inset: 0; pointer-events: none; overflow: hidden; font: 13px/1.4 system-ui, "Segoe UI", sans-serif; }
    @media print { .layer { display: none; } }
    .cursor { position: absolute; left: 0; top: 0; width: 26px; height: 30px; opacity: 0; transition: opacity 240ms ease; will-change: transform; }
    .cursor.on { opacity: 1; }
    .halo { position: absolute; left: -14px; top: -14px; width: 30px; height: 30px; border-radius: 50%; filter: blur(7px); opacity: 0.45; }
    .arrow { position: absolute; left: 0; top: 0; transform-origin: 2px 2px; transition: transform 110ms ease-out; filter: drop-shadow(0 1px 2px rgba(0,0,0,.35)); }
    .arrow.down { transform: scale(0.82); }
    .ring { position: absolute; width: 10px; height: 10px; margin: -6px 0 0 -6px; border: 2px solid; border-radius: 50%; animation: ring 420ms ease-out forwards; }
    @keyframes ring { from { transform: scale(0.6); opacity: 0.9; } to { transform: scale(3.2); opacity: 0; } }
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
      cursor = el("div", "cursor", layer);
      halo = el("div", "halo", cursor);
      arrow = document.createElementNS(SVG, "svg");
      arrow.setAttribute("class", "arrow");
      arrow.setAttribute("width", "22");
      arrow.setAttribute("height", "26");
      arrow.setAttribute("viewBox", "0 0 22 26");
      const path = document.createElementNS(SVG, "path");
      path.setAttribute("d", "M2.5 2.5v19.2l5.1-4.6 3.3 7.4 3.6-1.6-3.3-7.3h7z");
      path.setAttribute("stroke", "#fff");
      path.setAttribute("stroke-width", "1.6");
      path.setAttribute("stroke-linejoin", "round");
      arrow.appendChild(path);
      cursor.appendChild(arrow);
      paint();
    }
    (document.documentElement || document.body).appendChild(host);
  }

  // A page that rebuilds its <html> children drops the overlay; it goes
  // back while it shows something.
  const guard = new MutationObserver(() => {
    if (host && !host.isConnected && (pos || bar)) mount();
  });
  if (document.documentElement) guard.observe(document.documentElement, { childList: true });

  function paint() {
    if (!arrow) return;
    arrow.firstChild.setAttribute("fill", color);
    halo.style.background = color;
    if (bar) bar.querySelector("button").style.background = color;
  }

  function place(x, y) {
    cursor.style.transform = `translate(${x}px, ${y}px)`;
  }

  function wake() {
    cursor.classList.add("on");
    clearTimeout(fadeTimer);
    fadeTimer = setTimeout(() => cursor.classList.remove("on"), IDLE_FADE_MS);
  }

  function press(x, y) {
    arrow.classList.add("down");
    setTimeout(() => arrow.classList.remove("down"), 140);
    const ring = el("div", "ring", layer);
    ring.style.left = x + "px";
    ring.style.top = y + "px";
    ring.style.borderColor = color;
    setTimeout(() => ring.remove(), 500);
  }

  const ease = (t) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);

  // move glides the cursor to (x, y) in CSS pixels of the viewport and
  // resolves once it is there; pressed plays the click on arrival. quick
  // (a drag's next step) and a hidden tab, which draws no frames, jump
  // there.
  function move(x, y, pressed, c, quick) {
    if (c) setColor(c);
    mount();
    wake();
    const id = ++flight;
    const from = pos || { x: x - 48, y: y - 32 };
    const dx = x - from.x;
    const dy = y - from.y;
    const dist = Math.hypot(dx, dy);
    if (quick || document.visibilityState !== "visible" || dist < 3) {
      pos = { x, y };
      place(x, y);
      if (pressed) press(x, y);
      return Promise.resolve(true);
    }
    const ms = Math.min(620, 170 + dist * 0.45);
    const bend = Math.min(dist * 0.18, 70);
    const cx = from.x + dx / 2 - (dy / dist) * bend;
    const cy = from.y + dy / 2 + (dx / dist) * bend;
    return new Promise((resolve) => {
      const t0 = performance.now();
      // An occluded window may stop drawing frames mid-flight: the cursor
      // lands anyway.
      const land = setTimeout(() => {
        if (id !== flight) return;
        flight++;
        pos = { x, y };
        place(x, y);
        if (pressed) press(x, y);
        resolve(true);
      }, ms + 150);
      const step = (now) => {
        if (id !== flight) return resolve(false);
        const t = Math.min(1, (now - t0) / ms);
        const e = ease(t);
        const u = 1 - e;
        const px = u * u * from.x + 2 * u * e * cx + e * e * x;
        const py = u * u * from.y + 2 * u * e * cy + e * e * y;
        pos = { x: px, y: py };
        place(px, py);
        if (t < 1) return requestAnimationFrame(step);
        clearTimeout(land);
        pos = { x, y };
        wake();
        if (pressed) press(x, y);
        resolve(true);
      };
      requestAnimationFrame(step);
    });
  }

  function setColor(c) {
    if (/^#[0-9a-f]{6}$/i.test(c || "")) color = c;
    paint();
  }

  // hide takes everything winuse draws out of the next frame (a
  // screenshot), and show brings it back.
  function hide(on) {
    if (!host) return Promise.resolve(true);
    host.style.visibility = on ? "hidden" : "";
    return new Promise((resolve) => {
      const done = () => resolve(true);
      setTimeout(done, 60);
      requestAnimationFrame(() => requestAnimationFrame(done));
    });
  }

  // ---- the favicon badge ----

  let badgeState = "";
  let ourIcon = null;
  let siteIcons = [];
  let headWatch = null;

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
    if (!headWatch) {
      // A page that sets its own icon again (an unread count) would hide
      // the badge: its icon waits behind ours until the badge goes.
      headWatch = new MutationObserver(() => {
        if (!badgeState) return;
        for (const l of document.querySelectorAll('link[rel~="icon"]')) {
          if (l.hasAttribute(MARK)) continue;
          siteIcons.push(l);
          l.remove();
        }
        if (!ourIcon.isConnected) head.appendChild(ourIcon);
      });
      headWatch.observe(head, { childList: true });
    }
  }

  function restoreIcons() {
    if (headWatch) headWatch.disconnect();
    headWatch = null;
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

  // ---- hand-over ----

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

  // pollHandover is the agent's wait: the bar is drawn again if the page
  // lost it, and true means the user handed the tab back.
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
    guard.disconnect();
    if (host) host.remove();
    host = null;
    delete globalThis.__winuseKit;
    return true;
  }

  globalThis.__winuseKit = { move, hide, badge, handover, pollHandover, endHandover, clear, setColor };
})();
