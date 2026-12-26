import '@fontsource/golos-text/400.css';
import '@fontsource/golos-text/500.css';
import '@fontsource/golos-text/600.css';
import '@fontsource/jetbrains-mono/400.css';
import './style.css';
import { icon, landscape, logo } from './art';
import { harAddress } from './harAddress.mjs';
import { UNMEASURED, pingLabel, segments, overviewLink, peakIndex, resourceBars, responseBars } from './series.mjs';

import { Info, Check, RepeatSiteCheck, CheckInBrowser, FinishBrowser, Report, SaveReport, CopyReport, CheckUpdate, Update,
  SetSiteHistory, SetFavorite, ClearSiteHistory, CompareSuccessful, SecondNetwork, SetLanguage,
  RuleStatus, CheckRuleUpdates, InstallRules, RollbackRules,
  StartLive, FinishLive, CancelLive, MarkLag, ReadHAR, PasteHAR, ReadHARFile, PickHAR, CompareHAR,
  ListPrograms, RecordApp, MarkAppDelay, FinishApp, CancelApp, FitWindow, CheckHealth, CheckHealthWithTraffic, FixHealth, UndoHealth, CheckSites, StopSites,
  CheckLoad, CancelLoad, SteamGames, CheckTool, CancelTool, FinishMonitor, CheckMonitor, SelectLibraryGame, ChangeNetworkReference,
  PickReport, OpenReports, ClearReport, SwapReports, SupportLetter, SaveSupport } from '../wailsjs/go/main/App';
import { freshTools, toolOptions, toolsHTML, progressHTML as toolProgress, appTable, suggestion, nextStep, updateReading, seriesButton,
  captureOptions, currentRates, evidenceTables, letterButton } from './tools.mjs';
import { archivesHTML, dropSlot, referenceHTML, letterHTML } from './reports.mjs';
import { healthAreasHTML, healthProgress, networkHTML, takeTrafficChoice, trafficOption } from './health.mjs';
import { appActivityHTML, profileHint } from './appActivity.mjs';
import { appComparisonHTML, artworkHTML, appOptions, gameID, gameListHTML, loadHTML, pickerOptionsHTML, libraryHTML } from './diagnostics.mjs';
import { ClipboardSetText, EventsOn, OnFileDrop, WindowGetSize, WindowSetDarkTheme, WindowSetLightTheme } from '../wailsjs/runtime/runtime';

const GLYPH = { ok: '✓', fail: '✗', error: '✗', warn: '!', skip: '—', wait: '', run: '' };
const TONE = { ok: '✓', warn: '!', bad: '✗' };
const esc = s => String(s ?? '').replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const fill = (s, vars) => String(s ?? '').replace(/\{(\w+)\}/g, (m, k) => (k in vars ? vars[k] : m));

const $ = id => document.getElementById(id);
const form = $('ask'), input = $('site'), checkBtn = $('check'), out = $('out'), toastEl = $('toast'), modeEl = $('mode');

const freshLive = () => ({
  phase: 'idle', // idle | starting | recording | stopping | done
  target: '', links: [], seconds: 0, lags: 0,
  series: {}, fps: [], now: {}, own: {}, view: null, error: '', chart: 'lanes',
});

const freshApp = () => ({
  phase: 'idle', // idle (the picker) | recording | checking | done
  list: [], selected: '', name: '', tick: null, steps: [], view: null, error: '',
  compare: false, watch: false, gameEnabled: false, gameQuery: '', games: [], game: null, online: false, loadingGames: false,
  timeline: false, download: false, events: false, library: false, libraryBusy: false, libraryChoice: null,
  udp: (() => { try { return localStorage.getItem('app-udp') === '1'; } catch { return false; } })(),
});

const freshHealth = () => ({
  phase: 'idle', // idle | checking | done | fixing
  areas: [], view: null, error: '', run: [], undoing: false, traffic: false, requested: false,
});

// The popular sites check: the list sits on the "Сайт" screen; shown is whether the list or a site's result is on screen.
const freshSites = () => ({ phase: 'idle', rows: [], view: null, shown: false }); // phase: idle | running | done

const state = {
  ui: {}, L: {}, A: {}, H: {}, S: {}, version: '', blank: [], appBlank: [], healthAreas: [], siteRows: [], steps: [], hosts: [], slow: [],
  own: null, // the person's own browser record, once compared
  ownModal: null, // { tab: chromium | firefox, status: '' | reading | warn, msg }
  browser: 'chromium', // the default browser: which instructions to show first
  mode: 'site', // site | live | app | health | tools | archives
  T: {}, tools: freshTools(),
  archives: {phase:'idle',view:null,error:'',busy:false}, extraBusy:false, capture:{traffic:false,events:false},
  phase: 'idle', // idle | running | done
  host: '', verdict: null, comparison: null, repeating: false, error: '',
  details: false, modal: false, reveal: false,
  openBrowser: false, visible: false, progress: null, // a check with a visible browser window
  update: null, updating: false, // a newer release offered at the top
  live: freshLive(),
  load: { shown: false, phase: 'idle', budget: 64, stage: '', view: null, error: '' },
  liveFrames: (() => { try { return localStorage.getItem('live-frames') === '1'; } catch { return false; } })(),
  app: freshApp(),
  health: freshHealth(),
  sites: freshSites(),
  history: {}, historyOpen: false, historyFilter: '', historyBusy: false, savedAvailable: false, notRecorded: false,
  provider: '', remote: '', remoteError: '', remoteBusy: false,
  lang: 'ru', translating: false, rulesBusy: false,
};

// What the AI report buttons ask for: the sites list has its own report, a site's result another.
const reportKind = () => state.mode === 'live' && state.load.shown ? 'load'
  : state.mode === 'tools' ? state.tools.kind
  : state.mode === 'site' && state.sites.shown ? 'sites' : state.mode;

function checkBusy() {
  if (state.tools.phase === 'running' || state.archives.busy || state.app.libraryBusy || state.extraBusy) return true;
  return state.rulesBusy || state.translating || state.remoteBusy || state.historyBusy || state.phase === 'running' || state.sites.phase === 'running' || liveBusy() || ['recording', 'checking'].includes(state.app.phase) || healthBusy() || !!state.ownModal;
}

function updateHTML() {
  const u = state.update, ui = state.ui;
  if (!u || checkBusy()) return '';
  if (state.updating) return `<div class="update" role="status">${esc(fill(ui.update_busy, u))}</div>`;
  return `<div class="update" role="status"><span>${esc(fill(ui.update_text, u))}</span>
    <span class="actions"><button class="btn primary" data-act="update-yes">${esc(ui.update_yes)}</button>
    <button class="btn" data-act="update-no">${esc(ui.update_no)}</button></span></div>`;
}

function stepsHTML(steps = state.steps) {
  return steps.map(s => `<li class="${s.status}">
      <span class="ico ${s.status}">${GLYPH[s.status] ?? ''}</span>
      <span>${esc(s.name)}</span>
      <span class="ms">${s.status === 'run' ? '…' : s.status === 'wait' || s.status === 'skip' || ['record', 'activity'].includes(s.id) ? ''
        : s.id === 'own' ? esc(fill(state.ui.own_requests, { n: state.own?.requests ?? '' })) : `${s.ms} ${esc(state.L.ms)}`}</span>
      ${s.note ? `<span class="note">${esc(s.note)}</span>` : ''}
    </li>`).join('');
}

function rightHTML() {
  const ui = state.ui;
  if (state.phase === 'running' && state.visible && state.steps.find(s => s.status === 'run')?.id === 'browser') {
    const p = state.progress;
    return `<section class="verdict" aria-live="polite">
      <h2>${esc(ui.browser_title)}</h2><p>${esc(ui.browser_text)}</p>
      ${p ? `<p class="live">${esc(fill(ui.browser_live, p))}</p>` : ''}
      <div class="actions"><button class="btn primary" data-act="finish">${esc(ui.browser_done)}</button></div></section>`;
  }
  if (state.phase === 'running') {
    const n = state.steps.findIndex(s => s.status === 'run');
    return `<section class="verdict waiting" aria-live="polite"><strong>${esc(fill(state.repeating ? ui.compare_running : ui.checking, { host: state.host }))}</strong>
      <progress max="${state.steps.length}" value="${n < 0 ? state.steps.length : n + 0.5}"></progress>
      <span>${esc(fill(ui.step_of, { n: n < 0 ? state.steps.length : n + 1, total: state.steps.length }))}${n >= 0 ? `: ${esc(state.steps[n].name.toLowerCase())}` : ''}</span></section>`;
  }
  const local = ['hosts_entry', 'proxy_in_way', 'clock_wrong', 'isp_dns_down'].includes(state.verdict.id);
  const health = local ? `<div class="actions"><button class="btn" data-act="site-health">${esc(ui.site_health)}</button></div>` : '';
  const back = state.sites.phase === 'done' ? `<div class="actions"><button class="btn" data-act="sites-back">${esc(state.S.back)}</button></div>` : '';
  const repeat = `<div class="actions"><button class="btn" data-act="site-again" title="${esc(ui.compare_tip)}">${esc(ui.compare_action)}</button><span class="muted small">${esc(state.host)}</span></div>`;
  const saved = state.savedAvailable ? `<button class="btn sm" data-act="compare-saved">${esc(ui.history_compare)}</button>` : '';
  const pinned = state.history.favorites?.includes(state.host);
  const favorite = !state.publicName ? '' : `<button class="btn sm" data-act="favorite" aria-pressed="${!!pinned}" data-host="${esc(state.host)}">${pinned ? '★' : '☆'} ${esc(pinned ? ui.favorite_remove : ui.favorite_add)}</button>`;
  const message = state.history.error || (state.notRecorded ? ui.history_skip : '');
  const second = !state.provider || state.remote ? '' : `<button class="btn sm" data-act="second">${esc(state.remoteBusy ? ui.second_busy : ui.second_action)}</button>`;
  const tools = `<div class="actions">${saved}${favorite}${second}</div>${message ? `<p class="small">${esc(message)}</p>` : ''}
    ${state.remote || state.remoteError ? `<p role="status" class="small"><strong>${esc(ui.second_title)}</strong><br>${esc(state.remote || state.remoteError)}</p>` : ''}`;
  const next = nextStep(state.verdict.id,{ publicHost:state.publicName });
  const degraded = state.verdict.id.startsWith('content_') && state.hosts.find(h => h.series);
  return verdictCard(state.verdict, `${suggestion(next,state.T,esc,degraded?.host || state.host)}${repeat}${tools}${health}${back}<div class="deeper"><div class="deeper-cap">${esc(ui.deeper)}</div><div class="actions">
        <button class="btn sm" data-act="own">${esc(ui.own_open)}</button>
        <button class="btn sm" data-act="in-browser">${esc(ui.in_browser)}</button>
      </div></div>`);
}

async function compareNetwork() {
  const { host, provider, ui } = state;
  if (!provider || checkBusy() || state.updating) return;
  if (!await confirmAction('second-consent', ui.second_title, fill(ui.second_consent, {host, provider}), ui.second_accept)) return;
  if (checkBusy() || state.updating || state.host !== host || state.provider !== provider) return;
  state.remoteBusy = true;
  state.remoteError = '';
  render();
  try { state.remote = await SecondNetwork(host, provider); }
  catch (err) { state.remoteError = err?.message ?? String(err); }
  finally { state.remoteBusy = false; render(); }
}

async function changeHistory(change, kind) {
  if (checkBusy() || state.updating) return;
  state.historyBusy = true;
  try {
    const result = await change();
    if (kind === 'compare') showView(result);
    else state.history = result;
    if (kind === 'clear') {
      state.historyFilter = '';
      state.savedAvailable = false;
      toast(state.ui.history_cleared);
    }
  } catch (err) { failed(err); }
  finally {
    state.historyBusy = false;
    render();
  }
}

function historyHTML() {
  const ui = state.ui, h = state.history;
  const visits = h.visits || [], favorites = h.favorites || [];
  const pins = favorites.map(host => `<span class="split">
    <button class="btn sm" data-act="site-open" data-host="${esc(host)}">${esc(host)}</button>
    <button class="btn sm" data-act="favorite" data-host="${esc(host)}" aria-label="${esc(ui.favorite_remove)} · ${esc(host)}">×</button></span>`).join('');
  const open = `<button class="btn link" data-act="history-open" aria-expanded="${state.historyOpen}">${esc(ui.history)}${visits.length ? ' · ' + visits.length : ''} ${state.historyOpen ? '▴' : '▾'}</button>`;
  const panel = !state.historyOpen ? '' : `<div class="history-panel">
    <label class="udpopt"><input type="checkbox" id="history-on" ${h.enabled ? 'checked' : ''} ${h.error ? 'disabled' : ''}>
      <span><b>${esc(ui.history_enable)}</b>${esc(ui.history_hint)}</span></label>
    ${h.error ? `<div class="error-text" role="alert">${esc(h.error)}</div>` :
      visits.length ? visitList(visits) : `<p class="small">${esc(ui.history_empty)}</p>`}
  </div>`;
  return `<section class="history">${pins ? `<div class="actions"><strong>${esc(ui.favorites)}</strong>${pins}</div><p class="small">${esc(ui.favorite_hint)}</p>` : ''}${open}${panel}</section>`;
}

function visitList(visits) {
  const ui = state.ui, domains = [...new Set(visits.map(v => v.host))];
  const selected = domains.includes(state.historyFilter) ? state.historyFilter : '';
  const host = selected || domains[0];
  const when = v => new Date(v.at).toLocaleString(state.lang, {dateStyle:'short', timeStyle:'medium'});
  const duration = v => v.http_ms < 0 ? '—' : fill(ui.history_duration, { n: v.http_ms || '<1' });
  const bars = responseBars(visits, host).map(v => {
    const label = esc(when(v) + ' · ' + duration(v));
    return `<span title="${label}" role="img" aria-label="${label}"><i style="height:${v.height}%"></i>${v.http_ms < 0 ? '—' : ''}</span>`;
  }).join('');
  const rows = visits.filter(v => !selected || v.host === selected).map(v => `<tr>
    <td>${esc(when(v))}</td><td><button class="btn link" data-act="history-pick" title="${esc(ui.history_pick)}" data-host="${esc(v.host)}">${esc(v.host)}</button></td>
    <td>${esc(v.title)}</td><td class="num">${esc(duration(v))}</td></tr>`).join('');
  return `<div class="actions">
    <select id="history-filter" aria-label="${esc(ui.history_host)}"><option value="">${esc(ui.history_all)}</option>
      ${domains.map(h => `<option value="${esc(h)}" ${selected === h ? 'selected' : ''}>${esc(h)}</option>`).join('')}</select>
    <button class="btn sm" data-act="history-clear">${esc(ui.history_clear)}</button></div>
    <div><strong>${esc(ui.history_graph)} · ${esc(host)}</strong><div class="history-bars">${bars}</div>
      <p class="small">${esc(ui.history_chart_hint)}</p></div>
    <div class="table-wrap history-list"><table class="hosts">
      <thead><tr><th>${esc(ui.history_date)}</th><th>${esc(ui.history_host)}</th><th>${esc(ui.compare_verdict)}</th><th class="num">HTTP</th></tr></thead>
      <tbody>${rows}</tbody></table></div>`;
}

function imageDNSHTML() {
  if (state.phase !== 'done') return '';
  const step = state.steps.find(s => s.image_dns);
  if (!step) return '';
  const ui = state.ui, facts = Object.fromEntries(step.facts);
  const pick = state.verdict.id === 'content_image_dns' && facts['res.image_alt'];
  return `<section class="image-dns" aria-labelledby="image-dns-title">
    <h3 id="image-dns-title">${esc(fill(ui.image_dns, { host: facts['res.image_host'] }))}</h3>
    <div class="table-wrap"><table class="hosts" aria-labelledby="image-dns-title">
      <thead><tr><th scope="col">${esc(ui.image_dns_server)}</th><th scope="col" class="num">${esc(ui.image_dns_success)}</th>
        <th scope="col" class="num">${esc(ui.image_dns_time)}</th></tr></thead>
      <tbody>${step.image_dns.map(([name, score, ms]) => `<tr${pick === name ? ' class="pick"' : ''}>
        <th scope="row">${esc(name)}</th><td class="num">${esc(score)}</td><td class="num">${esc(ms)}</td></tr>`).join('')}</tbody>
    </table></div>
    <p class="muted small">${esc(ui.image_dns_method)}</p>
    ${step.image_dns_note ? `<p class="small">${esc(step.image_dns_note)}</p>` : ''}
  </section>`;
}

