import { esc, formatBytes, openDrawer, confirmModal, toast } from '../utils.js';

let softTab = 'updates';
let appFilter = '';
let selectedUpdateIds = new Set();

export async function renderSoftwareView(container, ctx) {
  const { state, api, setProgress } = ctx;

  if (softTab === 'installed' && !state.installedApps) {
    try {
      const data = await api('GET', '/api/software/installed');
      state.installedApps = data.apps || [];
    } catch (err) {
      toast(err.message, 'warn');
    }
  }

  container.innerHTML = `
    <div class="stack">
      <div class="panel">
        <div class="tabs" id="softTabs">
          <button class="tab-btn ${softTab === 'updates' ? 'active' : ''}" data-tab="updates">Uygulama Güncelleyici (Winget)</button>
          <button class="tab-btn ${softTab === 'installed' ? 'active' : ''}" data-tab="installed">Uygulamalar ve Derin Artık Tarama</button>
          <button class="tab-btn ${softTab === 'drivers' ? 'active' : ''}" data-tab="drivers">Sürücü Envanteri</button>
        </div>

        <div id="softTabBody">
          ${softTab === 'updates' ? renderUpdatesTab(state.softUpdates, state.config) : ''}
          ${softTab === 'installed' ? renderInstalledTab(state.installedApps || []) : ''}
          ${softTab === 'drivers' ? renderDriversTab(state.drivers) : ''}
        </div>
      </div>

      <div class="panel panel-pad">
        <div class="row-between" style="margin-bottom:8px">
          <strong>Canlı konsol günlüğü</strong>
          <button class="btn btn-ghost btn-sm" id="btnClearSoftLog">Temizle</button>
        </div>
        <div class="log-box" id="liveLogBox">${esc(state.logs.join('\n') || 'Winget veya bakım komutlarının çıktıları burada canlı görünür.')}</div>
      </div>
    </div>
  `;

  document.getElementById('softTabs').addEventListener('click', (e) => {
    const btn = e.target.closest('.tab-btn');
    if (btn) {
      softTab = btn.dataset.tab;
      renderSoftwareView(container, ctx);
    }
  });

  document.getElementById('btnClearSoftLog').addEventListener('click', () => {
    state.logs = [];
    document.getElementById('liveLogBox').textContent = '';
  });

  if (softTab === 'updates') {
    const ignored = new Set((state.config?.ignoredWingetIds || []).map((s) => s.toLowerCase()));

    document.getElementById('btnCheckUpdates').addEventListener('click', async () => {
      setProgress('software', 20, 'Winget paket güncellemeleri denetleniyor...');
      try {
        const res = await api('GET', '/api/software/updates');
        state.softUpdates = res.updates || [];
        selectedUpdateIds = new Set(
          state.softUpdates.filter((u) => !ignored.has(u.id.toLowerCase())).map((u) => u.id),
        );
        setProgress(null, 100, '');
        renderSoftwareView(container, ctx);
      } catch (err) {
        setProgress(null, 100, '');
        toast(err.message, 'danger');
      }
    });

    container.querySelectorAll('.upd-chk').forEach((chk) => {
      chk.addEventListener('change', () => {
        if (chk.checked) selectedUpdateIds.add(chk.dataset.id);
        else selectedUpdateIds.delete(chk.dataset.id);
        renderSoftwareView(container, ctx);
      });
    });

    document.getElementById('btnUpdSelectAll')?.addEventListener('click', () => {
      selectedUpdateIds = new Set(
        (state.softUpdates || []).filter((u) => !ignored.has(u.id.toLowerCase())).map((u) => u.id),
      );
      renderSoftwareView(container, ctx);
    });

    document.getElementById('btnUpdateBatch')?.addEventListener('click', async () => {
      const ids = [...selectedUpdateIds];
      if (!ids.length) return;
      const ok = await confirmModal({
        title: 'Toplu güncelleme onayı',
        confirmLabel: 'Güncellemeyi başlat',
        html: `<p><strong>${ids.length}</strong> uygulama resmi <span class="mono">winget</span> üzerinden sırayla güncellenecek.</p>`,
      });
      if (!ok) return;
      setProgress('software', 5, 'Toplu güncelleme başlatılıyor...');
      try {
        const res = await api('POST', '/api/software/update-batch', { ids });
        setProgress(null, 100, '');
        const doneSet = new Set((res.updated || []).map((s) => s.toLowerCase()));
        state.softUpdates = (state.softUpdates || []).filter((u) => !doneSet.has(u.id.toLowerCase()));
        selectedUpdateIds.clear();
        const failCount = Object.keys(res.failed || {}).length;
        toast(`${(res.updated || []).length} uygulama güncellendi${failCount ? `, ${failCount} başarısız` : ''}.`, failCount ? 'warn' : 'safe');
        renderSoftwareView(container, ctx);
      } catch (err) {
        setProgress(null, 100, '');
        toast(err.message, 'danger');
      }
    });

    container.querySelectorAll('.btn-upd-ignore').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const id = btn.dataset.id;
        const doIgnore = btn.dataset.ignore === 'true';
        try {
          const res = await api('POST', '/api/software/ignore', { id, ignore: doIgnore });
          if (state.config) state.config.ignoredWingetIds = res.ignoredWingetIds || [];
          if (doIgnore) selectedUpdateIds.delete(id);
          toast(doIgnore ? `${id} yoksayma listesine eklendi.` : `${id} tekrar takip ediliyor.`, 'info');
          renderSoftwareView(container, ctx);
        } catch (err) {
          toast(err.message, 'danger');
        }
      });
    });

    container.querySelectorAll('.btn-update-one').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const id = btn.dataset.id;
        btn.disabled = true;
        btn.textContent = 'Güncelleniyor...';
        try {
          await api('POST', '/api/software/update', { id });
          toast(`${id} güncellendi.`, 'safe');
          state.softUpdates = (state.softUpdates || []).filter((u) => u.id !== id);
          selectedUpdateIds.delete(id);
          renderSoftwareView(container, ctx);
        } catch (err) {
          btn.disabled = false;
          btn.textContent = 'Güncelle';
          toast(err.message, 'danger');
        }
      });
    });
  } else if (softTab === 'installed') {
    const searchInput = document.getElementById('inpAppSearch');
    if (searchInput) {
      searchInput.value = appFilter;
      searchInput.addEventListener('input', () => {
        appFilter = searchInput.value;
        renderSoftwareView(container, ctx);
        document.getElementById('inpAppSearch')?.focus();
      });
    }

    container.querySelectorAll('.btn-leftover').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const name = btn.dataset.name;
        const pub = btn.dataset.pub;
        try {
          const data = await api('POST', '/api/software/leftovers', { name, publisher: pub });
          const folders = data.folders || data.leftovers || [];
          const shortcuts = data.shortcuts || [];
          const regKeys = data.registryKeys || [];
          const total = folders.length + shortcuts.length + regKeys.length;

          const bodyHTML = total === 0
            ? `<p class="muted">Eşleşen artık klasör, kısayol veya HKCU kayıt defteri anahtarı bulunamadı.</p>`
            : `
              <div class="stack" style="gap:14px">
                <div>
                  <h4 style="margin:0 0 6px">Aday klasörler (${folders.length})</h4>
                  ${folders.length === 0 ? `<div class="muted">Yok</div>` : `
                    <table class="data-table"><tbody>
                      ${folders.map((f) => `<tr><td class="mono">${esc(f.path)}</td><td class="col-right num">${formatBytes(f.size)}</td><td class="col-right"><button class="btn btn-danger btn-sm btn-del-leftover" data-path="${esc(f.path)}">Sil</button></td></tr>`).join('')}
                    </tbody></table>
                  `}
                </div>
                <div>
                  <h4 style="margin:0 0 6px">Eşleşen kısayollar (${shortcuts.length})</h4>
                  ${shortcuts.length === 0 ? `<div class="muted">Yok</div>` : `
                    <table class="data-table"><tbody>
                      ${shortcuts.map((s) => `<tr><td class="mono">${esc(s)}</td><td class="col-right"><button class="btn btn-danger btn-sm btn-del-leftover" data-path="${esc(s)}">Sil</button></td></tr>`).join('')}
                    </tbody></table>
                  `}
                </div>
                <div>
                  <h4 style="margin:0 0 6px">İlgili kayıt defteri anahtarları (${regKeys.length})</h4>
                  ${regKeys.length === 0 ? `<div class="muted">Yok</div>` : `
                    <div class="log-box">${regKeys.map(esc).join('\n')}</div>
                  `}
                </div>
              </div>
            `;
          openDrawer(`${name} derin artık analizi`, `${total} aday öğe`, bodyHTML);
          document.querySelectorAll('.btn-del-leftover').forEach((db) => {
            db.addEventListener('click', async () => {
              const p = db.dataset.path;
              const ok = await confirmModal({
                title: 'Artık öğeyi sil',
                confirmLabel: 'Geri Dönüşüm Kutusuna Taşı',
                html: `<p class="mono">${esc(p)}</p>`,
              });
              if (!ok) return;
              const res = await api('POST', '/api/disk/delete', { paths: [p], mode: 'recycle' });
              if (res.filesRemoved > 0) {
                toast('Öğe Geri Dönüşüm Kutusu\'na taşındı.', 'safe');
                db.closest('tr')?.remove();
              }
            });
          });
        } catch (err) {
          toast(err.message, 'danger');
        }
      });
    });

    container.querySelectorAll('.btn-uninstall-app').forEach((btn) => {
      btn.addEventListener('click', async () => {
        try {
          await api('POST', '/api/software/uninstall', { id: btn.dataset.id, quiet: btn.dataset.quiet === 'true' });
          toast(btn.dataset.quiet === 'true' ? 'Sessiz kaldırma başlatıldı.' : 'Resmi kaldırma sihirbazı başlatıldı.', 'info');
        } catch (err) {
          toast(err.message, 'danger');
        }
      });
    });
  } else if (softTab === 'drivers') {
    document.getElementById('btnLoadDrivers').addEventListener('click', async () => {
      setProgress('software', 20, 'Kurulu donanım sürücüleri listeleniyor...');
      try {
        const res = await api('GET', '/api/software/drivers');
        state.drivers = res.drivers || [];
        setProgress(null, 100, '');
        renderSoftwareView(container, ctx);
      } catch (err) {
        setProgress(null, 100, '');
        toast(err.message, 'danger');
      }
    });

    document.getElementById('btnCheckWUDrivers').addEventListener('click', async () => {
      toast('Windows Update sürücü araması başlatıldı (30-60 sn sürebilir)...', 'info');
      try {
        const res = await api('POST', '/api/software/drivers/check-wu', {});
        const ups = res.updates || [];
        toast(ups.length === 0
          ? 'Windows Update üzerinden bekleyen sürücü güncellemesi bulunamadı.'
          : `${ups.length} sürücü güncellemesi bulundu. Yüklemek için Windows Update'i açabilirsiniz.`,
        ups.length === 0 ? 'safe' : 'warn');
      } catch (err) {
        toast(err.message, 'warn');
      }
    });

    document.getElementById('btnOpenWinUpdate').addEventListener('click', () => {
      api('POST', '/api/open-url', { uri: 'ms-settings:windowsupdate' }).catch(() => {});
    });
  }
}

