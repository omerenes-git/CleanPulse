import { esc, formatBytes, formatDate, deleteModeLabel, confirmModal, openDrawer, toast } from '../utils.js';

let cleanerTab = 'rules'; // 'rules' | 'sqlite' | 'winapp2'
let selectedCat = 'Tümü';
let cleanerSearch = '';
let checkedMap = new Map();
let sqliteTargets = null;
let selectedSqliteIds = new Set();
let winappStatus = null;
let winappEnabled = false;

function syncDefaultsFromRules(rules, cfg) {
  const disabled = new Set(cfg?.disabledRules || []);
  const enabledOpt = new Set(cfg?.enabledOptionalRules || []);
  for (const r of rules) {
    if (checkedMap.has(r.id)) continue;
    if (r.risk === 'safe') {
      checkedMap.set(r.id, r.defaultChecked && !disabled.has(r.id));
    } else {
      checkedMap.set(r.id, enabledOpt.has(r.id));
    }
  }
}

async function persistRuleChoice(api, state, rule, checked) {
  if (!state.config) return;
  const disabled = new Set(state.config.disabledRules || []);
  const enabledOpt = new Set(state.config.enabledOptionalRules || []);
  if (rule.risk === 'safe') {
    if (checked) disabled.delete(rule.id);
    else disabled.add(rule.id);
  } else {
    if (checked) enabledOpt.add(rule.id);
    else enabledOpt.delete(rule.id);
  }
  state.config.disabledRules = [...disabled];
  state.config.enabledOptionalRules = [...enabledOpt];
  try {
    state.config = await api('PUT', '/api/config', state.config);
  } catch {
    // ignore transient save error
  }
}

export async function renderCleanerView(container, ctx) {
  const { state, api } = ctx;

  container.innerHTML = `
    <div class="stack">
      <div class="panel">
        <div class="tabs" id="cleanerMainTabs">
          <button class="tab-btn ${cleanerTab === 'rules' ? 'active' : ''}" data-tab="rules">Önbellek ve Dosyalar</button>
          <button class="tab-btn ${cleanerTab === 'sqlite' ? 'active' : ''}" data-tab="sqlite">Veritabanı Sıkıştırma (SQLite)</button>
          <button class="tab-btn ${cleanerTab === 'winapp2' ? 'active' : ''}" data-tab="winapp2">Topluluk Kuralları (Winapp2)</button>
        </div>
      </div>
      <div id="cleanerTabContent"></div>
    </div>
  `;

  document.getElementById('cleanerMainTabs').addEventListener('click', (e) => {
    const btn = e.target.closest('.tab-btn');
    if (btn) {
      cleanerTab = btn.dataset.tab;
      renderCleanerView(container, ctx);
    }
  });

  const body = document.getElementById('cleanerTabContent');
  if (cleanerTab === 'sqlite') {
    await renderSQLiteTab(body, ctx);
  } else if (cleanerTab === 'winapp2') {
    await renderWinapp2Tab(body, ctx);
  } else {
    await renderRulesTab(body, ctx, container);
  }
}

