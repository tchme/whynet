// Opens the built whynet.exe, starts a site check, closes the window while its hidden browser works
// and fails if the process, that browser or its profile folder is still there afterwards.
import { spawn, execFileSync } from 'node:child_process';
import { readdirSync } from 'node:fs';
import { tmpdir } from 'node:os';

const PORT = 9333;
const sleep = ms => new Promise(r => setTimeout(r, ms));
async function until(what, seconds, probe) {
  for (const end = Date.now() + seconds * 1000; Date.now() < end; await sleep(300)) {
    const got = await probe();
    if (got) return got;
  }
  throw new Error(`${what}: not within ${seconds} s`);
}
const browsers = () => Number(execFileSync('powershell', ['-NoProfile', '-Command',
  `@(Get-CimInstance Win32_Process -Filter "Name='msedge.exe'" | Where-Object { $_.CommandLine -match 'whynet-browser-' }).Count`]));
const folders = () => readdirSync(tmpdir()).filter(n => n.startsWith('whynet-browser-'));

const app = spawn(process.argv[2], { stdio: 'ignore',
  env: { ...process.env, WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${PORT}` } });
let exit = null;
app.on('exit', code => { exit = { code }; });
try {
  const page = await until('the window page', 60, async () => {
    try { return (await (await fetch(`http://127.0.0.1:${PORT}/json/list`)).json()).find(t => t.type === 'page'); } catch { return null; }
  });
  const ws = new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((ok, bad) => { ws.onopen = ok; ws.onerror = bad; });
  let id = 0;
  const run = expression => new Promise((ok, bad) => {
    const n = ++id;
    const listen = m => {
      const d = JSON.parse(m.data);
      if (d.id !== n) return;
      ws.removeEventListener('message', listen);
      d.result?.exceptionDetails ? bad(new Error(JSON.stringify(d.result.exceptionDetails))) : ok(d.result?.result?.value);
    };
    ws.addEventListener('message', listen);
    ws.send(JSON.stringify({ id: n, method: 'Runtime.evaluate', params: { expression, returnByValue: true } }));
  });
  await until('the site screen', 30, () => run(`!!document.querySelector('#visible-browser')`));
  console.log('window:', await run('document.body.innerText.replace(/\\s+/g, " ").slice(0, 200)'));
  await run(`{ const i = document.getElementById('site'); i.value = 'github.com'; document.getElementById('ask').requestSubmit(); } 0`);
  console.log('browser processes during the check:', await until('the hidden browser', 60, browsers));
  execFileSync('taskkill', ['/PID', String(app.pid)]); // no /F: the window gets a normal close
  await until('the exit', 20, () => exit);
  await sleep(1000);
  const left = browsers(), dirs = folders();
  console.log('exit code:', exit.code, '· browser processes left:', left, '· folders left:', dirs.length);
  if (left || dirs.length || exit.code) process.exitCode = 1;
} finally {
  if (!exit) app.kill();
}
process.exit();
