import { esc, formatBytes, formatDate, deleteModeLabel, confirmModal, toast } from '../utils.js';
import { t } from '../i18n.js';

let dupTab = 'exact';
let dupRoots = [];
let selectedDupPaths = new Set();
let simResult = null;
let selectedSimPaths = new Set();

export async function renderDuplicatesView(container, ctx) {
  const { api } = ctx;
  if (dupRoots.length === 0) {
    try {
      const d = await api('GET', '/api/disk/drives');
      if (d.drives?.length) dupRoots = [d.drives[0].root];
    } catch {
      // ignore
    }
  }

  container.innerHTML = `
    <div class="stack">
      <div class="panel">
        <div class="tabs" id="dupMainTabs">
          <button class="tab-btn ${dupTab === 'exact' ? 'active' : ''}" data-tab="exact">${esc(t('dup.tabExact'))}</button>
          <button class="tab-btn ${dupTab === 'similar' ? 'active' : ''}" data-tab="similar">${esc(t('dup.tabSimilar'))}</button>
        </div>
      </div>

      <div class="panel panel-pad row-between">
        <div>
          <strong>${esc(t('dup.foldersLabel'))}</strong>
          <span class="mono muted">${dupRoots.length ? esc(dupRoots.join(' ; ')) : esc(t('dup.noneSelected'))}</span>
        </div>
        <div class="row-gap">
          <button class="btn btn-subtle btn-sm" id="btnDupAddFolder">${esc(t('dup.addFolder'))}</button>
          <button class="btn btn-ghost btn-sm" id="btnDupClearFolders">${esc(t('common.clear'))}</button>
        </div>
      </div>

      <div id="dupTabBody"></div>
    </div>
  `;

  document.getElementById('dupMainTabs').addEventListener('click', (e) => {
    const btn = e.target.closest('.tab-btn');
    if (btn) {
      dupTab = btn.dataset.tab;
      renderDuplicatesView(container, ctx);
    }
  });

  document.getElementById('btnDupAddFolder').addEventListener('click', async () => {
    try {
      const r = await api('POST', '/api/pick-folder', { title: t('dup.pickTitle') });
      if (r.path && !dupRoots.includes(r.path)) {
        dupRoots.push(r.path);
        renderDuplicatesView(container, ctx);
      }
    } catch (err) {
      toast(err.message, 'warn');
    }
  });

  document.getElementById('btnDupClearFolders').addEventListener('click', () => {
    dupRoots = [];
    renderDuplicatesView(container, ctx);
  });

  const body = document.getElementById('dupTabBody');
  if (dupTab === 'similar') {
    renderSimilarTab(body, ctx, container);
  } else {
    renderExactTab(body, ctx, container);
  }
}

