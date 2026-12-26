const state = {
  settings: null,
  serverIp: '159.194.243.222',
  systemRamMb: 8192,
  installedVersions: [],
  modpack: null,
  javaInstallations: null,
  isGameRunning: false,
  operation: '',
  savingMods: false,
  modFilter: 'all',
  snowMode: 'off',
  windowActive: !document.hidden && document.hasFocus(),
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

  const focusOptionAt = (idx) => {
    const items = [...menu.querySelectorAll('.apple-select-option')];
    if (!items.length) return;
    const clamped = ((idx % items.length) + items.length) % items.length;
    items[clamped].focus();
  };

  trigger.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!root.classList.contains('is-open')) open();
      const items = [...menu.querySelectorAll('.apple-select-option')];
      const selIdx = items.findIndex((b) => b.classList.contains('is-selected'));
      focusOptionAt(selIdx >= 0 ? selIdx : (e.key === 'ArrowDown' ? 0 : items.length - 1));
    }
  });

  menu.addEventListener('keydown', (e) => {
    const items = [...menu.querySelectorAll('.apple-select-option')];
    const idx = items.indexOf(document.activeElement);
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      focusOptionAt(idx + 1);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      focusOptionAt(idx - 1);
    } else if (e.key === 'Home') {
      e.preventDefault();
      focusOptionAt(0);
    } else if (e.key === 'End') {
      e.preventDefault();
      focusOptionAt(items.length - 1);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      close();
      trigger.focus();
    }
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
let logFilter = 'all';
function logLevel(line, previous = 'INFO') {
  if (/\[Launcher(?:\s+\w+)?\]/i.test(line)) return 'Launcher';
  const match = line.match(/(?:\[|\/)(INFO|WARN|ERROR|FATAL)\]/i);
  if (!match) return previous;
  const level = match[1].toUpperCase();
  return level === 'FATAL' ? 'ERROR' : level;
}

function visibleLogs() {
  return logLines.filter(row => logFilter === 'all' || row.level === logFilter)
    .map(row => row.text).join('\n');
}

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
  try {
    ta.select();
    if (!document.execCommand('copy')) throw new Error('Буфер обмена недоступен');
  } finally {
    ta.remove();
  }
}

function showToast(message, isError = false) {
  const container = el('toastContainer');
  if (container.childElementCount >= 3) container.firstElementChild.remove();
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
  out.textContent = visibleLogs();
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
  // The final line may continue in the next SSE chunk.
  const tail = logLines.pop();
  if (tail) chunks[0] = tail.text + chunks[0];
  let level = tail?.level === 'Launcher' && tail.text === '' ? 'INFO' : (tail?.level || 'INFO');
  for (const line of chunks) {
    if (line === '' && level === 'Launcher') {
      logLines.push({ text: line, level: 'INFO' });
      level = 'INFO';
      continue;
    }
    level = logLevel(line, level);
    logLines.push({ text: line, level });
  }
  if (logLines.length > MAX_LOG_LINES) {
    logLines = logLines.slice(-MAX_LOG_LINES);
  }
  logDirty = true;
  if (state.activeTab === 'console' && !logRafId) {
    logRafId = requestAnimationFrame(flushConsoleDom);
  }
}

function setProgress(message, percent = null, isError = false) {
  const text = el('progressMessage');
  text.textContent = message;
  text.title = message;
  el('launchStatusDot').className = 'status-dot ' +
    (isError ? 'is-offline' : percent === null ? 'is-online' : 'is-checking');
  const value = Math.max(0, Math.min(100, Math.round(percent || 0)));
  const track = el('progressTrack');
  track.classList.toggle('hidden', percent === null);
  track.setAttribute('aria-valuenow', value);
  el('progressPercent').textContent = percent === null ? '' : value + '%';
  el('progressFill').style.transform = `scaleX(${value / 100})`;
}

// Installation, mod sync and launch each report their own progress range.
function showStageProgress({ stage, message, percent }) {
  if (!state.operation) return;
  const sync = state.operation === 'sync';
  let total = percent;
  if (stage === 'fabric') total = percent * .1;
  else if (stage === 'mods') total = 10 + percent / 60 * (sync ? 88 : 25);
  else if (!sync) total = 35 + percent * .65;
  setProgress(message, total);
}

function setOperation(operation) {
  state.operation = operation;
  updateLaunchControls();
}

