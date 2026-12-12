import './assets/fonts.css';
import './app.css';

import { logoMark, brandLockup, runSplash } from './logo.js';
import { startBackdrop } from './bg.js';
import {
  applyTheme,
  loadCached,
  getTheme,
  saveTheme,
  syncThemeFromConfig,
  resetTheme,
  accentPresets,
  fontOptions,
  backgroundOptions,
  densityOptions,
  defaultTheme,
} from './theme.js';

import {
  GetStatus,
  GetRanges,
  GetOffers,
  GetListings,
  GetLogs,
  GetOfferDetails,
  StartScan,
  StartFullScan,
  IsScanning,
  OpenAvitoLogin,
  IsLoginOpen,
  GetAvitoSession,
  CheckAvitoSession,
  GetSetup,
  SaveSetup,
  ParseLink,
  GetRegions,
  GetAutostart,
  SetAutostart,
  GetAutostartCommand,
  GetSettings,
  SaveSettings,
  SkipWelcome,
} from '../wailsjs/go/main/App';

const rub = new Intl.NumberFormat('ru-RU');
const money = (v) => (v || v === 0 ? rub.format(v) + '\u00A0₽' : '—');
const pct = (v) => (v > 0 ? v + '%' : '');

const state = {
  tab: 'offers',
  screen: 'main',
  status: null,
  offers: [],
  allListings: null,
  ranges: [],
  logs: [],
  scanning: false,
  loginOpen: false,
  session: null,
  notice: '',
  detailId: null,
  detail: null,
  detailLoading: false,
  detailError: '',
  setup: null,
  settings: null,
  regions: [],
  welcome: { link: '', region: '', info: null, busy: false, error: '', loginNote: 'Окно ещё не открывалось' },
};

const esc = (s) =>
  String(s ?? '').replace(/[&<>"']/g, (c) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  }[c]));

const $ = (sel) => document.querySelector(sel);

// fmtWhen — короткое «когда это было» для статуса проверки входа.
function fmtWhen(iso) {
  const t = Date.parse(iso || '');
  if (!Number.isFinite(t)) return '';
  const diff = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (diff < 60) return 'только что';
  if (diff < 3600) return `${Math.round(diff / 60)} мин назад`;
  return new Date(t).toLocaleString('ru-RU', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' });
}

// Кэш HTML вкладки «Предложения»: возврат с настроек мгновенный,
// без пересборки сотен карточек и повторного запроса к бэкенду.
let offersCache = '';
let offersDirty = true;
let orbAnimTimer = 0;

/* ===== Каркас ===== */

function mountShell() {
  $('#app').innerHTML = `
    <header class="topbar">
      <div class="brand">${brandLockup()}</div>
      <nav class="tabs" id="tabs">
        <span class="tab-orb"></span>
        <button class="tab active" data-tab="offers">Предложения <span class="pill" id="offersCount">0</span></button>
        <button class="tab" data-tab="ranges">Диапазоны</button>
        <button class="tab" data-tab="logs">Лог</button>
        <button class="tab" data-tab="contacts">Контакты</button>
        <button class="tab" data-tab="settings">Настройки</button>
      </nav>
      <div class="actions">
        <span class="scanning" id="scanState"></span>
        <button class="btn ghost account" id="btnLogin" title="Открыть Chrome, войти в Avito и закрыть окно — сессия сохранится в профиле парсера">
          <span class="account-dot"></span><span id="loginLabel">Войти в Avito</span>
        </button>
        <button class="btn" id="btnScan" title="Проверить свежие страницы Avito">Скан</button>
        <button class="btn ghost" id="btnFull" title="Полный обход Avito по ценовым диапазонам">Полный сбор</button>
        <button class="btn ghost icon" id="btnRefresh" title="Перечитать данные с диска">↻</button>
      </div>
    </header>
    <main class="content">
      <section class="status-strip" id="status"></section>
      <section id="view" class="view"></section>
    </main>
    <div class="watermark" aria-hidden="true">${logoMark()}</div>
  `;

  document.getElementById('tabs').addEventListener('click', (e) => {
    const btn = e.target.closest('[data-tab]');
    if (btn) switchTab(btn.dataset.tab);
  });
  document.getElementById('btnScan').addEventListener('click', () => runScan(false));
  document.getElementById('btnFull').addEventListener('click', () => runScan(true));
  document.getElementById('btnRefresh').addEventListener('click', () => {
    offersDirty = true;
    loadTab();
  });
  document.getElementById('btnLogin').addEventListener('click', openLogin);
  const view = document.getElementById('view');
  view.addEventListener('click', onViewClick);
  view.addEventListener('input', onFilterChange);
  view.addEventListener('change', onFilterChange);
  view.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && e.target.matches?.('[data-offer]')) {
      openDetail(e.target.dataset.offer);
    }
  });
  // Мягкий блик следует за курсором по карточке.
  view.addEventListener('pointermove', (e) => {
    const card = e.target.closest?.('.offer');
    if (!card) return;
    const r = card.getBoundingClientRect();
    card.style.setProperty('--mx', `${e.clientX - r.left}px`);
    card.style.setProperty('--my', `${e.clientY - r.top}px`);
  });

  positionOrb();
  window.addEventListener('resize', () => positionOrb(true));

  // Шрифт/размер текста меняют ширину вкладок — подстраиваем подсветку
  // сразу и ещё раз после загрузки шрифта, иначе она «съезжает».
  window.addEventListener('themechange', () => {
    positionOrb(true);
    setTimeout(() => positionOrb(true), 120);
    document.fonts?.ready?.then(() => positionOrb(true)).catch(() => {});
  });
  document.fonts?.addEventListener?.('loadingdone', () => positionOrb(true));

  const tabsEl = $('#tabs');
  if (tabsEl && 'ResizeObserver' in window) {
    const ro = new ResizeObserver(() => positionOrb());
    ro.observe(tabsEl);
    tabsEl.querySelectorAll('.tab').forEach((t) => ro.observe(t));
  }
}

// positionOrb двигает подсветку под активной вкладкой.
// instant=true отключает анимацию на время смены шрифта: иначе полоска
// «проезжает» через соседние вкладки.
function positionOrb(instant = false) {
  const tabs = $('#tabs');
  const active = tabs?.querySelector('.tab.active');
  if (!tabs || !active) return;
  if (instant) {
    tabs.classList.add('no-orb-anim');
    clearTimeout(orbAnimTimer);
    orbAnimTimer = setTimeout(() => tabs.classList.remove('no-orb-anim'), 80);
  }
  tabs.style.setProperty('--orb-x', active.offsetLeft + 'px');
  tabs.style.setProperty('--orb-w', active.offsetWidth + 'px');
  tabs.classList.add('ready');
}

async function onFilterChange(e) {
  const id = e.target.id;
  if (id === 'fAll') {
    if (e.type !== 'change') return;
    offerFilters.all = e.target.checked;
    if (offerFilters.all && !state.allListings) {
      try {
        state.allListings = (await GetListings()) || [];
      } catch (err) {
        state.allListings = [];
      }
    }
    renderOffers();
    return;
  }
  if (id === 'fModel') offerFilters.model = e.target.value;
  else if (id === 'fMin') offerFilters.min = e.target.value;
  else if (id === 'fMax') offerFilters.max = e.target.value;
  else if (id === 'fSort') offerFilters.sort = e.target.value;
  else return;
  applyOfferFilters();
}

