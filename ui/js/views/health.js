import { esc, formatBytes, formatDate, deleteModeLabel, confirmModal, toast } from '../utils.js';
import { t, localizeCategory } from '../i18n.js';

function renderGaugeSVG(score) {
  const r = 74;
  const cx = 95;
  const cy = 92;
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
        <div class="score-label">${esc(t('health.scoreLabel'))}</div>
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
  let verdict = t('health.readyVerdict');
  let summary = t('health.readySummary');
  if (hr) {
    verdict = score < 60 ? t('health.verdictWarn') : score < 85 ? t('health.verdictMid') : t('health.verdictGood');
    summary = t('health.summaryFmt', { junk: hr.safeJunkFiles, startup: hr.startupHigh, updates: hr.updatesAvail });
  }

  container.innerHTML = `
    <div class="stack">
      ${!state.status.isAdmin ? `
        <div class="banner banner-info">
          <div>
            <strong>${esc(t('health.stdBannerTitle'))}</strong>
            <div class="muted">${esc(t('health.stdBannerDesc'))}</div>
          </div>
          <button class="btn btn-sm" id="healthAdminBtn">${esc(t('health.launchAdmin'))}</button>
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
            <button class="btn btn-primary" id="btnHealthScan">${esc(hr ? t('health.rescanBtn') : t('health.scanBtn'))}</button>
            <button class="btn btn-subtle" id="btnHealthFix" ${!hr || !hr.safeRuleIds || hr.safeRuleIds.length === 0 ? 'disabled' : ''}>
              ${esc(t('health.fixBtn'))} ${hr && hr.safeJunkBytes ? `(${formatBytes(hr.safeJunkBytes)})` : ''}
            </button>
            <button class="btn btn-ghost" id="btnGoCleaner">${esc(t('health.openCleaner'))}</button>
          </div>
          ${hr && hr.runningBrowsers && hr.runningBrowsers.length > 0 ? `
            <div class="muted" style="font-size:12px">
              ${esc(t('health.runningBrowsers', { list: hr.runningBrowsers.join(', ') }))}
            </div>
          ` : ''}
        </div>
      </section>

      <section class="diag-strip" aria-label="Health summary">
        <div class="diag-cell">
          <span class="diag-k">${esc(t('health.diagStorage'))}</span>
          <span class="diag-v num">${hr ? formatBytes(hr.safeJunkBytes) : '—'}</span>
          <span class="diag-note">${esc(hr ? t('health.safeFilesFmt', { n: hr.safeJunkFiles }) : t('health.notScanned'))}</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">${esc(t('health.diagPrivacy'))}</span>
          <span class="diag-v num">${hr ? formatBytes(hr.privacyBytes) : '—'}</span>
          <span class="diag-note">${esc(hr ? t('health.privacyItemsFmt', { n: hr.privacyItems }) : t('health.notScanned'))}</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">${esc(t('health.diagStartup'))}</span>
          <span class="diag-v num">${esc(hr ? t('health.startupHighFmt', { n: hr.startupHigh }) : '—')}</span>
          <span class="diag-note">${esc(hr ? t('health.startupTotalFmt', { n: hr.startupTotal }) : t('health.notScanned'))}</span>
        </div>
        <div class="diag-cell">
          <span class="diag-k">${esc(t('health.diagUpdates'))}</span>
          <span class="diag-v num">${esc(hr ? t('health.updatesFmt', { n: hr.updatesAvail }) : '—')}</span>
          <span class="diag-note">${esc(hr ? t('health.regIssuesFmt', { n: hr.regIssues }) : t('health.notScanned'))}</span>
        </div>
      </section>

      <div class="grid-2">
        <section class="panel">
          <div class="panel-header">
            <h3 class="panel-title">${esc(t('health.diskStatus'))}</h3>
            <button class="btn btn-ghost btn-sm" id="btnOpenDisk">${esc(t('health.goDisk'))}</button>
          </div>
          <div class="panel-pad stack" style="gap:12px">
            ${drives.length === 0 ? `<p class="muted">${esc(t('health.loadingDrives'))}</p>` : drives.map((d) => `
              <div>
                <div class="row-between" style="margin-bottom:4px">
                  <span><strong>${esc(d.letter)}:</strong> ${esc(d.label)} <span class="muted">(${esc(d.fileSystem || d.driveType)})</span></span>
                  <span class="num muted">${esc(t('common.freeOf', { free: formatBytes(d.freeBytes), total: formatBytes(d.totalBytes) }))}</span>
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
            <h3 class="panel-title">${esc(t('health.recentHistory'))}</h3>
            <button class="btn btn-ghost btn-sm" id="btnOpenSettings">${esc(t('health.seeAll'))}</button>
          </div>
          <div class="table-wrap">
            ${history.length === 0 ? `
              <div class="panel-pad muted">${esc(t('health.noHistory'))}</div>
            ` : `
              <table class="data-table">
                <thead>
                  <tr><th>${esc(t('health.colDate'))}</th><th>${esc(t('health.colAction'))}</th><th class="col-right">${esc(t('health.colFreed'))}</th></tr>
                </thead>
                <tbody>
                  ${history.map((h) => `
                    <tr>
                      <td class="muted">${esc(formatDate(h.timestamp))}</td>
                      <td>${esc(localizeCategory(h.type))}</td>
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

  document.getElementById('healthAdminBtn')?.addEventListener('click', () => {
    api('POST', '/api/app/relaunch-admin', {}).catch((e) => toast(e.message, 'warn'));
  });
  document.getElementById('btnGoCleaner').addEventListener('click', () => navigate('cleaner'));
  document.getElementById('btnOpenDisk').addEventListener('click', () => navigate('disk'));
  document.getElementById('btnOpenSettings').addEventListener('click', () => navigate('settings'));

  const runScan = async () => {
    const btn = document.getElementById('btnHealthScan');
    btn.disabled = true;
    setProgress('health', 5, t('health.startingScan'));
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
      title: t('health.confirmTitle'),
      confirmLabel: t('health.confirmBtn'),
      html: `
        <p>${t('health.confirmBody1', { files: state.healthResult.safeJunkFiles, size: formatBytes(state.healthResult.safeJunkBytes) })}</p>
        <p>${t('health.confirmBody2', { mode: esc(deleteModeLabel(cfg.deleteMode)) })}</p>
      `,
    });
    if (!ok) return;

    setProgress('health', 10, t('health.applying'));
    try {
      const res = await api('POST', '/api/health/fix', {
        ruleIds: state.healthResult.safeRuleIds,
        mode: cfg.deleteMode || 'recycle',
      });
      setProgress(null, 100, '');
      toast(t('health.doneMsg', { files: res.filesRemoved, size: formatBytes(res.bytesFreed) }), 'safe', t('health.doneTitle'));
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
