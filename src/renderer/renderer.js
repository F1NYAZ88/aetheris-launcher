const state = {
  settings: null,
  serverIp: '159.194.243.222',
  systemRamMb: 8192,
  installedVersions: [],
  modpack: null,
  javaInstallations: [],
  isGameRunning: false,
  isBusy: false,
  snowEnabled: false,
  windowActive: !document.hidden,
  activeTab: 'play',
  serverStatus: { checking: false, data: null },
};

const dropdownRegistry = new Map();

function closeAllDropdowns(exceptId = null) {
  for (const [id, dd] of dropdownRegistry.entries()) {
    if (id !== exceptId) dd.close();
  }
}

function createDropdown(containerId, { options = [], value = '', onChange = null } = {}) {
  const root = el(containerId);
  if (!root) return null;
  const trigger = root.querySelector('.apple-select-trigger');
  const labelEl = root.querySelector('.apple-select-label');
  const menu = root.querySelector('.apple-select-menu');

  let currentOptions = options;
  let currentValue = String(value ?? '');

  const close = () => {
    root.classList.remove('is-open');
    menu.classList.add('hidden');
    trigger.setAttribute('aria-expanded', 'false');
  };

  const open = () => {
    closeAllDropdowns(containerId);
    root.classList.add('is-open');
    menu.classList.remove('hidden');
    trigger.setAttribute('aria-expanded', 'true');
  };

  const renderOptions = () => {
    menu.innerHTML = '';
    const matched = currentOptions.find((o) => String(o.value) === currentValue) || currentOptions[0];
    if (matched) {
      labelEl.textContent = matched.label;
      root.dataset.value = String(matched.value);
    }

    for (const opt of currentOptions) {
      const optVal = String(opt.value);
      const isSelected = optVal === currentValue;
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = `apple-select-option${isSelected ? ' is-selected' : ''}`;
      btn.setAttribute('role', 'option');
      btn.setAttribute('aria-selected', isSelected ? 'true' : 'false');

      const txt = document.createElement('span');
      txt.className = 'apple-select-option-text';
      txt.textContent = opt.label;

      const chk = document.createElement('span');
      chk.className = 'apple-select-check';
      chk.textContent = '✓';

      btn.appendChild(txt);
      btn.appendChild(chk);
      btn.addEventListener('click', () => {
        const changed = currentValue !== optVal;
        setValue(optVal);
        close();
        if (changed && onChange) {
          onChange(optVal);
        }
      });
      menu.appendChild(btn);
    }
  };

  const setValue = (val) => {
    currentValue = String(val ?? '');
    renderOptions();
  };

  const setOptions = (nextOptions) => {
    currentOptions = Array.isArray(nextOptions) ? nextOptions : [];
    renderOptions();
  };

  trigger.addEventListener('click', (e) => {
    e.stopPropagation();
    if (root.classList.contains('is-open')) close();
    else open();
  });

  const api = {
    getValue: () => currentValue,
    setValue,
    setOptions,
    close,
  };
  dropdownRegistry.set(containerId, api);
  renderOptions();
  return api;
}

const MAX_LOG_LINES = 450;
let logLines = [];
let logDirty = false;
let logRafId = null;

const el = (id) => document.getElementById(id);

async function copyText(text) {
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text);
      return;
    }
  } catch {
    // Fallback for WebKitGTK / non-secure contexts
  }
  const ta = document.createElement('textarea');
  ta.value = text;
  ta.style.position = 'fixed';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.select();
  document.execCommand('copy');
  ta.remove();
}

function showToast(message, isError = false) {
  const container = el('toastContainer');
  const item = document.createElement('div');
  item.className = `toast${isError ? ' error' : ''}`;
  item.textContent = message;
  container.appendChild(item);
  setTimeout(() => {
    item.classList.add('leaving');
    setTimeout(() => item.remove(), 140);
  }, 4000);
}

function flushConsoleDom() {
  logRafId = null;
  if (!logDirty) return;
  const out = el('consoleOutput');
  if (!out) return;
  out.textContent = logLines.join('\n');
  out.scrollTop = out.scrollHeight;
  logDirty = false;
}

function clearLogs() {
  logLines = [];
  logDirty = false;
  if (logRafId) {
    cancelAnimationFrame(logRafId);
    logRafId = null;
  }
  const out = el('consoleOutput');
  if (out) out.textContent = '';
}

