import test from 'node:test';
import assert from 'node:assert/strict';
import { segments, overviewLink, peakIndex, resourceBars } from './series.mjs';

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