function renderUpdatesTab(updates, cfg) {
  const ignored = new Set((cfg?.ignoredWingetIds || []).map((s) => s.toLowerCase()));
  return `
    <div class="panel-pad row-between" style="border-bottom:1px solid var(--border-subtle)">
      <span class="muted">Resmi Microsoft <span class="mono">winget</span> paket yöneticisi üzerinden tekli veya toplu güncelleme (UniGetUI tekniği).</span>
      <div class="row-gap">
        ${updates?.length ? `
          <button class="btn btn-subtle btn-sm" id="btnUpdSelectAll">Tümünü seç</button>
          <button class="btn btn-primary btn-sm" id="btnUpdateBatch" ${selectedUpdateIds.size === 0 ? 'disabled' : ''}>Seçilenleri toplu güncelle (${selectedUpdateIds.size})</button>
        ` : ''}
        <button class="btn ${updates?.length ? 'btn-subtle' : 'btn-primary'} btn-sm" id="btnCheckUpdates">${updates ? 'Yeniden denetle' : 'Güncellemeleri denetle'}</button>
      </div>
    </div>
    <div class="table-wrap">
      ${!updates ? `
        <div class="panel-pad muted">Bekleyen uygulama güncellemelerini görmek için "Güncellemeleri denetle" düğmesine tıklayın.</div>
      ` : updates.length === 0 ? `
        <div class="panel-pad muted">Winget deposundaki tüm uygulamalarınız güncel görünüyor.</div>
      ` : `
        <table class="data-table">
          <thead><tr><th class="col-check"></th><th>Uygulama</th><th>Paket Kimliği</th><th>Kurulu</th><th>Yeni Sürüm</th><th class="col-right">İşlem</th></tr></thead>
          <tbody>
            ${updates.map((u) => {
              const isIgn = ignored.has(u.id.toLowerCase());
              return `
                <tr style="${isIgn ? 'opacity:0.55' : ''}">
                  <td><input type="checkbox" class="upd-chk" data-id="${esc(u.id)}" ${selectedUpdateIds.has(u.id) ? 'checked' : ''} ${isIgn ? 'disabled' : ''} /></td>
                  <td><strong>${esc(u.name)}</strong> ${isIgn ? `<span class="pill pill-muted" style="margin-left:6px">Yoksayıldı</span>` : ''}</td>
                  <td class="mono muted">${esc(u.id)}</td>
                  <td class="num muted">${esc(u.version)}</td>
                  <td><span class="pill pill-safe num">${esc(u.available)}</span></td>
                  <td class="col-right" style="white-space:nowrap">
                    <button class="btn btn-ghost btn-sm btn-upd-ignore" data-id="${esc(u.id)}" data-ignore="${!isIgn}">${isIgn ? 'Takip et' : 'Yoksay'}</button>
                    <button class="btn btn-subtle btn-sm btn-update-one" data-id="${esc(u.id)}">Güncelle</button>
                  </td>
                </tr>
              `;
            }).join('')}
          </tbody>
        </table>
      `}
    </div>
  `;
}