function appendLog(text) {
  if (!text) return;
  const chunks = String(text).replace(/\r\n/g, '\n').split('\n');
  if (logLines.length > 0 && chunks.length > 0) {
    logLines[logLines.length - 1] += chunks[0];
    for (let i = 1; i < chunks.length; i++) {
      logLines.push(chunks[i]);
    }
  } else {
    logLines.push(...chunks);
  }
  if (logLines.length > MAX_LOG_LINES) {
    logLines = logLines.slice(-MAX_LOG_LINES);
  }
  logDirty = true;
  if (state.activeTab === 'console' && !logRafId) {
    logRafId = requestAnimationFrame(flushConsoleDom);
  }
}

function setProgress(message, percent) {
  el('progressMessage').textContent = message;
  const clamped = Math.max(0, Math.min(100, Number(percent) || 0));
  el('progressFill').style.width = `${clamped}%`;
}

function setBusy(busy) {
  state.isBusy = busy;
  updateLaunchControls();
}

function updateLaunchControls() {
  const launchBtn = el('btnLaunchGame');
  const killBtn = el('btnKillGame');
  if (state.isGameRunning) {
    launchBtn.disabled = true;
    launchBtn.textContent = 'Запущено';
    killBtn.classList.remove('hidden');
  } else {
    launchBtn.disabled = state.isBusy;
    launchBtn.textContent = state.isBusy ? 'Подготовка...' : 'Играть';
    killBtn.classList.add('hidden');
  }
}

const TAB_TITLES = {
  play: 'Играть',
  mods: 'Моды',
  accounts: 'Аккаунты',
  settings: 'Настройки',
  console: 'Консоль',
};

function switchTab(tabName) {
  state.activeTab = tabName;
  document.querySelectorAll('.nav-item').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.tab === tabName);
  });
  document.querySelectorAll('.tab-panel').forEach((panel) => {
    panel.classList.toggle('active', panel.id === `tab-${tabName}`);
  });
  const topTitle = el('topbarTitle');
  if (topTitle) {
    topTitle.textContent = TAB_TITLES[tabName] || 'Aetheris';
  }
  if (tabName === 'console' && logDirty && !logRafId) {
    logRafId = requestAnimationFrame(flushConsoleDom);
  }
}

function getSelectedAccount() {
  const accounts = state.settings?.accounts || [];
  return accounts.find((a) => a.id === state.settings?.selectedAccountId) || accounts[0] || null;
}

function renderAccountSummary() {
  const acc = getSelectedAccount();
  const avatar = el('sidebarAvatar');
  const topName = el('topAccountName');
  if (acc) {
    el('sidebarUsername').textContent = acc.username;
    el('sidebarAccountType').textContent = 'Локальный профиль';
    avatar.innerHTML = `<img src="https://mc-heads.net/avatar/${encodeURIComponent(acc.username)}/64" alt="" />`;
    el('summaryAccount').textContent = acc.username;
    if (topName) topName.textContent = acc.username;
  } else {
    el('sidebarUsername').textContent = 'Нет аккаунта';
    el('sidebarAccountType').textContent = 'Войти';
    avatar.textContent = '?';
    el('summaryAccount').textContent = 'Не выбран';
    if (topName) topName.textContent = 'Войти';
  }
}