function siteStepsHTML() {
  const steps = `<ol class="steps">${stepsHTML()}</ol>`;
  const c = state.comparison;
  if (!c || state.phase !== 'done') return steps;
  const L = state.L, ui = state.ui;
  return `<div class="site-compare">
    <table aria-label="${esc(L.compare_title)}">
      <thead><tr><th scope="col">${esc(ui.compare_metric)}</th><th scope="col">${esc(L.compare_before)}</th><th scope="col">${esc(L.compare_after)}</th></tr></thead>
      <tbody>${c.rows.map(([label, before, after]) => `<tr><th scope="row">${esc(label)}</th><td>${esc(before)}</td><td>${esc(after)}</td></tr>`).join('')}</tbody>
    </table>
    <p>${esc(c.note)}</p>
    <details><summary>${esc(ui.compare_steps)}</summary>${steps}</details>
  </div>`;
}

// The verdict with its advice and the AI report buttons; extra goes under them.
function verdictCard(v, extra = '') {
  const ui = state.ui;
  return `<section class="verdict tone-${esc(v.tone)}" aria-live="polite">
      <div class="top"><span class="big" aria-hidden="true">${TONE[v.tone] ?? '!'}</span><span class="pill">${esc(v.confidence)}</span></div>
      <h2>${esc(v.title)}</h2><p>${esc(v.explain)}</p>
      <div class="advice"><b>${esc(ui.advice)}</b>${esc(v.advice)}</div>
      <div class="actions"><span class="split">
        <button class="btn primary" data-act="open">${esc(ui.save_report)}</button><button class="btn primary" data-act="copy">${esc(ui.copy)}</button>
      </span></div>${extra}</section>`;
}

const moreBarHTML = (hint = state.ui.more_hint) => `<button class="morebar" data-act="details" aria-expanded="${state.details}">${state.details
  ? `${esc(state.ui.hide_details)} ▴` : `${esc(state.ui.details)} <span>— ${esc(hint)}</span> ▾`}</button>`;

function hostsHTML() {
  const ui = state.ui;
  if (!state.hosts.length) return '';
  const rows = state.hosts.map(h => `<tr>
      <td class="host"><span class="dot ${esc(h.tone || 'none')}"></span>${esc(h.host)}${h.series ? seriesButton(h.host,state.T,esc):''}</td>
      <td>${esc(h.kinds)}</td>
      <td class="num">${pingCell(h)}</td>
      <td class="num">${h.kbps ? `${h.kbps} ${esc(ui.kbps)}` : '—'}</td>
      <td class="num">${h.requests ? (h.failed ? `${h.requests} <span class="bad">(${h.failed} ✗)</span>` : h.requests) : '—'}</td>
      <td>${esc(h.result || ui.not_checked)}</td>
    </tr>`).join('');
  return `<div class="details-title">${esc(ui.hosts_title)}</div>
    <div class="table-wrap"><table class="hosts">
      <thead><tr><th>${esc(ui.col_host)}</th><th>${esc(ui.col_kinds)}</th><th class="num">${esc(ui.col_ping)}</th>
        <th class="num">${esc(ui.col_speed)}</th><th class="num">${esc(ui.col_requests)}</th><th>${esc(ui.col_result)}</th></tr></thead>
      <tbody>${rows}</tbody></table></div>`;
}

// A server's ping, with the tries that lost a packet.
const pingCell = h => h.ping_ms
  ? `${h.ping_ms} ${esc(state.L.ms)}${h.lost ? ` · <span class="bad">${esc(fill(state.ui.lost, h))}</span>` : ''}` : '—';
