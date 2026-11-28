#!/usr/bin/env node
// Times dragging a rim number in headless Firefox, over WebDriver BiDi.
//
//   scripts/drag-perf.mjs [--headed] [--size=WxH] [--variants] [drawing.svg...]
//
// Drawings are names in testdata/. --variants repeats each drag with one style
// switched off at a time, to find what a slow frame is spent on. --headed opens
// a window, which draws as the desktop's Firefox does; the cost of a frame also
// grows with --size, the size of the page (default 1440x900).
//
// Needs Go, Node 22+ and Firefox (override with FIREFOX=/path/to/firefox). A
// snap's own binary is used directly, as the confined one cannot see the
// temporary profile.
import { spawn, execFileSync } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const args = process.argv.slice(2);
const drawings = args.filter((a) => !a.startsWith('--'));
if (!drawings.length) drawings.push('sailboat.svg', 'face.svg');
const variants = [['as is', '']];
if (args.includes('--variants')) {
  variants.push(
    ['no cutouts while held', '#disc .opening { display: none !important; }'],
    ['no vector-effect', 'svg * { vector-effect: none !important; }'],
    ['no red arcs', '.redArc { display: none !important; }'],
  );
}
const moves = 30;
const [width, height] = (args.find((a) => a.startsWith('--size='))?.slice(7) ?? '1440x900').split('x').map(Number);
const headed = args.includes('--headed');
const children = [];

function start(command, commandArgs, pattern) {
  const child = spawn(command, commandArgs, { stdio: ['ignore', 'pipe', 'pipe'] });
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
    setTimeout(() => reject(new Error(`${command} did not start:\n${log}`)), 60000).unref();
  });
}

async function connect(url) {
  const ws = new WebSocket(url);
  await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
  let id = 0;
  const waiting = new Map();
  ws.onmessage = ({ data }) => {
    const msg = JSON.parse(data);
    const caller = waiting.get(msg.id);
    if (!caller) return;
    waiting.delete(msg.id);
    if (msg.type === 'error') caller.reject(new Error(`${msg.error}: ${msg.message}`));
    else caller.resolve(msg.result);
  };
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const call = ++id;
    const late = setTimeout(() => reject(new Error(`${method} got no reply: ${JSON.stringify(params).slice(0, 200)}`)), 60000);
    waiting.set(call, {
      resolve: (v) => { clearTimeout(late); resolve(v); },
      reject: (e) => { clearTimeout(late); reject(e); },
    });
    ws.send(JSON.stringify({ id: call, method, params }));
  });
  return { send, close: () => ws.close() };
}