function renderAccountsList() {
  const container = el('accountsList');
  container.innerHTML = '';
  const accounts = state.settings?.accounts || [];
  const selectedId = state.settings?.selectedAccountId;

  if (accounts.length === 0) {
    container.innerHTML = '<div class="muted small">Нет сохранённых аккаунтов.</div>';
    return;
  }

  for (const acc of accounts) {
    const isActive = acc.id === selectedId;
    const item = document.createElement('div');
    item.className = `list-item${isActive ? ' active' : ''}`;

    const main = document.createElement('div');
    main.className = 'list-item-main';

    const avatar = document.createElement('div');
    avatar.className = 'avatar-box';
    avatar.innerHTML = `<img src="https://mc-heads.net/avatar/${encodeURIComponent(acc.username)}/64" alt="" />`;

    const info = document.createElement('div');
    const title = document.createElement('div');
    title.className = 'list-item-title';
    title.textContent = acc.username;

    const sub = document.createElement('div');
    sub.className = 'list-item-sub';
    sub.textContent = 'Offline · ' + acc.uuid;

    info.appendChild(title);
    info.appendChild(sub);
    main.appendChild(avatar);
    main.appendChild(info);

    const actions = document.createElement('div');
    actions.className = 'row-gap';

    if (!isActive) {
      const btnUse = document.createElement('button');
      btnUse.className = 'btn btn-secondary btn-sm';
      btnUse.textContent = 'Выбрать';
      btnUse.addEventListener('click', async () => {
        state.settings = await window.launcherAPI.selectAccount(acc.id);
        renderAccountsList();
        renderAccountSummary();
      });
      actions.appendChild(btnUse);
    } else {
      const badge = document.createElement('span');
      badge.className = 'badge badge-accent';
      badge.textContent = 'Активен';
      actions.appendChild(badge);
    }

    const btnDel = document.createElement('button');
    btnDel.className = 'btn btn-secondary btn-sm';
    btnDel.textContent = 'Удалить';
    btnDel.addEventListener('click', async () => {
      state.settings = await window.launcherAPI.removeAccount(acc.id);
      renderAccountsList();
      renderAccountSummary();
    });
    actions.appendChild(btnDel);

    item.appendChild(main);
    item.appendChild(actions);
    container.appendChild(item);
  }
}

function renderModpack() {
  const pack = state.modpack;
  if (!pack) return;

  const optContainer = el('modsOptList');
  const qolContainer = el('modsQolList');
  const jarsContainer = el('installedJarsList');
  if (!optContainer || !qolContainer || !jarsContainer) return;

  const enabledSet = new Set(pack.enabledSlugs || []);
  const hasTargetFabric = (state.installedVersions || []).some(
    (v) => v.loader === 'fabric' && (v.inheritsFrom === pack.mcVersion || v.id.endsWith(`-${pack.mcVersion}`))
  );

  el('playPackStatus').textContent =
    hasTargetFabric && pack.installedJars.length > 0
      ? `Готова (${pack.installedJars.length} модов)`
      : `Выбрано ${enabledSet.size} модов`;

  el('modsLastSynced').textContent = pack.lastSyncedAt
    ? `Обновлено: ${new Date(pack.lastSyncedAt).toLocaleString('ru-RU')}`
    : 'Не синхронизировано';

  optContainer.innerHTML = '';
  qolContainer.innerHTML = '';

  for (const mod of pack.mods) {
    const label = document.createElement('label');
    label.className = 'mod-toggle-item';

    const chk = document.createElement('input');
    chk.type = 'checkbox';
    chk.checked = mod.required || enabledSet.has(mod.slug);
    chk.disabled = Boolean(mod.required);
    chk.addEventListener('change', async () => {
      const nextSet = new Set(state.modpack.enabledSlugs || []);
      if (chk.checked) nextSet.add(mod.slug);
      else nextSet.delete(mod.slug);
      state.modpack = await window.launcherAPI.setEnabledMods(Array.from(nextSet));
      renderModpack();
    });

    const body = document.createElement('div');
    body.className = 'mod-toggle-body';

    const head = document.createElement('div');
    head.className = 'mod-toggle-head';

    const title = document.createElement('span');
    title.className = 'list-item-title';
    title.textContent = mod.name;

    const badge = document.createElement('span');
    badge.className = `badge${mod.required ? ' badge-accent' : ''}`;
    badge.textContent = mod.required ? 'База' : 'Опция';

    head.appendChild(title);
    head.appendChild(badge);

    const desc = document.createElement('div');
    desc.className = 'list-item-sub';
    desc.textContent = mod.description;

    body.appendChild(head);
    body.appendChild(desc);
    label.appendChild(chk);
    label.appendChild(body);

    if (mod.category === 'optimization') {
      optContainer.appendChild(label);
    } else {
      qolContainer.appendChild(label);
    }
  }

  jarsContainer.innerHTML = '';
  if (!pack.installedJars || pack.installedJars.length === 0) {
    jarsContainer.innerHTML = '<div class="muted small">Папка mods пуста — скачается при запуске или по кнопке «Обновить».</div>';
  } else {
    for (const jar of pack.installedJars) {
      const chip = document.createElement('span');
      chip.className = 'jar-chip';
      chip.textContent = jar;
      jarsContainer.appendChild(chip);
    }
  }
}