// A file's address for one cell: no scheme, a long path cut in the middle (the full one on hover).
const shortFile = f => { f = f.replace(/^https?:\/\//, ''); return f.length > 70 ? `${f.slice(0, 42)}…${f.slice(-25)}` : f; };

function slowHTML() {
  const ui = state.ui;
  if (!state.slow.length) return '';
  const bars = resourceBars(state.slow);
  const rows = state.slow.map((f, index) => {
    const bar = bars[index], duration = num(f.ms / 1000) + (f.unfinished ? '+' : '');
    const label = fill(ui.timeline_file, { start: num(f.start_ms / 1000), duration });
    return `<tr>
      <td class="host" title="${esc(f.file)}">${esc(shortFile(f.file))}</td>
      <td>${esc(f.kind)}</td>
      <td class="num"><div class="resource-bar" title="${esc(label)}" role="img" aria-label="${esc(label)}">
        <span class="track"><i class="${f.unfinished ? 'pending' : ''}" style="left:${bar.left}%;width:${bar.width}%"></i></span>
        ${duration} ${esc(ui.sec)}</div></td>
      <td>${esc(f.where)}</td>
      <td class="num">${pingCell(f)}</td>
    </tr>`;
  }).join('');
  return `<div class="details-title">${esc(ui.slow_title)}</div>
    <div class="muted small">${esc(ui.timeline_hint)}</div>
    <div class="table-wrap"><table class="hosts">
      <thead><tr><th>${esc(ui.col_file)}</th><th>${esc(ui.col_kind)}</th><th>${esc(ui.timeline)}</th>
        <th>${esc(ui.col_where)}</th><th class="num">${esc(ui.col_server_ping)}</th></tr></thead>
      <tbody>${rows}</tbody></table></div>`;
}

// The person's own browser record against whynet's browser.
function ownHTML() {
  const o = state.own, ui = state.ui;
  if (!o) return '';
  const sum = fill(ui.own_sum, o) + (o.shown_ms ? fill(ui.own_shown, { s: num(o.shown_ms / 1000) }) : '');
  const rows = (o.rows || []).map(r => `<tr>
      <td class="host" title="${esc(r.file)}">${esc(shortFile(r.file))}</td>
      <td>${esc(r.kind)}${r.site ? ` <span class="tag site">${esc(ui.own_tag_site)}</span>` : r.ad ? ` <span class="tag">${esc(ui.own_tag_ad)}</span>` : ''}</td>
      <td class="num">${r.ms ? `${num(r.ms / 1000)} ${esc(ui.sec)}` : '—'}</td>
      <td class="bad">${esc(r.what)}</td>
      <td class="${r.whynet_ok ? 'good' : 'dim'}">${esc(r.whynet)}</td>
    </tr>`).join('') + (o.more_ads ? `<tr><td class="dim" colspan="5">${esc(fill(ui.own_more_ads, { n: o.more_ads }))}</td></tr>` : '');
  return `<div class="details-title">${esc(ui.own_table)}</div><div class="own-sum">${esc(sum)}</div>${rows ? `
    <div class="table-wrap"><table class="hosts">
      <thead><tr><th>${esc(ui.col_file)}</th><th>${esc(ui.col_kind)}</th><th class="num">${esc(ui.col_time)}</th>
        <th>${esc(ui.own_col_what)}</th><th>${esc(ui.own_col_whynet)}</th></tr></thead>
      <tbody>${rows}</tbody></table></div>` : ''}`;
}

function detailsHTML() {
  return `<div class="details">${ownHTML()}${slowHTML()}${hostsHTML()}
    <div class="details-title">${esc(state.ui.facts_title)}</div><div class="details-grid">${factCards(state.steps)}</div></div>`;
}

const factCards = steps => steps.map(s =>
  `<div class="fact-card"><b>${GLYPH[s.status] ?? ''} ${esc(s.name)}</b>${(s.facts || []).map(([k, v]) => `<span>${esc(k)}:</span> ${esc(v)}`).join('<br>')}</div>`).join('');

function modalHTML() {
  const ui = state.ui;
  return `<div class="m-back" data-act="backdrop"><div class="m" role="dialog" aria-modal="true" aria-labelledby="m-title">
      <h2 id="m-title">${esc(ui.report_title)}</h2>
      <p>${esc(ui.report_hint)}</p>
      <label><input type="checkbox" id="reveal" ${state.reveal ? 'checked' : ''}> ${esc(ui.reveal)}</label>
      <pre id="preview" tabindex="0"></pre>
      <div class="actions">
        <button class="btn primary" data-act="save">${esc(ui.save)}</button>
        <button class="btn" data-act="copy">${esc(ui.copy)}</button>
        <button class="btn link" data-act="close">${esc(ui.close)}</button>
      </div></div></div>`;
}

// "[F12]" is a key, "**Network**" is bold: the instructions' only markup.
const rich = t => esc(t).replace(/\[([^\]]+)\]/g, '<kbd>$1</kbd>').replace(/\*\*(.+?)\*\*/g, '<b>$1</b>');

function ownModalHTML() {
  const ui = state.ui, m = state.ownModal, ff = m.tab === 'firefox';
  const steps = (ff ? ['own_f1', 'own_f2', 'own_f3'] : ['own_c1', 'own_c2', 'own_c3']).map((k, i) =>
    `<li><span>${rich(ui[k])}${i === 2 ? `<small>${esc(ui[ff ? 'own_f3_hint' : 'own_c3_hint'])}</small>` : ''}</span></li>`).join('');
  return `<div class="m-back" data-act="own-backdrop"><div class="m own" id="own-dialog" role="dialog" aria-modal="true" aria-labelledby="own-title">
      <h2 id="own-title">${esc(ui.own_title)}</h2>
      <p>${esc(ui.own_lead)}</p>
      <div class="seg small" role="tablist">
        <button type="button" role="tab" data-act="own-tab" data-tab="chromium" aria-selected="${!ff}">${esc(ui.own_tab_chromium)}</button>
        <button type="button" role="tab" data-act="own-tab" data-tab="firefox" aria-selected="${ff}">${esc(ui.own_tab_firefox)}</button>
      </div>
      <ol class="howto">${steps}</ol>
      <div class="drop"><b>${rich(ui.own_drop)}</b><span>${esc(ui.own_drop_hint)}</span></div>
      ${m.msg ? `<div class="own-msg ${esc(m.status)}" role="alert">${m.status === 'reading' ? '<span class="spin"></span>' : ''}${esc(m.msg)}</div>` : ''}
      <div class="private">${esc(ui.own_private)}</div>
      <div class="actions end">
        <button class="btn" data-act="own-pick" ${m.status === 'reading' ? 'disabled' : ''}>${esc(ui.own_pick_btn)}</button>
        <button class="btn primary" data-act="own-paste" ${m.status === 'reading' ? 'disabled' : ''}>${esc(ui.own_paste)}</button>
        <button class="btn link" data-act="own-close">${esc(ui.close)}</button>
      </div></div></div>`;
}

/* ---------- Popular sites ---------- */

const siteRowHTML = (r, done) => `<button type="button" class="pitem" data-act="site-open" data-host="${esc(r.host)}"${done ? '' : ' disabled'}>
    <span class="ico ${r.tone || (done ? 'skip' : 'run')}">${r.tone ? TONE[r.tone] : done ? '—' : ''}</span>
    <span class="pname"><b>${esc(r.host)}</b><small>${esc(r.text)}</small></span></button>`;

function sitesHTML() {
  const S = state.S, st = state.sites, done = st.phase === 'done';
  const rows = done ? st.view.rows : st.rows;
  const groups = ['ru', 'world'].map(z => rows.some(r => r.zone === z)
    ? `<div class="pgrp">${esc(S['zone_' + z])}</div>${rows.filter(r => r.zone === z).map(r => siteRowHTML(r, done)).join('')}` : '').join('');
  let right;
  if (done) {
    const v = st.view, again = `<button class="btn" data-act="sites-start">${esc(S.again)}</button>`;
    const health = ['sites_no_internet', 'sites_dns_down', 'sites_clock', 'sites_none'].includes(v.verdict.id)
      ? `<button class="btn" data-act="site-health">${esc(state.ui.site_health)}</button>` : '';
    right = verdictCard(v.verdict, `${v.note ? `<p class="small">${esc(v.note)}</p>` : ''}<p class="small">${esc(S.pick)}</p>
      <div class="actions">${health}${again}</div>`);
  } else {
    const n = rows.filter(r => r.tone).length;
    right = `<section class="verdict waiting" aria-live="polite"><strong>${esc(fill(S.running, { done: n, total: rows.length }))}</strong>
      <progress max="${rows.length}" value="${n}"></progress>
      <div class="actions"><button class="btn" data-act="sites-stop">${esc(S.stop)}</button></div></section>`;
  }
  return `<div class="grid sites"><div class="plist sites">${groups}</div>${right}</div>`;
}

async function startSites() {
  const st = state.sites;
  if (checkBusy()) return;
  Object.assign(st, { phase: 'running', rows: state.siteRows.map(r => ({ ...r })), view: null, shown: true });
  Object.assign(state, { error: '', details: false, modal: false });
  render();
  try { Object.assign(st, { phase: 'done', view: await CheckSites() }); }
  catch (err) { Object.assign(st, { phase: 'idle', shown: false }); state.error = err?.message ?? String(err); }
  render();
}

EventsOn('site-row', r => {
  const st = state.sites, i = st.rows.findIndex(x => x.host === r.host);
  if (st.phase !== 'running' || i < 0) return;
  st.rows[i] = r;
  render();
});

/* ---------- Stability check ---------- */

const LINK_COLOR = { router: 'var(--router)', beyond: 'var(--beyond)', ctl_ru: 'var(--ping)', ctl_world: 'var(--world)', server: 'var(--fps)' };
const ENOUGH = 180, MIN_SECONDS = 30, LIVE_POINTS = 240; // 3 minutes; 2 minutes of 0.5 s ticks on the live chart
const CPU_BUSY = 90; // live.CPUBusy
const STALLS_BAR = 3; // live.stallsBar: this many stalls make a verdict
const FPS_COLOR = '#3f8f7a', STALL_COLOR = '#ff6b5e', AWAY_COLOR = '#3a4652'; // away: lighter than the lane's #1f2a35 or it vanishes
const num = v => v < 10 ? v.toLocaleString(state.lang, { maximumFractionDigits: 1 }) : String(Math.round(v));
const ms = v => (v == null || v < 0) ? '—' : `${num(v)} ${state.L.ms}`;
const clock = s => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
const linkName = id => state.live.links.find(l => l.id === id)?.name ?? id;

function plotLine(values, count, width, y, color, weight) {
  return segments(values, count, width, y).map(points => {
    if (points.length === 1) {
      const [x, cy] = points[0].split(',');
      return `<circle cx="${x}" cy="${cy}" r="2" fill="${color}"/>`;
    }
    return `<polyline fill="none" stroke="${color}" stroke-width="${weight}" stroke-linejoin="round" vector-effect="non-scaling-stroke" points="${points.join(' ')}"/>`;
  }).join('');
}

function metricSVG(values, n, color, stalls = [], marks = []) {
  const max = Math.max(20, Math.ceil((Math.max(...values) + 1) / 20) * 20);
  const x = i => 900 * i / Math.max(1, n - 1);
  const events = stalls.map((stall, i) => stall ? `<path d="M${x(i)} 0v100" stroke="${STALL_COLOR}" stroke-width="3"/>` : '').join('');
  const flags = marks.map(i => `<path d="M${x(i)} 0v100" stroke="var(--lag)" stroke-width="2" stroke-dasharray="5 3"/>`).join('');
  return `<div class="metric" data-max="${max}"><span>${max}</span><span>${max / 2}</span><span>0</span>
    <i style="background:${color}"></i><svg viewBox="0 0 900 100" preserveAspectRatio="none" aria-hidden="true">${events}${flags}
    ${plotLine(values, n, 900, v => 100 - v * 100 / max, color, 2)}</svg></div>`;
}

function overviewHTML(v) {
  const { chart, links } = v, L = state.L;
  const id = overviewLink(links, chart.series), ping = chart.series[id]?.ms || [];
  const n = ping.length;
  if (!n) return '';
  const marks = (v.lags || []).map(m => Math.min(n - 1, Math.round(m.at / chart.step)));
  const peak = peakIndex(ping);
  const fps = chart.fps?.length ? `<div class="metric-title fps">${esc(L.fps_label)} <b id="fps-value"></b></div>
    ${metricSVG(chart.fps, n, 'var(--fps)', chart.stall, marks)}` : '';
  return `<div class="overview" data-link="${esc(id)}">
    <div class="charthead"><output id="elapsed"></output>
      ${ping[peak] >= 0 ? `<button class="btn link" data-act="peak" data-index="${peak}">${esc(L.chart_peak)} · ${clock(Math.floor(peak * chart.step))}</button>` : ''}</div>
    <div class="graphs"><div class="metric-title">${esc(linkName(id))} <b id="ping-value"></b></div>
      ${metricSVG(ping, n, 'var(--ping)', [], marks)}${fps}
      <input id="seek" type="range" min="0" max="${n - 1}" value="${state.live.index ?? peak}" aria-label="${esc(L.chart_time)}">
    </div>
    <div class="axis">${[0, .25, .5, .75, 1].map(f => `<span>${clock(Math.floor(f * (n - 1) * chart.step))}</span>`).join('')}</div>
    ${!fps && !state.live.frames ? `<small>${esc(L.fps_off)}</small>` : ''}
  </div>`;
}

// What a point with no fps says: the game was not in front, or the frame recording had already broken off.
function awayText(v, i) {
  const end = v.frames?.end_s;
  return end && i * v.chart.step >= end ? state.L.tip_game_cut : state.L.tip_game_away;
}

function showSample(i) {
  const seek = $('seek');
  if (!seek) return;
  const panel = seek.closest('.overview'), chart = state.live.view.chart, L = state.L;
  seek.value = i;
  i = state.live.index = +seek.value;
  const pos = 100 * i / Math.max(1, +seek.max) + '%';
  panel.style.setProperty('--pos', pos);
  $('full-fps')?.style.setProperty('--pos', pos);
  const ping = chart.series[panel.dataset.link].ms[i];
  panel.querySelectorAll('.metric').forEach((band, j) => {
    const v = j ? chart.fps[i] : ping, dot = band.querySelector('i');
    dot.hidden = v == null || v < 0;
    if (!dot.hidden) dot.style.top = (100 - 100 * v / band.dataset.max) + '%';
  });
  $('elapsed').textContent = clock(Math.floor(i * chart.step));
  $('ping-value').textContent = pingLabel(ping, L, ms);
  if ($('fps-value')) {
    const f = chart.fps[i];
    $('fps-value').textContent = f == null || f < 0 ? awayText(state.live.view, i) : fill(L.frames_now, { fps: Math.round(f) });
  }
  seek.setAttribute('aria-valuetext', [$('elapsed'), $('ping-value'), $('fps-value')].filter(Boolean).map(el => el.textContent).join(' · '));
  const cur = $('cursor');
  if (cur) {
    const x = 900 * i / Math.max(1, +seek.max);
    cur.setAttribute('x1', x);
    cur.setAttribute('x2', x);
  }
}


// Lines: one per link, ms on a fixed scale to 550 (game pings and the spikes above them).
function linesSVG(series, ids, n, w, marks = []) {
  const H = 180, max = 550, y = v => H - 8 - (Math.min(v, max) / max) * (H - 16);
  let svg = '';
  for (const g of [100, 250, 500]) svg += `<line x1="0" x2="${w}" y1="${y(g)}" y2="${y(g)}" stroke="var(--line)"/><text x="4" y="${y(g) - 3}" fill="var(--muted)" font-size="10" font-family="JetBrains Mono, monospace">${g}</text>`;
  for (const id of [...ids].reverse()) {
    svg += plotLine(series[id] || [], n, w, y, LINK_COLOR[id], id === 'router' ? 1.8 : 1.4);
  }
  return svg + lagSVG(marks, n, w);
}

// Lanes: one row per link; red where the link caused trouble, pale red where it repeated a nearer link's.
function lanesSVG(chart, ids, n, w, marks = []) {
  const cpu = chart.cpu?.length ? chart.cpu : null, fps = chart.fps?.length ? chart.fps : null;
  const H = 180, top = 6, lh = (H - top * 2) / (ids.length + (cpu ? 1 : 0) + (fps ? 1 : 0)), cw = w / Math.max(n, 1);
  let svg = '';
  ids.forEach((id, li) => {
    const y = top + li * lh, s = chart.series[id];
    svg += `<rect x="0" y="${y + 3}" width="${w}" height="${lh - 6}" fill="#1f3529"/>`;
    for (let i = 0; i < n; i++) {
      const st = s.state[i];
      if (!st && s.ms[i] >= 0) continue;
      const own = st === 1;
      const color = s.ms[i] === UNMEASURED ? AWAY_COLOR
        : s.ms[i] === -1 ? (own || !st ? '#ff4d3d' : '#ff4d3d55') : (own ? '#f07468' : '#f0746855');
      svg += `<rect x="${(i * cw).toFixed(2)}" y="${y + 3}" width="${Math.max(cw, 1.2).toFixed(2)}" height="${lh - 6}" fill="${color}"/>`;
    }
    svg += laneLabel(y, lh, linkName(id));
  });
  // The computer's lane: a bar per point as high as the CPU load, orange from CPU_BUSY up.
  if (cpu) {
    const y = top + ids.length * lh + 3, h = lh - 6;
    svg += `<rect x="0" y="${y}" width="${w}" height="${h}" fill="#1f2a35"/>`;
    cpu.forEach((p, i) => {
      if (p <= 0) return;
      svg += `<rect x="${(i * cw).toFixed(2)}" y="${(y + h - h * p / 100).toFixed(2)}" width="${Math.max(cw, 1.2).toFixed(2)}" height="${(h * p / 100).toFixed(2)}" fill="${p >= CPU_BUSY ? '#f0a35e' : '#4f6a85'}"/>`;
    });
    svg += laneLabel(y - 3, lh, state.L.link_cpu);
  }
  // The game's lane: a bar per point as high as its fps against the usual, red at a stall, grey while
  // another window was in front.
  if (fps) {
    const y = top + (ids.length + (cpu ? 1 : 0)) * lh + 3, h = lh - 6;
    const shown = fps.filter(f => f > 0).sort((a, b) => a - b), usual = shown[Math.floor(shown.length / 2)] || 1;
    svg += `<rect x="0" y="${y}" width="${w}" height="${h}" fill="#1f2a35"/>`;
    fps.forEach((f, i) => {
      const x = (i * cw).toFixed(2), wd = Math.max(cw, 1.2).toFixed(2);
      if (chart.stall?.[i]) svg += `<rect x="${(i * cw - 1).toFixed(2)}" y="${y}" width="${Math.max(cw, 3).toFixed(2)}" height="${h}" fill="${STALL_COLOR}"/>`;
      else if (f < 0) svg += `<rect x="${x}" y="${y}" width="${wd}" height="${h}" fill="${AWAY_COLOR}"/>`;
      else if (f > 0) { const bh = h * Math.min(1, f / usual); svg += `<rect x="${x}" y="${(y + h - bh).toFixed(2)}" width="${wd}" height="${bh.toFixed(2)}" fill="${FPS_COLOR}"/>`; }
    });
    svg += laneLabel(y - 3, lh, state.L.link_frames);
  }
  return svg + lagSVG(marks, n, w);
}

function laneLabel(y, lh, text) {
  return `<text x="8" y="${y + lh / 2 + 4}" fill="#e2e8ec" font-size="11.5" font-family="Golos Text, Segoe UI, sans-serif" paint-order="stroke" stroke="#1c252e" stroke-width="3">${esc(text)}</text>`;
}

// A "лагнуло" mark: the line where the keys were pressed, and the 10 s before it shaded — where
// whynet looked for the jump the person meant (people press a second or three late).
function lagSVG(marks, n, w) {
  const x = i => (n > 1 ? (i / (n - 1)) * w : 0);
  return marks.map(({ i, back }) => {
    const x0 = x(Math.max(0, i - back)), x1 = x(i);
    return `<rect x="${x0}" y="0" width="${Math.max(0, x1 - x0)}" height="180" fill="#c792ea" opacity=".13"/>
      <line x1="${x1}" x2="${x1}" y1="0" y2="180" stroke="#c792ea" stroke-width="1.5" stroke-dasharray="4 3" vector-effect="non-scaling-stroke"/>
      <rect x="${x1 - 26}" y="2" width="52" height="15" rx="4" fill="#c792ea"/><text x="${x1}" y="13" text-anchor="middle" fill="#1b1124" font-size="10.5" font-weight="600" font-family="Golos Text, Segoe UI, sans-serif">${esc(state.L.mark?.toLowerCase())}</text>`;
  }).join('');
}

function legendHTML(view) {
  const L = state.L;
  if (view === 'lanes') return `<span><span class="lane-key" style="background:#1f3529"></span>${esc(L.legend_calm)}</span>
    <span><span class="lane-key" style="background:#f07468"></span>${esc(L.legend_own)}</span>
    <span><span class="lane-key" style="background:#f0746855"></span>${esc(L.legend_repeat)}</span>
    <span><span class="lane-key" style="background:#ff4d3d"></span>${esc(L.legend_lost)}</span>
    <span><span class="lane-key" style="background:#c792ea"></span>${esc(L.legend_lag)}</span>`
    + (Object.values(state.live.view?.chart.series ?? {}).some(s => s.ms.includes(UNMEASURED))
      ? `<span><span class="lane-key" style="background:${AWAY_COLOR}"></span>${esc(L.unmeasured)}</span>` : '')
    + (state.live.view?.chart.cpu?.length ? `<span><span class="lane-key" style="background:#4f6a85"></span>${esc(L.legend_cpu)}</span>
    <span><span class="lane-key" style="background:#f0a35e"></span>${esc(L.legend_cpu_busy)}</span>` : '')
    + (state.live.view?.chart.fps?.length ? `<span><span class="lane-key" style="background:${FPS_COLOR}"></span>${esc(L.legend_frames)}</span>
    <span><span class="lane-key" style="background:${STALL_COLOR}"></span>${esc(L.legend_stall)}</span>
    <span><span class="lane-key" style="background:${AWAY_COLOR}"></span>${esc(L.legend_away)}</span>` : '');
  return state.live.links.map(l => `<span><span class="key" style="background:${LINK_COLOR[l.id]}"></span>${esc(l.name)}</span>`).join('');
}

function liveChainRecHTML() {
  const lv = state.live;
  return lv.links.map(l => `<li id="link-${l.id}"><span class="ico run"></span>
      <span class="what"><span class="key" style="background:${LINK_COLOR[l.id]}"></span>${esc(l.name)}<small>${esc(l.addr)}</small></span>
      <span class="num"></span></li>`).join('')
    + (lv.framesState === 'recorded' ? `<li id="link-frames" class="sep"><span class="ico wait"></span>
      <span class="what"><span class="key" style="background:${FPS_COLOR}"></span>${esc(state.L.link_frames)}<small>${esc(state.L.frames_waiting)}</small></span>
      <span class="num"></span></li>` : '');
}

// The game's row while recording: its exe once found, fps now (— while it is not in front), stalls so far.
function patchFramesRow() {
  const li = $('link-frames'), g = state.live.game, L = state.L;
  if (!li || !g) return;
  const warn = g.stalls > 0, ico = li.querySelector('.ico');
  if (!ico.classList.contains(warn ? 'warn' : 'run')) { ico.className = `ico ${warn ? 'warn' : 'run'}`; ico.textContent = warn ? '!' : ''; }
  li.querySelector('small').textContent = g.exe;
  const html = `${esc(L.now)} <b>${g.fps > 0 ? esc(fill(L.frames_now, { fps: Math.round(g.fps) })) : '—'}</b><br>${esc(fill(L.frames_stalls_now, { n: g.stalls }))}`;
  const num = li.querySelector('.num');
  if (num.dataset.v !== html) { num.innerHTML = html; num.dataset.v = html; }
}

// Numbers change in place: replacing the rows every second would restart the spinners and jerk them.
function patchLiveChain() {
  const lv = state.live, L = state.L;
  for (const l of lv.links) {
    const li = $(`link-${l.id}`);
    if (!li) continue;
    const own = lv.own[l.id] || 0, ico = li.querySelector('.ico');
    li.classList.toggle('bad', own > 0);
    if (own > 0 !== ico.classList.contains('warn')) {
      ico.className = `ico ${own > 0 ? 'warn' : 'run'}`;
      ico.textContent = own > 0 ? '!' : '';
    }
    const html = `${esc(L.now)} <b>${ms(lv.now[l.id])}</b><br>${esc(fill(L.own, { n: own }))}`;
    const num = li.querySelector('.num');
    if (num.dataset.v !== html) { num.innerHTML = html; num.dataset.v = html; }
  }
  patchFramesRow();
}

function progressKey(sec) { return `${sec < MIN_SECONDS}${sec >= ENOUGH}`; }

function progressHTML(sec) {
  const L = state.L, early = sec < MIN_SECONDS, full = sec >= ENOUGH;
  return `<div class="bar"><div class="fill ${early ? 'early' : ''}" style="width:${Math.min(100, sec / ENOUGH * 100)}%"></div>
      <div class="tick" style="left:${MIN_SECONDS / ENOUGH * 100}%"></div>${full ? '' : '<div class="tick" style="left:calc(100% - 2px)"></div>'}</div>
    <div class="labels"><span style="left:calc(${MIN_SECONDS / ENOUGH * 100}% - 26px)" class="${early ? '' : 'ok'}">${esc(L.progress_verdict)}</span>
      <span style="right:0" class="${full ? 'ok' : ''}">${esc(full ? L.progress_full : L.progress_enough)}</span></div>`;
}

function liveRecHTML() {
  const lv = state.live, L = state.L, sec = lv.seconds;
  return `<div class="grid"><ol class="chain" id="live-chain">${liveChainRecHTML()}</ol>
    <section class="verdict" aria-live="off">
      <div class="rec"><span class="dotrec"></span><span class="t" id="live-time">${clock(sec)}</span><span class="muted">${esc(L.recording)}</span>
        <span class="lags" id="live-lags">${lv.lags ? esc(fill(L.lag_count, { n: lv.lags })) : ''}</span></div>
      <div class="prog" id="live-prog">${progressHTML(sec)}</div>
      <div class="chartbox"><svg class="chart" id="live-chart" viewBox="0 0 600 180" preserveAspectRatio="none"></svg></div>
      <div class="legend">${legendHTML('lines')}<span>· ${esc(L.chart_live)}</span></div>
      ${lv.framesState === 'recorded' ? `<div id="live-fps" class="muted"></div>` : ''}
      <p class="muted" id="live-hint"></p>
      ${state.capture.traffic?`<div id="live-traffic">${currentRates(lv.meter,state.T,esc)}</div>`:''}
      ${lv.framesState === 'declined' || lv.framesState === 'failed' ? `<p class="muted">${esc(L['frames_' + lv.framesState])}</p>` : ''}
      <div class="actions"><button class="btn primary" data-act="live-done" id="live-done"></button>
        <button class="btn" data-act="live-mark">${esc(L.mark)}</button>
        <button class="btn link" data-act="live-cancel">${esc(L.cancel)}</button></div>
    </section></div>`;
}

// Patches the recording screen in place: a full render every second would pull the buttons from under the cursor.
function updateLiveRec() {
  const lv = state.live, L = state.L, sec = lv.seconds;
  if (lv.phase !== 'recording' || !$('live-time')) return;
  $('live-time').textContent = clock(sec);
  $('live-lags').textContent = lv.lags ? fill(L.lag_count, { n: lv.lags }) : '';
  const prog = $('live-prog'), key = progressKey(sec);
  if (prog.dataset.k !== key) { prog.innerHTML = progressHTML(sec); prog.dataset.k = key; }
  else prog.querySelector('.fill').style.width = `${Math.min(100, sec / ENOUGH * 100)}%`;
  patchLiveChain();
  if ($('live-traffic')) $('live-traffic').innerHTML=currentRates(lv.meter,state.T,esc);
  const early = sec < MIN_SECONDS, done = $('live-done');
  done.disabled = early;
  done.textContent = early ? fill(L.done_in, { n: MIN_SECONDS - sec }) : L.done;
  $('live-hint').textContent = early ? fill(L.rec_hint_early, { n: MIN_SECONDS - sec }) : L.rec_hint;
  const n = Math.min(LIVE_POINTS, Math.max(0, ...Object.values(lv.series).map(s => s.length)));
  const recent = Object.fromEntries(Object.entries(lv.series).map(([id, s]) => [id, s.slice(-LIVE_POINTS)]));
  $('live-chart').innerHTML = linesSVG(recent, lv.links.map(l => l.id), n, 600);
  if ($('live-fps') && lv.game) {
    $('live-fps').innerHTML = esc(L.fps_live) + metricSVG(lv.fps, lv.fps.length, 'var(--fps)');
  }
  fitWindow(); // the hint changes length once the verdict is available: the window follows
}

function liveDoneChainHTML(v) {
  const L = state.L;
  return v.links.map(l => {
    const bad = l.state === 'unstable', missing = l.state === 'unmeasured', silent = missing || l.state === 'silent';
    const sub = missing ? L.unmeasured : l.stand_in ? fill(L.stand_in, { addr: l.stand_in }) : silent ? L.silent : '';
    return `<li class="${bad ? 'bad' : silent ? 'warn' : ''}"><span class="ico ${bad ? 'fail' : silent ? 'warn' : 'ok'}">${bad ? '!' : silent ? '—' : '✓'}</span>
      <span class="what">${esc(l.name)}<small>${esc(l.addr)}</small></span>
      <span class="num">${silent ? '' : `${esc(L.usual)} <b>${ms(l.median)}</b><br>${esc(L.up_to)} <b>${ms(l.worst)}</b><br>`}${missing ? '—' : esc(fill(L.own, { n: l.own }))}</span>
      ${sub ? `<span class="sub">${esc(sub)}</span>` : ''}</li>`;
  }).join('') + (v.frames ? framesDoneRow(v.frames) : '');
}

function framesDoneRow(f) {
  const L = state.L, bad = f.stalls_total >= STALLS_BAR;
  return `<li class="sep${bad ? ' warn' : ''}"><span class="ico ${bad ? 'warn' : 'ok'}">${bad ? '!' : '✓'}</span>
    <span class="what">${esc(L.link_frames)}<small>${esc(f.exe)}</small></span>
    <span class="num">${esc(L.usual)} <b>${esc(fill(L.frames_now, { fps: Math.round(f.fps_median) }))}</b><br>${esc(L.frames_worst_label)} <b>${ms(f.worst_ms)}</b><br>${esc(fill(L.frames_stalls_now, { n: f.stalls_total }))}</span></li>`;
}

function compareHTML(c) {
  const L = state.L;
  return `<div class="table-wrap"><table class="hosts compare">
    <thead><tr><th>${esc(c.link)}</th><th class="num">${esc(L.compare_before)}</th><th class="num">${esc(L.compare_after)}</th></tr></thead>
    <tbody>${c.rows.map(r => `<tr><td>${esc(r.label)}</td><td class="num">${esc(r.before)}</td><td class="num ${r.better ? 'good' : r.worse ? 'bad' : ''}">${esc(r.after)}</td></tr>`).join('')}</tbody></table></div>`;
}

function liveDoneHTML() {
  const v = state.live.view, L = state.L, ui = state.ui, d = v.verdict;
  return `<section class="verdict summary tone-${esc(d.tone)}">
      <div class="top"><span class="big" aria-hidden="true">${TONE[d.tone] ?? '!'}</span><span class="pill">${esc(d.confidence)}</span><span class="muted">${clock(v.seconds)}</span></div>
      <h2 aria-live="polite">${esc(d.title)}</h2><p>${esc(d.explain)}</p>
      ${overviewHTML(v)}
      ${v.extras?.length ? `<div class="extras">${v.extras.map(x => `<span>${esc(x)}</span>`).join('')}</div>` : ''}
      ${v.note ? `<p class="muted">${esc(v.note)}</p>` : ''}
      ${v.compare ? compareHTML(v.compare) : ''}
      <div class="advice"><b>${esc(ui.advice)}</b>${esc(d.advice)}</div>
      <div class="actions">
        <button class="btn primary" data-act="open">${esc(ui.save_report)}</button>
        <button class="btn" data-act="live-again">${esc(L.again)}</button>
        ${letterButton(state.T,esc)}
        <button class="btn" data-act="copy">${esc(ui.copy)}</button>
        <button class="btn link" data-act="live-settings">${esc(ui.settings)}</button>
      </div>${suggestion(nextStep(d.id),state.T,esc)}</section>
    ${evidenceTables(v,state.T,esc)}
    ${moreBarHTML(L.chart_more)}
    ${state.details ? liveDetailsHTML(v) : ''}`;
}

function liveDetailsHTML(v) {
  const L = state.L, view = state.live.chart;
  const links = `<div class="table-wrap"><table class="hosts"><thead><tr><th>${esc(L.col_link)}</th><th>${esc(L.col_addr)}</th>
      <th class="num">${esc(L.col_usual)}</th><th class="num">${esc(L.col_p95)}</th><th class="num">${esc(L.col_worst)}</th>
      <th class="num">${esc(L.col_loss)}</th><th class="num">${esc(L.col_own)}</th></tr></thead><tbody>
      ${v.links.map(l => { const bad = l.state === 'unstable', missing = l.state === 'unmeasured', silent = missing || l.state === 'silent';
        return `<tr><td><span class="dot ${bad ? 'bad' : silent ? 'warn' : 'ok'}"></span>${esc(l.name)}</td>
        <td class="host">${esc(l.addr)}${l.stand_in ? ` → ${esc(l.stand_in)}` : ''}</td><td class="num">${silent ? '—' : ms(l.median)}</td>
        <td class="num ${bad ? 'bad' : ''}">${silent ? '—' : ms(l.p95)}</td><td class="num ${bad ? 'bad' : ''}">${silent ? '—' : ms(l.worst)}</td>
        <td class="num">${missing ? '—' : num(l.loss_pct) + ' %'}</td><td class="num ${bad ? 'bad' : ''}">${missing ? '—' : l.own}</td></tr>`; }).join('')}</tbody></table></div>`;
  const trace = v.trace?.length ? `<div class="details-title">${esc(v.trace_title)}</div>
    <div class="table-wrap"><table class="hosts"><thead><tr><th class="num">${esc(L.col_ttl)}</th><th>${esc(L.col_node)}</th><th>${esc(L.col_network)}</th>
      <th class="num">${esc(L.col_loss)}</th><th class="num">${esc(L.col_trace_ms)}</th><th>${esc(L.col_note)}</th></tr></thead><tbody>
      ${v.trace.map(h => `<tr><td class="num">${h.ttl}</td><td class="host">${esc(h.addr)}</td><td>${esc(h.network)}</td>
        <td class="num">${h.lost} / ${h.sent}</td><td class="num">${h.addr === '*' ? '—' : `${num(h.median)} / ${num(h.worst)} ${esc(L.ms)}`}</td>
        <td class="${h.bad ? 'bad' : ''}">${esc(h.note)}</td></tr>`).join('')}</tbody></table></div>` : '';
  const w = v.wifi?.last;
  const wifi = w ? `<div class="fact-card"><b>${esc(L.wifi_title)}</b><span>${esc(L.wifi_signal)}:</span> ${v.wifi.avg_signal_pct} %${w.rssi_dbm ? ` (${w.rssi_dbm} dBm)` : ''}<br>
      <span>${esc(L.wifi_band)}:</span> ${esc((w.band || '?').replace('.', state.lang === 'ru' ? ',' : '.'))} ${esc(L.ghz)}${w.channel ? `, ${esc(L.wifi_channel)} ${w.channel}` : ''}<br>
      ${w.phy ? `<span>${esc(L.wifi_phy)}:</span> ${esc(w.phy)}<br>` : ''}${w.rx_mbps ? `<span>${esc(L.wifi_rate)}:</span> ${w.rx_mbps} ${esc(L.mbps)}<br>` : ''}
      <span>${esc(L.wifi_ssid_hidden)}</span></div>` : '';
  const lags = v.lags?.length ? `<div class="fact-card"><b>${esc(L.lags_title)}</b>${v.lags.map(m => `<span>${esc(m.time)}:</span> ${esc(m.text)}`).join('<br>')}</div>` : '';
  const f = v.frames;
  const frames = f ? `<div class="fact-card"><b>${esc(L.frames_title)}</b><span>${esc(L.card_game)}:</span> ${esc(fill(L.card_front, { exe: f.exe, pct: num(f.front_pct) }))}<br>
      <span>${esc(L.card_fps)}:</span> ${esc(fill(L.card_fps_val, { fps: Math.round(f.fps_median), low: Math.round(f.fps_low1) }))}<br>
      <span>${esc(L.frames_worst_label)}:</span> ${ms(f.worst_ms)}<br>
      <span>${esc(L.card_stalls)}:</span> ${esc(fill(L.card_stalls_val, { n: f.stalls_total, cpu: f.stalls_cpu }))}${f.pauses?.length ? `<br>
      <span>${esc(L.card_pauses)}:</span> ${f.pauses.length}` : ''}</div>` : '';
  const cpu = v.cpu ? `<div class="fact-card"><b>${esc(L.link_cpu)}</b>${esc(fill(L.cpu_line, { avg: v.cpu.avg_pct, max: v.cpu.max_pct, busy: v.cpu.busy_pct.toLocaleString(state.lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) }))}</div>` : '';
  return `<div class="details">
    <div class="charthead"><div class="details-title">${esc(L.chart_title)}</div>
      <div class="seg small" role="tablist"><button type="button" data-act="view-lanes" aria-selected="${view === 'lanes'}">${esc(L.view_lanes)}</button>
        <button type="button" data-act="view-lines" aria-selected="${view === 'lines'}">${esc(L.view_lines)}</button></div></div>
    <div class="chartbox hover" id="full-box"><svg class="chart" id="full-chart" viewBox="0 0 900 180" preserveAspectRatio="none"></svg>${view === 'lines' && v.chart.fps?.length ? `<div id="full-fps"><div class="metric-title fps">${esc(L.fps_label)}</div>${metricSVG(v.chart.fps, v.chart.fps.length, 'var(--fps)', v.chart.stall)}</div>` : ''}
      <div class="tip" id="tip" hidden></div></div>
    <div class="legend">${legendHTML(view)}</div>
    <div class="details-title">${esc(L.links_title)}</div>
    <ol class="chain results">${liveDoneChainHTML(v)}</ol>${links}${trace}
    ${frames || wifi || cpu || lags ? `<div class="details-grid">${frames}${wifi}${cpu}${lags}</div>` : ''}</div>`;
}

function drawFullChart() {
  const v = state.live.view, svg = $('full-chart');
  if (!v || !svg) return;
  const ids = v.links.map(l => l.id), n = Math.max(...ids.map(id => v.chart.series[id]?.ms.length || 0));
  const marks = (v.lags || []).map(m => ({ i: Math.round(m.at / v.chart.step), back: Math.round(m.back / v.chart.step) }));
  svg.innerHTML = (state.live.chart === 'lanes' ? lanesSVG(v.chart, ids, n, 900, marks)
    : linesSVG(Object.fromEntries(ids.map(id => [id, v.chart.series[id].ms])), ids, n, 900, marks))
    + '<line id="cursor" x1="-10" x2="-10" y1="0" y2="180" stroke="currentColor" opacity=".7" vector-effect="non-scaling-stroke"/>';
}

// Hover over the whole-session chart: the moment to the second, every link's ping, who was to blame.
function chartHover(e) {
  const v = state.live.view, svg = $('full-chart'), tip = $('tip'), box = $('full-box');
  if (!v || !svg) return;
  const L = state.L, ids = v.links.map(l => l.id), n = v.chart.series[ids[0]].ms.length;
  const rect = (e.target.closest('#full-fps')?.querySelector('svg') || svg).getBoundingClientRect();
  if (!n) return;
  const i = Math.max(0, Math.min(n - 1, Math.round((e.clientX - rect.left) / rect.width * (n - 1))));
  showSample(i);
  const time = new Date(v.chart.start + i * v.chart.step * 1000).toLocaleTimeString(state.lang);
  const blame = ids.find(id => v.chart.series[id].state[i] === 1);
  const at = i * v.chart.step, lag = (v.lags || []).find(m => at >= m.at - m.back && at <= m.at + 1);
  tip.innerHTML = `<div class="tt">${esc(time)}</div>` + v.links.map(l => {
    const val = v.chart.series[l.id].ms[i];
    return `<div class="row"><span><span class="key" style="background:${LINK_COLOR[l.id]}"></span>${esc(l.name)}</span><span>${esc(pingLabel(val, L, ms))}</span></div>`;
  }).join('') + (v.chart.cpu?.length ? `<div class="row"><span><span class="key" style="background:#4f6a85"></span>${esc(L.cpu_title)}</span><span>${v.chart.cpu[i] < 0 ? '—' : `${v.chart.cpu[i]} %`}</span></div>` : '')
    + (v.chart.fps?.length ? `<div class="row"><span><span class="key" style="background:${FPS_COLOR}"></span>${esc(L.tip_game)}</span><span>${v.chart.fps[i] < 0 ? esc(awayText(v, i)) : esc(fill(L.frames_now, { fps: Math.round(v.chart.fps[i]) }))}</span></div>` : '')
    + (v.chart.stall?.[i] ? stallTip(v, at) : '')
    + (lag ? `<div class="why lag">${esc(L.tip_lag)} ${esc(lag.time)}: ${esc(lag.text)}</div>` : '')
    + (blame ? `<div class="why">${fill(esc(L.tip_blame), { link: `<b>${esc(linkName(blame))}</b>` })}</div>` : ids.some(id => v.chart.series[id].ms[i] < 0) ? ''
      : `<div class="why calm">${esc(L.tip_calm).replace(/:\s*(.+)$/, ': <b>$1</b>')}</div>`);
  tip.hidden = false;
  const bx = box.getBoundingClientRect(), px = e.clientX - bx.left, tw = tip.offsetWidth;
  tip.style.left = `${Math.max(0, px + 14 + tw > bx.width ? px - tw - 14 : px + 14)}px`;
  tip.style.top = `${Math.max(0, e.clientY - bx.top - 40)}px`;
}

// The stall at a point of the chart: its length and whether the network jumped then.
function stallTip(v, at) {
  const L = state.L, st = (v.frames?.stalls || []).find(s => Math.abs((Date.parse(s.at) - v.chart.start) / 1000 - at) <= v.chart.step);
  return `<div class="why stall">${esc(fill(L.tip_stall, { ms: st ? Math.round(st.ms) : '100+', net: st?.net ? L.tip_stall_net_jump : L.tip_stall_net_calm }))}</div>`;
}

function liveHTML() {
  const lv = state.live, L = state.L;
  if (state.load.shown) return loadHTML(state.load, L, state.ui, esc, fill);
  switch (lv.phase) {
    case 'starting': return `<p class="hint">${esc(state.capture.traffic ? state.T.meter_uac : lv.frames ? L.frames_wait_uac : L.starting)}</p>`;
    case 'stopping': return '<p class="hint" role="status">' + esc(L.stopping) + '</p>';
    case 'recording': return liveRecHTML();
    case 'done': return liveDoneHTML();
  }
  return `<label class="udpopt"><input type="checkbox" id="live-frames"${state.liveFrames ? ' checked' : ''}><span><b>${esc(L.frames_opt_title)}</b>${esc(L.frames_opt_text)}</span></label>
    ${captureOptions('live',state.capture,state.T,esc)}
    <p class="hint">${esc(L.idle_text)}</p><p class="hint">${esc(L.idle_lag)}</p>${lv.error ? `<p class="hint error-text" role="alert">${esc(lv.error)}</p>` : ''}`;
}

async function startLive(target, compare) {
  const lv = state.live;
  if (state.phase === 'running' || liveBusy()) return;
  const chart = lv.chart;
  state.live = { ...freshLive(), phase: 'starting', target, chart, frames: state.liveFrames };
  state.details = false;
  render();
  try {
    const s = await StartLive(target, compare, state.liveFrames, state.capture.traffic, state.capture.events);
    Object.assign(state.live, { phase: 'recording', links: s.links, framesState: s.frames });
    render();
  } catch (err) {
    Object.assign(state.live, { phase: 'idle', error: err?.message ?? String(err) });
    render();
  }
}

function showLiveResult(view) {
  Object.assign(state.live, { phase: 'done', view, links: view.links });
  render();
}

EventsOn('live-tick', p => {
  const lv = state.live;
  if (lv.phase !== 'recording') return;
  lv.seconds = p.seconds;
  lv.lags = p.lags;
  lv.game = p.game;
  lv.meter = p;
  if (lv.framesState === 'recorded') {
    // Live estimates arrive once a second. Settled network samples arrive later.
    lv.fps.push(p.game?.fps > 0 ? p.game.fps : -1);
    if (lv.fps.length > LIVE_POINTS / 2) lv.fps.shift();
  }
  for (const l of p.links) { lv.now[l.id] = l.ms; lv.own[l.id] = l.own; }
  for (const [id, vals] of Object.entries(p.new || {})) {
    const s = (lv.series[id] ||= []);
    s.push(...vals);
    if (s.length > LIVE_POINTS * 2) s.splice(0, s.length - LIVE_POINTS);
  }
  updateLiveRec();
});
EventsOn('live-lag', () => { if (state.live.phase === 'recording') { state.live.lags++; updateLiveRec(); } });
const liveBusy = () => state.load.phase === 'running' || ['starting', 'recording', 'stopping'].includes(state.live.phase);

function gameMode(load) {
  if (checkBusy() || state.modal) return;
  state.load.shown = load;
  state.details = false;
  render();
}
$('game-session').onclick = () => gameMode(false);
$('game-load').onclick = () => gameMode(true);
EventsOn('load-phase', stage => {
  if (state.load.phase !== 'running') return;
  state.load.stage = stage;
  render();
});

async function startLoad() {
  if (checkBusy() || !state.load.shown || state.mode !== 'live') return;
  const load = state.load;
  Object.assign(load, { phase: 'running', stage: 'idle', error: '', cancelled: false });
  render();
  try {
    const view = await CheckLoad(load.budget);
    if (view) load.view = view;
    else load.cancelled = true;
  } catch (err) { load.error = err?.message ?? String(err); }
  load.phase = load.view ? 'done' : 'idle';
  render();
}

async function stopLive(cancel) {
  const lv = state.live;
  if (lv.phase !== 'recording') return;
  lv.phase = 'stopping';
  render();
  try {
    if (!cancel) return showLiveResult(await FinishLive());
    await CancelLive();
    state.live = { ...freshLive(), chart: lv.chart };
  } catch (err) {
    lv.phase = 'recording';
    failed(err);
  }
  render();
}

EventsOn('live-ended', () => stopLive(false));

/* ---------- App check ---------- */

const toneClass = t => ({ bad: 'bad', warn: 'warnc', ok: 'good' })[t] ?? 'dim';
// A program's letter tile: its colour from its name, so it stays the same between lists.
const tileColor = name => `hsl(${[...name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 360, 7)} 45% 38%)`;

let programsTimer = 0;
async function loadPrograms(quiet = false) {
  const before = JSON.stringify([state.app.list, state.app.error]);
  try { state.app.list = (await ListPrograms()) || []; } catch (err) { state.app.error = err?.message ?? String(err); }
  if (quiet && before === JSON.stringify([state.app.list, state.app.error])) return; // nothing new: a render could swallow a click
  if (state.mode === 'app' && state.app.phase === 'idle') render();
}
// While the picker is open, the list follows programs started and closed.
function watchPrograms(on) {
  clearInterval(programsTimer);
  if (!on) return;
  loadPrograms();
  programsTimer = setInterval(() => {
    if (state.app.phase === 'idle' && !state.app.compare && !document.hidden && !document.activeElement?.closest('.game-picker')) loadPrograms(true);
  }, 4000);
}

function appPickerHTML() {
  const A = state.A, ap = state.app, q = input.value.trim().toLowerCase();
  const match = p => !q || p.name.toLowerCase().includes(q) || p.exe.toLowerCase().includes(q) || (p.title || '').toLowerCase().includes(q);
  const row = p => `<button type="button" class="pitem${p.exe === ap.selected ? ' on' : ''}${p.browser ? ' dim' : ''}" data-act="app-pick" data-exe="${esc(p.exe)}" aria-selected="${p.exe === ap.selected}">
      <span class="pico" style="background:${tileColor(p.name)}" aria-hidden="true">${esc((p.name[0] || '?').toUpperCase())}</span>
      <span class="pname"><b>${esc(p.name)}</b><small>${esc(p.title && p.title !== p.name ? p.title : p.exe)}</small></span>
      <span class="pconns">${p.conns ? esc(fill(A.conns, { n: p.conns })) : esc(A.no_conns)}</span></button>`;
  const progs = ap.list.filter(p => !p.browser && match(p)), browsers = ap.list.filter(p => p.browser && match(p));
  const candidate = progs.find(p => p.exe === ap.selected) || (q && progs.length === 1 && progs[0]);
  const hint = profileHint(A, candidate?.profile);
  const options = pickerOptionsHTML(ap, (ap.compare ? ap.view?.exe : candidate?.exe)?.toLowerCase() === 'steam.exe', A, esc, state.T);
  if (ap.compare) return `<div class="app-reference">
    <span>${esc(fill(A.compare_ready, {name:ap.name}))}</span><button class="btn" data-act="app-back">${esc(A.compare_back)}</button></div>
    ${ap.error ? `<p class="hint error-text" role="alert">${esc(ap.error)}</p>` : ''}${options}`;
  return `<p class="hint">${esc(hint || A.idle)}</p>${ap.error ? `<p class="hint error-text" role="alert">${esc(ap.error)}</p>` : ''}
    <div class="plist" role="listbox">${progs.map(row).join('')}
      ${browsers.length ? `<div class="pgrp">${esc(A.browsers)}</div>${browsers.map(row).join('')}` : ''}</div>
    ${progs.length || browsers.length ? '' : `<p class="hint">${esc(A.none_found)}</p>`}
    ${options}
    <p class="hint small">${esc(A.idle_note)}</p>`;
}

function appMarkLabel(ap,a) {
  return ap.timeline ? ap.marks % 2 ? a.timeline_second : a.timeline_first : a.mark;
}

function appMarkHelp(ap,a) {
  if (ap.timeline) return ap.marks % 2 ? a.timeline_ready : ap.marks ? fill(a.timeline_again,{n:ap.marks/2}) : a.timeline_short;
  return ap.marks ? fill(a.mark_count, { n: ap.marks }) : a.mark_help;
}

function appRecHTML() {
  const A = state.A, ap = state.app;
  return `<section class="apprec" aria-live="off">
    <div class="rec"><span class="dotrec"></span><span class="t" id="app-time">${clock(ap.tick?.seconds ?? 0)}</span>
      <span class="muted">${esc(fill(A.rec_title, { name: ap.name }))}</span>
      <span class="actions push"><button class="btn link" data-act="app-cancel">${esc(A.cancel)}</button>
        <button class="btn primary" data-act="app-done" id="app-finish"${ap.ready ? '' : ' disabled'}>${esc(A.done)}</button></span></div>
    <p class="muted">${esc(ap.library ? A.library_hint : ap.timeline ? A.timeline_hint : ap.download ? A.download_rec : ap.watch ? A.watch_active : fill(A.rec_hint, { name: ap.name }))}</p>
    <div class="app-mark">
      <button class="btn" data-act="app-mark" id="app-mark" aria-keyshortcuts="Control+Alt+L"${ap.ready ? '' : ' disabled'}><span id="app-mark-label">${esc(appMarkLabel(ap,A))}</span> <kbd>Ctrl+Alt+L</kbd></button>
      <span role="status" id="app-marks">${esc(appMarkHelp(ap,A))}</span>
    </div>
    <div id="app-rec">${appRecBodyHTML()}</div></section>`;
}

function appRecBodyHTML() {
  const A = state.A, t = state.app.tick;
  if (state.app.watch) return `<p class="muted">${esc(t?.remaining >= 0 ? fill(A.watch_tail, { n: t.remaining }) : A.watch_pending)}</p>`;
  if (!t) return `<p class="muted">${esc(!state.app.ready && state.app.download ? A.download_wait : state.app.udp && !state.app.ready ? A.udp_wait_uac : A.rec_wait)}</p>`;
  const receive = t.download ? `<p class="app-note">${esc(t.download)}</p>` : '';
  if (!t.servers?.length) return receive || `<p class="muted">${esc(A.rec_wait)}</p>`;
  const udp = t.udp ? ` · ${esc(fill(A.udp_count, { sent: t.udp_sent, recv: t.udp_recv }))}` : '';
  return `${receive}<div class="muted">${esc(fill(A.count, { servers: t.servers.length, conns: t.conns, cut: t.cut, stuck: t.stuck }))}${udp}</div>
    <div class="table-wrap"><table class="hosts"><thead><tr><th>${esc(A.col_server)}</th><th class="num">${esc(A.col_conns)}</th><th>${esc(A.col_seen)}</th></tr></thead>
      <tbody>${t.servers.map(s => `<tr><td class="host">${protoTag(s)}${esc(s.addr)}</td><td class="num">${s.proto === 'UDP' ? '—' : s.conns}</td>
        <td class="${toneClass(s.seen_tone)}">${esc(s.seen)}</td></tr>`).join('')}</tbody></table></div>`;
}

const protoTag = s => `<span class="proto${s.proto === 'UDP' ? ' u' : ''}">${esc(s.proto)}</span>`;

function appDoneHTML() {
  const v = state.app.view;
  const next = nextStep(v.verdict.id, { steam:v.exe?.toLowerCase()==='steam.exe', timeline:!!v.activity?.timeline });
  const note = [v.activity?.modules, v.udp_note].filter(Boolean).map(line => `<p class="app-note">${esc(line)}</p>`).join('');
  return `<div class="grid"><div><ol class="steps">${stepsHTML(v.steps)}</ol></div>${verdictCard(v.verdict, note)}</div>`
    + libraryHTML(state.app,state.A,esc)
    + appTable(v.activity?.timeline, state.T, esc)
    + appTable(v.activity?.download, state.T, esc)
    + artworkHTML(state.A, v.activity?.artwork, esc)
    + evidenceTables(v,state.T,esc)
    + suggestion(next,state.T,esc)
    + appComparisonHTML(v, state.A, state.ui, esc)
    + moreBarHTML(fill(state.A.details_hint, { name: v.program })) + (state.details ? appDetailsHTML(v) : '');
}

function appDetailsHTML(v) {
  const A = state.A;
  const rows = (v.servers || []).map(s => `<tr>
      <td class="host"><span class="dot ${esc(s.tone || 'none')}"></span>${protoTag(s)}${esc(s.label)}${s.ad || s.content ? ` <span class="tag">${esc(s.ad ? A.ad : A.content)}</span>` : ''}<small>${esc(s.name_from)}</small>${seriesButton(s.series_host,state.T,esc)}</td>
      <td class="host">${esc(s.addr)}</td><td>${esc(s.owner || '—')}</td>
      <td class="${toneClass(s.seen_tone)}">${esc(s.seen)}</td><td class="${toneClass(s.tone)}">${esc(s.check)}</td>
      <td class="num">${esc(s.ping || '—')}</td>${v.zapret ? `<td>${esc(s.zapret || '—')}</td>` : ''}</tr>`).join('');
  return `<div class="details"><div class="own-sum">${esc(v.summary)}</div>
    ${appActivityHTML(A, v.activity, esc)}
    <div class="details-title">${esc(A.servers_title)}</div>
    <div class="table-wrap"><table class="hosts"><thead><tr><th>${esc(A.col_server)}</th><th>${esc(A.col_addr)}</th><th>${esc(A.col_owner)}</th>
      <th>${esc(A.col_seen)}</th><th>${esc(A.col_check)}</th><th class="num">${esc(A.col_ping)}</th>${v.zapret ? `<th>${esc(A.col_zapret)}</th>` : ''}</tr></thead>
      <tbody>${rows}</tbody></table></div>
    <div class="details-title">${esc(state.ui.facts_title)}</div><div class="details-grid">${factCards(v.steps)}</div></div>`;
}

function appHTML() {
  const ap = state.app;
  switch (ap.phase) {
    case 'recording': return appRecHTML();
    case 'checking': return `<div class="grid"><div><ol class="steps">${stepsHTML(ap.steps)}</ol></div>
      <section class="verdict waiting" aria-live="polite"><strong>${esc(fill(state.A.checking, { name: ap.name }))}</strong></section></div>`;
    case 'done': return appDoneHTML();
  }
  return appPickerHTML();
}

async function startApp() {
  const ap = state.app, A = state.A;
  if (state.phase === 'running' || ['recording', 'checking'].includes(ap.phase)) return;
  const q = input.value.trim().toLowerCase();
  let p = ap.compare ? {exe:ap.view.exe, name:ap.name} : ap.list.find(x => x.exe === ap.selected);
  if (!p && ap.selected && q===ap.selected.toLowerCase()) {
    p=ap.list.find(x=>x.exe.toLowerCase()===q);
    if (!p) {toast(state.T.archive_app_missing);return;}
  }
  if (!p && q) p = ap.list.find(x => !x.browser && (x.name.toLowerCase().includes(q) || x.exe.toLowerCase().includes(q)));
  if (!p) { toast(A.pick_first); return; }
  if (p.browser) { toast(fill(A.browser, { name: p.name })); return; }
  const options = appOptions(ap,p.exe);
  if (p.exe.toLowerCase() === 'steam.exe' && ap.gameEnabled && !options.gameId) {
    toast(A.game_invalid);
    $('steam-game')?.focus();
    return;
  }
  Object.assign(ap, { phase: 'recording', selected: p.exe, name: p.name, timeline:options.timeline, library:options.library, ready: false, marks: 0, tick: null, error: '', steps: [] });
  input.value = p.name;
  state.details = false;
  render();
  try {
    const view = await RecordApp(p.exe, options);
    if (view) {
      Object.assign(ap, { phase: 'done', view, compare: false, watch: false, libraryChoice:null });
      if (view.activity?.library_ready) {
        Object.assign(ap,{game:null,gameQuery:'',loadingGames:true});
        render();
        try { ap.games=await SteamGames() || []; } catch { ap.games=[]; }
        ap.loadingGames=false;
      }
    }
    else { ap.phase = 'idle'; loadPrograms(); } // cancelled
  } catch (err) {
    Object.assign(ap, { phase: 'idle', error: err?.message ?? String(err) });
    loadPrograms();
  }
  ap.online = false;
  ap.download = false;
  render();
}

EventsOn('app-ready', () => {
  const ap = state.app;
  if (ap.phase !== 'recording') return;
  ap.ready = true;
  for (const id of ['app-mark', 'app-finish']) if ($(id)) $(id).disabled = false;
  if ($('app-rec')) $('app-rec').innerHTML = appRecBodyHTML();
});

EventsOn('app-mark', n => {
  const ap = state.app;
  if (ap.phase !== 'recording') return;
  ap.marks = Math.max(ap.marks, n);
  if (ap.watch && $('app-mark')) $('app-mark').disabled = true;
  if ($('app-marks')) $('app-marks').textContent = appMarkHelp(ap,state.A);
  if ($('app-mark-label')) $('app-mark-label').textContent = appMarkLabel(ap,state.A);
});

// The recording screen is patched in place: a full render every second would pull the buttons from under the cursor.
EventsOn('app-tick', t => {
  const ap = state.app;
  if (ap.phase !== 'recording') return;
  ap.tick = t;
  const time = $('app-time'), body = $('app-rec');
  if (time) time.textContent = clock(t.seconds);
  if (body) { body.innerHTML = appRecBodyHTML(); if (!ap.watch) fitWindow(); }
});

// The first local check can take several seconds after the recording has ended.
function showAppCheck() {
  const ap = state.app;
  if (ap.phase !== 'recording') return;
  Object.assign(ap, { phase: 'checking', ready: false, steps: state.appBlank.map((x, i) => ({ ...x, status: i === 0 ? 'run' : 'wait' })) });
  render();
}
EventsOn('app-checking', showAppCheck);
EventsOn('app-step', s => {
  const ap = state.app;
  if (ap.phase === 'recording') showAppCheck();
  if (ap.phase !== 'checking') return;
  const i = ap.steps.findIndex(x => x.id === s.id);
  if (i < 0) return;
  ap.steps[i] = s;
  if (ap.steps[i + 1]) ap.steps[i + 1] = { ...ap.steps[i + 1], status: 'run' };
  render();
});

/* ---------- Windows network health ---------- */

function findHTML(f) {
  const cls = f.state || f.kind, mark = { fixed: '✓', left: '✗', problem: '✗', advice: '!', unconfirmed: '!', gone: '!' }[cls] ?? 'i';
  return `<div class="find ${cls}"><span class="ico">${mark}</span><h3>${esc(f.title)}</h3><span class="ftag">${esc(f.tag)}</span><p>${esc(f.text)}</p></div>`;
}

function runListHTML(items, run) {
  return `<ul class="run">${items.map((x, i) => {
    const st = run[i];
    const mark = st === 'ok' ? '<span class="good">✓</span>' : st === 'fail' ? '<span class="bad">✗</span>' : '<span class="dim">·</span>';
    return `<li class="${st ? '' : 'dim'}">${mark}<span>${esc(st === 'ok' && x.done_text ? x.done_text : x.text)}${x.error ? `<small class="bad">${esc(x.error)}</small>` : ''}</span></li>`;
  }).join('')}</ul>`;
}

function healthHTML() {
  const H = state.H, hs = state.health, v = hs.view;
  const err = hs.error ? `<p class="hint error-text" role="alert">${esc(hs.error)}</p>` : '';
  if (hs.phase === 'idle') return `<p class="hint">${esc(H.idle)}</p>${trafficOption(hs.traffic,H,esc)}${checksHTML(true)}${err}`;
  if (hs.phase === 'checking') {
    return `<div class="hbody">${healthProgress(hs,H,state.T,esc)}</div>`;
  }
  if (hs.phase === 'fixing') {
    const items = hs.undoing ? v.undo_list : v.plan;
    const all = items.every((x, i) => hs.run[i]);
    const waitAdmin = !all && items.some((x, i) => x.admin && !hs.run[i]) && items.every((x, i) => x.admin || hs.run[i]);
    return `<div class="hbody"><div class="hhead"><span class="spin"></span><strong>${esc(hs.undoing ? H.undoing : H.fixing)}</strong></div>
      ${runListHTML(items, hs.run)}
      ${waitAdmin ? `<p class="muted">${esc(H.wait_uac)}</p>` : ''}${all || hs.areas.length ? `<p class="muted"><span class="spin"></span>${esc(H.rechecking)}</p>` : ''}
      ${hs.areas.length ? healthProgress(hs,H,state.T,esc) : ''}</div>`;
  }
  const head = `<div class="hhead"><span class="ico big ${v.tone}">${{ bad: '✗', warn: '!', ok: '✓' }[v.tone]}</span><h2>${esc(v.head)}</h2></div>`;
  const infos = v.infos?.length ? `<details class="fold"><summary><b>${esc(H.info_title)}</b> ${esc(v.infos.map(f => f.title).join('; '))}</summary>
      <div class="finds">${v.infos.map(findHTML).join('')}</div></details>` : '';
  const incomplete = v.areas?.filter(a => a.note) || [];
  const areas = v.areas?.length ? moreBarHTML(H.facts_title) + (state.details
    ? `<div class="details-grid">${factCards(v.areas)}</div>` : '') : '';
  const oks = v.ok_areas?.length ? `<small class="muted">${esc(H.ok_title)} ${esc(v.ok_areas.join(', '))}</small>` : '';
  const report = `<span class="split"><button class="btn" data-act="open">${esc(state.ui.save_report)}</button><button class="btn" data-act="copy">${esc(state.ui.copy)}</button></span>`;
  const undo = v.undo ? `<button class="btn" data-act="health-undo">${esc(H.undo)}</button>` : '';
  const fixBtn = `<button class="btn primary" data-act="health-fix">${esc(v.fix_label)}</button>`;
  const repeat = `<button class="btn${v.after && !v.fixable ? ' primary' : ''}" data-act="health-repeat-site">${esc(state.ui.health_repeat_site)}</button>`;
  let go;
  if (v.after) {
    const done = v.done?.length ? runListHTML(v.done, v.done.map(x => x.status)) : '';
    // Something still to fix: that is the main button; otherwise go and try what failed.
    const site = hs.fromSite ? repeat : `<button class="btn${v.fixable ? '' : ' primary'}" data-act="health-site">${esc(H.check_site)}</button>`;
    go = `${done}${v.declined ? `<p class="small bad">${esc(H.declined)}</p>` : ''}
      ${v.fixable ? '' : `<p class="small">${esc(H.try_now)}</p>`}
      <div class="actions">${v.fixable ? fixBtn : ''}${site}
        <button class="btn" data-act="health-app">${esc(H.check_app)}</button>${undo}${report}</div>
      ${v.undo ? `<p class="small">${esc(H.undo_note)}</p>` : ''}${v.fix_note && ![H.clean_note, H.fix_note, H.fix_note_admin].includes(v.fix_note) ? `<p class="small bad health-note">${esc(v.fix_note)}</p>` : ''}`;
  } else {
    go = `<div class="actions">${fixBtn}${undo}${hs.fromSite ? repeat : ''}${report}</div>
      <ol>${v.plan.map(x => `<li>${esc(x.text)}</li>`).join('')}</ol><p class="small health-note">${esc(v.fix_note)}</p>`;
  }
  return `<div class="hbody">${head}${v.tone === 'ok' && !v.after && !v.finds?.length ? `<p class="muted">${esc(H.ok_text)}</p>` : ''}
    ${incomplete.length ? healthAreasHTML(incomplete,esc) : ''}
    ${v.finds?.length ? `<div class="finds">${v.finds.map(findHTML).join('')}</div>` : ''}${infos}${oks}
    ${networkHTML(v.network,H,state.T,esc)}${trafficOption(hs.traffic,H,esc,true)}
    <div class="go">${go}</div>${err}<p class="muted small">${esc(H.heavy_note)}</p>${referenceHTML(v,H,state.T,esc)}${areas}</div>`;
}

const healthBusy = () => ['checking', 'fixing'].includes(state.health.phase);

async function startHealth(automatic = false) {
  const hs = state.health;
  if (state.phase === 'running' || healthBusy()) return;
  const requested = takeTrafficChoice(hs, automatic);
  Object.assign(hs, { phase: 'checking', requested, areas: state.healthAreas.map(a => ({ ...a, status: 'run' })), error: '' });
  state.details = false;
  render();
  try { Object.assign(hs, { phase: 'done', view: await (requested ? CheckHealthWithTraffic() : CheckHealth()) }); }
  catch (err) { Object.assign(hs, { phase: hs.view ? 'done' : 'idle', error: err?.message ?? String(err) }); }
  render();
}

async function runHealthBatch(undo) {
  const hs = state.health;
  if (healthBusy() || !hs.view) return;
  const view = hs.view, H = state.H;
  const items = undo ? view.undo_list : view.plan;
  const description = [...(items || []).map(x => '• ' + x.text), '', undo ? H.undo_note : view.fix_note].join('\n');
  if (!await confirmAction('health-consent', undo ? H.confirm_undo : H.confirm_fix, description, undo ? H.undo : view.fix_label)) return;
  if (healthBusy() || hs.view !== view) return;
  state.details = false;
  Object.assign(hs, { phase: 'fixing', run: [], areas: [], undoing: undo, error: '', traffic: false, requested: false });
  render();
  try { Object.assign(hs, { phase: 'done', view: await (undo ? UndoHealth() : FixHealth()) }); }
  catch (err) { Object.assign(hs, { phase: 'done', error: err?.message ?? String(err) }); }
  render();
}

EventsOn('health-step', s => {
  const hs = state.health;
  if (hs.phase !== 'checking' && hs.phase !== 'fixing') return;
  if (!hs.areas.length) hs.areas = state.healthAreas.map(a => ({ ...a, status: 'run' }));
  const i = hs.areas.findIndex(a => a.id === s.id);
  if (i >= 0) { hs.areas[i] = s; render(); }
});

EventsOn('health-fix', p => {
  const hs = state.health;
  if (hs.phase !== 'fixing' || p.i < 0) return;
  hs.run[p.i] = p.ok ? 'ok' : 'fail';
  render();
});

/* ---------- Window ---------- */

function applyTheme(light) {
  document.documentElement.classList.toggle('dark', !light);
  const button = $('theme');
  button.innerHTML = icon(light ? 'moon' : 'sun');
  button.title = light ? state.ui.theme_dark : state.ui.theme_light;
  button.setAttribute('aria-label', button.title);
  if (light) WindowSetLightTheme();
  else WindowSetDarkTheme();
}

function setupWindow() {
  const { ui, L, A, H } = state;
  document.documentElement.lang = state.lang;
  const language = $('language');
  language.hidden = false;
  language.textContent = ui.language;
  language.title = ui.language_hint;
  language.lang = state.lang === 'ru' ? 'en' : 'ru';
  language.onclick = () => changeLanguage(language.lang);
  $('settings').textContent = ui.settings;
  $('settings').onclick = () => {
    if (state.mode === 'site') { state.phase = 'idle'; state.sites.shown = false; }
    else { state.app.phase = 'idle'; state.app.compare = false; loadPrograms(); }
    state.details = false;
    render();
    input.focus({ preventScroll: true });
  };
  $('brand').innerHTML = logo + 'WhyNet';
  $('version').textContent = 'WhyNet  ' + state.version;
  let light = false;
  try { light = localStorage.getItem('theme') === 'light'; } catch { /* dark by default */ }
  applyTheme(light);
  $('theme').onclick = () => {
    light = !light;
    applyTheme(light);
    try { localStorage.setItem('theme', light ? 'light' : 'dark'); } catch { /* session only */ }
  };
  const labels = [L.mode_site, L.mode_live, A.mode, H.mode, state.T.mode, state.T.archive_title];
  const hints = [ui.idle_text, ui.guide_games, ui.guide_app, ui.health_intro, state.T.intro, state.T.archive_intro];
  modeEl.querySelectorAll('button').forEach((button, i) => {
    button.innerHTML = icon(['globe', 'game', 'app', 'pc','tools','reports'][i]) + esc(labels[i]);
    button.title = hints[i];
  });
  modeEl.hidden = false;
  $('help').innerHTML = icon('help') + '<span>' + esc(ui.help) + '</span>';
  $('help').setAttribute('aria-label', ui.help);
  $('guide').innerHTML = `<h2 id="guide-title">${esc(ui.guide)}</h2>
    ${labels.map((name, i) => `<p><b>${esc(name)}</b> · ${esc(hints[i])}</p>`).join('')}
    <section id="rule-box" aria-live="polite"></section>
    <form method="dialog" class="actions end"><button class="btn primary">${esc(ui.close)}</button></form>`;
  $('help').onclick = async () => {
    $('guide').showModal();
    const box = $('rule-box');
    if (state.rulesBusy) return;
    box.replaceChildren();
    try { showRules(box, await RuleStatus()); }
    catch { box.textContent = ui.rules_write_error; }
  };
  $('hero').innerHTML = landscape() + '<h1></h1><p></p>';
}

// Opening help reads local status. Downloading and applying a revision require separate choices.
function showRules(box, view, message = '', error = false) {
  const { ui } = state;
  const revision = n => n ? fill(ui.rules_revision, { n }) : ui.rules_builtin;
  const button = (action, label) => `<button class="btn" data-rule="${action}">${esc(label)}</button>`;
  const controls = view.provider && !checkBusy() && !state.updating;
  box.innerHTML = `<p><b>${esc(ui.rules_name)}</b> · ${esc(revision(view.revision))}</p>
    ${view.warning ? `<p>${esc(ui.rules_warning)}</p>` : ''}
    ${view.offered ? `<p>${esc(fill(ui.rules_verified, { n: view.offered }))}</p>` : ''}
    ${message ? `<p class="${error ? 'error-text' : ''}">${esc(message)}</p>` : ''}
    ${controls ? `<div class="actions">${view.offered ? button('install', ui.rules_install) : button('check', ui.rules_check)}
      ${view.revision ? button('rollback', ui.rules_rollback) : ''}</div>` : ''}`;
  box.onclick = async e => {
    const action = e.target.dataset.rule;
    if (!action || state.rulesBusy) return;
    const [description, label, run] = {
      check: [fill(ui.rules_consent, { provider: view.provider }), ui.rules_download, CheckRuleUpdates],
      install: [fill(ui.rules_install_confirm, { n: view.offered }), ui.rules_install, () => InstallRules(view.offered)],
      rollback: [fill(ui.rules_rollback_confirm, { target: revision(view.previous) }), ui.rules_rollback,
        () => RollbackRules(view.revision, view.previous)],
    }[action];
    if (!await confirmAction('rule-consent', ui.rules_name, description, label)) return;
    state.rulesBusy = true;
    box.textContent = action === 'check' ? ui.rules_checking : ui.rules_name;
    render();
    let updated = view, note, failed = false;
    try {
      updated = await run();
      note = action !== 'check' ? ui.rules_applied : updated.offered ? '' : ui.rules_current;
    } catch (err) {
      note = err?.message ?? String(err);
      failed = true;
      updated = await RuleStatus().catch(() => view);
    } finally {
      state.rulesBusy = false;
      render();
    }
    showRules(box, updated, note, failed);
    if ($('guide').open) box.querySelector('button')?.focus();
  };
}

function updateHeader() {
  const { mode, ui } = state;
  const lists = mode === 'site' && state.sites.shown;
  const load = mode === 'live' && state.load.shown;
  const phase = load ? state.load.phase : lists ? state.sites.phase : mode === 'site' ? state.phase : state[mode].phase;
  const hero = $('hero'), workspace = $('workspace');
  $('game-mode').hidden = mode !== 'live';
  $('game-mode').setAttribute('aria-label', ui.live_title);
  $('game-session').textContent = state.L.load_passive;
  $('game-load').textContent = state.L.load_title;
  for (const id of ['game-session','game-load']) {
    $(id).disabled = checkBusy() || !!state.modal;
    $(id).setAttribute('aria-pressed', String((id === 'game-load') === load));
  }
  form.hidden = load || mode === 'tools' || mode === 'archives';
  hero.hidden = phase !== 'idle' || mode === 'tools' || mode === 'archives';
  if (!hero.hidden) {
    hero.querySelector('h1').textContent = load ? state.L.load_title : ui[mode + '_title'];
    hero.querySelector('p').textContent = load ? state.L.load_intro : mode === 'site' ? ui.idle_text : ui[mode + '_intro'];
  }
  const screen = mode + '-' + (load ? 'load-' : lists ? 'sites-' : mode === 'tools' ? state.tools.kind+'-' : '') + phase;
  $('settings').hidden = phase !== 'done' || mode === 'health' || mode === 'live' || mode === 'tools';
  if (workspace.dataset.screen !== screen) {
    workspace.dataset.screen = screen;
    workspace.scrollTop = 0;
    if (matchMedia('(prefers-reduced-motion: no-preference)').matches) {
      workspace.animate([{ opacity: .4, transform: 'translateY(7px)' }, { opacity: 1, transform: 'none' }], { duration: 230, easing: 'ease-out' });
    }
  }
}

function checksHTML(health = false) {
  const ui = state.ui;
  const checks = health ? [['pc', 'adapter'], ['wifi', 'quality'], ['globe', 'access'], ['page', 'net_events']]
    : [['wifi', 'network'], ['shield', 'connection'], ['page', 'content']];
  return `<section class="checks"><h2>${esc(ui.checks)}</h2>${checks.map(([glyph, key]) =>
    `<div><span>${icon(glyph)}</span><div><b>${esc(ui[key])}</b><small>${esc(ui[key + '_hint'])}</small></div></div>`).join('')}</section>`;
}

// A render replaces the whole page: the list keeps its scroll and the keyboard its place in the app picker.
function keepPlace() {
  const mode = out.dataset.mode, top = out.querySelector('.plist')?.scrollTop ?? 0, el = document.activeElement;
  const focused = !out.contains(el) ? '' : el.id ? '#'+CSS.escape(el.id) : el.dataset.exe ? `[data-exe="${CSS.escape(el.dataset.exe)}"]` : '';
  const cursor = el.id === 'steam-game' ? [el.selectionStart,el.selectionEnd] : null;
  const readings = mode === 'health' ? [...out.querySelectorAll('.health-reading[open]')].map(e => e.dataset.area) : [];
  return () => {
    out.dataset.mode = state.mode;
    if (mode !== state.mode) return;
    if (readings.length) for (const item of out.querySelectorAll('.health-reading')) item.open = readings.includes(item.dataset.area);
    const list = out.querySelector('.plist');
    if (list) list.scrollTop = top;
    if (focused) out.querySelector(focused)?.focus({ preventScroll: true });
    if (cursor) $('steam-game')?.setSelectionRange(...cursor);
  };
}

function render() {
  const live = state.mode === 'live', app = state.mode === 'app', hm = state.mode === 'health';
  updateHeader();
  const site = state.mode !== 'site' ? '' : state.sites.shown ? sitesHTML() : state.phase === 'idle'
    ? `<label class="udpopt"><input type="checkbox" id="visible-browser"${state.openBrowser ? ' checked' : ''}>
        <span><b>${esc(state.ui.browser_option)}</b>${esc(state.ui.browser_hint)}</span></label>
        <div class="sitesask"><p class="hint">${esc(fill(state.S.hint, { total: state.siteRows.length }))}</p>
          <button type="button" class="btn" data-act="sites-start">${esc(state.S.button)}</button></div>
        ${historyHTML()}${checksHTML()}${state.error ? `<p class="hint error-text" role="alert">${esc(state.error)}</p>` : ''}`
    : `<div class="grid${state.comparison && state.phase === 'done' ? ' compared' : ''}"><div>${siteStepsHTML()}${imageDNSHTML()}</div>${rightHTML()}</div>`
      + (state.phase === 'done' ? moreBarHTML() : '') + (state.details && state.phase === 'done' ? detailsHTML() : '');
  const restore = keepPlace();
  const content = state.mode === 'tools' ? toolsHTML(state.tools,state.T,state.ui,esc,fill,icon)
    : state.mode === 'archives' ? archivesHTML(state.archives,state.T,esc,icon)
    : live ? liveHTML() : app ? appHTML() : hm ? healthHTML() : site;
  out.innerHTML = `<div class="content" id="content">${updateHTML()}${content}</div>`
    + (state.modal ? modalHTML() : '') + (state.ownModal ? ownModalHTML() : '');
  restore();
  const busy = state.updating || checkBusy();
  if (state.rulesBusy || state.remoteBusy || state.translating || state.extraBusy || state.archives.busy || state.app.libraryBusy) for (const button of out.querySelectorAll('button')) button.disabled = true;
  $('language').disabled = busy || !!state.modal;
  $('settings').disabled = busy;
  checkBtn.disabled = busy;
  input.setAttribute('aria-label', live ? state.L.placeholder : app ? state.A.placeholder : state.ui.site_title);
  input.disabled = (live || app) && busy || (app && state.app.compare);
  checkBtn.textContent = live ? state.L.start : app ? (state.app.watch ? state.A.watch_start : state.A.record) : hm ? (state.health.view ? state.H.again : state.H.check) : state.ui.check;
  input.hidden = hm; // the PC itself is checked: nothing to type
  input.placeholder = live ? state.L.placeholder : app ? state.A.placeholder : state.ui.placeholder;
  for (const b of modeEl.querySelectorAll('button')) {
    b.setAttribute('aria-selected', String(b.dataset.mode === state.mode));
    b.disabled = busy && b.dataset.mode !== state.mode;
  }
  if (live && state.live.phase === 'recording') updateLiveRec();
  if (live && !state.load.shown && state.live.phase === 'done' && state.details) drawFullChart();
  if ($('seek')) showSample($('seek').value);
  if (state.modal) refreshPreview();
  fitWindow();
}

// The window grows and shrinks with what it shows, up to 90% of the screen; past that it scrolls.
let frame = null;
let narrowW = null; // the width before "Details" widened the window: back to it when they close
const MAX_W = 1400; // wider than this a table wraps its longest cells instead

// How many px the widest table in "Details" lacks to show every column without scrolling.
function lackWidth() {
  let lack = 0;
  for (const t of document.querySelectorAll('.details table')) {
    t.style.width = 'max-content';
    lack = Math.max(lack, t.offsetWidth - t.parentElement.clientWidth);
    t.style.width = '';
  }
  return lack;
}

async function fitWindow(again = true) {
  try {
    const size = await WindowGetSize();
    if (frame === null) {
      frame = size.h - window.innerHeight; // title bar and borders
      if (!(frame >= 0 && frame < 150)) frame = 40;
    }
    // Width: "Details" open widens the window to its tables (up to the screen), closing them narrows it back.
    let w = size.w;
    const shown = state.mode === 'site' ? state.phase === 'done' : state.mode === 'app' && state.app.phase === 'done';
    const lack = state.details && shown ? lackWidth() : 0;
    if (lack > 2) {
      narrowW ??= size.w;
      w = Math.max(size.w, Math.min(Math.floor(screen.availWidth * 0.95), MAX_W, size.w + lack));
    } else if (!state.details && narrowW) {
      w = narrowW;
      narrowW = null;
    }
    const want = Math.max(510, $('out').offsetTop + $('content').offsetHeight) + $('workspace').offsetTop + frame;
    const dialog = $('own-dialog');
    const h = Math.min(Math.floor(screen.availHeight * 0.9), Math.max(want, state.modal ? 620 : 0, dialog ? dialog.scrollHeight + 32 + frame : 0));
    if (Math.abs(size.h - h) <= 2 && w === size.w) return;
    // Growing keeps the top-left corner, unless the window would go off its monitor: then Go moves it up or left.
    await FitWindow(w, h);
    if (w !== size.w && again) setTimeout(() => fitWindow(false), 80); // wider rows wrap less: refit the height once
  } catch { /* outside Wails (vite preview): nothing to resize */ }
}

let previewRequest = 0;
async function refreshPreview() {
  const pre = $('preview');
  if (!pre) return;
  const id = ++previewRequest;
  const text = await Report(state.modal, !state.reveal).catch(err => err?.message ?? String(err));
  if (id === previewRequest && pre === $('preview')) pre.textContent = text;
}

let toastTimer = 0;
function toast(text) {
  toastEl.textContent = text;
  toastEl.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { toastEl.hidden = true; }, 3500);
}
const failed = err => toast(fill(state.ui.failed, { error: err?.message ?? err }));