async function renderRulesTab(el, ctx, rootContainer) {
  const { state, api, refreshStatus, setProgress } = ctx;
  const cfg = state.config || {};

  if (!state.cleanerScan) {
    try {
      const tmpl = await api('GET', '/api/cleaner/rules');
      state.cleanerScan = {
        rules: tmpl.rules || [],
        totalBytes: 0,
        totalFiles: 0,
        runningBrowsers: [],
        isAdmin: tmpl.isAdmin,
        scanned: false,
      };
    } catch (err) {
      toast(err.message, 'danger');
      return;
    }
  }

  const scan = state.cleanerScan;
  const rules = scan.rules || [];
  syncDefaultsFromRules(rules, cfg);

  const categories = ['Tümü', ...new Set(rules.map((r) => r.category))];
  if (!categories.includes(selectedCat)) selectedCat = 'Tümü';
  const catFiltered = selectedCat === 'Tümü' ? rules : rules.filter((r) => r.category === selectedCat);
  const q = cleanerSearch.trim().toLowerCase();
  const visibleRules = q
    ? catFiltered.filter((r) => r.name.toLowerCase().includes(q) || (r.description || '').toLowerCase().includes(q))
    : catFiltered;

  let selectedBytes = 0;
  let selectedFiles = 0;
  let selectedCount = 0;
  for (const r of rules) {
    if (checkedMap.get(r.id)) {
      selectedCount++;
      selectedBytes += r.totalBytes || 0;
      selectedFiles += r.fileCount || 0;
    }
  }
  const runningBrowsers = scan.runningBrowsers || [];

  el.innerHTML = `
    <div class="stack">
      <div class="row-between panel panel-pad">
        <div>
          <div class="row-gap">
            <strong>${scan.scanned ? `Toplam ${formatBytes(scan.totalBytes)} bulundu` : 'Kurallar taranmaya hazır'}</strong>
            ${scan.scanned ? `<span class="pill pill-accent num">${scan.totalFiles} dosya</span>` : ''}
          </div>
          <div class="muted meta-row" style="margin-top:3px">
            <span>Seçili: <span class="num">${selectedCount}</span> kural (<span class="num">${formatBytes(selectedBytes)}</span>)</span>
            <span>Silme modu: <strong>${esc(deleteModeLabel(cfg.deleteMode))}</strong></span>
          </div>
        </div>
        <div class="row-gap">
          <button class="btn btn-subtle" id="btnSelectSafeOnly">Yalnızca güvenlileri seç</button>
          <button class="btn btn-primary" id="btnCleanerScan">${scan.scanned ? 'Yeniden tara' : 'Tara'}</button>
          <button class="btn btn-danger" id="btnCleanerClean" ${!scan.scanned || selectedFiles === 0 ? 'disabled' : ''}>Seçilenleri temizle</button>
        </div>
      </div>

      ${runningBrowsers.length > 0 ? `
        <div class="banner banner-warn">
          <div>
            <strong>Açık tarayıcılar tespit edildi:</strong> ${esc(runningBrowsers.join(', '))}
            <div class="muted">Tam önbellek temizliği için tarayıcıları kapatabilir veya kilitli dosyaları atlayarak devam edebilirsiniz.</div>
          </div>
          <button class="btn btn-sm" id="btnCloseBrowsers">Tarayıcıları kapat</button>
        </div>
      ` : ''}

      <div class="cleaner-layout">
        <div class="cat-list" id="cleanerCatList">
          ${categories.map((cat) => {
            const catRules = cat === 'Tümü' ? rules : rules.filter((r) => r.category === cat);
            const catBytes = catRules.reduce((acc, r) => acc + (r.totalBytes || 0), 0);
            return `
              <button class="cat-btn ${cat === selectedCat ? 'active' : ''}" data-cat="${esc(cat)}">
                <span>${esc(cat)}</span>
                <span class="num muted" style="font-size:11.5px">${scan.scanned ? formatBytes(catBytes) : catRules.length}</span>
              </button>
            `;
          }).join('')}
        </div>

        <div class="panel">
          <div class="panel-header">
            <h3 class="panel-title">${esc(selectedCat)} kuralları (${visibleRules.length})</h3>
            <div class="row-gap">
              <input id="inpCleanerSearch" class="input" placeholder="Kural ara..." style="width:190px;padding:4px 9px" value="${esc(cleanerSearch)}" />
            </div>
          </div>
          <div>
            ${visibleRules.length === 0 ? `<div class="panel-pad muted">Bu kategoride kural bulunamadı.</div>` : visibleRules.map((r) => `
              <div class="rule-row">
                <input type="checkbox" class="rule-check" data-rule="${esc(r.id)}" ${checkedMap.get(r.id) ? 'checked' : ''} aria-label="${esc(r.name)}" />
                <div>
                  <div class="row-gap">
                    <strong>${esc(r.name)}</strong>
                    ${r.risk === 'caution' ? `<span class="pill pill-warn">Dikkat</span>` : `<span class="pill pill-safe">Güvenli</span>`}
                    ${r.needsAdminNotice ? `<span class="pill pill-muted">Yönetici önerilir</span>` : ''}
                    ${r.running ? `<span class="pill pill-warn">Açık</span>` : ''}
                  </div>
                  <div class="muted" style="font-size:12.5px;margin-top:2px">${esc(r.description)}</div>
                  ${r.warning ? `<div style="font-size:12px;color:var(--warn);margin-top:2px">${esc(r.warning)}</div>` : ''}
                </div>
                <div class="col-right" style="min-width:95px">
                  <div class="num" style="font-weight:600">${scan.scanned ? formatBytes(r.totalBytes) : '—'}</div>
                  <div class="num muted" style="font-size:11.5px">${scan.scanned ? `${r.fileCount} dosya` : ''}</div>
                </div>
                <div>
                  ${r.special === 'recycle_bin' ? '' : `
                    <button class="btn btn-ghost btn-sm btn-inspect" data-rule="${esc(r.id)}" data-name="${esc(r.name)}" ${!scan.scanned || r.fileCount === 0 ? 'disabled' : ''}>İncele</button>
                  `}
                </div>
              </div>
            `).join('')}
          </div>
        </div>
      </div>
    </div>
  `;

  const searchEl = document.getElementById('inpCleanerSearch');
  if (searchEl) {
    searchEl.addEventListener('input', () => {
      cleanerSearch = searchEl.value;
      renderRulesTab(el, ctx, rootContainer);
      const next = document.getElementById('inpCleanerSearch');
      if (next) {
        next.focus();
        next.setSelectionRange(next.value.length, next.value.length);
      }
    });
  }

  document.getElementById('cleanerCatList').addEventListener('click', (e) => {
    const btn = e.target.closest('.cat-btn');
    if (btn) {
      selectedCat = btn.dataset.cat;
      renderRulesTab(el, ctx, rootContainer);
    }
  });

  el.querySelectorAll('.rule-check').forEach((chk) => {
    chk.addEventListener('change', async () => {
      const ruleId = chk.dataset.rule;
      checkedMap.set(ruleId, chk.checked);
      const ruleObj = rules.find((r) => r.id === ruleId);
      if (ruleObj) await persistRuleChoice(api, state, ruleObj, chk.checked);
      renderRulesTab(el, ctx, rootContainer);
    });
  });

  el.querySelectorAll('.btn-inspect').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const ruleId = btn.dataset.rule;
      const ruleName = btn.dataset.name;
      try {
        const data = await api('GET', `/api/cleaner/inspect?ruleId=${encodeURIComponent(ruleId)}`);
        const files = data.files || [];
        const bodyHTML = files.length === 0
          ? `<p class="muted">Eşleşen dosya bulunamadı.</p>`
          : `
            <p class="muted" style="margin-top:0">En büyük ${files.length} dosya listeleniyor:</p>
            <table class="data-table">
              <thead><tr><th>Dosya yolu</th><th class="col-right">Boyut</th><th class="col-right">İşlem</th></tr></thead>
              <tbody>
                ${files.map((f) => `
                  <tr>
                    <td class="mono">${esc(f.path)}<div class="muted" style="font-size:11px">${esc(formatDate(f.modTime))}</div></td>
                    <td class="col-right num">${formatBytes(f.size)}</td>
                    <td class="col-right" style="white-space:nowrap">
                      <button class="btn btn-ghost btn-sm btn-drw-show" data-path="${esc(f.path)}">Göster</button>
                      <button class="btn btn-subtle btn-sm btn-drw-excl" data-path="${esc(f.path)}">Hariç tut</button>
                    </td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          `;
        openDrawer(ruleName, `${files.length} dosya önizlemesi`, bodyHTML);
        const drwBody = document.getElementById('drawerBody');
        drwBody.querySelectorAll('.btn-drw-show').forEach((sb) => {
          sb.addEventListener('click', () => api('POST', '/api/open-explorer', { path: sb.dataset.path }).catch(() => {}));
        });
        drwBody.querySelectorAll('.btn-drw-excl').forEach((eb) => {
          eb.addEventListener('click', async () => {
            const targetPath = eb.dataset.path;
            if (!state.config) return;
            const list = [...new Set([...(state.config.exclusions || []), targetPath])];
            try {
              state.config = await api('PUT', '/api/config', { ...state.config, exclusions: list });
              toast('Dosya hariç tutma listesine eklendi.', 'safe');
              eb.closest('tr')?.remove();
            } catch (err) {
              toast(err.message, 'danger');
            }
          });
        });
      } catch (err) {
        toast(err.message, 'danger');
      }
    });
  });

  document.getElementById('btnSelectSafeOnly').addEventListener('click', () => {
    for (const r of rules) {
      checkedMap.set(r.id, r.risk === 'safe' && r.defaultChecked);
    }
    renderRulesTab(el, ctx, rootContainer);
  });

  document.getElementById('btnCloseBrowsers')?.addEventListener('click', async () => {
    try {
      await api('POST', '/api/cleaner/close-browsers', { processes: runningBrowsers });
      toast('Tarayıcı kapatma isteği gönderildi.', 'info');
      setTimeout(() => document.getElementById('btnCleanerScan')?.click(), 900);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnCleanerScan').addEventListener('click', async () => {
    setProgress('cleaner', 5, 'Gereksiz dosyalar taranıyor...');
    try {
      const res = await api('POST', '/api/cleaner/scan', {});
      res.scanned = true;
      state.cleanerScan = res;
      setProgress(null, 100, '');
      await renderCleanerView(rootContainer, ctx);
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnCleanerClean').addEventListener('click', async () => {
    const ruleIds = rules.filter((r) => checkedMap.get(r.id)).map((r) => r.id);
    if (!ruleIds.length) return;
    const mode = cfg.deleteMode || 'recycle';
    const ok = await confirmModal({
      title: 'Temizliği onayla',
      confirmLabel: 'Temizle',
      danger: mode !== 'recycle',
      html: `
        <p><strong>${ruleIds.length}</strong> kural (${selectedFiles} dosya, yaklaşık <strong>${formatBytes(selectedBytes)}</strong>) temizlenecek.</p>
        <p>Silme modu: <strong>${esc(deleteModeLabel(mode))}</strong></p>
        ${mode !== 'recycle' ? `<p style="color:var(--warn)">Dikkat: Seçili silme modu Geri Dönüşüm Kutusu'nu kullanmaz.</p>` : ''}
      `,
    });
    if (!ok) return;

    setProgress('cleaner', 5, 'Temizlik başlatılıyor...');
    try {
      const res = await api('POST', '/api/cleaner/clean', {
        ruleIds,
        mode,
        shredPasses: cfg.shredPasses || 1,
      });
      setProgress(null, 100, '');
      toast(`${res.filesRemoved} dosya temizlendi (${formatBytes(res.bytesFreed)} kazanıldı).`, 'safe', 'Temizlik tamamlandı');
      if (res.itemsSkipped > 0) {
        toast(`${res.itemsSkipped} dosya kullanımda olduğu veya korunduğu için atlandı.`, 'warn');
      }
      await refreshStatus();
      const rescanned = await api('POST', '/api/cleaner/scan', {});
      rescanned.scanned = true;
      state.cleanerScan = rescanned;
      await renderCleanerView(rootContainer, ctx);
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'danger');
    }
  });
}

async function renderSQLiteTab(el, ctx) {
  const { api, refreshStatus, setProgress } = ctx;
  if (!sqliteTargets) {
    try {
      const data = await api('GET', '/api/cleaner/sqlite/scan');
      sqliteTargets = data.targets || [];
      selectedSqliteIds = new Set(sqliteTargets.filter((t) => !t.locked).map((t) => t.id));
    } catch (err) {
      toast(err.message, 'danger');
      sqliteTargets = [];
    }
  }
  const totalBytes = sqliteTargets.reduce((s, t) => s + t.sizeBytes, 0);

  el.innerHTML = `
    <div class="stack">
      <div class="banner banner-info">
        <div>
          <strong>Veri kaybetmeden SQLite sıkıştırma (BleachBit tekniği)</strong>
          <div class="muted">Tarayıcı veritabanlarında (<span class="mono">PRAGMA quick_check</span> + yedek + <span class="mono">VACUUM</span>) boş sayfalar temizlenir. Şifreler, çerezler ve yer imleri asla silinmez.</div>
        </div>
        <div class="row-gap">
          <button class="btn btn-subtle btn-sm" id="btnSqlRefresh">Yeniden tara</button>
          <button class="btn btn-primary btn-sm" id="btnSqlOptimize" ${selectedSqliteIds.size === 0 ? 'disabled' : ''}>
            Seçilenleri sıkıştır (${selectedSqliteIds.size})
          </button>
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <h3 class="panel-title">Bulunan tarayıcı veritabanları (${sqliteTargets.length})</h3>
          <span class="muted num">Toplam boyut: ${formatBytes(totalBytes)}</span>
        </div>
        <div class="table-wrap">
          ${sqliteTargets.length === 0 ? `<div class="panel-pad muted">Uygun tarayıcı SQLite veritabanı bulunamadı.</div>` : `
            <table class="data-table">
              <thead><tr><th class="col-check"></th><th>Tarayıcı</th><th>Profil</th><th>Veritabanı</th><th class="col-right">Boyut</th><th>Durum</th></tr></thead>
              <tbody>
                ${sqliteTargets.map((t) => `
                  <tr>
                    <td><input type="checkbox" class="sql-chk" data-id="${esc(t.id)}" ${selectedSqliteIds.has(t.id) ? 'checked' : ''} ${t.locked ? 'disabled' : ''} /></td>
                    <td><strong>${esc(t.app)}</strong></td>
                    <td class="muted">${esc(t.profile)}</td>
                    <td class="mono">${esc(t.fileName)}</td>
                    <td class="col-right num">${formatBytes(t.sizeBytes)}</td>
                    <td>${t.locked ? `<span class="pill pill-warn">Açık (${esc(t.processName)})</span>` : `<span class="pill pill-safe">Hazır</span>`}</td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          `}
        </div>
      </div>
    </div>
  `;

  el.querySelectorAll('.sql-chk').forEach((chk) => {
    chk.addEventListener('change', () => {
      if (chk.checked) selectedSqliteIds.add(chk.dataset.id);
      else selectedSqliteIds.delete(chk.dataset.id);
      renderSQLiteTab(el, ctx);
    });
  });

  document.getElementById('btnSqlRefresh').addEventListener('click', () => {
    sqliteTargets = null;
    renderSQLiteTab(el, ctx);
  });

  document.getElementById('btnSqlOptimize').addEventListener('click', async () => {
    const ids = [...selectedSqliteIds];
    if (!ids.length) return;
    setProgress('cleaner', 10, 'SQLite veritabanları sıkıştırılıyor...');
    try {
      const res = await api('POST', '/api/cleaner/sqlite/optimize', { ids });
      setProgress(null, 100, '');
      toast(`${res.optimizedCount} veritabanı sıkıştırıldı (${formatBytes(res.totalSavedBytes)} kazanıldı, ${res.skippedCount} atlandı).`, 'safe');
      await refreshStatus();
      sqliteTargets = null;
      renderSQLiteTab(el, ctx);
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'danger');
    }
  });
}

async function renderWinapp2Tab(el, ctx) {
  const { state, api } = ctx;
  try {
    const data = await api('GET', '/api/cleaner/winapp2/status');
    winappStatus = data.status || { installed: false };
    winappEnabled = !!data.enabled;
  } catch (err) {
    toast(err.message, 'warn');
  }

  el.innerHTML = `
    <div class="stack">
      <div class="panel panel-pad stack" style="gap:12px">
        <div class="row-between">
          <div>
            <h3 class="panel-title">Winapp2.ini Topluluk Kural Motoru (FluentCleaner tekniği)</h3>
            <p class="muted" style="margin:4px 0 0">
              Resmi GitHub topluluk veritabanından (<span class="mono">MoscaDotTo/Winapp2</span>) binlerce uygulamanın önbellek kuralını indirir. Tüm <span class="mono">RegKey</span> satırları, sistem dizinleri ve şifre/yer imi hedefleri güvenlik duvarı tarafından otomatik engellenir.
            </p>
          </div>
          <div class="row-gap">
            <button class="btn btn-primary" id="btnSyncWinapp2">${winappStatus?.installed ? 'Kuralları güncelle' : 'Winapp2.ini indir ve etkinleştir'}</button>
            ${winappStatus?.installed ? `<button class="btn btn-ghost" id="btnRemoveWinapp2">Kaldır</button>` : ''}
          </div>
        </div>

        <div class="diag-strip">
          <div class="diag-cell">
            <span class="diag-k">Durum</span>
            <span class="diag-v">${winappStatus?.installed ? 'Yüklü' : 'Yüklü değil'}</span>
            <span class="diag-note">${winappEnabled ? 'Özel Temizlik ekranında etkin' : 'Devre dışı'}</span>
          </div>
          <div class="diag-cell">
            <span class="diag-k">Toplam topluluk bölümü</span>
            <span class="diag-v num">${winappStatus?.totalSections || 0}</span>
            <span class="diag-note">Winapp2.ini içinde</span>
          </div>
          <div class="diag-cell">
            <span class="diag-k">Bu PC'de algılanan</span>
            <span class="diag-v num">${winappStatus?.detectedRules || 0}</span>
            <span class="diag-note">Yalnızca kurulu uygulamalar</span>
          </div>
          <div class="diag-cell">
            <span class="diag-k">Son güncelleme</span>
            <span class="diag-v" style="font-size:14px">${winappStatus?.updatedAt ? esc(formatDate(winappStatus.updatedAt)) : '—'}</span>
            <span class="diag-note num">${winappStatus?.fileSize ? formatBytes(winappStatus.fileSize) : ''}</span>
          </div>
        </div>
      </div>
    </div>
  `;

  document.getElementById('btnSyncWinapp2').addEventListener('click', async () => {
    const btn = document.getElementById('btnSyncWinapp2');
    btn.disabled = true;
    btn.textContent = 'İndiriliyor...';
    try {
      const res = await api('POST', '/api/cleaner/winapp2/sync', {});
      state.cleanerScan = null;
      if (state.config) state.config.enableWinapp2 = true;
      toast(`${res.status.totalSections} kural indirildi; bu bilgisayarda ${res.status.detectedRules} güvenli kural algılandı.`, 'safe');
      renderWinapp2Tab(el, ctx);
    } catch (err) {
      btn.disabled = false;
      btn.textContent = 'Tekrar dene';
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnRemoveWinapp2')?.addEventListener('click', async () => {
    try {
      await api('DELETE', '/api/cleaner/winapp2', {});
      state.cleanerScan = null;
      if (state.config) state.config.enableWinapp2 = false;
      toast('Winapp2.ini topluluk kuralları kaldırıldı.', 'info');
      renderWinapp2Tab(el, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });
}