function renderSettingsForm() {
  const s = state.settings;
  if (!s) return;

  const maxSystemCap = Math.min(16384, Math.max(2048, Math.floor(state.systemRamMb / 256) * 256));
  el('ramMaxRange').max = String(maxSystemCap);
  el('ramMinRange').max = String(maxSystemCap);
  el('systemRamLabel').textContent = `Система: ${state.systemRamMb} МБ`;

  el('ramMinRange').value = String(s.ramMinMb);
  el('ramMaxRange').value = String(s.ramMaxMb);
  el('ramMinVal').textContent = `${s.ramMinMb} МБ`;
  el('ramMaxVal').textContent = `${s.ramMaxMb} МБ`;

  el('javaPathInput').value = s.javaPath || '';
  el('jvmArgsInput').value = s.jvmArgs || '';
  el('gameDirInput').value = s.gameDir || '';
  el('winWidthInput').value = String(s.windowWidth || 854);
  el('winHeightInput').value = String(s.windowHeight || 480);
  el('chkHideOnStart').checked = Boolean(s.closeLauncherOnStart);
  const themeDd = dropdownRegistry.get('themeSelect');
  if (themeDd) themeDd.setValue(normalizeTheme(s.theme));

  applyTheme(s.theme);
  applySnow(Boolean(s.snowEnabled));
  applySidebarCollapsed(Boolean(s.sidebarCollapsed));
  renderServerSection();
  updateLaunchControls();
  renderJavaSelect();
}

function renderJavaSelect() {
  const dd = dropdownRegistry.get('javaDetectedSelect');
  if (!dd) return;
  const opts = [{ value: '', label: 'Автовыбор' }];
  for (const j of state.javaInstallations) {
    opts.push({ value: j.path, label: `Java ${j.major} — ${j.path}` });
  }
  dd.setOptions(opts);
  dd.setValue(state.settings?.javaPath || '');
}

const snowController = {
  rafId: null,
  flakes: [],
  running: false,
  resizeBound: false,
  lastFrameAt: 0,

  resizeCanvas() {
    const canvas = el('snowCanvas');
    if (!canvas) return;
    canvas.width = window.innerWidth;
    canvas.height = window.innerHeight;
  },

  releaseCanvasBuffer() {
    const canvas = el('snowCanvas');
    if (!canvas) return;
    canvas.width = 0;
    canvas.height = 0;
  },

  initFlakes() {
    const w = window.innerWidth || 1080;
    const h = window.innerHeight || 700;
    const count = 36;
    this.flakes = Array.from({ length: count }, () => ({
      x: Math.random() * w,
      y: Math.random() * h,
      r: 1.4 + Math.random() * 2.2,
      vy: 0.75 + Math.random() * 1.3,
      vx: (Math.random() - 0.5) * 0.45,
      phase: Math.random() * Math.PI * 2,
      alpha: 0.35 + Math.random() * 0.45,
    }));
  },

  tick(now = performance.now()) {
    if (!this.running) return;
    this.rafId = requestAnimationFrame((ts) => this.tick(ts));

    if (now - this.lastFrameAt < 32) return;
    this.lastFrameAt = now;

    const canvas = el('snowCanvas');
    if (!canvas || canvas.width === 0 || canvas.height === 0) return;
    const ctx = canvas.getContext('2d');
    const w = canvas.width;
    const h = canvas.height;
    const isLight = document.documentElement.dataset.theme === 'light';

    ctx.clearRect(0, 0, w, h);

    for (const f of this.flakes) {
      f.phase += 0.025;
      f.y += f.vy;
      f.x += f.vx + Math.sin(f.phase) * 0.4;

      if (f.y > h + 6) {
        f.y = -6;
        f.x = Math.random() * w;
      }
      if (f.x > w + 6) f.x = -6;
      if (f.x < -6) f.x = w + 6;

      ctx.beginPath();
      ctx.arc(f.x, f.y, f.r, 0, Math.PI * 2);
      ctx.fillStyle = isLight
        ? `rgba(100, 116, 139, ${f.alpha * 0.45})`
        : `rgba(255, 255, 255, ${f.alpha * 0.72})`;
      ctx.fill();
    }
  },

  start() {
    const canvas = el('snowCanvas');
    if (!canvas) return;
    canvas.classList.remove('hidden');
    if (!this.resizeBound) {
      window.addEventListener('resize', () => {
        if (this.running) this.resizeCanvas();
      });
      this.resizeBound = true;
    }
    this.resizeCanvas();
    if (this.flakes.length === 0) this.initFlakes();
    if (!this.running) {
      this.running = true;
      this.lastFrameAt = 0;
      this.tick();
    }
  },

  stop(releaseMemory = false) {
    this.running = false;
    if (this.rafId) {
      cancelAnimationFrame(this.rafId);
      this.rafId = null;
    }
    const canvas = el('snowCanvas');
    if (canvas) {
      if (releaseMemory) {
        this.releaseCanvasBuffer();
      } else if (canvas.width > 0 && canvas.height > 0) {
        const ctx = canvas.getContext('2d');
        ctx.clearRect(0, 0, canvas.width, canvas.height);
      }
      canvas.classList.add('hidden');
    }
  },
};

