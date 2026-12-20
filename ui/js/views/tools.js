import { esc, confirmModal, toast } from '../utils.js';
import { t } from '../i18n.js';

let shredTargets = [];
let emptyDirs = null;
let brokenShortcuts = null;
let restorePoints = null;
let sysInfo = null;
let cloudDrives = null;

export async function renderToolsView(container, ctx) {
  const { state, api, setProgress } = ctx;

  if (!cloudDrives) {
    try {
      const c = await api('GET', '/api/tools/cloud');
      cloudDrives = c.drives || [];
    } catch {
      cloudDrives = [];
    }
  }

  container.innerHTML = `
    <div class="stack">
      <div class="grid-2">
        <section class="panel panel-pad stack" style="gap:12px">
          <div>
            <h3 class="panel-title">${esc(t('tools.shredTitle'))}</h3>
            <p class="muted" style="margin:4px 0 0;font-size:12.5px">${esc(t('tools.shredDesc'))}</p>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnShredAddFiles">${esc(t('tools.pickFiles'))}</button>
            <button class="btn btn-subtle btn-sm" id="btnShredAddFolder">${esc(t('tools.pickFolder'))}</button>
            <button class="btn btn-ghost btn-sm" id="btnShredClear">${esc(t('tools.clearList'))}</button>
          </div>
          <div class="log-box" style="max-height:110px">
            ${shredTargets.length ? shredTargets.map((p) => esc(p)).join('\n') : esc(t('tools.shredEmpty'))}
          </div>
          <div class="row-between">
            <label>${esc(t('tools.passes'))}
              <select id="selShredPasses" class="select">
                <option value="1">${esc(t('tools.pass1'))}</option>
                <option value="3">${esc(t('tools.pass3'))}</option>
              </select>
            </label>
            <button class="btn btn-danger" id="btnRunShred" ${shredTargets.length === 0 ? 'disabled' : ''}>${esc(t('tools.shredBtn'))}</button>
          </div>
        </section>

        <section class="panel panel-pad stack" style="gap:12px">
          <div>
            <h3 class="panel-title">${esc(t('tools.maintTitle'))}</h3>
            <p class="muted" style="margin:4px 0 0;font-size:12.5px">${esc(t('tools.maintDesc'))}</p>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnFlushDNS">${esc(t('tools.flushDns'))}</button>
            <button class="btn btn-subtle btn-sm" id="btnRunDISM" ${!state.status.isAdmin ? `title="${esc(t('common.adminRecommended'))}"` : ''}>${esc(t('tools.dism'))}</button>
            <button class="btn btn-subtle btn-sm" id="btnRunSFC" ${!state.status.isAdmin ? `title="${esc(t('common.adminRecommended'))}"` : ''}>${esc(t('tools.sfc'))}</button>
          </div>
          <div class="row-between">
            <button class="btn btn-subtle btn-sm" id="btnLoadRP">${esc(t('tools.listRp'))}</button>
            <button class="btn btn-primary btn-sm" id="btnCreateRP">${esc(t('tools.createRp'))}</button>
          </div>
          ${restorePoints ? `
            <div class="table-wrap" style="max-height:130px;overflow-y:auto">
              ${restorePoints.length === 0 ? `<span class="muted">${esc(t('tools.noRp'))}</span>` : `
                <table class="data-table">
                  <thead><tr><th>${esc(t('reg.colDesc'))}</th><th>${esc(t('health.colDate'))}</th></tr></thead>
                  <tbody>${restorePoints.map((rp) => `<tr><td>${esc(rp.description)}</td><td class="muted">${esc(rp.creationTime)}</td></tr>`).join('')}</tbody>
                </table>
              `}
            </div>
          ` : ''}
        </section>
      </div>

      <div class="grid-2">
        <section class="panel panel-pad stack" style="gap:10px">
          <div class="row-between">
            <h3 class="panel-title">${esc(t('tools.emptyTitle'))}</h3>
            <div class="row-gap">
              <button class="btn btn-subtle btn-sm" id="btnScanEmpty">${esc(t('tools.scanEmpty'))}</button>
              <button class="btn btn-subtle btn-sm" id="btnScanBroken">${esc(t('tools.scanBroken'))}</button>
            </div>
          </div>
          ${emptyDirs ? `
            <div>
              <div class="row-between" style="margin-bottom:6px">
                <strong>${esc(t('tools.emptyCount', { n: emptyDirs.length }))}</strong>
                ${emptyDirs.length ? `<button class="btn btn-danger btn-sm" id="btnDelEmpty">${esc(t('tools.delAll'))}</button>` : ''}
              </div>
              <div class="log-box" style="max-height:120px">${emptyDirs.length ? emptyDirs.map(esc).join('\n') : esc(t('tools.noEmpty'))}</div>
            </div>
          ` : ''}
          ${brokenShortcuts ? `
            <div>
              <div class="row-between" style="margin-bottom:6px">
                <strong>${esc(t('tools.brokenCount', { n: brokenShortcuts.length }))}</strong>
                ${brokenShortcuts.length ? `<button class="btn btn-danger btn-sm" id="btnDelBroken">${esc(t('tools.delShortcuts'))}</button>` : ''}
              </div>
              <div class="log-box" style="max-height:120px">${brokenShortcuts.length ? brokenShortcuts.map((s) => `${esc(s.path)} -> ${esc(s.target)}`).join('\n') : esc(t('tools.noBroken'))}</div>
            </div>
          ` : ''}
        </section>

        <section class="panel panel-pad stack" style="gap:10px">
          <div class="row-between">
            <h3 class="panel-title">${esc(t('tools.hwTitle'))}</h3>
            <button class="btn btn-subtle btn-sm" id="btnLoadSysInfo">${esc(t('tools.loadHw'))}</button>
          </div>
          ${sysInfo ? `
            <div class="stack" style="gap:4px;font-size:12.5px">
              <div><strong>${esc(t('tools.hwOs'))}</strong> ${esc(sysInfo.osCaption)} (${esc(sysInfo.osVersion)})</div>
              <div><strong>${esc(t('tools.hwCpu'))}</strong> ${esc(sysInfo.cpu)} (${esc(t('tools.hwCores', { n: sysInfo.cores }))})</div>
              <div><strong>${esc(t('tools.hwGpu'))}</strong> ${esc(sysInfo.gpu)}</div>
              <div><strong>${esc(t('tools.hwBoard'))}</strong> ${esc(sysInfo.motherboard)} / ${esc(sysInfo.ramTotalGB)}</div>
              <div><strong>${esc(t('tools.hwUptime'))}</strong> ${esc(sysInfo.uptime)}</div>
              ${(sysInfo.disks || []).map((d) => `<div class="muted">${esc(t('tools.hwDisk'))} ${esc(d.friendlyName)} (${esc(d.mediaType)}, ${esc(d.sizeGB)}) — ${esc(t('tools.hwHealth'))} ${esc(d.healthStatus)}</div>`).join('')}
            </div>
          ` : `<div class="muted">${esc(t('tools.hwHint'))}</div>`}
          ${cloudDrives.length ? `
            <div style="border-top:1px solid var(--border-subtle);padding-top:8px">
              <strong style="font-size:12.5px">${esc(t('tools.cloudTitle'))}</strong>
              ${cloudDrives.map((c) => `<div class="muted" style="font-size:12px;margin-top:3px"><strong>${esc(c.provider)}:</strong> <span class="mono">${esc(c.path)}</span></div>`).join('')}
            </div>
          ` : ''}
        </section>
      </div>

      <section class="panel panel-pad">
        <div class="row-between" style="margin-bottom:8px">
          <strong>${esc(t('tools.cmdOutput'))}</strong>
        </div>
        <div class="log-box" id="liveLogBox">${esc(state.logs.join('\n') || t('tools.cmdEmpty'))}</div>
      </section>
    </div>
  `;

  document.getElementById('btnShredAddFiles').addEventListener('click', async () => {
    const res = await api('POST', '/api/pick-files', { title: t('tools.pickFiles') }).catch(() => ({}));
    if (res.files?.length) {
      shredTargets = [...new Set([...shredTargets, ...res.files])];
      renderToolsView(container, ctx);
    }
  });

  document.getElementById('btnShredAddFolder').addEventListener('click', async () => {
    const res = await api('POST', '/api/pick-folder', { title: t('tools.pickFolder') }).catch(() => ({}));
    if (res.path) {
      shredTargets = [...new Set([...shredTargets, res.path])];
      renderToolsView(container, ctx);
    }
  });

  document.getElementById('btnShredClear').addEventListener('click', () => {
    shredTargets = [];
    renderToolsView(container, ctx);
  });

  document.getElementById('btnRunShred').addEventListener('click', async () => {
    const passes = Number(document.getElementById('selShredPasses').value || 1);
    const ok = await confirmModal({
      title: t('tools.shredConfirmTitle'),
      confirmLabel: t('tools.shredBtn'),
      danger: true,
      html: t('tools.shredConfirmBody', { n: shredTargets.length, passes }),
    });
    if (!ok) return;
    try {
      const res = await api('POST', '/api/tools/shred', { paths: shredTargets, passes });
      toast(t('tools.shredDone', { n: res.filesRemoved }), 'safe');
      shredTargets = [];
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  const runMaint = async (action, label) => {
    setProgress('maintenance', 20, t('tools.maintWorking', { label }));
    try {
      await api('POST', '/api/tools/maintenance', { action });
      setProgress(null, 100, '');
      toast(t('tools.maintDone', { label }), 'safe');
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'warn');
    }
  };
  document.getElementById('btnFlushDNS').addEventListener('click', () => runMaint('flushdns', t('tools.flushDns')));
  document.getElementById('btnRunDISM').addEventListener('click', () => runMaint('dism', t('tools.dism')));
  document.getElementById('btnRunSFC').addEventListener('click', () => runMaint('sfc', t('tools.sfc')));

  document.getElementById('btnLoadRP').addEventListener('click', async () => {
    try {
      const data = await api('GET', '/api/tools/restore-points');
      restorePoints = data.points || [];
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'warn');
    }
  });

  document.getElementById('btnCreateRP').addEventListener('click', async () => {
    try {
      await api('POST', '/api/tools/restore-points', { description: 'CleanPulse Bakım Öncesi' });
      toast(t('tools.rpCreated'), 'safe');
      const data = await api('GET', '/api/tools/restore-points');
      restorePoints = data.points || [];
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'warn');
    }
  });

  document.getElementById('btnScanEmpty').addEventListener('click', async () => {
    const p = await api('POST', '/api/pick-folder', { title: t('disk.pickTitle') }).catch(() => ({}));
    if (!p.path) return;
    try {
      const res = await api('POST', '/api/disk/empty-folders', { root: p.path });
      emptyDirs = res.folders || [];
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnScanBroken').addEventListener('click', async () => {
    try {
      const res = await api('POST', '/api/disk/broken-shortcuts', { roots: [] });
      brokenShortcuts = res.shortcuts || [];
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnDelEmpty')?.addEventListener('click', async () => {
    if (!emptyDirs?.length) return;
    await api('POST', '/api/disk/delete', { paths: emptyDirs, mode: 'recycle' });
    toast(t('tools.emptyDelDone', { n: emptyDirs.length }), 'safe');
    emptyDirs = [];
    renderToolsView(container, ctx);
  });

  document.getElementById('btnDelBroken')?.addEventListener('click', async () => {
    if (!brokenShortcuts?.length) return;
    await api('POST', '/api/disk/delete', { paths: brokenShortcuts.map((s) => s.path), mode: 'recycle' });
    toast(t('tools.brokenDelDone', { n: brokenShortcuts.length }), 'safe');
    brokenShortcuts = [];
    renderToolsView(container, ctx);
  });

  document.getElementById('btnLoadSysInfo').addEventListener('click', async () => {
    try {
      sysInfo = await api('GET', '/api/tools/sysinfo');
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'warn');
    }
  });
}
