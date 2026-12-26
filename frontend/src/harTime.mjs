// Use the seconds already rounded by OwnStep. Very short times still have exact milliseconds.
export function harTime({ own, steps, lang, ui }, fill) {
  if (!(own?.shown_ms > 0)) return '';
  const facts = steps?.find(step => step.id === 'own')?.facts;
  const s = facts?.find(([key]) => key === 'own.shown_s')?.[1];
  if (!s) return '';
  if (s === '0.0') return fill(ui.own_shown_ms, { ms: own.shown_ms });
  return fill(ui.own_shown, { s: lang === 'ru' ? s.replace('.', ',') : s });
}
