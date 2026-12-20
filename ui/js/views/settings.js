import { esc, formatBytes, formatDate, toast } from '../utils.js';

export async function renderSettingsView(container, ctx) {
  const { state, api, applyTheme, appToken } = ctx;
  const cfg = await api('GET', '/api/config');
  state.config = cfg;

  const hData = await api('GET', '/api/history');
  const history = hData.entries || [];

  container.innerHTML = `
    <div class="stack">
      <div class="grid-2">
        <section class="panel panel-pad stack" style="gap:12px">
          <h3 class="panel-title">Genel ve Güvenlik Ayarları</h3>
          <label class="row-between">
            <span>Arayüz teması</span>
            <select id="setTheme" class="select">
              <option value="dark" ${cfg.theme === 'dark' ? 'selected' : ''}>Koyu (Dark)</option>
              <option value="light" ${cfg.theme === 'light' ? 'selected' : ''}>Açık (Light)</option>
            </select>
          </label>
          <label class="row-between">
            <span>Varsayılan silme yöntemi</span>
            <select id="setDeleteMode" class="select">
              <option value="recycle" ${cfg.deleteMode === 'recycle' ? 'selected' : ''}>Geri Dönüşüm Kutusu (Önerilen)</option>
              <option value="permanent" ${cfg.deleteMode === 'permanent' ? 'selected' : ''}>Doğrudan kalıcı silme</option>
              <option value="shred" ${cfg.deleteMode === 'shred' ? 'selected' : ''}>Güvenli parçalama (üzerine yazma)</option>
            </select>
          </label>
          <label class="row-between">
            <span>Parçalama geçiş sayısı</span>
            <select id="setShredPasses" class="select">
              <option value="1" ${cfg.shredPasses === 1 ? 'selected' : ''}>1 geçiş</option>
              <option value="3" ${cfg.shredPasses === 3 ? 'selected' : ''}>3 geçiş</option>
            </select>
          </label>
          <label class="row-between">
            <span>Son 24 saatte değişen geçici dosyaları koru</span>
            <input type="checkbox" id="setRecent24" ${cfg.skipRecent24h ? 'checked' : ''} />
          </label>
          <label class="row-between">
            <span>Pencere kapatılınca sistem tepsisine küçült</span>
            <input type="checkbox" id="setMinTray" ${cfg.minimizeToTray ? 'checked' : ''} />
          </label>
          <div class="row-between" style="margin-top:4px">
            <span class="muted" style="font-size:12px">Yapılandırma: <span class="mono">${esc(state.status.dataDir || '%LOCALAPPDATA%\\CleanPulse')}</span></span>
            <button class="btn btn-primary" id="btnSaveSettings">Ayarları kaydet</button>
          </div>
        </section>

        <section class="panel panel-pad stack" style="gap:12px">
          <h3 class="panel-title">Hariç Tutulan Yollar (Koruma Listesi)</h3>
          <p class="muted" style="margin:0;font-size:12.5px">Buraya eklenen klasörler veya kalıplar (<span class="mono">*.db</span>) hiçbir tarama veya temizlikte dokunulmaz.</p>
          <div class="row-gap">
            <input id="inpExclusion" class="input" placeholder="Yol veya kalıp (örn. *.sqlite veya D:\\Projeler)" style="flex:1" />
            <button class="btn btn-subtle btn-sm" id="btnPickExcl">Klasör...</button>
            <button class="btn btn-primary btn-sm" id="btnAddExcl">Ekle</button>
          </div>
          <div class="table-wrap" style="max-height:170px;overflow-y:auto">
            ${(cfg.exclusions || []).length === 0 ? `<div class="muted">Hariç tutulan yol yok.</div>` : `
              <table class="data-table">
                <tbody>
                  ${cfg.exclusions.map((ex, i) => `
                    <tr>
                      <td class="mono">${esc(ex)}</td>
                      <td class="col-right"><button class="btn btn-ghost btn-sm btn-del-excl" data-idx="${i}">Kaldır</button></td>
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
            <h3 class="panel-title">Özel Temizlik Klasörleri</h3>
            <span class="muted" style="font-size:12.5px">Özel Temizlik ekranında görünecek kendi klasör ve uzantı kurallarınızı ekleyin.</span>
          </div>
          <div class="row-gap">
            <input id="inpCustomName" class="input" placeholder="Kural adı (örn. Render önbelleği)" style="width:235px" />
            <input id="inpCustomPattern" class="input" placeholder="Desen (* veya *.log)" value="*" style="width:120px" />
            <button class="btn btn-primary btn-sm" id="btnAddCustomPath">Klasör seç ve ekle</button>
          </div>
        </div>
        ${(cfg.customCleanPaths || []).length === 0 ? `<div class="muted">Tanımlı özel klasör yok.</div>` : `
          <table class="data-table">
            <thead><tr><th>Ad</th><th>Klasör</th><th>Desen</th><th class="col-right">İşlem</th></tr></thead>
            <tbody>
              ${cfg.customCleanPaths.map((cp, idx) => `
                <tr>
                  <td><strong>${esc(cp.name)}</strong></td>
                  <td class="mono">${esc(cp.path)}</td>
                  <td class="mono">${esc(cp.pattern)}</td>
                  <td class="col-right"><button class="btn btn-ghost btn-sm btn-del-custom" data-idx="${idx}">Sil</button></td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        `}
      </section>

      <section class="panel">
        <div class="panel-header">
          <div>
            <h3 class="panel-title">Temizlik ve Bakım Geçmişi (${history.length})</h3>
            <span class="muted" style="font-size:12px">Toplam kazanılan alan: <strong class="num">${formatBytes(hData.totalFreed || 0)}</strong></span>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnExportCSV">CSV dışa aktar</button>
            <button class="btn btn-ghost btn-sm" id="btnClearHistory">Geçmişi temizle</button>
          </div>
        </div>
        <div class="table-wrap">
          ${history.length === 0 ? `<div class="panel-pad muted">Kayıt bulunmuyor.</div>` : `
            <table class="data-table">
              <thead><tr><th>Tarih</th><th>Tür</th><th class="col-right">Dosya</th><th class="col-right">Kazanılan</th><th>Özet</th></tr></thead>
              <tbody>
                ${history.slice(0, 80).map((h) => `
                  <tr>
                    <td class="muted">${esc(formatDate(h.timestamp))}</td>
                    <td><span class="pill pill-muted">${esc(h.type)}</span></td>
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
    const next = {
      ...cfg,
      theme: document.getElementById('setTheme').value,
      deleteMode: document.getElementById('setDeleteMode').value,
      shredPasses: Number(document.getElementById('setShredPasses').value),
      skipRecent24h: document.getElementById('setRecent24').checked,
      minimizeToTray: document.getElementById('setMinTray').checked,
    };
    try {
      state.config = await api('PUT', '/api/config', next);
      applyTheme(state.config.theme);
      toast('Ayarlar kaydedildi.', 'safe');
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  document.getElementById('btnPickExcl').addEventListener('click', async () => {
    const r = await api('POST', '/api/pick-folder', { title: 'Hariç tutulacak klasörü seçin' }).catch(() => ({}));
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
    const r = await api('POST', '/api/pick-folder', { title: 'Özel temizlik klasörünü seçin' }).catch(() => ({}));
    if (!r.path) return;
    const name = document.getElementById('inpCustomName').value.trim() || r.path.split('\\').pop() || 'Özel Klasör';
    const pattern = document.getElementById('inpCustomPattern').value.trim() || '*';
    const nextList = [
      ...(cfg.customCleanPaths || []),
      { id: String(Date.now()), name, path: r.path, pattern, enabled: true },
    ];
    state.config = await api('PUT', '/api/config', { ...cfg, customCleanPaths: nextList });
    state.cleanerScan = null;
    toast('Özel temizlik klasörü eklendi.', 'safe');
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
    toast('Geçmiş temizlendi.', 'info');
    renderSettingsView(container, ctx);
  });

  document.getElementById('btnExportCSV').addEventListener('click', async () => {
    try {
      const resp = await fetch('/api/history/export', { headers: { 'X-App-Token': appToken } });
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'cleanpulse-gecmis.csv';
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });
}