function renderExactTab(el, ctx, rootContainer) {
  const { state, api, refreshStatus, setProgress } = ctx;
  const cfg = state.config || {};
  const res = state.dupResult;

  let selectedBytes = 0;
  if (res) {
    for (const g of res.groups) {
      for (const f of g.files) {
        if (selectedDupPaths.has(f.path)) selectedBytes += g.size;
      }
    }
  }

  el.innerHTML = `
    <div class="stack">
      <div class="panel panel-pad row-between">
        <div class="row-gap">
          <label>${esc(t('dup.minSize'))}
            <select id="dupMinSize" class="select">
              <option value="10">10 KB</option>
              <option value="100" selected>100 KB</option>
              <option value="1024">1 MB</option>
              <option value="10240">10 MB</option>
            </select>
          </label>
          <label>${esc(t('dup.exts'))}
            <input id="dupExts" class="input" placeholder="${esc(t('dup.extsPlaceholder'))}" style="width:190px" />
          </label>
        </div>
        <button class="btn btn-primary" id="btnDupScan">${esc(t('dup.scanExact'))}</button>
      </div>

      ${!res ? `
        <div class="panel panel-pad">
          <strong>${esc(t('dup.exactEmptyTitle'))}</strong>
          <p class="muted" style="margin:6px 0 0">${esc(t('dup.exactEmptyDesc'))}</p>
        </div>
      ` : `
        <div class="row-between panel panel-pad">
          <div class="meta-row">
            <strong>${esc(t('dup.groupsFound', { n: res.totalGroups }))}</strong>
            <span class="muted">${esc(t('dup.wasted'))} <strong class="num">${formatBytes(res.totalWastedBytes)}</strong></span>
            <span class="muted num">${esc(t('dup.scannedMeta', { n: res.scannedFiles, sec: (res.durationMs / 1000).toFixed(2) }))}</span>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnDupAutoSelect">${esc(t('dup.autoSelectOldest'))}</button>
            <button class="btn btn-ghost btn-sm" id="btnDupClearSel">${esc(t('common.clearSelection'))}</button>
            <button class="btn btn-danger" id="btnDupDelete" ${selectedDupPaths.size === 0 ? 'disabled' : ''}>
              ${esc(t('dup.deleteSelected', { n: selectedDupPaths.size, size: formatBytes(selectedBytes) }))}
            </button>
          </div>
        </div>

        ${res.groups.length === 0 ? `
          <div class="panel panel-pad muted">${esc(t('dup.noExactFound'))}</div>
        ` : res.groups.slice(0, 100).map((g) => `
          <div class="panel">
            <div class="panel-header">
              <div class="meta-row">
                <strong>${esc(g.files[0]?.name || '')}</strong>
                <span class="pill pill-accent num">${esc(t('dup.copiesBadge', { n: g.files.length, size: formatBytes(g.size) }))}</span>
              </div>
              <span class="muted num" style="font-size:12px">${esc(t('dup.reclaimable'))} ${formatBytes(g.wastedBytes)}</span>
            </div>
            <div class="table-wrap">
              <table class="data-table">
                <tbody>
                  ${g.files.map((f, idx) => `
                    <tr>
                      <td class="col-check">
                        <input type="checkbox" class="dup-check" data-group="${esc(g.id)}" data-path="${esc(f.path)}" ${selectedDupPaths.has(f.path) ? 'checked' : ''} />
                      </td>
                      <td class="mono">${esc(f.path)} ${idx === 0 ? `<span class="pill pill-safe" style="margin-left:6px">${esc(t('dup.oldest'))}</span>` : ''}</td>
                      <td class="muted">${esc(formatDate(f.modTime))}</td>
                      <td class="col-right">
                        <button class="btn btn-ghost btn-sm btn-dup-reveal" data-path="${esc(f.path)}">${esc(t('common.show'))}</button>
                      </td>
                    </tr>
                  `).join('')}
                </tbody>
              </table>
            </div>
          </div>
        `).join('')}
      `}
    </div>
  `;

  document.getElementById('btnDupScan').addEventListener('click', async () => {
    if (!dupRoots.length) { toast(t('dup.needFolder'), 'warn'); return; }
    const minSizeKB = Number(document.getElementById('dupMinSize').value || 100);
    const extensions = (document.getElementById('dupExts').value || '').split(',').map((s) => s.trim()).filter(Boolean);
    selectedDupPaths.clear();
    setProgress('duplicates', 5, t('dup.scanningExact'));
    try {
      const data = await api('POST', '/api/duplicates/scan', { roots: dupRoots, minSizeKB, extensions });
      state.dupResult = data;
      setProgress(null, 100, '');
      await renderDuplicatesView(rootContainer, ctx);
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'danger');
    }
  });

  if (!res) return;

  el.querySelectorAll('.dup-check').forEach((chk) => {
    chk.addEventListener('change', () => {
      const p = chk.dataset.path;
      const group = res.groups.find((g) => g.id === chk.dataset.group);
      if (chk.checked && group) {
        const already = group.files.filter((f) => selectedDupPaths.has(f.path)).length;
        if (already + 1 >= group.files.length) {
          chk.checked = false;
          toast(t('dup.keepOneFile'), 'warn');
          return;
        }
        selectedDupPaths.add(p);
      } else {
        selectedDupPaths.delete(p);
      }
      renderExactTab(el, ctx, rootContainer);
    });
  });

  el.querySelectorAll('.btn-dup-reveal').forEach((b) => {
    b.addEventListener('click', () => api('POST', '/api/open-explorer', { path: b.dataset.path }).catch(() => {}));
  });

  document.getElementById('btnDupAutoSelect').addEventListener('click', () => {
    selectedDupPaths.clear();
    for (const g of res.groups) {
      for (let i = 1; i < g.files.length; i++) selectedDupPaths.add(g.files[i].path);
    }
    renderExactTab(el, ctx, rootContainer);
  });

  document.getElementById('btnDupClearSel').addEventListener('click', () => {
    selectedDupPaths.clear();
    renderExactTab(el, ctx, rootContainer);
  });

  document.getElementById('btnDupDelete').addEventListener('click', async () => {
    const paths = [...selectedDupPaths];
    if (!paths.length) return;
    const mode = cfg.deleteMode || 'recycle';
    const ok = await confirmModal({
      title: t('dup.confirmDelTitle'),
      confirmLabel: t('common.delete'),
      danger: mode !== 'recycle',
      html: t('dup.confirmDelBody', { n: paths.length, size: formatBytes(selectedBytes), mode: esc(deleteModeLabel(mode)) }),
    });
    if (!ok) return;
    try {
      const delRes = await api('POST', '/api/duplicates/delete', { paths, mode });
      toast(t('dup.delDone', { n: delRes.filesRemoved, size: formatBytes(delRes.bytesFreed) }), 'safe');
      await refreshStatus();
      selectedDupPaths.clear();
      document.getElementById('btnDupScan')?.click();
    } catch (err) {
      toast(err.message, 'danger');
    }
  });
}

