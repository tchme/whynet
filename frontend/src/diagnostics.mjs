// UI state here is local to this window. A game selection never goes into
// localStorage or the report, and changing the budget cannot start a transfer.
export function gameMatches(games, query) {
  const q = query.trim().toLowerCase();
  if (!q) return [];
  return games.filter(g => g.id.startsWith(q) || g.name.toLowerCase().includes(q)).slice(0, 6);
}

export function gameID(ap) {
  const input = ap.gameQuery.trim();
  if (ap.game?.id && ap.game.name === input) return ap.game.id;
  return /^[1-9]\d{0,9}$/.test(input) && Number(input) <= 4294967295 ? input : '';
}

export function appOptions(ap, exe) {
  const download = !!ap.download;
  const steam = exe.toLowerCase() === 'steam.exe';
  const library = !!(!download && steam && ap.library);
  const game = !download && !library && steam && ap.gameEnabled;
  const watch = !download && !library && ap.watch;
  const names = ap.names && ap.phase !== 'done' && !watch && !download;
  return { ...(names ? {names:true} : {}), udp: !download && ap.udp && !watch, watch, compare: ap.compare, download, library, events: !!ap.events && !watch,
    timeline: !!(game && gameID(ap) && ap.timeline && !watch),
    gameId: game ? gameID(ap) : '', online: !!(game && gameID(ap) && ap.online) };
}

export function gameListHTML(ap, a, esc) {
  const id = gameID(ap);
  if (id) {
    const name = ap.game ? '' : ap.games.find(g => g.id === id)?.name;
    return `<small role="status">${esc(a.game_id)} ${esc(id)}${name ? ' · ' + esc(name) : ''}</small>`;
  }
  if (ap.loadingGames) return `<small role="status">${esc(a.game_loading)}</small>`;
  if (!ap.gameQuery.trim()) return '';
  const matches = gameMatches(ap.games, ap.gameQuery);
  if (!matches.length) return `<small role="status">${esc(a.game_manual)}</small>`;
  return matches.map(g => `<button type="button" class="game-choice" data-act="game-pick" data-id="${esc(g.id)}">
    <span>${esc(g.name || g.id)}</span><small>${esc(g.id)}</small></button>`).join('');
}

export function pickerOptionsHTML(ap, steam, a, esc, t={}) {
  const option = (id, on, title, note, disabled = false) => `<label class="udpopt">
    <input type="checkbox" id="${id}"${on ? ' checked' : ''}${disabled ? ' disabled' : ''}>
    <span><b>${esc(title)}</b>${esc(note)}</span></label>`;
  const library=steam && ap.library;
  const game = steam ? option('app-library',library,a.library,library?a.library_hint:a.library_short,ap.download)
    + option('game-enable', ap.gameEnabled, a.game_enable, '', ap.download || library) + (ap.gameEnabled && !library ? `
    <div class="game-picker">
      <label for="steam-game">${esc(a.game_label)}</label>
      <input id="steam-game" autocomplete="off" spellcheck="false" maxlength="256" type="search"
        placeholder="${esc(a.game_placeholder)}" value="${esc(ap.gameQuery)}" aria-controls="game-list">
      <div id="game-list">${gameListHTML(ap, a, esc)}</div>
      ${option('game-timeline',ap.timeline,a.timeline,ap.timeline ? a.timeline_hint : a.timeline_short,ap.watch)}
      ${option('game-online', ap.online, a.game_online, a.game_privacy)}
    </div>` : '') : '';
  return `<div class="capture-options">${game}
    ${option('app-download',ap.download,a.download,ap.download ? a.download_hint : a.download_short_hint,library)}
    ${option('app-watch', ap.watch, a.watch, ap.watch ? a.watch_hint : a.watch_short,library || ap.download || (steam && ap.gameEnabled && ap.timeline))}
    ${option('app-events',ap.events && !ap.watch,t.capture_events,t.capture_app,ap.watch)}
    ${option('app-names', ap.names && !ap.watch && !ap.download, a.capture_names, a.capture_hint, ap.watch || ap.download)}
    ${option('app-udp', ap.udp && !ap.watch && !ap.download, a.udp_opt_title, ap.watch ? a.watch_tcp : a.udp_opt_text, ap.watch || ap.download)}
  </div>`;
}

