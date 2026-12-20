import { esc, confirmModal, toast } from '../utils.js';
import { t, localizeTweak } from '../i18n.js';

let appxList = null;

export async function renderTweaksView(container, ctx) {
  const { api } = ctx;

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
          <strong>${esc(t('tweaks.bannerTitle'))}</strong>
          <div class="muted">${esc(t('tweaks.bannerDesc'))}</div>
        </div>
        <button class="btn btn-subtle btn-sm" id="btnRefreshTweaks">${esc(t('tweaks.refresh'))}</button>
      </div>

      <section class="panel">
        <div class="panel-header">
          <h3 class="panel-title">${esc(t('tweaks.listTitle', { n: tweaks.length }))}</h3>
          <span class="muted" style="font-size:12px">${esc(t('tweaks.legend'))}</span>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead><tr><th>${esc(t('tweaks.colTweak'))}</th><th>${esc(t('disk.colCategory'))}</th><th>${esc(t('tweaks.colRisk'))}</th><th>${esc(t('reg.colKey'))}</th><th class="col-right">${esc(t('perf.colStatus'))}</th></tr></thead>
            <tbody>
              ${tweaks.map((raw) => {
                const tw = localizeTweak(raw);
                return `
                <tr>
                  <td>
                    <strong>${esc(tw.name)}</strong>
                    <div class="muted" style="font-size:12px;margin-top:2px">${esc(tw.description)}</div>
                    <div class="muted" style="font-size:11.5px;margin-top:1px">${esc(tw.defaultNote)}</div>
                  </td>
                  <td><span class="pill pill-muted">${esc(tw.category)}</span></td>
                  <td>
                    ${tw.risk === 'caution' ? `<span class="pill pill-warn">${esc(t('common.caution'))}</span>` : `<span class="pill pill-safe">${esc(t('common.safe'))}</span>`}
                    ${tw.requiresAdmin ? `<span class="pill pill-muted" style="margin-left:4px">${esc(t('common.admin'))}</span>` : ''}
                  </td>
                  <td class="mono muted" style="max-width:260px">${esc(tw.registryPath)}</td>
                  <td class="col-right">
                    <label class="switch" title="${tw.requiresAdmin ? esc(t('common.adminRecommended')) : ''}">
                      <input type="checkbox" class="tweak-toggle" data-id="${esc(tw.id)}" ${tw.applied ? 'checked' : ''} ${tw.requiresAdmin ? 'disabled' : ''} />
                      <span class="slider"></span>
                    </label>
                  </td>
                </tr>
              `;
              }).join('')}
            </tbody>
          </table>
        </div>
      </section>

      <section class="panel">
        <div class="panel-header">
          <div>
            <h3 class="panel-title">${esc(t('tweaks.appxTitle'))}</h3>
            <span class="muted" style="font-size:12px">${esc(t('tweaks.appxDesc'))}</span>
          </div>
          <button class="btn btn-primary btn-sm" id="btnScanAppx">${esc(appxList ? t('tweaks.appxRescan') : t('tweaks.appxListBtn'))}</button>
        </div>
        <div class="table-wrap">
          ${!appxList ? `
            <div class="panel-pad muted">${esc(t('tweaks.appxHint'))}</div>
          ` : appxList.length === 0 ? `
            <div class="panel-pad muted">${esc(t('tweaks.appxNone'))}</div>
          ` : `
            <table class="data-table">
              <thead><tr><th>${esc(t('perf.colApp'))}</th><th>${esc(t('tweaks.colPkgName'))}</th><th>${esc(t('soft.colVersion'))}</th><th class="col-right">${esc(t('cleaner.colAction'))}</th></tr></thead>
              <tbody>
                ${appxList.map((a) => `
                  <tr>
                    <td><strong>${esc(a.label || a.name)}</strong></td>
                    <td class="mono muted">${esc(a.name)}</td>
                    <td class="num muted">${esc(a.version)}</td>
                    <td class="col-right">
                      <button class="btn btn-danger btn-sm btn-rem-appx" data-name="${esc(a.name)}" data-full="${esc(a.packageFullName)}" data-label="${esc(a.label || a.name)}">${esc(t('common.remove'))}</button>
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
        toast(chk.checked ? t('tweaks.applied') : t('tweaks.reverted'), 'safe');
      } catch (err) {
        chk.checked = !chk.checked;
        toast(err.message, 'warn');
      }
    });
  });

  document.getElementById('btnScanAppx').addEventListener('click', async () => {
    const btn = document.getElementById('btnScanAppx');
    btn.disabled = true;
    btn.textContent = t('common.scanning');
    try {
      const res = await api('GET', '/api/tweaks/appx');
      appxList = res.apps || [];
      renderTweaksView(container, ctx);
    } catch (err) {
      btn.disabled = false;
      btn.textContent = t('tweaks.appxRescan');
      toast(err.message, 'danger');
    }
  });

  container.querySelectorAll('.btn-rem-appx').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const name = btn.dataset.name;
      const full = btn.dataset.full;
      const label = btn.dataset.label;
      const ok = await confirmModal({
        title: t('tweaks.appxConfirmTitle'),
        confirmLabel: t('common.remove'),
        danger: true,
        html: t('tweaks.appxConfirmBody', { label: esc(label), name: esc(name) }),
      });
      if (!ok) return;
      try {
        await api('POST', '/api/tweaks/appx/remove', { packageFullName: full, name });
        toast(t('tweaks.appxRemoved', { label }), 'safe');
        appxList = (appxList || []).filter((x) => x.packageFullName !== full);
        renderTweaksView(container, ctx);
      } catch (err) {
        toast(err.message, 'danger');
      }
    });
  });
}