function syncSnowRuntime() {
  const shouldRun = Boolean(state.snowEnabled) && state.windowActive && !document.hidden && !state.isGameRunning;
  if (shouldRun) {
    snowController.start();
  } else {
    snowController.stop(true);
  }
}

function normalizeTheme(theme) {
  return theme === 'light' ? 'light' : 'dark';
}

function applyTheme(theme) {
  const normalized = normalizeTheme(theme);
  document.documentElement.dataset.theme = normalized;

  const iconHref = normalized === 'light' ? '#ico-sun' : '#ico-moon';
  const labelText = normalized === 'light' ? 'Светлая' : 'Тёмная';

  const quickIcon = el('quickThemeIcon');
  const topIcon = el('topThemeIcon');
  if (quickIcon) quickIcon.setAttribute('href', iconHref);
  if (topIcon) topIcon.setAttribute('href', iconHref);

  const quickLabel = el('quickThemeLabel');
  if (quickLabel) quickLabel.textContent = labelText;

  const themeDd = dropdownRegistry.get('themeSelect');
  if (themeDd) themeDd.setValue(normalized);

  if (window.launcherAPI?.setWindowTheme) {
    window.launcherAPI.setWindowTheme(normalized).catch(() => {});
  }
}

function renderServerSection() {
  const ipEl = el('serverIpDisplay');
  if (ipEl) ipEl.textContent = state.serverIp;

  const dot = el('serverStatusDot');
  const statusText = el('serverStatusText');
  if (!dot || !statusText) return;

  dot.classList.remove('is-online', 'is-offline', 'is-checking');

  if (state.serverStatus.checking) {
    dot.classList.add('is-checking');
    statusText.textContent = 'Проверка...';
    return;
  }

  const info = state.serverStatus.data;
  if (!info) {
    dot.classList.add('is-checking');
    statusText.textContent = 'Не проверен';
    return;
  }

  if (info.online) {
    dot.classList.add('is-online');
    statusText.textContent = `${info.playersOnline}/${info.playersMax} · ${info.pingMs} мс`;
  } else {
    dot.classList.add('is-offline');
    statusText.textContent = 'Офлайн';
  }
}

// Target server launch: December 26, 2026 at 16:00 MSK (UTC+3)
const SERVER_LAUNCH_AT_MS = Date.parse('2026-12-26T16:00:00+03:00');
let countdownTimerId = null;

function formatCountdownParts(nowMs = Date.now()) {
  const diff = SERVER_LAUNCH_AT_MS - nowMs;
  if (!Number.isFinite(diff) || diff <= 0) {
    return { launched: true, days: '00', hours: '00', minutes: '00', seconds: '00' };
  }
  const totalSec = Math.floor(diff / 1000);
  const days = Math.floor(totalSec / 86400);
  const hours = Math.floor((totalSec % 86400) / 3600);
  const minutes = Math.floor((totalSec % 3600) / 60);
  const seconds = totalSec % 60;
  const pad = (n) => String(n).padStart(2, '0');
  return {
    launched: false,
    days: pad(days),
    hours: pad(hours),
    minutes: pad(minutes),
    seconds: pad(seconds),
  };
}

