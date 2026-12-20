const choices = { monitor: [15, 60, 180], journal: [1, 24], series: [10, 15, 20, 25, 30] };

export function freshTools() {
  return { kind: 'monitor', phase: 'idle', amount: {monitor:15, journal:1, series:10},
    host: '', service: '', events: false, traffic: false, views: {}, progress: null, error: '', cancelled: false };
}

export function toolOptions(tools) {
  const {kind, amount, host} = tools;
  return {kind, amount: amount[kind], host: kind === 'series' ? host.trim() : kind === 'monitor' ? tools.service.trim() : ''};
}

// Suggestions only prepare the requested check. None of these targets issues
// a network request on navigation.
export function nextStep(id, {steam, timeline, publicHost} = {}) {
  if (publicHost && ['unknown','content_flaky','page_slow','content_stall','content_lossy','content_slow','content_late','content_late_server','content_late_loss','http_reached'].includes(id)) return 'series';
  if (steam && !timeline && ['app_delay_unclear','app_steam_image','app_steam_web','app_steam_fetch','app_window_slow'].includes(id)) return 'timeline';
  if (['app_download_drop','app_flaky','app_lossy','app_delay_unclear','live_too_short','live_partial','log_link','log_resume','log_dns','series_mixed'].includes(id)) return 'monitor';
  if (['live_wifi','live_lan','watch_gateway','watch_pair','watch_pattern','watch_dns','watch_incomplete'].includes(id)) return 'journal';
  if (['log_driver','log_reset','log_dhcp','watch_local','series_split'].includes(id)) return 'health';
  return '';
}

export function suggestion(target, t, esc, host = '') {
  if (!target) return '';
  const server = target==='series' && host ? host : '';
  return `<div class="next-check"><div><b>${esc(t.next)}${server?' · '+esc(server):''}</b><span>${esc(t['next_'+target])}</span></div>
    <button class="btn" data-act="next" data-next="${target}" data-host="${esc(server)}">${esc(t['go_'+target])}</button></div>`;
}

export function seriesButton(host,t,esc) {
  if (!host) return '';
  return `<button type="button" class="series-link" data-act="next" data-next="series" data-host="${esc(host)}"
    aria-label="${esc(t.go_series+' · '+host)}">${esc(t.go_series)}</button>`;
}

function table(v, esc) {
  if (!v.rows?.length) return '';
  return `<div class="measure-scroll" tabindex="0" role="region" aria-label="${esc(v.title)}">
    <table class="measure-table"><thead><tr>${v.columns.map(c=>`<th scope="col">${esc(c)}</th>`).join('')}</tr></thead>
    <tbody>${v.rows.map(([at,...values])=>`<tr><th scope="row">${esc(at)}</th>${values.map(c=>`<td>${esc(c)}</td>`).join('')}</tr>`).join('')}</tbody></table>
  </div>`;
}

const summary = (v,esc) => (v.summary || []).map(x=>`<p>${esc(x)}</p>`).join('');

// Each column represents one complete second on all three tracks. A missing
// counter leaves a gap. A measured zero has a visible baseline.
function downloadChart(v,t,esc) {
  const n=v.rows?.length;
  if (!v.series?.length || n<2) return '';
  const i=Math.max(0,v.pauses?.indexOf(true) ?? -1);
  const lanes=v.series.map((values,k)=>{
    const top=Math.max(k ? 100 : 1,...values);
    const bars=values.map((x,j)=>`<span class="${v.pauses?.[j]?'in-pause':''}">${x>=0?`<i style="height:${Math.max(4,100*x/top)}%"></i>`:''}</span>`).join('');
    return `<div class="transfer-label"><b>${esc(v.columns[k+1])}</b><span data-reading="${k+1}">${esc(v.rows[i][k+1])}</span></div>
      <div class="transfer-track" aria-hidden="true">${bars}</div>`;
  }).join('');
  return `<div class="transfer-chart" style="--column:${100*(i+.5)/n}%">
    ${lanes}<label for="transfer-index">${esc(t.at)} <output>${esc(v.rows[i][0])}</output></label>
    <input id="transfer-index" type="range" min="0" max="${n-1}" value="${i}" aria-label="${esc(t.seek)}" aria-valuetext="${esc(v.rows[i].slice(0,4).join(' · '))}">
  </div><p class="measure-note">${esc(t.scale)}${v.pauses?.includes(true)?' '+esc(t.shaded):''}</p>`;
}

