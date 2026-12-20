import { esc, formatBytes, formatDate, deleteModeLabel, confirmModal, toast } from '../utils.js';
import { t, localizeCategory } from '../i18n.js';

const CAT_COLORS = {
  'Video': '#4F7CAC',
  'Görsel': '#8F6AD4',
  'Arşiv': '#D4842A',
  'Uygulama': '#2F80ED',
  'Kod': '#1F9D6E',
  'Belge': '#3E9AB8',
  'Ses': '#B85D9C',
  'Veri': '#6B7280',
  'Sistem': '#8B5E3C',
  'Diğer': '#475569',
  'Klasör': '#2A5C99',
};

let activeTab = 'folders';
let zoomStack = [];
let treemapObserver = null;
let lastDiff = null;

function layoutTreemap(items, x, y, w, h) {
  const valid = items.filter((it) => it.size > 0).sort((a, b) => b.size - a.size);
  if (!valid.length || w <= 2 || h <= 2) return [];
  const total = valid.reduce((s, it) => s + it.size, 0);
  const totalArea = w * h;
  const rects = [];
  const normItems = valid.map((it) => ({ node: it, area: (it.size / total) * totalArea }));

  function worstAspect(row, shortSide) {
    if (!row.length) return Infinity;
    const sum = row.reduce((s, r) => s + r.area, 0);
    let maxA = 0, minA = Infinity;
    for (const r of row) {
      if (r.area > maxA) maxA = r.area;
      if (r.area < minA) minA = r.area;
    }
    const s2 = shortSide * shortSide;
    return Math.max((s2 * maxA) / (sum * sum), (sum * sum) / (s2 * minA));
  }

  function placeRow(row, rx, ry, rw, rh) {
    const sum = row.reduce((s, r) => s + r.area, 0);
    if (rw >= rh) {
      const colW = sum / rh;
      let cy = ry;
      for (const r of row) {
        const ch = r.area / colW;
        rects.push({ node: r.node, x: rx, y: cy, w: colW, h: ch });
        cy += ch;
      }
      return { x: rx + colW, y: ry, w: rw - colW, h: rh };
    }
    const rowH = sum / rw;
    let cx = rx;
    for (const r of row) {
      const cw = r.area / rowH;
      rects.push({ node: r.node, x: cx, y: ry, w: cw, h: rowH });
      cx += cw;
    }
    return { x: rx, y: ry + rowH, w: rw, h: rh - rowH };
  }

  let rx = x, ry = y, rw = w, rh = h;
  let row = [];
  for (const item of normItems) {
    const shortSide = Math.min(rw, rh);
    if (shortSide <= 0) break;
    const nextRow = [...row, item];
    if (row.length === 0 || worstAspect(nextRow, shortSide) <= worstAspect(row, shortSide)) {
      row = nextRow;
    } else {
      const rem = placeRow(row, rx, ry, rw, rh);
      rx = rem.x; ry = rem.y; rw = rem.w; rh = rem.h;
      row = [item];
    }
  }
  if (row.length && rw > 0 && rh > 0) placeRow(row, rx, ry, rw, rh);
  return rects;
}

