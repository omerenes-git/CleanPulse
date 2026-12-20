import { esc, formatBytes, formatDate, toast } from '../utils.js';
import { t, setLang, localizeCategory } from '../i18n.js';

export async function renderSettingsView(container, ctx) {
  const { state, api, applyTheme, applyChromeTranslations, appToken } = ctx;
  const cfg = await api('GET', '/api/config');
  state.config = cfg;

  const hData = await api('GET', '/api/history');
  const history = hData.entries || [];

  container.innerHTML = `
    <div class="stack">
      <div class="grid-2">
        <section class="panel panel-pad stack" style="gap:12px">
          <h3 class="panel-title">${esc(t('set.generalTitle'))}</h3>
          <label class="row-between">
            <span>${esc(t('set.language'))}</span>
            <select id="setLang" class="select">
              <option value="tr" ${(cfg.language || 'tr') === 'tr' ? 'selected' : ''}>Türkçe</option>
              <option value="en" ${cfg.language === 'en' ? 'selected' : ''}>English</option>
            </select>
          </label>
          <label class="row-between">
            <span>${esc(t('set.theme'))}</span>
            <select id="setTheme" class="select">
              <option value="dark" ${cfg.theme === 'dark' ? 'selected' : ''}>${esc(t('set.themeDarkOpt'))}</option>
              <option value="light" ${cfg.theme === 'light' ? 'selected' : ''}>${esc(t('set.themeLightOpt'))}</option>
            </select>
          </label>
          <label class="row-between">
            <span>${esc(t('set.deleteMode'))}</span>
            <select id="setDeleteMode" class="select">
              <option value="recycle" ${cfg.deleteMode === 'recycle' ? 'selected' : ''}>${esc(t('set.modeRecycleOpt'))}</option>
              <option value="permanent" ${cfg.deleteMode === 'permanent' ? 'selected' : ''}>${esc(t('set.modePermOpt'))}</option>
              <option value="shred" ${cfg.deleteMode === 'shred' ? 'selected' : ''}>${esc(t('set.modeShredOpt'))}</option>
            </select>
          </label>
          <label class="row-between">
            <span>${esc(t('set.shredPasses'))}</span>
            <select id="setShredPasses" class="select">
              <option value="1" ${cfg.shredPasses === 1 ? 'selected' : ''}>${esc(t('set.pass1'))}</option>
              <option value="3" ${cfg.shredPasses === 3 ? 'selected' : ''}>${esc(t('set.pass3'))}</option>
            </select>
          </label>
          <label class="row-between">
            <span>${esc(t('set.recent24'))}</span>
            <input type="checkbox" id="setRecent24" ${cfg.skipRecent24h ? 'checked' : ''} />
          </label>
          <label class="row-between">
            <span>${esc(t('set.minTray'))}</span>
            <input type="checkbox" id="setMinTray" ${cfg.minimizeToTray ? 'checked' : ''} />
          </label>
          <div class="row-between" style="margin-top:4px">
            <span class="muted" style="font-size:12px">${esc(t('set.configLoc'))} <span class="mono">${esc(state.status.dataDir || '%LOCALAPPDATA%\\CleanPulse')}</span></span>
            <button class="btn btn-primary" id="btnSaveSettings">${esc(t('set.saveBtn'))}</button>
          </div>
        </section>

        <section class="panel panel-pad stack" style="gap:12px">
          <h3 class="panel-title">${esc(t('set.exclTitle'))}</h3>
          <p class="muted" style="margin:0;font-size:12.5px">${t('set.exclDesc')}</p>
          <div class="row-gap">
            <input id="inpExclusion" class="input" placeholder="${esc(t('set.exclPlaceholder'))}" style="flex:1" />
            <button class="btn btn-subtle btn-sm" id="btnPickExcl">${esc(t('common.folder'))}...</button>
            <button class="btn btn-primary btn-sm" id="btnAddExcl">${esc(t('common.add'))}</button>
          </div>
          <div class="table-wrap" style="max-height:170px;overflow-y:auto">
            ${(cfg.exclusions || []).length === 0 ? `<div class="muted">${esc(t('set.exclEmpty'))}</div>` : `
              <table class="data-table">
                <tbody>
                  ${cfg.exclusions.map((ex, i) => `
                    <tr>
                      <td class="mono">${esc(ex)}</td>
                      <td class="col-right"><button class="btn btn-ghost btn-sm btn-del-excl" data-idx="${i}">${esc(t('common.remove'))}</button></td>
                    </tr>
                  `).join('')}
                </tbody>
              </table>
            `}
          </div>
        </section>
      </div>

      <section class="panel panel-pad stack" style="gap:10px">
        <div class="row-between">
          <div>
            <h3 class="panel-title">${esc(t('set.customTitle'))}</h3>
            <span class="muted" style="font-size:12.5px">${esc(t('set.customDesc'))}</span>
          </div>
          <div class="row-gap">
            <input id="inpCustomName" class="input" placeholder="${esc(t('set.customNamePh'))}" style="width:235px" />
            <input id="inpCustomPattern" class="input" placeholder="${esc(t('set.customPatPh'))}" value="*" style="width:120px" />
            <button class="btn btn-primary btn-sm" id="btnAddCustomPath">${esc(t('set.customAddBtn'))}</button>
          </div>
        </div>
        ${(cfg.customCleanPaths || []).length === 0 ? `<div class="muted">${esc(t('set.customEmpty'))}</div>` : `
          <table class="data-table">
            <thead><tr><th>${esc(t('disk.colName'))}</th><th>${esc(t('common.folder'))}</th><th>${esc(t('set.customColPattern'))}</th><th class="col-right">${esc(t('cleaner.colAction'))}</th></tr></thead>
            <tbody>
              ${cfg.customCleanPaths.map((cp, idx) => `
                <tr>
                  <td><strong>${esc(cp.name)}</strong></td>
                  <td class="mono">${esc(cp.path)}</td>
                  <td class="mono">${esc(cp.pattern)}</td>
                  <td class="col-right"><button class="btn btn-ghost btn-sm btn-del-custom" data-idx="${idx}">${esc(t('common.delete'))}</button></td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        `}
      </section>

      <section class="panel">
        <div class="panel-header">
          <div>
            <h3 class="panel-title">${esc(t('set.histTitle', { n: history.length }))}</h3>
            <span class="muted" style="font-size:12px">${esc(t('set.histTotal'))} <strong class="num">${formatBytes(hData.totalFreed || 0)}</strong></span>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnExportCSV">${esc(t('set.exportCsv'))}</button>
            <button class="btn btn-ghost btn-sm" id="btnClearHistory">${esc(t('set.clearHist'))}</button>
          </div>
        </div>
        <div class="table-wrap">
          ${history.length === 0 ? `<div class="panel-pad muted">${esc(t('set.histEmpty'))}</div>` : `
            <table class="data-table">
              <thead><tr><th>${esc(t('health.colDate'))}</th><th>${esc(t('disk.colType'))}</th><th class="col-right">${esc(t('disk.colFiles'))}</th><th class="col-right">${esc(t('health.colFreed'))}</th><th>${esc(t('set.colSummary'))}</th></tr></thead>
              <tbody>
                ${history.slice(0, 80).map((h) => `
                  <tr>
                    <td class="muted">${esc(formatDate(h.timestamp))}</td>
                    <td><span class="pill pill-muted">${esc(localizeCategory(h.type))}</span></td>
                    <td class="col-right num">${h.filesRemoved}</td>
                    <td class="col-right num">${formatBytes(h.bytesFreed)}</td>
                    <td class="muted">${esc(h.summary)}</td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          `}
        </div>
      </section>
    </div>
  `;

  document.getElementById('btnSaveSettings').addEventListener('click', async () => {
    const nextLang = document.getElementById('setLang').value;
    const next = {
      ...cfg,
      language: nextLang,
      theme: document.getElementById('setTheme').value,
      deleteMode: document.getElementById('setDeleteMode').value,
      shredPasses: Number(document.getElementById('setShredPasses').value),
      skipRecent24h: document.getElementById('setRecent24').checked,
      minimizeToTray: document.getElementById('setMinTray').checked,
    };
    try {
      state.config = await api('PUT', '/api/config', next);
      setLang(state.config.language);
      applyTheme(state.config.theme);
      applyChromeTranslations();
      toast(t('set.savedToast'), 'safe');
      await renderSettingsView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnPickExcl').addEventListener('click', async () => {
    const r = await api('POST', '/api/pick-folder', { title: t('set.exclTitle') }).catch(() => ({}));
    if (r.path) document.getElementById('inpExclusion').value = r.path;
  });

  document.getElementById('btnAddExcl').addEventListener('click', async () => {
    const val = document.getElementById('inpExclusion').value.trim();
    if (!val) return;
    const next = { ...cfg, exclusions: [...new Set([...(cfg.exclusions || []), val])] };
    state.config = await api('PUT', '/api/config', next);
    renderSettingsView(container, ctx);
  });

  container.querySelectorAll('.btn-del-excl').forEach((b) => {
    b.addEventListener('click', async () => {
      const idx = Number(b.dataset.idx);
      const list = [...(cfg.exclusions || [])];
      list.splice(idx, 1);
      state.config = await api('PUT', '/api/config', { ...cfg, exclusions: list });
      renderSettingsView(container, ctx);
    });
  });

  document.getElementById('btnAddCustomPath').addEventListener('click', async () => {
    const r = await api('POST', '/api/pick-folder', { title: t('set.customTitle') }).catch(() => ({}));
    if (!r.path) return;
    const name = document.getElementById('inpCustomName').value.trim() || r.path.split('\\').pop() || 'Custom Folder';
    const pattern = document.getElementById('inpCustomPattern').value.trim() || '*';
    const nextList = [
      ...(cfg.customCleanPaths || []),
      { id: String(Date.now()), name, path: r.path, pattern, enabled: true },
    ];
    state.config = await api('PUT', '/api/config', { ...cfg, customCleanPaths: nextList });
    state.cleanerScan = null;
    toast(t('set.customAdded'), 'safe');
    renderSettingsView(container, ctx);
  });

  container.querySelectorAll('.btn-del-custom').forEach((b) => {
    b.addEventListener('click', async () => {
      const idx = Number(b.dataset.idx);
      const list = [...(cfg.customCleanPaths || [])];
      list.splice(idx, 1);
      state.config = await api('PUT', '/api/config', { ...cfg, customCleanPaths: list });
      state.cleanerScan = null;
      renderSettingsView(container, ctx);
    });
  });

  document.getElementById('btnClearHistory').addEventListener('click', async () => {
    await api('DELETE', '/api/history', {});
    toast(t('set.histCleared'), 'info');
    renderSettingsView(container, ctx);
  });

  document.getElementById('btnExportCSV').addEventListener('click', async () => {
    try {
      const resp = await fetch('/api/history/export', { headers: { 'X-App-Token': appToken } });
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'cleanpulse-history.csv';
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });
}