function updateLaunchControls() {
  const running = state.isGameRunning;
  const busy = Boolean(state.operation);
  const launch = el('btnLaunchGame');
  const sync = el('btnSyncModpack');
  launch.disabled = sync.disabled = running || busy || state.savingMods;
  el('btnRestartGame').classList.toggle('hidden', !running);
  el('btnRestartGame').disabled = busy || state.savingMods;
  el('btnKillGame').disabled = busy;
  el('btnKillGame').classList.toggle('hidden', !running);
  el('launchLabel').textContent = running ? 'Запущено' : busy ? 'Подготовка…' : 'Играть';
  launch.setAttribute('aria-busy', busy);
  launch.querySelector('use').setAttribute('href', running ? '#ico-check' : busy ? '#ico-refresh' : '#ico-play');
  sync.setAttribute('aria-busy', state.operation === 'sync');
  el('btnSaveSettings').disabled = busy || state.savingMods;
  for (const chk of document.querySelectorAll('.mod-toggle-item input')) {
    chk.disabled = chk.dataset.required === 'true' || busy || state.savingMods;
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
  closeAllDropdowns();
  state.activeTab = tabName;
  document.querySelectorAll('.nav-item').forEach((btn) => {
    const current = btn.dataset.tab === tabName;
    btn.classList.toggle('active', current);
    if (current) btn.setAttribute('aria-current', 'page');
    else btn.removeAttribute('aria-current');
  });
  document.querySelectorAll('.tab-panel').forEach((panel) => {
    panel.classList.toggle('active', panel.id === `tab-${tabName}`);
  });
  const topTitle = el('topbarTitle');
  if (topTitle) {
    topTitle.textContent = TAB_TITLES[tabName] || 'Aetheris';
  }
  if (tabName === 'settings' && !state.javaInstallations) detectJava();
  if (tabName === 'mods' && !el('modsOptList').hasChildNodes()) renderModpack();
  syncHomeTimers();
  if (tabName === 'console' && logDirty && !logRafId) {
    logRafId = requestAnimationFrame(flushConsoleDom);
  }
}

function getSelectedAccount() {
  const accounts = state.settings?.accounts || [];
  return accounts.find((a) => a.id === state.settings?.selectedAccountId) || null;
}

const COMMUNITY_LINKS = {
  telegram: 'https://t.me/+R5j9l55GPOBlYjRi',
  discord: 'https://discord.gg/sNdvu8meKJ',
  rules: '',
  map: '',
};

function renderCommunity() {
  const labels = { telegram: 'Telegram', discord: 'Discord', rules: 'Правила', map: 'Карта' };
  const nav = el('communityLinks');
  nav.replaceChildren();
  for (const [key, url] of Object.entries(COMMUNITY_LINKS)) {
    if (!url.trim()) continue;
    const link = document.createElement('button');
    link.className = 'btn-link';
    link.textContent = labels[key];
    link.addEventListener('click', () => window.launcherAPI.openExternal(url).catch(err => showToast(err.message, true)));
    nav.appendChild(link);
  }
  nav.classList.toggle('hidden', !nav.childElementCount);
}

const AUTH_URL = 'https://wergb.ru';
const REGISTER_URL = 'https://wergb.ru/web/registration';

function showAuthError(message = '', forgetAccountId = null) {
  const box = el('authError');
  box.replaceChildren();
  if (!message) {
    box.classList.add('hidden');
    return;
  }
  const text = document.createElement('span');
  text.textContent = message;
  box.appendChild(text);
  if (forgetAccountId) {
    box.appendChild(document.createTextNode(' '));
    const btnForget = document.createElement('button');
    btnForget.type = 'button';
    btnForget.className = 'btn-link';
    btnForget.textContent = 'Удалить только здесь';
    btnForget.addEventListener('click', async () => {
      try {
        state.settings = await window.launcherAPI.forgetLocal(forgetAccountId);
        showAuthError('');
        renderAccountsList();
        renderAccountSummary();
        showToast('Сессия удалена с этого устройства');
      } catch (err) {
        showAuthError(err.message);
        showToast(err.message, true);
      }
    });
    box.appendChild(btnForget);
  }
  box.classList.remove('hidden');
}

async function renderAvatar(avatar, account, force = false) {
  const { id, username, type } = account;
  const isDrasl = type === 'drasl';
  avatar.classList.toggle('drasl', isDrasl);
  avatar.dataset.account = id;
  avatar.textContent = username.charAt(0).toUpperCase();
  const src = isDrasl
    ? await window.launcherAPI.skinHead(id, force).catch(() => '')
    : '';
  if (!src || avatar.dataset.account !== id) return false;
  const img = document.createElement('img');
  img.alt = '';
  img.onerror = () => {
    if (avatar.contains(img)) avatar.textContent = username.charAt(0).toUpperCase();
  };
  img.src = src;
  avatar.replaceChildren(img);
  return true;
}

function renderAccountSummary() {
  const acc = getSelectedAccount();
  const avatar = el('sidebarAvatar');
  const topName = el('topAccountName');
  el('accountLink').textContent = acc ? 'Изменить →' : 'Добавить →';
  if (!state.operation && !state.isGameRunning) {
    setProgress(acc ? 'Готов к запуску' : 'Добавьте профиль для игры');
    el('launchStatusDot').classList.toggle('is-online', Boolean(acc));
  }
  if (acc) {
    const isDrasl = acc.type === 'drasl';
    el('sidebarUsername').textContent = acc.username;
    el('sidebarAccountType').textContent = isDrasl ? 'Aetheris · wergb.ru' : 'Локальный профиль';
    renderAvatar(avatar, acc);
    el('summaryAccount').textContent = acc.username;
    if (topName) topName.textContent = acc.username;
  } else {
    el('sidebarUsername').textContent = 'Нет аккаунта';
    el('sidebarAccountType').textContent = 'Войти';
    avatar.classList.remove('drasl');
    delete avatar.dataset.account;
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
    const isDrasl = acc.type === 'drasl';
    const item = document.createElement('div');
    item.className = `list-item${isActive ? ' active' : ''}`;

    const main = document.createElement('div');
    main.className = 'list-item-main';

    const avatar = document.createElement('div');
    avatar.className = 'avatar-box';
    renderAvatar(avatar, acc);

    const info = document.createElement('div');
    const title = document.createElement('div');
    title.className = 'list-item-title';
    title.textContent = acc.username;

    const sub = document.createElement('div');
    sub.className = 'list-item-sub';
    sub.textContent = (isDrasl ? 'Aetheris · ' : 'Offline · ') + acc.uuid;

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
        try {
          state.settings = await window.launcherAPI.selectAccount(acc.id);
          showAuthError('');
          renderAccountsList();
          renderAccountSummary();
        } catch (err) {
          showAuthError(err.message);
          showToast(err.message, true);
        }
      });
      actions.appendChild(btnUse);
    } else {
      const badge = document.createElement('span');
      badge.className = 'badge badge-accent';
      badge.textContent = 'Активен';
      actions.appendChild(badge);
    }

    if (isDrasl) {
      const skin = document.createElement('button');
      skin.className = 'btn btn-secondary btn-sm skin-refresh';
      skin.textContent = 'Обновить скин';
      skin.addEventListener('click', async () => {
        skin.disabled = true;
        const loaded = await renderAvatar(avatar, acc, true);
        if (getSelectedAccount()?.id === acc.id) renderAvatar(el('sidebarAvatar'), acc);
        showToast(loaded ? 'Превью обновлено' : 'Скин пока недоступен');
        skin.disabled = false;
      });
      actions.appendChild(skin);
      const btnRefresh = document.createElement('button');
      btnRefresh.className = 'btn btn-secondary btn-sm';
      btnRefresh.textContent = 'Обновить сессию';
      btnRefresh.addEventListener('click', async () => {
        btnRefresh.disabled = true;
        try {
          state.settings = await window.launcherAPI.refreshAccount(acc.id);
          showAuthError('');
          renderAccountsList();
          renderAccountSummary();
          showToast('Сессия Aetheris обновлена');
        } catch (err) {
          showAuthError(err.message, acc.id);
          showToast(err.message, true);
        } finally {
          btnRefresh.disabled = false;
        }
      });
      actions.appendChild(btnRefresh);
    }

    const btnDel = document.createElement('button');
    btnDel.className = 'btn btn-secondary btn-sm';
    btnDel.textContent = isDrasl ? 'Выйти' : 'Удалить';
    btnDel.addEventListener('click', async () => {
      btnDel.disabled = true;
      try {
        state.settings = await window.launcherAPI.removeAccount(acc.id);
        showAuthError('');
        renderAccountsList();
        renderAccountSummary();
      } catch (err) {
        showAuthError(err.message, isDrasl ? acc.id : null);
        showToast(err.message, true);
      } finally {
        btnDel.disabled = false;
      }
    });
    actions.appendChild(btnDel);

    item.appendChild(main);
    item.appendChild(actions);
    container.appendChild(item);
  }
}