// A later TLS result can update DNS without restarting the completed TCP step.
EventsOn('step', s => {
  const i = state.steps.findIndex(x => x.id === s.id);
  if (i < 0 || state.phase !== 'running') return;
  state.steps[i] = s;
  if (state.steps[i + 1]?.status === 'wait') state.steps[i + 1] = { ...state.steps[i + 1], status: 'run' };
  render();
});

EventsOn('browser-progress', p => {
  if (!state.visible || state.phase !== 'running') return;
  state.progress = p;
  const live = document.querySelector('.live');
  if (live) live.textContent = fill(state.ui.browser_live, p); // no full render: keep the button under the cursor
  else render();
});

function confirmAction(id, title, description, label) {
  const dialog = document.createElement('dialog');
  dialog.id = id;
  dialog.className = 'm';
  dialog.setAttribute('role', 'alertdialog');
  dialog.setAttribute('aria-labelledby', 'confirm-title');
  dialog.setAttribute('aria-describedby', 'confirm-text');
  dialog.innerHTML = `<h2 id="confirm-title">${esc(title)}</h2>
    <p id="confirm-text" class="health-note">${esc(description)}</p>
    <form method="dialog" class="actions end">
      <button class="btn" value="cancel" autofocus>${esc(state.ui.browser_consent_cancel)}</button>
      <button class="btn primary" value="open">${esc(label)}</button>
    </form>`;
  document.body.append(dialog);
  return new Promise(resolve => {
    dialog.addEventListener('close', () => {
      dialog.remove();
      resolve(dialog.returnValue === 'open');
    }, { once: true });
    dialog.showModal();
  });
}

