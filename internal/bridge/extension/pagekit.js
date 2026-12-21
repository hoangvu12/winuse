(() => {
  if (globalThis.__winuseKit) return;

  const MARK = "data-winuse";

  let host = null;
  let layer = null;
  let bar = null;
  let color = "#1a73e8";
  let handedBack = false;

  function el(tag, cls, parent) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (parent) parent.appendChild(e);
    return e;
  }

  const STYLE = `
    .layer { position: fixed; inset: 0; pointer-events: none; overflow: hidden; font: 13px/1.4 system-ui, "Segoe UI", sans-serif; }
    @media print { .layer { display: none; } }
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
    }
    (document.documentElement || document.body).appendChild(host);
  }

  const remountWhenRemoved = new MutationObserver(() => {
    if (host && !host.isConnected && bar) mount();
  });
  if (document.documentElement) remountWhenRemoved.observe(document.documentElement, { childList: true });

  function paint() {
    if (bar) bar.querySelector("button").style.background = color;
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
    for (const l of [...siteIcons, ...document.querySelectorAll('link[rel~="icon"]')]) {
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
    remountWhenRemoved.disconnect();
    if (host) host.remove();
    host = null;
    delete globalThis.__winuseKit;
    return true;
  }

  globalThis.__winuseKit = { hide, badge, handover, pollHandover, endHandover, clear, setColor };
})();