async function main(work) {
  const binary = join(work, 'doodledisc');
  execFileSync('go', ['build', '-o', binary, './cmd/doodledisc'], { cwd: root, stdio: 'inherit' });
  const app = await start(binary, ['serve', '-addr', '127.0.0.1:0'], /listening on (http:\S+)/);
  const snap = '/snap/firefox/current/usr/lib/firefox/firefox';
  const firefox = process.env.FIREFOX ?? (existsSync(snap) ? snap : 'firefox');
  // The profile is new, so that the user's own Firefox is left alone.
  writeFileSync(join(work, 'user.js'), 'user_pref("dom.disable_beforeunload", true);\n');
  const remote = await start(firefox, [...(headed ? [] : ['--headless']), '--no-remote', '--profile', work,
    '--remote-debugging-port', '0'], /WebDriver BiDi listening on (ws:\S+)/);
  const bidi = await connect(`${remote}/session`);
  await bidi.send('session.new', { capabilities: {} });
  // The first tab is a page of Firefox's own, which may not be driven.
  const { context } = await bidi.send('browsingContext.create', { type: 'tab' });
  // A window keeps the size the desktop gives it.
  if (!headed) await bidi.send('browsingContext.setViewport', { context, viewport: { width, height } });

  // evaluate returns the JSON value of an expression, or of what it resolves to.
  const evaluate = async (expression) => {
    const reply = await bidi.send('script.evaluate', {
      expression: `Promise.resolve(${expression}).then((v) => JSON.stringify(v ?? null))`,
      target: { context }, awaitPromise: true,
    });
    if (reply.type !== 'success') throw new Error(reply.exceptionDetails.text);
    return JSON.parse(reply.result.value);
  };
  // A window that is hidden or covered draws no frames, and timings of it would
  // mean nothing.
  const painted = async () => {
    const drawn = await evaluate(`new Promise((r) => {
      requestAnimationFrame(() => requestAnimationFrame(() => r(true)));
      setTimeout(() => r(document.visibilityState), 20000);
    })`);
    if (drawn !== true) throw new Error(`no frame drawn in 20 s (page ${drawn}); keep the window visible`);
  };
  const settled = async () => {
    const deadline = Date.now() + 120000;
    while (!(await evaluate("document.getElementById('busy').hidden"))) {
      if (Date.now() > deadline) throw new Error('the app stayed busy');
      await new Promise((r) => setTimeout(r, 50));
    }
    await painted();
  };
  const pointer = (...actions) => bidi.send('input.performActions', {
    context, actions: [{ type: 'pointer', id: 'mouse', parameters: { pointerType: 'mouse' }, actions }],
  });
  const moveTo = (p) => ({ type: 'pointerMove', x: Math.round(p.x), y: Math.round(p.y), duration: 0 });
  const timed = async (action) => {
    const from = performance.now();
    await action();
    return performance.now() - from;
  };
  const ms = (t) => `${t.toFixed(0)} ms`;

  for (const name of drawings) {
    await bidi.send('browsingContext.navigate', { context, url: app, wait: 'complete' });
    await settled();
    console.log(`page ${await evaluate("innerWidth + 'x' + innerHeight + ' at ' + devicePixelRatio + 'x'")}`);
    const svg = readFileSync(join(root, 'testdata', name), 'utf8');
    await evaluate(`(() => {
      const files = new DataTransfer();
      files.items.add(new File([${JSON.stringify(svg)}], ${JSON.stringify(name)}));
      const input = document.getElementById('importSvg');
      input.files = files.files;
      input.dispatchEvent(new Event('change'));
    })()`);
    await settled();
    for (const button of ['autofit', 'layout']) {
      await evaluate(`document.getElementById('${button}').click()`);
      await settled();
    }
    for (const [variant, css] of variants) {
      await evaluate(`(() => {
        let style = document.getElementById('variant');
        if (!style) document.head.append(style = Object.assign(document.createElement('style'), { id: 'variant' }));
        style.textContent = ${JSON.stringify(css)};
        performance.clearResourceTimings();
      })()`);
      await painted();
      // The held rim mark's middle, and the disc's centre, on screen.
      const at = await evaluate(`(() => {
        const grip = document.querySelector('.grip[data-grip="0"]');
        grip.scrollIntoView({ block: 'nearest' });
        const box = grip.getBBox(), m = grip.getScreenCTM();
        const p = new DOMPoint(box.x + box.width / 2, box.y + box.height / 2).matrixTransform(m);
        const disc = document.getElementById('disc').getBoundingClientRect();
        return {
          x: p.x, y: p.y, cx: disc.x + disc.width / 2, cy: disc.y + disc.height / 2,
          hit: document.elementFromPoint(p.x, p.y)?.dataset.grip,
        };
      })()`);
      if (at.hit !== '0') throw new Error(`${name}: the rim mark is not under the pointer`);
      const radius = Math.hypot(at.x - at.cx, at.y - at.cy), from = Math.atan2(at.y - at.cy, at.x - at.cx);
      await pointer(moveTo(at), { type: 'pointerDown', button: 0 });
      const times = [];
      for (let i = 1; i <= moves; i++) {
        const angle = from + (i * 6 * Math.PI) / 180;
        times.push(await timed(async () => {
          await pointer(moveTo({ x: at.cx + radius * Math.cos(angle), y: at.cy + radius * Math.sin(angle) }));
          await painted();
        }));
      }
      const arcs = await evaluate("document.querySelectorAll('#disc .redArc').length");
      const drop = await timed(async () => {
        await pointer({ type: 'pointerUp', button: 0 });
        await settled();
      });
      const requests = await evaluate(`performance.getEntriesByType('resource')
        .filter((e) => /api\\/(clearance|adjust)/.test(e.name))
        .map((e) => [e.name.replace(/.*\\/api\\/|\\?.*/g, ''), e.duration])`);
      times.sort((a, b) => a - b);
      console.log(`${name}, ${variant}: move median ${ms(times[moves >> 1])}, worst ${ms(times.at(-1))}; `
        + `drop ${ms(drop)}; ${requests.map(([n, t]) => `${n} ${ms(t)}`).join(', ')}; ${arcs} red arcs`);
      // Every variant starts from the same layout.
      await evaluate("document.getElementById('undo').click()");
      await settled();
    }
  }
  bidi.close();
}

const work = mkdtempSync(join(tmpdir(), 'drag-perf-'));
try {
  await main(work);
} finally {
  for (const child of children) child.kill();
  rmSync(work, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
}