async function changeReference(save) {
  if (checkBusy()) return;
  const h=state.H, hs=state.health;
  const label=save ? hs.view.can_delete?h.ref_replace:h.ref_save : h.ref_delete;
  if (!await confirmAction('reference-consent',save?h.ref_confirm:h.ref_confirm_delete,save?h.ref_confirm_body:h.ref_delete_body,label)) return;
  state.extraBusy=true;
  render();
  try {
    hs.view=await ChangeNetworkReference(save);
    toast(save?h.ref_done:h.ref_deleted);
  } catch(err) { failed(err); }
  finally {
    state.extraBusy=false;
    render();
    out.querySelector('.reference button')?.focus({preventScroll:true});
  }
}

async function inspectGame(id) {
  const ap=state.app;
  if (checkBusy() || !ap.view?.activity?.library_ready || ap.phase!=='done') return;
  if (!id) {toast(state.A.game_invalid); $('steam-game')?.focus();return;}
  ap.libraryBusy=true;
  ap.error='';
  render();
  try {
    const view=await SelectLibraryGame(id);
    const choice=ap.games.find(g=>g.id===id) || {id,name:id};
    Object.assign(ap,{view,game:choice,gameQuery:choice.name || id,libraryChoice:choice});
  } catch(err) {ap.error=err?.message ?? String(err);}
  finally {
    ap.libraryBusy=false;
    render();
    $('steam-game')?.focus({preventScroll:true});
    out.querySelector('.library-result')?.scrollIntoView({block:'start'});
  }
}

