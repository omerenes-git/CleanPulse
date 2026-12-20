import { esc, formatBytes, formatDate, confirmModal, toast } from '../utils.js';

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
          <strong>Muhafazakâr Kayıt Defteri Koruması</strong>
          <div class="muted">Yalnızca hedef .exe/.dll dosyası eksik olan eski girdiler taranır. Silmeden önce her zaman <span class="mono">${esc(backupsDir || '%LOCALAPPDATA%\\CleanPulse\\backups')}</span> içine <span class="mono">.reg</span> yedeği alınır.</div>
        </div>
        <div class="row-gap">
          <button class="btn btn-primary" id="btnRegScan">Kayıt defterini tara</button>
          <button class="btn btn-danger" id="btnRegClean" ${!issues || selectedRegIds.size === 0 ? 'disabled' : ''}>
            Yedek al ve temizle (${selectedRegIds.size})
          </button>
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <h3 class="panel-title">Bulunan girdiler ${issues ? `(${issues.length})` : ''}</h3>
          ${issues && issues.length ? `
            <div class="row-gap">
              <button class="btn btn-ghost btn-sm" id="btnRegAll">Tümünü seç</button>
              <button class="btn btn-ghost btn-sm" id="btnRegNone">Seçimi kaldır</button>
            </div>
          ` : ''}
        </div>
        <div class="table-wrap">
          ${!issues ? `
            <div class="panel-pad muted">Kayıt defteri henüz taranmadı. Başlamak için "Kayıt defterini tara" düğmesine basın.</div>
          ` : issues.length === 0 ? `
            <div class="panel-pad muted">Temizlenmesi gereken eksik kayıt defteri girdisi bulunamadı.</div>
          ` : `
            <table class="data-table">
              <thead>
                <tr>
                  <th class="col-check"></th>
                  <th>Kategori</th>
                  <th>Kayıt yolu</th>
                  <th>Eksik hedef</th>
                  <th>Açıklama</th>
                </tr>
              </thead>
              <tbody>
                ${issues.map((it) => `
                  <tr>
                    <td><input type="checkbox" class="reg-chk" data-id="${esc(it.id)}" ${selectedRegIds.has(it.id) ? 'checked' : ''} /></td>
                    <td>
                      <span class="pill pill-muted">${esc(it.category)}</span>
                      ${it.requiresAdmin && !state.status.isAdmin ? `<span class="pill pill-warn" style="margin-left:4px">Yönetici</span>` : ''}
                    </td>
                    <td class="mono">${esc(it.hive)}\\${esc(it.keyPath)}${it.valueName ? `<div class="muted">Değer: ${esc(it.valueName)}</div>` : ''}</td>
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
          <h3 class="panel-title">Kayıt defteri yedekleri (.reg)</h3>
          <button class="btn btn-ghost btn-sm" id="btnOpenBackupDir">Klasörü aç</button>
        </div>
        <div class="table-wrap">
          ${backups.length === 0 ? `
            <div class="panel-pad muted">Henüz alınmış bir kayıt defteri yedeği yok.</div>
          ` : `
            <table class="data-table">
              <thead><tr><th>Yedek dosyası</th><th>Tarih</th><th class="col-right">Boyut</th><th class="col-right">İşlem</th></tr></thead>
              <tbody>
                ${backups.map((b) => `
                  <tr>
                    <td class="mono">${esc(b.filename)}</td>
                    <td class="muted">${esc(formatDate(b.timestamp))}</td>
                    <td class="col-right num">${formatBytes(b.size)}</td>
                    <td class="col-right">
                      <button class="btn btn-subtle btn-sm btn-reg-restore" data-file="${esc(b.filename)}">Geri yükle</button>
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
      title: 'Kayıt defteri temizliğini onayla',
      confirmLabel: 'Yedekle ve temizle',
      html: `<p>Seçili <strong>${ids.length}</strong> kayıt defteri girdisi silinmeden önce otomatik <span class="mono">.reg</span> yedeği oluşturulacaktır.</p>`,
    });
    if (!ok) return;
    try {
      const res = await api('POST', '/api/registry/clean', { ids });
      toast(`${res.removedCount} girdi temizlendi. Yedek: ${res.backupFile}`, 'safe');
      if (res.skippedCount > 0) {
        toast(`${res.skippedCount} girdi yönetici izni eksikliği nedeniyle atlandı.`, 'warn');
      }
      const data = await api('POST', '/api/registry/scan', {});
      state.regIssues = data.issues || [];
      selectedRegIds.clear();
      await renderRegistryView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  const openDirBtn = document.getElementById('btnOpenBackupDir');
  if (openDirBtn && backupsDir) {
    openDirBtn.addEventListener('click', () => api('POST', '/api/open-explorer', { path: backupsDir }).catch(() => {}));
  }

  container.querySelectorAll('.btn-reg-restore').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const fn = btn.dataset.file;
      const ok = await confirmModal({
        title: 'Yedeği geri yükle',
        confirmLabel: 'Geri yükle',
        html: `<p><span class="mono">${esc(fn)}</span> dosyası Windows Kayıt Defteri'ne yeniden aktarılacak.</p>`,
      });
      if (!ok) return;
      try {
        await api('POST', '/api/registry/restore', { filename: fn });
        toast('Kayıt defteri yedeği başarıyla geri yüklendi.', 'safe');
      } catch (err) {
        toast(err.message, 'danger');
      }
    });
  });
}