function drawTreemap(canvas, currentNode) {
  const dpr = window.devicePixelRatio || 1;
  const width = canvas.clientWidth || 800;
  const height = canvas.clientHeight || 340;
  canvas.width = Math.floor(width * dpr);
  canvas.height = Math.floor(height * dpr);

  const c2d = canvas.getContext('2d');
  c2d.scale(dpr, dpr);
  c2d.clearRect(0, 0, width, height);

  const children = (currentNode && currentNode.children) || [];
  if (!children.length) {
    c2d.fillStyle = '#8E9AA9';
    c2d.font = '13px "Segoe UI", sans-serif';
    c2d.fillText(t('disk.noChildren'), 16, 32);
    return [];
  }

  const rects = layoutTreemap(children, 2, 2, width - 4, height - 4);
  for (const r of rects) {
    const pad = 1.5;
    const bx = r.x + pad, by = r.y + pad;
    const bw = Math.max(0, r.w - pad * 2), bh = Math.max(0, r.h - pad * 2);
    if (bw < 1 || bh < 1) continue;

    const cat = r.node.isDir ? 'Klasör' : (r.node.category || 'Diğer');
    c2d.fillStyle = CAT_COLORS[cat] || CAT_COLORS['Diğer'];
    c2d.fillRect(bx, by, bw, bh);
    c2d.strokeStyle = 'rgba(15, 18, 22, 0.55)';
    c2d.lineWidth = 1;
    c2d.strokeRect(bx, by, bw, bh);

    if (bw >= 72 && bh >= 32) {
      c2d.save();
      c2d.beginPath();
      c2d.rect(bx + 5, by + 4, bw - 10, bh - 8);
      c2d.clip();
      c2d.fillStyle = '#F5F7FA';
      c2d.font = '600 12px "Segoe UI", sans-serif';
      c2d.fillText(r.node.name, bx + 6, by + 17);
      if (bh >= 44) {
        c2d.fillStyle = 'rgba(245, 247, 250, 0.85)';
        c2d.font = '11px "Segoe UI", sans-serif';
        c2d.fillText(formatBytes(r.node.size), bx + 6, by + 32);
      }
      c2d.restore();
    }
  }
  return rects;
}

