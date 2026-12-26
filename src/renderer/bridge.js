(() => {
  if (window.launcherAPI) return;

  const TOKEN = '__AETHERIS_TOKEN__';
  const listeners = new Map();

  let eventSource = null;
  function ensureEventStream() {
    if (eventSource) return;
    eventSource = new EventSource(`/api/events?token=${encodeURIComponent(TOKEN)}`);
    const channels = [
      'launcher:progress',
      'launcher:log',
      'launcher:exit',
      'launcher:windowActive',
      'launcher:play',
    ];
    for (const ch of channels) {
      eventSource.addEventListener(ch, (evt) => {
        let data = evt.data;
        try {
          data = JSON.parse(evt.data);
        } catch {
          // Keep string fallback if not JSON
        }
        const set = listeners.get(ch);
        if (set) {
          for (const cb of set) {
            cb(data);
          }
        }
      });
    }
  }

  function subscribe(channel, cb) {
    ensureEventStream();
    let set = listeners.get(channel);
    if (!set) {
      set = new Set();
      listeners.set(channel, set);
    }
    set.add(cb);
    return () => {
      const current = listeners.get(channel);
      if (current) current.delete(cb);
    };
  }

  async function rpc(method, params) {
    const res = await fetch('/api/rpc', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Aetheris-Token': TOKEN,
      },
      body: JSON.stringify({ method, params: params === undefined ? null : params }),
    });
    const text = await res.text();
    let payload = {};
    try {
      payload = text ? JSON.parse(text) : {};
    } catch {
      throw new Error(text || `HTTP ${res.status}`);
    }
    if (!res.ok || payload.error) {
      throw new Error(payload.error || `HTTP ${res.status}`);
    }
    return payload.result;
  }

  ensureEventStream();

  window.launcherAPI = {
    getState: () => rpc('app:getState'),
    updateSettings: (partial) => rpc('settings:update', partial),
    selectFolder: () => rpc('dialog:selectFolder'),
    selectJava: () => rpc('dialog:selectJava'),
    pingServer: (address) => rpc('server:ping', address || ''),
    setWindowTheme: (theme) => rpc('window:setTheme', theme || 'dark'),
    openGameDir: () => rpc('shell:openGameDir'),
    openModsDir: () => rpc('shell:openModsDir'),
    openScreenshotsDir: () => rpc('shell:openScreenshotsDir'),
    openExternal: (url) => rpc('shell:openExternal', url),
    detectJava: () => rpc('java:detect'),

    skinHead: (id, force = false) => rpc('skin:head', { id, force }),
    loginOffline: (username) => rpc('auth:loginOffline', username),
    loginDrasl: (login, password) => rpc('auth:loginDrasl', { login, password }),
    refreshAccount: (id) => rpc('auth:refresh', id),
    forgetLocal: (id) => rpc('auth:forgetLocal', id),
    selectAccount: (id) => rpc('auth:selectAccount', id),
    removeAccount: (id) => rpc('auth:removeAccount', id),

    getModpackStatus: () => rpc('modpack:getStatus'),
    setEnabledMods: (slugs) => rpc('modpack:setEnabled', slugs),
    syncModpack: (forceRefresh = true) => rpc('modpack:sync', Boolean(forceRefresh)),

    launchGame: (opts) => rpc('game:launch', opts || {}),
    restartGame: (opts) => rpc('game:restart', opts),
    checkUpdate: () => rpc('update:check'),
    installUpdate: (version) => rpc('update:install', version),
    quitApp: () => rpc('app:quit'),
    killGame: () => rpc('game:kill'),

    onProgress: (cb) => subscribe('launcher:progress', cb),
    onLog: (cb) => subscribe('launcher:log', cb),
    onExit: (cb) => subscribe('launcher:exit', cb),
    onPlay: (cb) => subscribe('launcher:play', cb),
    onWindowActive: (cb) => subscribe('launcher:windowActive', cb),
  };
})();
