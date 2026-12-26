import test from 'node:test';
import assert from 'node:assert/strict';
import { harAddress } from './harAddress.mjs';

const before = { mode: 'site', value: 'https://site.example/first', edits: 0 };
const info = { site: 'site.example', page: 'https://site.example/second', recheck: true };

test('a fresh HAR check uses the page supplied by Go, including its exact path', () => {
  assert.equal(harAddress(info, before, before), info.page);
  const page = 'https://other.example/Topic%2FNext';
  assert.equal(harAddress({ ...info, site: 'other.example', page }, before, before), page);
});

test('cancelled reads and reused checks do not replace the input', () => {
  for (const result of [null, { site: '' }, { ...info, page: '' }, { ...info, recheck: false }]) {
    assert.equal(harAddress(result, before, before), null);
  }
});

test('a late comparison respects another mode or a new edit, even after undo', () => {
  const live = { ...before, mode: 'live' };
  assert.equal(harAddress(info, before, live), null);
  assert.equal(harAddress(info, live, before), null);
  assert.equal(harAddress(info, before, { ...before, value: 'elsewhere.example' }), null);
  assert.equal(harAddress(info, before, { ...before, edits: 2 }), null);
});
