// History is newest first. Keep missed responses as gaps, including the last one.
export function responseBars(visits, host) {
  const sample = visits.filter(v => v.host === host).slice(0, 12).reverse();
  const max = Math.max(1, ...sample.map(v => v.http_ms));
  return sample.map(v => ({ ...v, height: v.http_ms < 0 ? 0 : Math.max(3, 100 * v.http_ms / max) }));
}

// All resource bars use the same zero and end time. The order stays the
// browser's (failed first), so the chart and the details never diverge.
export function resourceBars(files) {
  const end = Math.max(1, ...files.map(f => f.start_ms + f.ms));
  return files.map(f => ({ left: f.start_ms / end * 100, width: f.ms / end * 100 }));
}

// live.ChartSeries uses -2 for a skipped measurement and -1 for a real timeout.
export const UNMEASURED = -2;

export function pingLabel(value, labels, ms) {
  return value === UNMEASURED ? labels.unmeasured : value === -1 ? labels.lost : ms(value);
}

// Negative samples mark gaps in the network or game series. Never join across a gap.
export function segments(values, count, width, y) {
  const parts = [];
  let points = [];
  values.forEach((v, i) => {
    if (v == null || v < 0) {
      if (points.length) parts.push(points);
      points = [];
      return;
    }
    const x = count > 1 ? (i + count - values.length) * width / (count - 1) : 0;
    points.push(`${x.toFixed(1)},${y(v).toFixed(1)}`);
  });
  if (points.length) parts.push(points);
  return parts;
}

export function overviewLink(links, series) {
  const ids = links.map(l => l.id);
  return ['server', 'ctl_ru', 'ctl_world', ...ids].find(id =>
    ids.includes(id) && series[id]?.ms?.some(v => v >= 0)) ?? ids[0];
}

export function peakIndex(values) {
  return values.reduce((best, v, i) => v > values[best] ? i : best, 0);
}
