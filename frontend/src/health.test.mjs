import { test } from 'node:test';
import assert from 'node:assert/strict';
import { healthProgress, networkHTML, takeTrafficChoice, trafficOption } from './health.mjs';

const escape = s => String(s ?? '').replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('"', '&quot;');
const h = { n_title:'Measurements', n_settings:'Settings', checking:'Checking', n_traffic:'By app', n_traffic_sub:'Once' };
const t = { more:'More', meter_uac:'Administrator access' };

test('per-app monitoring is an explicit choice for just one manual run', () => {
  const hs = {};
  assert.equal(takeTrafficChoice(hs),false);
  assert.doesNotMatch(trafficOption(hs.traffic,h,escape),/checked/);
  hs.traffic = true;
  assert.match(trafficOption(hs.traffic,h,escape),/id="health-traffic" type="checkbox" checked/);
  assert.equal(takeTrafficChoice(hs),true);
  assert.equal(takeTrafficChoice(hs),false);
  for (const traffic of [true,1,'true']) {
    const linked = { traffic, fromSite:true };
    assert.equal(takeTrafficChoice(linked,true),false);
    assert.equal(linked.traffic,false);
  }
  assert.equal(takeTrafficChoice({traffic:'true'}),false);
  assert.equal(takeTrafficChoice({fromSite:true,traffic:true}),true);
  assert.match(trafficOption(false,{...h,n_traffic_again:'Next run'},escape,true),/Next run/);
});

test('Windows progress counts finished steps once and hides the permission hint as soon as results arrive', () => {
  const areas = ['health_adapter','health_loss','health_traffic'].map(id=>({id,name:id,status:'run'}));
  const state = { areas, requested:true };
  const initial = healthProgress(state,h,t,escape);
  assert.match(initial,/Administrator access/);
  assert.match(initial,/0 \/ 3/);
  assert.match(initial,/Settings.*health_adapter.*Measurements.*health_loss.*health_traffic/s);
  areas[0].status = 'skip';
  areas[1].status = 'warn';
  const next = healthProgress(state,h,t,escape);
  assert.doesNotMatch(next,/Administrator access/);
  assert.match(next,/2 \/ 3/);
  areas[1].status = 'ok';
  areas[2].status = 'error';
  assert.match(healthProgress(state,h,t,escape),/3 \/ 3/);
});

test('expandable evidence shares the table renderer and keeps names and diagnoses as text', () => {
  const table = {title:'Traffic',summary:['peak','<alert>'],columns:['App','Rate'],rows:[['<test>.exe','<1']],note:'<tip>'};
  const rows = [{id:'health_traffic',status:'warn',title:'<traffic>',summary:'peak',tables:[table]},
    {id:'health_events',status:'ok',title:'Events',summary:'13',tables:[{...table,rows:Array(13).fill(['one','two'])}]}];
  const html = networkHTML(rows,h,t,escape);
  assert.ok(html.includes('data-area="health_traffic"'));
  assert.ok(html.includes('ico warn'));
  assert.match(html,/&lt;traffic>.*&lt;alert>.*&lt;test>.exe.*&lt;1.*&lt;tip>/s);
  assert.match(html,/<details><summary>More/);
  assert.equal((html.match(/peak/g)||[]).length,2);
  assert.equal(table.summary.length,2);
  assert.equal(networkHTML(null,h,t,escape),'');
});