function updateCountdownUI(nowMs = Date.now()) {
  const grid = el('countdownGrid');
  const live = el('countdownLive');
  const label = el('countdownLabel');
  const cdDays = el('cdDays');
  const cdHours = el('cdHours');
  const cdMinutes = el('cdMinutes');
  const cdSeconds = el('cdSeconds');
  if (!grid || !live || !cdDays || !cdHours || !cdMinutes || !cdSeconds) return;

  const parts = formatCountdownParts(nowMs);
  if (parts.launched) {
    grid.classList.add('hidden');
    live.classList.remove('hidden');
    if (label) label.textContent = 'Открытие сервера';
    if (countdownTimerId) {
      clearInterval(countdownTimerId);
      countdownTimerId = null;
    }
    return;
  }

  grid.classList.remove('hidden');
  live.classList.add('hidden');
  if (label) label.textContent = 'До запуска сервера';
  cdDays.textContent = parts.days;
  cdHours.textContent = parts.hours;
  cdMinutes.textContent = parts.minutes;
  cdSeconds.textContent = parts.seconds;
}

function startCountdownTimer() {
  updateCountdownUI();
  if (countdownTimerId) clearInterval(countdownTimerId);
  if (Date.now() < SERVER_LAUNCH_AT_MS) {
    countdownTimerId = setInterval(() => updateCountdownUI(), 1000);
  }
}

async function refreshServerStatus() {
  state.serverStatus = { checking: true, data: state.serverStatus.data };
  renderServerSection();
  try {
    const res = await window.launcherAPI.pingServer(state.serverIp);
    state.serverStatus = { checking: false, data: res };
  } catch (err) {
    state.serverStatus = { checking: false, data: { online: false, error: err.message } };
  }
  renderServerSection();
}

function applySnow(enabled) {
  const active = Boolean(enabled);
  state.snowEnabled = active;
  if (state.settings) {
    state.settings.snowEnabled = active;
  }

  const quickSnow = el('btnQuickSnow');
  const topSnow = el('btnTopSnow');
  if (quickSnow) quickSnow.classList.toggle('active', active);
  if (topSnow) topSnow.classList.toggle('active', active);

  const quickSnowLabel = el('quickSnowLabel');
  if (quickSnowLabel) quickSnowLabel.textContent = active ? 'Снег: вкл' : 'Снег';

  const chk = el('chkSnowEnabled');
  if (chk) chk.checked = active;

  syncSnowRuntime();
}

async function setSnowEnabled(nextSnow) {
  const active = Boolean(nextSnow);
  applySnow(active);
  state.settings = await window.launcherAPI.updateSettings({ snowEnabled: active });
  applySnow(state.settings.snowEnabled);
}

function applySidebarCollapsed(collapsed) {
  const isHidden = Boolean(collapsed);
  const shell = el('appShell');
  if (shell) shell.classList.toggle('sidebar-hidden', isHidden);
}

async function toggleTheme() {
  const current = normalizeTheme(state.settings?.theme);
  const nextTheme = current === 'dark' ? 'light' : 'dark';
  applyTheme(nextTheme);
  state.settings = await window.launcherAPI.updateSettings({ theme: nextTheme });
}

async function toggleSnow() {
  await setSnowEnabled(!state.snowEnabled);
}

async function toggleSidebar() {
  const nextCollapsed = !Boolean(state.settings?.sidebarCollapsed);
  applySidebarCollapsed(nextCollapsed);
  state.settings = await window.launcherAPI.updateSettings({ sidebarCollapsed: nextCollapsed });
}

async function startGameLaunch() {
  if (state.isBusy || state.isGameRunning) return;
  try {
    setBusy(true);
    clearLogs();
    await window.launcherAPI.launchGame({ serverIp: state.serverIp });
    state.isGameRunning = true;
    updateLaunchControls();
    syncSnowRuntime();
    state.installedVersions = await window.launcherAPI.listInstalledVersions();
    state.modpack = await window.launcherAPI.getModpackStatus();
    renderModpack();
  } catch (err) {
    setProgress(`Ошибка: ${err.message}`, 0);
    showToast(err.message, true);
  } finally {
    setBusy(false);
  }
}