function applyModFilter() {
  const query = el('modSearch').value.trim().toLowerCase();
  const categories = el('modCategories');
  const cards = categories.querySelectorAll('.card');
  let visibleCards = 0;
  for (const card of cards) {
    let count = 0;
    for (const row of card.querySelectorAll('.mod-toggle-item')) {
      const enabled = row.querySelector('input').checked;
      const matches = state.modFilter === 'all' || enabled === (state.modFilter === 'enabled');
      const visible = matches && row.dataset.search.includes(query);
      row.classList.toggle('hidden', !visible);
      if (visible) count++;
    }
    card.querySelector('.badge').textContent = count;
    card.classList.toggle('hidden', count === 0);
    if (count) visibleCards++;
  }
  categories.classList.toggle('hidden', visibleCards === 0);
  categories.classList.toggle('single', visibleCards === 1);
  el('modsEmpty').classList.toggle('hidden', visibleCards !== 0);
  for (const btn of document.querySelectorAll('[data-filter]')) {
    btn.setAttribute('aria-pressed', btn.dataset.filter === state.modFilter);
  }
}

async function changeMod(slug, checkbox) {
  const next = new Set(state.modpack.enabledSlugs);
  if (checkbox.checked) next.add(slug);
  else next.delete(slug);
  state.savingMods = true;
  updateLaunchControls();
  try {
    state.modpack = await window.launcherAPI.setEnabledMods([...next]);
    renderModpack();
  } catch (err) {
    checkbox.checked = !checkbox.checked;
    showToast(err.message, true);
  } finally {
    state.savingMods = false;
    updateLaunchControls();
  }
}

