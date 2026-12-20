import {appTable} from './tools.mjs';

// A report is an untrusted local file. Its contents are always displayed as text.
export function archivesHTML(state,t,esc,icon) {
  const view=state.view || {}, cards=view.cards || [];
  const list=xs=>`<ul>${xs.map(s=>`<li>${esc(s)}</li>`).join('')}</ul>`;
  const slot=(i)=>{
    const card=cards[i], title=i?t.archive_right:t.archive_left;
    const button=(act,label,style='')=>`<button type="button" class="btn ${style}" data-act="archive-${act}" data-slot="${i}"
      aria-label="${esc(label+' · '+title)}">${esc(label)}</button>`;
    const heading=`<h3><span>${i+1}</span>${esc(title)}</h3>`;
    if (!card) return `<article class="archive-card empty" data-report-slot="${i}">${heading}
      <div class="archive-blank">${icon('reports')}<p>${esc(i?t.archive_second:t.archive_first)}</p>
      ${button('pick',t.archive_pick,i&&!cards[0]?'':'primary')}</div></article>`;
    const issues=(card.issues || []).filter(x=>x!==card.verdict);
    return `<article class="archive-card" data-report-slot="${i}">${heading}
      <div class="archive-meta">${esc(card.at)} · WhyNet ${esc(card.version)}</div>
      <b>${esc(card.title)}</b>${card.target ? `<div class="archive-target">${esc(card.target)}</div>` : ''}
      <p class="archive-verdict">${esc(card.verdict)}</p>
      ${issues.length?list(issues.slice(0,4)):''}
      ${issues.length>4?`<details><summary>${esc(t.archive_more)} (${issues.length-4})</summary>${list(issues.slice(4))}</details>`:''}
      <details class="archive-preview"><summary>${esc(t.archive_original)}</summary>
        <pre tabindex="0">${esc(card.preview)}</pre>${card.truncated?`<p>${esc(t.archive_cut)}</p>`:''}</details>
      ${!card.repeat?`<p class="measure-note">${esc(t.archive_unavailable)}</p>`:''}
      <div class="actions">${card.repeat?button('repeat',t.archive_repeat):''}
        ${button('pick',t.archive_replace,'link')}${button('clear',t.archive_clear,'link')}</div></article>`;
  };
  return `<section class="archives" aria-busy="${!!state.busy}">
    <div class="archive-head"><h1>${esc(t.archive_title)}</h1>${cards[0]&&cards[1]?`<button class="btn" data-act="archive-swap">${esc(t.archive_swap)}</button>`:''}</div>
    <p class="muted">${esc(t.archive_intro)}</p>
    ${state.error?`<p class="error-text" role="alert">${esc(state.error)}</p>`:''}
    ${state.busy?`<p role="status">${esc(t.archive_loading)}</p>`:''}
    <div class="archive-pair">${slot(0)}${slot(1)}</div>
    ${view.added?.length||view.missing?.length?`<div class="archive-delta">
      ${view.added?.length?`<div><b>${esc(t.archive_added)}</b>${list(view.added)}</div>`:''}
      ${view.missing?.length?`<div><b>${esc(t.archive_missing)}</b>${list(view.missing)}</div>`:''}</div>`:''}
    ${view.note?`<p class="measure-note" role="status">${esc(view.note)}</p>`:''}
    ${appTable(view.table,t,esc)}
  </section>`;
}

export function dropSlot(paths,hover,cards=[]) {
  if (paths.length!==1) return 0;
  if (hover==='0' || hover==='1') return Number(hover);
  return cards[0]?1:0;
}

export function referenceHTML(v,h,t,esc) {
  const label=v.can_delete?h.ref_replace:h.ref_save;
  return `<section class="reference">
    ${v.reference?appTable(v.reference,t,esc):`<h3>${esc(h.ref_title)}</h3><p class="muted">${esc(v.reference_error?h.ref_unreadable:h.ref_start)}</p>`}
    <div class="actions">
      ${v.can_save?`<button type="button" class="btn" data-act="ref-save">${esc(label)}</button>`:''}
      ${v.can_delete?`<button type="button" class="btn link" data-act="ref-delete">${esc(h.ref_delete)}</button>`:''}
    </div></section>`;
}

export function letterHTML(letter,t,esc) {
  const graph=chart=>`<figure><figcaption>${esc(chart.label)} <span>${esc(t.letter_peak)} · ${esc(chart.peak)}</span></figcaption>
    <div class="letter-bars">${chart.samples.map(p=>`<span class="${p.value<0?'gap':''}" title="${esc(p.caption)}">
      <i style="height:${Math.max(0,Math.min(100,Number(p.height)))}%"></i></span>`).join('')}</div>
    <div class="letter-times"><span>${esc(chart.from)}</span><span>${esc(chart.to)}</span></div></figure>`;
  return `<h2 id="letter-heading">${esc(letter.title)}</h2><p>${esc(t.letter_intro)}</p>
    <div class="letter-body" tabindex="0"><pre>${esc(letter.text)}</pre>
      ${(letter.charts||[]).map(graph).join('')}<p>${esc(letter.note)}</p></div>
    <p id="letter-status" role="status"></p><div class="actions">
      <button class="btn primary" id="letter-save">${esc(t.letter_save)}</button>
      <button class="btn" id="letter-copy">${esc(t.letter_copy)}</button>
      <button class="btn link" id="letter-close" autofocus>${esc(t.letter_close)}</button></div>`;
}