export async function renderDiskView(container, ctx) {
  const { state, api, setProgress } = ctx;
  const cfg = state.config || {};

  if (treemapObserver) {
    treemapObserver.disconnect();
    treemapObserver = null;
  }

  let drives = [];
  let snapshots = [];
  try {
    const [dData, sData] = await Promise.all([
      api('GET', '/api/disk/drives'),
      api('GET', '/api/disk/snapshots'),
    ]);
    drives = dData.drives || [];
    snapshots = sData.snapshots || [];
  } catch {
    // ignore
  }

  const res = state.diskResult;
  if (res && zoomStack.length === 0) zoomStack = [res.tree];
  const currentNode = zoomStack.length ? zoomStack[zoomStack.length - 1] : null;

  container.innerHTML = `
    <div class="stack">
      <div class="panel panel-pad row-between">
        <div class="row-gap">
          <label for="diskTargetSelect">${esc(t('disk.target'))}</label>
          <select id="diskTargetSelect" class="select">
            ${drives.map((d) => `<option value="${esc(d.root)}">${esc(d.letter)}: ${esc(d.label)} (${formatBytes(d.usedBytes)} ${esc(t('disk.used'))})</option>`).join('')}
          </select>
          <button class="btn btn-subtle btn-sm" id="btnPickDiskFolder">${esc(t('disk.pickFolder'))}</button>
        </div>
        <div class="row-gap">
          <span class="muted" id="diskCustomPathLabel">${res ? esc(res.root) : ''}</span>
          <button class="btn btn-primary" id="btnAnalyzeDisk">${esc(t('disk.analyze'))}</button>
        </div>
      </div>

      ${!res && snapshots.length === 0 ? `
        <div class="panel panel-pad">
          <strong>${esc(t('disk.emptyTitle'))}</strong>
          <p class="muted" style="margin:6px 0 0">${t('disk.emptyDesc')}</p>
        </div>
      ` : `
        ${res ? `
          <div class="treemap-box" id="treemapBox">
            <div class="row-between" style="margin-bottom:10px">
              <div class="breadcrumbs" id="treemapCrumbs">
                ${zoomStack.map((n, idx) => `<button class="crumb-btn" data-idx="${idx}">${esc(n.name)}</button>`).join('<span class="muted">/</span>')}
              </div>
              <div class="meta-row muted num" style="font-size:12px">
                ${res.engine ? `<span class="pill pill-accent">${esc(res.engine)}</span>` : ''}
                <span>${formatBytes(res.totalSize)}</span>
                <span>${esc(t('disk.filesN', { n: res.fileCount }))}</span>
                <span>${esc(t('disk.dirsN', { n: res.dirCount }))}</span>
                <span>${esc(t('disk.secFmt', { n: (res.durationMs / 1000).toFixed(2) }))}</span>
              </div>
            </div>
            <canvas id="treemapCanvas" class="treemap-canvas"></canvas>
            <div id="treemapTip" class="treemap-tooltip hidden"></div>
          </div>
        ` : ''}

        <div class="panel">
          <div class="tabs" id="diskTabs">
            ${res ? `
              <button class="tab-btn ${activeTab === 'folders' ? 'active' : ''}" data-tab="folders">${esc(t('disk.tabFolders'))}</button>
              <button class="tab-btn ${activeTab === 'top' ? 'active' : ''}" data-tab="top">${esc(t('disk.tabTop', { n: res.topFiles.length }))}</button>
              <button class="tab-btn ${activeTab === 'old' ? 'active' : ''}" data-tab="old">${esc(t('disk.tabOld', { n: res.oldFiles.length }))}</button>
              <button class="tab-btn ${activeTab === 'dev' ? 'active' : ''}" data-tab="dev">${esc(t('disk.tabDev', { n: res.devFolders.length }))}</button>
              <button class="tab-btn ${activeTab === 'cats' ? 'active' : ''}" data-tab="cats">${esc(t('disk.tabCats'))}</button>
            ` : ''}
            <button class="tab-btn ${activeTab === 'diff' || !res ? 'active' : ''}" data-tab="diff">${esc(t('disk.tabDiff', { n: snapshots.length }))}</button>
          </div>
          <div id="diskTabBody" class="table-wrap"></div>
        </div>
      `}
    </div>
  `;

  let pickedRoot = '';
  document.getElementById('btnPickDiskFolder').addEventListener('click', async () => {
    try {
      const r = await api('POST', '/api/pick-folder', { title: t('disk.pickTitle') });
      if (r.path) {
        pickedRoot = r.path;
        document.getElementById('diskCustomPathLabel').textContent = r.path;
      }
    } catch (err) {
      toast(err.message, 'warn');
    }
  });

  document.getElementById('btnAnalyzeDisk').addEventListener('click', async () => {
    const sel = document.getElementById('diskTargetSelect');
    const root = pickedRoot || (sel ? sel.value : '');
    if (!root) return;
    setProgress('disk', 5, t('disk.analyzing', { root }));
    try {
      const data = await api('POST', '/api/disk/analyze', { root });
      state.diskResult = data;
      zoomStack = [data.tree];
      if (activeTab === 'diff') activeTab = 'folders';
      setProgress(null, 100, '');
      await renderDiskView(container, ctx);
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'danger');
    }
  });

  if (!res && snapshots.length === 0) return;

  if (res) {
    const canvas = document.getElementById('treemapCanvas');
    const tip = document.getElementById('treemapTip');
    let rects = drawTreemap(canvas, currentNode);

    const box = document.getElementById('treemapBox');
    if (box && typeof ResizeObserver !== 'undefined') {
      treemapObserver = new ResizeObserver(() => {
        rects = drawTreemap(canvas, currentNode);
      });
      treemapObserver.observe(box);
    }

    canvas.addEventListener('mousemove', (e) => {
      const br = canvas.getBoundingClientRect();
      const mx = e.clientX - br.left, my = e.clientY - br.top;
      const hit = rects.find((r) => mx >= r.x && mx <= r.x + r.w && my >= r.y && my <= r.y + r.h);
      if (!hit) { tip.classList.add('hidden'); return; }
      tip.classList.remove('hidden');
      tip.style.left = `${Math.min(window.innerWidth - 350, e.clientX + 14)}px`;
      tip.style.top = `${Math.min(window.innerHeight - 90, e.clientY + 14)}px`;
      tip.innerHTML = `
        <div><strong>${esc(hit.node.name)}</strong></div>
        <div class="num">${formatBytes(hit.node.size)} (${esc(t('disk.filesN', { n: hit.node.fileCount }))})</div>
        <div class="mono muted" style="font-size:11px;margin-top:2px">${esc(hit.node.path)}</div>
      `;
    });
    canvas.addEventListener('mouseleave', () => tip.classList.add('hidden'));
    canvas.addEventListener('click', (e) => {
      const br = canvas.getBoundingClientRect();
      const mx = e.clientX - br.left, my = e.clientY - br.top;
      const hit = rects.find((r) => mx >= r.x && mx <= r.x + r.w && my >= r.y && my <= r.y + r.h);
      if (hit && hit.node.isDir && hit.node.children?.length) {
        zoomStack.push(hit.node);
        renderDiskView(container, ctx);
      }
    });

    document.getElementById('treemapCrumbs').addEventListener('click', (e) => {
      const btn = e.target.closest('.crumb-btn');
      if (btn) {
        zoomStack = zoomStack.slice(0, Number(btn.dataset.idx) + 1);
        renderDiskView(container, ctx);
      }
    });
  }

  document.getElementById('diskTabs')?.addEventListener('click', (e) => {
    const btn = e.target.closest('.tab-btn');
    if (btn) {
      activeTab = btn.dataset.tab;
      renderDiskView(container, ctx);
    }
  });

  const tabBody = document.getElementById('diskTabBody');
  if (!res || activeTab === 'diff') {
    renderDiffTab(tabBody, snapshots, ctx, container);
  } else {
    renderTabBody(tabBody, res, currentNode, cfg, ctx, container);
  }
}

