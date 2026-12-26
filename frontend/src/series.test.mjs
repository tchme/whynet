import test from 'node:test';
import assert from 'node:assert/strict';
import { pingLabel, segments, overviewLink, peakIndex, resourceBars, responseBars } from './series.mjs';

test('history orders the most recent 12 per host and distinguishes 0 ms from no HTTP response', () => {
  const visits = Array.from({length: 16}, (_, n) => ({host: 'example.com', at: 20 - n, http_ms: n - 1}));
  visits.splice(1, 0, {host: 'other.example', at: 20, http_ms: 999});
  const bars = responseBars(visits, 'example.com');
  assert.equal(bars.length, 12);
  assert.deepEqual(bars.map(x => x.at), Array.from({length: 12}, (_, n) => n + 9));
  assert.equal(bars[0].height, 100);
  assert.equal(bars.at(-2).height, 3);
  assert.equal(bars.at(-1).height, 0);
  assert.equal(visits[0].at, 20);
});

test('resource bars share a clock even for overlapping files and zero duration failures', () => {
  assert.deepEqual(resourceBars([]), []);
  assert.deepEqual(resourceBars([{start_ms: 0, ms: 0}]), [{left: 0, width: 0}]);
  assert.deepEqual(resourceBars([{start_ms: 250, ms: 750}, {start_ms: 0, ms: 500}]),
    [{left: 25, width: 75}, {left: 0, width: 50}]);
});

test('gaps stay empty, including missing FPS and late samples', () => {
  assert.deepEqual(segments([0, -1, 120, 90], 5, 400, v => v),
    [['100.0,0.0'], ['300.0,120.0', '400.0,90.0']]);
  assert.deepEqual(segments([-1, -1], 2, 400, v => v), []);
  assert.deepEqual(segments([24], 1, 400, v => v), [['0.0,24.0']]);
});

test('prefer the game server, then a responding control, and keep the peak in its own time slot', () => {
  const links = [{ id: 'router' }, { id: 'ctl_ru' }, { id: 'server' }];
  const series = { server: { ms: [-1, -1] }, ctl_ru: { ms: [12, 186, -1] } };
  assert.equal(overviewLink(links, series), 'ctl_ru');
  assert.equal(peakIndex(series.ctl_ru.ms), 1);
  series.server.ms[1] = 45;
  assert.equal(overviewLink(links, series), 'server');
});

test('a skipped ping leaves a gap at the right time without claiming a packet loss', () => {
  const values = [0, -2, 24, -1, -2];
  const labels = { unmeasured: 'missing', lost: 'timeout' };
  assert.deepEqual(values.map(v => pingLabel(v, labels, x => x + ' ms')),
    ['0 ms', 'missing', '24 ms', 'timeout', 'missing']);
  assert.deepEqual(segments(values, values.length, 400, v => v), [['0.0,0.0'], ['200.0,24.0']]);
});