async function openLetter(kind) {
  if (checkBusy() || !['live','monitor'].includes(kind)) return;
  const w=state.T;
  state.extraBusy=true;
  render();
  try {
    const letter=await SupportLetter(kind);
    const dialog=document.createElement('dialog');
    dialog.className='m support-letter';
    dialog.setAttribute('aria-labelledby','letter-heading');
    dialog.innerHTML=letterHTML(letter,w,esc);
    document.body.append(dialog);
    const status=$('letter-status');
    $('letter-close').onclick=()=>dialog.close();
    $('letter-copy').onclick=async()=>{
      try {status.textContent=await ClipboardSetText(letter.text)===false?w.letter_copy_failed:state.ui.copied;}
      catch {status.textContent=w.letter_copy_failed;}
    };
    $('letter-save').onclick=async e=>{
      const button=e.currentTarget;
      button.disabled=true;
      try {
        const path=await SaveSupport(kind);
        if (path) status.textContent=fill(state.ui.saved,{path});
      } catch(err) {status.textContent=err?.message ?? String(err);}
      finally {button.disabled=false;}
    };
    dialog.addEventListener('close',()=>{
      dialog.remove();
      out.querySelector('[data-act="support"]')?.focus({preventScroll:true});
    },{once:true});
    dialog.showModal();
  } catch(err){failed(err);}
  finally {
    state.extraBusy=false;
    render();
    if (!document.querySelector('.support-letter[open]')) out.querySelector('[data-act="support"]')?.focus({preventScroll:true});
  }
}

