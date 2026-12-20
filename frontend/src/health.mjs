import { appTable } from './tools.mjs';

const mark = st => ({ fail: '✗', error: '✗', warn: '!', skip: '—', ok: '✓' })[st];
const tone = st => ({ fail: 'bad', error: 'bad', warn: 'warn', skip: 'warn', ok: 'ok' })[st] || 'wait';

export function healthAreasHTML(areas, esc) {
  return `<ul class="areas">${areas.map(a => `<li><span class="ico ${tone(a.status)}">${mark(a.status) ?? '<span class="spin"></span>'}</span><span>${esc(a.name)}${a.note ? `<br><small class="muted">${esc(a.note)}</small>` : ''}</span></li>`).join('')}</ul>`;
}

export function healthProgress(hs, h, t, esc) {
  const areas = hs.areas;
  const done = areas.filter(a => mark(a.status)).length;
  const start = areas.findIndex(a => a.id === 'health_loss');
  const group = (title, items) => `<section class="health-progress"><h3>${esc(title)}</h3>${healthAreasHTML(items,esc)}</section>`;
  return `<div class="hhead" role="status"><span class="spin"></span><strong>${esc(h.checking)}</strong>
    <span class="pill">${done} / ${areas.length}</span></div>
    ${hs.requested && !done ? `<p class="muted">${esc(t.meter_uac)}</p>` : ''}
    ${start > 0 ? group(h.n_settings,areas.slice(0,start)) + group(h.n_title,areas.slice(start)) : healthAreasHTML(areas,esc)}`;
}

export function trafficOption(checked, h, esc, repeat = false) {
  return `<label class="udpopt health-traffic"><input id="health-traffic" type="checkbox"${checked ? ' checked' : ''}>
    <span><b>${esc(repeat ? h.n_traffic_again : h.n_traffic)}</b>${esc(h.n_traffic_sub)}</span></label>`;
}

// This choice is never persisted, inherited from another mode or used on a repair.
export function takeTrafficChoice(hs, automatic = false) {
  const traffic = hs.traffic === true && !automatic;
  hs.traffic = false;
  return traffic;
}

export function networkHTML(rows, h, t, esc) {
  if (!rows?.length) return '';
  const row = a => `<details class="health-reading" data-area="${esc(a.id)}">
    <summary><span class="ico ${tone(a.status)}">${mark(a.status) || '—'}</span>
      <b>${esc(a.title)}</b><span class="health-value">${esc(a.summary)}</span></summary>
    ${(a.tables || []).map((v,i) => appTable(i || v.summary?.[0] !== a.summary ? v : {...v, summary:v.summary.slice(1)},t,esc)).join('')}
  </details>`;
  return `<section class="health-network"><h3>${esc(h.n_title)}</h3>${rows.map(row).join('')}</section>`;
}
