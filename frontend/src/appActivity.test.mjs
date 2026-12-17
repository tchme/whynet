import test from 'node:test';
import assert from 'node:assert/strict';
import { appActivityHTML, profileHint } from './appActivity.mjs';

const words = {
  hint_steam: 'library', hint_discord: 'voice', hint_launcher: 'cover',
  delay_title: 'Delays', delay_range: 'interval', activity_title: 'Observations',
  process_title: 'Processes', process_note: '100% means one logical processor',
  col_process: 'Process', col_peak: 'Peak', col_thread: 'Thread', col_read: 'Read', col_write: 'Written',
};
const escape = s => String(s).replaceAll('<', '&lt;').replaceAll('>', '&gt;');

test('app picker uses the selected profile, with a generic fallback', () => {
  assert.equal(profileHint(words, 'steam'), 'library');
  assert.equal(profileHint(words, 'discord'), 'voice');
  assert.equal(profileHint(words, 'epic'), 'cover');
  assert.equal(profileHint(words, undefined), '');
});

test('app details hide absent sections and escape every measured value', () => {
  assert.equal(appActivityHTML(words, null, escape), '');
  const partial = appActivityHTML(words, { details: ['unavailable'], marks: null, processes: [] }, escape);
  assert.match(partial, /unavailable/);
  assert.doesNotMatch(partial, /Delays|Processes|undefined|null/);
  const html = appActivityHTML(words, {
    details: ['<img>'], marks: [{ time: '00:13', events: 'wait', load: '<1 ms' }],
    processes: [{ name: '<a>.exe', cpu: '145%', thread: '88%', read: '8 B', write: '—' }],
  }, escape);
  assert.ok(html.indexOf('Delays') < html.indexOf('Processes'));
  assert.match(html, /00:13/);
  assert.match(html, /&lt;1 ms/);
  assert.match(html, /&lt;a&gt;\.exe/);
  assert.match(html, /145%/);
  assert.doesNotMatch(html, /<img>|<a>|undefined|null/);
});