async function loadReports(read) {
  if (checkBusy()) return;
  const ar=state.archives;
  ar.busy=true;
  ar.error='';
  if (state.mode!=='archives') setMode('archives');
  else render();
  try {
    const view=await read();
    if (view) ar.view=view;
  } catch(err){ar.error=err?.message ?? String(err);}
  finally {
    ar.busy=false;
    render();
    out.querySelector('.archive-card.empty button, .archive-card [data-act="archive-repeat"]')?.focus({preventScroll:true});
  }
}

// Restore only ordinary form controls. A report never starts a check or
// selects a privileged option, even when it came from this computer.
function prepareRepeat(r) {
  if (!r || checkBusy()) return;
  switch (r.kind) {
    case 'monitor': case 'series': case 'journal': {
      const tools=state.tools;
      tools.amount[r.kind]=r.amount;
      if (r.kind==='series') tools.host=r.target;
      if (r.kind==='monitor') Object.assign(tools,{service:r.target,traffic:false,events:r.events});
      chooseTool(r.kind);
      break;
    }
    case 'load':
      Object.assign(state.load,{shown:true,budget:r.amount,error:'',phase:'idle'});
      setMode('live');
      $('load-budget')?.focus();
      break;
    case 'live':
      state.load.shown=false;
      state.live.phase='idle';
      state.liveFrames=false;
      state.capture={traffic:false,events:r.events};
      typed.live=r.target;
      setMode('live');
      break;
    case 'site': case 'sites':
      Object.assign(state,{phase:'idle',openBrowser:false,error:''});
      state.sites.shown=false;
      typed.site=r.target;
      setMode('site');
      if(r.kind==='sites') out.querySelector('[data-act="sites-start"]')?.focus();
      break;
    case 'health':setMode('health');break;
    case 'app':
      Object.assign(state.app,{phase:'idle',error:'',compare:false,watch:r.watch,udp:false,names:false,online:false,
        gameEnabled:false,game:null,gameQuery:'',timeline:false,library:r.library,events:r.events,download:false,selected:r.target});
      typed.app=r.target;
      setMode('app');
      break;
    default:return;
  }
  toast(r.download?state.T.archive_download_hint:state.T.archive_prepared);
}

async function startCheck(site, visible, repeat = false) {
  if (!site || state.remoteBusy || state.historyBusy || state.phase === 'running' || state.sites.phase === 'running' || $('browser-consent')) return;
  const ui = state.ui;
  if (visible && !await confirmAction('browser-consent', ui.browser_consent_title, ui.browser_consent_risk, ui.browser_consent_open)) return;
  const prior = repeat ? currentSiteView() : null;
  state.repeating = repeat;
  running(site, visible);
  try {
    const view = await (repeat ? RepeatSiteCheck() : visible ? CheckInBrowser(site) : Check(site));
    showView(view);
    if (visible && view.steps.find(s => s.id === 'browser')?.facts?.some(([k, v]) => k === 'br.status' && v === 'unavailable')) {
      toast(state.ui.browser_missing);
    }
  } catch (err) {
    if (prior) {
      showView(prior);
      failed(err);
    } else Object.assign(state, { phase: 'idle', error: err?.message ?? String(err), steps: state.blank });
  }
  state.repeating = false;
  state.visible = false;
  render();
}

// A repeat or a HAR recheck can fail after running() has replaced the displayed result.
function currentSiteView() {
  if (state.phase !== 'done') return null;
  return {
    host: state.host, public_name: state.publicName, verdict: state.verdict, steps: state.steps, hosts: state.hosts, slow: state.slow, own: state.own,
    compare: state.comparison?.rows, compare_note: state.comparison?.note,
    provider: state.provider, remote: state.remote,
    history: state.history, can_compare_saved: state.savedAvailable, not_recorded: state.notRecorded,
  };
}

function running(site, visible) {
  Object.assign(state, { phase: 'running', host: site, error: '', details: false, modal: false, reveal: false, hosts: [], slow: [], own: null,
    visible, progress: null, steps: state.blank.map((s, i) => ({ ...s, status: i === 0 ? 'run' : 'wait' })) });
  state.sites.shown = false;
  render();
}

function showView(view) {
  Object.assign(state, { phase: 'done', host: view.host, publicName: view.public_name, verdict: view.verdict, steps: view.steps,
    provider: view.provider || '', remote: view.remote || '', remoteError: '',
    history: view.history || state.history, savedAvailable: !!view.can_compare_saved, notRecorded: !!view.not_recorded,
    hosts: view.hosts || [], slow: view.slow || [], own: view.own || null,
    comparison: view.compare ? { rows: view.compare, note: view.compare_note } : null });
}

// A record pasted, picked or dropped: read it, then compare it with whynet's check (of its site, first, when needed).
let ownReadPending = false;
let siteEdits = 0;
const siteAddress = () => ({ mode: state.mode, value: input.value, edits: siteEdits });
async function readOwn(read) {
  const m = state.ownModal;
  if (!m || m.status === 'reading' || ownReadPending || state.mode !== 'site') return;
  const before = siteAddress();
  ownReadPending = true;
  let info;
  try { info = await read(); }
  catch (err) {
    if (m === state.ownModal) { Object.assign(m, { status: 'warn', msg: err?.message ?? String(err) }); render(); }
    return;
  } finally { ownReadPending = false; }
  if (m !== state.ownModal || !info?.site || state.mode !== 'site') return;
  const prior = info.recheck ? currentSiteView() : null;
  const details = state.details;
  if (info.recheck) { state.ownModal = null; running(info.site, false); }
  else { Object.assign(m, { status: 'reading', msg: fill(state.ui.own_reading, info) }); render(); }
  const pending = state.ownModal;
  try {
    showView(await CompareHAR());
    if (state.ownModal === pending) {
      const page = harAddress(info, before, siteAddress());
      if (page) input.value = typed.site = page;
      state.ownModal = null;
      if (state.mode === 'site') state.details = true;
    }
  } catch (err) {
    if (prior) showView(prior);
    else if (info.recheck) Object.assign(state, { phase: 'idle', steps: state.blank });
    if (state.mode === 'site' && state.ownModal === pending) {
      state.details = details;
      state.ownModal = Object.assign(m, { status: 'warn', msg: err?.message ?? String(err) });
    }
  }
  render();
}

function chooseTool(kind) {
  if (checkBusy() || !Object.hasOwn(state.tools.amount,kind)) return;
  const tools=state.tools;
  Object.assign(tools,{kind,phase:tools.views[kind]?'done':'idle',error:'',cancelled:false,progress:null});
  if (state.mode !== 'tools') setMode('tools');
  else {
    render();
    ($('tool-host') || $('tool-'+kind))?.focus({preventScroll:true});
  }
}

function prepareNext(target,host) {
  if (checkBusy()) return;
  if (target === 'health') { setMode('health'); return; }
  if (target === 'timeline') {
    const ap=state.app;
    if (ap.view?.exe?.toLowerCase() !== 'steam.exe') return;
    Object.assign(ap,{selected:ap.view.exe,phase:'idle',compare:false,watch:false,download:false,library:false,timeline:true,online:false});
    state.details=false;
    input.value=ap.name;
    loadPrograms();
    showGames(true);
    return;
  }
  if (target==='series' && host) state.tools.host=host;
  chooseTool(target);
}

async function startTool() {
  if (checkBusy() || state.mode!=='tools') return;
  const tools=state.tools, opts=toolOptions(tools);
  if (opts.kind==='series' && !opts.host) {
    tools.error=state.T.invalid;
    render();
    $('tool-host')?.focus();
    return;
  }
  Object.assign(tools,{phase:'running',progress:null,error:'',cancelled:false});
  render();
  try {
    const view=opts.kind==='monitor' && (tools.traffic || tools.events)
      ? await CheckMonitor(opts,tools.traffic,tools.events) : await CheckTool(opts);
    if (view) tools.views[opts.kind]=view;
    else tools.cancelled=true;
  } catch (err) { tools.error=err?.message ?? String(err); }
  tools.phase=tools.views[opts.kind]?'done':'idle';
  render();
  if (tools.error) ($('tool-host') || $('tool-service'))?.focus();
}

EventsOn('tool-progress', p => {
  const tools=state.tools;
  if (tools.phase !== 'running' || (p.pulse ? 'monitor':'series')!==tools.kind) return;
  tools.progress={...p,service:p.service || tools.progress?.service};
  const el=$('tool-progress');
  if (el) el.innerHTML=toolProgress(tools,state.T,esc,fill);
});