function bindEvents() {
  document.querySelectorAll('.nav-item').forEach((btn) => {
    btn.addEventListener('click', () => switchTab(btn.dataset.tab));
  });
  document.querySelectorAll('[data-goto]').forEach((btn) => {
    btn.addEventListener('click', () => switchTab(btn.dataset.goto));
  });
  el('sidebarAccountCard').addEventListener('click', () => switchTab('accounts'));
  el('btnTopAccount').addEventListener('click', () => switchTab('accounts'));
  el('btnCollapseSidebar').addEventListener('click', toggleSidebar);
  el('btnToggleSidebar').addEventListener('click', toggleSidebar);

  el('btnOpenGameDir').addEventListener('click', () => window.launcherAPI.openGameDir());
  el('btnOpenModsFromVersions').addEventListener('click', () => window.launcherAPI.openModsDir());

  el('btnSyncModpack').addEventListener('click', async () => {
    try {
      setBusy(true);
      const res = await window.launcherAPI.syncModpack(true);
      state.installedVersions = res.installedVersions;
      state.modpack = res.modpack;
      renderModpack();
      showToast(`Сборка обновлена (${res.modpack.installedJars.length} модов)`);
    } catch (err) {
      setProgress(`Ошибка: ${err.message}`, 0);
      showToast(err.message, true);
    } finally {
      setBusy(false);
    }
  });

  // Accounts
  const handleOfflineAdd = async () => {
    const nick = el('offlineUsernameInput').value.trim();
    try {
      state.settings = await window.launcherAPI.loginOffline(nick);
      el('offlineUsernameInput').value = '';
      renderAccountsList();
      renderAccountSummary();
      showToast(`Аккаунт ${nick} добавлен`);
    } catch (err) {
      showToast(err.message, true);
    }
  };
  el('btnAddOffline').addEventListener('click', handleOfflineAdd);
  el('offlineUsernameInput').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') handleOfflineAdd();
  });

  // Appearance & Server Quick Controls
  el('btnQuickTheme').addEventListener('click', toggleTheme);
  el('btnTopTheme').addEventListener('click', toggleTheme);
  el('btnQuickSnow').addEventListener('click', toggleSnow);
  el('btnTopSnow').addEventListener('click', toggleSnow);

  createDropdown('themeSelect', {
    options: [
      { value: 'dark', label: 'Тёмная' },
      { value: 'light', label: 'Светлая' },
    ],
    value: 'dark',
    onChange: async (nextVal) => {
      const nextTheme = normalizeTheme(nextVal);
      applyTheme(nextTheme);
      state.settings = await window.launcherAPI.updateSettings({ theme: nextTheme });
    },
  });

  createDropdown('javaDetectedSelect', {
    options: [{ value: '', label: 'Автовыбор' }],
    value: '',
    onChange: (nextPath) => {
      el('javaPathInput').value = nextPath;
    },
  });

  document.addEventListener('click', () => closeAllDropdowns());
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') closeAllDropdowns();
  });

  el('chkSnowEnabled').addEventListener('change', async (e) => {
    await setSnowEnabled(e.target.checked);
  });

  el('btnCopyServerIp').addEventListener('click', async () => {
    await copyText(state.serverIp);
    showToast(`IP ${state.serverIp} скопирован`);
  });

  el('btnPingServer').addEventListener('click', refreshServerStatus);

  // Settings
  el('ramMinRange').addEventListener('input', (e) => {
    const minVal = Number(e.target.value);
    el('ramMinVal').textContent = `${minVal} МБ`;
    if (minVal > Number(el('ramMaxRange').value)) {
      el('ramMaxRange').value = String(minVal);
      el('ramMaxVal').textContent = `${minVal} МБ`;
    }
  });

  el('ramMaxRange').addEventListener('input', (e) => {
    const maxVal = Number(e.target.value);
    el('ramMaxVal').textContent = `${maxVal} МБ`;
    if (maxVal < Number(el('ramMinRange').value)) {
      el('ramMinRange').value = String(maxVal);
      el('ramMinVal').textContent = `${maxVal} МБ`;
    }
  });

  el('btnDetectJava').addEventListener('click', async () => {
    state.javaInstallations = await window.launcherAPI.detectJava();
    renderJavaSelect();
    showToast(`Найдено Java: ${state.javaInstallations.length}`);
  });

  el('btnBrowseJava').addEventListener('click', async () => {
    const p = await window.launcherAPI.selectJava();
    if (p) el('javaPathInput').value = p;
  });

  el('btnBrowseGameDir').addEventListener('click', async () => {
    const p = await window.launcherAPI.selectFolder();
    if (p) el('gameDirInput').value = p;
  });

  el('btnSaveSettings').addEventListener('click', async () => {
    const payload = {
      ramMinMb: Number(el('ramMinRange').value),
      ramMaxMb: Number(el('ramMaxRange').value),
      javaPath: el('javaPathInput').value.trim(),
      jvmArgs: el('jvmArgsInput').value.trim(),
      gameDir: el('gameDirInput').value.trim(),
      windowWidth: Number(el('winWidthInput').value) || 854,
      windowHeight: Number(el('winHeightInput').value) || 480,
      closeLauncherOnStart: el('chkHideOnStart').checked,
      theme: normalizeTheme(dropdownRegistry.get('themeSelect')?.getValue()),
      snowEnabled: el('chkSnowEnabled').checked,
    };
    state.settings = await window.launcherAPI.updateSettings(payload);
    state.installedVersions = await window.launcherAPI.listInstalledVersions();
    state.modpack = await window.launcherAPI.getModpackStatus();
    renderSettingsForm();
    renderModpack();
    showToast('Настройки сохранены');
  });

  // Console
  el('btnClearLogs').addEventListener('click', clearLogs);
  el('btnCopyLogs').addEventListener('click', async () => {
    const full = logLines.length > 0 ? logLines.join('\n') : el('consoleOutput').textContent;
    await copyText(full);
    showToast('Логи скопированы');
  });

  // Launch & Kill
  el('btnLaunchGame').addEventListener('click', startGameLaunch);

  el('btnKillGame').addEventListener('click', async () => {
    await window.launcherAPI.killGame();
  });

  window.launcherAPI.onProgress(({ message, percent }) => {
    setProgress(message, percent);
  });
  window.launcherAPI.onLog((text) => {
    appendLog(text);
  });
  window.launcherAPI.onExit(({ code, errorMessage }) => {
    state.isGameRunning = false;
    updateLaunchControls();
    syncSnowRuntime();
    if (errorMessage) {
      setProgress(`Ошибка: ${errorMessage}`, 0);
      showToast(errorMessage, true);
    } else if (code !== 0) {
      setProgress(`Игра завершилась (код ${code})`, 0);
      showToast(`Minecraft завершился с кодом ${code}`, true);
    } else {
      setProgress('Игра завершена', 0);
    }
  });
  window.launcherAPI.onWindowActive((active) => {
    state.windowActive = Boolean(active);
    syncSnowRuntime();
    if (state.windowActive) updateCountdownUI();
  });
  document.addEventListener('visibilitychange', () => {
    syncSnowRuntime();
    if (!document.hidden) updateCountdownUI();
  });
}

