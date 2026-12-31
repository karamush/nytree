(() => {
  'use strict';

  // =====================================================================
  //  Ёлка, снег и салюты — рисуются локально на <canvas>.
  //  По WebSocket приходят только конфиг, чат, имена и присутствие.
  // =====================================================================

  const FONT_STACK = '"Hack", "JetBrains Mono", "Fira Code", ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace';
  const DEFAULT_FG = '#e8e8ea';

  // Палитра xterm-256 (те же цвета, что и в TUI).
  const PALETTE = (() => {
    const p = new Array(256);
    const base = [
      '000000', 'cd0000', '00cd00', 'cdcd00', '0000ee', 'cd00cd', '00cdcd', 'e5e5e5',
      '7f7f7f', 'ff0000', '00ff00', 'ffff00', '5c5cff', 'ff00ff', '00ffff', 'ffffff',
    ];
    for (let i = 0; i < 16; i++) p[i] = '#' + base[i];
    const levels = [0, 95, 135, 175, 215, 255];
    for (let i = 0; i < 216; i++) {
      const r = levels[Math.floor(i / 36)];
      const g = levels[Math.floor((i % 36) / 6)];
      const b = levels[i % 6];
      p[16 + i] = '#' + [r, g, b].map((v) => v.toString(16).padStart(2, '0')).join('');
    }
    for (let i = 0; i < 24; i++) {
      const v = 8 + i * 10;
      const h = v.toString(16).padStart(2, '0');
      p[232 + i] = '#' + h + h + h;
    }
    return p;
  })();

  const FILL_PALETTE = [46, 40, 34, 28];
  const EDGE_PALETTE = [40, 34, 28, 22];
  const LIGHT_PALETTE = [196, 226, 46, 51, 201, 208, 93];
  const ORN_PALETTE = [196, 201, 51, 226, 208, 93, 231];
  const STAR_CHARS = ['*', '+', '★', '✦'];
  const STAR_PALETTE = [226, 220, 214, 231];
  const TEXT_PALETTE = [226, 214, 208, 196, 201, 51, 46];
  const COUNTDOWN_PALETTE = [51, 45, 123, 231];
  const FW_PALETTE = [196, 46, 51, 226, 201, 208, 93, 231, 45, 123, 190];
  const FW_ASPECT = 2.2;
  const FW_GRAVITY = 4.5;
  const FW_DRAG = 1.3;

  // Настройки по умолчанию; после подключения заменяются конфигом сервера.
  let vis = {
    title: 'Новогодняя ёлка',
    text: 'С Новым годом!',
    countdown: false,
    fireworks: false,
    snow: 64,
    lights: true,
    ornaments: true,
    ornamentChars: 'o@*',
    star: true,
    blink: 2,
    speedMs: 100,
    height: 0,
    wakeLock: true,
  };

  const canvas = document.getElementById('scene');
  const ctx = canvas.getContext('2d', { alpha: false });

  let vw = 0, vh = 0, dpr = 1;
  let fontSize = 16, cellW = 10, cellH = 20, cols = 80, rows = 24;
  let offX = 0, offY = 0;
  let regFont = '', boldFont = '';

  let gridCh = new Array(cols * rows).fill(' ');
  let gridFg = new Int16Array(cols * rows).fill(-1);
  let gridBold = new Uint8Array(cols * rows);

  let tree = null;
  const layout = { top: 0, treeX: 0, textY: 0, countdownY: -1 };
  let frame = 0;

  function mulberry32(seed) {
    let a = seed >>> 0;
    return () => {
      a = (a + 0x6d2b79f5) | 0;
      let t = Math.imul(a ^ (a >>> 15), 1 | a);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }

  function trunkRows(h) {
    return h >= 6 ? 2 : 1;
  }

  function extraRows() {
    return vis.countdown ? 3 : 2; // пустая строка, текст (+ отсчёт)
  }

  function fitsHeight(h) {
    return 1 + h + trunkRows(h) + extraRows() <= rows && 2 * h + 1 <= cols;
  }

  function fitHeight() {
    if (vis.height > 0) {
      let h = vis.height;
      while (h > 3 && !fitsHeight(h)) h--;
      return h;
    }
    let cand = Math.min(Math.floor((cols - 1) / 2), rows - extraRows() - 2);
    if (cand < 3) return 3;
    while (cand > 3 && !fitsHeight(cand)) cand--;
    return cand;
  }

  // ===== Ёлка =====

  function genTree(cfg, h) {
    const rng = mulberry32(1);
    const w = 2 * h + 1;
    const orn = Array.from(new Set(Array.from(cfg.ornamentChars || 'o')));
    if (!orn.length) orn.push('o');

    const star = { phase: Math.floor(rng() * 8), col: h };
    const foliage = [];
    for (let r = 0; r < h; r++) {
      const row = new Array(w).fill(null);
      const half = r + 1;
      const left = h - half;
      const right = h + half;
      for (let c = left; c <= right; c++) {
        let cell;
        if (c === left) {
          cell = { kind: 'edge', row: r, ch: '/' };
        } else if (c === right) {
          cell = { kind: 'edge', row: r, ch: '\\' };
        } else {
          const roll = rng();
          if (cfg.lights && roll < 0.10) {
            cell = { kind: 'light', row: r, ch: '•', phase: Math.floor(rng() * 8) };
          } else if (cfg.ornaments && r > 0 && roll < 0.17) {
            cell = { kind: 'orn', row: r, ch: orn[Math.floor(rng() * orn.length)], phase: Math.floor(rng() * 8) };
          } else {
            cell = { kind: 'fill', row: r, ch: '^' };
          }
        }
        row[c] = cell;
      }
      foliage.push(row);
    }

    const trunk = [];
    for (let i = 0; i < trunkRows(h); i++) {
      const row = new Array(w).fill(null);
      for (let c = h - 1; c <= h + 1; c++) row[c] = { ch: '#' };
      trunk.push(row);
    }
    return { h, w, star, foliage, trunk };
  }

  // ===== Снег =====

  const snow = { flakes: [], t: 0 };

  function snowCount() {
    if (vis.snow <= 0) return 0;
    return Math.max(1, Math.round((vis.snow * cols * rows) / (80 * 24)));
  }

  function newFlake(anywhere) {
    const roll = Math.random();
    let layer = 0;
    let speed = 2 + Math.random() * 3;
    if (roll >= 0.85) {
      layer = 2;
      speed = 10 + Math.random() * 8;
    } else if (roll >= 0.55) {
      layer = 1;
      speed = 5 + Math.random() * 4;
    }
    return {
      x: Math.random() * cols,
      y: anywhere ? Math.random() * rows : -Math.random(),
      speed,
      phase: Math.random() * Math.PI * 2,
      layer,
    };
  }

  function resetSnow() {
    snow.flakes = [];
    const n = snowCount();
    for (let i = 0; i < n; i++) snow.flakes.push(newFlake(true));
  }

  function snowUpdate(dt) {
    snow.t += dt;
    const wind = Math.sin(snow.t / 7) * 1.4;
    for (const f of snow.flakes) {
      const drift = Math.sin(f.phase + snow.t * 1.5) * 0.9 + wind * (0.4 + 0.3 * f.layer);
      f.x += drift * dt;
      f.y += f.speed * dt;
      if (f.y >= rows) Object.assign(f, newFlake(false));
      if (f.x < 0) f.x += cols;
      else if (f.x >= cols) f.x -= cols;
    }
  }

  // ===== Салюты (локальные, у каждого браузера свои) =====

  const fireworks = { rockets: [], particles: [], spawnIn: 0.35, rng: mulberry32(12345) };

  function isNewYear(d) {
    return d.getMonth() === 0 && d.getDate() === 1;
  }

  function fireworksActive() {
    return !!vis.fireworks || isNewYear(new Date());
  }

  function fwPickX(treeLeft, treeRight) {
    if (!tree) {
      if (cols < 6) return null;
      return 2 + fireworks.rng() * (cols - 4);
    }
    const edge = 2;
    const margin = 3;
    const l0 = edge;
    const l1 = treeLeft - margin - 1;
    const r0 = treeRight + margin + 1;
    const r1 = cols - 1 - edge;
    let lw = l1 - l0 + 1;
    let rw = r1 - r0 + 1;
    if (lw < 4) lw = 0;
    if (rw < 4) rw = 0;
    if (!lw && !rw) return null;
    const rng = fireworks.rng;
    if (lw && (!rw || rng() * (lw + rw) < lw)) {
      return l0 + rng() * (lw - 1);
    }
    return r0 + rng() * (rw - 1);
  }

  function fwSpawn() {
    if (cols < 6 || rows < 6) return;
    const treeLeft = layout.treeX;
    const treeRight = layout.treeX + (tree ? tree.w - 1 : -1);
    const x = fwPickX(treeLeft, treeRight);
    if (x === null) return;
    const startY = rows - 4;
    let targetY = 1 + fireworks.rng() * Math.max(rows / 2 - 1, 1);
    if (targetY >= startY - 1) targetY = Math.max(1, startY / 2);
    const dur = 0.45 + fireworks.rng() * 0.35;
    const color = FW_PALETTE[Math.floor(fireworks.rng() * FW_PALETTE.length)];
    fireworks.rockets.push({ x, y: startY, vy: (targetY - startY) / dur, targetY, color });
  }

  function fwExplode(r) {
    const rng = fireworks.rng;
    const n = 22 + Math.floor(rng() * 18);
    const color2 = FW_PALETTE[Math.floor(rng() * FW_PALETTE.length)];
    for (let i = 0; i < n; i++) {
      const angle = (2 * Math.PI * i) / n + rng() * 0.35;
      const speed = 5 + rng() * 8.5;
      const life = 0.75 + rng() * 0.65;
      let col = r.color;
      if (i % 2 === 0 && rng() < 0.4) col = color2;
      fireworks.particles.push({
        x: r.x,
        y: r.y,
        vx: Math.cos(angle) * speed * FW_ASPECT,
        vy: Math.sin(angle) * speed,
        age: 0,
        life,
        color: col,
      });
    }
  }

  function fwUpdate(dt) {
    const rng = fireworks.rng;
    fireworks.spawnIn -= dt;
    if (fireworks.spawnIn <= 0) {
      fwSpawn();
      fireworks.spawnIn = 0.45 + rng() * 0.75;
    }

    const rockets = [];
    for (const r of fireworks.rockets) {
      r.y += r.vy * dt;
      if (r.y <= r.targetY) fwExplode(r);
      else rockets.push(r);
    }
    fireworks.rockets = rockets;

    const particles = [];
    for (const p of fireworks.particles) {
      p.age += dt;
      if (p.age >= p.life) continue;
      p.x += p.vx * dt;
      p.y += p.vy * dt;
      p.vy += FW_GRAVITY * dt;
      const f = Math.exp(-FW_DRAG * dt);
      p.vx *= f;
      p.vy *= f;
      particles.push(p);
    }
    fireworks.particles = particles;
  }

  // ===== Сетка и отрисовка =====

  function resetGrid() {
    gridCh = new Array(cols * rows).fill(' ');
    gridFg = new Int16Array(cols * rows).fill(-1);
    gridBold = new Uint8Array(cols * rows);
  }

  function setCell(x, y, ch, fg, bold) {
    if (x < 0 || y < 0 || x >= cols || y >= rows) return;
    const i = y * cols + x;
    gridCh[i] = ch;
    if (fg >= 0) gridFg[i] = fg;
    gridBold[i] = bold ? 1 : 0;
  }

  function layoutAll() {
    vw = window.innerWidth;
    vh = window.innerHeight;
    dpr = Math.min(window.devicePixelRatio || 1, 2.5);
    canvas.width = Math.max(1, Math.round(vw * dpr));
    canvas.height = Math.max(1, Math.round(vh * dpr));
    canvas.style.width = vw + 'px';
    canvas.style.height = vh + 'px';
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

    fontSize = Math.max(10, Math.min(22, Math.round(Math.min(vw / 70, vh / 34))));
    regFont = `${fontSize}px ${FONT_STACK}`;
    boldFont = `700 ${fontSize}px ${FONT_STACK}`;
    ctx.font = regFont;
    cellW = Math.max(6, ctx.measureText('M').width);
    cellH = Math.round(fontSize * 1.25);
    cols = Math.max(20, Math.floor(vw / cellW));
    rows = Math.max(8, Math.floor(vh / cellH));
    offX = Math.floor((vw - cols * cellW) / 2);
    offY = Math.floor((vh - rows * cellH) / 2);

    const h = fitHeight();
    tree = genTree(vis, h);
    const treeRows = 1 + tree.h + trunkRows(tree.h);
    layout.countdownY = vis.countdown ? rows - 1 : -1;
    layout.textY = vis.countdown ? rows - 2 : rows - 1;
    // На высоких экранах (телефон) центрируем ёлку в свободном месте над подписями.
    layout.top = Math.max(0, Math.floor((layout.textY - 1 - treeRows) / 2));
    layout.treeX = Math.floor((cols - tree.w) / 2);

    resetGrid();
    resetSnow();
  }

  function gradIdx(row, count, n) {
    if (count <= 1) return 0;
    return Math.min(n - 1, Math.floor((row * n) / count));
  }

  function drawFireworks() {
    for (const r of fireworks.rockets) {
      const x = Math.round(r.x);
      const y = Math.round(r.y);
      setCell(x, y, '|', r.color, true);
      setCell(x, y + 1, '.', r.color, false);
      setCell(x, y + 2, '.', r.color, false);
    }
    for (const p of fireworks.particles) {
      const frac = p.age / p.life;
      let ch, fg, bold;
      if (frac < 0.3) {
        ch = '✦'; fg = p.color; bold = true;
      } else if (frac < 0.6) {
        ch = '*'; fg = p.color; bold = true;
      } else if (frac < 0.85) {
        ch = '+'; fg = p.color; bold = false;
      } else {
        ch = '.'; fg = 244; bold = false;
      }
      setCell(Math.round(p.x), Math.round(p.y), ch, fg, bold);
    }
  }

  function drawTree() {
    if (!tree) return;
    const step = Math.floor(frame / Math.max(vis.blink, 1));
    const tx = layout.treeX;

    if (vis.star) {
      const st = tree.star;
      const ch = STAR_CHARS[(Math.floor(step / 4) + st.phase) % STAR_CHARS.length];
      const fg = STAR_PALETTE[Math.floor(step / 3) % STAR_PALETTE.length];
      setCell(tx + st.col, layout.top, ch, fg, true);
    }

    for (let r = 0; r < tree.h; r++) {
      const y = layout.top + 1 + r;
      const row = tree.foliage[r];
      for (let c = 0; c < tree.w; c++) {
        const cell = row[c];
        if (!cell) continue;
        let fg = 0;
        let bold = false;
        switch (cell.kind) {
          case 'edge':
            fg = EDGE_PALETTE[gradIdx(r, tree.h, EDGE_PALETTE.length)];
            break;
          case 'fill':
            fg = FILL_PALETTE[gradIdx(r, tree.h, FILL_PALETTE.length)];
            break;
          case 'light': {
            const lit = (Math.floor(step / 2) + cell.phase) % 3 !== 0;
            if (lit) {
              fg = LIGHT_PALETTE[(Math.floor(step / 6) + cell.phase) % LIGHT_PALETTE.length];
              bold = true;
            } else {
              fg = 238;
            }
            break;
          }
          case 'orn':
            fg = ORN_PALETTE[(Math.floor(step / 8) + cell.phase) % ORN_PALETTE.length];
            bold = true;
            break;
        }
        setCell(tx + c, y, cell.ch, fg, bold);
      }
    }

    for (let i = 0; i < tree.trunk.length; i++) {
      const y = layout.top + 1 + tree.h + i;
      const row = tree.trunk[i];
      for (let c = 0; c < tree.w; c++) {
        if (row[c]) setCell(tx + c, y, row[c].ch, 94, false);
      }
    }
  }

  function drawSnow() {
    const layers = [
      { ch: '.', fg: 244, bold: false },
      { ch: '*', fg: 255, bold: false },
      { ch: '❄', fg: 51, bold: true },
    ];
    for (let l = 0; l < layers.length; l++) {
      const layer = layers[l];
      for (const f of snow.flakes) {
        if (f.layer !== l) continue;
        setCell(Math.round(f.x), Math.round(f.y), layer.ch, layer.fg, layer.bold);
      }
    }
  }

  function pad2(n) {
    return String(n).padStart(2, '0');
  }

  function countdownText(now) {
    const y = now.getFullYear();
    let target = new Date(y, 0, 1, 0, 0, 0, 0);
    if (now.getTime() >= target.getTime()) target = new Date(y + 1, 0, 1, 0, 0, 0, 0);
    let secs = Math.floor((target.getTime() - now.getTime()) / 1000);
    if (secs <= 0) return 'С Новым годом!';
    const days = Math.floor(secs / 86400);
    const hh = Math.floor((secs % 86400) / 3600);
    const mm = Math.floor((secs % 3600) / 60);
    const ss = secs % 60;
    let word = 'дней';
    const d10 = days % 10;
    const d100 = days % 100;
    if (d10 === 1 && d100 !== 11) word = 'день';
    else if (d10 >= 2 && d10 <= 4 && (d100 < 12 || d100 > 14)) word = 'дня';
    return `До Нового года: ${days} ${word} ${pad2(hh)}:${pad2(mm)}:${pad2(ss)}`;
  }

  function drawCentered(str, row, fg, bold) {
    if (row < 0 || row >= rows) return;
    const chars = Array.from(str);
    const n = Math.min(chars.length, cols);
    let x = Math.floor((cols - n) / 2);
    if (x < 0) x = 0;
    for (let i = 0; i < n; i++) setCell(x + i, row, chars[i], fg, bold);
  }

  function drawFrame() {
    resetGrid();
    if (fireworksActive()) drawFireworks();
    drawTree();
    drawSnow();

    const textColor = TEXT_PALETTE[Math.floor(frame / 10) % TEXT_PALETTE.length];
    drawCentered(vis.text || '', layout.textY, textColor, true);
    if (layout.countdownY >= 0) {
      const cdColor = COUNTDOWN_PALETTE[Math.floor(frame / 10) % COUNTDOWN_PALETTE.length];
      drawCentered(countdownText(new Date()), layout.countdownY, cdColor, true);
    }

    ctx.fillStyle = '#17171a';
    ctx.fillRect(0, 0, vw, vh);
    ctx.textBaseline = 'top';
    ctx.textAlign = 'left';
    let curFont = '';
    let curFill = '';
    const yPad = Math.max(0, (cellH - fontSize) / 2);
    for (let y = 0; y < rows; y++) {
      for (let x = 0; x < cols; x++) {
        const i = y * cols + x;
        const ch = gridCh[i];
        if (!ch || ch === ' ') continue;
        const font = gridBold[i] ? boldFont : regFont;
        if (font !== curFont) {
          ctx.font = font;
          curFont = font;
        }
        const fill = gridFg[i] >= 0 ? PALETTE[gridFg[i]] : DEFAULT_FG;
        if (fill !== curFill) {
          ctx.fillStyle = fill;
          curFill = fill;
        }
        ctx.fillText(ch, offX + x * cellW, offY + y * cellH + yPad);
      }
    }
  }

  let lastTs = 0;
  let acc = 0;
  function tick(ts) {
    requestAnimationFrame(tick);
    if (!lastTs) {
      lastTs = ts;
      return;
    }
    const dt = Math.min((ts - lastTs) / 1000, 0.25);
    lastTs = ts;
    acc += dt;
    const stepSec = Math.max(vis.speedMs, 10) / 1000;
    let stepped = false;
    while (acc >= stepSec) {
      acc -= stepSec;
      frame++;
      snowUpdate(stepSec);
      if (fireworksActive()) fwUpdate(stepSec);
      stepped = true;
    }
    if (stepped) drawFrame();
  }

  // =====================================================================
  //  Чат: WebSocket, присутствие, история, перетаскивание и сворачивание
  // =====================================================================

  const chatEl = document.getElementById('chat');
  const onlineEl = document.getElementById('online');
  const messagesEl = document.getElementById('messages');
  const nameInput = document.getElementById('nameInput');
  const msgInput = document.getElementById('msgInput');
  const chatForm = document.getElementById('chatForm');
  const errorEl = document.getElementById('error');
  const collapseBtn = document.getElementById('collapseBtn');
  const headerEl = document.getElementById('dragHandle');
  const unreadEl = document.getElementById('unread');
  const tzTipEl = document.getElementById('tzTip');
  const wakeEl = document.getElementById('wake');
  const modBtn = document.getElementById('modBtn');
  const modPanel = document.getElementById('modPanel');
  const modTitle = document.getElementById('modTitle');
  const modText = document.getElementById('modText');
  const modFireworks = document.getElementById('modFireworks');
  const modCountdown = document.getElementById('modCountdown');

  const LS_NAME = 'nytree_name';
  const LS_COLLAPSED = 'nytree_chat_collapsed';

  const urlParams = new URLSearchParams(location.search);
  const modKey = urlParams.get('mod') || urlParams.get('key') || '';

  let ws = null;
  let myName = '';
  let unreadCount = 0;
  let reconnectTimer = null;
  let isModerator = false;

  // ---------- Мигание заголовка при новых сообщениях в неактивной вкладке ----------

  let baseTitle = document.title;
  let hiddenUnread = 0;
  let titleTimer = null;
  let titleBlinkOn = false;

  function unreadTitle(n) {
    let word = 'новых сообщений';
    const d10 = n % 10;
    const d100 = n % 100;
    if (d10 === 1 && d100 !== 11) word = 'новое сообщение';
    else if (d10 >= 2 && d10 <= 4 && (d100 < 12 || d100 > 14)) word = 'новых сообщения';
    return `${n} ${word} в чате`;
  }

  function renderBlinkTitle() {
    if (!titleTimer) return;
    document.title = titleBlinkOn ? unreadTitle(hiddenUnread) : baseTitle;
  }

  function startTitleBlink() {
    if (titleTimer) return;
    titleBlinkOn = true;
    renderBlinkTitle();
    titleTimer = setInterval(() => {
      titleBlinkOn = !titleBlinkOn;
      renderBlinkTitle();
    }, 1000);
  }

  function stopTitleBlink() {
    if (titleTimer) {
      clearInterval(titleTimer);
      titleTimer = null;
    }
    hiddenUnread = 0;
    titleBlinkOn = false;
    document.title = baseTitle;
  }

  // ---------- Screen Wake Lock: не даём экрану засыпать, пока открыта вкладка ----------

  let wakeLock = null;
  let wakeLockWanted = false; // включится после init-конфига с сервера

  function setWakeIndicator(active) {
    wakeEl.hidden = !active;
  }

  function releaseWakeLock() {
    if (wakeLock) {
      const lock = wakeLock;
      wakeLock = null;
      setWakeIndicator(false);
      document.body.dataset.wake = 'off';
      try { lock.release(); } catch { /* ignore */ }
    }
  }

  async function requestWakeLock() {
    if (!wakeLockWanted) {
      releaseWakeLock();
      return;
    }
    if (!('wakeLock' in navigator) || !navigator.wakeLock || typeof navigator.wakeLock.request !== 'function') {
      document.body.dataset.wake = 'unsupported';
      setWakeIndicator(false);
      return;
    }
    if (document.hidden || document.visibilityState !== 'visible') return;
    if (wakeLock) return;
    try {
      const lock = await navigator.wakeLock.request('screen');
      if (!wakeLockWanted) {
        try { lock.release(); } catch { /* ignore */ }
        return;
      }
      wakeLock = lock;
      document.body.dataset.wake = 'active';
      setWakeIndicator(true);
      lock.addEventListener('release', () => {
        if (wakeLock === lock) {
          wakeLock = null;
          setWakeIndicator(false);
          document.body.dataset.wake = 'released';
        }
      });
    } catch {
      wakeLock = null;
      setWakeIndicator(false);
      document.body.dataset.wake = 'unavailable';
    }
  }

  // Некоторые браузеры выдают Wake Lock только после жеста пользователя —
  // пробуем ещё раз при первом клике/касании/нажатии клавиши.
  function retryWakeLock() {
    if (wakeLockWanted && !wakeLock) requestWakeLock();
  }
  document.addEventListener('pointerdown', retryWakeLock, { passive: true });
  document.addEventListener('keydown', retryWakeLock);
  window.addEventListener('pagehide', releaseWakeLock);

  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      releaseWakeLock();
    } else {
      stopTitleBlink();
      requestWakeLock();
    }
  });

  function setOnline(n) {
    if (n > 0) onlineEl.textContent = `в сети: ${n}`;
    else onlineEl.textContent = 'подключение…';
  }

  // Счётчик новых сообщений в заголовке свёрнутого чата.
  function updateUnread() {
    if (unreadCount > 0) {
      unreadEl.hidden = false;
      unreadEl.textContent = unreadCount > 99 ? '99+' : String(unreadCount);
      unreadEl.title = `Новых сообщений: ${unreadCount}`;
    } else {
      unreadEl.hidden = true;
      unreadEl.textContent = '';
      unreadEl.removeAttribute('title');
    }
  }

  function authorHue(name) {
    let h = 0;
    for (const ch of name) h = (h * 31 + ch.codePointAt(0)) >>> 0;
    return h % 360;
  }

  // ---------- Часовые пояса сообщений ----------

  function fmtUTC(min) {
    const sign = min >= 0 ? '+' : '−';
    const a = Math.abs(min);
    const h = Math.floor(a / 60);
    const mm = a % 60;
    return `UTC${sign}${h}${mm ? ':' + pad2(mm) : ''}`;
  }

  function formatDiff(min) {
    const sign = min > 0 ? '+' : '−';
    const a = Math.abs(min);
    const h = Math.floor(a / 60);
    const mm = a % 60;
    return sign + h + (mm ? ':' + pad2(mm) : '');
  }

  function diffHuman(min) {
    const a = Math.abs(min);
    const h = Math.floor(a / 60);
    const mm = a % 60;
    const parts = [];
    if (h) {
      let word = 'часов';
      if (h % 10 === 1 && h % 100 !== 11) word = 'час';
      else if (h % 10 >= 2 && h % 10 <= 4 && (h % 100 < 12 || h % 100 > 14)) word = 'часа';
      parts.push(`${h} ${word}`);
    }
    if (mm) parts.push(`${mm} мин`);
    return parts.join(' ');
  }

  function tzZoneName() {
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone || '';
    } catch {
      return '';
    }
  }

  function localTzOffset() {
    return -new Date().getTimezoneOffset();
  }

  function tzTooltip(m, senderOff, viewerOff, diff) {
    const senderZone = (m.tz || '').trim();
    const viewerZone = tzZoneName();
    const lines = [
      `Часовой пояс автора: ${fmtUTC(senderOff)}${senderZone ? ` (${senderZone})` : ''}`,
      `Ваш часовой пояс: ${fmtUTC(viewerOff)}${viewerZone ? ` (${viewerZone})` : ''}`,
      diff > 0
        ? `У автора на ${diffHuman(diff)} больше, чем у вас`
        : `У автора на ${diffHuman(diff)} меньше, чем у вас`,
    ];
    return lines.join('\n');
  }

  let tzTipAnchor = null;

  function hideTzTip() {
    tzTipEl.hidden = true;
    tzTipAnchor = null;
  }

  function showTzTip(anchor, text) {
    tzTipEl.textContent = text;
    tzTipEl.hidden = false;
    const r = anchor.getBoundingClientRect();
    const tw = tzTipEl.offsetWidth;
    const th = tzTipEl.offsetHeight;
    const left = Math.max(8, Math.min(r.left, window.innerWidth - tw - 8));
    let top = r.top - th - 8;
    if (top < 8) top = Math.min(r.bottom + 8, window.innerHeight - th - 8);
    tzTipEl.style.left = left + 'px';
    tzTipEl.style.top = Math.max(8, top) + 'px';
    tzTipAnchor = anchor;
  }

  function toggleTzTip(anchor, text, e) {
    if (e) e.stopPropagation();
    if (tzTipAnchor === anchor && !tzTipEl.hidden) {
      hideTzTip();
      return;
    }
    showTzTip(anchor, text);
  }

  document.addEventListener('click', (e) => {
    if (!e.target.closest || !e.target.closest('.msg-time.has-tz, .msg-tz')) hideTzTip();
  });
  messagesEl.addEventListener('scroll', hideTzTip);
  window.addEventListener('resize', hideTzTip);

  function addMessage(m, scroll = true) {
    // Убираем заглушку «Пока тихо…», как только появилось настоящее сообщение.
    const hint = messagesEl.querySelector('.msg.system');
    if (hint) hint.remove();

    const item = document.createElement('div');
    item.className = 'msg';
    item.dataset.id = m.id || '';

    const head = document.createElement('div');
    head.className = 'msg-head';
    const author = document.createElement('span');
    author.className = 'msg-author';
    author.textContent = m.name;
    author.style.color = `hsl(${authorHue(m.name || '')} 85% 72%)`;
    const time = document.createElement('span');
    time.className = 'msg-time';
    const d = new Date(m.ts);
    time.textContent = Number.isNaN(d.getTime())
      ? ''
      : d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
    head.append(author, ' ', time);

    // Если автор писал из другого часового пояса — показываем разницу с
    // поясом смотрящего (например, «+1 от вас»), а по клику/наведению — полную
    // подсказку с UTC-смещением автора и смотрящего.
    if (!Number.isNaN(d.getTime()) && typeof m.tzOffset === 'number') {
      const viewerOff = -d.getTimezoneOffset();
      const diff = m.tzOffset - viewerOff;
      if (diff !== 0) {
        const tip = tzTooltip(m, m.tzOffset, viewerOff, diff);
        time.classList.add('has-tz');
        time.title = tip;
        time.setAttribute('role', 'button');
        time.tabIndex = 0;
        time.setAttribute('aria-label', `Время сообщения. ${tip.replace(/\n/g, '. ')}`);

        const tz = document.createElement('span');
        tz.className = 'msg-tz';
        tz.textContent = `${formatDiff(diff)} от вас`;
        tz.title = tip;
        tz.setAttribute('role', 'button');
        tz.tabIndex = 0;
        head.append(' ', tz);

        const bind = (el) => {
          el.addEventListener('click', (e) => toggleTzTip(el, tip, e));
          el.addEventListener('keydown', (e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              toggleTzTip(el, tip, e);
            }
          });
        };
        bind(time);
        bind(tz);
      }
    }

    // Кнопка удаления — только у модератора (клиент с ключом из URL).
    if (isModerator && m.id) {
      const del = document.createElement('button');
      del.type = 'button';
      del.className = 'msg-delete';
      del.textContent = '×';
      del.title = 'Удалить сообщение';
      del.setAttribute('aria-label', 'Удалить сообщение');
      del.addEventListener('click', (e) => {
        e.stopPropagation();
        if (!send({ type: 'delete', id: m.id })) {
          errorEl.textContent = 'Нет соединения с сервером…';
        }
      });
      head.append(del);
    }

    const text = document.createElement('div');
    text.className = 'msg-text';
    text.textContent = m.text;

    item.append(head, text);
    messagesEl.append(item);
    if (scroll) messagesEl.scrollTop = messagesEl.scrollHeight;
  }

  function removeMessageById(id) {
    if (!id) return;
    let removed = false;
    for (const el of Array.from(messagesEl.querySelectorAll('.msg'))) {
      if (el.dataset.id === id) {
        el.remove();
        removed = true;
      }
    }
    if (removed && !messagesEl.querySelector('.msg')) {
      addSystem('Пока тихо — напишите первое сообщение!');
    }
  }

  function addSystem(text) {
    const item = document.createElement('div');
    item.className = 'msg system';
    item.textContent = text;
    messagesEl.append(item);
    messagesEl.scrollTop = messagesEl.scrollHeight;
  }

  function send(obj) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(obj));
      return true;
    }
    return false;
  }

  // ---------- Настройки ёлки (панель модератора) ----------

  function syncModPanel() {
    modFireworks.checked = !!vis.fireworks;
    modCountdown.checked = !!vis.countdown;
    if (document.activeElement !== modTitle) modTitle.value = vis.title || '';
    if (document.activeElement !== modText) modText.value = vis.text || '';
  }

  function applyVisualConfig(cfg) {
    vis = Object.assign({}, vis, cfg);
    baseTitle = (vis.title || '').trim() || 'Новогодняя ёлка';
    if (!titleTimer) document.title = baseTitle;
    layoutAll();
    drawFrame();
    syncModPanel();
    wakeLockWanted = vis.wakeLock !== false;
    if (wakeLockWanted) requestWakeLock();
    else releaseWakeLock();
  }

  function sendSettings(settings) {
    if (!send({ type: 'settings', settings })) {
      errorEl.textContent = 'Нет соединения с сервером…';
    }
  }

  const modDebounce = {};
  function queueSetting(field, input) {
    clearTimeout(modDebounce[field]);
    modDebounce[field] = setTimeout(() => {
      const settings = {};
      settings[field] = input.value;
      sendSettings(settings);
    }, 300);
  }

  modBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    modPanel.hidden = !modPanel.hidden;
    if (!modPanel.hidden) syncModPanel();
  });
  modFireworks.addEventListener('change', () => sendSettings({ fireworks: modFireworks.checked }));
  modCountdown.addEventListener('change', () => sendSettings({ countdown: modCountdown.checked }));
  modTitle.addEventListener('input', () => queueSetting('title', modTitle));
  modText.addEventListener('input', () => queueSetting('text', modText));

  function handleServer(msg) {
    switch (msg.type) {
      case 'init': {
        myName = msg.name || '';
        isModerator = !!msg.moderator;
        modBtn.hidden = !isModerator;
        if (!isModerator) modPanel.hidden = true;
        if (msg.config) applyVisualConfig(msg.config);
        const saved = (localStorage.getItem(LS_NAME) || '').trim();
        nameInput.value = saved || myName;
        if (saved && saved !== myName) send({ type: 'name', name: saved });
        unreadCount = 0;
        updateUnread();
        messagesEl.textContent = '';
        (msg.history || []).forEach((m) => addMessage(m, false));
        if (!msg.history || !msg.history.length) addSystem('Пока тихо — напишите первое сообщение!');
        messagesEl.scrollTop = messagesEl.scrollHeight;
        setOnline(msg.online || 0);
        break;
      }
      case 'presence':
        setOnline(msg.online || 0);
        break;
      case 'chat':
        if (msg.message) {
          addMessage(msg.message);
          if (chatEl.classList.contains('collapsed')) {
            unreadCount++;
            updateUnread();
          }
          if (document.hidden) {
            hiddenUnread++;
            startTitleBlink();
            renderBlinkTitle();
          }
        }
        break;
      case 'delete':
        removeMessageById(msg.id);
        break;
      case 'settings':
        if (msg.config) applyVisualConfig(msg.config);
        break;
      case 'name':
        myName = msg.name || myName;
        nameInput.value = myName;
        localStorage.setItem(LS_NAME, myName);
        break;
      case 'error':
        errorEl.textContent = msg.error || 'Ошибка';
        break;
    }
  }

  function connect() {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const query = modKey ? `?mod=${encodeURIComponent(modKey)}` : '';
    ws = new WebSocket(`${proto}://${location.host}/ws${query}`);
    ws.onopen = () => {
      errorEl.textContent = '';
    };
    ws.onmessage = (ev) => {
      let msg;
      try {
        msg = JSON.parse(ev.data);
      } catch {
        return;
      }
      handleServer(msg);
    };
    ws.onclose = () => {
      ws = null;
      setOnline(0);
      clearTimeout(reconnectTimer);
      reconnectTimer = setTimeout(connect, 2000);
    };
    ws.onerror = () => {
      try { ws.close(); } catch { /* ignore */ }
    };
  }

  function applyName() {
    const v = nameInput.value.trim();
    if (!v) {
      nameInput.value = myName;
      return;
    }
    if (v !== myName) {
      localStorage.setItem(LS_NAME, v);
      send({ type: 'name', name: v });
    }
  }

  // Выбранное имя сразу сохраняется в localStorage — даже если пользователь
  // закроет вкладку, не нажав Enter и не уводя фокус с поля.
  nameInput.addEventListener('input', () => {
    const v = nameInput.value.trim();
    if (v) localStorage.setItem(LS_NAME, v);
  });
  nameInput.addEventListener('change', applyName);
  nameInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      applyName();
      nameInput.blur();
    }
  });

  chatForm.addEventListener('submit', (e) => {
    e.preventDefault();
    const text = msgInput.value.trim();
    if (!text) return;
    const payload = {
      type: 'chat',
      text,
      offset: localTzOffset(),
      zone: tzZoneName(),
    };
    if (send(payload)) {
      msgInput.value = '';
      errorEl.textContent = '';
    } else {
      errorEl.textContent = 'Нет соединения с сервером…';
    }
  });

  // Сворачивание чата.
  function setCollapsed(collapsed, persist = true) {
    chatEl.classList.toggle('collapsed', collapsed);
    if (!collapsed) {
      unreadCount = 0;
      updateUnread();
    }
    collapseBtn.textContent = collapsed ? '▴' : '▾';
    const title = collapsed ? 'Развернуть чат' : 'Свернуть чат';
    collapseBtn.title = title;
    collapseBtn.setAttribute('aria-label', title);
    if (persist) localStorage.setItem(LS_COLLAPSED, collapsed ? '1' : '0');
    if (chatEl.classList.contains('dragged')) {
      // После перетаскивания ширина зафиксирована инлайном — пересчитываем её
      // под новое состояние (свёрнутое — по ширине заголовка, развёрнутое — как в CSS).
      chatEl.style.width = collapsed
        ? ''
        : Math.min(window.innerWidth - (window.innerWidth <= 600 ? 16 : 32), 350) + 'px';
    }
    clampChat();
  }

  collapseBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    setCollapsed(!chatEl.classList.contains('collapsed'));
  });

  const collapsedPref = localStorage.getItem(LS_COLLAPSED);
  if (collapsedPref === '1' || (collapsedPref === null && window.innerWidth < 520)) {
    setCollapsed(true, collapsedPref !== null);
  }

  // Перетаскивание чата за заголовок.
  let drag = null;

  function clampChat() {
    if (!chatEl.classList.contains('dragged')) return;
    const rect = chatEl.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const x = Math.max(4, Math.min(rect.left, window.innerWidth - rect.width - 4));
    const y = Math.max(4, Math.min(rect.top, window.innerHeight - rect.height - 4));
    chatEl.style.left = x + 'px';
    chatEl.style.top = y + 'px';
  }

  headerEl.addEventListener('pointerdown', (e) => {
    if (e.target.closest('button, input, a')) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    const rect = chatEl.getBoundingClientRect();
    drag = { dx: e.clientX - rect.left, dy: e.clientY - rect.top };
    chatEl.classList.add('dragged');
    chatEl.style.left = rect.left + 'px';
    chatEl.style.top = rect.top + 'px';
    chatEl.style.width = rect.width + 'px';
    chatEl.style.right = 'auto';
    chatEl.style.bottom = 'auto';
    try { headerEl.setPointerCapture(e.pointerId); } catch { /* ignore */ }
    e.preventDefault();
  });

  headerEl.addEventListener('pointermove', (e) => {
    if (!drag) return;
    const rect = chatEl.getBoundingClientRect();
    const x = Math.max(4, Math.min(e.clientX - drag.dx, window.innerWidth - rect.width - 4));
    const y = Math.max(4, Math.min(e.clientY - drag.dy, window.innerHeight - rect.height - 4));
    chatEl.style.left = x + 'px';
    chatEl.style.top = y + 'px';
  });

  function endDrag(e) {
    if (!drag) return;
    drag = null;
    try { headerEl.releasePointerCapture(e.pointerId); } catch { /* ignore */ }
    clampChat();
  }

  headerEl.addEventListener('pointerup', endDrag);
  headerEl.addEventListener('pointercancel', endDrag);

  let resizeRaf = 0;
  window.addEventListener('resize', () => {
    clampChat();
    cancelAnimationFrame(resizeRaf);
    resizeRaf = requestAnimationFrame(() => {
      layoutAll();
      drawFrame();
      clampChat();
    });
  });

  // ===== Старт =====
  layoutAll();
  drawFrame();
  connect();
  requestAnimationFrame(tick);
})();
