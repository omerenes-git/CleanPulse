import { t } from './i18n.js';

const tokenMeta = document.querySelector('meta[name="app-token"]');
export const APP_TOKEN = tokenMeta ? tokenMeta.getAttribute('content') || '' : '';

export async function api(method, path, body = null) {
  const headers = { 'X-App-Token': APP_TOKEN };
  const opts = { method, headers };
  if (body !== null) {
    headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(body);
  }
  const resp = await fetch(path, opts);
  const text = await resp.text();
  let data = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { raw: text };
    }
  }
  if (!resp.ok) {
    throw new Error(data.error || t('common.reqFailed', { status: resp.status }));
  }
  return data;
}

export function connectSSE(handlers) {
  const es = new EventSource(`/api/events?token=${encodeURIComponent(APP_TOKEN)}`);
  for (const [evt, fn] of Object.entries(handlers)) {
    es.addEventListener(evt, (e) => {
      try {
        fn(JSON.parse(e.data || '{}'));
      } catch {
        fn({});
      }
    });
  }
  return es;
}
