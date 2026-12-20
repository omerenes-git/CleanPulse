import { api, connectSSE, APP_TOKEN } from './api.js';
import { formatBytes, toast, closeDrawer } from './utils.js';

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

const VIEW_META = {
  health: {
    title: 'Sağlık Kontrolü',
    subtitle: 'Sisteminizin depolama, gizlilik ve hız durumunu tek taramada görün',
    render: renderHealthView,
  },
  cleaner: {
    title: 'Özel Temizlik',
    subtitle: 'Windows, tarayıcı, GPU, uygulama ve geliştirici önbelleklerini seçerek temizleyin',
    render: renderCleanerView,
  },
  disk: {
    title: 'Disk Analizörü',
    subtitle: 'Sürücünüzde en çok yer kaplayan klasörleri, eski dosyaları ve geliştirici önbelleklerini inceleyin',
    render: renderDiskView,
  },
  duplicates: {
    title: 'Kopya Dosyalar',
    subtitle: '3 aşamalı SHA-256 doğrulama ile birebir kopya dosyaları bulun; en az 1 kopya her zaman korunur',
    render: renderDuplicatesView,
  },
  registry: {
    title: 'Kayıt Defteri',
    subtitle: 'Hedefi eksik yerel girdileri güvenli biçimde tarayın; temizlemeden önce otomatik .reg yedeği alınır',
    render: renderRegistryView,
  },
  performance: {
    title: 'Başlangıç ve Performans',
    subtitle: 'Başlangıç uygulamalarını, Eco Mode uyku durumunu, RAM kullanımını ve otomatik zamanlamayı yönetin',
    render: renderPerformanceView,
  },
  software: {
    title: 'Yazılım ve Sürücüler',
    subtitle: 'Winget toplu uygulama güncelleme, kurulu uygulamalar, derin artık tarama ve sürücüler',
    render: renderSoftwareView,
  },
  tweaks: {
    title: 'Gizlilik ve İnce Ayar',
    subtitle: 'Geri alınabilir Windows 11 gizlilik, öneri, telemetri ayarları ve isteğe bağlı Store uygulamaları',
    render: renderTweaksView,
  },
  tools: {
    title: 'Araçlar ve Güvenli Silme',
    subtitle: 'Dosya parçalayıcı, boş klasörler, kırık kısayollar, DISM/SFC ve sistem geri yükleme noktaları',
    render: renderToolsView,
  },
  settings: {
    title: 'Ayarlar ve Geçmiş',
    subtitle: 'Silme modu, hariç tutulan yollar, özel temizlik klasörleri ve işlem geçmişi',
    render: renderSettingsView,
  },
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
  msgEl.textContent = msg || 'İşlem sürüyor...';
}

export async function refreshStatus() {
  try {
    const st = await api('GET', '/api/app/status');
    state.status = st;
    const badge = document.getElementById('sidebarAdminBadge');
    const adminBtn = document.getElementById('btnRelaunchAdmin');
    if (st.isAdmin) {
      badge.textContent = 'Yönetici modu';
      adminBtn.style.display = 'none';
    } else {
      badge.textContent = 'Standart mod';
      adminBtn.style.display = 'block';
    }
    document.getElementById('sideFreed').textContent = formatBytes(st.totalFreed || 0);
  } catch {
    // ignore transient error
  }
}

export function applyTheme(theme) {
  const t = theme === 'light' ? 'light' : 'dark';
  document.documentElement.setAttribute('data-theme', t);
  const btn = document.getElementById('btnThemeToggle');
  if (btn) btn.textContent = t === 'dark' ? 'Açık tema' : 'Koyu tema';
}

export async function navigate(viewName, options = {}) {
  if (!VIEW_META[viewName]) viewName = 'health';
  state.currentView = viewName;

  document.querySelectorAll('.nav-item').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.view === viewName);
  });

  const meta = VIEW_META[viewName];
  document.getElementById('viewTitle').textContent = meta.title;
  document.getElementById('viewSubtitle').textContent = meta.subtitle;

  const container = document.getElementById('viewContainer');
  container.innerHTML = '';
  await meta.render(container, ctx, options);
}

const ctx = {
  state,
  api,
  navigate,
  refreshStatus,
  setProgress,
  applyTheme,
  appToken: APP_TOKEN,
};

async function init() {
  try {
    state.config = await api('GET', '/api/config');
    applyTheme(state.config.theme);
  } catch {
    applyTheme('dark');
  }

  await refreshStatus();

  try {
    const tel = await api('GET', '/api/perf/telemetry');
    updateTelemetryUI(tel);
  } catch {
    // ignore
  }

  document.getElementById('navList').addEventListener('click', (e) => {
    const btn = e.target.closest('.nav-item');
    if (btn && btn.dataset.view) {
      navigate(btn.dataset.view);
    }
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
      toast('Yönetici izni istendi. Yeni pencere açıldığında bu pencereyi kapatabilirsiniz.', 'info');
    } catch (err) {
      toast(err.message, 'warn');
    }
  });

  document.getElementById('btnCancelTask').addEventListener('click', async () => {
    if (!state.activeTask) return;
    await api('POST', '/api/cancel', { task: state.activeTask }).catch(() => {});
    setProgress(null, 100, '');
    toast('İşlem durduruldu.', 'warn');
  });

  document.getElementById('btnDrawerClose').addEventListener('click', closeDrawer);
  document.getElementById('drawerBackdrop').addEventListener('click', (e) => {
    if (e.target.id === 'drawerBackdrop') closeDrawer();
  });

  // Keyboard shortcuts: Escape closes drawer/modal; Alt+1..9 switches primary views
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
      if (p && p.task) {
        setProgress(p.task, p.pct || 0, p.msg || '');
      }
    },
    log: (entry) => {
      if (entry && entry.line) {
        state.logs.push(`[${entry.source || 'sistem'}] ${entry.line}`);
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
        toast(a.message, a.auto ? 'safe' : 'warn', a.title || 'Akıllı İzleme');
      }
    },
    navigate: (nav) => {
      if (nav && nav.view) {
        navigate(nav.view, { autoAction: nav.action });
      }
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
    topDrive.textContent = `${cDrive.letter}: ${formatBytes(cDrive.freeBytes)} boş`;
  }
  const liveTel = document.getElementById('perfLiveSummary');
  if (liveTel) {
    liveTel.dispatchEvent(new CustomEvent('telemetry-update', { detail: tel }));
  }
}

init();
