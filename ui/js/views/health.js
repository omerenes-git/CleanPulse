import { esc, formatBytes, formatDate, deleteModeLabel, confirmModal, toast } from '../utils.js';

function renderGaugeSVG(score) {
  const r = 74;
  const cx = 95;
  const cy = 92;
  // 220-degree arc from 160deg to 380deg
  const startAngle = (160 * Math.PI) / 180;
  const totalSweep = (220 * Math.PI) / 180;
  const endAngle = startAngle + totalSweep;
  const valAngle = startAngle + (totalSweep * Math.max(0, Math.min(100, score))) / 100;

  const pt = (ang) => [cx + r * Math.cos(ang), cy + r * Math.sin(ang)];
  const [sx, sy] = pt(startAngle);
  const [ex, ey] = pt(endAngle);
  const [vx, vy] = pt(valAngle);

  const trackD = `M ${sx.toFixed(1)} ${sy.toFixed(1)} A ${r} ${r} 0 1 1 ${ex.toFixed(1)} ${ey.toFixed(1)}`;
  const largeArc = valAngle - startAngle > Math.PI ? 1 : 0;
  const fillD = `M ${sx.toFixed(1)} ${sy.toFixed(1)} A ${r} ${r} 0 ${largeArc} 1 ${vx.toFixed(1)} ${vy.toFixed(1)}`;

  let color = 'var(--safe)';
  if (score < 60) color = 'var(--danger)';
  else if (score < 85) color = 'var(--warn)';

  return `
    <div class="score-gauge">
      <svg width="190" height="150" viewBox="0 0 190 150" aria-hidden="true">
        <path d="${trackD}" fill="none" stroke="var(--border)" stroke-width="11" stroke-linecap="round" />
        ${score > 0 ? `<path d="${fillD}" fill="none" stroke="${color}" stroke-width="11" stroke-linecap="round" />` : ''}
      </svg>
      <div class="score-center">
        <div class="score-value num" style="color:${score > 0 ? color : 'var(--text-muted)'}">${score > 0 ? score : '—'}</div>
        <div class="score-label">Sistem puanı</div>
      </div>
    </div>
  `;
}

