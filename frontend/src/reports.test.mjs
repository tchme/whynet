import test from 'node:test';
import assert from 'node:assert/strict';
import {archivesHTML, dropSlot, referenceHTML, letterHTML} from './reports.mjs';
import {appOptions,libraryHTML,pickerOptionsHTML} from './diagnostics.mjs';
import {freshTools, toolOptions, toolsHTML, progressHTML, currentRates} from './tools.mjs';

const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const fake='"><img src="https://invalid.test/x" onerror="alert(1)">';
const icon=()=>'', fill=(s,v)=>String(s).replace(/{(\w+)}/g,(_,k)=>v[k]);
const t={archive_left:'Earlier',archive_right:'Later',archive_pick:'Open',archive_repeat:'Repeat',meter_declined:'Access declined',ms:'ms'};

test('a report can display arbitrary text without creating HTML, links or checks',()=>{
  const card={title:fake,preview:fake,target:fake,issues:[fake],verdict:'Ready'};
  const state={view:{cards:[card,{...card,repeat:{kind:'health'}}],added:[fake],missing:[fake],note:fake}};
  const html=archivesHTML(state,t,esc,icon);
  assert.doesNotMatch(html,/<img|<a[ >]|data-act="(?:tool-start|health-fix|load-start)"/);
  assert.match(html,/&lt;img/);
  assert.equal((html.match(/data-act="archive-repeat"/g)||[]).length,1);
  assert.match(html,/data-act="archive-swap"/);
  assert.match(archivesHTML({},t,esc,icon),/data-act="archive-pick"/);
  assert.equal(dropSlot(['a.md'],undefined,[card,null]),1);
  assert.equal(dropSlot(['b.md'],'0',[card,null]),0);
  assert.equal(dropSlot(['a.md','b.md'],'1'),0);
});

test('recording Steam scrolling never requests a preselected game or an online test',()=>{
  const ap={library:true,events:true,gameEnabled:true,gameQuery:'42',online:true,timeline:true,watch:true,udp:true,compare:false,download:false};
  const opts=appOptions(ap,'STEAM.exe');
  assert.deepEqual(opts,{library:true,events:true,gameId:'',online:false,timeline:false,watch:false,udp:true,compare:false,download:false});
  assert.equal(appOptions(ap,'other.exe').library,false);
  assert.equal(appOptions(ap,'other.exe').events,false);
  assert.doesNotMatch(pickerOptionsHTML(ap,false,{},esc,t),/id="app-library"/);
  const x={games:[{id:'42',name:fake}],gameQuery:'',view:{activity:{library:true,library_ready:true},changed_games:['42','73']}};
  const html=libraryHTML(x,{},esc);
  assert.match(html,/data-id="73"/);
  assert.match(html,/&lt;img/);
  assert.doesNotMatch(html,/<img|game-online|app-download/);
  x.view.activity.library_ready=false;
  assert.equal(libraryHTML(x,{},esc),'');
});

test('passive monitoring keeps a separate optional target and measured upload and download',()=>{
  const x=freshTools();
  assert.ok(!x.traffic && !x.events && !toolOptions(x).host);
  x.host='example.net';x.service='  example.org  ';x.traffic=true;
  assert.equal(toolOptions(x).host,'example.org');
  x.progress={pulse:{seconds:4,traffic_state:'recorded',traffic:[{name:fake,down:250000,up:1500000}]},service:{stage:'ok',status:200,total_ms:152}};
  const html=progressHTML(x,t,esc,fill);
  assert.match(html,/2[.,]00/);
  assert.match(html,/12[.,]00/);
  assert.match(html,/152 ms/);
  assert.doesNotMatch(html,/<img|example.net/);
  assert.match(currentRates({traffic_state:'declined'},t,esc),/Access declined/);
  x.kind='journal';
  assert.equal(toolOptions(x).host,'');
  assert.doesNotMatch(toolsHTML(x,t,{},esc,fill,icon),/monitor-traffic|monitor-events|tool-service/);
  x.kind='series';x.amount.series=17;
  assert.equal(toolOptions(x).host,'example.net');
  assert.match(toolsHTML(x,t,{},esc,fill,icon),/value="17" selected/);
});

test('support preview and local network reference only offer explicit actions',()=>{
  const l=letterHTML({title:fake,text:fake,charts:[{label:fake,samples:[{value:-1,height:0,caption:fake}]}]},t,esc);
  assert.doesNotMatch(l,/<img|<a[ >]|mailto:|data-act="send"/);
  assert.match(l,/class="gap"/);
  assert.match(l,/id="letter-copy"/);
  assert.match(l,/id="letter-save"/);
  assert.doesNotMatch(referenceHTML({reference_error:true},{},t,esc),/ref-save|ref-delete/);
  assert.match(referenceHTML({can_save:true},{},t,esc),/ref-save/);
  assert.match(referenceHTML({can_delete:true},{},t,esc),/ref-delete/);
});
