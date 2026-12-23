(() => {
  const KEY = 'aetheris-theme';
  const root = document.documentElement;
  const prefersLight = () => window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;

  const current = () => {
    const saved = localStorage.getItem(KEY);
    if (saved === 'light' || saved === 'dark') return saved;
    return prefersLight() ? 'light' : 'dark';
  };

  const apply = (theme) => {
    root.dataset.theme = theme;
    const btn = document.getElementById('aetherisThemeToggle');
    if (btn) {
      btn.setAttribute('aria-label', theme === 'light' ? 'Включить тёмную тему' : 'Включить светлую тему');
      btn.title = theme === 'light' ? 'Тёмная тема' : 'Светлая тема';
      btn.innerHTML = theme === 'light'
        ? '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M19.5 14.5A7.5 7.5 0 0 1 9.5 4.5a7.5 7.5 0 1 0 10 10Z"/></svg>'
        : '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 3v2.2M12 18.8V21M3 12h2.2M18.8 12H21M5.6 5.6l1.6 1.6M16.8 16.8l1.6 1.6M18.4 5.6l-1.6 1.6M7.2 16.8l-1.6 1.6"/></svg>';
    }
  };

  apply(current());

  document.addEventListener('DOMContentLoaded', () => {
    apply(current());
    const btn = document.getElementById('aetherisThemeToggle');
    if (btn) {
      btn.addEventListener('click', () => {
        const next = current() === 'light' ? 'dark' : 'light';
        localStorage.setItem(KEY, next);
        apply(next);
      });
    }
  });
})();