function renderDiffTab(el, snapshots, ctx, rootContainer) {
  const { api } = ctx;
  if (snapshots.length < 2) {
    el.innerHTML = `<div class="panel-pad muted">${esc(t('disk.diffNeedTwo', { n: snapshots.length }))}</div>`;
    return;
  }
  el.innerHTML = `
    <div class="panel-pad stack" style="gap:12px">
      <div class="row-between">
        <div class="row-gap">
          <label>${esc(t('disk.diffOlder'))}
            <select id="selSnapOlder" class="select">
              ${snapshots.map((s, i) => `<option value="${esc(s.id)}" ${i === 1 ? 'selected' : ''}>${esc(s.root)} — ${esc(formatDate(s.timestamp))} (${formatBytes(s.totalSize)})</option>`).join('')}
            </select>
          </label>
          <label>${esc(t('disk.diffNewer'))}
            <select id="selSnapNewer" class="select">
              ${snapshots.map((s, i) => `<option value="${esc(s.id)}" ${i === 0 ? 'selected' : ''}>${esc(s.root)} — ${esc(formatDate(s.timestamp))} (${formatBytes(s.totalSize)})</option>`).join('')}
            </select>
          </label>
        </div>
        <button class="btn btn-primary btn-sm" id="btnCompareSnaps">${esc(t('disk.diffCompute'))}</button>
      </div>
      ${lastDiff ? `
        <div class="banner">
          <strong>${esc(t('disk.diffTotal'))}</strong>
          <span class="num ${lastDiff.totalDelta > 0 ? 'delta-pos' : lastDiff.totalDelta < 0 ? 'delta-neg' : ''}">
            ${lastDiff.totalDelta > 0 ? '+' : ''}${formatBytes(Math.abs(lastDiff.totalDelta))} ${esc(lastDiff.totalDelta < 0 ? t('disk.diffShrank') : lastDiff.totalDelta > 0 ? t('disk.diffGrew') : t('disk.diffSame'))}
          </span>
        </div>
        <div class="grid-2">
          <div>
            <h4 style="margin:4px 0 8px">${esc(t('disk.diffGrownTitle', { n: lastDiff.grown.length }))}</h4>
            ${lastDiff.grown.length === 0 ? `<div class="muted">${esc(t('disk.diffNoGrown'))}</div>` : `
              <table class="data-table">
                <tbody>${lastDiff.grown.slice(0, 25).map((g) => `<tr><td class="mono">${esc(g.path)}</td><td class="col-right num delta-pos">+${formatBytes(g.delta)}</td></tr>`).join('')}</tbody>
              </table>
            `}
          </div>
          <div>
            <h4 style="margin:4px 0 8px">${esc(t('disk.diffShrunkTitle', { n: lastDiff.shrunk.length }))}</h4>
            ${lastDiff.shrunk.length === 0 ? `<div class="muted">${esc(t('disk.diffNoShrunk'))}</div>` : `
              <table class="data-table">
                <tbody>${lastDiff.shrunk.slice(0, 25).map((g) => `<tr><td class="mono">${esc(g.path)}</td><td class="col-right num delta-neg">-${formatBytes(Math.abs(g.delta))}</td></tr>`).join('')}</tbody>
              </table>
            `}
          </div>
        </div>
      ` : ''}
    </div>
  `;

  document.getElementById('btnCompareSnaps').addEventListener('click', async () => {
    const olderId = document.getElementById('selSnapOlder').value;
    const newerId = document.getElementById('selSnapNewer').value;
    try {
      lastDiff = await api('POST', '/api/disk/snapshots/diff', { olderId, newerId });
      renderDiffTab(el, snapshots, ctx, rootContainer);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });
}

function renderTabBody(el, res, currentNode, cfg, ctx, rootContainer) {
  const { api, refreshStatus } = ctx;

  if (activeTab === 'folders') {
    const children = (currentNode && currentNode.children) || [];
    el.innerHTML = `
      <table class="data-table">
        <thead><tr><th>${esc(t('disk.colName'))}</th><th>${esc(t('disk.colType'))}</th><th class="col-right">${esc(t('disk.colFiles'))}</th><th class="col-right">${esc(t('cleaner.colSize'))}</th><th class="col-right">${esc(t('cleaner.colAction'))}</th></tr></thead>
        <tbody>
          ${children.slice(0, 150).map((c) => `
            <tr>
              <td>${c.isDir && c.children?.length ? `<button class="btn btn-ghost btn-sm btn-zoom" data-path="${esc(c.path)}"><strong>${esc(c.name)}</strong></button>` : esc(c.name === 'Diğer küçük öğeler' ? t('disk.otherSmall') : c.name)}</td>
              <td class="muted">${esc(c.isDir ? t('common.folder') : localizeCategory(c.category || 'Diğer'))}</td>
              <td class="col-right num">${c.fileCount}</td>
              <td class="col-right num">${formatBytes(c.size)}</td>
              <td class="col-right">
                ${c.name !== 'Diğer küçük öğeler' ? `
                  <button class="btn btn-ghost btn-sm btn-reveal" data-path="${esc(c.path)}">${esc(t('common.show'))}</button>
                  <button class="btn btn-ghost btn-sm btn-del-item" data-path="${esc(c.path)}" data-size="${c.size}">${esc(t('common.delete'))}</button>
                ` : ''}
              </td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    `;
  } else if (activeTab === 'top' || activeTab === 'old') {
    const list = activeTab === 'top' ? res.topFiles : res.oldFiles;
    el.innerHTML = list.length === 0 ? `<div class="panel-pad muted">${esc(t('disk.noMatchFiles'))}</div>` : `
      <table class="data-table">
        <thead><tr><th>${esc(t('disk.colFile'))}</th><th>${esc(t('disk.colLocation'))}</th><th>${esc(t('disk.colAge'))}</th><th class="col-right">${esc(t('cleaner.colSize'))}</th><th class="col-right">${esc(t('cleaner.colAction'))}</th></tr></thead>
        <tbody>
          ${list.map((f) => `
            <tr>
              <td><strong>${esc(f.name)}</strong></td>
              <td class="mono muted">${esc(f.path)}</td>
              <td class="num muted">${esc(t('common.days', { n: f.ageDays }))}</td>
              <td class="col-right num">${formatBytes(f.size)}</td>
              <td class="col-right">
                <button class="btn btn-ghost btn-sm btn-reveal" data-path="${esc(f.path)}">${esc(t('common.show'))}</button>
                <button class="btn btn-ghost btn-sm btn-del-item" data-path="${esc(f.path)}" data-size="${f.size}">${esc(t('common.delete'))}</button>
              </td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    `;
  } else if (activeTab === 'dev') {
    const list = res.devFolders || [];
    el.innerHTML = list.length === 0 ? `<div class="panel-pad muted">${esc(t('disk.noDevFolders'))}</div>` : `
      <table class="data-table">
        <thead><tr><th>${esc(t('common.folder'))}</th><th>${esc(t('disk.colType'))}</th><th>${esc(t('disk.colAge'))}</th><th class="col-right">${esc(t('cleaner.colSize'))}</th><th class="col-right">${esc(t('cleaner.colAction'))}</th></tr></thead>
        <tbody>
          ${list.map((d) => `
            <tr>
              <td><strong>${esc(d.name)}</strong><div class="mono muted" style="font-size:11px">${esc(d.path)}</div></td>
              <td><span class="pill pill-muted">${esc(d.kind)}</span></td>
              <td class="num muted">${esc(t('common.days', { n: d.ageDays }))}</td>
              <td class="col-right num">${formatBytes(d.size)}</td>
              <td class="col-right">
                <button class="btn btn-ghost btn-sm btn-reveal" data-path="${esc(d.path)}">${esc(t('common.show'))}</button>
                <button class="btn btn-ghost btn-sm btn-del-item" data-path="${esc(d.path)}" data-size="${d.size}">${esc(t('common.delete'))}</button>
              </td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    `;
  } else {
    el.innerHTML = `
      <table class="data-table">
        <thead><tr><th>${esc(t('disk.colCategory'))}</th><th class="col-right">${esc(t('disk.colFileCount'))}</th><th class="col-right">${esc(t('disk.colTotalSize'))}</th><th class="col-right">${esc(t('disk.colShare'))}</th></tr></thead>
        <tbody>
          ${(res.categories || []).map((c) => {
            const pct = res.totalSize > 0 ? (c.size / res.totalSize * 100).toFixed(1) : '0.0';
            return `
              <tr>
                <td><span class="pill" style="background:${CAT_COLORS[c.category] || '#475569'};color:#fff">${esc(localizeCategory(c.category))}</span></td>
                <td class="col-right num">${c.fileCount}</td>
                <td class="col-right num">${formatBytes(c.size)}</td>
                <td class="col-right num">${pct}%</td>
              </tr>
            `;
          }).join('')}
        </tbody>
      </table>
    `;
  }

  el.querySelectorAll('.btn-zoom').forEach((btn) => {
    btn.addEventListener('click', () => {
      const target = (currentNode.children || []).find((c) => c.path === btn.dataset.path);
      if (target) {
        zoomStack.push(target);
        renderDiskView(rootContainer, ctx);
      }
    });
  });

  el.querySelectorAll('.btn-reveal').forEach((btn) => {
    btn.addEventListener('click', () => api('POST', '/api/open-explorer', { path: btn.dataset.path }).catch((e) => toast(e.message, 'warn')));
  });

  el.querySelectorAll('.btn-del-item').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const targetPath = btn.dataset.path;
      const sz = Number(btn.dataset.size || 0);
      const mode = cfg.deleteMode || 'recycle';
      const ok = await confirmModal({
        title: t('disk.delTitle'),
        confirmLabel: t('common.delete'),
        danger: mode !== 'recycle',
        html: `<p class="mono">${esc(targetPath)}</p><p>${esc(t('cleaner.colSize'))}: <strong>${formatBytes(sz)}</strong></p><p>${esc(deleteModeLabel(mode))}</p>`,
      });
      if (!ok) return;
      try {
        const dRes = await api('POST', '/api/disk/delete', { paths: [targetPath], mode });
        if (dRes.filesRemoved > 0) {
          toast(t('disk.delOk', { size: formatBytes(dRes.bytesFreed) }), 'safe');
          await refreshStatus();
          btn.closest('tr')?.remove();
        } else {
          toast((dRes.skippedPaths && dRes.skippedPaths[0]) || t('disk.delFail'), 'warn');
        }
      } catch (err) {
        toast(err.message, 'danger');
      }
    });
  });
}
