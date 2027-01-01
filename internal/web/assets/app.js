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
  const layout = { top: 0, treeX: 0, textTop: 0, countdownY: -1 };
  let frame = 0;

  // Литеральные \n в тексте превращаем в переносы строк, а \\n — в буквальный \n.
  function decodeNewlines(s) {
    s = String(s ?? '');
    let out = '';
    for (let i = 0; i < s.length; i++) {
      const ch = s[i];
      if (ch === '\\' && i + 1 < s.length) {
        const nx = s[i + 1];
        if (nx === 'n') {
          out += '\n';
          i++;
          continue;
        }
        if (nx === '\\') {
          out += '\\';
          i++;
          continue;
        }
      }
      out += ch;
    }
    return out;
  }

  const MAX_CAPTION_LINES = 8;

  function captionLines() {
    const all = decodeNewlines(vis.text || '').split('\n');
    const maxRows = Math.max(1, Math.min(MAX_CAPTION_LINES, rows - 8 - (vis.countdown ? 1 : 0)));
    if (all.length > maxRows) {
      all.length = maxRows;
    }
    return all.length ? all : [''];
  }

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
    return 1 + captionLines().length + (vis.countdown ? 1 : 0); // пустая строка, строки текста (+ отсчёт)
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
    if (cols < 6) return null;
    const rng = fireworks.rng;
    const edge = 2;
    if (!tree) return edge + rng() * (cols - 1 - 2 * edge);
    const margin = 3;
    // Боковые полосы слева и справа от ёлки.
    const lanes = [];
    const l0 = edge;
    const l1 = treeLeft - margin - 1;
    const r0 = treeRight + margin + 1;
    const r1 = cols - 1 - edge;
    const lw = l1 - l0 + 1 >= 4 ? l1 - l0 + 1 : 0;
    const rw = r1 - r0 + 1 >= 4 ? r1 - r0 + 1 : 0;
    if (lw) lanes.push({ from: l0, width: lw, weight: lw });
    if (rw) lanes.push({ from: r0, width: rw, weight: rw });
    if (!lanes.length) {
      // На узком экране (телефон) ёлка занимает почти всю ширину — пускаем
      // салюты по всему экрану, в том числе поверх ёлки.
      return edge + rng() * Math.max(1, cols - 1 - 2 * edge);
    }
    // Иногда залпы должны быть видны и поверх ёлки, а не только по бокам.
    const treeA = Math.max(edge, treeLeft);
    const treeB = Math.min(cols - 1 - edge, treeRight);
    const tw = treeB - treeA + 1;
    if (tw >= 4) {
      lanes.push({ from: treeA, width: tw, weight: Math.max(4, Math.floor(tw / 2)) });
    }
    let total = 0;
    for (const lane of lanes) total += lane.weight;
    let roll = rng() * total;
    for (const lane of lanes) {
      roll -= lane.weight;
      if (roll <= 0) return lane.from + rng() * (lane.width - 1);
    }
    const last = lanes[lanes.length - 1];
    return last.from + rng() * (last.width - 1);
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

    const lines = captionLines();
    const h = fitHeight();
    tree = genTree(vis, h);
    const treeRows = 1 + tree.h + trunkRows(tree.h);
    layout.countdownY = vis.countdown ? rows - 1 : -1;
    const textBottom = vis.countdown ? rows - 2 : rows - 1;
    layout.textTop = textBottom - (lines.length - 1);
    // На высоких экранах (телефон) центрируем ёлку в свободном месте над подписями.
    layout.top = Math.max(0, Math.floor((layout.textTop - 1 - treeRows) / 2));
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

  // Текст под ёлкой рисуем целиком, а не по клеткам сетки: так браузер сам
  // считает ширину emoji и составных символов, и они не наезжают друг на друга.
  function drawTextLine(str, row, color, bold) {
    if (!str || row < 0 || row >= rows) return;
    const maxW = Math.max(20, vw - 16);
    let size = fontSize;
    let font = bold ? boldFont : regFont;
    ctx.font = font;
    let width = ctx.measureText(str).width;
    if (width > maxW && width > 0) {
      size = Math.max(8, Math.floor((fontSize * maxW) / width));
      font = `${bold ? '700 ' : ''}${size}px ${FONT_STACK}`;
      ctx.font = font;
      width = ctx.measureText(str).width;
    }
    ctx.fillStyle = color;
    ctx.textBaseline = 'top';
    ctx.textAlign = 'left';
    const x = Math.max(0, (vw - width) / 2);
    const y = offY + row * cellH + Math.max(0, (cellH - size) / 2);
    ctx.fillText(str, x, y);
  }

  function drawFrame() {
    resetGrid();
    drawTree();
    drawSnow();
    // Салюты рисуем поверх ёлки и снега, чтобы они были видны и на узких
    // экранах, где ёлка занимает почти всю ширину.
    if (fireworksActive()) drawFireworks();

    const textColor = PALETTE[TEXT_PALETTE[Math.floor(frame / 10) % TEXT_PALETTE.length]];
    const lines = captionLines();
    const countdown = layout.countdownY >= 0 ? countdownText(new Date()) : '';
    const cdColor = PALETTE[COUNTDOWN_PALETTE[Math.floor(frame / 10) % COUNTDOWN_PALETTE.length]];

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
    for (let i = 0; i < lines.length; i++) {
      drawTextLine(lines[i], layout.textTop + i, textColor, true);
    }
    if (countdown) drawTextLine(countdown, layout.countdownY, cdColor, true);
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
  const chatResizeEl = document.getElementById('chatResize');
  const onlineEl = document.getElementById('online');
  const totalEl = document.getElementById('total');
  const messagesEl = document.getElementById('messages');
  const historyLoader = document.getElementById('historyLoader');
  const nameRow = document.getElementById('nameRow');
  const nameInput = document.getElementById('nameInput');
  const settingsNameInput = document.getElementById('settingsNameInput');
  const msgInput = document.getElementById('msgInput');
  const chatForm = document.getElementById('chatForm');
  const micBtn = document.getElementById('micBtn');
  const errorEl = document.getElementById('error');
  const collapseBtn = document.getElementById('collapseBtn');
  const headerEl = document.getElementById('dragHandle');
  const unreadEl = document.getElementById('unread');
  const tzTipEl = document.getElementById('tzTip');
  const wakeEl = document.getElementById('wake');
  const modBtn = document.getElementById('modBtn');
  const modPanel = document.getElementById('modPanel');
  const modSection = document.getElementById('modSection');
  const modTitle = document.getElementById('modTitle');
  const modText = document.getElementById('modText');
  const modFireworks = document.getElementById('modFireworks');
  const modCountdown = document.getElementById('modCountdown');
  const soundEnabledEl = document.getElementById('soundEnabled');
  const micRow = document.getElementById('micRow');
  const micDeviceSelect = document.getElementById('micDevice');
  const fsBtn = document.getElementById('fsBtn');
  const updateNotice = document.getElementById('updateNotice');
  const updateNowBtn = document.getElementById('updateNow');
  const voicePanel = document.getElementById('voicePanel');
  const voiceDot = document.getElementById('voiceDot');
  const voiceStatus = document.getElementById('voiceStatus');
  const voiceLevel = document.getElementById('voiceLevel');
  const voiceLevelFill = document.getElementById('voiceLevelFill');
  const voiceTime = document.getElementById('voiceTime');
  const voicePlayerHost = document.getElementById('voicePlayerHost');
  const voiceStopBtn = document.getElementById('voiceStop');
  const voiceCancelRecBtn = document.getElementById('voiceCancelRec');
  const voiceDeleteBtn = document.getElementById('voiceDelete');
  const voiceRedoBtn = document.getElementById('voiceRedo');
  const voiceSendBtn = document.getElementById('voiceSend');
  const scrollDownBtn = document.getElementById('scrollDown');
  const scrollDownCountEl = document.getElementById('scrollDownCount');
  const replyBar = document.getElementById('replyBar');
  const replyName = document.getElementById('replyName');
  const replyQuote = document.getElementById('replyQuote');
  const replyCancel = document.getElementById('replyCancel');

  const LS_NAME = 'nytree_name';
  const LS_COLLAPSED = 'nytree_chat_collapsed';
  const LS_POS = 'nytree_chat_pos';
  const LS_HEIGHT = 'nytree_chat_height';
  const LS_SOUND = 'nytree_sound';
  const LS_MIC = 'nytree_mic_device';
  const MIN_CHAT_HEIGHT = 160;
  const MIN_CHAT_WIDTH = 240;
  const MAX_CHAT_HEIGHT_MARGIN = 24;

  let customChatHeight = 0;
  let customChatWidth = 0;
  try {
    const savedH = Math.round(Number(localStorage.getItem(LS_HEIGHT)));
    if (Number.isFinite(savedH) && savedH >= MIN_CHAT_HEIGHT) customChatHeight = savedH;
  } catch { /* ignore */ }

  function applyChatHeight() {
    if (chatEl.classList.contains('collapsed') || !customChatHeight) {
      chatEl.style.height = '';
      updateScrollDownButton();
      return;
    }
    const maxH = Math.max(MIN_CHAT_HEIGHT, window.innerHeight - MAX_CHAT_HEIGHT_MARGIN);
    const h = Math.max(MIN_CHAT_HEIGHT, Math.min(customChatHeight, maxH));
    chatEl.style.height = h + 'px';
    updateScrollDownButton();
  }

  function saveChatHeight() {
    if (!customChatHeight) return;
    try { localStorage.setItem(LS_HEIGHT, String(Math.round(customChatHeight))); } catch { /* ignore */ }
  }

  function applyChatWidth() {
    if (chatEl.classList.contains('collapsed')) return;
    if (!customChatWidth) {
      chatEl.style.width = '';
      return;
    }
    const maxW = Math.max(MIN_CHAT_WIDTH, window.innerWidth - 8);
    const w = Math.max(MIN_CHAT_WIDTH, Math.min(customChatWidth, maxW));
    chatEl.style.width = Math.round(w) + 'px';
  }

  const urlParams = new URLSearchParams(location.search);
  const modKey = urlParams.get('mod') || urlParams.get('key') || '';

  let ws = null;
  let myClientId = '';
  let myName = '';
  let savedNameBeforeInit = '';
  try {
    savedNameBeforeInit = (localStorage.getItem(LS_NAME) || '').trim();
  } catch { /* ignore */ }
  let firstRunName = !savedNameBeforeInit;
  let unreadCount = 0;
  let reconnectTimer = null;
  let isModerator = false;
  let totalMessages = 0;
  let oldestId = '';
  let hasMoreHistory = false;
  let historyPending = false;
  let pendingReply = null;
  let newBelowCount = 0;
  let errorTimer = null;
  let rateLimitBase = '';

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

  // ---------- Звук уведомлений (только когда вкладка неактивна) ----------

  let soundEnabled = localStorage.getItem(LS_SOUND) !== '0';
  let audioCtx = null;

  function syncSoundCheckbox() {
    soundEnabledEl.checked = soundEnabled;
  }
  syncSoundCheckbox();

  function ensureAudio() {
    if (!soundEnabled) return null;
    try {
      if (!audioCtx) {
        const AC = window.AudioContext || window.webkitAudioContext;
        if (!AC) return null;
        audioCtx = new AC();
      }
      if (audioCtx.state === 'suspended') {
        const p = audioCtx.resume();
        if (p && p.catch) p.catch(() => {});
      }
      return audioCtx;
    } catch {
      return null;
    }
  }

  function unlockAudio() {
    if (soundEnabled) ensureAudio();
  }
  document.addEventListener('pointerdown', unlockAudio, { passive: true });
  document.addEventListener('keydown', unlockAudio);

  function playNotificationSound() {
    if (!soundEnabled) return;
    const ac = ensureAudio();
    if (!ac) return;
    try {
      const now = ac.currentTime + 0.01;
      const notes = [
        { f: 880, at: 0, dur: 0.14 },
        { f: 1320, at: 0.11, dur: 0.22 },
      ];
      for (const n of notes) {
        const osc = ac.createOscillator();
        const gain = ac.createGain();
        osc.type = 'sine';
        osc.frequency.setValueAtTime(n.f, now + n.at);
        gain.gain.setValueAtTime(0.0001, now + n.at);
        gain.gain.exponentialRampToValueAtTime(0.14, now + n.at + 0.02);
        gain.gain.exponentialRampToValueAtTime(0.0001, now + n.at + n.dur);
        osc.connect(gain).connect(ac.destination);
        osc.start(now + n.at);
        osc.stop(now + n.at + n.dur + 0.02);
      }
    } catch { /* ignore */ }
  }

  soundEnabledEl.addEventListener('change', () => {
    soundEnabled = soundEnabledEl.checked;
    localStorage.setItem(LS_SOUND, soundEnabled ? '1' : '0');
    if (soundEnabled) unlockAudio();
  });

  function setOnline(n) {
    if (n > 0) onlineEl.textContent = `в сети: ${n}`;
    else onlineEl.textContent = 'подключение…';
  }

  // Счётчик всех сообщений в шапке чата.
  function setTotal(n) {
    totalMessages = Math.max(0, Math.floor(Number(n) || 0));
    totalEl.textContent = String(totalMessages);
    totalEl.title = `Всего сообщений: ${totalMessages}`;
  }
  setTotal(0);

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
  messagesEl.addEventListener('scroll', () => {
    hideTzTip();
    if (isNearBottom() && newBelowCount > 0) newBelowCount = 0;
    updateScrollDownButton();
    maybeLoadEarlier();
  });
  window.addEventListener('resize', hideTzTip);

  function fmtVoiceClock(sec) {
    let s = Math.floor(Number(sec) || 0);
    if (!Number.isFinite(s) || s < 0) s = 0;
    const m = Math.floor(s / 60);
    const r = s % 60;
    return `${m}:${String(r).padStart(2, '0')}`;
  }

  const WAVE_BARS = 48;
  let decodeAudioCtx = null;

  function computeWaveformPeaks(buffer) {
    const bars = WAVE_BARS;
    const peaks = new Float32Array(bars);
    const len = buffer.length;
    if (!len) return peaks;
    const channels = [];
    const chCount = Math.min(buffer.numberOfChannels || 1, 2);
    for (let c = 0; c < chCount; c++) channels.push(buffer.getChannelData(c));
    for (let i = 0; i < bars; i++) {
      const start = Math.floor((i / bars) * len);
      const end = Math.max(start + 1, Math.min(len, Math.floor(((i + 1) / bars) * len)));
      const step = Math.max(1, Math.floor((end - start) / 256));
      let sum = 0;
      let count = 0;
      for (let j = start; j < end; j += step) {
        for (const ch of channels) {
          const v = ch[j] || 0;
          sum += v * v;
          count++;
        }
      }
      peaks[i] = count ? Math.sqrt(sum / count) : 0;
    }
    let max = 0;
    for (let i = 0; i < bars; i++) if (peaks[i] > max) max = peaks[i];
    if (max > 1e-6) {
      for (let i = 0; i < bars; i++) {
        peaks[i] = Math.sqrt(Math.max(0, Math.min(1, peaks[i] / max)));
      }
    } else {
      peaks.fill(0);
    }
    return peaks;
  }

  function decodeAudioBuffer(arrayBuffer) {
    return new Promise((resolve, reject) => {
      try {
        if (!decodeAudioCtx) {
          const OAC = window.OfflineAudioContext || window.webkitOfflineAudioContext;
          const AC = window.AudioContext || window.webkitAudioContext;
          if (OAC) decodeAudioCtx = new OAC(1, 1, 44100);
          else if (AC) decodeAudioCtx = new AC();
          else {
            reject(new Error('no audio context'));
            return;
          }
        }
        const copy = arrayBuffer.slice(0);
        let settled = false;
        const ok = (buffer) => {
          if (settled) return;
          settled = true;
          resolve(buffer);
        };
        const fail = (err) => {
          if (settled) return;
          settled = true;
          reject(err || new Error('decode failed'));
        };
        const p = decodeAudioCtx.decodeAudioData(copy, ok, fail);
        // В новых браузерах decodeAudioData возвращает Promise, который тоже
        // отклоняется при ошибке — гасим его, чтобы не было unhandled rejection.
        if (p && typeof p.then === 'function') p.then(ok, fail);
      } catch (err) {
        reject(err);
      }
    });
  }

  function readVoiceSource(source) {
    if (source && source.blob) {
      if (typeof source.blob.arrayBuffer === 'function') return source.blob.arrayBuffer();
      return new Promise((resolve, reject) => {
        const fr = new FileReader();
        fr.onload = () => resolve(fr.result);
        fr.onerror = () => reject(fr.error || new Error('read failed'));
        fr.readAsArrayBuffer(source.blob);
      });
    }
    if (source && source.url && typeof fetch === 'function') {
      return fetch(source.url, { cache: 'force-cache' }).then((r) => {
        if (!r.ok) throw new Error('http');
        return r.arrayBuffer();
      });
    }
    return Promise.reject(new Error('no voice source'));
  }

  let voicePlayCtx = null;
  let activeVoicePlayer = null;

  function ensureVoicePlayCtx() {
    try {
      if (!voicePlayCtx) {
        const AC = window.AudioContext || window.webkitAudioContext;
        if (!AC) return null;
        voicePlayCtx = new AC();
      }
      if (voicePlayCtx.state === 'suspended') {
        const p = voicePlayCtx.resume();
        if (p && p.catch) p.catch(() => {});
      }
      return voicePlayCtx;
    } catch {
      voicePlayCtx = null;
      return null;
    }
  }

  function setupVoicePlayer(source, play, wave, canvas, durEl, knownDuration, onDuration) {
    let duration = Number.isFinite(knownDuration) && knownDuration > 0 ? knownDuration : 0;
    let dragging = false;
    let peaks = null;
    let buffer = null; // декодированный AudioBuffer для воспроизведения
    let playing = false;
    let offset = 0;
    let sourceNode = null;
    let startCtxTime = 0;
    let startOffset = 0;
    let destroyed = false;
    let rafId = 0;
    let waveformPromise = null;
    let playbackPromise = null;
    let wantPlayback = false;
    let playLoading = false;
    let ctrl = null;

    const getDur = () => {
      if (duration > 0) return duration;
      if (buffer && Number.isFinite(buffer.duration) && buffer.duration > 0) return buffer.duration;
      return 0;
    };
    const getCurrent = () => {
      const d = getDur();
      if (playing && voicePlayCtx) {
        const cur = startOffset + (voicePlayCtx.currentTime - startCtxTime);
        return Math.max(0, Math.min(d > 0 ? d : cur, cur));
      }
      return offset;
    };
    const drawWave = () => {
      const rect = canvas.getBoundingClientRect();
      if (!rect.width || !rect.height) return;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const w = Math.max(1, Math.round(rect.width * dpr));
      const h = Math.max(1, Math.round(rect.height * dpr));
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      const cctx = canvas.getContext('2d');
      if (!cctx) return;
      cctx.clearRect(0, 0, w, h);
      const bars = peaks ? peaks.length : WAVE_BARS;
      const d = getDur();
      const cur = getCurrent();
      const prog = d > 0 ? Math.max(0, Math.min(1, cur / d)) : 0;
      const gap = Math.max(1 * dpr, (w / bars) * 0.28);
      const barW = Math.max(1 * dpr, (w - gap * (bars - 1)) / bars);
      const minH = Math.max(2 * dpr, h * 0.12);
      const maxH = h - 2 * dpr;
      for (let i = 0; i < bars; i++) {
        let amp = 0.24;
        if (peaks) amp = Math.max(0.06, Math.min(1, peaks[i]));
        const bh = Math.max(minH, amp * maxH);
        const x = i * (barW + gap);
        const y = (h - bh) / 2;
        cctx.fillStyle = (i + 0.5) / bars <= prog ? '#7bd88f' : 'rgba(255,255,255,0.30)';
        if (cctx.roundRect) {
          cctx.beginPath();
          cctx.roundRect(x, y, barW, bh, Math.min(barW / 2, 2 * dpr));
          cctx.fill();
        } else {
          cctx.fillRect(x, y, barW, bh);
        }
      }
    };
    const render = () => {
      const d = getDur();
      const cur = getCurrent();
      const ratio = d > 0 ? Math.max(0, Math.min(1, cur / d)) : 0;
      durEl.textContent = `${fmtVoiceClock(cur)} / ${fmtVoiceClock(d)}`;
      wave.setAttribute('aria-valuenow', String(Math.round(ratio * 100)));
      wave.setAttribute('aria-valuetext', `${fmtVoiceClock(cur)} из ${fmtVoiceClock(d)}`);
      drawWave();
    };
    const stopLoop = () => {
      if (rafId) {
        cancelAnimationFrame(rafId);
        rafId = 0;
      }
    };
    const loop = () => {
      if (destroyed || !playing) {
        rafId = 0;
        return;
      }
      render();
      rafId = requestAnimationFrame(loop);
    };
    const startLoop = () => {
      if (!destroyed && playing && !rafId) rafId = requestAnimationFrame(loop);
    };
    const stopSource = () => {
      if (!sourceNode) return;
      const s = sourceNode;
      sourceNode = null;
      s.onended = null;
      try { s.stop(); } catch { /* ignore */ }
      try { s.disconnect(); } catch { /* ignore */ }
    };
    const updatePlayUI = () => {
      play.textContent = playing ? '⏸' : '▶';
      const title = playing ? 'Пауза' : 'Прослушать';
      play.title = title;
      play.setAttribute('aria-label', title);
    };
    const loadWaveform = () => {
      if (waveformPromise) return waveformPromise;
      waveformPromise = readVoiceSource(source)
        .then((ab) => decodeAudioBuffer(ab))
        .then((buf) => {
          if (destroyed) return;
          if (Number.isFinite(buf.duration) && buf.duration > 0) {
            duration = buf.duration;
            if (onDuration) onDuration(duration);
          }
          peaks = computeWaveformPeaks(buf);
          if (wantPlayback) buffer = buf;
          render();
        })
        .catch(() => {})
        .finally(() => { waveformPromise = null; });
      return waveformPromise;
    };
    const ensurePlayBuffer = () => {
      if (buffer) return Promise.resolve(buffer);
      if (playbackPromise) return playbackPromise;
      playbackPromise = readVoiceSource(source)
        .then((ab) => decodeAudioBuffer(ab))
        .then((buf) => {
          if (destroyed) throw new Error('destroyed');
          buffer = buf;
          if (Number.isFinite(buf.duration) && buf.duration > 0) {
            duration = buf.duration;
            if (onDuration) onDuration(duration);
          }
          if (!peaks) peaks = computeWaveformPeaks(buf);
          render();
          return buf;
        })
        .finally(() => { playbackPromise = null; });
      return playbackPromise;
    };
    const startAt = (pos) => {
      if (!buffer || !voicePlayCtx || destroyed) return false;
      const ctx = voicePlayCtx;
      if (ctx.state === 'suspended') {
        const p = ctx.resume();
        if (p && p.catch) p.catch(() => {});
      }
      stopSource();
      const d = getDur();
      let at = Math.max(0, Math.min(d > 0 ? d : 0, pos));
      if (d > 0 && at >= d - 0.005) at = Math.max(0, d - 0.01);
      const src = ctx.createBufferSource();
      src.buffer = buffer;
      src.connect(ctx.destination);
      sourceNode = src;
      startOffset = at;
      offset = at;
      startCtxTime = ctx.currentTime;
      playing = true;
      src.onended = () => {
        if (sourceNode !== src) return;
        sourceNode = null;
        playing = false;
        offset = getDur();
        stopLoop();
        updatePlayUI();
        render();
        if (activeVoicePlayer === ctrl) activeVoicePlayer = null;
      };
      try {
        src.start(0, at);
      } catch {
        sourceNode = null;
        playing = false;
        return false;
      }
      return true;
    };
    const pause = () => {
      if (!playing) return;
      offset = getCurrent();
      playing = false;
      stopSource();
      stopLoop();
      updatePlayUI();
      render();
    };
    const releaseBuffer = () => {
      if (playing) pause();
      buffer = null;
      playbackPromise = null;
    };
    const seekTo = (pos) => {
      const d = getDur();
      if (d <= 0) return;
      const p = Math.max(0, Math.min(d, pos));
      if (playing) {
        if (p >= d - 0.005) {
          offset = d;
          playing = false;
          stopSource();
          stopLoop();
          updatePlayUI();
          render();
          return;
        }
        if (!startAt(p)) {
          playing = false;
          offset = p;
          stopLoop();
          updatePlayUI();
        }
      } else {
        offset = p;
      }
      render();
    };
    const togglePlay = async () => {
      if (playing) {
        pause();
        return;
      }
      if (playLoading) return;
      const ctx = ensureVoicePlayCtx();
      if (!ctx) return;
      playLoading = true;
      wantPlayback = true;
      try {
        if (activeVoicePlayer && activeVoicePlayer !== ctrl) {
          activeVoicePlayer.pause();
          activeVoicePlayer.releaseBuffer();
        }
        if (!buffer) {
          if (waveformPromise) await waveformPromise;
          if (!buffer) await ensurePlayBuffer();
        }
        if (destroyed || !buffer) return;
        activeVoicePlayer = ctrl;
        let pos = offset;
        const d = getDur();
        if (d > 0 && pos >= d - 0.005) pos = 0;
        if (!startAt(pos)) return;
        updatePlayUI();
        render();
        startLoop();
      } catch {
        playing = false;
        updatePlayUI();
        render();
      } finally {
        playLoading = false;
      }
    };
    play.addEventListener('click', () => { togglePlay(); });
    const seekFromClientX = (clientX) => {
      const rect = wave.getBoundingClientRect();
      const d = getDur();
      if (!d || rect.width <= 0) return;
      const frac = Math.max(0, Math.min(1, (clientX - rect.left) / rect.width));
      seekTo(frac * d);
    };
    wave.addEventListener('pointerdown', (e) => {
      if (e.pointerType === 'mouse' && e.button !== 0) return;
      dragging = true;
      try { wave.setPointerCapture(e.pointerId); } catch { /* ignore */ }
      seekFromClientX(e.clientX);
      e.preventDefault();
      e.stopPropagation();
    });
    wave.addEventListener('pointermove', (e) => {
      if (!dragging) return;
      seekFromClientX(e.clientX);
    });
    const endSeek = (e) => {
      if (!dragging) return;
      dragging = false;
      try {
        if (e && e.pointerId !== undefined) wave.releasePointerCapture(e.pointerId);
      } catch { /* ignore */ }
      render();
    };
    wave.addEventListener('pointerup', endSeek);
    wave.addEventListener('pointercancel', endSeek);
    wave.addEventListener('keydown', (e) => {
      const d = getDur();
      if (!d) return;
      let changed = true;
      const step = Math.max(0.5, d * 0.05);
      if (e.key === 'ArrowRight' || e.key === 'ArrowUp') {
        seekTo(getCurrent() + step);
      } else if (e.key === 'ArrowLeft' || e.key === 'ArrowDown') {
        seekTo(getCurrent() - step);
      } else if (e.key === 'Home') {
        seekTo(0);
      } else if (e.key === 'End') {
        seekTo(d);
      } else {
        changed = false;
      }
      if (changed) {
        e.preventDefault();
        render();
      }
    });
    let ro = null;
    const onResize = () => drawWave();
    if (window.ResizeObserver) {
      ro = new ResizeObserver(onResize);
      ro.observe(wave);
    } else {
      window.addEventListener('resize', onResize);
    }
    if (source && (source.blob || source.url)) loadWaveform();
    requestAnimationFrame(() => { if (!destroyed) render(); });
    render();
    ctrl = {
      getDuration: getDur,
      getCurrentTime: getCurrent,
      setPeaks(p) {
        peaks = p;
        drawWave();
      },
      pause,
      releaseBuffer,
      destroy() {
        if (destroyed) return;
        destroyed = true;
        if (activeVoicePlayer === ctrl) activeVoicePlayer = null;
        stopLoop();
        stopSource();
        playing = false;
        buffer = null;
        peaks = null;
        if (ro) ro.disconnect();
        else window.removeEventListener('resize', onResize);
      },
    };
    return ctrl;
  }

  function createVoicePlayer(source, knownDuration, onDuration) {
    const el = document.createElement('div');
    el.className = 'voice-player';
    const play = document.createElement('button');
    play.type = 'button';
    play.className = 'voice-play';
    play.textContent = '▶';
    play.title = 'Прослушать';
    play.setAttribute('aria-label', 'Прослушать');
    const wave = document.createElement('div');
    wave.className = 'voice-wave';
    wave.tabIndex = 0;
    wave.setAttribute('role', 'slider');
    wave.setAttribute('aria-label', 'Позиция воспроизведения');
    wave.setAttribute('aria-valuemin', '0');
    wave.setAttribute('aria-valuemax', '100');
    wave.setAttribute('aria-valuenow', '0');
    const canvas = document.createElement('canvas');
    canvas.className = 'voice-wave-canvas';
    wave.append(canvas);
    const durEl = document.createElement('span');
    durEl.className = 'voice-dur';
    el.append(play, wave, durEl);
    const ctrl = setupVoicePlayer(source, play, wave, canvas, durEl, knownDuration, onDuration);
    const player = {
      el,
      ctrl,
      destroyed: false,
      destroy() {
        if (player.destroyed) return;
        player.destroyed = true;
        ctrl.destroy();
      },
    };
    return player;
  }

  function fmtMsgTime(d, now = new Date()) {
    if (Number.isNaN(d.getTime())) return '';
    const hms = `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`;
    const sameDay = d.getFullYear() === now.getFullYear() &&
      d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
    if (sameDay) return hms;
    const dm = `${pad2(d.getDate())}.${pad2(d.getMonth() + 1)}`;
    if (d.getFullYear() === now.getFullYear()) return `${dm} ${hms}`;
    return `${dm}.${d.getFullYear()} ${hms}`;
  }

  function sliceGraphemes(str, max) {
    str = String(str ?? '');
    try {
      if (window.Intl && Intl.Segmenter) {
        const seg = new Intl.Segmenter('ru', { granularity: 'grapheme' });
        let out = '';
        let n = 0;
        for (const part of seg.segment(str)) {
          if (n >= max) return out + '…';
          out += part.segment;
          n++;
        }
        return out;
      }
    } catch { /* ignore */ }
    const chars = Array.from(str);
    return chars.length > max ? chars.slice(0, max).join('') + '…' : str;
  }

  function selectedQuoteFrom(item) {
    const sel = window.getSelection ? window.getSelection() : null;
    if (!sel || sel.isCollapsed || !sel.rangeCount) return '';
    const textEl = item.querySelector('.msg-text');
    if (!textEl) return '';
    const range = sel.getRangeAt(0);
    if (!textEl.contains(range.startContainer) || !textEl.contains(range.endContainer)) return '';
    return sel.toString().trim();
  }

  function startReply(m, quote) {
    if (!m || !m.id) return;
    const q = String(quote || '').trim();
    pendingReply = { id: m.id, name: m.name || '', quote: q };
    replyName.textContent = m.name ? `— ${m.name}` : '';
    if (q) {
      replyQuote.textContent = sliceGraphemes(q, 140);
    } else {
      const txt = decodeNewlines(m.text || '');
      if (txt) replyQuote.textContent = sliceGraphemes(txt, 140);
      else if (m.voice && m.voice.id) replyQuote.textContent = '🎤 Голосовое сообщение';
      else replyQuote.textContent = 'Сообщение';
    }
    replyBar.hidden = false;
    msgInput.focus();
    maybeReload();
  }

  function clearPendingReply() {
    if (!pendingReply && replyBar.hidden) return;
    pendingReply = null;
    replyBar.hidden = true;
    replyName.textContent = '';
    replyQuote.textContent = '';
  }

  replyCancel.addEventListener('click', (e) => {
    e.stopPropagation();
    clearPendingReply();
    maybeReload();
  });

  function refreshMessageTimes() {
    const now = new Date();
    for (const el of messagesEl.querySelectorAll('.msg-time[data-ts]')) {
      el.textContent = fmtMsgTime(new Date(el.dataset.ts), now);
    }
  }
  setInterval(refreshMessageTimes, 30000);

  function buildMessageEl(m) {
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
    if (m.ts) time.dataset.ts = m.ts;
    time.textContent = fmtMsgTime(d);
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

    if (m.id) {
      const actions = document.createElement('span');
      actions.className = 'msg-actions';

      const reply = document.createElement('button');
      reply.type = 'button';
      reply.className = 'msg-reply';
      reply.textContent = '↩';
      reply.title = 'Ответить';
      reply.setAttribute('aria-label', 'Ответить');
      let lastQuote = '';
      // Выделение может сброситься при нажатии на кнопку, поэтому запоминаем
      // выделенный фрагмент ещё до клика.
      reply.addEventListener('pointerdown', () => {
        lastQuote = selectedQuoteFrom(item);
      });
      reply.addEventListener('click', (e) => {
        e.stopPropagation();
        const cur = selectedQuoteFrom(item) || lastQuote;
        lastQuote = '';
        const sel = window.getSelection ? window.getSelection() : null;
        if (sel && sel.removeAllRanges) {
          try { sel.removeAllRanges(); } catch { /* ignore */ }
        }
        startReply(m, cur);
      });
      actions.append(reply);

      // Кнопка удаления — только у модератора (клиент с ключом из URL).
      if (isModerator) {
        const del = document.createElement('button');
        del.type = 'button';
        del.className = 'msg-delete';
        del.textContent = '×';
        del.title = 'Удалить сообщение';
        del.setAttribute('aria-label', 'Удалить сообщение');
        del.addEventListener('click', (e) => {
          e.stopPropagation();
          if (!send({ type: 'delete', id: m.id })) {
            setChatError('Нет соединения с сервером…');
          }
        });
        actions.append(del);
      }
      head.append(actions);
    }

    item.append(head);

    if (m.reply && m.reply.id) {
      const quote = document.createElement('button');
      quote.type = 'button';
      quote.className = 'msg-quote';
      quote.title = 'Перейти к сообщению';
      const qAuthor = document.createElement('span');
      qAuthor.className = 'msg-quote-author';
      qAuthor.textContent = `↩ ${m.reply.name || '…'}`;
      const qText = document.createElement('span');
      qText.className = 'msg-quote-text';
      qText.textContent = m.reply.text ? decodeNewlines(m.reply.text) : '🎤 Голосовое сообщение';
      quote.append(qAuthor, qText);
      quote.addEventListener('click', (e) => {
        e.stopPropagation();
        jumpToMessage(m.reply.id);
      });
      item.append(quote);
    }

    const txt = decodeNewlines(m.text || '');
    if (txt) {
      const text = document.createElement('div');
      text.className = 'msg-text';
      text.textContent = txt;
      item.append(text);
    }

    if (m.voice && m.voice.id) {
      const voiceSrc = `/api/voice/${encodeURIComponent(m.voice.id)}`;
      const vp = createVoicePlayer({ url: voiceSrc }, m.voice.duration);
      const voiceWrap = document.createElement('div');
      voiceWrap.className = 'msg-voice';
      voiceWrap.append(vp.el);
      item.append(voiceWrap);
      item._voicePlayer = vp;
    }

    return item;
  }

  const NEAR_BOTTOM_PX = 40;

  function distanceFromBottom() {
    return messagesEl.scrollHeight - messagesEl.scrollTop - messagesEl.clientHeight;
  }

  function isNearBottom() {
    return distanceFromBottom() <= NEAR_BOTTOM_PX;
  }

  function updateScrollDownButton() {
    const show = distanceFromBottom() > NEAR_BOTTOM_PX;
    scrollDownBtn.hidden = !show;
    if (newBelowCount > 0) {
      scrollDownCountEl.hidden = false;
      scrollDownCountEl.textContent = newBelowCount > 99 ? '99+' : String(newBelowCount);
      scrollDownBtn.title = `Вниз (новых: ${newBelowCount})`;
      scrollDownBtn.setAttribute('aria-label', `Вниз, новых сообщений: ${newBelowCount}`);
    } else {
      scrollDownCountEl.hidden = true;
      scrollDownCountEl.textContent = '';
      scrollDownBtn.title = 'Вниз';
      scrollDownBtn.setAttribute('aria-label', 'Вниз');
    }
  }

  function scrollMessagesToBottom(smooth = false) {
    newBelowCount = 0;
    if (smooth) {
      messagesEl.scrollTo({ top: messagesEl.scrollHeight, behavior: 'smooth' });
    } else {
      messagesEl.scrollTop = messagesEl.scrollHeight;
    }
    updateScrollDownButton();
  }

  scrollDownBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    scrollMessagesToBottom(true);
  });

  function jumpToMessage(id) {
    let target = null;
    for (const el of messagesEl.querySelectorAll('.msg')) {
      if (el.dataset.id === id) {
        target = el;
        break;
      }
    }
    if (!target) return;
    const mr = messagesEl.getBoundingClientRect();
    const tr = target.getBoundingClientRect();
    const top = messagesEl.scrollTop + (tr.top - mr.top) -
      Math.max(8, (messagesEl.clientHeight - tr.height) / 2);
    messagesEl.scrollTo({ top: Math.max(0, top), behavior: 'smooth' });
    target.classList.remove('msg-flash');
    void target.offsetWidth;
    target.classList.add('msg-flash');
    clearTimeout(target._flashTimer);
    target._flashTimer = setTimeout(() => {
      target.classList.remove('msg-flash');
      target._flashTimer = null;
    }, 1600);
  }

  function addMessage(m, scroll = true) {
    // Убираем заглушку «Пока тихо…», как только появилось настоящее сообщение.
    const hint = messagesEl.querySelector('.msg.system');
    if (hint) hint.remove();
    const wasNear = isNearBottom();
    messagesEl.append(buildMessageEl(m));
    if (scroll) {
      if (wasNear) {
        scrollMessagesToBottom();
      } else {
        newBelowCount++;
        updateScrollDownButton();
      }
    } else {
      updateScrollDownButton();
    }
  }

  const LOAD_EARLIER_PX = 80;

  function updateHistoryLoader() {
    historyLoader.hidden = !historyPending;
  }

  function requestEarlier() {
    if (!hasMoreHistory || !oldestId || historyPending) return false;
    historyPending = true;
    updateHistoryLoader();
    if (!send({ type: 'history', before: oldestId })) {
      historyPending = false;
      updateHistoryLoader();
      setChatError('Нет соединения с сервером…');
      return false;
    }
    return true;
  }

  function maybeLoadEarlier() {
    if (!hasMoreHistory || !oldestId || historyPending) return;
    if (chatEl.classList.contains('collapsed')) return;
    if (messagesEl.clientHeight <= 0) return;
    if (messagesEl.scrollTop > LOAD_EARLIER_PX) return;
    requestEarlier();
  }

  function prependHistory(list) {
    if (!Array.isArray(list) || !list.length) return;
    const hint = messagesEl.querySelector('.msg.system');
    if (hint) hint.remove();
    const prevHeight = messagesEl.scrollHeight;
    const prevTop = messagesEl.scrollTop;
    const firstId = list[0] && list[0].id ? list[0].id : oldestId;
    const frag = document.createDocumentFragment();
    for (const m of list) frag.append(buildMessageEl(m));
    messagesEl.insertBefore(frag, messagesEl.firstChild);
    if (firstId) oldestId = firstId;
    // Сохраняем позицию чтения: новые старые сообщения не должны «дёргать» ленту.
    messagesEl.scrollTop = prevTop + (messagesEl.scrollHeight - prevHeight);
    updateScrollDownButton();
  }

  function firstMessageId() {
    const el = messagesEl.querySelector('.msg[data-id]');
    return el && el.dataset.id ? el.dataset.id : '';
  }

  function removeMessageById(id) {
    if (!id) return false;
    let removed = false;
    for (const el of Array.from(messagesEl.querySelectorAll('.msg'))) {
      if (el.dataset.id === id) {
        if (el._voicePlayer) {
          try { el._voicePlayer.destroy(); } catch { /* ignore */ }
        }
        el.remove();
        removed = true;
      }
    }
    if (removed) {
      if (pendingReply && pendingReply.id === id) clearPendingReply();
      if (!messagesEl.querySelector('.msg')) {
        addSystem('Пока тихо — напишите первое сообщение!');
      }
      if (oldestId === id) {
        oldestId = firstMessageId();
        updateHistoryLoader();
      }
      updateScrollDownButton();
    }
    return removed;
  }

  function addSystem(text) {
    const item = document.createElement('div');
    item.className = 'msg system';
    item.textContent = text;
    messagesEl.append(item);
    scrollMessagesToBottom();
  }

  function send(obj) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(obj));
      return true;
    }
    return false;
  }

  // ---------- Настройки: панель модератора и настройки чата для всех ----------

  function syncModPanel() {
    modFireworks.checked = !!vis.fireworks;
    modCountdown.checked = !!vis.countdown;
    if (document.activeElement !== modTitle) modTitle.value = vis.title || '';
    if (document.activeElement !== modText) modText.value = vis.text || '';
    soundEnabledEl.checked = soundEnabled;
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
      setChatError('Нет соединения с сервером…');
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
    if (!modPanel.hidden) {
      syncModPanel();
      refreshMicDevices();
    }
  });
  modFireworks.addEventListener('change', () => sendSettings({ fireworks: modFireworks.checked }));
  modCountdown.addEventListener('change', () => sendSettings({ countdown: modCountdown.checked }));
  modTitle.addEventListener('input', () => queueSetting('title', modTitle));
  modText.addEventListener('input', () => queueSetting('text', modText));

  function stopErrorTimer() {
    if (errorTimer) {
      clearInterval(errorTimer);
      errorTimer = null;
    }
    rateLimitBase = '';
  }

  function clearChatError() {
    stopErrorTimer();
    errorEl.textContent = '';
  }

  function setChatError(text) {
    stopErrorTimer();
    errorEl.textContent = text;
  }

  function rateLimitBaseText(msg) {
    let text = String(msg.error || 'Слишком часто!');
    text = text.replace(/\s*Повторите через\s+\d+\s*с\.?\s*$/i, '').trim();
    return text || 'Слишком часто!';
  }

  function startRateLimitCountdown(base, waitSeconds) {
    stopErrorTimer();
    rateLimitBase = base;
    let left = Math.max(1, Math.floor(Number(waitSeconds) || 1));
    const render = () => {
      if (left <= 0) {
        clearChatError();
        return;
      }
      errorEl.textContent = `${rateLimitBase} Повторите через ${left} с.`;
      left--;
    };
    render();
    errorTimer = setInterval(render, 1000);
  }

  function handleServer(msg) {
    switch (msg.type) {
      case 'init': {
        checkServerVersion(msg.version);
        myClientId = msg.clientId || '';
        myName = msg.name || '';
        isModerator = !!msg.moderator;
        modSection.hidden = !isModerator;
        if (msg.config) applyVisualConfig(msg.config);
        let saved = (localStorage.getItem(LS_NAME) || '').trim();
        if (!saved && myName) {
          // Запоминаем и случайно выданное имя, чтобы оно не менялось при перезагрузке.
          saved = myName;
          localStorage.setItem(LS_NAME, myName);
        }
        setNameInputs(saved || myName);
        if (saved && saved !== myName) send({ type: 'name', name: saved });
        nameRow.hidden = !firstRunName;
        unreadCount = 0;
        updateUnread();
        for (const el of Array.from(messagesEl.querySelectorAll('.msg'))) {
          if (el._voicePlayer) {
            try { el._voicePlayer.destroy(); } catch { /* ignore */ }
          }
        }
        messagesEl.textContent = '';
        const history = Array.isArray(msg.history) ? msg.history : [];
        oldestId = history.length && history[0].id ? history[0].id : '';
        hasMoreHistory = !!msg.hasMore && !!oldestId;
        historyPending = false;
        setTotal(typeof msg.total === 'number' ? msg.total : history.length);
        history.forEach((m) => addMessage(m, false));
        if (!history.length) addSystem('Пока тихо — напишите первое сообщение!');
        updateHistoryLoader();
        newBelowCount = 0;
        messagesEl.scrollTop = messagesEl.scrollHeight;
        updateScrollDownButton();
        maybeLoadEarlier();
        setOnline(msg.online || 0);
        break;
      }
      case 'presence':
        setOnline(msg.online || 0);
        break;
      case 'history':
        historyPending = false;
        if (Array.isArray(msg.messages) && msg.messages.length) {
          prependHistory(msg.messages);
        }
        if (typeof msg.total === 'number') setTotal(msg.total);
        hasMoreHistory = !!msg.hasMore && !!(msg.messages && msg.messages.length);
        updateHistoryLoader();
        maybeLoadEarlier();
        break;
      case 'chat':
        if (msg.message) {
          const own = !!(msg.clientId && myClientId && msg.clientId === myClientId);
          if (own) {
            addMessage(msg.message, false);
            scrollMessagesToBottom();
          } else {
            addMessage(msg.message);
          }
          if (typeof msg.total === 'number') setTotal(msg.total);
          else setTotal(totalMessages + 1);
          if (!own) {
            if (chatEl.classList.contains('collapsed')) {
              unreadCount++;
              updateUnread();
            }
            if (document.hidden) {
              hiddenUnread++;
              startTitleBlink();
              renderBlinkTitle();
              playNotificationSound();
            }
          }
        }
        break;
      case 'delete': {
        const removed = removeMessageById(msg.id);
        if (typeof msg.total === 'number') setTotal(msg.total);
        else if (removed) setTotal(totalMessages - 1);
        break;
      }
      case 'settings':
        if (msg.config) applyVisualConfig(msg.config);
        break;
      case 'name':
        myName = msg.name || myName;
        setNameInputs(myName);
        localStorage.setItem(LS_NAME, myName);
        break;
      case 'error':
        if (msg.code === 'rate_limit' && Number.isFinite(Number(msg.retryAfter))) {
          startRateLimitCountdown(rateLimitBaseText(msg), Number(msg.retryAfter));
        } else {
          setChatError(msg.error || 'Ошибка');
        }
        if (msg.code === 'voice_not_found') {
          resetVoice();
        }
        break;
    }
  }

  function connect() {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const query = modKey ? `?mod=${encodeURIComponent(modKey)}` : '';
    ws = new WebSocket(`${proto}://${location.host}/ws${query}`);
    ws.onopen = () => {
      clearChatError();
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
      historyPending = false;
      updateHistoryLoader();
      setOnline(0);
      clearTimeout(reconnectTimer);
      reconnectTimer = setTimeout(connect, 2000);
    };
    ws.onerror = () => {
      try { ws.close(); } catch { /* ignore */ }
    };
  }

  function setNameInputs(value) {
    if (nameInput.value !== value) nameInput.value = value;
    if (settingsNameInput.value !== value) settingsNameInput.value = value;
  }

  function otherNameInput(input) {
    return input === nameInput ? settingsNameInput : nameInput;
  }

  function finishNameOnboarding() {
    if (!firstRunName) return;
    firstRunName = false;
    nameRow.hidden = true;
  }

  function applyNameFrom(input) {
    const v = input.value.trim();
    if (!v) {
      input.value = myName;
      setNameInputs(myName);
      return;
    }
    if (input.value !== v) input.value = v;
    const other = otherNameInput(input);
    if (other.value !== v) other.value = v;
    if (v !== myName) {
      myName = v;
      localStorage.setItem(LS_NAME, v);
      send({ type: 'name', name: v });
    }
    if (input === settingsNameInput) finishNameOnboarding();
  }

  // Выбранное имя сразу сохраняется в localStorage — даже если пользователь
  // закроет вкладку, не нажав Enter и не уводя фокус с поля.
  for (const input of [nameInput, settingsNameInput]) {
    input.addEventListener('input', () => {
      const v = input.value.trim();
      if (v) localStorage.setItem(LS_NAME, v);
      const other = otherNameInput(input);
      if (other.value !== input.value) other.value = input.value;
    });
    input.addEventListener('change', () => applyNameFrom(input));
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        applyNameFrom(input);
        input.blur();
      }
    });
  }

  nameInput.addEventListener('blur', () => {
    if (!firstRunName) return;
    applyNameFrom(nameInput);
    finishNameOnboarding();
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
    if (pendingReply) payload.reply = { id: pendingReply.id, text: pendingReply.quote || '' };
    if (send(payload)) {
      clearPendingReply();
      finishNameOnboarding();
      msgInput.value = '';
      syncMicButton();
      clearChatError();
      maybeReload();
    } else {
      setChatError('Нет соединения с сервером…');
    }
  });

  function syncMicButton() {
    micBtn.hidden = msgInput.value.trim() !== '';
  }

  msgInput.addEventListener('input', () => {
    syncMicButton();
    maybeReload();
  });
  syncMicButton();

  // ---------- Голосовые сообщения ----------

  const MAX_VOICE_SEC = 60;
  const VOICE_BITRATE = 256000;
  const voice = {
    mode: null, // null | 'recording' | 'preview'
    starting: false,
    recorder: null,
    stream: null,
    chunks: [],
    startedAt: 0,
    timer: null,
    mime: '',
    blob: null,
    url: '',
    duration: 0,
    limitReached: false,
    uploading: false,
    player: null,
  };

  function voiceBusy() {
    return voice.mode !== null || voice.starting;
  }

  function pickVoiceMime() {
    if (!window.MediaRecorder || typeof MediaRecorder.isTypeSupported !== 'function') return '';
    // Safari/iOS — MP4/AAC; Chrome/Firefox — WebM/Opus. Обычный audio/mp4
    // в Chrome пишет Opus в MP4 (плохо совместимо и бывает с багами), поэтому
    // пробуем его только в самом конце.
    const candidates = [
      'audio/mp4;codecs=mp4a.40.2',
      'audio/mp4;codecs=mp4a',
      'audio/webm;codecs=opus',
      'audio/webm',
      'audio/ogg;codecs=opus',
      'audio/mp4',
    ];
    for (const m of candidates) {
      try {
        if (MediaRecorder.isTypeSupported(m)) return m;
      } catch { /* ignore */ }
    }
    return '';
  }

  function selectedMicDevice() {
    try {
      return (localStorage.getItem(LS_MIC) || '').trim();
    } catch {
      return '';
    }
  }

  let micDevicesSeq = 0;
  async function refreshMicDevices() {
    if (!navigator.mediaDevices || typeof navigator.mediaDevices.enumerateDevices !== 'function') {
      micRow.hidden = true;
      return;
    }
    const seq = ++micDevicesSeq;
    try {
      const devices = await navigator.mediaDevices.enumerateDevices();
      if (seq !== micDevicesSeq) return;
      const seen = new Set();
      const inputs = [];
      for (const d of devices) {
        if (d.kind !== 'audioinput' || !d.deviceId || seen.has(d.deviceId)) continue;
        seen.add(d.deviceId);
        inputs.push(d);
      }
      if (inputs.length <= 1) {
        micRow.hidden = true;
        micDeviceSelect.textContent = '';
        return;
      }
      const saved = selectedMicDevice();
      micDeviceSelect.textContent = '';
      const def = document.createElement('option');
      def.value = '';
      def.textContent = 'По умолчанию';
      micDeviceSelect.append(def);
      let foundSaved = !saved;
      inputs.forEach((d, i) => {
        const opt = document.createElement('option');
        opt.value = d.deviceId;
        opt.textContent = (d.label || '').trim() || `Микрофон ${i + 1}`;
        if (d.deviceId === saved) foundSaved = true;
        micDeviceSelect.append(opt);
      });
      if (saved && !foundSaved) {
        try { localStorage.removeItem(LS_MIC); } catch { /* ignore */ }
      }
      micDeviceSelect.value = saved && foundSaved ? saved : '';
      micRow.hidden = false;
    } catch {
      if (seq === micDevicesSeq) micRow.hidden = true;
    }
  }

  micDeviceSelect.addEventListener('change', () => {
    try {
      if (micDeviceSelect.value) localStorage.setItem(LS_MIC, micDeviceSelect.value);
      else localStorage.removeItem(LS_MIC);
    } catch { /* ignore */ }
  });

  if (navigator.mediaDevices && typeof navigator.mediaDevices.addEventListener === 'function') {
    navigator.mediaDevices.addEventListener('devicechange', refreshMicDevices);
  }
  refreshMicDevices();

  function micAudioConstraints(selected) {
    const audio = {
      // Просим браузер не портить звук агрессивной обработкой (это лишь
      // пожелание; если устройство не умеет — браузер сам решит).
      echoCancellation: { ideal: false },
      noiseSuppression: { ideal: false },
      autoGainControl: { ideal: false },
    };
    if (selected) audio.deviceId = { exact: selected };
    return audio;
  }

  async function getMicStream() {
    const selected = selectedMicDevice();
    const audio = micAudioConstraints(selected);
    try {
      return await navigator.mediaDevices.getUserMedia({ audio });
    } catch (err) {
      // Устройство могли отключить — переключаемся на микрофон по умолчанию.
      if (selected && (err.name === 'OverconstrainedError' || err.name === 'NotFoundError' || err.name === 'DevicesNotFoundError')) {
        try { localStorage.removeItem(LS_MIC); } catch { /* ignore */ }
        refreshMicDevices();
        return await navigator.mediaDevices.getUserMedia({ audio: micAudioConstraints('') });
      }
      throw err;
    }
  }

  function stopVoiceStream() {
    if (voice.stream) {
      for (const t of voice.stream.getTracks()) {
        try { t.stop(); } catch { /* ignore */ }
      }
      voice.stream = null;
    }
  }

  function clearVoiceTimer() {
    if (voice.timer) {
      clearInterval(voice.timer);
      voice.timer = null;
    }
  }

  function revokeVoiceUrl() {
    if (voice.url) {
      URL.revokeObjectURL(voice.url);
      voice.url = '';
    }
  }

  function destroyVoicePlayer() {
    if (voice.player) {
      try { voice.player.destroy(); } catch { /* ignore */ }
      voice.player = null;
    }
    voicePlayerHost.textContent = '';
  }

  function updateVoiceButtons() {
    const rec = voice.mode === 'recording';
    const prev = voice.mode === 'preview';
    voicePanel.hidden = !rec && !prev;
    voiceDot.hidden = !rec;
    voiceLevel.hidden = !rec;
    if (!rec) resetVoiceLevel();
    voiceStopBtn.hidden = !rec;
    voiceCancelRecBtn.hidden = !rec;
    voiceDeleteBtn.hidden = !prev;
    voiceRedoBtn.hidden = !prev;
    voiceSendBtn.hidden = !prev;
    voiceSendBtn.disabled = !!voice.uploading;
    voiceSendBtn.textContent = voice.uploading ? '…' : '➤';
    micBtn.classList.toggle('recording', rec);
    micBtn.disabled = voice.starting || prev || !!voice.uploading;
    const title = rec ? 'Остановить запись' : 'Голосовое сообщение';
    micBtn.title = title;
    micBtn.setAttribute('aria-label', title);
  }

  // ---------- Индикатор уровня микрофона при записи ----------

  let levelCtx = null;
  let levelAnalyser = null;
  let levelSource = null;
  let levelRaf = 0;
  let levelData = null;

  function stopLevelNodes() {
    if (levelRaf) {
      cancelAnimationFrame(levelRaf);
      levelRaf = 0;
    }
    if (levelSource) {
      try { levelSource.disconnect(); } catch { /* ignore */ }
      levelSource = null;
    }
    levelAnalyser = null;
    levelData = null;
    voiceLevelFill.style.width = '0%';
    voiceLevelFill.classList.remove('loud', 'clip');
  }

  function resetVoiceLevel() {
    stopLevelNodes();
    if (levelCtx) {
      try { levelCtx.close(); } catch { /* ignore */ }
      levelCtx = null;
    }
  }

  // Создаём/будим AudioContext синхронно в жесте пользователя (до запроса
  // микрофона), чтобы на iOS Safari он не остался suspended после диалога.
  function ensureLevelContext() {
    try {
      if (!levelCtx) {
        const AC = window.AudioContext || window.webkitAudioContext;
        if (!AC || typeof AC.prototype.createMediaStreamSource !== 'function') return null;
        levelCtx = new AC();
      }
      if (levelCtx.state === 'suspended') {
        const p = levelCtx.resume();
        if (p && p.catch) p.catch(() => {});
      }
      return levelCtx;
    } catch {
      levelCtx = null;
      return null;
    }
  }

  function startLevelMeter(stream) {
    stopLevelNodes();
    try {
      const ctx = ensureLevelContext();
      if (!ctx || !stream) return;
      const source = ctx.createMediaStreamSource(stream);
      const analyser = ctx.createAnalyser();
      analyser.fftSize = 512;
      analyser.smoothingTimeConstant = 0.55;
      source.connect(analyser);
      levelSource = source;
      levelAnalyser = analyser;
      levelData = new Uint8Array(analyser.fftSize);
      const update = () => {
        if (voice.mode !== 'recording' || !levelAnalyser || !levelData) {
          levelRaf = 0;
          return;
        }
        levelAnalyser.getByteTimeDomainData(levelData);
        let sum = 0;
        let peak = 0;
        for (let i = 0; i < levelData.length; i++) {
          const v = (levelData[i] - 128) / 128;
          sum += v * v;
          const a = Math.abs(v);
          if (a > peak) peak = a;
        }
        const rms = Math.sqrt(sum / levelData.length);
        let level = Math.sqrt(rms) * 1.9 + peak * 0.25;
        if (level < 0.04) level = 0;
        level = Math.max(0, Math.min(1, level));
        voiceLevelFill.style.width = Math.round(level * 100) + '%';
        voiceLevelFill.classList.toggle('loud', level >= 0.72 && level < 0.92);
        voiceLevelFill.classList.toggle('clip', level >= 0.92);
        levelRaf = requestAnimationFrame(update);
      };
      levelRaf = requestAnimationFrame(update);
    } catch {
      stopLevelNodes();
    }
  }

  function clearVoiceResources() {
    resetVoiceLevel();
    clearVoiceTimer();
    const rec = voice.recorder;
    voice.recorder = null;
    if (rec) {
      rec.ondataavailable = null;
      rec.onstop = null;
      rec.onerror = null;
      try { if (rec.state !== 'inactive') rec.stop(); } catch { /* ignore */ }
    }
    stopVoiceStream();
    destroyVoicePlayer();
    revokeVoiceUrl();
    voice.blob = null;
    voice.chunks = [];
    voice.duration = 0;
    voice.mime = '';
    voice.limitReached = false;
    voice.uploading = false;
    voice.startedAt = 0;
  }

  function resetVoice() {
    clearVoiceResources();
    voice.mode = null;
    voice.starting = false;
    voicePanel.hidden = true;
    updateVoiceButtons();
    maybeReload();
  }

  function updateRecordingTime() {
    if (voice.mode !== 'recording') return;
    const elapsed = Math.min(MAX_VOICE_SEC, Math.max(0, (Date.now() - voice.startedAt) / 1000));
    if (elapsed >= MAX_VOICE_SEC) {
      voiceTime.textContent = `${fmtVoiceClock(MAX_VOICE_SEC)} · лимит`;
      if (!voice.limitReached) {
        voice.limitReached = true;
        stopRecording();
      }
      return;
    }
    const left = Math.max(0, MAX_VOICE_SEC - elapsed);
    voiceTime.textContent = `${fmtVoiceClock(elapsed)} · осталось ${fmtVoiceClock(Math.ceil(left))}`;
  }

  function stopRecording() {
    if (voice.mode !== 'recording') return;
    clearVoiceTimer();
    const rec = voice.recorder;
    if (!rec || rec.state === 'inactive') return;
    try {
      rec.stop();
    } catch {
      resetVoice();
    }
  }

  function finalizeRecording() {
    resetVoiceLevel();
    clearVoiceTimer();
    stopVoiceStream();
    const rec = voice.recorder;
    voice.recorder = null;
    if (rec) {
      rec.ondataavailable = null;
      rec.onstop = null;
      rec.onerror = null;
    }
    const type = voice.mime || (rec && rec.mimeType) || 'audio/webm';
    const blob = new Blob(voice.chunks, { type });
    voice.chunks = [];
    if (!blob.size) {
      resetVoice();
      setChatError('Запись получилась пустой — попробуйте ещё раз.');
      return;
    }
    const elapsed = Math.min(MAX_VOICE_SEC, Math.max(0, (Date.now() - voice.startedAt) / 1000));
    voice.blob = blob;
    voice.duration = elapsed || 0;
    voice.mode = 'preview';
    destroyVoicePlayer();
    const player = createVoicePlayer({ blob }, voice.duration, (d) => {
      if (voice.player !== player) return;
      voice.duration = Math.min(MAX_VOICE_SEC, d);
      voiceTime.textContent = fmtVoiceClock(voice.duration);
    });
    voice.player = player;
    voicePlayerHost.append(player.el);
    voiceStatus.textContent = voice.limitReached ? `Лимит ${fmtVoiceClock(MAX_VOICE_SEC)} — запись остановлена` : 'Готово к отправке';
    voiceTime.textContent = fmtVoiceClock(voice.duration);
    updateVoiceButtons();
  }

  async function startRecording() {
    if (voice.starting) return;
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia || !window.MediaRecorder) {
      setChatError('Запись голосовых не поддерживается этим браузером.');
      return;
    }
    clearVoiceResources();
    voice.mode = null;
    voice.starting = true;
    updateVoiceButtons();
    ensureLevelContext();
    let stream;
    try {
      // Не навязываем sampleRate/channelCount: некоторые устройства и драйверы
      // плохо переваривают ресемплинг (вплоть до тишины после старта).
      // Битрейт задаёт MediaRecorder, а частоту браузер берёт native/48k сам.
      stream = await getMicStream();
    } catch (err) {
      voice.starting = false;
      updateVoiceButtons();
      setChatError('Не удалось получить доступ к микрофону' +
        (err && err.name === 'NotAllowedError' ? ': разрешение отклонено.' : '.'));
      maybeReload();
      return;
    }
    voice.starting = false;
    refreshMicDevices();
    try {
      const mime = pickVoiceMime();
      let rec;
      try {
        rec = mime
          ? new MediaRecorder(stream, { mimeType: mime, audioBitsPerSecond: VOICE_BITRATE })
          : new MediaRecorder(stream, { audioBitsPerSecond: VOICE_BITRATE });
      } catch {
        rec = new MediaRecorder(stream);
      }
      voice.stream = stream;
      voice.recorder = rec;
      voice.mime = mime || rec.mimeType || 'audio/webm';
      voice.chunks = [];
      voice.startedAt = Date.now();
      voice.limitReached = false;
      voice.duration = 0;
      voice.blob = null;
      voice.uploading = false;
      voice.mode = 'recording';
      rec.ondataavailable = (ev) => {
        if (ev.data && ev.data.size) voice.chunks.push(ev.data);
      };
      rec.onerror = () => {
        setChatError('Ошибка записи голосового.');
        resetVoice();
      };
      rec.onstop = () => finalizeRecording();
      rec.start();
      startLevelMeter(stream);
      voiceStatus.textContent = 'Идёт запись…';
      voicePlayerHost.textContent = '';
      updateRecordingTime();
      voice.timer = setInterval(updateRecordingTime, 200);
      updateVoiceButtons();
      clearChatError();
    } catch {
      stopVoiceStream();
      resetVoice();
      setChatError('Не удалось начать запись голосового.');
    }
  }

  async function sendVoice() {
    if (voice.mode !== 'preview' || !voice.blob || voice.uploading) return;
    voice.uploading = true;
    updateVoiceButtons();
    voiceStatus.textContent = 'Отправка…';
    try {
      const rawDur = voice.player ? voice.player.ctrl.getDuration() : voice.duration;
      const sendDuration = Math.min(MAX_VOICE_SEC, Math.max(0, Number.isFinite(rawDur) ? rawDur : 0));
      const res = await fetch('/api/voice', {
        method: 'POST',
        headers: {
          'Content-Type': voice.blob.type || 'application/octet-stream',
          'X-Duration': String(sendDuration),
        },
        body: voice.blob,
      });
      if (!res.ok) {
        const txt = await res.text().catch(() => '');
        throw new Error(txt || `HTTP ${res.status}`);
      }
      const meta = await res.json();
      if (!meta || !meta.id) throw new Error('сервер не вернул ID голосового');
      const payload = {
        type: 'chat',
        text: '',
        voiceId: meta.id,
        offset: localTzOffset(),
        zone: tzZoneName(),
      };
      if (pendingReply) payload.reply = { id: pendingReply.id, text: pendingReply.quote || '' };
      if (!send(payload)) {
        throw new Error('Нет соединения с сервером…');
      }
      resetVoice();
      clearPendingReply();
      finishNameOnboarding();
      clearChatError();
      maybeReload();
    } catch (err) {
      voice.uploading = false;
      voiceStatus.textContent = voice.limitReached ? `Лимит ${fmtVoiceClock(MAX_VOICE_SEC)} — запись остановлена` : 'Готово к отправке';
      updateVoiceButtons();
      setChatError('Не удалось отправить голосовое: ' + (err && err.message ? err.message : 'ошибка'));
    }
  }

  micBtn.addEventListener('click', () => {
    if (voice.mode === 'recording') {
      stopRecording();
      return;
    }
    if (voice.mode === 'preview' || voice.starting) return;
    startRecording();
  });
  voiceStopBtn.addEventListener('click', stopRecording);
  voiceCancelRecBtn.addEventListener('click', resetVoice);
  voiceDeleteBtn.addEventListener('click', resetVoice);
  voiceRedoBtn.addEventListener('click', () => startRecording());
  voiceSendBtn.addEventListener('click', sendVoice);
  updateVoiceButtons();

  // ---------- Обновление страницы при выходе новой версии ----------

  const APP_VERSION = (document.querySelector('meta[name="app-version"]') || {}).content || '';
  const LS_RELOADED_VERSION = 'nytree_reloaded_version';
  let pendingVersion = '';
  let reloading = false;

  function hasPendingInput() {
    return (msgInput && msgInput.value.trim() !== '') || voiceBusy() || !!pendingReply;
  }

  function reloadToVersion(v) {
    if (reloading) return;
    reloading = true;
    saveChatPos();
    try { sessionStorage.setItem(LS_RELOADED_VERSION, v); } catch { /* ignore */ }
    location.reload();
  }

  function maybeReload() {
    if (!pendingVersion || reloading) return;
    if (hasPendingInput()) {
      updateNotice.hidden = false;
      return;
    }
    reloadToVersion(pendingVersion);
  }

  function checkServerVersion(v) {
    if (!v || !APP_VERSION || v === APP_VERSION) return;
    let prev = '';
    try { prev = sessionStorage.getItem(LS_RELOADED_VERSION) || ''; } catch { /* ignore */ }
    if (prev === v) return; // уже перезагружались на эту версию — не зацикливаемся
    pendingVersion = v;
    maybeReload();
  }

  updateNowBtn.addEventListener('click', () => {
    if (pendingVersion) reloadToVersion(pendingVersion);
  });

  // ---------- Полноэкранный режим ----------

  const isIOS = /iP(ad|hone|od)/.test(navigator.userAgent) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
  const canFullscreen = !isIOS &&
    !!document.fullscreenEnabled &&
    typeof document.documentElement.requestFullscreen === 'function';

  function syncFullscreenBtn() {
    const fs = !!document.fullscreenElement;
    fsBtn.textContent = fs ? '⤢' : '⛶';
    const title = fs ? 'Выйти из полноэкранного режима' : 'Во весь экран';
    fsBtn.title = title;
    fsBtn.setAttribute('aria-label', title);
  }
  if (canFullscreen) {
    fsBtn.hidden = false;
    syncFullscreenBtn();
  }
  fsBtn.addEventListener('click', async (e) => {
    e.stopPropagation();
    try {
      if (document.fullscreenElement) await document.exitFullscreen();
      else await document.documentElement.requestFullscreen();
    } catch { /* ignore */ }
  });
  document.addEventListener('fullscreenchange', syncFullscreenBtn);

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
      // После перетаскивания/изменения ширины ширина зафиксирована инлайном:
      // в свёрнутом виде прячем её (по ширине заголовка), в развёрнутом — возвращаем.
      if (collapsed) {
        const r = chatEl.getBoundingClientRect();
        if (r.width) customChatWidth = Math.round(r.width);
        chatEl.style.width = '';
      } else {
        applyChatWidth();
      }
    }
    applyChatHeight();
    clampChat();
    saveChatPos();
    if (!collapsed) maybeLoadEarlier();
  }

  collapseBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    setCollapsed(!chatEl.classList.contains('collapsed'));
  });

  const collapsedPref = localStorage.getItem(LS_COLLAPSED);
  if (collapsedPref === '1' || (collapsedPref === null && window.innerWidth < 520 && !firstRunName)) {
    setCollapsed(true, collapsedPref !== null);
  } else {
    applyChatHeight();
  }

  // Перетаскивание чата за заголовок.
  let drag = null;
  let heightResize = null;

  chatResizeEl.addEventListener('pointerdown', (e) => {
    if (chatEl.classList.contains('collapsed')) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    const rect = chatEl.getBoundingClientRect();
    heightResize = {
      startY: e.clientY,
      startHeight: rect.height,
      bottom: rect.bottom,
    };
    chatEl.classList.add('resizing');
    try { chatResizeEl.setPointerCapture(e.pointerId); } catch { /* ignore */ }
    e.preventDefault();
    e.stopPropagation();
  });

  chatResizeEl.addEventListener('pointermove', (e) => {
    if (!heightResize) return;
    const dy = e.clientY - heightResize.startY;
    const maxH = Math.max(MIN_CHAT_HEIGHT, Math.min(heightResize.bottom - 4, window.innerHeight - MAX_CHAT_HEIGHT_MARGIN));
    let newHeight = heightResize.startHeight - dy;
    newHeight = Math.max(MIN_CHAT_HEIGHT, Math.min(newHeight, maxH));
    customChatHeight = Math.round(newHeight);
    applyChatHeight();
    if (chatEl.classList.contains('dragged')) {
      const newTop = heightResize.bottom - customChatHeight;
      chatEl.style.top = Math.max(4, newTop) + 'px';
    }
  });

  function endHeightResize(e) {
    if (!heightResize) return;
    heightResize = null;
    chatEl.classList.remove('resizing');
    try { chatResizeEl.releasePointerCapture(e.pointerId); } catch { /* ignore */ }
    clampChat();
    saveChatHeight();
    if (chatEl.classList.contains('dragged')) saveChatPos();
  }

  chatResizeEl.addEventListener('pointerup', endHeightResize);
  chatResizeEl.addEventListener('pointercancel', endHeightResize);

  let widthResize = null;

  function startWidthResize(handle, side, e) {
    if (chatEl.classList.contains('collapsed')) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    const rect = chatEl.getBoundingClientRect();
    if (!chatEl.classList.contains('dragged')) {
      chatEl.classList.add('dragged');
      chatEl.style.left = rect.left + 'px';
      chatEl.style.top = rect.top + 'px';
      chatEl.style.right = 'auto';
      chatEl.style.bottom = 'auto';
      customChatWidth = Math.round(rect.width);
      chatEl.style.width = customChatWidth + 'px';
    }
    widthResize = {
      handle,
      side,
      startX: e.clientX,
      startWidth: rect.width,
      startLeft: rect.left,
      startTop: rect.top,
    };
    chatEl.classList.add('resizing', 'resizing-x');
    try { handle.setPointerCapture(e.pointerId); } catch { /* ignore */ }
    e.preventDefault();
    e.stopPropagation();
  }

  function moveWidthResize(e) {
    if (!widthResize) return;
    const dx = e.clientX - widthResize.startX;
    const minW = MIN_CHAT_WIDTH;
    const maxW = Math.max(minW, window.innerWidth - 8);
    let width;
    let left;
    if (widthResize.side === 'left') {
      const rightEdge = widthResize.startLeft + widthResize.startWidth;
      width = widthResize.startWidth - dx;
      width = Math.min(width, maxW, rightEdge - 4);
      width = Math.max(minW, width);
      left = rightEdge - width;
      if (left < 4) {
        left = 4;
        width = Math.max(minW, Math.min(width, rightEdge - 4));
      }
    } else {
      const maxByViewport = window.innerWidth - 4 - widthResize.startLeft;
      width = widthResize.startWidth + dx;
      width = Math.min(width, maxW, maxByViewport);
      width = Math.max(minW, width);
      left = widthResize.startLeft;
    }
    customChatWidth = Math.round(width);
    chatEl.style.width = customChatWidth + 'px';
    chatEl.style.left = Math.round(left) + 'px';
    chatEl.style.top = Math.round(widthResize.startTop) + 'px';
  }

  function endWidthResize(e) {
    if (!widthResize) return;
    const { handle } = widthResize;
    widthResize = null;
    chatEl.classList.remove('resizing', 'resizing-x');
    try {
      if (e && e.pointerId !== undefined) handle.releasePointerCapture(e.pointerId);
    } catch { /* ignore */ }
    clampChat();
    saveChatPos();
  }

  for (const handle of document.querySelectorAll('.chat-resize-x')) {
    const side = handle.classList.contains('chat-resize-left') ? 'left' : 'right';
    handle.addEventListener('pointerdown', (e) => startWidthResize(handle, side, e));
    handle.addEventListener('pointermove', moveWidthResize);
    handle.addEventListener('pointerup', endWidthResize);
    handle.addEventListener('pointercancel', endWidthResize);
  }

  function clampChat() {
    if (!chatEl.classList.contains('dragged')) return;
    let rect = chatEl.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    if (!chatEl.classList.contains('collapsed')) {
      const maxW = Math.max(MIN_CHAT_WIDTH, window.innerWidth - 8);
      if (rect.width > maxW) {
        customChatWidth = Math.round(maxW);
        chatEl.style.width = customChatWidth + 'px';
        rect = chatEl.getBoundingClientRect();
      }
    }
    const x = Math.max(4, Math.min(rect.left, window.innerWidth - rect.width - 4));
    const y = Math.max(4, Math.min(rect.top, window.innerHeight - rect.height - 4));
    chatEl.style.left = x + 'px';
    chatEl.style.top = y + 'px';
  }

  function saveChatPos() {
    if (!chatEl.classList.contains('dragged')) return;
    const rect = chatEl.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const collapsed = chatEl.classList.contains('collapsed');
    const width = Math.round(collapsed ? (customChatWidth || rect.width) : rect.width);
    if (!collapsed && width > 0) customChatWidth = width;
    try {
      localStorage.setItem(LS_POS, JSON.stringify({
        left: Math.round(rect.left),
        top: Math.round(rect.top),
        width,
      }));
    } catch { /* ignore */ }
  }

  function restoreChatPos() {
    let saved = null;
    try {
      saved = JSON.parse(localStorage.getItem(LS_POS) || 'null');
    } catch { /* ignore */ }
    if (!saved || !Number.isFinite(saved.left) || !Number.isFinite(saved.top)) return;
    chatEl.classList.add('dragged');
    chatEl.style.left = Math.round(saved.left) + 'px';
    chatEl.style.top = Math.round(saved.top) + 'px';
    chatEl.style.right = 'auto';
    chatEl.style.bottom = 'auto';
    if (Number.isFinite(saved.width) && saved.width > 0) {
      customChatWidth = Math.max(MIN_CHAT_WIDTH, Math.round(saved.width));
    }
    applyChatWidth();
    requestAnimationFrame(() => {
      clampChat();
      saveChatPos();
    });
  }

  headerEl.addEventListener('pointerdown', (e) => {
    if (e.target.closest('button, input, a')) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    const rect = chatEl.getBoundingClientRect();
    drag = { dx: e.clientX - rect.left, dy: e.clientY - rect.top };
    chatEl.classList.add('dragged');
    customChatWidth = Math.round(rect.width);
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
    saveChatPos();
  }

  headerEl.addEventListener('pointerup', endDrag);
  headerEl.addEventListener('pointercancel', endDrag);
  restoreChatPos();
  window.addEventListener('beforeunload', saveChatPos);

  let resizeRaf = 0;
  window.addEventListener('resize', () => {
    clampChat();
    cancelAnimationFrame(resizeRaf);
    resizeRaf = requestAnimationFrame(() => {
      layoutAll();
      drawFrame();
      applyChatHeight();
      applyChatWidth();
      clampChat();
      saveChatPos();
    });
  });

  // ===== Старт =====
  layoutAll();
  drawFrame();
  connect();
  requestAnimationFrame(tick);
})();
