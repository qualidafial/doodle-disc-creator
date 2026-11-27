// Runs the app in headless Chromium over the DevTools protocol, for the other
// scripts.
//
// Needs Go, Node 22+ and Chromium (override with CHROMIUM=/path/to/browser).
import { spawn, execFileSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

export const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const children = [];

// Pictures of the page must not vary with the user's locale, or from run to run
// with how the browser happens to schedule its drawing.
const locale = { LANG: 'C.UTF-8', LC_ALL: 'C.UTF-8', LANGUAGE: 'en_US', TZ: 'UTC' };
const repeatable = [
  '--lang=en-US', '--force-color-profile=srgb', '--font-render-hinting=none', '--disable-lcd-antialiasing',
  '--disable-partial-raster', '--num-raster-threads=1', '--disable-threaded-animation',
  '--run-all-compositor-stages-before-draw',
];

function start(command, args, pattern) {
  const child = spawn(command, args, { stdio: ['ignore', 'pipe', 'pipe'], env: { ...process.env, ...locale } });
  children.push(child);
  return new Promise((resolve, reject) => {
    let log = '';
    const read = (data) => {
      log += data;
      const match = log.match(pattern);
      if (match) resolve(match[1]);
    };
    child.stdout.on('data', read);
    child.stderr.on('data', read);
    child.on('error', reject);
    child.on('exit', (code) => reject(new Error(`${command} exited (${code}):\n${log}`)));
    setTimeout(() => reject(new Error(`${command} did not start:\n${log}`)), 30000).unref();
  });
}

async function connect(url) {
  const ws = new WebSocket(url);
  await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
  let id = 0;
  const waiting = new Map();
  const errors = [];
  const handlers = new Map();
  ws.onmessage = ({ data }) => {
    const msg = JSON.parse(data);
    if (msg.id) {
      const { resolve, reject } = waiting.get(msg.id);
      waiting.delete(msg.id);
      return msg.error ? reject(new Error(msg.error.message)) : resolve(msg.result);
    }
    if (msg.method === 'Runtime.exceptionThrown') errors.push(msg.params.exceptionDetails.exception?.description ?? msg.params.exceptionDetails.text);
    if (msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error') errors.push(msg.params.args.map((a) => a.value ?? a.description).join(' '));
    // Accept the confirmation dialogs the UI raises.
    if (msg.method === 'Page.javascriptDialogOpening') send('Page.handleJavaScriptDialog', { accept: true });
    handlers.get(msg.method)?.(msg.params);
  };
  let session;
  function send(method, params = {}, sessionId = session) {
    return new Promise((resolve, reject) => {
      waiting.set(++id, { resolve, reject });
      ws.send(JSON.stringify({ id, method, params, sessionId }));
    });
  }
  // on sets the one handler of an event.
  const on = (method, handler) => handlers.set(method, handler);
  return { send, on, errors, attach: (s) => { session = s; }, close: () => ws.close() };
}

// open serves a fresh build of the app, opens it in a page of the given size and
// returns the helpers that drive it. Screenshots go to the directory shots, if
// one is given.
async function open(work, { width, height, shots }) {
  const binary = join(work, 'doodledisc');
  execFileSync('go', ['build', '-o', binary, './cmd/doodledisc'], { cwd: root, stdio: 'inherit' });
  const url = await start(binary, ['serve', '-addr', '127.0.0.1:0'], /listening on (http:\S+)/);
  const browser = process.env.CHROMIUM ?? 'chromium';
  const devtools = await start(browser, [
    '--headless=new', '--remote-debugging-port=0', '--no-first-run', '--disable-gpu', ...repeatable,
    `--window-size=${width},${height}`, `--user-data-dir=${join(work, 'profile')}`, 'about:blank',
  ], /DevTools listening on (ws:\S+)/);

  const cdp = await connect(devtools);
  const { targetInfos } = await cdp.send('Target.getTargets');
  const page = targetInfos.find((t) => t.type === 'page');
  const { sessionId } = await cdp.send('Target.attachToTarget', { targetId: page.targetId, flatten: true });
  cdp.attach(sessionId);
  await cdp.send('Runtime.enable');
  await cdp.send('Page.enable');
  await cdp.send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
  await cdp.send('Page.navigate', { url });

  const evaluate = async (expression) => {
    const r = await cdp.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception.description);
    return r.result.value;
  };
  const until = async (what, expression, timeout = 90000) => {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      if (await evaluate(expression)) return;
      await new Promise((r) => setTimeout(r, 100));
    }
    throw new Error(`timed out waiting for ${what}; status: ${await evaluate("document.getElementById('status')?.textContent")}`);
  };
  const idle = "document.getElementById('busy')?.hidden";
  const text = (id) => evaluate(`document.getElementById('${id}').textContent`);
  const count = (selector) => evaluate(`document.querySelectorAll('${selector}').length`);
  const click = async (id) => {
    await evaluate(`document.getElementById('${id}').click()`);
    await until(id, idle);
  };
  const expect = (ok, message) => { if (!ok) throw new Error(message); };
  // capture returns a PNG of the page, or of the clip rectangle on it.
  const capture = async (clip) => {
    const { data } = await cdp.send('Page.captureScreenshot', clip ? { clip: { scale: 1, ...clip } } : {});
    return Buffer.from(data, 'base64');
  };
  const shoot = async (name) => {
    if (!shots) return;
    mkdirSync(shots, { recursive: true });
    writeFileSync(join(shots, `${name}.png`), await capture());
  };
  // mouse sends a left button event; modifiers is the CDP bit set, 8 for Shift.
  const mouse = (type, x, y, modifiers = 0) => cdp.send('Input.dispatchMouseEvent', { type, x, y, modifiers, button: 'left', buttons: type === 'mouseReleased' ? 0 : 1, clickCount: 1 });
  // importSvg imports a drawing from testdata/ and returns its source.
  const importSvg = async (name) => {
    const svg = readFileSync(join(root, 'testdata', name), 'utf8');
    await evaluate(`(() => {
      const input = document.getElementById('importSvg');
      const data = new DataTransfer();
      data.items.add(new File([${JSON.stringify(svg)}], ${JSON.stringify(name)}, { type: 'image/svg+xml' }));
      input.files = data.files;
      input.dispatchEvent(new Event('change'));
    })()`);
    await until('the import', `${idle} && document.querySelectorAll('#drawing .piece').length > 0`);
    return svg;
  };

  await until('the settings panel', "document.querySelectorAll('#params input').length > 20");
  return { cdp, work, evaluate, until, idle, text, count, click, expect, capture, shoot, mouse, importSvg };
}

// drive runs main against the app, fails the process if it throws or the page
// reports script errors, and cleans up.
export async function drive(options, main) {
  const work = mkdtempSync(join(tmpdir(), 'doodledisc-ui-'));
  try {
    const app = await open(work, options);
    await main(app);
    app.expect(app.cdp.errors.length === 0, `script errors:\n${app.cdp.errors.join('\n')}`);
    app.cdp.close();
  } catch (err) {
    console.error(err.message);
    process.exitCode = 1;
  } finally {
    for (const child of children) child.kill();
    setTimeout(() => {
      rmSync(work, { recursive: true, force: true });
      process.exit();
    }, 500);
  }
}