function onViewClick(e) {
  if (e.target.closest('#fReset')) {
    offerFilters.model = '';
    offerFilters.min = '';
    offerFilters.max = '';
    offerFilters.sort = 'saving';
    offerFilters.all = false;
    renderOffers();
    return;
  }
  const offer = e.target.closest('[data-offer]');
  if (offer) {
    openDetail(offer.dataset.offer);
    return;
  }
  if (e.target.closest('[data-back]')) {
    closeDetail();
  }
}

/* ===== Статус ===== */

let statusSig = '';
const statusPrev = {};

function countUp(el, to, from) {
  const start = performance.now();
  const dur = 640;
  const begin = Number.isFinite(from) ? from : Math.max(0, to - Math.min(to, Math.max(4, Math.round(to * 0.5))));
  const step = (now) => {
    const p = Math.min(1, (now - start) / dur);
    const eased = 1 - Math.pow(1 - p, 3);
    el.textContent = rub.format(Math.round(begin + (to - begin) * eased));
    if (p < 1) requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
}

function renderStatus() {
  const s = state.status;
  const box = $('#status');
  if (!box) return;
  if (!s) {
    box.innerHTML = '<div class="muted">Загружаю данные…</div>';
    return;
  }
  const cells = [
    ['На сайте', s.siteTotal],
    ['Собрано', s.fetched],
    ['GoPro', s.gopro],
    ['Рабочих', s.working],
    ['Моделей', s.models],
    ['Предложений', s.deals, 'accent'],
    ['В вотчлисте', s.watch],
    ['Последний скан', s.lastScanAgo],
  ];
  // Автоскан: показываем, когда будет следующий проход (или что он выключен).
  if (s.autoScan) {
    cells.push(['Автоскан', s.nextScanIn || 'через …', 'accent']);
  }
  // Неудачная попытка: показываем, когда она была, иначе кажется, что
  // «последний скан» просто застыл.
  if (s.lastErr && s.lastAttemptUnix) {
    cells.push(['Последняя попытка', s.lastAttemptAgo]);
  }
  const sig = JSON.stringify([cells, s.lastErr, state.notice]);
  if (sig === statusSig) return;
  statusSig = sig;

  box.innerHTML =
    cells
      .map(
        ([k, v, cls]) => `
        <div class="metric">
          <span class="k">${esc(k)}</span>
          <span class="v ${cls || ''} ${typeof v === 'string' ? 'txt' : ''}" data-k="${esc(k)}">${esc(v)}</span>
        </div>`
      )
      .join('') +
    (s.lastErr ? `<div class="status-err">Ошибка: ${esc(s.lastErr)}</div>` : '') +
    (state.notice ? `<div class="status-note">${esc(state.notice)}</div>` : '');

  // Числа «набегают» — видно, что данные живые, а не статичная картинка.
  box.querySelectorAll('.metric').forEach((m, i) => {
    const label = cells[i][0];
    const value = cells[i][1];
    if (typeof value !== 'number') return;
    const el = m.querySelector('.v');
    if (!el) return;
    const prev = statusPrev[label];
    statusPrev[label] = value;
    if (prev !== value) countUp(el, value, prev);
  });
}

function renderTopbar() {
  const scan = $('#scanState');
  if (!scan) return;
  if (state.loginOpen) {
    scan.innerHTML = '<span class="pulse"></span> Окно входа в Avito открыто…';
  } else {
    scan.innerHTML = state.scanning ? '<span class="pulse"></span> Скан идёт…' : '';
  }
  $('#btnScan').disabled = state.scanning || state.loginOpen;
  $('#btnFull').disabled = state.scanning || state.loginOpen;
  $('#btnLogin').disabled = state.scanning || state.loginOpen;

  // Плашка аккаунта: показываем имя, если вход подтверждён, и больше
  // не держим кнопку «Войти» постоянно подсвеченной.
  const loginBtn = $('#btnLogin');
  if (loginBtn) {
    const sess = state.session || {};
    const name = String(sess.name || '').trim();
    const busy = !!sess.checking;
    loginBtn.classList.toggle('ok', !!sess.loggedIn);
    loginBtn.classList.toggle('busy', busy && !sess.loggedIn);
    const label = $('#loginLabel');
    if (label) {
      label.textContent = sess.loggedIn
        ? name || 'Вход выполнен'
        : busy
          ? 'Проверяю вход…'
          : 'Войти в Avito';
    }
    loginBtn.title = sess.loggedIn
      ? `Вход в Avito выполнен${name ? `: ${name}` : ''}. Нажмите, чтобы войти в другой аккаунт.`
      : busy
        ? 'Проверяю сохранённую сессию Avito…'
        : 'Открыть Chrome, войти в Avito и закрыть окно — сессия сохранится в профиле парсера';
  }

  $('#offersCount').textContent = state.offers.length || state.status?.deals || 0;
  renderSessionCard();
}

// Карточка «Аккаунт Avito» в настройках обновляется тем же тиком.
function renderSessionCard() {
  const name = $('#sAccName');
  if (!name) return;
  const sess = state.session || {};
  name.textContent = sess.loggedIn
    ? sess.name || 'Вход выполнен'
    : sess.checking
      ? 'Проверяю вход…'
      : 'Вход не выполнен';
  const dot = $('#sAccDot');
  if (dot) dot.classList.toggle('on', !!sess.loggedIn);
  const meta = $('#sAccMeta');
  if (meta) {
    meta.textContent = sess.error
      ? sess.error
      : sess.loggedIn
        ? sess.checkedAt
          ? `Проверено ${fmtWhen(sess.checkedAt)}`
          : 'Сессия сохранена в профиле Chrome'
        : sess.checking
          ? 'Открываю Chrome и проверяю профиль…'
          : 'Откройте окно входа и авторизуйтесь';
  }
  const msg = $('#sLoginMsg');
  if (msg) {
    msg.textContent = sess.checking
      ? 'Проверяю вход через Chrome, 5–15 секунд…'
      : sess.error
        ? sess.error
        : sess.loggedIn
          ? 'Вход подтверждён — имя взято из вашего профиля Avito.'
          : '';
  }
}

// flashNotice показывает сообщение в строке статуса и убирает его само.
let noticeTimer = 0;
function flashNotice(text, ms = 7000) {
  state.notice = text;
  renderStatus();
  clearTimeout(noticeTimer);
  noticeTimer = setTimeout(() => {
    if (state.notice === text) {
      state.notice = '';
      renderStatus();
    }
  }, ms);
}

async function openLogin() {
  if (state.session?.loggedIn) {
    const who = state.session.name ? ` (${state.session.name})` : '';
    if (!confirm(`Вход в Avito уже выполнен${who}.\nОткрыть окно, чтобы войти в другой аккаунт?`)) return;
  }
  state.notice = '';
  try {
    await OpenAvitoLogin();
    state.loginOpen = true;
  } catch (err) {
    state.notice = String(err?.message || err || 'не удалось открыть окно входа');
  }
  renderStatus();
  renderTopbar();
}

/* ===== Вкладки ===== */

function switchTab(tab) {
  state.tab = tab;
  state.detailId = null;
  state.detail = null;
  document.querySelectorAll('.tab').forEach((b) => b.classList.toggle('active', b.dataset.tab === tab));
  positionOrb();
  // Возврат на «Предложения» из настроек: показываем готовый HTML,
  // не дёргая бэкенд и не пересобирая карточки.
  if (tab === 'offers' && offersCache && !offersDirty) {
    const view = $('#view');
    view.classList.add('no-anim');
    view.innerHTML = offersCache;
    syncOfferControls();
    renderTopbar();
    return;
  }
  loadTab();
}

async function loadTab() {
  if (state.tab === 'offers') {
    state.offers = (await GetOffers()) || [];
    if (offerFilters.all) state.allListings = (await GetListings()) || [];
    offersDirty = false;
    renderTopbar();
    renderOffers();
  } else if (state.tab === 'ranges') {
    state.ranges = (await GetRanges('')) || [];
    renderRanges();
  } else if (state.tab === 'logs') {
    state.logs = (await GetLogs()) || [];
    renderLogs();
  } else if (state.tab === 'contacts') {
    renderContacts();
  } else if (state.tab === 'settings') {
    await renderSettings();
  }
}

/* ===== Предложения ===== */

const offerFilters = { model: '', min: '', max: '', sort: 'saving', all: false };
const sortLabels = {
  saving: 'По выгоде',
  discount: 'По скидке',
  priceAsc: 'Цена: сначала дешёвые',
  priceDesc: 'Цена: сначала дорогие',
  model: 'По модели',
};

// offersSource — что показываем: только сделки или все рабочие объявления.
function offersSource() {
  return offerFilters.all && state.allListings ? state.allListings : state.offers;
}

function renderOffers() {
  const view = $('#view');
  const src = offersSource();
  view.classList.remove('no-anim');
  offersCache = '';
  if (!src.length) {
    view.innerHTML = `
      <div class="empty">
        <div class="empty-title">Активных предложений пока нет</div>
        <div class="muted">Запустите «Скан», чтобы проверить свежие объявления Avito.</div>
      </div>`;
    offersCache = view.innerHTML;
    return;
  }
  const models = [...new Set(src.map((o) => o.model).filter(Boolean))].sort();
  view.innerHTML = `
    <div class="section-head">
      <h2>${offerFilters.all ? 'Все объявления' : 'Активные предложения'} <span class="muted" id="offersShown"></span></h2>
      <span class="muted small">Нажмите на карточку — откроется объявление</span>
    </div>
    <div class="filters">
      <label class="field">
        <span>Модель</span>
        <select id="fModel">
          <option value="">Все модели</option>
          ${models.map((m) => `<option value="${esc(m)}"${offerFilters.model === m ? ' selected' : ''}>${esc(m)}</option>`).join('')}
        </select>
      </label>
      <label class="field">
        <span>Цена от</span>
        <input id="fMin" type="number" min="0" inputmode="numeric" placeholder="0" value="${esc(offerFilters.min)}" />
      </label>
      <label class="field">
        <span>до</span>
        <input id="fMax" type="number" min="0" inputmode="numeric" placeholder="200000" value="${esc(offerFilters.max)}" />
      </label>
      <label class="field grow">
        <span>Сортировка</span>
        <select id="fSort">
          ${Object.entries(sortLabels)
            .map(([k, v]) => `<option value="${k}"${offerFilters.sort === k ? ' selected' : ''}>${v}</option>`)
            .join('')}
        </select>
      </label>
      <label class="switch" title="Показывать не только выгодные, но и все рабочие объявления">
        <input type="checkbox" id="fAll"${offerFilters.all ? ' checked' : ''} />
        <span>Все объявления</span>
      </label>
      <button class="btn ghost small-btn" id="fReset">Сбросить</button>
    </div>
    <div class="offers" id="offersGrid"></div>`;
  applyOfferFilters();
  offersCache = view.innerHTML;
}

// syncOfferControls возвращает в форму последние выбранные фильтры:
// в кэшированном HTML значения атрибутов могли остаться старыми.
function syncOfferControls() {
  const set = (sel, value) => {
    const el = $(sel);
    if (el) el.value = value;
  };
  set('#fModel', offerFilters.model);
  set('#fMin', offerFilters.min);
  set('#fMax', offerFilters.max);
  set('#fSort', offerFilters.sort);
  const all = $('#fAll');
  if (all) all.checked = offerFilters.all;
}

function filteredOffers() {
  const min = parseInt(offerFilters.min, 10) || 0;
  const max = parseInt(offerFilters.max, 10) || 0;
  const list = offersSource().filter((o) => {
    if (offerFilters.model && o.model !== offerFilters.model) return false;
    if (min && o.price < min) return false;
    if (max && o.price > max) return false;
    return true;
  });
  const by = {
    saving: (a, b) => b.saving - a.saving,
    discount: (a, b) => b.discount - a.discount,
    priceAsc: (a, b) => a.price - b.price,
    priceDesc: (a, b) => b.price - a.price,
    model: (a, b) => (a.model || '').localeCompare(b.model || '', 'ru') || a.price - b.price,
  }[offerFilters.sort];
  return list.sort(by);
}

const MAX_CARDS = 240;

function applyOfferFilters() {
  const grid = $('#offersGrid');
  if (!grid) return;
  const all = filteredOffers();
  const list = all.slice(0, MAX_CARDS);
  grid.innerHTML = all.length
    ? list.map((o, i) => offerCard(o, i)).join('')
    : '<div class="empty small-empty"><div class="muted">Под выбранные условия ничего нет.</div></div>';
  const shown = $('#offersShown');
  if (shown) {
    const more = all.length > MAX_CARDS ? ` (показаны первые ${MAX_CARDS})` : '';
    shown.textContent = `${all.length} из ${offersSource().length}${more}`;
  }
  const view = $('#view');
  if (view) offersCache = view.innerHTML;
}

// Заголовки из URL-слагов приходят строчными — приводим к человеческому виду.
const titleWords = {
  gopro: 'GoPro',
  hero: 'Hero',
  max: 'MAX',
  black: 'Black',
  silver: 'Silver',
  white: 'White',
  session: 'Session',
  fusion: 'Fusion',
  karma: 'Karma',
  kamera: 'Камера',
  action: 'Action',
  camera: 'Camera',
};

function prettyTitle(t) {
  const s = String(t || '').trim();
  if (!s) return '';
  if (/[А-ЯЁA-Z]/.test(s)) return s;
  return s
    .split(/\s+/)
    .map((w) => {
      const clean = w.replace(/[^a-zA-Zа-яё0-9]/g, '');
      const mapped = titleWords[clean.toLowerCase()];
      if (mapped) return w.replace(clean, mapped);
      return w.charAt(0).toUpperCase() + w.slice(1);
    })
    .join(' ');
}

// Модели приходят слитно («HERO13») — разлепляем для читаемости.
function modelLabel(m) {
  const s = String(m || 'GoPro').trim();
  return s.replace(/^HERO\s*(\d)/i, 'HERO $1').replace(/^GO\s*PRO\s*MAX/i, 'GOPRO MAX');
}

function offerCard(o, i = 0) {
  const disc = o.discount > 0 ? `−${o.discount}%` : '';
  const note = (o.riskNotes || [])[0];
  return `
    <article class="offer" data-offer="${esc(o.id)}" tabindex="0" style="--i:${Math.min(i, 22)}">
      <div class="offer-top">
        <span class="model">${esc(modelLabel(o.model))}</span>
        ${disc ? `<span class="disc">${disc}</span>` : ''}
      </div>
      <div class="price">${money(o.price)}</div>
      <div class="median">медиана ${money(o.median)} · экономия ${money(o.saving)}</div>
      <div class="title">${esc(prettyTitle(o.title))}</div>
      ${o.location ? `<div class="loc">${esc(o.location)}</div>` : ''}
      ${
        o.verified
          ? `<div class="badges"><span class="badge ok">✓ описание проверено</span>${
              o.riskScore >= 20 && note ? `<span class="badge warn">${esc(note)}</span>` : ''
            }</div>`
          : ''
      }
      <div class="offer-foot">
        <span class="hint">Подробнее</span>
        <span class="arrow">→</span>
      </div>
    </article>`;
}

/* ===== Диапазоны ===== */

function renderRanges() {  const rows = state.ranges;
  if (!rows.length) {
    $('#view').innerHTML = `<div class="empty"><div class="empty-title">Диапазонов нет</div><div class="muted">Нужен полный сбор.</div></div>`;
    return;
  }
  $('#view').innerHTML = `
    <div class="section-head"><h2>Диапазоны цен <span class="muted">${rows.length} моделей</span></h2></div>
    <div class="panel table-wrap">
      <table>
        <thead>
          <tr><th>Модель</th><th>Нижняя</th><th>Медиана</th><th>Верхняя</th><th>Порог сделки</th><th>Объявл.</th></tr>
        </thead>
        <tbody>
          ${rows
            .map(
              (r) => `<tr>
                <td class="model-cell">${esc(r.model)}</td>
                <td>${money(r.low)}</td>
                <td class="strong">${money(r.median)}</td>
                <td>${money(r.high)}</td>
                <td class="floor">${money(r.floor)}</td>
                <td>${r.count}</td>
              </tr>`
            )
            .join('')}
        </tbody>
      </table>
    </div>`;
}

/* ===== Контакты ===== */

function renderContacts() {
  $('#view').innerHTML = `
    <div class="section-head"><h2>Контакты <span class="muted">связь с автором</span></h2></div>
    <div class="panel contact-panel">
      <p class="muted contact-lead">Нашли ошибку, что-то не работает или есть идея по приложению? Создайте issue на GitHub — так ответ не потеряется.</p>
      <div class="contact-list">
        <a class="contact-row" href="https://github.com/Murdroal1/avitoparser" target="_blank" rel="noreferrer">
          <span class="contact-icon">◈</span>
          <span class="contact-body">
            <span class="contact-label">GitHub</span>
            <span class="contact-value">github.com/Murdroal1/avitoparser</span>
          </span>
          <span class="arrow">→</span>
        </a>
        <a class="contact-row" href="https://github.com/Murdroal1/avitoparser/issues" target="_blank" rel="noreferrer">
          <span class="contact-icon">!</span>
          <span class="contact-body">
            <span class="contact-label">Баги и предложения</span>
            <span class="contact-value">Issues на GitHub</span>
          </span>
          <span class="arrow">→</span>
        </a>
      </div>
      <p class="contact-note muted">Приложение полностью локальное: настройки, cookies и история сканов хранятся только на вашем компьютере.</p>
    </div>`;
}

/* ===== Детали объявления ===== */

async function openDetail(id) {
  state.detailId = id;
  state.detail = null;
  state.detailLoading = true;
  state.detailError = '';
  renderDetail();

  try {
    const d = await GetOfferDetails(id);
    state.detail = d;
  } catch (err) {
    state.detailError = String(err?.message || err || 'Не удалось загрузить объявление');
  } finally {
    state.detailLoading = false;
    renderDetail();
  }
}

function closeDetail() {
  state.detailId = null;
  state.detail = null;
  state.detailLoading = false;
  state.detailError = '';
  loadTab();
}

function renderDetail() {
  const d = state.detail;
  const view = $('#view');

  if (state.detailLoading && !d) {
    view.innerHTML = `
      <button class="back" data-back>← Назад</button>
      <div class="panel detail-loading">
        <div class="spinner"></div>
        <div>
          <div class="strong">Открываю объявление на Avito…</div>
          <div class="muted small">Подгружаю описание и данные продавца. Обычно 5–15 секунд.</div>
        </div>
      </div>`;
    return;
  }

  if (state.detailError && !d) {
    view.innerHTML = `
      <button class="back" data-back>← Назад</button>
      <div class="panel">
        <div class="status-err">${esc(state.detailError)}</div>
      </div>`;
    return;
  }
  if (!d) return;

  const riskClass = d.riskScore >= 55 ? 'risk-high' : d.riskScore >= 30 ? 'risk-mid' : 'risk-ok';
  const notes = (d.riskNotes || []).length
    ? `<ul class="risk-notes">${d.riskNotes.map((n) => `<li>${esc(n)}</li>`).join('')}</ul>`
    : '<div class="muted small">Явных тревожных признаков в описании нет.</div>';

  view.innerHTML = `
    <button class="back" data-back>← Назад к предложениям</button>
    <article class="panel detail">
      <header class="detail-head">
        <div class="detail-title">
          <span class="model">${esc(d.model || 'GoPro')}</span>
          <h1>${esc(prettyTitle(d.title))}</h1>
          <div class="loc">${esc(d.location || '')}</div>
        </div>
        <div class="detail-price">
          <div class="price">${money(d.price)}</div>
          ${d.discount > 0 ? `<div class="disc">−${d.discount}% к медиане</div>` : ''}
        </div>
      </header>

      <div class="chips">
        <span class="chip">Медиана ${money(d.median)}</span>
        <span class="chip">Порог сделки ${money(d.floor)}</span>
        <span class="chip">Экономия ${money(d.saving)}</span>
        <span class="chip">Выгода ${pct(d.valueScore) || '0%'}</span>
      </div>

      ${rangeBar(d)}

      <section class="analysis ${riskClass}">
        <div class="analysis-head">
          <span class="verdict">${esc(d.verdict)}</span>
          <span class="risk-meter"><span style="width:${Math.min(100, d.riskScore)}%"></span></span>
          <span class="muted small">риск ${d.riskScore}/100</span>
        </div>
        ${notes}
      </section>

      <section class="meta">
        <div><span class="k">Продавец</span><span class="v">${esc(d.seller || 'не указан')}</span></div>
        <div><span class="k">Город</span><span class="v">${esc(d.location || 'не указан')}</span></div>
      </section>

      <section class="desc-block">
        <h3>Описание с Avito</h3>
        ${
          d.descError
            ? `<div class="status-err small">${esc(d.descError)}</div>`
            : d.description
              ? `<div class="desc">${esc(d.description)}</div>`
              : '<div class="muted">Описание пустое.</div>'
        }
      </section>

      ${d.url ? `<a class="btn open-link" href="${esc(d.url)}" target="_blank" rel="noreferrer">Открыть на Avito →</a>` : ''}
    </article>`;
}

function rangeBar(d) {
  if (!d.median) return '';
  const lo = d.low || d.median * 0.8;
  const hi = d.high || d.median * 1.2;
  const span = Math.max(1, hi - lo);
  const pos = Math.min(100, Math.max(0, ((d.price - lo) / span) * 100));
  const medPos = Math.min(100, Math.max(0, ((d.median - lo) / span) * 100));
  return `
    <div class="rangebar-block">
      <div class="rangebar">
        <span class="rb-med" style="left:${medPos}%"></span>
        <span class="rb-price" style="left:${pos}%"></span>
      </div>
      <div class="rangebar-labels">
        <span>${money(lo)}</span>
        <span class="muted">медиана ${money(d.median)}</span>
        <span>${money(hi)}</span>
      </div>
    </div>`;
}

/* ===== Лог ===== */

function logClass(line) {
  if (/ошиб|Ошиб|FAIL|паника|остановлен|Высокий риск/i.test(line)) return 'l-err';
  if (/готов|заверш|обновлен|Запускаю/i.test(line)) return 'l-ok';
  if (/Прогресс|Проверка|сканирован|страниц|Диапазон|Быстрый скан|Полный сбор|Быстрый/i.test(line)) return 'l-info';
  return '';
}

function renderLogs() {
  const view = $('#view');
  const lines = state.logs.slice(-400);
  view.innerHTML = `
    <div class="section-head">
      <h2>Лог <span class="muted">${state.logs.length}</span></h2>
      <span class="muted small">Обновляется автоматически</span>
    </div>
    <div class="logbox" id="logbox">
      ${lines.map((l) => `<div class="logline ${logClass(l)}">${esc(l)}</div>`).join('') || '<div class="muted">Пока пусто</div>'}
    </div>`;
  const box = $('#logbox');
  if (box) box.scrollTop = box.scrollHeight;
}

/* ===== Приветственный экран ===== */

function regionOptions(selected) {
  return state.regions
    .map((r) => `<option value="${esc(r.slug)}"${r.slug === selected ? ' selected' : ''}>${esc(r.name)}</option>`)
    .join('');
}

let welcomeLinkTimer = 0;
let welcomeLoginTimer = 0;

async function renderWelcome() {
  state.screen = 'welcome';
  clearInterval(welcomeLoginTimer);
  try {
    if (!state.regions.length) state.regions = (await GetRegions()) || [];
  } catch {
    state.regions = [];
  }
  const setup = state.setup || {};
  const w = state.welcome;
  if (!w.link) w.link = setup.link || '';
  if (!w.region) w.region = setup.region || 'all';
  if (!w.loginNote || w.loginNote === 'Окно ещё не открывалось') {
    const sess = state.session;
    if (sess?.loggedIn) w.loginNote = `Вход выполнен: ${sess.name || 'аккаунт Avito'}`;
    else if (sess?.checking) w.loginNote = 'Проверяю вход…';
  }
  const canGoBack = !!(setup.onboarded || setup.installed);

  $('#app').innerHTML = `
    <div class="welcome">
      <div class="welcome-glow"></div>
      <div class="welcome-card">
        <div class="welcome-head">
          <span class="welcome-dot">${logoMark()}</span>
          <div>
            <h1>Avitoparser</h1>
            <p class="muted">Три шага — и приложение начнёт искать GoPro дешевле обычного.</p>
          </div>
          ${
            canGoBack
              ? '<button class="btn ghost small-btn welcome-back" id="wBack">← В приложение</button>'
              : '<button class="btn ghost small-btn welcome-back" id="wSkip">Пропустить</button>'
          }
        </div>

        <div class="wsteps">
          <section class="wstep">
            <span class="wnum">1</span>
            <div class="wbody">
              <h2>Войдите в Avito</h2>
              <p class="muted">Откроется отдельное окно Chrome. Войдите в свой аккаунт и, если Avito попросит проверку, пройдите её — сессия сохранится в профиле парсера. Окно после этого можно закрыть.</p>
              <div class="wrow">
                <button class="btn ghost" id="wLogin">Открыть Avito</button>
                <span class="wlogin muted small" id="wLoginState">${esc(w.loginNote)}</span>
              </div>
            </div>
          </section>

          <section class="wstep">
            <span class="wnum">2</span>
            <div class="wbody">
              <h2>Вставьте ссылку на выдачу</h2>
              <p class="muted">Откройте на Avito нужный поиск (например, GoPro в вашем городе) и скопируйте адрес из строки браузера. Можно вставить и ссылку на другой товар — приложение разберёт регион и запрос.</p>
              <label class="field">
                <span>Ссылка Avito</span>
                <input id="wLink" type="text" spellcheck="false" placeholder="https://www.avito.ru/moskva/audio_i_video/..." value="${esc(w.link)}" />
              </label>
              <div class="wpreview" id="wPreview"><span class="muted small">Вставьте ссылку — покажу регион и поисковый запрос.</span></div>
            </div>
          </section>

          <section class="wstep">
            <span class="wnum">3</span>
            <div class="wbody">
              <h2>Где искать</h2>
              <p class="muted" id="wRegionHint">Регион подставится из ссылки. Можно искать в конкретном городе или по всей России.</p>
              <div class="wrow">
                <button class="btn ghost small-btn" id="wKeep">Оставить регион из ссылки</button>
                <button class="btn ghost small-btn" id="wAll">Искать везде</button>
              </div>
              <label class="field">
                <span>Регион</span>
                <select id="wRegion">${regionOptions(w.region)}</select>
              </label>
            </div>
          </section>
        </div>

        <div class="welcome-actions">
          <label class="switch" title="Нужно, если раньше парсили другой товар">
            <input type="checkbox" id="wReset" />
            <span>Стереть цены прошлого товара</span>
          </label>
          <button class="btn" id="wStart">Сохранить и запустить скан</button>
        </div>
        <div class="welcome-err" id="wErr">${esc(w.error || '')}</div>
      </div>
    </div>`;

  const linkInput = $('#wLink');
  linkInput.addEventListener('input', onWelcomeLinkInput);
  linkInput.addEventListener('change', onWelcomeLinkInput);
  $('#wLogin').addEventListener('click', welcomeLogin);
  $('#wKeep').addEventListener('click', () => {
    const info = state.welcome.info;
    if (info?.ok && info.region) $('#wRegion').value = info.region;
    else $('#wRegion').value = 'all';
  });
  $('#wAll').addEventListener('click', () => {
    $('#wRegion').value = 'all';
  });
  $('#wStart').addEventListener('click', (e) => {
    // Защита от случайной/синтетической активации: сохранение товара
    // стирает цены, если ссылка действительно изменилась.
    if (!e.isTrusted) return;
    startFromWelcome(true);
  });
  const back = $('#wBack');
  if (back) back.addEventListener('click', () => enterApp());
  const skip = $('#wSkip');
  if (skip)
    skip.addEventListener('click', async () => {
      skip.disabled = true;
      try {
        await SkipWelcome();
        state.setup = { ...(state.setup || {}), onboarded: true, installed: true };
      } catch (err) {
        state.welcome.error = String(err?.message || err);
      }
      await enterApp();
    });

  if (w.link) onWelcomeLinkInput();
}

function onWelcomeLinkInput() {
  clearTimeout(welcomeLinkTimer);
  const raw = $('#wLink')?.value || '';
  state.welcome.link = raw;
  const prev = $('#wPreview');
  if (!raw.trim()) {
    if (prev) prev.innerHTML = '<span class="muted small">Вставьте ссылку — покажу регион и поисковый запрос.</span>';
    return;
  }
  welcomeLinkTimer = setTimeout(async () => {
    try {
      const info = await ParseLink(raw);
      state.welcome.info = info;
      const box = $('#wPreview');
      const hint = $('#wRegionHint');
      if (!box) return;
      if (info.ok) {
        box.innerHTML = `<span class="badge ok">✓ ссылка подходит</span>
          <span class="muted small">${esc(info.message)}</span>
          ${info.query ? `<span class="muted small"> · запрос: <b>${esc(info.query)}</b></span>` : ''}`;
        const sel = $('#wRegion');
        if (sel && info.region) sel.value = info.region;
        if (hint) {
          hint.textContent = info.region
            ? `В ссылке выбран регион «${info.regionName}». Оставьте его или переключитесь на «Вся Россия».`
            : 'В ссылке регион не указан — по умолчанию ищем по всей России.';
        }
      } else {
        box.innerHTML = `<span class="badge warn">${esc(info.message || 'проверьте ссылку')}</span>`;
      }
    } catch (err) {
      const box = $('#wPreview');
      if (box) box.textContent = String(err?.message || err);
    }
  }, 250);
}

async function welcomeLogin() {
  state.welcome.loginNote = 'Открываю окно Avito…';
  const st = $('#wLoginState');
  if (st) st.textContent = state.welcome.loginNote;
  try {
    await OpenAvitoLogin();
    state.welcome.loginNote = 'Окно открыто. Войдите в Avito и закройте окно.';
  } catch (err) {
    state.welcome.loginNote = String(err?.message || err || 'не удалось открыть окно');
  }
  const box = $('#wLoginState');
  if (box) box.textContent = state.welcome.loginNote;
  clearInterval(welcomeLoginTimer);
  const setNote = (text) => {
    state.welcome.loginNote = text;
    const el = $('#wLoginState');
    if (el) el.textContent = text;
  };
  welcomeLoginTimer = setInterval(async () => {
    if (state.screen !== 'welcome') {
      clearInterval(welcomeLoginTimer);
      return;
    }
    try {
      const open = await IsLoginOpen();
      if (open) return;
      // Окно закрылось: проверяем, сохранилась ли сессия, и достаём имя.
      clearInterval(welcomeLoginTimer);
      setNote('Окно закрыто. Проверяю вход…');
      await CheckAvitoSession();
      welcomeLoginTimer = setInterval(async () => {
        try {
          const sess = await GetAvitoSession();
          if (sess.checking) return;
          clearInterval(welcomeLoginTimer);
          state.session = sess;
          setNote(
            sess.loggedIn
              ? `Вход выполнен: ${sess.name || 'аккаунт Avito'}`
              : sess.error || 'Вход не подтверждён — откройте Avito и войдите снова'
          );
        } catch {
          clearInterval(welcomeLoginTimer);
        }
      }, 1200);
    } catch {
      /* приложение ещё поднимается */
    }
  }, 2000);
}

async function startFromWelcome(withScan) {
  const link = ($('#wLink')?.value || '').trim();
  const region = $('#wRegion')?.value || 'all';
  const reset = !!$('#wReset')?.checked;
  const errBox = $('#wErr');
  if (!link) {
    if (errBox) errBox.textContent = 'Вставьте ссылку на выдачу Avito';
    return;
  }
  if (state.welcome.busy) return;
  state.welcome.busy = true;
  state.welcome.error = '';
  const btn = $('#wStart');
  if (btn) btn.disabled = true;
  try {
    await SaveSetup(link, region, reset);
    state.setup = { ...(state.setup || {}), onboarded: true, installed: true, link, region };
    state.welcome.busy = false;
    await enterApp();
    if (withScan) runScan(false);
  } catch (err) {
    state.welcome.busy = false;
    state.welcome.error = String(err?.message || err);
    if (errBox) errBox.textContent = state.welcome.error;
    if (btn) btn.disabled = false;
  }
}

async function enterApp() {
  state.screen = 'main';
  mountShell();
  await tick();
  await loadTab();
  // Проверка входа в фоне, но не чаще раза в 6 часов: лишние заходы
  // на Avito только приближают блокировку по IP.
  const sess = state.session;
  const checked = Date.parse(sess?.checkedAt || '');
  const stale = !Number.isFinite(checked) || Date.now() - checked > 6 * 3600 * 1000;
  if (stale) CheckAvitoSession().catch(() => {});
  wasLoginOpen = state.loginOpen;
}

/* ===== Настройки ===== */

async function renderSettings() {
  let setup = state.setup || {};
  try {
    const [settings, regions, auto, autoCmd, freshSetup, session] = await Promise.all([
      GetSettings(),
      GetRegions(),
      GetAutostart(),
      GetAutostartCommand(),
      GetSetup(),
      GetAvitoSession(),
    ]);
    state.settings = settings || {};
    state.regions = regions || [];
    state.setup = freshSetup || setup;
    state.session = session || state.session;
    setup = state.setup;
    const s = state.settings;
    const theme = getTheme();
    const region = setup.region || 'all';
    const accent = theme.accent;

    $('#view').innerHTML = `
      <div class="section-head">
        <h2>Настройки</h2>
        <button class="btn ghost small-btn" id="sMaster">Открыть мастер настройки</button>
      </div>

      <div class="settings-grid">
        <section class="panel settings-card">
          <h3>Товар и регион</h3>
          <p class="muted small">Ссылка на выдачу Avito, которую парсим. Смена ссылки сбрасывает цены прошлого товара.</p>
          <label class="field"><span>Ссылка Avito</span>
            <input id="sLink" type="text" spellcheck="false" value="${esc(setup.link || '')}" />
          </label>
          <div class="preview-row"><span id="sPreview" class="muted small"></span></div>
          <div class="field-row">
            <label class="field grow"><span>Регион</span>
              <select id="sRegion">${regionOptions(region)}</select>
            </label>
            <label class="switch"><input type="checkbox" id="sReset" /><span>Стереть цены</span></label>
          </div>
          <div class="wrow">
            <button class="btn" id="sSaveProduct">Сохранить товар</button>
            <span class="muted small" id="sProductMsg"></span>
          </div>
        </section>

        <section class="panel settings-card">
          <h3>Поиск и цены</h3>
          <div class="field-row">
            <label class="field"><span>Страниц за скан</span><input id="sScanPages" type="number" min="1" max="20" value="${s.scanPages ?? 3}" /></label>
            <label class="field"><span>Порог сделки, %</span><input id="sDealRatio" type="number" min="10" max="100" value="${Math.round((s.dealRatio ?? 0.65) * 100)}" /></label>
          </div>
          <div class="field-row">
            <label class="field"><span>Мин. объявлений</span><input id="sMinSamples" type="number" min="1" value="${s.minSamples ?? 15}" /></label>
            <label class="field"><span>Цена от, ₽</span><input id="sMinPrice" type="number" min="0" value="${s.minPrice ?? 1000}" /></label>
          </div>
          <div class="field-row">
            <label class="field"><span>Цена до, ₽</span><input id="sPriceMax" type="number" min="0" value="${s.priceMax ?? 200000}" /></label>
            <label class="field"><span>Пауза, с</span><input id="sDelaySec" type="number" min="0" value="${s.delaySec ?? 3}" /></label>
          </div>
          <div class="field-row">
            <label class="field"><span>Интервал автоскана, мин</span><input id="sInterval" type="number" min="1" value="${s.intervalMinutes ?? 120}" /></label>
            <label class="field"><span>Полный сбор, ч</span><input id="sBaselineHours" type="number" min="1" value="${s.baselineHours ?? 720}" /></label>
          </div>
          <label class="switch" title="Приложение само запускает скан каждые N минут, даже когда свёрнуто в трей">
            <input type="checkbox" id="sAutoScan"${s.autoScan ? ' checked' : ''} />
            <span>Автоскан по расписанию</span>
          </label>
          <p class="muted small">Если включено, приложение запускает скан каждые N минут само и присылает в Telegram отчёт о старте, завершении и ошибках — даже когда окно свёрнуто в трей.</p>
        </section>

        <section class="panel settings-card">
          <h3>Telegram</h3>
          <p class="muted small">${setup.telegramSet ? 'Токен сохранён. Введите новый, только чтобы заменить.' : 'Уведомления о сделках приходят в Telegram.'}</p>
          <label class="field"><span>Токен бота</span>
            <input id="sTgToken" type="password" autocomplete="off" placeholder="${setup.telegramSet ? '•••• сохранён' : '123456:ABC…'}" />
          </label>
          <label class="field"><span>Chat ID</span>
            <input id="sTgChat" type="number" value="${s.telegramChat || ''}" placeholder="например -1001234567890" />
          </label>
        </section>

        <section class="panel settings-card">
          <h3>Windows</h3>
          <label class="switch" title="Запускать Avitoparser вместе с Windows свёрнутым в трей">
            <input type="checkbox" id="sAutostart"${auto ? ' checked' : ''} />
            <span>Запускать вместе с Windows</span>
          </label>
          <p class="muted small">Приложение стартует скрытым в трее и продолжает сканы по расписанию. Крестик окна спрашивает: закрыть полностью или свернуть в трей.</p>
          <p class="auto-cmd muted small" id="sAutoCmd">${autoCmd ? 'Windows выполнит: ' + esc(autoCmd) : 'Запись в автозапуске отсутствует'}</p>
        </section>

        <section class="panel settings-card">
          <h3>Аккаунт Avito</h3>
          <div class="account-line">
            <span class="account-dot${session?.loggedIn ? ' on' : ''}" id="sAccDot"></span>
            <div>
              <b id="sAccName">${esc(session?.loggedIn ? session.name || 'Вход выполнен' : 'Вход не выполнен')}</b>
              <div class="muted small" id="sAccMeta">${esc(
                session?.loggedIn
                  ? session.checkedAt
                    ? 'Проверено ' + fmtWhen(session.checkedAt)
                    : 'Сессия сохранена в профиле Chrome'
                  : session?.checking
                    ? 'Открываю Chrome и проверяю профиль…'
                    : session?.error || 'Откройте окно входа и авторизуйтесь'
              )}</div>
            </div>
          </div>
          <div class="wrow">
            <button class="btn ghost small-btn" id="sCheckLogin">Проверить вход</button>
            <button class="btn ghost small-btn" id="sOpenLogin">Войти / сменить аккаунт</button>
          </div>
          <p class="muted small" id="sLoginMsg">${esc(
            session?.loggedIn ? 'Вход подтверждён — имя взято из вашего профиля Avito.' : ''
          )}</p>
        </section>

        <section class="panel settings-card wide">
          <h3>Внешний вид</h3>
          <p class="muted small">Применяется сразу. Настройки хранятся в config.json и переживают обновление приложения.</p>
          <div class="appearance-body">
            <div class="ap-col">
              <div class="setting-line"><b>Акцент</b><span class="muted small">кнопки и свечение</span></div>
              <div class="swatches" id="sAccent">
                ${accentPresets
                  .map(
                    (p) =>
                      `<button class="swatch${p.a === accent ? ' active' : ''}" data-a="${p.a}" data-b="${p.b}" style="--sw-a:${p.a};--sw-b:${p.b}" title="${p.name}"></button>`
                  )
                  .join('')}
              </div>
              <div class="color-row">
                <label class="color-pick">Основной <input type="color" id="sColorA" value="${theme.accent}" /></label>
                <label class="color-pick">Второй <input type="color" id="sColorB" value="${theme.accent2}" /></label>
              </div>

              <label class="field"><span>Шрифт</span>
                <select id="sFont">
                  ${fontOptions.map((f) => `<option value="${f.id}"${theme.font === f.id ? ' selected' : ''}>${f.name}</option>`).join('')}
                </select>
              </label>

              <label class="field"><span>Фон</span>
                <select id="sBg">
                  ${backgroundOptions.map((b) => `<option value="${b.id}"${theme.background === b.id ? ' selected' : ''}>${b.name}</option>`).join('')}
                </select>
              </label>
            </div>

            <div class="ap-col">
              <div class="setting-line"><b>Плотность</b></div>
              <div class="seg" id="sDensity">
                ${densityOptions
                  .map((d) => `<button data-density="${d.id}" class="${theme.density === d.id ? ' active' : ''}">${d.name}</button>`)
                  .join('')}
              </div>

              <div class="setting-line" style="margin-top:16px"><b>Скругление</b><span class="muted small" id="sRadiusVal">${theme.radius} px</span></div>
              <input type="range" id="sRadius" min="8" max="28" step="1" value="${theme.radius}" />

              <div class="setting-line"><b>Размер текста</b><span class="muted small" id="sScaleVal">${theme.scale} px</span></div>
              <input type="range" id="sScale" min="12" max="18" step="1" value="${theme.scale}" />

              <label class="switch" style="margin-top:14px">
                <input type="checkbox" id="sFx"${theme.effects ? ' checked' : ''} />
                <span>Эффекты: звёзды, переливы, блики</span>
              </label>
              <div class="wrow"><button class="btn ghost small-btn" id="sThemeReset">Сбросить оформление</button></div>
            </div>
          </div>
        </section>
      </div>

      <div class="settings-foot">
        <button class="btn" id="sSave">Сохранить настройки</button>
        <span class="muted small" id="sMsg"></span>
      </div>`;

    bindSettings();
  } catch (err) {
    $('#view').innerHTML = `<div class="panel"><div class="status-err">Не удалось открыть настройки: ${esc(
      err?.message || err
    )}</div></div>`;
  }
}

function bindSettings() {
  const msg = (id, text, cls) => {
    const el = $(id);
    if (el) {
      el.textContent = text;
      el.className = cls || 'muted small';
    }
  };

  let linkTimer = 0;
  const link = $('#sLink');
  if (link) {
    const preview = async () => {
      try {
        const info = await ParseLink(link.value);
        msg('#sPreview', info.ok ? info.message : info.message || 'проверьте ссылку', info.ok ? 'muted small' : 'status-err small');
        if (info.ok && info.region) $('#sRegion').value = info.region;
      } catch {
        /* ignore */
      }
    };
    link.addEventListener('input', () => {
      clearTimeout(linkTimer);
      linkTimer = setTimeout(preview, 300);
    });
  }

  $('#sSaveProduct').addEventListener('click', async () => {
    const btn = $('#sSaveProduct');
    btn.disabled = true;
    try {
      await SaveSetup(link.value.trim(), $('#sRegion').value || 'all', !!$('#sReset').checked);
      msg('#sProductMsg', 'Сохранено', 'muted small');
      state.setup = await GetSetup();
    } catch (err) {
      msg('#sProductMsg', String(err?.message || err), 'status-err small');
    } finally {
      btn.disabled = false;
    }
  });

  $('#sAutostart').addEventListener('change', async (e) => {
    try {
      await SetAutostart(e.target.checked);
      const cmd = await GetAutostartCommand();
      const line = $('#sAutoCmd');
      if (line) line.textContent = cmd ? `Windows выполнит: ${cmd}` : 'Запись в автозапуске отсутствует';
      msg(
        '#sMsg',
        e.target.checked ? 'Автозапуск включён — запись добавлена в реестр Windows' : 'Автозапуск выключен',
        'muted small'
      );
      flashNotice(
        e.target.checked
          ? 'Автозапуск добавлен: при входе в Windows Avitoparser откроется скрытым в трее.'
          : 'Автозапуск отключён — приложение больше не будет стартовать с Windows.'
      );
    } catch (err) {
      e.target.checked = !e.target.checked;
      msg('#sMsg', String(err?.message || err), 'status-err small');
    }
  });

  $('#sCheckLogin')?.addEventListener('click', async () => {
    const btn = $('#sCheckLogin');
    if (btn) btn.disabled = true;
    try {
      state.session = await CheckAvitoSession();
      renderSessionCard();
    } catch (err) {
      msg('#sLoginMsg', String(err?.message || err), 'status-err small');
    } finally {
      setTimeout(() => {
        if (btn) btn.disabled = false;
      }, 1200);
    }
  });

  $('#sOpenLogin')?.addEventListener('click', openLogin);

  $('#sAccent').addEventListener('click', (e) => {
    const sw = e.target.closest('.swatch');
    if (!sw) return;
    saveTheme({ accent: sw.dataset.a, accent2: sw.dataset.b });
    document.querySelectorAll('#sAccent .swatch').forEach((el) => el.classList.toggle('active', el === sw));
    const a = $('#sColorA');
    const b = $('#sColorB');
    if (a) a.value = sw.dataset.a;
    if (b) b.value = sw.dataset.b;
  });

  const bindColor = (id, key) => {
    const el = $(id);
    if (!el) return;
    el.addEventListener('input', () => {
      saveTheme({ [key]: el.value });
      document.querySelectorAll('#sAccent .swatch').forEach((s) => s.classList.remove('active'));
    });
  };
  bindColor('#sColorA', 'accent');
  bindColor('#sColorB', 'accent2');

  $('#sFont')?.addEventListener('change', (e) => saveTheme({ font: e.target.value }));
  $('#sBg')?.addEventListener('change', (e) => saveTheme({ background: e.target.value }));

  $('#sDensity')?.addEventListener('click', (e) => {
    const b = e.target.closest('[data-density]');
    if (!b) return;
    saveTheme({ density: b.dataset.density });
    document.querySelectorAll('#sDensity button').forEach((x) => x.classList.toggle('active', x === b));
  });

  $('#sRadius')?.addEventListener('input', (e) => {
    const v = Number(e.target.value);
    const label = $('#sRadiusVal');
    if (label) label.textContent = v + ' px';
    saveTheme({ radius: v });
  });

  $('#sScale')?.addEventListener('input', (e) => {
    const v = Number(e.target.value);
    const label = $('#sScaleVal');
    if (label) label.textContent = v + ' px';
    saveTheme({ scale: v });
  });

  $('#sFx')?.addEventListener('change', (e) => saveTheme({ effects: e.target.checked }));

  $('#sThemeReset')?.addEventListener('click', () => {
    resetTheme();
    renderSettings();
  });

  $('#sMaster').addEventListener('click', () => {
    state.welcome = { link: state.setup?.link || '', region: state.setup?.region || '', info: null, busy: false, error: '', loginNote: 'Окно ещё не открывалось' };
    renderWelcome();
  });

  $('#sSave').addEventListener('click', saveSettingsForm);
}

async function saveSettingsForm() {
  const base = state.settings || {};
  const num = (id, def) => {
    const v = parseInt(($(id)?.value || '').replace(/\s/g, ''), 10);
    return Number.isFinite(v) ? v : def;
  };
  const tokenInput = ($('#sTgToken')?.value || '').trim();
  const data = {
    telegramToken: tokenInput,
    telegramChat: num('#sTgChat', base.telegramChat || 0),
    dealRatio: num('#sDealRatio', Math.round((base.dealRatio ?? 0.65) * 100)) / 100,
    minSamples: num('#sMinSamples', base.minSamples ?? 15),
    intervalMinutes: num('#sInterval', base.intervalMinutes ?? 120),
    autoScan: !!$('#sAutoScan')?.checked,
    baselineHours: num('#sBaselineHours', base.baselineHours ?? 720),
    scanPages: num('#sScanPages', base.scanPages ?? 3),
    regions: base.regions && base.regions.length ? base.regions : ['all'],
    priceMax: num('#sPriceMax', base.priceMax ?? 200000),
    minPrice: num('#sMinPrice', base.minPrice ?? 1000),
    delaySec: num('#sDelaySec', base.delaySec ?? 3),
  };
  const btn = $('#sSave');
  btn.disabled = true;
  try {
    await SaveSettings(data);
    state.settings = { ...base, ...data };
    $('#sTgToken').value = '';
    const msg = $('#sMsg');
    if (msg) {
      msg.textContent = 'Настройки сохранены';
      msg.className = 'muted small';
    }
  } catch (err) {
    const msg = $('#sMsg');
    if (msg) {
      msg.textContent = String(err?.message || err);
      msg.className = 'status-err small';
    }
  } finally {
    btn.disabled = false;
  }
}

/* ===== Действия ===== */

async function runScan(full) {
  if (state.scanning) return;
  state.scanning = true;
  renderTopbar();
  try {
    if (full) await StartFullScan();
    else await StartScan();
  } catch (err) {
    state.scanning = false;
    state.status = { ...(state.status || {}), lastErr: String(err?.message || err) };
    renderStatus();
    renderTopbar();
    return;
  }
  if (state.tab === 'logs') loadTab();
}

/* ===== Опрос состояния ===== */

let wasScanning = false;
let wasLoginOpen = false;

// Если окно долго было скрыто в трее, WebView2 иногда просыпается с
// застывшим интерфейсом: тики не идут, кнопки не реагируют. Тогда
// перезагружаем страницу — все данные приложение снова прочитает с диска.
let lastTickAt = Date.now();

function checkAlive() {
  if (document.visibilityState !== 'visible') return;
  if (Date.now() - lastTickAt > 5 * 60 * 1000) {
    lastTickAt = Date.now();
    window.location.reload();
  }
}

document.addEventListener('visibilitychange', checkAlive);
window.addEventListener('focus', checkAlive);

async function tick() {
  lastTickAt = Date.now();
  if (state.screen !== 'main') return;
  try {
    const [status, scanning, loginOpen, session] = await Promise.all([
      GetStatus(),
      IsScanning(),
      IsLoginOpen(),
      GetAvitoSession(),
    ]);
    state.status = status;
    state.scanning = scanning;
    state.loginOpen = loginOpen;
    state.session = session;
    renderStatus();
    renderTopbar();

    // Окно входа только что закрылось — проверяем сессию и имя аккаунта.
    if (wasLoginOpen && !loginOpen) {
      CheckAvitoSession().catch(() => {});
    }
    wasLoginOpen = loginOpen;

    // Скан закончился — перечитываем данные текущей вкладки.
    if (wasScanning && !scanning) {
      offersDirty = true;
      if (!state.detailId) loadTab();
    }
    wasScanning = scanning;

    if (state.tab === 'logs' && !state.detailId) {
      const logs = (await GetLogs()) || [];
      const changed =
        logs.length !== state.logs.length || logs[logs.length - 1] !== state.logs[state.logs.length - 1];
      if (changed) {
        state.logs = logs;
        renderLogs();
      }
    }
  } catch (err) {
    // Приложение ещё поднимается — повторим на следующем тике.
  }
}

// Мастер нужен только на свежей установке: отметка в data/install.json
// или уже собранные данные означают, что человек всё настроил.
function needsWelcome(setup) {
  if (!setup) return false;
  if (setup.installed || setup.onboarded) return false;
  if (setup.hasData) {
    // Данные есть, а отметки нет (старая версия) — молча ставим отметку.
    SkipWelcome().catch(() => {});
    return false;
  }
  return true;
}

window.addEventListener('DOMContentLoaded', async () => {
  applyTheme(loadCached()); // сразу, чтобы не мигало белым
  startBackdrop();
  runSplash();
  try {
    state.setup = await GetSetup();
  } catch {
    state.setup = { onboarded: true, installed: true };
  }
  // Кэш мог отстать от config.json — подтягиваем настоящую тему.
  syncThemeFromConfig();
  if (needsWelcome(state.setup)) {
    await renderWelcome();
  } else {
    await enterApp();
  }
  setInterval(tick, 4000);
  setInterval(checkAlive, 30000);
});