export function updateReading(input, v) {
  const i=Number(input.value), row=v?.rows?.[i];
  if (!row) return;
  const el=input.closest('.transfer-chart');
  el.style.setProperty('--column', (100*(i+.5)/v.rows.length)+'%');
  el.querySelector('output').textContent=row[0];
  el.querySelectorAll('[data-reading]').forEach(x=>{x.textContent=row[Number(x.dataset.reading)]});
  input.setAttribute('aria-valuetext',row.slice(0,4).join(' · '));
}

export function appTable(v, t, esc) {
  if (!v) return '';
  return `<section class="app-measure"><h3>${esc(v.title)}</h3>
    ${v.summary?.length ? `<div class="measure-summary">${summary(v,esc)}</div>` : ''}
    ${downloadChart(v,t,esc)}
    ${v.rows?.length > 12 ? `<details><summary>${esc(t.more)}</summary>${table(v,esc)}</details>` : table(v,esc)}
    ${v.note ? `<p class="measure-note">${esc(v.note)}</p>` : ''}</section>`;
}

export function evidenceTables(view,t,esc) {
  return (view?.tables || []).map(x=>appTable(x,t,esc)).join('');
}

export function captureOptions(prefix, opts, t, esc) {
  const option = (key,title,desc) => `<label class="udpopt">
    <input type="checkbox" id="${prefix}-${key}"${opts[key] ? ' checked' : ''}>
    <span><b>${esc(title)}</b>${esc(desc)}</span></label>`;
  return option('events',t.capture_events,t.capture_detail) + option('traffic',t.capture_traffic,t.capture_privacy);
}

export function currentRates(p,t,esc) {
  const state=p?.traffic_state, rows=p?.traffic;
  if (!state || state!=='recorded' || !rows?.length) {
    const note=!state ? t.meter_wait : state==='recorded' ? (p.seconds<4?t.meter_wait:t.meter_none) : t['meter_'+state];
    return `<p class="measure-note">${esc(note)}</p>`;
  }
  const format=new Intl.NumberFormat(t.language || 'en',{minimumFractionDigits:2,maximumFractionDigits:2,useGrouping:false});
  const rate=n=>{
    const mbps=Number(n || 0)*8/1e6;
    return mbps>0 && mbps<.01 ? '<'+format.format(.01) : format.format(mbps);
  };
  return `<div class="meter-now"><b>${esc(t.meter_live)}</b>${table({
    title:t.meter_live,columns:[t.traffic_app,t.receive,t.send],
    rows:rows.map(x=>[x.name || t.unnamed,rate(x.down),rate(x.up)])
  },esc)}</div>`;
}

export function letterButton(t,esc) {
  return `<button type="button" class="btn" data-act="support">${esc(t.letter_prepare)}</button>`;
}

function serviceField(tools,t,esc) {
  const shortcuts=[['Steam','store.steampowered.com'],['Discord','discord.com'],['YouTube','www.youtube.com'],[t.service_clear,'']];
  return `<div class="watch-site"><label for="tool-service">${esc(t.service_field)}</label>
    <input id="tool-service" type="text" spellcheck="false" maxlength="2048" autocomplete="off" placeholder="${esc(t.service_placeholder)}"
      aria-describedby="service-help" value="${esc(tools.service)}">
    <div class="site-shortcuts" role="group" aria-label="${esc(t.service_presets)}">
      ${shortcuts.map(([name,host])=>`<button type="button" class="btn" data-act="service" data-host="${host}">${esc(name)}</button>`).join('')}
    </div><p id="service-help" class="measure-note">${esc(t.service_hint)}</p></div>`;
}

function duration(seconds) {
  const pad = x => String(x).padStart(2,'0');
  return (seconds >= 3600 ? Math.floor(seconds/3600)+':' : '') + pad(Math.floor(seconds/60)%60) + ':' + pad(seconds%60);
}

