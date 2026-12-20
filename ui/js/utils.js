import { getLang, t } from './i18n.js';

export function esc(str) {
  if (str === null || str === undefined) return '';
  return String(str)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

export function formatBytes(bytes) {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let val = Number(bytes);
  let i = 0;
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024;
    i++;
  }
  return `${i === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`;
}

export function formatDate(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(getLang() === 'en' ? 'en-US' : 'tr-TR', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function deleteModeLabel(mode) {
  if (mode === 'permanent') return t('common.mode.permanent');
  if (mode === 'shred') return t('common.mode.shred');
  return t('common.mode.recycle');
}

export function toast(message, tone = 'info', title = '') {
  const stack = document.getElementById('toastStack');
  if (!stack) return;
  const el = document.createElement('div');
  el.className = `toast ${tone}`;
  el.innerHTML = title
    ? `<strong>${esc(title)}</strong><div class="muted" style="margin-top:2px">${esc(message)}</div>`
    : `<span>${esc(message)}</span>`;
  stack.appendChild(el);
  setTimeout(() => el.remove(), 4200);
}

export function confirmModal({ title, html, confirmLabel = '', danger = false }) {
  return new Promise((resolve) => {
    const backdrop = document.getElementById('modalBackdrop');
    const titleEl = document.getElementById('modalTitle');
    const bodyEl = document.getElementById('modalBody');
    const btnOk = document.getElementById('btnModalConfirm');
    const btnCancel = document.getElementById('btnModalCancel');

    titleEl.textContent = title;
    bodyEl.innerHTML = html;
    btnOk.textContent = confirmLabel || t('common.confirm');
    btnCancel.textContent = t('common.cancel');
    btnOk.className = danger ? 'btn btn-danger' : 'btn btn-primary';
    backdrop.classList.remove('hidden');

    const cleanup = (result) => {
      backdrop.classList.add('hidden');
      btnOk.removeEventListener('click', onOk);
      btnCancel.removeEventListener('click', onCancel);
      resolve(result);
    };
    const onOk = () => cleanup(true);
    const onCancel = () => cleanup(false);

    btnOk.addEventListener('click', onOk);
    btnCancel.addEventListener('click', onCancel);
  });
}

export function openDrawer(title, subtitle, bodyHTML) {
  const backdrop = document.getElementById('drawerBackdrop');
  document.getElementById('drawerTitle').textContent = title;
  document.getElementById('drawerSub').textContent = subtitle || '';
  document.getElementById('drawerBody').innerHTML = bodyHTML;
  document.getElementById('btnDrawerClose').textContent = t('common.close');
  backdrop.classList.remove('hidden');
}

export function closeDrawer() {
  document.getElementById('drawerBackdrop').classList.add('hidden');
}