export async function renderHealthView(container, ctx, options = {}) {
  const { state, api, navigate, refreshStatus, setProgress } = ctx;
  const hr = state.healthResult;
  const cfg = state.config || {};

  let history = [];
  let drives = (hr && hr.drives) || (state.telemetry && state.telemetry.drives) || [];
  try {
    const hData = await api('GET', '/api/history');
    history = (hData.entries || []).slice(0, 6);
    if (!drives.length) {
      const dData = await api('GET', '/api/disk/drives');
      drives = dData.drives || [];
    }
  } catch {
    // ignore
  }

  const score = hr ? hr.score : 0;
  const verdict = hr ? hr.verdict : 'Sisteminiz taranmaya hazır';
  const summary = hr
    ? hr.summary
    : 'Tek tıkla gereksiz dosyaları, tarayıcı önbelleklerini, başlangıç yükünü ve uygulama güncellemelerini kontrol edin.';

  container.innerHTML = `
    <div class="stack">
      ${!state.status.isAdmin ? `
        <div class="banner banner-info">
          <div>
            <strong>Standart kullanıcı modunda çalışıyor</strong>
            <div class="muted">Kullanıcı dosyaları ve tarayıcılar temizlenebilir; Windows Temp ve Teslim İyileştirme için yönetici izni gerekir.</div>
          </div>
          <button class="btn btn-sm" id="healthAdminBtn">Yönetici olarak başlat</button>
        </div>
      ` : ''}

      <section class="health-hero">
        ${renderGaugeSVG(score)}
        <div class="stack" style="gap:10px">
          <div>
            <h2 class="health-verdict">${esc(verdict)}</h2>
            <p class="muted" style="margin:0">${esc(summary)}</p>
          </div>
          <div class="row-gap">
            <button class="btn btn-primary" id="btnHealthScan">${hr ? 'Yeniden tara' : 'Taramayı başlat'}</button>
            <button class="btn btn-subtle" id="btnHealthFix" ${!hr || !hr.safeRuleIds || hr.safeRuleIds.length === 0 ? 'disabled' : ''}>
              Seçilenleri iyileştir ${hr && hr.safeJunkBytes ? `(${formatBytes(hr.safeJunkBytes)})` : ''}
            </button>
            <button class="btn btn-ghost" id="btnGoCleaner">Özel temizliği aç</button>
          </div>
          ${hr && hr.runningBrowsers && hr.runningBrowsers.length > 0 ? `
            <div class="muted" style="font-size:12px">
              Açık tarayıcılar algılandı (${esc(hr.runningBrowsers.join(', '))}). Kilitli önbellek dosyaları atlanabilir.
            </div>
          ` : ''}
        </div>
      </section>

      <section class="diag-strip" aria-label="Sistem teşhis özeti">
        <div class="diag-cell">
          <span class="diag-k">Depolama temizliği</span>
          <span class="diag-v num">${hr ? formatBytes(hr.safeJunkBytes) : '—'}</span>
          <span class="diag-note">${hr ? `${hr.safeJunkFiles} güvenli dosya` : 'Taranmadı'}</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">Tarayıcı gizliliği</span>
          <span class="diag-v num">${hr ? formatBytes(hr.privacyBytes) : '—'}</span>
          <span class="diag-note">${hr ? `${hr.privacyItems} önbellek / iz öğesi` : 'Taranmadı'}</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">Başlangıç yükü</span>
          <span class="diag-v num">${hr ? `${hr.startupHigh} yüksek` : '—'}</span>
          <span class="diag-note">${hr ? `Toplam ${hr.startupTotal} başlangıç öğesi` : 'Taranmadı'}</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">Güncellik ve Kayıt Defteri</span>
          <span class="diag-v num">${hr ? `${hr.updatesAvail} güncelleme` : '—'}</span>
          <span class="diag-note">${hr ? `${hr.regIssues} kayıt defteri girdisi` : 'Taranmadı'}</span>
        </div>
      </section>

      <div class="grid-2">
        <section class="panel">
          <div class="panel-header">
            <h3 class="panel-title">Disk durumu</h3>
            <button class="btn btn-ghost btn-sm" id="btnOpenDisk">Disk analizörüne git</button>
          </div>
          <div class="panel-pad stack" style="gap:12px">
            ${drives.length === 0 ? `<p class="muted">Sürücü bilgisi yükleniyor...</p>` : drives.map((d) => `
              <div>
                <div class="row-between" style="margin-bottom:4px">
                  <span><strong>${esc(d.letter)}:</strong> ${esc(d.label)} <span class="muted">(${esc(d.fileSystem || d.driveType)})</span></span>
                  <span class="num muted">${formatBytes(d.freeBytes)} boş / ${formatBytes(d.totalBytes)}</span>
                </div>
                <div class="meter-track">
                  <div class="meter-fill ${d.usedPercent > 90 ? 'danger' : d.usedPercent > 75 ? 'warn' : ''}" style="width:${Math.min(100, d.usedPercent).toFixed(1)}%"></div>
                </div>
              </div>
            `).join('')}
          </div>
        </section>

        <section class="panel">
          <div class="panel-header">
            <h3 class="panel-title">Son temizlik geçmişi</h3>
            <button class="btn btn-ghost btn-sm" id="btnOpenSettings">Tümünü gör</button>
          </div>
          <div class="table-wrap">
            ${history.length === 0 ? `
              <div class="panel-pad muted">Henüz tamamlanmış temizlik kaydı yok. İlk taramayı başlattığınızda özetler burada görünür.</div>
            ` : `
              <table class="data-table">
                <thead>
                  <tr><th>Tarih</th><th>İşlem</th><th class="col-right">Kazanılan</th></tr>
                </thead>
                <tbody>
                  ${history.map((h) => `
                    <tr>
                      <td class="muted">${esc(formatDate(h.timestamp))}</td>
                      <td>${esc(h.type)}</td>
                      <td class="col-right num">${formatBytes(h.bytesFreed)}</td>
                    </tr>
                  `).join('')}
                </tbody>
              </table>
            `}
          </div>
        </section>
      </div>
    </div>
  `;

  const adminBtn = document.getElementById('healthAdminBtn');
  if (adminBtn) {
    adminBtn.addEventListener('click', () => api('POST', '/api/app/relaunch-admin', {}).catch((e) => toast(e.message, 'warn')));
  }
  document.getElementById('btnGoCleaner').addEventListener('click', () => navigate('cleaner'));
  document.getElementById('btnOpenDisk').addEventListener('click', () => navigate('disk'));
  document.getElementById('btnOpenSettings').addEventListener('click', () => navigate('settings'));

  const runScan = async () => {
    const btn = document.getElementById('btnHealthScan');
    btn.disabled = true;
    setProgress('health', 5, 'Sağlık taraması başlatılıyor...');
    try {
      const res = await api('POST', '/api/health/scan', {});
      state.healthResult = res;
      setProgress(null, 100, '');
      await renderHealthView(container, ctx);
    } catch (err) {
      setProgress(null, 100, '');
      btn.disabled = false;
      toast(err.message, 'danger');
    }
  };

  document.getElementById('btnHealthScan').addEventListener('click', runScan);

  document.getElementById('btnHealthFix').addEventListener('click', async () => {
    if (!state.healthResult || !state.healthResult.safeRuleIds.length) return;
    const ok = await confirmModal({
      title: 'Güvenli iyileştirmeyi onayla',
      confirmLabel: 'Temizliği başlat',
      html: `
        <p><strong>${state.healthResult.safeJunkFiles}</strong> güvenli gereksiz dosya (${formatBytes(state.healthResult.safeJunkBytes)}) temizlenecek.</p>
        <p>Silme yöntemi: <strong>${esc(deleteModeLabel(cfg.deleteMode))}</strong>. Tarayıcı şifreleriniz ve yer imleriniz korunur.</p>
      `,
    });
    if (!ok) return;

    setProgress('health', 10, 'Güvenli temizlik uygulanıyor...');
    try {
      const res = await api('POST', '/api/health/fix', {
        ruleIds: state.healthResult.safeRuleIds,
        mode: cfg.deleteMode || 'recycle',
      });
      setProgress(null, 100, '');
      toast(`${res.filesRemoved} dosya temizlendi (${formatBytes(res.bytesFreed)} kazanıldı).`, 'safe', 'İyileştirme tamamlandı');
      await refreshStatus();
      await runScan();
    } catch (err) {
      setProgress(null, 100, '');
      toast(err.message, 'danger');
    }
  });

  if (options.autoAction === 'scan') {
    runScan();
  }
}