// Each mode keeps what was typed in it.
const typed = { site: '', live: '', app: '', health: '', tools: '', archives: '' };
function setMode(mode) {
  typed[state.mode] = input.value;
  if (mode !== 'site') state.ownModal = null;
  state.health.fromSite = false;
  state.health.traffic = false;
  state.mode = mode;
  input.value = typed[state.mode];
  state.details = false;
  watchPrograms(state.mode === 'app');
  render();
  (mode === 'archives' ? out.querySelector('[data-act="archive-pick"]') :
    mode === 'tools' ? $('tool-host') || $('tool-amount') : form.hidden ? $('game-load') : mode === 'health' || input.disabled ? checkBtn : input)?.focus({ preventScroll: true });
}
modeEl.addEventListener('click', e => {
  const b = e.target.closest('button[data-mode]');
  if (!b || b.disabled || b.dataset.mode === state.mode) return;
  setMode(b.dataset.mode);
});

form.addEventListener('submit', e => {
  e.preventDefault();
  if (state.mode === 'tools' || state.mode === 'archives' || checkBusy()) return;
  if (state.mode === 'live' && !state.load.shown) startLive(input.value.trim(), false);
  else if (state.mode === 'live') return;
  else if (state.mode === 'app') startApp();
  else if (state.mode === 'health') startHealth();
  else startCheck(input.value.trim(), !!$('visible-browser')?.checked);
});

// In the app mode the field searches the list; typing after a result goes back to the list.
input.addEventListener('input', () => {
  if (state.mode === 'site') siteEdits++;
  const ap = state.app;
  if (state.mode !== 'app') return;
  if (ap.phase === 'done') { ap.phase = 'idle'; state.details = false; loadPrograms(); }
  if (ap.phase === 'idle') {
    ap.selected = '';
    ap.online = false;
    render();
    const list = out.querySelector('.plist');
    if (list) list.scrollTop = 0; // a new search shows its first matches
  }
});

function selectProgram(exe) {
  const ap = state.app;
  if (ap.selected !== exe) ap.online = false;
  if (exe.toLowerCase()!=='steam.exe') ap.library=false;
  ap.selected = exe;
}

async function showGames(enabled) {
  const ap = state.app;
  ap.gameEnabled = enabled;
  ap.online = false;
  if (!enabled) { ap.timeline=false; render(); return; }
  ap.loadingGames = true;
  render();
  $('steam-game')?.focus();
  try { ap.games = await SteamGames() || []; }
  catch { ap.games = []; }
  ap.loadingGames = false;
  if ($('game-list')) $('game-list').innerHTML = gameListHTML(ap, state.A, esc);
}

out.addEventListener('input', e => {
  if (e.target.id === 'tool-host') { state.tools.host=e.target.value; return; }
  if (e.target.id === 'tool-service') { state.tools.service=e.target.value; return; }
  if (e.target.id === 'transfer-index') {updateReading(e.target,state.app.view?.activity?.download);return;}
  if (e.target.id !== 'steam-game') return;
  const ap = state.app;
  ap.game = null;
  ap.gameQuery = e.target.value;
  ap.online = false;
  if ($('game-online')) $('game-online').checked = false;
  $('game-list').innerHTML = gameListHTML(ap, state.A, esc);
  fitWindow();
});
out.addEventListener('keydown', e => {
  if (['tool-host','tool-service'].includes(e.target.id) && e.key === 'Enter' && !e.isComposing) { e.preventDefault(); startTool(); return; }
  if (e.target.id !== 'steam-game') return;
  const first = $('game-list').querySelector('button');
  if (e.key === 'ArrowDown') first?.focus();
  if (e.key === 'Enter' && !e.isComposing) {
    e.preventDefault();
    if (first) first.click();
    else if (state.app.phase==='done') inspectGame(gameID(state.app));
    else if (gameID(state.app)) checkBtn.focus();
    else toast(state.A.game_invalid);
  }
});

out.addEventListener('dblclick', e => {
  const el = e.target.closest('[data-act="app-pick"]');
  if (el) { selectProgram(el.dataset.exe); startApp(); }
});

out.addEventListener('click', async e => {
  const el = e.target.closest('[data-act]');
  const act = el?.dataset.act;
  if (act === 'details') { state.details = !state.details; render(); }
  else if (act === 'peak') showSample(el.dataset.index);
  else if (act === 'update-no') { state.update = null; render(); }
  else if (act === 'update-yes') {
    if (checkBusy() || state.updating || !state.update) return;
    state.updating = true; render();
    try { await Update(); } // on success the app restarts into the new version
    catch (err) { const v = state.update.version; Object.assign(state, { update: null, updating: false }); render(); toast(fill(state.ui.update_failed, { error: err?.message ?? err, version: v })); }
  }
  else if (act === 'site-again') startCheck(state.host, false, true);
  else if (act === 'history-open') { state.historyOpen = !state.historyOpen; render(); out.querySelector('[data-act="history-open"]')?.focus({preventScroll:true}); }
  else if (act === 'history-clear') {
    if (await confirmAction('history-consent', state.ui.history_clear, state.ui.history_confirm, state.ui.history_clear)) {
      changeHistory(() => ClearSiteHistory(), 'clear');
    }
  }
  else if (act === 'favorite') changeHistory(() => SetFavorite(el.dataset.host, !state.history.favorites?.includes(el.dataset.host)));
  else if (act === 'compare-saved') changeHistory(() => CompareSuccessful(), 'compare');
  else if (act === 'second') compareNetwork();
  else if (act === 'history-pick') { input.value = el.dataset.host; input.focus(); }
  else if (act === 'in-browser') startCheck(input.value.trim() || state.host, true);
  else if (act === 'own') { state.ownModal = { tab: state.browser, status: '', msg: '' }; render(); }
  else if (act === 'own-tab') { state.ownModal.tab = el.dataset.tab; render(); }
  else if (act === 'own-close' || (act === 'own-backdrop' && e.target === el)) {
    if (state.ownModal?.status !== 'reading') { state.ownModal = null; render(); }
  }
  else if (act === 'own-paste') readOwn(PasteHAR);
  else if (act === 'own-pick') readOwn(PickHAR);
  else if (act === 'finish') { el.disabled = true; FinishBrowser(); }
  else if (act === 'app-pick') {
    const p = state.app.list.find(x => x.exe === el.dataset.exe);
    if (p?.browser) toast(fill(state.A.browser, { name: p.name }));
    else if (p) { selectProgram(p.exe); render(); }
  }
  else if (act === 'tool') chooseTool(el.dataset.kind);
  else if (act === 'service') {
    state.tools.service=el.dataset.host;
    $('tool-service').value=state.tools.service;
    $('tool-service').focus({preventScroll:true});
  }
  else if (act === 'archive-pick') loadReports(()=>PickReport(Number(el.dataset.slot)));
  else if (act === 'archive-clear') loadReports(()=>ClearReport(Number(el.dataset.slot)));
  else if (act === 'archive-swap') loadReports(SwapReports);
  else if (act === 'archive-repeat') prepareRepeat(state.archives.view?.cards[Number(el.dataset.slot)]?.repeat);
  else if (act === 'ref-save' || act === 'ref-delete') changeReference(act==='ref-save');
  else if (act === 'support') openLetter(reportKind());
  else if (act === 'library-pick') inspectGame(el.dataset.id);
  else if (act === 'library-apply') inspectGame(gameID(state.app));
  else if (act === 'tool-start') startTool();
  else if (act === 'tool-finish') { el.disabled=true; FinishMonitor(); }
  else if (act === 'tool-cancel') { el.disabled=true; CancelTool(); }
  else if (act === 'next') prepareNext(el.dataset.next,el.dataset.host);
  else if (act === 'load-next') {
    const n=state.load.view?.next_budget;
    if (!checkBusy() && [64,256].includes(n)) { state.load.budget=n; startLoad(); }
  }
  else if (act === 'load-start') startLoad();
  else if (act === 'load-cancel') { el.disabled = true; CancelLoad(); }
  else if (act === 'game-pick') {
    const ap = state.app;
    if (ap.phase==='done') { inspectGame(el.dataset.id); return; }
    const game = ap.games.find(g => g.id === el.dataset.id);
    if (game) {
      ap.game = game;
      ap.gameQuery = game.name || game.id;
      ap.online = false;
      render();
      $('game-online')?.focus({preventScroll:true});
    }
  }
  else if (act === 'app-compare' || act === 'app-back') {
    const ap = state.app;
    ap.compare = act === 'app-compare';
    ap.phase = ap.compare ? 'idle' : 'done';
    ap.watch = ap.online = false;
    ap.error = '';
    state.details = false;
    render();
    if (ap.compare) checkBtn.focus();
  }
  else if (act === 'app-mark') MarkAppDelay();
  else if (act === 'app-done') { el.disabled = true; $('app-mark').disabled = true; FinishApp(); }
  else if (act === 'health-fix') runHealthBatch(false);
  else if (act === 'health-undo') runHealthBatch(true);
  else if (act === 'site-health') { setMode('health'); state.health.fromSite = true; startHealth(true); }
  else if (act === 'health-repeat-site') { const host = state.host; setMode('site'); if (state.sites.shown) startSites(); else startCheck(host, false, true); }
  else if (act === 'sites-start') startSites();
  else if (act === 'sites-stop') { el.disabled = true; StopSites(); }
  else if (act === 'sites-back') { state.sites.shown = true; state.details = false; render(); }
  else if (act === 'site-open') { input.value = el.dataset.host; startCheck(el.dataset.host, false); }
  else if (act === 'health-site') setMode('site');
  else if (act === 'health-app') setMode('app');
  else if (act === 'app-cancel') CancelApp();
  else if (act === 'live-done' || act === 'live-cancel') await stopLive(act === 'live-cancel');
  else if (act === 'live-mark') { MarkLag(); state.live.lags++; updateLiveRec(); }
  else if (act === 'live-settings') { state.live.phase = 'idle'; state.details = false; render(); input.focus({ preventScroll: true }); }
  else if (act === 'live-again') startLive(state.live.target, true);
  else if (act === 'view-lanes' || act === 'view-lines') { state.live.chart = act.slice(5); render(); }
  else if (act === 'open') { state.modal = reportKind(); state.reveal = false; render(); $('m-title')?.closest('.m').querySelector('[data-act="save"]').focus(); }
  else if (act === 'close' || (act === 'backdrop' && e.target === el)) { state.modal = false; render(); }
  else if (act === 'copy') {
    try { await CopyReport(state.modal || reportKind(), !(state.modal && state.reveal)); toast(state.ui.copied); } catch (err) { failed(err); }
  } else if (act === 'save') {
    try { const path = await SaveReport(state.modal, !state.reveal); if (path) toast(fill(state.ui.saved, { path })); } catch (err) { failed(err); }
  }
});

out.addEventListener('input', e => { if (e.target.id === 'seek') showSample(e.target.value); });
out.addEventListener('mousemove', e => {
  if (e.target.closest('#full-box')) chartHover(e);
  if (e.target.id === 'seek' && !e.buttons) {
    const rect = e.target.getBoundingClientRect();
    showSample(Math.round((e.clientX - rect.left) / rect.width * e.target.max));
  }
});
out.addEventListener('mouseout', e => {
  if (e.target.closest('#full-box') && !e.relatedTarget?.closest?.('#full-box') && $('tip')) $('tip').hidden = true;
});

out.addEventListener('change', e => {
  if (e.target.id === 'health-traffic') { state.health.traffic = e.target.checked; return; }
  const capture=/^(live|monitor|app)-(traffic|events)$/.exec(e.target.id);
  if (capture) {
    const target=capture[1]==='live' ? state.capture : capture[1]==='monitor' ? state.tools : state.app;
    target[capture[2]]=e.target.checked;
    return;
  }
  if (e.target.id === 'tool-amount') { state.tools.amount[state.tools.kind]=Number(e.target.value); return; }
  if (e.target.id === 'app-library') {
    state.app.library=e.target.checked;
    if (e.target.checked) Object.assign(state.app,{gameEnabled:false,online:false,timeline:false,watch:false,download:false});
    render();return;
  }
  if (e.target.id === 'app-download') {
    state.app.download=e.target.checked;
    if (e.target.checked) Object.assign(state.app,{watch:false,gameEnabled:false,timeline:false,online:false});
    render(); return;
  }
  if (e.target.id === 'game-timeline') { state.app.timeline=e.target.checked; render(); return; }
  if (e.target.id === 'app-watch') { state.app.watch = e.target.checked; render(); return; }
  if (e.target.id === 'game-enable') { showGames(e.target.checked); return; }
  if (e.target.id === 'game-online') { state.app.online = e.target.checked; return; }
  if (e.target.id === 'load-budget') { state.load.budget = Number(e.target.value); render(); return; }
  if (e.target.id === 'history-on') { const enabled = e.target.checked; changeHistory(() => SetSiteHistory(enabled)); return; }
  if (e.target.id === 'history-filter') { state.historyFilter = e.target.value; render(); $('history-filter')?.focus({preventScroll:true}); return; }
  if (e.target.id === 'visible-browser') { state.openBrowser = e.target.checked; return; }
  if (e.target.id === 'live-frames') {
    state.liveFrames = e.target.checked;
    try { localStorage.setItem('live-frames', state.liveFrames ? '1' : '0'); } catch { /* remembered for this run only */ }
    return;
  }
  if (e.target.id === 'app-names') { state.app.names = e.target.checked; return; }
  if (e.target.id === 'app-udp') {
    state.app.udp = e.target.checked;
    try { localStorage.setItem('app-udp', state.app.udp ? '1' : '0'); } catch { /* remembered for this run only */ }
    return;
  }
  if (e.target.id !== 'reveal') return;
  state.reveal = e.target.checked;
  refreshPreview();
});

document.addEventListener('keydown', e => {
  if (e.key === 'Escape' && state.modal) { state.modal = false; render(); }
  if (e.key === 'Escape' && state.ownModal && state.ownModal.status !== 'reading') { state.ownModal = null; render(); }
});

// Ctrl+V with the record dialog open: the copied record.
document.addEventListener('paste', e => {
  if (!state.ownModal) return;
  e.preventDefault();
  const text = e.clipboardData?.getData('text') ?? '';
  readOwn(() => ReadHAR(text));
});

OnFileDrop((x, y, paths) => {
  if (!paths?.length) return;
  if (state.ownModal) { readOwn(() => ReadHARFile(paths[0])); return; }
  if (checkBusy() || state.modal || state.updating || document.querySelector('dialog[open]')) return;
  if (state.mode!=='archives' && !paths.some(p=>/\.md$/i.test(p))) return;
  const hover=document.elementFromPoint(x,y)?.closest('[data-report-slot]')?.dataset.reportSlot;
  const slot=dropSlot(paths,hover,state.archives.view?.cards);
  loadReports(()=>OpenReports(slot,paths));
}, false);

function applyInfo(info, lang) {
  state.T = {...info.tools,language:lang};
  Object.assign(state, { lang, ui: info.ui, history: info.history || {}, L: info.live || {}, A: info.app || {}, H: info.health || {}, S: info.sites || {}, siteRows: info.site_rows || [], version: info.version, blank: info.steps, steps: info.steps,
    appBlank: info.app_steps || [], healthAreas: info.health_areas || [], browser: info.browser || 'chromium' });
  setupWindow();
}

async function changeLanguage(lang) {
  if (checkBusy() || state.updating || state.modal) return;
  state.translating = true;
  render();
  try {
    const result = await SetLanguage(lang);
    applyInfo(result.info, lang);
    if (state.phase === 'done' && result.site) showView(result.site);
    if (state.sites.view && result.sites) state.sites.view = result.sites;
    if (state.live.view && result.live) Object.assign(state.live, {view: result.live, links: result.live.links});
    if (state.load.view && result.load) state.load.view = result.load;
    if (result.tools) state.tools.views = result.tools;
    if (result.archives) state.archives.view = result.archives;
    state.archives.error='';
    if (state.app.view && result.program) state.app.view = result.program;
    if (state.health.view && result.health) state.health.view = result.health;
    try { localStorage.setItem('language', lang); } catch { /* session only */ }
  } catch (err) { failed(err); }
  finally {
    state.translating = false;
    render();
    $('language').focus({preventScroll:true});
  }
}

async function init() {
  let english = false;
  try { english = localStorage.getItem('language') === 'en'; } catch { /* Russian by default */ }
  if (english) {
    try { applyInfo((await SetLanguage('en')).info, 'en'); }
    catch { applyInfo(await Info(), 'ru'); }
  } else applyInfo(await Info(), 'ru');
  render();
  input.focus({ preventScroll: true });
  CheckUpdate().then(rel => { if (rel) { state.update = rel; render(); } }).catch(() => {});
}
init();