function createModRow(mod) {
  const label = document.createElement('label');
  label.className = 'mod-toggle-item';
  label.dataset.search = [mod.name, mod.slug, mod.description].join(' ').toLowerCase();
  label.innerHTML = `
    <input type="checkbox" />
    <span class="mod-toggle-body">
      <span class="mod-toggle-head">
        <span class="list-item-title"></span>
        <span class="badge"></span>
      </span>
      <span class="list-item-sub"></span>
    </span>`;
  const chk = label.querySelector('input');
  chk.dataset.required = mod.required;
  chk.value = mod.slug;
  chk.addEventListener('change', () => changeMod(mod.slug, chk));
  label.querySelector('.list-item-title').textContent = mod.name;
  label.querySelector('.list-item-sub').textContent = mod.description;
  const badge = label.querySelector('.badge');
  badge.classList.toggle('badge-accent', mod.required);
  badge.textContent = mod.required ? 'База' : 'Опция';
  el(mod.category === 'optimization' ? 'modsOptList' : 'modsQolList').appendChild(label);
}

function renderModpack() {
  const pack = state.modpack;
  if (!pack) return;
  const enabled = new Set(pack.enabledSlugs);
  const hasFabric = state.installedVersions.some(
    (v) => v.loader === 'fabric' && (v.inheritsFrom === pack.mcVersion || v.id.endsWith(`-${pack.mcVersion}`))
  );
  const summary = hasFabric ? 'Fabric установлен' : 'Установка при запуске';
  const count = pack.mods.filter(mod => mod.required || enabled.has(mod.slug)).length;
  el('playPackStatus').textContent = `${summary} · ${count} из ${pack.mods.length} модов`;

  // The curated catalogue is fixed for this build. Create its rows only once.
  if (!el('modsOptList').hasChildNodes()) {
    if (state.activeTab !== 'mods') return;
    pack.mods.forEach(createModRow);
  }
  for (const chk of document.querySelectorAll('.mod-toggle-item input')) {
    chk.checked = chk.dataset.required === 'true' || enabled.has(chk.value);
  }
  updateLaunchControls();
  applyModFilter();

  el('modsLastSynced').textContent = pack.lastSyncedAt
    ? `Обновлено: ${new Date(pack.lastSyncedAt).toLocaleString('ru-RU')}`
    : 'Не синхронизировано';
  const jars = el('installedJarsList');
  const files = pack.installedJars;
  const key = JSON.stringify(files);
  if (jars.dataset.files === key) return;
  jars.dataset.files = key;
  jars.replaceChildren();
  if (!files.length) {
    jars.innerHTML = '<div class="muted small">Папка mods пуста. Моды скачаются при запуске игры или по кнопке «Обновить».</div>';
  }
  for (const name of files) {
    const chip = document.createElement('span');
    chip.className = 'jar-chip';
    chip.textContent = name;
    jars.appendChild(chip);
  }
}

function renderSettingsForm() {
  const s = state.settings;
  if (!s) return;

  const maxSystemCap = Math.min(32768, Math.max(2048, Math.floor(state.systemRamMb / 256) * 256));
  const clampedMin = Math.max(512, Math.min(maxSystemCap, s.ramMinMb));
  const clampedMax = Math.max(clampedMin, Math.min(maxSystemCap, s.ramMaxMb));
  el('ramMaxRange').max = String(maxSystemCap);
  el('ramMinRange').max = String(maxSystemCap);
  el('systemRamLabel').textContent = `Система: ${state.systemRamMb} МБ`;

  el('ramMinRange').value = String(clampedMin);
  el('ramMaxRange').value = String(clampedMax);
  el('ramMinVal').textContent = `${clampedMin} МБ`;
  el('ramMaxVal').textContent = `${clampedMax} МБ`;

  el('javaPathInput').value = s.javaPath || '';
  el('jvmArgsInput').value = s.jvmArgs || '';
  el('gameDirInput').value = s.gameDir || '';
  el('winWidthInput').value = String(s.windowWidth || 854);
  el('winHeightInput').value = String(s.windowHeight || 480);
  dropdownRegistry.get('afterLaunchSelect').setValue(s.afterLaunchAction || 'stay');

  applyTheme(s.theme);
  applySnow(s.snowMode || (s.snowEnabled ? 'light' : 'off'));
  applySidebarCollapsed(Boolean(s.sidebarCollapsed));
  renderServerSection();
  updateLaunchControls();
  renderJavaSelect();
}

function renderJavaSelect() {
  const dd = dropdownRegistry.get('javaDetectedSelect');
  if (!dd) return;
  const opts = [{ value: '', label: 'Автовыбор' }];
  for (const j of state.javaInstallations || []) {
    opts.push({ value: j.path, label: `Java ${j.major} — ${j.path}` });
  }
  dd.setOptions(opts);
  dd.setValue(el('javaPathInput').value.trim());
}