function dismissSplash(splash) {
  if (!splash || splash.dataset.dismissed) return;
  splash.dataset.dismissed = '1';
  splash.classList.add('is-done');
  setTimeout(() => splash.remove(), 220);
}

async function init() {
  const splash = el('splashScreen');
  const splashBar = el('splashBar');
  const startedAt = Date.now();
  if (splashBar) splashBar.style.width = '35%';

  bindEvents();
  const initial = await window.launcherAPI.getState();
  if (splashBar) splashBar.style.width = '75%';

  state.settings = initial.settings;
  state.serverIp = initial.serverIp || state.serverIp;
  state.snowEnabled = Boolean(initial.settings?.snowEnabled);
  state.systemRamMb = initial.systemRamMb;
  state.installedVersions = initial.installedVersions;
  state.modpack = initial.modpack;
  state.javaInstallations = initial.javaInstallations;
  state.isGameRunning = initial.isGameRunning;

  renderAccountSummary();
  renderAccountsList();
  renderModpack();
  renderSettingsForm();
  updateLaunchControls();
  refreshServerStatus();
  startCountdownTimer();

  if (splashBar) splashBar.style.width = '100%';

  const elapsed = Date.now() - startedAt;
  const remaining = Math.max(0, 600 - elapsed);
  setTimeout(() => dismissSplash(splash), remaining);
}

init();
