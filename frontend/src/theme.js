// Оформление приложения: пресеты, применение к DOM и хранение.
//
// Вид живёт в config.json (переживает переустановку), а копия в localStorage
// нужна только чтобы окно не мигало белым до ответа бэкенда.

import { GetTheme, SaveTheme } from '../wailsjs/go/main/App';

export const THEME_KEY = 'avitoparser.theme.v3';

export const defaultTheme = {
  font: 'onest',
  accent: '#5b8cff',
  accent2: '#3fe0c5',
  background: 'cosmos',
  effects: true,
  density: 'normal',
  radius: 18,
  scale: 14,
};

export const accentPresets = [
  { name: 'Полночь', a: '#5b8cff', b: '#3fe0c5' },
  { name: 'Аврора', a: '#3fe0c5', b: '#7aa2ff' },
  { name: 'Неон', a: '#ff5fa2', b: '#a86bff' },
  { name: 'Фиолет', a: '#a86bff', b: '#5b8cff' },
  { name: 'Закат', a: '#ff9a5c', b: '#ff5fa2' },
  { name: 'Золото', a: '#ffd479', b: '#ff9a5c' },
  { name: 'Изумруд', a: '#43e2a4', b: '#3fe0c5' },
  { name: 'Лёд', a: '#8fd4ff', b: '#5b8cff' },
];

export const fontOptions = [
  { id: 'onest', name: 'Onest — чисто и современно' },
  { id: 'manrope', name: 'Manrope — мягкий гротеск' },
  { id: 'golos', name: 'Golos Text — строгий' },
  { id: 'unbounded', name: 'Unbounded — выразительный' },
  { id: 'mono', name: 'JetBrains Mono — техничный' },
  { id: 'system', name: 'Системный (Segoe UI)' },
];

export const backgroundOptions = [
  { id: 'cosmos', name: 'Космос — звёзды и туманность' },
  { id: 'aurora', name: 'Сияние — мягкие переливы' },
  { id: 'plain', name: 'Тихий — только градиент' },
  { id: 'off', name: 'Без фона — ровный тёмный' },
];

export const densityOptions = [
  { id: 'compact', name: 'Плотно' },
  { id: 'normal', name: 'Обычно' },
  { id: 'roomy', name: 'Просторно' },
];

let current = { ...defaultTheme };
let saveTimer = 0;

function hexRgb(hex) {
  const h = String(hex || '').replace('#', '');
  const full = h.length === 3 ? h.split('').map((c) => c + c).join('') : h.padEnd(6, '0').slice(0, 6);
  return {
    r: parseInt(full.slice(0, 2), 16) || 0,
    g: parseInt(full.slice(2, 4), 16) || 0,
    b: parseInt(full.slice(4, 6), 16) || 0,
  };
}

function luminance(hex) {
  const { r, g, b } = hexRgb(hex);
  return (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;
}

// applyTheme мгновенно применяет тему к странице.
export function applyTheme(theme) {
  const t = { ...defaultTheme, ...(theme || {}) };
  current = t;
  const root = document.documentElement;
  root.dataset.font = t.font || 'onest';
  root.dataset.bg = t.background || 'cosmos';
  root.dataset.density = t.density || 'normal';
  root.style.setProperty('--accent', t.accent);
  root.style.setProperty('--accent-2', t.accent2 || t.accent);
  root.style.setProperty('--accent-3', t.accent3 || '#a86bff');
  root.style.setProperty('--on-accent', luminance(t.accent) > 0.62 ? '#0a0d18' : '#ffffff');
  const radius = Math.max(6, Math.min(28, Number(t.radius) || defaultTheme.radius));
  root.style.setProperty('--radius', radius + 'px');
  root.style.setProperty('--radius-sm', Math.max(6, Math.round(radius * 0.62)) + 'px');
  root.style.setProperty('--radius-xs', Math.max(4, Math.round(radius * 0.42)) + 'px');
  const scale = Math.max(12, Math.min(18, Number(t.scale) || defaultTheme.scale));
  root.style.setProperty('--scale', scale + 'px');
  document.body?.classList.toggle('no-fx', !t.effects);
  window.dispatchEvent(new CustomEvent('themechange', { detail: t }));
}

export function loadCached() {
  try {
    const raw = JSON.parse(localStorage.getItem(THEME_KEY) || '{}') || {};
    return { ...defaultTheme, ...raw };
  } catch {
    return { ...defaultTheme };
  }
}

function cache(t) {
  try {
    localStorage.setItem(THEME_KEY, JSON.stringify(t));
  } catch {
    /* приватный режим — переживём */
  }
}

export function getTheme() {
  return { ...current };
}

// saveTheme применяет изменения сразу и отправляет их в config.json.
export function saveTheme(patch) {
  const next = { ...current, ...(patch || {}) };
  applyTheme(next);
  cache(next);
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => {
    SaveTheme({
      font: next.font,
      accent: next.accent,
      accent2: next.accent2,
      background: next.background,
      effects: !!next.effects,
      density: next.density,
      radius: Number(next.radius) || defaultTheme.radius,
      scale: Number(next.scale) || defaultTheme.scale,
    }).catch(() => {
      /* бэкенд ещё поднимается — тема останется хотя бы в кэше */
    });
  }, 280);
  return next;
}

// syncThemeFromConfig подтягивает тему из config.json при старте.
export async function syncThemeFromConfig() {
  try {
    const t = await GetTheme();
    if (!t || !t.font) return current;
    const merged = { ...defaultTheme, ...t };
    applyTheme(merged);
    cache(merged);
    return merged;
  } catch {
    return current;
  }
}

export function resetTheme() {
  return saveTheme({ ...defaultTheme });
}
