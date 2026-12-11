import test from 'node:test';
import assert from 'node:assert/strict';
import { segments, overviewLink, peakIndex } from './series.mjs';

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
