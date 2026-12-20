import { esc, confirmModal, toast } from '../utils.js';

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
            <h3 class="panel-title">Güvenli Dosya Parçalayıcı (Shredder)</h3>
            <p class="muted" style="margin:4px 0 0;font-size:12.5px">
              Dosyaları silmeden önce rastgele/sıfır baytlarla üzerine yazar. Not: Modern SSD disklerde aşınma dengeleme (wear-leveling) ve TRIM nedeniyle fiziksel blok düzeyinde tam silme garanti edilemez.
            </p>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnShredAddFiles">Dosya seç...</button>
            <button class="btn btn-subtle btn-sm" id="btnShredAddFolder">Klasör seç...</button>
            <button class="btn btn-ghost btn-sm" id="btnShredClear">Listeyi temizle</button>
          </div>
          <div class="log-box" style="max-height:110px">
            ${shredTargets.length ? shredTargets.map((p) => esc(p)).join('\n') : 'Henüz dosya veya klasör seçilmedi.'}
          </div>
          <div class="row-between">
            <label>Geçiş sayısı:
              <select id="selShredPasses" class="select">
                <option value="1">1 geçiş (Hızlı rastgele)</option>
                <option value="3">3 geçiş (DoD tarzı)</option>
              </select>
            </label>
            <button class="btn btn-danger" id="btnRunShred" ${shredTargets.length === 0 ? 'disabled' : ''}>Kalıcı olarak parçala</button>
          </div>
        </section>

        <section class="panel panel-pad stack" style="gap:12px">
          <div>
            <h3 class="panel-title">Windows Bakım ve Geri Yükleme</h3>
            <p class="muted" style="margin:4px 0 0;font-size:12.5px">Resmi Windows bakım araçlarını çalıştırın veya Sistem Geri Yükleme Noktası oluşturun.</p>
          </div>
          <div class="row-gap">
            <button class="btn btn-subtle btn-sm" id="btnFlushDNS">DNS önbelleğini temizle</button>
            <button class="btn btn-subtle btn-sm" id="btnRunDISM" ${!state.status.isAdmin ? 'title="Yönetici izni gerekir"' : ''}>DISM WinSxS temizliği</button>
            <button class="btn btn-subtle btn-sm" id="btnRunSFC" ${!state.status.isAdmin ? 'title="Yönetici izni gerekir"' : ''}>SFC dosya doğrulama</button>
          </div>
          <div class="row-between">
            <button class="btn btn-subtle btn-sm" id="btnLoadRP">Geri yükleme noktalarını listele</button>
            <button class="btn btn-primary btn-sm" id="btnCreateRP">Yeni geri yükleme noktası oluştur</button>
          </div>
          ${restorePoints ? `
            <div class="table-wrap" style="max-height:130px;overflow-y:auto">
              ${restorePoints.length === 0 ? `<span class="muted">Kayıtlı geri yükleme noktası bulunamadı.</span>` : `
                <table class="data-table">
                  <thead><tr><th>Açıklama</th><th>Tarih</th></tr></thead>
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
            <h3 class="panel-title">Boş Klasörler ve Kırık Kısayollar</h3>
            <div class="row-gap">
              <button class="btn btn-subtle btn-sm" id="btnScanEmpty">Boş klasör tara...</button>
              <button class="btn btn-subtle btn-sm" id="btnScanBroken">Kırık kısayol tara</button>
            </div>
          </div>
          ${emptyDirs ? `
            <div>
              <div class="row-between" style="margin-bottom:6px">
                <strong>${emptyDirs.length} boş klasör</strong>
                ${emptyDirs.length ? `<button class="btn btn-danger btn-sm" id="btnDelEmpty">Tümünü sil</button>` : ''}
              </div>
              <div class="log-box" style="max-height:120px">${emptyDirs.length ? emptyDirs.map(esc).join('\n') : 'Boş klasör yok.'}</div>
            </div>
          ` : ''}
          ${brokenShortcuts ? `
            <div>
              <div class="row-between" style="margin-bottom:6px">
                <strong>${brokenShortcuts.length} kırık kısayol (.lnk)</strong>
                ${brokenShortcuts.length ? `<button class="btn btn-danger btn-sm" id="btnDelBroken">Kısayolları sil</button>` : ''}
              </div>
              <div class="log-box" style="max-height:120px">${brokenShortcuts.length ? brokenShortcuts.map((s) => `${esc(s.path)} -> ${esc(s.target)}`).join('\n') : 'Kırık kısayol yok.'}</div>
            </div>
          ` : ''}
        </section>

        <section class="panel panel-pad stack" style="gap:10px">
          <div class="row-between">
            <h3 class="panel-title">Donanım Özeti ve Bulut Klasörleri</h3>
            <button class="btn btn-subtle btn-sm" id="btnLoadSysInfo">Donanımı oku</button>
          </div>
          ${sysInfo ? `
            <div class="stack" style="gap:4px;font-size:12.5px">
              <div><strong>İşletim Sistemi:</strong> ${esc(sysInfo.osCaption)} (${esc(sysInfo.osVersion)})</div>
              <div><strong>İşlemci:</strong> ${esc(sysInfo.cpu)} (${sysInfo.cores} mantıksal çekirdek)</div>
              <div><strong>Ekran Kartı:</strong> ${esc(sysInfo.gpu)}</div>
              <div><strong>Anakart / RAM:</strong> ${esc(sysInfo.motherboard)} · ${esc(sysInfo.ramTotalGB)}</div>
              <div><strong>Çalışma Süresi:</strong> ${esc(sysInfo.uptime)}</div>
              ${(sysInfo.disks || []).map((d) => `<div class="muted">Disk: ${esc(d.friendlyName)} (${esc(d.mediaType)}, ${esc(d.sizeGB)}) — Sağlık: ${esc(d.healthStatus)}</div>`).join('')}
            </div>
          ` : `<div class="muted">CPU, GPU, anakart ve disk sağlık durumu için "Donanımı oku" düğmesine basın.</div>`}
          ${cloudDrives.length ? `
            <div style="border-top:1px solid var(--border-subtle);padding-top:8px">
              <strong style="font-size:12.5px">Algılanan bulut sürücüleri</strong>
              ${cloudDrives.map((c) => `<div class="muted" style="font-size:12px;margin-top:3px"><strong>${esc(c.provider)}:</strong> <span class="mono">${esc(c.path)}</span></div>`).join('')}
            </div>
          ` : ''}
        </section>
      </div>

      <section class="panel panel-pad">
        <div class="row-between" style="margin-bottom:8px">
          <strong>Bakım komut çıktısı</strong>
        </div>
        <div class="log-box" id="liveLogBox">${esc(state.logs.join('\n') || 'Henüz komut çalıştırılmadı.')}</div>
      </section>
    </div>
  `;

  document.getElementById('btnShredAddFiles').addEventListener('click', async () => {
    const res = await api('POST', '/api/pick-files', { title: 'Kalıcı olarak parçalanacak dosyaları seçin' }).catch(() => ({}));
    if (res.files?.length) {
      shredTargets = [...new Set([...shredTargets, ...res.files])];
      renderToolsView(container, ctx);
    }
  });

  document.getElementById('btnShredAddFolder').addEventListener('click', async () => {
    const res = await api('POST', '/api/pick-folder', { title: 'İçeriği parçalanacak klasörü seçin' }).catch(() => ({}));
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
      title: 'Kalıcı parçalama onayı',
      confirmLabel: 'Kalıcı olarak parçala',
      danger: true,
      html: `<p><strong>${shredTargets.length}</strong> seçili öğe ${passes} geçiş ile üzerine yazılarak kalıcı olarak silinecek. Bu işlem geri alınamaz.</p>`,
    });
    if (!ok) return;
    try {
      const res = await api('POST', '/api/tools/shred', { paths: shredTargets, passes });
      toast(`${res.filesRemoved} dosya kalıcı olarak parçalandı.`, 'safe');
      shredTargets = [];
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'danger');
    }
  });

  const runMaint = async (action, label) => {
    setProgress('maintenance', 20, `${label} çalışıyor...`);
    try {
      await api('POST', '/api/tools/maintenance', { action });
      setProgress(null, 100, '');
      toast(`${label} tamamlandı.`, 'safe');
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'warn');
    }
  };
  document.getElementById('btnFlushDNS').addEventListener('click', () => runMaint('flushdns', 'DNS önbelleği temizliği'));
  document.getElementById('btnRunDISM').addEventListener('click', () => runMaint('dism', 'DISM bileşen temizliği'));
  document.getElementById('btnRunSFC').addEventListener('click', () => runMaint('sfc', 'SFC doğrulaması'));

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
      toast('Sistem Geri Yükleme Noktası oluşturuldu.', 'safe');
      const data = await api('GET', '/api/tools/restore-points');
      restorePoints = data.points || [];
      renderToolsView(container, ctx);
    } catch (err) {
      toast(err.message, 'warn');
    }
  });

  document.getElementById('btnScanEmpty').addEventListener('click', async () => {
    const p = await api('POST', '/api/pick-folder', { title: 'Boş klasör taranacak klasörü seçin' }).catch(() => ({}));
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
    toast(`${emptyDirs.length} boş klasör Geri Dönüşüm Kutusu'na taşındı.`, 'safe');
    emptyDirs = [];
    renderToolsView(container, ctx);
  });

  document.getElementById('btnDelBroken')?.addEventListener('click', async () => {
    if (!brokenShortcuts?.length) return;
    await api('POST', '/api/disk/delete', { paths: brokenShortcuts.map((s) => s.path), mode: 'recycle' });
    toast(`${brokenShortcuts.length} kırık kısayol Geri Dönüşüm Kutusu'na taşındı.`, 'safe');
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
