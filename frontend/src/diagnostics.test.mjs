import test from 'node:test';
import assert from 'node:assert/strict';
import { appOptions, artworkHTML, appComparisonHTML, gameID, gameListHTML, loadHTML } from './diagnostics.mjs';

const esc = s => String(s).replaceAll('<','&lt;').replaceAll('>','&gt;');
const steam = {gameEnabled: true, games: [{id:'42',name:'Хорошая <игра>'}], gameQuery:'хорошая', watch:true, udp:true, online:true, compare:false};

test('extended domain recording is opt-in and limited to normal recordings', () => {
  const options = x => appOptions(x, 'Spotify.exe').names;
  assert.equal(options({}), undefined);
  assert.equal(options({names:true}), true);
  assert.equal(options({names:true,phase:'idle'}), true);
  assert.equal(options({names:true,phase:'done'}), undefined); // the result screen has no capture checkbox
  assert.equal(options({names:true,watch:true}), undefined);
  assert.equal(options({names:true,download:true}), undefined);
});

test('a specific game needs a selected ID and explicit network consent', () => {
  const match = gameListHTML(steam, {}, esc);
  assert.match(match,/Хорошая &lt;игра&gt;/);
  assert.equal(appOptions(steam, 'steam.exe').online, false);
  const selection = {...steam,game:steam.games[0],gameQuery:steam.games[0].name};
  assert.match(gameListHTML(selection,{game_id:'AppID'},esc),/AppID 42/);
  assert.match(gameListHTML({...steam, gameQuery:'42'},{game_id:'AppID'},esc),/42 · Хорошая &lt;игра&gt;/);
  assert.deepEqual(appOptions(selection,'Steam.exe'),{udp:false,watch:true,compare:false,gameId:'42',online:true,timeline:false,download:false,library:false,events:false});
  assert.equal(appOptions(selection,'Discord.exe').gameId,'');
  assert.equal(appOptions({...selection, gameEnabled:false},'steam.exe').online,false);
  assert.equal(appOptions({...selection, watch:false, online:false},'steam.exe').udp,true);
  for(const gameQuery of ['0','/1','1/2','1e2','0042','4294967296','<img>']) assert.equal(gameID({gameQuery}),'');
  assert.equal(gameID({gameQuery:' 4294967295 '}),'4294967295');
});

test('both app recordings and selected artwork have distinct visible values', () => {
  assert.equal(artworkHTML({}, [], esc),'');
  const a = {game_title:'Images',game_note:'After recording',compare_title:'Comparison',cmp_normal:'Normal',cmp_slow:'Slow'};
  const pics = artworkHTML(a,[{label:'Icon',local:'missing → ok',timing:'<1 ms',online:'HTTP 200'}],esc);
  assert.match(pics,/missing → ok/);
  assert.match(pics,/&lt;1 ms/);
  assert.match(pics,/HTTP 200/);
  const view = appComparisonHTML({comparison:{rows:[{label:'CPU',before:'10%',after:'—'}],note:'not proof'}},a,{compare_metric:'Metric'},esc);
  assert.ok(view.indexOf('Normal')<view.indexOf('Slow'));
  assert.match(view,/10%.*—/);
  assert.doesNotMatch(view,/undefined|app-compare/);
});

test('traffic can be started only by the explicit button and interrupted mid-test', () => {
  const l = {load_phase:'Phase',load_idle:'Idle',load_download:'Down',load_upload:'Up',load_rest:'Pause',load_title:'Load',load_wait:'Wait',load_start:'Run',load_budget:'Budget',load_unit:'MiB',load_limit:'limit',cancel:'Stop'};
  l.load_intro = 'May disrupt calls';
  const state={budget:64,phase:'idle'};
  const render = () => loadHTML(state,l,{copy:'Copy',save_report:'Report'},esc,(_,v)=>String(v.n));
  assert.match(render(),/value="64" selected/);
  assert.match(render(),/load-start/);
  state.phase='running';state.stage='download';
  assert.doesNotMatch(render(),/load-start/);
  assert.match(render(),/load-cancel/);
  state.phase='done';
  state.view={title:'Partial',explain:'explained',advice:'next',note:'note',columns:['Router'],rows:[{name:'Up',info:'too short',pings:['—'],warning:true}]};
  assert.match(render(),/incomplete.*too short/);
  assert.match(render(),/data-act="open"/);
  assert.match(render(),/May disrupt calls/);
  l.load_cancelled = 'Previous result';
  state.cancelled = true;
  assert.match(render(),/Previous result/);
  assert.doesNotMatch(render(),/undefined/);
});