async function detectJava(manual = false) {
  const button = el('btnDetectJava');
  if (button.disabled) return;
  button.disabled = true;
  button.setAttribute('aria-busy', 'true');
  try {
    state.javaInstallations = await window.launcherAPI.detectJava();
    renderJavaSelect();
    if (manual) showToast(`Найдено Java: ${state.javaInstallations.length}`);
  } catch (err) {
    showToast(err.message, true);
  } finally {
    button.disabled = false;
    button.setAttribute('aria-busy', 'false');
  }
}

const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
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
    const storm = state.snowMode === 'blizzard';
    const count = storm ? 114 : 36;
    this.flakes = Array.from({ length: count }, () => ({
      x: Math.random() * w,
      y: Math.random() * h,
      r: 1.4 + Math.random() * 2.2,
      vy: (0.75 + Math.random() * 1.3) * (storm ? 1.85 : 1),
      vx: storm ? 1.6 + Math.random() * 1.7 : (Math.random() - 0.5) * 0.45,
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

    ctx.fillStyle = isLight ? '#64748b' : '#fff';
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

      ctx.globalAlpha = f.alpha * (isLight ? .45 : .72);
      const size = Math.round(f.r * 1.6);
      ctx.fillRect(Math.round(f.x), Math.round(f.y), size, size);
    }
  },

  start() {
    if (this.running) return;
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
    this.running = true;
    this.lastFrameAt = 0;
    this.tick();
  },

  stop() {
    if (!this.running) return;
    this.running = false;
    if (this.rafId) {
      cancelAnimationFrame(this.rafId);
      this.rafId = null;
    }
    const canvas = el('snowCanvas');
    if (canvas) {
      this.releaseCanvasBuffer();
      canvas.classList.add('hidden');
    }
  },
};