export function progressHTML(tools, t, esc, fill) {
  const {kind, amount, progress} = tools;
  if (kind === 'journal') return '<progress></progress>';
  if (kind === 'monitor') {
    const p = progress?.pulse || {}, total = amount.monitor * 60;
    const label = fill(t.monitor_running,{time:duration(p.seconds || 0),total:duration(total),n:p.count || 0});
    const a=progress?.service;
    const latest=a ? [t.service_running, t['stage_'+a.stage], a.status, a.timeout && t.timed_out, a.total_ms+' '+t.ms].filter(Boolean).join(' · ') : t.service_pending;
    return `<b>${esc(label)}</b><progress value="${Number(p.seconds)||0}" max="${total}" aria-label="${esc(t.monitor)}"></progress>
      <dl class="pulse">${['router','ru','world','dns'].map((k,i) => {
        const val = p[k] || 'unknown';
        return `<div><dt>${esc(t[['gateway','ru','world','last_dns'][i]])}</dt><dd class="pulse-${esc(val)}">${esc(t['reply_'+val])}</dd></div>`;
      }).join('')}</dl>
      ${tools.service.trim()?`<p class="measure-note">${esc(latest)}</p>`:''}
      ${tools.traffic?currentRates(p,t,esc):''}`;
  }
  const a = progress?.attempt;
  const txt = a ? [t['stage_'+a.stage],a.status,a.timeout && t.timed_out,a.ip].filter(Boolean).join(' · ') : '';
  return `<b>${esc(fill(t.series_running,{n:Math.min((a?.number||0)+1,amount.series),total:amount.series}))}</b>
    <progress value="${Number(a?.number)||0}" max="${amount.series}" aria-label="${esc(t.series)}"></progress>
    <p class="muted">${esc(txt)}</p>`;
}

export function toolsHTML(tools, t, ui, esc, fill, icon) {
  const {kind, phase, views, amount} = tools;
  const busy = phase === 'running', v = views[kind];
  const buttons = Object.keys(choices).map((key,i) => `<button type="button" id="tool-${key}" data-act="tool" data-kind="${key}"
    aria-pressed="${key===kind}"${busy?' disabled':''}>${icon(['pulse','journal','server'][i])}<span>${esc(t[key])}</span></button>`).join('');
  const head = `<div class="tool-choices" role="group" aria-label="${esc(t.mode)}">${buttons}</div>`;
  if (busy) return `<section class="tool-panel">${head}
    <h2 role="status">${esc(t[kind+'_wait'])}</h2>
    <div id="tool-progress">${progressHTML(tools,t,esc,fill)}</div>
    <div class="actions">${kind==='monitor'?`<button class="btn primary" data-act="tool-finish">${esc(t.finish)}</button>`:''}
      <button class="btn" data-act="tool-cancel">${esc(t.cancel)}</button></div></section>`;
  const host = kind === 'series' ? `<label class="tool-host" for="tool-host">${esc(t.host)}
    <input type="text" id="tool-host" autocomplete="off" spellcheck="false" maxlength="2048" placeholder="${esc(t.placeholder)}" value="${esc(tools.host)}"></label>` : '';
  const amounts = [...new Set([...choices[kind],amount[kind]])].sort((a,b)=>a-b);
  const options = amounts.map(n=>`<option value="${n}"${amount[kind]===n?' selected':''}>${esc(t[kind+'_'+n] || n)}</option>`).join('');
  return `<section class="tool-panel">${head}
    <h2>${esc(t[kind+'_title'])}</h2><p class="tool-intro">${esc(t[kind+'_intro'])}</p>
    ${kind==='monitor' ? serviceField(tools,t,esc)+captureOptions('monitor',tools,t,esc) : ''}
    <div class="tool-config">${host}<label for="tool-amount">${esc(t[kind+'_amount'])}<select id="tool-amount">${options}</select></label>
      <button type="button" class="btn primary" data-act="tool-start" id="tool-start">${esc(t[kind+'_start'])}</button>
    </div>
    ${tools.error?`<p class="error-text" role="alert">${esc(tools.error)}</p>`:''}
    ${tools.cancelled?`<p role="status" class="muted">${esc(v?t.previous:t.cancelled)}</p>`:''}
    ${v ? `<article class="tool-result">
      ${tools.error?`<p class="muted">${esc(t.before)}</p>`:''}
      <h2 aria-live="polite">${esc(v.title)}</h2><p>${esc(v.explain)}</p>
      <div class="measure-summary">${summary(v,esc)}</div>${table(v,esc)}
      <p class="measure-note">${esc(v.note)}</p><p>${esc(v.advice)}</p>
      <div class="actions"><button class="btn" data-act="open">${esc(ui.save_report)}</button><button class="btn" data-act="copy">${esc(ui.copy)}</button>
      ${kind==='monitor'?letterButton(t,esc):''}</div>
      ${evidenceTables(v,t,esc)}
      ${suggestion(nextStep(v.id),t,esc)}</article>`:`<p class="measure-note">${esc(t[kind+'_before'])}</p>`}</section>`;
}
