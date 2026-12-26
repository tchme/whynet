import test from 'node:test';
import assert from 'node:assert/strict';
import { harTime } from './harTime.mjs';

const ui = { own_shown: '{s} s', own_shown_ms: '{ms} ms' };
const fill = (text, vars) => text.replace(/\{(\w+)\}/g, (_, key) => vars[key]);
const view = (shown_ms, s) => ({
  ui, lang: 'ru', own: { shown_ms },
  steps: [{ id: 'http', facts: [['http.code', '200']] },
          { id: 'own', facts: [['own.requests', '5'], ['own.shown_s', s]] }],
});

test('the HAR summary uses the reported seconds in either language', () => {
  for (const [ms, s] of [[50, '0.1'], [1250, '1.2'], [9950, '9.9'], [10450, '10.4'], [15500, '15.5']]) {
    const state = view(ms, s);
    assert.equal(harTime(state, fill), s.replace('.', ',') + ' s');
    state.lang = 'en';
    assert.equal(harTime(state, fill), s + ' s');
  }
});

test('a short measured HAR time keeps its exact milliseconds', () => {
  for (let ms = 1; ms < 50; ms++) {
    assert.equal(harTime(view(ms, '0.0'), fill), ms + ' ms');
  }
});

test('a new result without a HAR timing never displays the previous value', () => {
  const state = view(1250, '1.2');
  assert.equal(harTime(state, fill), '1,2 s');
  state.steps = [{ id: 'own', facts: [['own.requests', '5']] }];
  assert.equal(harTime(state, fill), '');
  state.steps = [];
  assert.equal(harTime(state, fill), '');
  assert.equal(harTime(view(0, '1.2'), fill), '');
});
