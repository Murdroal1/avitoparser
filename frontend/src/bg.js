// Живой фон: звёздное поле на canvas. Дёшево (без библиотек), мягко
// реагирует на курсор и изредка пропускает падающую звезду.

let canvas;
let ctx;
let stars = [];
let w = 0;
let h = 0;
let dpr = 1;
let raf = 0;
let running = false;
let last = 0;
let px = 0;
let py = 0; // сглаженный параллакс от курсора
let tx = 0;
let ty = 0; // цель параллакса
let shooting = null;
let nextShoot = 4000 + Math.random() * 6000;
let accent = '143, 224, 197';
let reduce = false;

function readAccent() {
  const cs = getComputedStyle(document.documentElement);
  const hex = (cs.getPropertyValue('--accent-2') || '#3fe0c5').trim();
  const m = hex.replace('#', '');
  const full = m.length === 3 ? m.split('').map((c) => c + c).join('') : m.padEnd(6, '0');
  const r = parseInt(full.slice(0, 2), 16) || 63;
  const g = parseInt(full.slice(2, 4), 16) || 224;
  const b = parseInt(full.slice(4, 6), 16) || 197;
  accent = `${r}, ${g}, ${b}`;
}

function resize() {
  if (!canvas) return;
  w = window.innerWidth;
  h = window.innerHeight;
  dpr = Math.min(window.devicePixelRatio || 1, 1.75);
  canvas.width = Math.round(w * dpr);
  canvas.height = Math.round(h * dpr);
  canvas.style.width = w + 'px';
  canvas.style.height = h + 'px';
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  const count = Math.round(Math.min(320, Math.max(120, (w * h) / 5000)));
  stars = new Array(count).fill(0).map(() => {
    const depth = 0.25 + Math.random() * 0.75;
    return {
      x: Math.random() * w,
      y: Math.random() * h,
      r: (0.4 + Math.random() * 1.25) * (0.65 + depth * 0.75),
      depth,
      a: 0.22 + Math.random() * 0.68,
      phase: Math.random() * Math.PI * 2,
      tw: 0.4 + Math.random() * 1.5,
      vx: (0.004 + Math.random() * 0.012) * depth,
      vy: (0.002 + Math.random() * 0.008) * depth,
    };
  });
  if (reduce) draw(0);
}

function visible() {
  const mode = document.documentElement.dataset.bg || 'cosmos';
  if (document.body.classList.contains('no-fx')) return false;
  return mode === 'cosmos' || mode === 'aurora';
}

function draw(t) {
  if (!ctx) return;
  ctx.clearRect(0, 0, w, h);
  const dim = document.documentElement.dataset.bg === 'aurora' ? 0.55 : 1;

  px += (tx - px) * 0.05;
  py += (ty - py) * 0.05;

  for (const s of stars) {
    s.x += s.vx;
    s.y += s.vy;
    if (s.x > w + 4) s.x = -4;
    if (s.y > h + 4) s.y = -4;
    const twinkle = 0.55 + 0.45 * Math.sin(t * 0.001 * s.tw + s.phase);
    const alpha = s.a * twinkle * dim;
    const ox = px * s.depth * 16;
    const oy = py * s.depth * 16;
    const x = s.x + ox;
    const y = s.y + oy;
    if (s.r > 1.15) {
      ctx.shadowBlur = 9;
      ctx.shadowColor = `rgba(${accent}, ${0.5 * dim})`;
    } else {
      ctx.shadowBlur = 0;
    }
    ctx.beginPath();
    ctx.fillStyle = `rgba(226, 234, 255, ${alpha})`;
    ctx.arc(x, y, s.r, 0, Math.PI * 2);
    ctx.fill();
    if (s.r > 1.35 && twinkle > 0.82) {
      ctx.shadowBlur = 0;
      ctx.strokeStyle = `rgba(${accent}, ${0.22 * dim})`;
      ctx.lineWidth = 0.7;
      const l = s.r * 3.2;
      ctx.beginPath();
      ctx.moveTo(x - l, y);
      ctx.lineTo(x + l, y);
      ctx.moveTo(x, y - l);
      ctx.lineTo(x, y + l);
      ctx.stroke();
    }
  }
  ctx.shadowBlur = 0;

  // Падающая звезда.
  if (shooting) {
    const p = (t - shooting.start) / shooting.life;
    if (p >= 1) {
      shooting = null;
    } else {
      const e = Math.sin(Math.min(1, p) * Math.PI * 0.5);
      const x = shooting.x + shooting.dx * e;
      const y = shooting.y + shooting.dy * e;
      const tail = 90 * (1 - p);
      const grad = ctx.createLinearGradient(x, y, x - tail, y - tail * 0.45);
      grad.addColorStop(0, `rgba(255,255,255,${0.75 * (1 - p)})`);
      grad.addColorStop(1, 'rgba(255,255,255,0)');
      ctx.strokeStyle = grad;
      ctx.lineWidth = 1.6;
      ctx.beginPath();
      ctx.moveTo(x, y);
      ctx.lineTo(x - tail, y - tail * 0.45);
      ctx.stroke();
      ctx.beginPath();
      ctx.fillStyle = `rgba(255,255,255,${0.9 * (1 - p)})`;
      ctx.arc(x, y, 1.5, 0, Math.PI * 2);
      ctx.fill();
    }
  } else if (t > nextShoot) {
    const fromLeft = Math.random() > 0.35;
    shooting = {
      start: t,
      life: 900 + Math.random() * 700,
      x: fromLeft ? w * (0.1 + Math.random() * 0.5) : w * (0.6 + Math.random() * 0.35),
      y: h * (0.05 + Math.random() * 0.35),
      dx: (fromLeft ? 1 : -1) * (180 + Math.random() * 160),
      dy: 90 + Math.random() * 70,
    };
    nextShoot = t + 9000 + Math.random() * 14000;
  }
}

function loop(t) {
  if (!running) return;
  raf = requestAnimationFrame(loop);
  if (document.hidden) return;
  if (t - last < 33) return; // ~30 fps достаточно и бережёт батарею
  last = t;
  if (!visible()) {
    ctx.clearRect(0, 0, w, h);
    return;
  }
  draw(t);
}

export function startBackdrop() {
  if (canvas) return;
  canvas = document.createElement('canvas');
  canvas.id = 'stars';
  canvas.className = 'starfield';
  canvas.setAttribute('aria-hidden', 'true');
  document.body.prepend(canvas);
  ctx = canvas.getContext('2d');
  reduce = !!window.matchMedia?.('(prefers-reduced-motion: reduce)')?.matches;
  readAccent();
  resize();
  window.addEventListener('resize', resize);
  window.addEventListener('pointermove', (e) => {
    tx = (e.clientX / Math.max(1, window.innerWidth)) * 2 - 1;
    ty = (e.clientY / Math.max(1, window.innerHeight)) * 2 - 1;
  });
  window.addEventListener('themechange', readAccent);
  if (reduce) return;
  running = true;
  raf = requestAnimationFrame(loop);
}

export function stopBackdrop() {
  running = false;
  cancelAnimationFrame(raf);
}
