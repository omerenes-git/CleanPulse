import { esc, formatBytes, confirmModal, toast } from '../utils.js';

let perfTab = 'startup';

export async function renderPerformanceView(container, ctx) {
  const { state, api } = ctx;
  const cfg = state.config || {};

  let startupItems = [];
  let processes = [];
  let schedule = { enabled: false, frequency: 'WEEKLY', time: '03:00', day: 'SUN' };

  try {
    if (perfTab === 'startup') {
      const sData = await api('GET', '/api/startup');
      startupItems = sData.items || [];
    } else if (perfTab === 'processes') {
      const pData = await api('GET', '/api/perf/processes');
      processes = pData.processes || [];
    } else if (perfTab === 'smart') {
      schedule = await api('GET', '/api/perf/schedule');
    }
  } catch (err) {
    toast(err.message, 'warn');
  }

  const tel = state.telemetry || { cpuPercent: 0, ramPercent: 0, ramUsed: 0, ramTotal: 0, ecoCount: 0 };

  container.innerHTML = `
    <div class="stack">
      <div class="diag-strip" id="perfLiveSummary">
        <div class="diag-cell">
          <span class="diag-k">İşlemci kullanımı</span>
          <span class="diag-v num" id="perfCpuVal">${Math.round(tel.cpuPercent || 0)}%</span>
          <span class="diag-note">Canlı 2 sn izleme</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">Bellek (RAM)</span>
          <span class="diag-v num" id="perfRamVal">${Math.round(tel.ramPercent || 0)}%</span>
          <span class="diag-note num" id="perfRamDetail">${formatBytes(tel.ramUsed || 0)} / ${formatBytes(tel.ramTotal || 0)}</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">Uyku Modu (EcoQoS)</span>
          <span class="diag-v num">${tel.ecoCount || 0} uygulama</span>
          <span class="diag-note">Arka plan CPU/pil tasarrufu</span>
        </div>
        <div class="diag-cell" style="justify-content:center">
          <button class="btn btn-primary btn-sm" id="btnTrimRAM">Bellek çalışma kümesini temizle</button>
          <span class="diag-note">Çalışan uygulamalara zarar vermez</span>
        </div>
      </div>

      <div class="panel">
        <div class="tabs" id="perfTabs">
          <button class="tab-btn ${perfTab === 'startup' ? 'active' : ''}" data-tab="startup">Başlangıç uygulamaları</button>
          <button class="tab-btn ${perfTab === 'processes' ? 'active' : ''}" data-tab="processes">Performans ve Uyku Modu (EcoQoS)</button>
          <button class="tab-btn ${perfTab === 'smart' ? 'active' : ''}" data-tab="smart">Akıllı İzleme ve Zamanlama</button>
        </div>

        <div id="perfTabBody">
          ${perfTab === 'startup' ? renderStartupTab(startupItems) : ''}
          ${perfTab === 'processes' ? renderProcessesTab(processes) : ''}
          ${perfTab === 'smart' ? renderSmartTab(cfg, schedule) : ''}
        </div>
      </div>
    </div>
  `;

  const liveEl = document.getElementById('perfLiveSummary');
  liveEl.addEventListener('telemetry-update', (e) => {
    const t = e.detail;
    const c = document.getElementById('perfCpuVal');
    const r = document.getElementById('perfRamVal');
    const rd = document.getElementById('perfRamDetail');
    if (c) c.textContent = `${Math.round(t.cpuPercent || 0)}%`;
    if (r) r.textContent = `${Math.round(t.ramPercent || 0)}%`;
    if (rd) rd.textContent = `${formatBytes(t.ramUsed || 0)} / ${formatBytes(t.ramTotal || 0)}`;
  });

  document.getElementById('btnTrimRAM').addEventListener('click', async () => {
    try {
      const res = await api('POST', '/api/perf/trim', {});
      toast(`${res.trimmedCount} işlemin kullanılmayan belleği serbest bırakıldı (${formatBytes(res.freedBytes)} düşüş).`, 'safe');
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('perfTabs').addEventListener('click', (e) => {
    const btn = e.target.closest('.tab-btn');
    if (btn) {
      perfTab = btn.dataset.tab;
      renderPerformanceView(container, ctx);
    }
  });

  if (perfTab === 'startup') {
    container.querySelectorAll('.startup-toggle').forEach((chk) => {
      chk.addEventListener('change', async () => {
        try {
          await api('POST', '/api/startup/toggle', { id: chk.dataset.id, enabled: chk.checked });
          toast(chk.checked ? 'Başlangıç öğesi etkinleştirildi.' : 'Başlangıç öğesi devre dışı bırakıldı.', 'safe');
        } catch (err) {
          chk.checked = !chk.checked;
          toast(err.message, 'warn');
        }
      });
    });
  } else if (perfTab === 'processes') {
    document.getElementById('btnRefreshProcs')?.addEventListener('click', () => renderPerformanceView(container, ctx));
    container.querySelectorAll('.eco-toggle').forEach((chk) => {
      chk.addEventListener('change', async () => {
        const pids = (chk.dataset.pids || '').split(',').map(Number).filter(Boolean);
        try {
          await api('POST', '/api/perf/eco', { exeName: chk.dataset.exe, pids, enable: chk.checked });
          toast(`${chk.dataset.exe} için Eco Mode ${chk.checked ? 'açıldı' : 'kapatıldı'}.`, 'safe');
        } catch (err) {
          chk.checked = !chk.checked;
          toast(err.message, 'warn');
        }
      });
    });
    container.querySelectorAll('.btn-kill-proc').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const exe = btn.dataset.exe;
        const ok = await confirmModal({
          title: 'Uygulamayı sonlandır',
          confirmLabel: 'Sonlandır',
          danger: true,
          html: `<p><strong>${esc(exe)}</strong> işleminin tüm açık pencereleri kapatılacak. Kaydedilmemiş veriler kaybolabilir.</p>`,
        });
        if (!ok) return;
        try {
          await api('POST', '/api/perf/kill', { exeName: exe });
          toast(`${exe} sonlandırıldı.`, 'safe');
          renderPerformanceView(container, ctx);
        } catch (err) {
          toast(err.message, 'danger');
        }
      });
    });
  } else if (perfTab === 'smart') {
    document.getElementById('btnSaveSmart').addEventListener('click', async () => {
      const nextCfg = {
        ...state.config,
        smartCleanEnabled: document.getElementById('chkSmartEnabled').checked,
        smartCleanAutoRun: document.getElementById('chkSmartAuto').checked,
        smartCleanThresholdMB: Number(document.getElementById('numSmartThresh').value || 1024),
        smartCleanIntervalMin: Number(document.getElementById('numSmartInterval').value || 60),
        browserCloseClean: document.getElementById('chkBrowserClose').checked,
      };
      try {
        state.config = await api('PUT', '/api/config', nextCfg);
        await api('POST', '/api/perf/schedule', {
          enabled: document.getElementById('chkSchedEnabled').checked,
          frequency: document.getElementById('selSchedFreq').value,
          time: document.getElementById('inpSchedTime').value || '03:00',
          day: document.getElementById('selSchedDay').value,
        });
        toast('Akıllı izleme ve zamanlama ayarları kaydedildi.', 'safe');
        renderPerformanceView(container, ctx);
      } catch (err) {
        toast(err.message, 'danger');
      }
    });
  }
}

