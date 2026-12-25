export function profileHint(words, profile) {
  if (!profile) return '';
  if (profile === 'spotify') return words.hint_spotify;
  if (profile === 'discord') return words.hint_discord;
  return profile === 'steam' ? words.hint_steam : words.hint_launcher;
}

// The same localized strings are used in the report and in the window.
// Values can include process names, so escape every display value here.
export function appActivityHTML(a, activity, esc) {
  if (!activity) return '';
  const { marks, details, processes } = activity;
  const title = text => `<div class="details-title">${esc(text)}</div>`;
  const note = text => `<div class="own-sum">${esc(text)}</div>`;
  const delays = marks?.length ? `${title(a.delay_title)}${note(a.delay_range)}
    <ol class="app-delays">${marks.map(m => `<li><time>${esc(m.time)}</time>
      <div>${esc(m.events)}<small>${esc(m.load)}</small></div></li>`).join('')}</ol>` : '';
  const samples = details?.length ? `${title(a.activity_title)}
    <ul class="app-observations">${details.map(line => `<li>${esc(line)}</li>`).join('')}</ul>` : '';
  const rows = processes?.length ? `${title(a.process_title)}${note(a.process_note)}
    <div class="table-wrap app-processes"><table class="hosts">
      <thead><tr><th>${esc(a.col_process)}</th>${[a.col_peak, a.col_thread, a.col_read, a.col_write].map(x => `<th class="num">${esc(x)}</th>`).join('')}</tr></thead>
      <tbody>${processes.map(p => `<tr><td class="host">${esc(p.name)}</td>
        ${[p.cpu, p.thread, p.read, p.write].map(x => `<td class="num">${esc(x)}</td>`).join('')}</tr>`).join('')}</tbody>
    </table></div>` : '';
  return delays + samples + rows;
}