function syncSnowRuntime() {
  if (state.snowMode !== 'off' && state.windowActive && !document.hidden && !state.isGameRunning && !reducedMotion.matches) {
    snowController.start();
  } else {
    snowController.stop();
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
}

function renderServerSection() {
  const ipEl = el('serverIpDisplay');
  if (ipEl) ipEl.textContent = state.serverIp;

  const dot = el('serverStatusDot');
  const statusText = el('serverStatusText');
  if (!dot || !statusText) return;

  dot.classList.remove('is-online', 'is-offline', 'is-checking');

  el('btnPingServer').disabled = state.serverStatus.checking;
  el('btnPingServer').setAttribute('aria-busy', state.serverStatus.checking);
  if (state.serverStatus.checking && !state.serverStatus.data) {
    dot.classList.add('is-checking');
    statusText.textContent = 'Проверка...';
    return;
  }

  const info = state.serverStatus.data;
  const sample = info?.online ? info.playersSample || [] : [];
  el('playerNames').textContent = sample.join(' · ');
  el('playersSample').classList.toggle('hidden', !sample.length);
  if (!sample.length) el('playersSample').open = false;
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

const SERVER_REFRESH_MS = 30000;
let pingTimerId = null;
let lastPingAt = 0;

function homeIsActive() {
  return state.settings && state.activeTab === 'play' && state.windowActive && !document.hidden;
}

function schedulePing() {
  clearTimeout(pingTimerId);
  if (!homeIsActive() || state.isGameRunning || state.serverStatus.checking) return;
  const delay = Math.max(0, lastPingAt + SERVER_REFRESH_MS - Date.now());
  pingTimerId = setTimeout(refreshServerStatus, delay);
}

let landscapeTimer;
function updateLandscape() {
  const now = new Date();
  const hour = now.getHours();
  const phase = hour < 6 || hour >= 21 ? 'night' :
    hour < 10 ? 'morning' : hour < 17 ? 'day' : 'sunset';
  el('landscape').dataset.time = phase;
  landscapeTimer = setTimeout(updateLandscape, 60000 - now.getSeconds() * 1000 - now.getMilliseconds());
}

function syncHomeTimers() {
  clearTimeout(landscapeTimer);
  if (homeIsActive()) updateLandscape();
  schedulePing();
}

async function refreshServerStatus() {
  if (state.serverStatus.checking) return;
  state.serverStatus.checking = true;
  renderServerSection();
  try {
    state.serverStatus.data = await window.launcherAPI.pingServer(state.serverIp);
  } catch (err) {
    state.serverStatus.data = { online: false, error: err.message };
  } finally {
    state.serverStatus.checking = false;
    lastPingAt = Date.now();
    renderServerSection();
    schedulePing();
  }
}

const snowLabels = { off: 'Выключен', light: 'Лёгкий', blizzard: 'Метель' };

function applySnow(mode) {
  if (state.snowMode !== mode) {
    snowController.stop();
    snowController.flakes = [];
    state.snowMode = mode;
  }
  dropdownRegistry.get('snowSelect').setValue(mode);
  for (const button of [el('btnQuickSnow'), el('btnTopSnow')]) {
    button.classList.toggle('active', mode !== 'off');
    button.setAttribute('aria-pressed', mode !== 'off');
    button.title = reducedMotion.matches ? 'Анимации отключены в системе' : 'Снег · ' + snowLabels[mode];
    button.setAttribute('aria-label', button.title);
  }
  el('quickSnowLabel').textContent = mode === 'off' ? 'Снег' : snowLabels[mode];
  syncSnowRuntime();
}

async function setSnowMode(mode) {
  applySnow(mode);
  try {
    state.settings = await window.launcherAPI.updateSettings({ snowMode: mode });
  } catch (err) {
    applySnow(state.settings.snowMode);
    showToast(err.message, true);
  }
}

function applySidebarCollapsed(collapsed) {
  const isHidden = Boolean(collapsed);
  const shell = el('appShell');
  if (shell) shell.classList.toggle('sidebar-hidden', isHidden);
}

async function toggleTheme() {
  const prevTheme = normalizeTheme(state.settings?.theme);
  const nextTheme = prevTheme === 'dark' ? 'light' : 'dark';
  applyTheme(nextTheme);
  try {
    state.settings = await window.launcherAPI.updateSettings({ theme: nextTheme });
  } catch (err) {
    applyTheme(prevTheme);
    showToast(err.message, true);
  }
}

async function toggleSnow() {
  const modes = Object.keys(snowLabels);
  await setSnowMode(modes[(modes.indexOf(state.snowMode) + 1) % modes.length]);
}

async function toggleSidebar() {
  const prevCollapsed = Boolean(state.settings?.sidebarCollapsed);
  const nextCollapsed = !prevCollapsed;
  applySidebarCollapsed(nextCollapsed);
  try {
    state.settings = await window.launcherAPI.updateSettings({ sidebarCollapsed: nextCollapsed });
  } catch (err) {
    applySidebarCollapsed(prevCollapsed);
    showToast(err.message, true);
  }
}

async function refreshInstallation() {
  try {
    const { installedVersions, modpack } = await window.launcherAPI.getState();
    state.installedVersions = installedVersions;
    state.modpack = modpack;
    renderModpack();
  } catch (err) {
    showToast(`Не удалось обновить сведения о сборке. ${err.message}`, true);
  }
}

let gameExits = 0;

async function startGameLaunch(restart = false) {
  if (state.operation || Boolean(state.isGameRunning) !== restart || state.savingMods) return;
  if (!getSelectedAccount()) {
    switchTab('accounts');
    el('offlineUsernameInput').focus();
    return;
  }
  setOperation('launch');
  const exitsBeforeLaunch = gameExits;
  setProgress('Подготовка Minecraft…', 0);
  clearLogs();
  try {
    const run = restart ? window.launcherAPI.restartGame : window.launcherAPI.launchGame;
    await run({ serverIp: state.serverIp });
    if (gameExits !== exitsBeforeLaunch) return; // Fast exit already handled by SSE.
    state.isGameRunning = true;
    updateLaunchControls();
    setProgress('Minecraft 26.3 запущен');
    syncSnowRuntime();
    syncHomeTimers();
    await refreshInstallation();
  } catch (err) {
    if (restart) {
      try {
        state.isGameRunning = (await window.launcherAPI.getState()).isGameRunning;
      } catch {
        // Keep last known running flag if backend state fetch also failed.
      }
      syncSnowRuntime();
      syncHomeTimers();
    }
    appendLog(`[Launcher ERROR] ${err.message}\n`);
    setProgress(`Ошибка: ${err.message}`, null, true);
    showToast(err.message, true);
  } finally {
    setOperation('');
  }
}

async function copyWithFeedback(text, message, button) {
  try {
    await copyText(text);
    showToast(message);
    if (button) {
      button.classList.add('copied');
      button.querySelector('use').setAttribute('href', '#ico-check');
      setTimeout(() => {
        button.classList.remove('copied');
        button.querySelector('use').setAttribute('href', '#ico-copy');
      }, 1500);
    }
  } catch {
    showToast('Не удалось скопировать в буфер обмена', true);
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

  for (const [id, open] of [
    ['btnOpenGameDir', window.launcherAPI.openGameDir],
    ['btnGameFolder', window.launcherAPI.openGameDir],
    ['btnScreenshots', window.launcherAPI.openScreenshotsDir],
    ['btnOpenModsFromVersions', window.launcherAPI.openModsDir],
  ]) {
    el(id).addEventListener('click', () => open().catch(err => showToast(err.message, true)));
  }

  el('modSearch').addEventListener('input', applyModFilter);
  for (const btn of document.querySelectorAll('[data-filter]')) {
    btn.addEventListener('click', () => {
      state.modFilter = btn.dataset.filter;
      applyModFilter();
    });
  }
  el('btnClearModFilter').addEventListener('click', () => {
    el('modSearch').value = '';
    state.modFilter = 'all';
    applyModFilter();
    el('modSearch').focus();
  });

  el('btnSyncModpack').addEventListener('click', async () => {
    try {
      setOperation('sync');
      setProgress('Проверка сборки…', 0);
      const res = await window.launcherAPI.syncModpack(true);
      state.installedVersions = res.installedVersions;
      state.modpack = res.modpack;
      renderModpack();
      setProgress('Сборка обновлена');
      showToast(`Обновлено файлов сборки: ${res.modpack.syncedFileCount}`);
    } catch (err) {
      setProgress(`Ошибка: ${err.message}`, null, true);
      showToast(err.message, true);
    } finally {
      setOperation('');
    }
  });

  // Accounts
  el('btnCabinet').addEventListener('click', () => {
    window.launcherAPI.openExternal(AUTH_URL).catch((err) => showToast(err.message, true));
  });
  el('btnRegister').addEventListener('click', () => {
    window.launcherAPI.openExternal(REGISTER_URL).catch((err) => showToast(err.message, true));
  });
  el('draslForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const login = el('draslLogin').value.trim();
    const password = el('draslPassword').value;
    el('draslPassword').value = '';
    const btn = el('btnLoginDrasl');
    btn.disabled = true;
    showAuthError('');
    try {
      state.settings = await window.launcherAPI.loginDrasl(login, password);
      el('draslLogin').value = '';
      renderAccountsList();
      renderAccountSummary();
      const acc = getSelectedAccount();
      showToast(`Вы вошли как ${acc ? acc.username : login}`);
    } catch (err) {
      showAuthError(err.message);
      showToast(err.message, true);
    } finally {
      btn.disabled = false;
    }
  });

  let addingOffline = false;
  const handleOfflineAdd = async () => {
    if (addingOffline) return;
    const nick = el('offlineUsernameInput').value.trim();
    const btn = el('btnAddOffline');
    addingOffline = true;
    btn.disabled = true;
    try {
      state.settings = await window.launcherAPI.loginOffline(nick);
      el('offlineUsernameInput').value = '';
      showAuthError('');
      renderAccountsList();
      renderAccountSummary();
      showToast(`Аккаунт ${nick} добавлен`);
    } catch (err) {
      showToast(err.message, true);
    } finally {
      addingOffline = false;
      btn.disabled = false;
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

  createDropdown('afterLaunchSelect', {
    options: [
      { value: 'stay', label: 'Оставить открытым' },
      { value: 'minimize', label: 'Свернуть' },
      { value: 'tray', label: 'Убрать в трей' },
      { value: 'close', label: 'Закрыть лаунчер' },
    ],
  });

  createDropdown('themeSelect', {
    options: [
      { value: 'dark', label: 'Тёмная' },
      { value: 'light', label: 'Светлая' },
    ],
    value: 'dark',
    onChange: async (nextVal) => {
      const prevTheme = normalizeTheme(state.settings?.theme);
      const nextTheme = normalizeTheme(nextVal);
      applyTheme(nextTheme);
      try {
        state.settings = await window.launcherAPI.updateSettings({ theme: nextTheme });
      } catch (err) {
        applyTheme(prevTheme);
        showToast(err.message, true);
      }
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
    if ((e.ctrlKey || e.metaKey) && e.code === 'KeyF' && state.activeTab === 'mods') {
      e.preventDefault();
      el('modSearch').focus();
      el('modSearch').select();
    }
  });

  createDropdown('snowSelect', {
    options: Object.entries(snowLabels).map(([value, label]) => ({ value, label })),
    onChange: setSnowMode,
  });

  el('btnCopyServerIp').addEventListener('click', e => {
    copyWithFeedback(state.serverIp, `IP ${state.serverIp} скопирован`, e.currentTarget);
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

  el('btnDetectJava').addEventListener('click', () => detectJava(true));

  el('btnBrowseJava').addEventListener('click', async () => {
    const p = await window.launcherAPI.selectJava();
    if (p) el('javaPathInput').value = p;
  });

  el('btnBrowseGameDir').addEventListener('click', async () => {
    const p = await window.launcherAPI.selectFolder();
    if (p) el('gameDirInput').value = p;
  });

  el('btnSaveSettings').addEventListener('click', async () => {
    const gameDir = el('gameDirInput').value.trim();
    if (!gameDir) {
      showToast('Укажите директорию игры', true);
      el('gameDirInput').focus();
      return;
    }
    const rawMin = Number(el('ramMinRange').value);
    const rawMax = Number(el('ramMaxRange').value);
    const ramMinMb = Math.max(512, Math.min(32768, Number.isFinite(rawMin) ? rawMin : 1024));
    const ramMaxMb = Math.max(ramMinMb, Math.min(32768, Number.isFinite(rawMax) ? rawMax : 4096));
    const rawW = Number(el('winWidthInput').value);
    const rawH = Number(el('winHeightInput').value);
    const windowWidth = Math.max(320, Math.min(7680, Number.isFinite(rawW) && rawW > 0 ? Math.round(rawW) : 854));
    const windowHeight = Math.max(240, Math.min(4320, Number.isFinite(rawH) && rawH > 0 ? Math.round(rawH) : 480));
    const payload = {
      ramMinMb,
      ramMaxMb,
      javaPath: el('javaPathInput').value.trim(),
      jvmArgs: el('jvmArgsInput').value.trim(),
      gameDir,
      windowWidth,
      windowHeight,
      afterLaunchAction: dropdownRegistry.get('afterLaunchSelect').getValue(),
      theme: normalizeTheme(dropdownRegistry.get('themeSelect')?.getValue()),
      snowMode: state.snowMode,
    };
    const previousDir = state.settings.gameDir;
    try {
      state.settings = await window.launcherAPI.updateSettings(payload);
      renderSettingsForm();
      if (previousDir !== state.settings.gameDir) await refreshInstallation();
      showToast('Настройки сохранены');
    } catch (err) {
      showToast(err.message, true);
    }
  });

  // Console
  const filters = el('logFilters').querySelectorAll('button');
  for (const button of filters) {
    button.addEventListener('click', () => {
      logFilter = button.dataset.level;
      for (const option of filters) option.setAttribute('aria-pressed', option === button);
      logDirty = true;
      if (!logRafId) logRafId = requestAnimationFrame(flushConsoleDom);
    });
  }
  el('btnClearLogs').addEventListener('click', clearLogs);
  el('btnCopyLogs').addEventListener('click', async () => {
    const full = visibleLogs();
    if (!full) return showToast('Нет строк для копирования');
    await copyWithFeedback(full, 'Логи скопированы');
  });

  // Launch & Kill
  el('btnLaunchGame').addEventListener('click', () => startGameLaunch());
  el('btnRestartGame').addEventListener('click', () => startGameLaunch(true));

  el('btnKillGame').addEventListener('click', async () => {
    const btn = el('btnKillGame');
    btn.disabled = true;
    try {
      await window.launcherAPI.killGame();
    } catch (err) {
      btn.disabled = false;
      showToast(err.message, true);
    }
  });

  window.launcherAPI.onPlay(() => startGameLaunch());
  window.launcherAPI.onProgress(showStageProgress);

  window.launcherAPI.onLog((text) => {
    appendLog(text);
  });
  window.launcherAPI.onExit(({ code, errorMessage }) => {
    gameExits++;
    state.isGameRunning = false;
    updateLaunchControls();
    syncSnowRuntime();
    syncHomeTimers();
    if (errorMessage) {
      setProgress(`Ошибка: ${errorMessage}`, null, true);
      showToast(errorMessage, true);
    } else if (code !== 0) {
      setProgress(`Игра завершилась (код ${code})`, null, true);
      showToast(`Minecraft завершился с кодом ${code}`, true);
    } else {
      setProgress('Игра завершена');
    }
  });
  function setWindowActive(active) {
    state.windowActive = Boolean(active);
    syncSnowRuntime();
    syncHomeTimers();
  }
  reducedMotion.addEventListener('change', () => applySnow(state.snowMode));
  window.launcherAPI.onWindowActive(setWindowActive);
  window.addEventListener('focus', () => setWindowActive(true));
  window.addEventListener('blur', () => setWindowActive(false));
  document.addEventListener('visibilitychange', () => setWindowActive(!document.hidden && document.hasFocus()));
}

function dismissSplash(splash) {
  if (!splash || splash.dataset.dismissed) return;
  splash.dataset.dismissed = '1';
  splash.classList.add('is-done');
  setTimeout(() => splash.remove(), 220);
}

async function checkUpdate() {
  const version = await window.launcherAPI.checkUpdate();
  if (!version) return;
  const label = el('updateLabel');
  const button = el('btnUpdate');
  label.textContent = 'Доступна версия ' + version;
  el('updateBanner').classList.remove('hidden');
  let updateReady = false;
  button.addEventListener('click', async () => {
    if (updateReady) {
      try {
        await window.launcherAPI.quitApp();
      } catch (err) {
        showToast(err.message, true);
      }
      return;
    }
    button.disabled = true;
    button.textContent = 'Загрузка…';
    try {
      await window.launcherAPI.installUpdate(version);
      updateReady = true;
      label.textContent = 'Обновление готово — перезапустите лаунчер';
      button.textContent = 'Закрыть лаунчер';
      button.disabled = false;
    } catch (err) {
      button.disabled = false;
      button.textContent = 'Обновить';
      showToast(err.message, true);
    }
  });
}

async function init() {
  const splash = el('splashScreen');
  const splashBar = el('splashBar');
  if (splashBar) splashBar.style.width = '35%';

  bindEvents();
  renderCommunity();
  const initial = await window.launcherAPI.getState();
  if (splashBar) splashBar.style.width = '75%';

  state.settings = initial.settings;
  state.serverIp = initial.serverIp || state.serverIp;
  state.systemRamMb = initial.systemRamMb;
  state.installedVersions = initial.installedVersions;
  state.modpack = initial.modpack;
  state.isGameRunning = initial.isGameRunning;

  renderAccountSummary();
  renderAccountsList();
  renderModpack();
  renderSettingsForm();
  if (state.isGameRunning) setProgress('Minecraft 26.3 запущен');
  syncHomeTimers();

  if (splashBar) splashBar.style.width = '100%';
  dismissSplash(splash);
  checkUpdate().catch(() => {});
}

init().catch(err => {
  dismissSplash(el('splashScreen'));
  el('btnLaunchGame').disabled = true;
  setProgress(`Ошибка загрузки: ${err.message}`, null, true);
  showToast(err.message, true);
});
