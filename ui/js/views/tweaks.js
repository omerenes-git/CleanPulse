import { esc, confirmModal, toast } from '../utils.js';

let appxList = null;

export async function renderTweaksView(container, ctx) {
  const { state, api } = ctx;

  let tweaks = [];
  try {
    const data = await api('GET', '/api/tweaks');
    tweaks = data.tweaks || [];
  } catch (err) {
    toast(err.message, 'danger');
  }

  container.innerHTML = `
    <div class="stack">
      <div class="banner banner-info">
        <div>
          <strong>Geri alınabilir Windows 11 ayarları</strong>
          <div class="muted">Her ayar doğrudan Windows Kayıt Defteri'ndeki mevcut durumunu okur ve tek tıkla varsayılan değerine geri döndürülebilir.</div>
        </div>
        <button class="btn btn-subtle btn-sm" id="btnRefreshTweaks">Durumu yenile</button>
      </div>

      <section class="panel">
        <div class="panel-header">
          <h3 class="panel-title">Gizlilik, öneriler ve performans ayarları (${tweaks.length})</h3>
          <span class="muted" style="font-size:12px">Açık konum: gizlilik/performans iyileştirmesi uygulanmış</span>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead><tr><th>Ayar</th><th>Kategori</th><th>Risk</th><th>Kayıt yolu</th><th class="col-right">Durum</th></tr></thead>
            <tbody>
              ${tweaks.map((t) => `
                <tr>
                  <td>
                    <strong>${esc(t.name)}</strong>
                    <div class="muted" style="font-size:12px;margin-top:2px">${esc(t.description)}</div>
                    <div class="muted" style="font-size:11.5px;margin-top:1px">${esc(t.defaultNote)}</div>
                  </td>
                  <td><span class="pill pill-muted">${esc(t.category)}</span></td>
                  <td>
                    ${t.risk === 'caution' ? `<span class="pill pill-warn">Dikkat</span>` : `<span class="pill pill-safe">Güvenli</span>`}
                    ${t.requiresAdmin ? `<span class="pill pill-muted" style="margin-left:4px">Yönetici</span>` : ''}
                  </td>
                  <td class="mono muted" style="max-width:260px">${esc(t.registryPath)}</td>
                  <td class="col-right">
                    <label class="switch" title="${t.requiresAdmin ? 'Yönetici izni gerekir' : 'Uygula / Geri al'}">
                      <input type="checkbox" class="tweak-toggle" data-id="${esc(t.id)}" ${t.applied ? 'checked' : ''} ${t.requiresAdmin ? 'disabled' : ''} />
                      <span class="slider"></span>
                    </label>
                  </td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        </div>
      </section>

      <section class="panel">
        <div class="panel-header">
          <div>
            <h3 class="panel-title">İsteğe bağlı Microsoft Store uygulamaları</h3>
            <span class="muted" style="font-size:12px">Yalnızca güvenli listedeki isteğe bağlı uygulamalar listelenir; Microsoft Store, Winget, Güvenlik, Fotoğraflar ve Terminal asla listelenmez.</span>
          </div>
          <button class="btn btn-primary btn-sm" id="btnScanAppx">${appxList ? 'Yeniden tara' : 'Uygulamaları listele'}</button>
        </div>
        <div class="table-wrap">
          ${!appxList ? `
            <div class="panel-pad muted">Kaldırılabilecek ön yüklü Microsoft Store uygulamalarını görmek için "Uygulamaları listele" düğmesine basın.</div>
          ` : appxList.length === 0 ? `
            <div class="panel-pad muted">Kaldırılabilir isteğe bağlı Store uygulaması bulunamadı.</div>
          ` : `
            <table class="data-table">
              <thead><tr><th>Uygulama</th><th>Paket adı</th><th>Sürüm</th><th class="col-right">İşlem</th></tr></thead>
              <tbody>
                ${appxList.map((a) => `
                  <tr>
                    <td><strong>${esc(a.label || a.name)}</strong></td>
                    <td class="mono muted">${esc(a.name)}</td>
                    <td class="num muted">${esc(a.version)}</td>
                    <td class="col-right">
                      <button class="btn btn-danger btn-sm btn-rem-appx" data-name="${esc(a.name)}" data-full="${esc(a.packageFullName)}" data-label="${esc(a.label || a.name)}">Kaldır</button>
                    </td>
                  </tr>
                `).join('')}
              </tbody>
            </table>
          `}
        </div>
      </section>
    </div>
  `;

  document.getElementById('btnRefreshTweaks').addEventListener('click', () => renderTweaksView(container, ctx));

  container.querySelectorAll('.tweak-toggle').forEach((chk) => {
    chk.addEventListener('change', async () => {
      try {
        await api('POST', '/api/tweaks/apply', { id: chk.dataset.id, enable: chk.checked });
        toast(chk.checked ? 'Ayar uygulandı.' : 'Ayar varsayılan değerine döndürüldü.', 'safe');
      } catch (err) {
        chk.checked = !chk.checked;
        toast(err.message, 'warn');
      }
    });
  });

  document.getElementById('btnScanAppx').addEventListener('click', async () => {
    const btn = document.getElementById('btnScanAppx');
    btn.disabled = true;
    btn.textContent = 'Taranıyor...';
    try {
      const res = await api('GET', '/api/tweaks/appx');
      appxList = res.apps || [];
      renderTweaksView(container, ctx);
    } catch (err) {
      btn.disabled = false;
      btn.textContent = 'Yeniden tara';
      toast(err.message, 'danger');
    }
  });

  container.querySelectorAll('.btn-rem-appx').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const name = btn.dataset.name;
      const full = btn.dataset.full;
      const label = btn.dataset.label;
      const ok = await confirmModal({
        title: 'Store uygulamasını kaldır',
        confirmLabel: 'Kaldır',
        danger: true,
        html: `<p><strong>${esc(label)}</strong> (${esc(name)}) mevcut kullanıcı için kaldırılacak. İsterseniz daha sonra Microsoft Store üzerinden ücretsiz yeniden yükleyebilirsiniz.</p>`,
      });
      if (!ok) return;
      try {
        await api('POST', '/api/tweaks/appx/remove', { packageFullName: full, name });
        toast(`${label} kaldırıldı.`, 'safe');
        appxList = (appxList || []).filter((x) => x.packageFullName !== full);
        renderTweaksView(container, ctx);
      } catch (err) {
        toast(err.message, 'danger');
      }
    });
  });
}
