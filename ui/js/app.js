import { api, connectSSE, APP_TOKEN } from './api.js';
import { formatBytes, toast, closeDrawer } from './utils.js';
import { getLang, setLang, t } from './i18n.js';

import { renderHealthView } from './views/health.js';
import { renderCleanerView } from './views/cleaner.js';
import { renderDiskView } from './views/disk.js';
import { renderDuplicatesView } from './views/duplicates.js';
import { renderRegistryView } from './views/registry.js';
import { renderPerformanceView } from './views/performance.js';
import { renderSoftwareView } from './views/software.js';
import { renderTweaksView } from './views/tweaks.js';
import { renderToolsView } from './views/tools.js';
import { renderSettingsView } from './views/settings.js';

const VIEW_RENDERERS = {
  health: renderHealthView,
  cleaner: renderCleanerView,
  disk: renderDiskView,
  duplicates: renderDuplicatesView,
  registry: renderRegistryView,
  performance: renderPerformanceView,
  software: renderSoftwareView,
  tweaks: renderTweaksView,
  tools: renderToolsView,
  settings: renderSettingsView,
};

export const state = {
  currentView: 'health',
  config: null,
  status: { isAdmin: false, totalFreed: 0 },
  telemetry: null,
  activeTask: null,
  healthResult: null,
  cleanerScan: null,
  diskResult: null,
  dupResult: null,
  regIssues: null,
  softUpdates: null,
  drivers: null,
  installedApps: null,
  logs: [],
};

export function applyChromeTranslations() {
  document.querySelectorAll('#navList .nav-item').forEach((btn) => {
    const view = btn.dataset.view;
    const span = btn.querySelector('span');
    if (span && view) span.textContent = t(`nav.${view}`);
  });

  const lblCpu = document.getElementById('lblSideCpu');
  const lblRam = document.getElementById('lblSideRam');
  const lblFreed = document.getElementById('lblSideFreed');
  if (lblCpu) lblCpu.textContent = t('shell.cpu');
  if (lblRam) lblRam.textContent = t('shell.ram');
  if (lblFreed) lblFreed.textContent = t('shell.totalFreed');

  const badge = document.getElementById('sidebarAdminBadge');
  const adminBtn = document.getElementById('btnRelaunchAdmin');
  if (badge) badge.textContent = state.status.isAdmin ? t('shell.adminMode') : t('shell.stdMode');
  if (adminBtn) adminBtn.textContent = t('shell.relaunchAdmin');

  const langBtn = document.getElementById('btnLangToggle');
  if (langBtn) {
    langBtn.textContent = getLang() === 'tr' ? 'EN' : 'TR';
    langBtn.title = t('shell.langToggleTitle');
  }

  const theme = document.documentElement.getAttribute('data-theme') || 'dark';
  const themeBtn = document.getElementById('btnThemeToggle');
  if (themeBtn) {
    themeBtn.textContent = theme === 'dark' ? t('shell.themeLight') : t('shell.themeDark');
    themeBtn.title = t('shell.themeToggleTitle');
  }

  const cancelBtn = document.getElementById('btnCancelTask');
  if (cancelBtn) cancelBtn.textContent = t('common.stop');
  const drwClose = document.getElementById('btnDrawerClose');
  if (drwClose) drwClose.textContent = t('common.close');
  const modCancel = document.getElementById('btnModalCancel');
  if (modCancel) modCancel.textContent = t('common.cancel');

  const titleEl = document.getElementById('viewTitle');
  const subEl = document.getElementById('viewSubtitle');
  if (titleEl) titleEl.textContent = t(`nav.${state.currentView}`);
  if (subEl) subEl.textContent = t(`sub.${state.currentView}`);

  updateTelemetryUI(state.telemetry);
  const topDrive = document.getElementById('topDriveStatus');
  if (topDrive && (!state.telemetry || !state.telemetry.drives?.length)) {
    topDrive.textContent = t('common.ready');
  }
}

export function setProgress(task, pct, msg) {
  const dock = document.getElementById('progressDock');
  const fill = document.getElementById('progressFill');
  const pctEl = document.getElementById('progressPct');
  const msgEl = document.getElementById('progressMsg');
  if (!task || pct >= 100) {
    state.activeTask = null;
    dock.classList.add('hidden');
    return;
  }
  state.activeTask = task;
  dock.classList.remove('hidden');
  fill.style.width = `${Math.max(0, Math.min(100, pct))}%`;
  pctEl.textContent = `${Math.round(pct)}%`;
  msgEl.textContent = msg || t('common.working');
}

export async function refreshStatus() {
  try {
    const st = await api('GET', '/api/app/status');
    state.status = st;
    const badge = document.getElementById('sidebarAdminBadge');
    const adminBtn = document.getElementById('btnRelaunchAdmin');
    if (st.isAdmin) {
      badge.textContent = t('shell.adminMode');
      adminBtn.style.display = 'none';
    } else {
      badge.textContent = t('shell.stdMode');
      adminBtn.style.display = 'block';
    }
    document.getElementById('sideFreed').textContent = formatBytes(st.totalFreed || 0);
  } catch {
    // ignore transient error
  }
}

export function applyTheme(theme) {
  const th = theme === 'light' ? 'light' : 'dark';
  document.documentElement.setAttribute('data-theme', th);
  const btn = document.getElementById('btnThemeToggle');
  if (btn) btn.textContent = th === 'dark' ? t('shell.themeLight') : t('shell.themeDark');
}

