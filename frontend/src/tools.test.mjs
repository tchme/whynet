import test from 'node:test';
import assert from 'node:assert/strict';
import { freshTools, toolOptions, toolsHTML, progressHTML, appTable, suggestion, nextStep } from './tools.mjs';
import { appOptions, pickerOptionsHTML, loadHTML } from './diagnostics.mjs';

const esc = s => String(s ?? '').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const fill = (s,p) => String(s ?? '').replace(/{(\w+)}/g,(_,k)=>String(p[k]));
const t = {mode:'Tools',journal:'Events',monitor:'Drops',series:'Server',monitor_running:'{time} / {total}, {n}',
  reply_ok:'OK',reply_miss:'Missing',reply_unknown:'Unknown',series_running:'{n}/{total}',stage_ok:'Success',
  previous:'Previous result',cancel:'Cancel',finish:'Finish',next:'Next',go_series:'Set up',next_series:'Compare responses'};
const icon = () => '';

test('only series includes the typed host, each tool remembers a separate result and duration',()=>{
  const x = freshTools();
  x.host = '  example.org  ';
  x.amount.series = 25;
  assert.deepEqual(toolOptions(x),{kind:'monitor',amount:15,host:''});
  x.views.monitor = {title:'Report A'};
  x.kind='journal';
  assert.deepEqual(toolOptions(x),{kind:'journal',amount:1,host:''});
  const render = () => toolsHTML(x,t,{},esc,fill,icon);
  assert.doesNotMatch(render(),/example\.org|Report A|data-act="open"/);
  x.kind='series';
  assert.deepEqual(toolOptions(x),{kind:'series',amount:25,host:'example.org'});
  x.host='"><img src=x>';
  x.cancelled=true;
  x.views.series={title:'Previous answer',columns:['<hdr>'],rows:[['<result>']]};
  assert.match(render(),/Previous result/);
  assert.match(render(),/data-act="open"/);
  assert.doesNotMatch(render(),/<img|<hdr>|<result>|Report A/);
  x.phase='running';
  assert.match(render(),/tool-cancel/);
  assert.doesNotMatch(render(),/tool-finish|tool-start|Previous answer/);
  x.kind='monitor';
  assert.match(render(),/tool-finish/);
  x.progress={pulse:{seconds:3675,router:'ok',world:'miss',count:3}};
  x.amount.monitor=180;
  const live=progressHTML(x,t,esc,fill);
  assert.match(live,/1:01:15 \/ 3:00:00, 3/);
  assert.match(live,/Missing/);
  assert.match(live,/Unknown/);
});

test('contextual actions require matching evidence and never initiate a test directly',()=>{
  assert.equal(nextStep('app_delay_unclear',{steam:true}),'timeline');
  assert.equal(nextStep('app_delay_unclear',{steam:true,timeline:true}),'monitor');
  assert.equal(nextStep('watch_gateway'),'journal');
  assert.equal(nextStep('log_driver'),'health');
  assert.equal(nextStep('content_flaky',{publicHost:true}),'series');
  assert.equal(nextStep('content_flaky',{publicHost:false}),'');
  assert.equal(nextStep('series_limited'),'');
  assert.equal(nextStep('app_ok'),'');
  const html=suggestion('series',t,esc);
  assert.match(html,/data-act="next" data-next="series"/);
  assert.doesNotMatch(html,/tool-start|load-start|href|onclick/);
  assert.match(suggestion('series',t,esc,'images.example.org'),/data-host="images.example.org"/);
  assert.doesNotMatch(suggestion('series',t,esc,'"><img>'),/<img>/);
});

test('Steam timing makes two bookmarks possible and cannot accidentally enable traffic',()=>{
  const x={gameEnabled:true,gameQuery:'42',games:[],watch:false,udp:false,compare:false,timeline:true,online:false};
  const normal=appOptions(x,'steam.exe');
  assert.ok(normal.timeline && !normal.online && !normal.download);
  assert.equal(appOptions(x,'other.exe').timeline,false);
  assert.equal(appOptions({...x,watch:true},'steam.exe').timeline,false);
  assert.match(pickerOptionsHTML(x,true,{},esc),/id="app-watch" disabled/);
  assert.deepEqual(appOptions({...x,download:true,watch:true,udp:true,online:true},'steam.exe'),{
    udp:false,watch:false,compare:false,download:true,timeline:false,gameId:'',online:false,library:false,events:false});
});

test('the download chart keeps gaps and has a keyboard slider with an equivalent table',()=>{
  const v={title:'Download',columns:['At','Rate','CPU','Disk'],rows:[['02','4','—','10%'],['03','0','80%','94%']],
    series:[[4,0],[-1,80],[10,94]],pauses:[false,true]};
  const html=appTable(v,t,esc);
  assert.match(html,/type="range" min="0" max="1" value="1"/);
  assert.match(html,/aria-valuetext="03 · 0 · 80% · 94%"/);
  assert.match(html,/class="in-pause"/);
  assert.match(html,/<td>—<\/td>/);
  assert.doesNotMatch(html,/NaN|undefined|height:-/);
  assert.equal(appTable(null,t,esc),'');
});

test('a short transfer has an explicitly labelled larger test with consent',()=>{
  const x={budget:16,phase:'done',view:{columns:[],rows:[],next_budget:64}};
  const words={load_next_reason:'Traffic {n}',load_next:'Repeat {n}'};
  const render=()=>loadHTML(x,words,{},esc,fill);
  assert.match(render(),/Traffic 64/);
  assert.match(render(),/data-act="load-next">Repeat 64/);
  assert.equal(x.budget,16);
  x.view.next_budget=1024;
  assert.doesNotMatch(render(),/load-next/);
  x.phase='running';x.view.next_budget=64;
  assert.doesNotMatch(render(),/load-next/);
});
