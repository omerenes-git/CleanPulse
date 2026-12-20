import { esc, formatBytes, formatDate, deleteModeLabel, confirmModal, openDrawer, toast } from '../utils.js';
import { t, localizeCategory, localizeRule } from '../i18n.js';

const ALL_CAT = '__ALL__';
let cleanerTab = 'rules';
let selectedCat = ALL_CAT;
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
  container.innerHTML = `
    <div class="stack">
      <div class="panel">
        <div class="tabs" id="cleanerMainTabs">
          <button class="tab-btn ${cleanerTab === 'rules' ? 'active' : ''}" data-tab="rules">${esc(t('cleaner.tabRules'))}</button>
          <button class="tab-btn ${cleanerTab === 'sqlite' ? 'active' : ''}" data-tab="sqlite">${esc(t('cleaner.tabSqlite'))}</button>
          <button class="tab-btn ${cleanerTab === 'winapp2' ? 'active' : ''}" data-tab="winapp2">${esc(t('cleaner.tabWinapp2'))}</button>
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

  const categories = [ALL_CAT, ...new Set(rules.map((r) => r.category))];
  if (!categories.includes(selectedCat)) selectedCat = ALL_CAT;
  const catFiltered = selectedCat === ALL_CAT ? rules : rules.filter((r) => r.category === selectedCat);
  const q = cleanerSearch.trim().toLowerCase();
  const visibleRules = q
    ? catFiltered.filter((r) => {
        const lr = localizeRule(r);
        return lr.name.toLowerCase().includes(q) || (lr.description || '').toLowerCase().includes(q) || r.name.toLowerCase().includes(q);
      })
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
  const catLabel = (cat) => (cat === ALL_CAT ? t('common.all') : localizeCategory(cat));

  el.innerHTML = `
    <div class="stack">
      <div class="row-between panel panel-pad">
        <div>
          <div class="row-gap">
            <strong>${esc(scan.scanned ? t('cleaner.totalFound', { size: formatBytes(scan.totalBytes) }) : t('cleaner.readyToScan'))}</strong>
            ${scan.scanned ? `<span class="pill pill-accent num">${esc(t('cleaner.filesCount', { n: scan.totalFiles }))}</span>` : ''}
          </div>
          <div class="muted meta-row" style="margin-top:3px">
            <span>${t('cleaner.selectedMeta', { count: selectedCount, size: formatBytes(selectedBytes) })}</span>
            <span>${t('cleaner.deleteModeMeta', { mode: esc(deleteModeLabel(cfg.deleteMode)) })}</span>
          </div>
        </div>
        <div class="row-gap">
          <button class="btn btn-subtle" id="btnSelectSafeOnly">${esc(t('cleaner.selectSafeOnly'))}</button>
          <button class="btn btn-primary" id="btnCleanerScan">${esc(scan.scanned ? t('cleaner.rescan') : t('cleaner.scan'))}</button>
          <button class="btn btn-danger" id="btnCleanerClean" ${!scan.scanned || selectedFiles === 0 ? 'disabled' : ''}>${esc(t('cleaner.cleanSelected'))}</button>
        </div>
      </div>

      ${runningBrowsers.length > 0 ? `
        <div class="banner banner-warn">
          <div>
            <strong>${esc(t('cleaner.openBrowsersTitle'))}</strong> ${esc(runningBrowsers.join(', '))}
            <div class="muted">${esc(t('cleaner.openBrowsersDesc'))}</div>
          </div>
          <button class="btn btn-sm" id="btnCloseBrowsers">${esc(t('cleaner.closeBrowsers'))}</button>
        </div>
      ` : ''}

      <div class="cleaner-layout">
        <div class="cat-list" id="cleanerCatList">
          ${categories.map((cat) => {
            const catRules = cat === ALL_CAT ? rules : rules.filter((r) => r.category === cat);
            const catBytes = catRules.reduce((acc, r) => acc + (r.totalBytes || 0), 0);
            return `
              <button class="cat-btn ${cat === selectedCat ? 'active' : ''}" data-cat="${esc(cat)}">
                <span>${esc(catLabel(cat))}</span>
                <span class="num muted" style="font-size:11.5px">${scan.scanned ? formatBytes(catBytes) : catRules.length}</span>
              </button>
            `;
          }).join('')}
        </div>

        <div class="panel">
          <div class="panel-header">
            <h3 class="panel-title">${esc(t('cleaner.rulesHeader', { cat: catLabel(selectedCat), count: visibleRules.length }))}</h3>
            <div class="row-gap">
              <input id="inpCleanerSearch" class="input" placeholder="${esc(t('cleaner.searchPlaceholder'))}" style="width:190px;padding:4px 9px" value="${esc(cleanerSearch)}" />
            </div>
          </div>
          <div>
            ${visibleRules.length === 0 ? `<div class="panel-pad muted">${esc(t('cleaner.noRules'))}</div>` : visibleRules.map((rawRule) => {
              const r = localizeRule(rawRule);
              return `
              <div class="rule-row">
                <input type="checkbox" class="rule-check" data-rule="${esc(r.id)}" ${checkedMap.get(r.id) ? 'checked' : ''} aria-label="${esc(r.name)}" />
                <div>
                  <div class="row-gap">
                    <strong>${esc(r.name)}</strong>
                    ${r.risk === 'caution' ? `<span class="pill pill-warn">${esc(t('common.caution'))}</span>` : `<span class="pill pill-safe">${esc(t('common.safe'))}</span>`}
                    ${r.needsAdminNotice ? `<span class="pill pill-muted">${esc(t('common.adminRecommended'))}</span>` : ''}
                    ${r.running ? `<span class="pill pill-warn">${esc(t('common.open'))}</span>` : ''}
                  </div>
                  <div class="muted" style="font-size:12.5px;margin-top:2px">${esc(r.description)}</div>
                  ${r.warning ? `<div style="font-size:12px;color:var(--warn);margin-top:2px">${esc(r.warning)}</div>` : ''}
                </div>
                <div class="col-right" style="min-width:95px">
                  <div class="num" style="font-weight:600">${scan.scanned ? formatBytes(r.totalBytes) : '—'}</div>
                  <div class="num muted" style="font-size:11.5px">${scan.scanned ? esc(t('cleaner.filesCount', { n: r.fileCount })) : ''}</div>
                </div>
                <div>
                  ${r.special === 'recycle_bin' ? '' : `
                    <button class="btn btn-ghost btn-sm btn-inspect" data-rule="${esc(r.id)}" data-name="${esc(r.name)}" ${!scan.scanned || r.fileCount === 0 ? 'disabled' : ''}>${esc(t('cleaner.inspect'))}</button>
                  `}
                </div>
              </div>
            `;
            }).join('')}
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
          ? `<p class="muted">${esc(t('cleaner.noMatchedFiles'))}</p>`
          : `
            <p class="muted" style="margin-top:0">${esc(t('cleaner.largestPreview', { n: files.length }))}</p>
            <table class="data-table">
              <thead><tr><th>${esc(t('cleaner.colPath'))}</th><th class="col-right">${esc(t('cleaner.colSize'))}</th><th class="col-right">${esc(t('cleaner.colAction'))}</th></tr></thead>
              <tbody>
                ${files.map((f) => `
                  <tr>
                    <td class="mono">${esc(f.path)}<div class="muted" style="font-size:11px">${esc(formatDate(f.modTime))}</div></td>
                    <td class="col-right num">${formatBytes(f.size)}</td>
                    <td class="col-right" style="white-space:nowrap">
                      <button class="btn btn-ghost btn-sm btn-drw-show" data-path="${esc(f.path)}">${esc(t('common.show'))}</button>
                      <button class="btn btn-subtle btn-sm btn-drw-excl" data-path="${esc(f.path)}">${esc(t('cleaner.exclude'))}</button>
                    </td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          `;
        openDrawer(ruleName, t('cleaner.previewSub', { n: files.length }), bodyHTML);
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
              toast(t('cleaner.excludedToast'), 'safe');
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
      toast(t('cleaner.closeSentToast'), 'info');
      setTimeout(() => document.getElementById('btnCleanerScan')?.click(), 900);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnCleanerScan').addEventListener('click', async () => {
    setProgress('cleaner', 5, t('cleaner.scanningMsg'));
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
      title: t('cleaner.confirmTitle'),
      confirmLabel: t('cleaner.confirmBtn'),
      danger: mode !== 'recycle',
      html: `
        ${t('cleaner.confirmBody', { rules: ruleIds.length, files: selectedFiles, size: formatBytes(selectedBytes), mode: esc(deleteModeLabel(mode)) })}
        ${mode !== 'recycle' ? `<p style="color:var(--warn)">${esc(t('cleaner.confirmNonRecycle'))}</p>` : ''}
      `,
    });
    if (!ok) return;

    setProgress('cleaner', 5, t('cleaner.cleaningMsg'));
    try {
      const res = await api('POST', '/api/cleaner/clean', {
        ruleIds,
        mode,
        shredPasses: cfg.shredPasses || 1,
      });
      setProgress(null, 100, '');
      toast(t('cleaner.doneMsg', { files: res.filesRemoved, size: formatBytes(res.bytesFreed) }), 'safe', t('cleaner.doneTitle'));
      if (res.itemsSkipped > 0) {
        toast(t('cleaner.skippedMsg', { n: res.itemsSkipped }), 'warn');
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
      selectedSqliteIds = new Set(sqliteTargets.filter((tItem) => !tItem.locked).map((tItem) => tItem.id));
    } catch (err) {
      toast(err.message, 'danger');
      sqliteTargets = [];
    }
  }
  const totalBytes = sqliteTargets.reduce((s, tItem) => s + tItem.sizeBytes, 0);

  el.innerHTML = `
    <div class="stack">
      <div class="banner banner-info">
        <div>
          <strong>${esc(t('cleaner.sqlBannerTitle'))}</strong>
          <div class="muted">${t('cleaner.sqlBannerDesc')}</div>
        </div>
        <div class="row-gap">
          <button class="btn btn-subtle btn-sm" id="btnSqlRefresh">${esc(t('cleaner.rescan'))}</button>
          <button class="btn btn-primary btn-sm" id="btnSqlOptimize" ${selectedSqliteIds.size === 0 ? 'disabled' : ''}>
            ${esc(t('cleaner.sqlOptimize', { n: selectedSqliteIds.size }))}
          </button>
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <h3 class="panel-title">${esc(t('cleaner.sqlFound', { n: sqliteTargets.length }))}</h3>
          <span class="muted num">${esc(t('cleaner.sqlTotal', { size: formatBytes(totalBytes) }))}</span>
        </div>
        <div class="table-wrap">
          ${sqliteTargets.length === 0 ? `<div class="panel-pad muted">${esc(t('cleaner.sqlEmpty'))}</div>` : `
            <table class="data-table">
              <thead><tr><th class="col-check"></th><th>${esc(t('cleaner.sqlColBrowser'))}</th><th>${esc(t('cleaner.sqlColProfile'))}</th><th>${esc(t('cleaner.sqlColDb'))}</th><th class="col-right">${esc(t('cleaner.colSize'))}</th><th>${esc(t('cleaner.sqlColStatus'))}</th></tr></thead>
              <tbody>
                ${sqliteTargets.map((item) => `
                  <tr>
                    <td><input type="checkbox" class="sql-chk" data-id="${esc(item.id)}" ${selectedSqliteIds.has(item.id) ? 'checked' : ''} ${item.locked ? 'disabled' : ''} /></td>
                    <td><strong>${esc(item.app)}</strong></td>
                    <td class="muted">${esc(item.profile)}</td>
                    <td class="mono">${esc(item.fileName)}</td>
                    <td class="col-right num">${formatBytes(item.sizeBytes)}</td>
                    <td>${item.locked ? `<span class="pill pill-warn">${esc(t('common.open'))} (${esc(item.processName)})</span>` : `<span class="pill pill-safe">${esc(t('common.ready'))}</span>`}</td>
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
    setProgress('cleaner', 10, t('cleaner.sqlWorking'));
    try {
      const res = await api('POST', '/api/cleaner/sqlite/optimize', { ids });
      setProgress(null, 100, '');
      toast(t('cleaner.sqlDone', { opt: res.optimizedCount, saved: formatBytes(res.totalSavedBytes), skip: res.skippedCount }), 'safe');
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
            <h3 class="panel-title">${esc(t('cleaner.w2Title'))}</h3>
            <p class="muted" style="margin:4px 0 0">${t('cleaner.w2Desc')}</p>
          </div>
          <div class="row-gap">
            <button class="btn btn-primary" id="btnSyncWinapp2">${esc(winappStatus?.installed ? t('cleaner.w2Update') : t('cleaner.w2Download'))}</button>
            ${winappStatus?.installed ? `<button class="btn btn-ghost" id="btnRemoveWinapp2">${esc(t('common.remove'))}</button>` : ''}
          </div>
        </div>

        <div class="diag-strip">
          <div class="diag-cell">
            <span class="diag-k">${esc(t('cleaner.w2Status'))}</span>
            <span class="diag-v">${esc(winappStatus?.installed ? t('cleaner.w2Installed') : t('cleaner.w2NotInstalled'))}</span>
            <span class="diag-note">${esc(winappEnabled ? t('cleaner.w2EnabledNote') : t('cleaner.w2DisabledNote'))}</span>
          </div>
          <div class="diag-cell">
            <span class="diag-k">${esc(t('cleaner.w2TotalSections'))}</span>
            <span class="diag-v num">${winappStatus?.totalSections || 0}</span>
            <span class="diag-note">${esc(t('cleaner.w2InsideIni'))}</span>
          </div>
          <div class="diag-cell">
            <span class="diag-k">${esc(t('cleaner.w2Detected'))}</span>
            <span class="diag-v num">${winappStatus?.detectedRules || 0}</span>
            <span class="diag-note">${esc(t('cleaner.w2DetectedNote'))}</span>
          </div>
          <div class="diag-cell">
            <span class="diag-k">${esc(t('cleaner.w2LastUpdated'))}</span>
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
    btn.textContent = t('cleaner.w2Downloading');
    try {
      const res = await api('POST', '/api/cleaner/winapp2/sync', {});
      state.cleanerScan = null;
      if (state.config) state.config.enableWinapp2 = true;
      toast(t('cleaner.w2SyncDone', { total: res.status.totalSections, detected: res.status.detectedRules }), 'safe');
      renderWinapp2Tab(el, ctx);
    } catch (err) {
      btn.disabled = false;
      btn.textContent = t('cleaner.w2Retry');
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnRemoveWinapp2')?.addEventListener('click', async () => {
    try {
      await api('DELETE', '/api/cleaner/winapp2', {});
      state.cleanerScan = null;
      if (state.config) state.config.enableWinapp2 = false;
      toast(t('cleaner.w2Removed'), 'info');
      renderWinapp2Tab(el, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });
}