export async function navigate(viewName, options = {}) {
  if (!VIEW_RENDERERS[viewName]) viewName = 'health';
  state.currentView = viewName;

  document.querySelectorAll('.nav-item').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.view === viewName);
  });

  document.getElementById('viewTitle').textContent = t(`nav.${viewName}`);
  document.getElementById('viewSubtitle').textContent = t(`sub.${viewName}`);

  const container = document.getElementById('viewContainer');
  container.innerHTML = '';
  await VIEW_RENDERERS[viewName](container, ctx, options);
}

const ctx = {
  state,
  api,
  navigate,
  refreshStatus,
  setProgress,
  applyTheme,
  applyChromeTranslations,
  appToken: APP_TOKEN,
};

async function init() {
  try {
    state.config = await api('GET', '/api/config');
    setLang(state.config.language || 'tr');
    applyTheme(state.config.theme);
  } catch {
    setLang('tr');
    applyTheme('dark');
  }

  applyChromeTranslations();
  await refreshStatus();

  try {
    const tel = await api('GET', '/api/perf/telemetry');
    updateTelemetryUI(tel);
  } catch {
    // ignore
  }

  document.getElementById('navList').addEventListener('click', (e) => {
    const btn = e.target.closest('.nav-item');
    if (btn && btn.dataset.view) navigate(btn.dataset.view);
  });

  document.getElementById('btnLangToggle').addEventListener('click', async () => {
    const next = getLang() === 'tr' ? 'en' : 'tr';
    setLang(next);
    if (state.config) {
      state.config.language = next;
      try {
        state.config = await api('PUT', '/api/config', state.config);
      } catch {
        // ignore
      }
    }
    applyChromeTranslations();
    await navigate(state.currentView);
  });

  document.getElementById('btnThemeToggle').addEventListener('click', async () => {
    const cur = document.documentElement.getAttribute('data-theme') || 'dark';
    const next = cur === 'dark' ? 'light' : 'dark';
    applyTheme(next);
    if (state.config) {
      state.config.theme = next;
      try {
        await api('PUT', '/api/config', state.config);
      } catch {
        // ignore
      }
    } else {
      await api('POST', '/api/window/theme', { theme: next }).catch(() => {});
    }
  });

  document.getElementById('btnRelaunchAdmin').addEventListener('click', async () => {
    try {
      await api('POST', '/api/app/relaunch-admin', {});
      toast(t('common.adminRequested'), 'info');
    } catch (err) {
      toast(err.message, 'warn');
    }
  });

  document.getElementById('btnCancelTask').addEventListener('click', async () => {
    if (!state.activeTask) return;
    await api('POST', '/api/cancel', { task: state.activeTask }).catch(() => {});
    setProgress(null, 100, '');
    toast(t('common.taskStopped'), 'warn');
  });

  document.getElementById('btnDrawerClose').addEventListener('click', closeDrawer);
  document.getElementById('drawerBackdrop').addEventListener('click', (e) => {
    if (e.target.id === 'drawerBackdrop') closeDrawer();
  });

  const navOrder = ['health', 'cleaner', 'disk', 'duplicates', 'registry', 'performance', 'software', 'tweaks', 'tools'];
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      closeDrawer();
      const modal = document.getElementById('modalBackdrop');
      if (modal && !modal.classList.contains('hidden')) {
        document.getElementById('btnModalCancel')?.click();
      }
      return;
    }
    if (e.altKey && e.key >= '1' && e.key <= '9') {
      const idx = Number(e.key) - 1;
      if (navOrder[idx]) {
        e.preventDefault();
        navigate(navOrder[idx]);
      }
    }
  });

  connectSSE({
    telemetry: (tel) => updateTelemetryUI(tel),
    progress: (p) => {
      if (p && p.task) setProgress(p.task, p.pct || 0, p.msg || '');
    },
    log: (entry) => {
      if (entry && entry.line) {
        state.logs.push(`[${entry.source || 'sys'}] ${entry.line}`);
        if (state.logs.length > 200) state.logs.shift();
        const box = document.getElementById('liveLogBox');
        if (box) {
          box.textContent = state.logs.join('\n');
          box.scrollTop = box.scrollHeight;
        }
      }
    },
    smart_alert: (a) => {
      if (a && a.message) {
        toast(a.message, a.auto ? 'safe' : 'warn', a.title || t('common.smartAlertTitle'));
      }
    },
    navigate: (nav) => {
      if (nav && nav.view) navigate(nav.view, { autoAction: nav.action });
    },
  });

  await navigate('health');
}

function updateTelemetryUI(tel) {
  if (!tel) return;
  state.telemetry = tel;
  const cpuEl = document.getElementById('sideCpu');
  const ramEl = document.getElementById('sideRam');
  const topDrive = document.getElementById('topDriveStatus');
  if (cpuEl) cpuEl.textContent = `${Math.round(tel.cpuPercent || 0)}%`;
  if (ramEl) ramEl.textContent = `${Math.round(tel.ramPercent || 0)}%`;
  if (topDrive && Array.isArray(tel.drives) && tel.drives.length > 0) {
    const cDrive = tel.drives.find((d) => d.letter === 'C') || tel.drives[0];
    topDrive.textContent = t('common.freeShort', { letter: cDrive.letter, free: formatBytes(cDrive.freeBytes) });
  }
  const liveTel = document.getElementById('perfLiveSummary');
  if (liveTel) {
    liveTel.dispatchEvent(new CustomEvent('telemetry-update', { detail: tel }));
  }
}

init();