function renderSimilarTab(el, ctx, rootContainer) {
  const { state, api, refreshStatus, setProgress, appToken } = ctx;
  const cfg = state.config || {};
  const res = simResult;

  let selectedBytes = 0;
  if (res) {
    for (const g of res.groups) {
      for (const p of g.photos) {
        if (selectedSimPaths.has(p.path)) selectedBytes += p.size;
      }
    }
  }

  el.innerHTML = `
    <div class="stack">
      <div class="panel panel-pad row-between">
        <div class="row-gap">
          <label>${esc(t('dup.simSensitivity'))}
            <select id="simDistSelect" class="select">
              <option value="3">${esc(t('dup.simVeryHigh'))}</option>
              <option value="6" selected>${esc(t('dup.simHigh'))}</option>
              <option value="10">${esc(t('dup.simMedium'))}</option>
            </select>
          </label>
        </div>
        <button class="btn btn-primary" id="btnSimScan">${esc(t('dup.scanSimilar'))}</button>
      </div>

      ${!res ? `
        <div class="panel panel-pad">
          <strong>${esc(t('dup.simEmptyTitle'))}</strong>
          <p class="muted" style="margin:6px 0 0">${t('dup.simEmptyDesc')}</p>
        </div>
      ` : `
        <div class="row-between panel panel-pad">
          <div class="meta-row">
            <strong>${esc(t('dup.simGroupsFound', { n: res.totalGroups }))}</strong>
            <span class="muted">${esc(t('dup.reclaimable'))} <strong class="num">${formatBytes(res.totalWastedBytes)}</strong></span>
            <span class="muted num">${esc(t('dup.simScannedMeta', { n: res.scannedImages, sec: (res.durationMs / 1000).toFixed(2) }))}</span>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnSimAutoSelect">${esc(t('dup.autoSelectBest'))}</button>
            <button class="btn btn-ghost btn-sm" id="btnSimClearSel">${esc(t('common.clearSelection'))}</button>
            <button class="btn btn-danger" id="btnSimDelete" ${selectedSimPaths.size === 0 ? 'disabled' : ''}>
              ${esc(t('dup.deleteSelected', { n: selectedSimPaths.size, size: formatBytes(selectedBytes) }))}
            </button>
          </div>
        </div>

        ${res.groups.length === 0 ? `
          <div class="panel panel-pad muted">${esc(t('dup.noSimFound'))}</div>
        ` : res.groups.slice(0, 60).map((g) => `
          <div class="panel">
            <div class="panel-header">
              <div class="meta-row">
                <strong>${esc(t('dup.groupLabel', { n: g.photos.length }))}</strong>
                <span class="pill pill-accent num">${esc(t('dup.avgSim', { n: g.avgSimilarity }))}</span>
              </div>
              <span class="muted num" style="font-size:12px">${esc(t('dup.reclaimable'))} ${formatBytes(g.wastedBytes)}</span>
            </div>
            <div class="photo-grid">
              ${g.photos.map((p) => {
                const isSel = selectedSimPaths.has(p.path);
                const thumbUrl = `/api/image-thumb?path=${encodeURIComponent(p.path)}&token=${encodeURIComponent(appToken)}`;
                return `
                  <div class="photo-card ${isSel ? 'selected' : ''}">
                    <img class="photo-thumb" src="${thumbUrl}" alt="${esc(p.name)}" loading="lazy" />
                    <div class="photo-meta">
                      <div class="row-between">
                        <label class="row-gap" style="gap:5px;cursor:pointer">
                          <input type="checkbox" class="sim-check" data-group="${esc(g.id)}" data-path="${esc(p.path)}" ${isSel ? 'checked' : ''} />
                          <strong>${p.width}x${p.height}</strong>
                        </label>
                        ${p.bestQuality ? `<span class="pill pill-safe">${esc(t('dup.bestQuality'))}</span>` : `<span class="pill pill-muted num">%${p.similarityPct}</span>`}
                      </div>
                      <div class="num muted">${formatBytes(p.size)}</div>
                      <div class="mono muted" style="font-size:11px" title="${esc(p.path)}">${esc(p.name)}</div>
                      <button class="btn btn-ghost btn-sm btn-dup-reveal" data-path="${esc(p.path)}">${esc(t('dup.showInFolder'))}</button>
                    </div>
                  </div>
                `;
              }).join('')}
            </div>
          </div>
        `).join('')}
      `}
    </div>
  `;

  document.getElementById('btnSimScan').addEventListener('click', async () => {
    if (!dupRoots.length) { toast(t('dup.needFolder'), 'warn'); return; }
    const maxDistance = Number(document.getElementById('simDistSelect').value || 6);
    selectedSimPaths.clear();
    setProgress('duplicates', 5, t('dup.scanningSim'));
    try {
      simResult = await api('POST', '/api/duplicates/similar/scan', { roots: dupRoots, maxDistance });
      setProgress(null, 100, '');
      renderSimilarTab(el, ctx, rootContainer);
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'danger');
    }
  });

  if (!res) return;

  el.querySelectorAll('.sim-check').forEach((chk) => {
    chk.addEventListener('change', () => {
      const p = chk.dataset.path;
      const group = res.groups.find((g) => g.id === chk.dataset.group);
      if (chk.checked && group) {
        const already = group.photos.filter((x) => selectedSimPaths.has(x.path)).length;
        if (already + 1 >= group.photos.length) {
          chk.checked = false;
          toast(t('dup.keepOnePhoto'), 'warn');
          return;
        }
        selectedSimPaths.add(p);
      } else {
        selectedSimPaths.delete(p);
      }
      renderSimilarTab(el, ctx, rootContainer);
    });
  });

  el.querySelectorAll('.btn-dup-reveal').forEach((b) => {
    b.addEventListener('click', () => api('POST', '/api/open-explorer', { path: b.dataset.path }).catch(() => {}));
  });

  document.getElementById('btnSimAutoSelect').addEventListener('click', () => {
    selectedSimPaths.clear();
    for (const g of res.groups) {
      for (let i = 1; i < g.photos.length; i++) selectedSimPaths.add(g.photos[i].path);
    }
    renderSimilarTab(el, ctx, rootContainer);
  });

  document.getElementById('btnSimClearSel').addEventListener('click', () => {
    selectedSimPaths.clear();
    renderSimilarTab(el, ctx, rootContainer);
  });

  document.getElementById('btnSimDelete').addEventListener('click', async () => {
    const paths = [...selectedSimPaths];
    if (!paths.length) return;
    const mode = cfg.deleteMode || 'recycle';
    const ok = await confirmModal({
      title: t('dup.confirmSimTitle'),
      confirmLabel: t('common.delete'),
      danger: mode !== 'recycle',
      html: t('dup.confirmSimBody', { n: paths.length, size: formatBytes(selectedBytes), mode: esc(deleteModeLabel(mode)) }),
    });
    if (!ok) return;
    try {
      const delRes = await api('POST', '/api/duplicates/similar/delete', { paths, mode });
      toast(t('dup.simDelDone', { n: delRes.filesRemoved, size: formatBytes(delRes.bytesFreed) }), 'safe');
      await refreshStatus();
      selectedSimPaths.clear();
      document.getElementById('btnSimScan')?.click();
    } catch (err) {
      toast(err.message, 'danger');
    }
  });
}