function renderInstalledTab(apps) {
  const q = appFilter.trim().toLowerCase();
  const filtered = q ? apps.filter((a) => a.name.toLowerCase().includes(q) || (a.publisher || '').toLowerCase().includes(q)) : apps;
  return `
    <div class="panel-pad row-between" style="border-bottom:1px solid var(--border-subtle)">
      <input id="inpAppSearch" class="input" placeholder="Uygulama veya yayıncı ara..." style="width:280px" />
      <span class="muted num">${filtered.length} uygulama listeleniyor</span>
    </div>
    <div class="table-wrap">
      <table class="data-table">
        <thead><tr><th>Uygulama</th><th>Yayıncı</th><th>Sürüm</th><th class="col-right">Boyut</th><th class="col-right">İşlemler</th></tr></thead>
        <tbody>
          ${filtered.slice(0, 150).map((a) => `
            <tr>
              <td><strong>${esc(a.name)}</strong></td>
              <td class="muted">${esc(a.publisher || '—')}</td>
              <td class="num muted">${esc(a.version || '—')}</td>
              <td class="col-right num">${a.estimatedBytes ? formatBytes(a.estimatedBytes) : '—'}</td>
              <td class="col-right" style="white-space:nowrap">
                <button class="btn btn-ghost btn-sm btn-leftover" data-name="${esc(a.name)}" data-pub="${esc(a.publisher || '')}">Artıkları tara</button>
                ${a.quietAvailable ? `<button class="btn btn-ghost btn-sm btn-uninstall-app" data-id="${esc(a.id)}" data-quiet="true">Sessiz kaldır</button>` : ''}
                <button class="btn btn-subtle btn-sm btn-uninstall-app" data-id="${esc(a.id)}" data-quiet="false">Kaldır</button>
              </td>
            </tr>
          `).join('')}
        </tbody>
      </table>
    </div>
  `;
}