function renderStartupTab(items) {
  if (!items.length) {
    return `<div class="panel-pad muted">Başlangıç öğesi bulunamadı.</div>`;
  }
  return `
    <div class="table-wrap">
      <table class="data-table">
        <thead><tr><th>Uygulama</th><th>Konum</th><th>Etki</th><th>Komut</th><th class="col-right">Durum</th></tr></thead>
        <tbody>
          ${items.map((it) => `
            <tr>
              <td><strong>${esc(it.name)}</strong></td>
              <td><span class="pill pill-muted">${esc(it.location)}</span></td>
              <td><span class="pill ${it.impact === 'Yüksek' ? 'pill-warn' : 'pill-muted'}">${esc(it.impact)}</span></td>
              <td class="mono muted">${esc(it.command)}</td>
              <td class="col-right">
                <label class="switch" title="${it.requiresAdmin ? 'Yönetici izni gerekebilir' : 'Aç / Kapat'}">
                  <input type="checkbox" class="startup-toggle" data-id="${esc(it.id)}" ${it.enabled ? 'checked' : ''} />
                  <span class="slider"></span>
                </label>
              </td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    </div>
  `;
}

function renderProcessesTab(processes) {
  return `
    <div class="panel-pad row-between" style="border-bottom:1px solid var(--border-subtle)">
      <span class="muted">Windows 11 EcoQoS (Verimlilik Modu) arka plandaki ağır uygulamaların güç ve işlemci tüketimini düşürür. Kritik sistem süreçleri korunur.</span>
      <button class="btn btn-subtle btn-sm" id="btnRefreshProcs">Listeyi yenile</button>
    </div>
    <div class="table-wrap">
      <table class="data-table">
        <thead><tr><th>Uygulama</th><th class="col-right">İşlem</th><th class="col-right">RAM</th><th>Uyku Modu</th><th class="col-right">İşlem</th></tr></thead>
        <tbody>
          ${processes.map((p) => `
            <tr>
              <td>
                <strong>${esc(p.exeName)}</strong>
                ${!p.canManage ? `<span class="pill pill-safe" style="margin-left:6px">Sistem korumalı</span>` : ''}
              </td>
              <td class="col-right num">${p.count}</td>
              <td class="col-right num">${formatBytes(p.ramBytes)}</td>
              <td>
                <label class="switch">
                  <input type="checkbox" class="eco-toggle" data-exe="${esc(p.exeName)}" data-pids="${(p.pids || []).join(',')}" ${p.ecoMode ? 'checked' : ''} ${!p.canManage ? 'disabled' : ''} />
                  <span class="slider"></span>
                </label>
              </td>
              <td class="col-right">
                <button class="btn btn-ghost btn-sm btn-kill-proc" data-exe="${esc(p.exeName)}" ${!p.canManage ? 'disabled' : ''}>Kapat</button>
              </td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    </div>
  `;
}

function renderSmartTab(cfg, sched) {
  return `
    <div class="panel-pad stack" style="gap:16px">
      <div class="grid-2">
        <div class="panel panel-pad stack" style="gap:10px">
          <h3 class="panel-title">Akıllı Arka Plan İzleme</h3>
          <label class="row-between">
            <span>Gereksiz dosya eşiği izlemeyi aç</span>
            <input type="checkbox" id="chkSmartEnabled" ${cfg.smartCleanEnabled ? 'checked' : ''} />
          </label>
          <label class="row-between">
            <span>Eşik aşılınca güvenli kuralları otomatik temizle</span>
            <input type="checkbox" id="chkSmartAuto" ${cfg.smartCleanAutoRun ? 'checked' : ''} />
          </label>
          <label class="row-between">
            <span>Eşik (MB):</span>
            <input type="number" id="numSmartThresh" class="input num" style="width:110px" min="100" value="${cfg.smartCleanThresholdMB || 1024}" />
          </label>
          <label class="row-between">
            <span>Kontrol aralığı (dakika):</span>
            <input type="number" id="numSmartInterval" class="input num" style="width:110px" min="5" value="${cfg.smartCleanIntervalMin || 60}" />
          </label>
          <label class="row-between">
            <span>Tarayıcı kapandığında önbelleği otomatik temizle</span>
            <input type="checkbox" id="chkBrowserClose" ${cfg.browserCloseClean ? 'checked' : ''} />
          </label>
        </div>

        <div class="panel panel-pad stack" style="gap:10px">
          <h3 class="panel-title">Windows Görev Zamanlayıcı</h3>
          <p class="muted" style="margin:0;font-size:12.5px">CleanPulse kapalıyken bile belirlenen zamanda güvenli kuralları çalıştırır (<span class="mono">--auto-clean</span>).</p>
          <label class="row-between">
            <span>Zamanlanmış otomatik temizlik</span>
            <input type="checkbox" id="chkSchedEnabled" ${sched.enabled ? 'checked' : ''} />
          </label>
          <label class="row-between">
            <span>Sıklık:</span>
            <select id="selSchedFreq" class="select">
              <option value="DAILY" ${sched.frequency === 'DAILY' ? 'selected' : ''}>Günlük</option>
              <option value="WEEKLY" ${sched.frequency !== 'DAILY' ? 'selected' : ''}>Haftalık</option>
            </select>
          </label>
          <label class="row-between">
            <span>Gün (haftalık ise):</span>
            <select id="selSchedDay" class="select">
              <option value="MON">Pazartesi</option>
              <option value="WED">Çarşamba</option>
              <option value="FRI">Cuma</option>
              <option value="SUN" selected>Pazar</option>
            </select>
          </label>
          <label class="row-between">
            <span>Saat:</span>
            <input type="time" id="inpSchedTime" class="input" value="${esc(sched.time || '03:00')}" />
          </label>
          ${sched.nextRun ? `<div class="muted" style="font-size:12px">Sonraki çalışma: ${esc(sched.nextRun)}</div>` : ''}
        </div>
      </div>

      <div class="row-between">
        <span class="muted">Değişiklikler anında arka plan izleyicisine uygulanır.</span>
        <button class="btn btn-primary" id="btnSaveSmart">İzleme ve zamanlamayı kaydet</button>
      </div>
    </div>
  `;
}
