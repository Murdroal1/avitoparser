// Логотип Avitoparser: объектив, орбита и искра находки.
// Рисуется SVG, поэтому одинаково чёткий в трее, сплэше и в углу окна,
// а вращение и свечение берёт на себя CSS.

let seq = 0;

export function logoMark(extraClass = '') {
  const id = 'lg' + ++seq;
  const iris = [-90, -30, 30, 90, 150, 210]
    .map((deg) => {
      const a = (deg * Math.PI) / 180;
      const x1 = (32 + Math.cos(a) * 9).toFixed(2);
      const y1 = (32 + Math.sin(a) * 9).toFixed(2);
      const x2 = (32 + Math.cos(a) * 17.5).toFixed(2);
      const y2 = (32 + Math.sin(a) * 17.5).toFixed(2);
      return `<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" />`;
    })
    .join('');

  return `<svg class="logo ${extraClass}" viewBox="0 0 64 64" role="img" aria-label="Avitoparser">
    <defs>
      <linearGradient id="${id}-g" x1="4" y1="6" x2="60" y2="58" gradientUnits="userSpaceOnUse">
        <stop offset="0" stop-color="var(--accent)" />
        <stop offset=".55" stop-color="var(--accent-2)" />
        <stop offset="1" stop-color="var(--accent-3)" />
      </linearGradient>
      <radialGradient id="${id}-c">
        <stop offset="0" stop-color="var(--accent-2)" stop-opacity=".85" />
        <stop offset="1" stop-color="var(--accent)" stop-opacity="0" />
      </radialGradient>
      <filter id="${id}-b" x="-50%" y="-50%" width="200%" height="200%">
        <feGaussianBlur stdDeviation="2.6" />
      </filter>
    </defs>
    <circle class="lg-halo" cx="32" cy="32" r="27" fill="url(#${id}-c)" opacity=".5" filter="url(#${id}-b)" />
    <g class="lg-orbit">
      <circle cx="32" cy="32" r="29" fill="none" stroke="url(#${id}-g)" stroke-width="1.1"
        stroke-dasharray="2 8.5" stroke-linecap="round" opacity=".9" />
      <circle cx="32" cy="3" r="1.7" fill="var(--accent-2)" />
    </g>
    <g class="lg-ring">
      <path d="M32 4.5a27.5 27.5 0 1 1-19.4 8" fill="none" stroke="url(#${id}-g)"
        stroke-width="2.6" stroke-linecap="round" />
    </g>
    <g class="lg-iris" stroke="url(#${id}-g)" stroke-width="1.6" stroke-linecap="round" opacity=".95">
      ${iris}
    </g>
    <circle cx="32" cy="32" r="7.4" fill="url(#${id}-g)" />
    <circle cx="32" cy="32" r="7.4" fill="none" stroke="#fff" stroke-opacity=".45" stroke-width=".8" />
    <path class="lg-spark" d="M32 26.2l1.15 3.55 3.55 1.15-3.55 1.15L32 35.6l-1.15-3.55-3.55-1.15 3.55-1.15z"
      fill="#fff" opacity=".95" />
  </svg>`;
}

export function brandLockup() {
  return `<span class="brand-mark">${logoMark()}</span>
    <span class="brand-text">
      <span class="brand-name">Avito<span>parser</span></span>
      <span class="brand-sub">GoPro · поиск цен</span>
    </span>`;
}

export function splashMarkup() {
  return `<div class="splash" id="splash">
    <div class="splash-aura"></div>
    <div class="splash-inner">
      <div class="splash-logo">
        ${logoMark('splash-mark')}
        <span class="splash-sweep"></span>
      </div>
      <div class="splash-word"><span>Avito</span><b>parser</b></div>
      <div class="splash-tag">поиск GoPro дешевле обычного</div>
      <div class="splash-bar"><i></i></div>
    </div>
  </div>`;
}

// runSplash показывает заставку с вращением логотипа и мягко её убирает.
export function runSplash() {
  if (document.getElementById('splash')) return;
  document.body.insertAdjacentHTML('beforeend', splashMarkup());
  const el = document.getElementById('splash');
  if (!el) return;
  const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)')?.matches;
  const hold = reduce ? 500 : 1450;
  setTimeout(() => el.classList.add('done'), hold);
  setTimeout(() => el.remove(), hold + 700);
}