function renderDriversTab(drivers) {
  return `
    <div class="panel-pad row-between" style="border-bottom:1px solid var(--border-subtle)">
      <span class="muted">Güvenlik ilkesi gereği üçüncü parti sürücü indirilmez; sürücü güncellemeleri resmi Windows Update üzerinden kontrol edilir.</span>
      <div class="row-gap">
        <button class="btn btn-subtle btn-sm" id="btnCheckWUDrivers">Windows Update sürücü ara</button>
        <button class="btn btn-subtle btn-sm" id="btnOpenWinUpdate">Windows Update'i aç</button>
        <button class="btn btn-primary btn-sm" id="btnLoadDrivers">${drivers ? 'Yenile' : 'Sürücüleri listele'}</button>
      </div>
    </div>
    <div class="table-wrap">
      ${!drivers ? `
        <div class="panel-pad muted">Donanım sürücü envanterini görüntülemek için "Sürücüleri listele" düğmesine tıklayın.</div>
      ` : `
        <table class="data-table">
          <thead><tr><th>Aygıt</th><th>Sınıf</th><th>Sağlayıcı</th><th>Sürüm</th><th>Tarih</th></tr></thead>
          <tbody>
            ${drivers.map((d) => `
              <tr>
                <td><strong>${esc(d.deviceName)}</strong></td>
                <td><span class="pill pill-muted">${esc(d.class)}</span></td>
                <td class="muted">${esc(d.provider)}</td>
                <td class="mono muted">${esc(d.version)}</td>
                <td>${esc(d.date || '—')} ${d.isOld ? `<span class="pill pill-warn" style="margin-left:6px">2+ yıl eski</span>` : ''}</td>
              </tr>
            `).join('')}
          </tbody>
        </table>
      `}
    </div>
  `;
}
