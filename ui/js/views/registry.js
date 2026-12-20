import { esc, formatBytes, formatDate, confirmModal, toast } from '../utils.js';
import { t } from '../i18n.js';

let selectedRegIds = new Set();

export async function renderRegistryView(container, ctx) {
  const { state, api } = ctx;
  const issues = state.regIssues;

  let backups = [];
  let backupsDir = '';
  try {
    const bData = await api('GET', '/api/registry/backups');
    backups = bData.backups || [];
    backupsDir = bData.backupsDir || '';
  } catch {
    // ignore
  }

  container.innerHTML = `
    <div class="stack">
      <div class="banner banner-info">
        <div>
          <strong>${esc(t('reg.bannerTitle'))}</strong>
          <div class="muted">${t('reg.bannerDesc', { dir: esc(backupsDir || '%LOCALAPPDATA%\\CleanPulse\\backups') })}</div>
        </div>
        <div class="row-gap">
          <button class="btn btn-primary" id="btnRegScan">${esc(t('reg.scan'))}</button>
          <button class="btn btn-danger" id="btnRegClean" ${!issues || selectedRegIds.size === 0 ? 'disabled' : ''}>
            ${esc(t('reg.backupAndClean', { n: selectedRegIds.size }))}
          </button>
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <h3 class="panel-title">${esc(t('reg.foundTitle', { n: issues ? `(${issues.length})` : '' }))}</h3>
          ${issues && issues.length ? `
            <div class="row-gap">
              <button class="btn btn-ghost btn-sm" id="btnRegAll">${esc(t('common.selectAll'))}</button>
              <button class="btn btn-ghost btn-sm" id="btnRegNone">${esc(t('common.clearSelection'))}</button>
            </div>
          ` : ''}
        </div>
        <div class="table-wrap">
          ${!issues ? `
            <div class="panel-pad muted">${esc(t('reg.notScanned'))}</div>
          ` : issues.length === 0 ? `
            <div class="panel-pad muted">${esc(t('reg.clean'))}</div>
          ` : `
            <table class="data-table">
              <thead>
                <tr>
                  <th class="col-check"></th>
                  <th>${esc(t('reg.colCat'))}</th>
                  <th>${esc(t('reg.colKey'))}</th>
                  <th>${esc(t('reg.colMissing'))}</th>
                  <th>${esc(t('reg.colDesc'))}</th>
                </tr>
              </thead>
              <tbody>
                ${issues.map((it) => `
                  <tr>
                    <td><input type="checkbox" class="reg-chk" data-id="${esc(it.id)}" ${selectedRegIds.has(it.id) ? 'checked' : ''} /></td>
                    <td>
                      <span class="pill pill-muted">${esc(it.category)}</span>
                      ${it.requiresAdmin && !state.status.isAdmin ? `<span class="pill pill-warn" style="margin-left:4px">${esc(t('common.admin'))}</span>` : ''}
                    </td>
                    <td class="mono">${esc(it.hive)}\\${esc(it.keyPath)}${it.valueName ? `<div class="muted">${esc(t('reg.valLabel'))} ${esc(it.valueName)}</div>` : ''}</td>
                    <td class="mono muted">${esc(it.targetMissing)}</td>
                    <td class="muted">${esc(it.reason)}</td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          `}
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <h3 class="panel-title">${esc(t('reg.backupsTitle'))}</h3>
          <button class="btn btn-ghost btn-sm" id="btnOpenBackupDir">${esc(t('reg.openFolder'))}</button>
        </div>
        <div class="table-wrap">
          ${backups.length === 0 ? `
            <div class="panel-pad muted">${esc(t('reg.noBackups'))}</div>
          ` : `
            <table class="data-table">
              <thead><tr><th>${esc(t('reg.colBackupFile'))}</th><th>${esc(t('health.colDate'))}</th><th class="col-right">${esc(t('cleaner.colSize'))}</th><th class="col-right">${esc(t('cleaner.colAction'))}</th></tr></thead>
              <tbody>
                ${backups.map((b) => `
                  <tr>
                    <td class="mono">${esc(b.filename)}</td>
                    <td class="muted">${esc(formatDate(b.timestamp))}</td>
                    <td class="col-right num">${formatBytes(b.size)}</td>
                    <td class="col-right">
                      <button class="btn btn-subtle btn-sm btn-reg-restore" data-file="${esc(b.filename)}">${esc(t('reg.restore'))}</button>
                    </td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          `}
        </div>
      </div>
    </div>
  `;

  document.getElementById('btnRegScan').addEventListener('click', async () => {
    try {
      const data = await api('POST', '/api/registry/scan', {});
      state.regIssues = data.issues || [];
      selectedRegIds = new Set(state.regIssues.filter((i) => !i.requiresAdmin || state.status.isAdmin).map((i) => i.id));
      await renderRegistryView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  if (issues && issues.length) {
    document.getElementById('btnRegAll').addEventListener('click', () => {
      selectedRegIds = new Set(issues.map((i) => i.id));
      renderRegistryView(container, ctx);
    });
    document.getElementById('btnRegNone').addEventListener('click', () => {
      selectedRegIds.clear();
      renderRegistryView(container, ctx);
    });
  }

  container.querySelectorAll('.reg-chk').forEach((chk) => {
    chk.addEventListener('change', () => {
      if (chk.checked) selectedRegIds.add(chk.dataset.id);
      else selectedRegIds.delete(chk.dataset.id);
      renderRegistryView(container, ctx);
    });
  });

  document.getElementById('btnRegClean').addEventListener('click', async () => {
    const ids = [...selectedRegIds];
    if (!ids.length) return;
    const ok = await confirmModal({
      title: t('reg.confirmCleanTitle'),
      confirmLabel: t('reg.confirmCleanBtn'),
      html: t('reg.confirmCleanBody', { n: ids.length }),
    });
    if (!ok) return;
    try {
      const res = await api('POST', '/api/registry/clean', { ids });
      toast(t('reg.cleanDone', { n: res.removedCount, file: res.backupFile }), 'safe');
      if (res.skippedCount > 0) {
        toast(t('reg.cleanSkipped', { n: res.skippedCount }), 'warn');
      }
      const data = await api('POST', '/api/registry/scan', {});
      state.regIssues = data.issues || [];
      selectedRegIds.clear();
      await renderRegistryView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnOpenBackupDir')?.addEventListener('click', () => {
    if (backupsDir) api('POST', '/api/open-explorer', { path: backupsDir }).catch(() => {});
  });

  container.querySelectorAll('.btn-reg-restore').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const fn = btn.dataset.file;
      const ok = await confirmModal({
        title: t('reg.restoreTitle'),
        confirmLabel: t('reg.restore'),
        html: t('reg.restoreBody', { file: esc(fn) }),
      });
      if (!ok) return;
      try {
        await api('POST', '/api/registry/restore', { filename: fn });
        toast(t('reg.restoreDone'), 'safe');
      } catch (err) {
        toast(err.message, 'danger');
      }
    });
  });
}