export function libraryHTML(ap,a,esc) {
  const view=ap.view;
  if (!view?.activity?.library || !view.activity.library_ready) return '';
  const games=new Map(ap.games.map(g=>[g.id,g.name]));
  const changed=(view.changed_games || []).map(id=>`<button type="button" class="btn" data-act="library-pick"
    aria-pressed="${ap.libraryChoice?.id===id}" data-id="${esc(id)}">${esc(games.get(id) || id)}</button>`);
  return `<section class="library-result"><h3>${esc(a.library_label)}</h3>
    ${changed.length?`<div class="changed-list"><b>${esc(a.library_changed)}</b>${changed.slice(0,6).join('')}
      ${changed.length>6?`<details><summary>${esc(a.library_more)} (${changed.length-6})</summary>${changed.slice(6).join('')}</details>`:''}</div>`:''}
    <div class="game-picker">
      <label for="steam-game">${esc(a.library_others)}</label>
      <div class="query-row">
        <input id="steam-game" autocomplete="off" spellcheck="false" maxlength="256" type="search" aria-controls="game-list"
          placeholder="${esc(a.game_placeholder)}" value="${esc(ap.gameQuery)}">
        <button type="button" class="btn primary" data-act="library-apply">${esc(a.library_apply)}</button>
      </div>
      <div id="game-list">${gameListHTML(ap,a,esc)}</div>
    </div>
    <p role="status">${esc(ap.libraryBusy?a.library_loading:ap.libraryChoice?a.library_current+' · '+ap.libraryChoice.name:a.library_choose)}</p>
    ${ap.error?`<p role="alert" class="error-text">${esc(ap.error)}</p>`:''}
  </section>`;
}

export function artworkHTML(a, images, esc) {
  if (!images?.length) return '';
  return `<section class="app-artwork"><h3>${esc(a.game_title)}</h3>
    <div>${images.map(im => `<article><b>${esc(im.label)}</b>
      <span>${esc(im.local)}</span>
      ${[im.timing, im.online].filter(Boolean).map(s => `<small>${esc(s)}</small>`).join('')}</article>`).join('')}</div>
    <p class="own-sum">${esc(a.game_note)}</p></section>`;
}

export function appComparisonHTML(v, a, ui, esc) {
  if (!v.comparison) return `<div class="app-reference">
    <span>${esc(a.compare_offer)}</span>
    <button class="btn" data-act="app-compare">${esc(a.compare_action)}</button></div>`;
  const c = v.comparison;
  return `<section class="site-compare app-comparison"><h3>${esc(a.compare_title)}</h3>
    <table><thead><tr><th>${esc(ui.compare_metric)}</th><th>${esc(a.cmp_normal)}</th><th>${esc(a.cmp_slow)}</th></tr></thead>
    <tbody>${c.rows.map(r => `<tr><th scope="row">${esc(r.label)}</th><td>${esc(r.before)}</td><td>${esc(r.after)}</td></tr>`).join('')}</tbody></table>
    <p>${esc(c.note)}</p></section>`;
}

export function loadHTML(load, l, ui, esc, fill) {
  const v = load.view;
  if (load.phase === 'running') {
    const phases = ['idle', 'download', 'rest', 'upload'];
    return `<section class="load-panel" role="status"><h2>${esc(l.load_title)}</h2>
      <p>${esc(l.load_wait)}</p>
      <ol class="load-progress">${phases.map((key,i) => `<li class="${key === load.stage ? 'active' : i < phases.indexOf(load.stage) ? 'done' : ''}">${esc(l['load_'+key])}</li>`).join('')}</ol>
      <button class="btn" data-act="load-cancel">${esc(l.cancel)}</button></section>`;
  }
  const setup = `<div class="load-settings">
    <label for="load-budget">${esc(l.load_budget)}</label>
    <select id="load-budget">${[16,64,256].map(n => `<option value="${n}"${load.budget === n ? ' selected' : ''}>${n} ${esc(l.load_unit)}</option>`).join('')}</select>
    <button class="btn primary" data-act="load-start">${esc(l.load_start)}</button>
    <small>${esc(fill(l.load_limit,{n:load.budget}))}</small>
  </div>`;
  const report = `<span class="split"><button class="btn" data-act="open">${esc(ui.save_report)}</button><button class="btn" data-act="copy">${esc(ui.copy)}</button></span>`;
  return `<section class="load-panel">
    ${load.error ? `<p class="error-text" role="alert">${esc(load.error)}</p>` : ''}
    ${load.cancelled && v ? `<p class="muted" role="status">${esc(l.load_cancelled)}</p>` : ''}
    ${v ? `<h2>${esc(v.title)}</h2><p>${esc(v.explain)}</p>
      <div class="site-compare load-table"><table><thead><tr><th>${esc(l.load_phase)}</th>
        ${v.columns.map(c=>`<th>${esc(c)}</th>`).join('')}</tr></thead><tbody>
        ${v.rows.map(r=>`<tr><th scope="row">${esc(r.name)}<small class="${r.warning?'incomplete':''}">${esc(r.info)}</small></th>
          ${r.pings.map(s=>`<td>${esc(s)}</td>`).join('')}</tr>`).join('')}</tbody></table>
      <p>${esc(v.note)}</p></div><p>${esc(v.advice)}</p>${report}
      ${[64,256].includes(v.next_budget) ? `<div class="next-check"><span>${esc(fill(l.load_next_reason,{n:v.next_budget}))}</span>
        <button class="btn" data-act="load-next">${esc(fill(l.load_next,{n:v.next_budget}))}</button></div>`:''}` : ''}
    ${v ? `<p class="muted">${esc(l.load_intro)}</p>` : ''}
    ${setup}
  </section>`;
}
