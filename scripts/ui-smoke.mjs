#!/usr/bin/env node
// Drives the browser UI in headless Chromium and fails on script errors.
//
//   scripts/ui-smoke.mjs [screenshot-dir]
//
// Needs Go, Node 22+ and Chromium (override with CHROMIUM=/path/to/browser).
import { spawn, execFileSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, readFileSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const shots = process.argv[2];
const work = mkdtempSync(join(tmpdir(), 'doodledisc-ui-'));
const children = [];

function start(command, args, pattern) {
  const child = spawn(command, args, { stdio: ['ignore', 'pipe', 'pipe'] });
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
  };
  let session;
  function send(method, params = {}, sessionId = session) {
    return new Promise((resolve, reject) => {
      waiting.set(++id, { resolve, reject });
      ws.send(JSON.stringify({ id, method, params, sessionId }));
    });
  }
  return { send, errors, attach: (s) => { session = s; }, close: () => ws.close() };
}

async function main() {
  const binary = join(work, 'doodledisc');
  execFileSync('go', ['build', '-o', binary, './cmd/doodledisc'], { cwd: root, stdio: 'inherit' });
  const url = await start(binary, ['serve', '-addr', '127.0.0.1:0'], /listening on (http:\S+)/);
  const browser = process.env.CHROMIUM ?? 'chromium';
  const devtools = await start(browser, [
    '--headless=new', '--remote-debugging-port=0', '--no-first-run', '--disable-gpu',
    '--window-size=1600,1000', `--user-data-dir=${join(work, 'profile')}`, 'about:blank',
  ], /DevTools listening on (ws:\S+)/);

  const cdp = await connect(devtools);
  const { targetInfos } = await cdp.send('Target.getTargets');
  const page = targetInfos.find((t) => t.type === 'page');
  const { sessionId } = await cdp.send('Target.attachToTarget', { targetId: page.targetId, flatten: true });
  cdp.attach(sessionId);
  await cdp.send('Runtime.enable');
  await cdp.send('Page.enable');
  await cdp.send('Emulation.setDeviceMetricsOverride', { width: 1600, height: 1000, deviceScaleFactor: 1, mobile: false });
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
  const shoot = async (name) => {
    if (!shots) return;
    mkdirSync(shots, { recursive: true });
    const { data } = await cdp.send('Page.captureScreenshot');
    writeFileSync(join(shots, `${name}.png`), Buffer.from(data, 'base64'));
  };
  const mouse = (type, x, y) => cdp.send('Input.dispatchMouseEvent', { type, x, y, button: 'left', buttons: type === 'mouseReleased' ? 0 : 1, clickCount: 1 });

  await until('the settings panel', "document.querySelectorAll('#params input').length > 20");
  const svg = readFileSync(join(root, 'testdata', 'face.svg'), 'utf8');
  await evaluate(`(() => {
    const input = document.getElementById('importSvg');
    const data = new DataTransfer();
    data.items.add(new File([${JSON.stringify(svg)}], 'face.svg', { type: 'image/svg+xml' }));
    input.files = data.files;
    input.dispatchEvent(new Event('change'));
  })()`);
  await until('the import', `${idle} && document.querySelectorAll('#drawing .piece').length > 0`);
  const pieces = await count('#drawing .piece');
  await shoot('1-imported');

  await click('autofit');
  await click('layout');
  expect((await text('status')).includes('laid out'), `layout: ${await text('status')}`);
  expect(await count('#disc .raised') === await count('#segments li'), 'disc view is missing numbers');
  await shoot('2-laid-out');
  // Saved files are named after the imported drawing. Capture instead of saving.
  await evaluate('HTMLAnchorElement.prototype.click = function () { (window.saved ??= []).push(this.download); }');
  for (const id of ['exportStl', 'exportSvg', 'save']) {
    await evaluate(`document.getElementById('${id}').click()`);
  }
  await until('the downloads', 'window.saved?.length === 3');
  const saved = `${(await evaluate('window.saved')).sort()}`;
  expect(saved === 'face-doodle-disc.stl,face-doodle-disc.svg,face.json', `saved as ${saved}`);
  await click('next');
  await new Promise((r) => setTimeout(r, 500));
  expect((await text('step')).startsWith('2 of'), `step: ${await text('step')}`);
  await shoot('3-step');
  // The source art shows inside the cutouts filled so far, at its own width.
  const sources = await count('#disc .source');
  expect(sources > 0 && sources < pieces, `step 2 shows ${sources} of ${pieces} source shapes`);
  const drawnWidths = await evaluate("[...document.querySelectorAll('#disc .source.line')].map((p) => parseFloat(getComputedStyle(p).strokeWidth) / +p.getAttribute('stroke-width'))");
  expect(drawnWidths.every((r) => Math.abs(r - 1) < 1e-3), `disc view source widths: ${drawnWidths}`);
  await evaluate("document.getElementById('showSource').click()");
  expect(await count('#disc .source') === 0, 'source art was not hidden');
  await evaluate("document.getElementById('showSource').click()");
  await evaluate("document.getElementById('hideDisc').click()");
  expect(await count('#disc .source') === pieces, 'the result does not show all the source art');
  await shoot('4-result');
  await evaluate("document.getElementById('hideDisc').click()");


  // Cut a line with a real click, then undo.
  await evaluate("document.querySelector('input[value=cut]').click()");
  // Cut mode shows the artwork as imported, not the enlarged cutouts.
  expect(await count('#drawing .piece.source') === pieces, 'cut mode does not show the source shapes');
  const widths = await evaluate("[...document.querySelectorAll('#drawing .piece.line')].map((p) => parseFloat(getComputedStyle(p).strokeWidth) / +p.getAttribute('stroke-width'))");
  expect(widths.length > 0 && widths.every((r) => Math.abs(r - 1) < 1e-3), `source strokes are not at their own width: ${widths}`);
  await shoot('5a-cut-mode');
  const at = await evaluate(`(() => {
    const path = document.querySelector('#drawing .piece.line');
    const p = path.getPointAtLength(path.getTotalLength() * 0.3).matrixTransform(path.getScreenCTM());
    return { x: p.x, y: p.y };
  })()`);
  await mouse('mousePressed', at.x, at.y);
  await mouse('mouseReleased', at.x, at.y);
  await until('the cut', `${idle} && document.querySelectorAll('#drawing .piece').length === ${pieces + 1}`);
  await shoot('5-cut');
  await click('undo');
  expect(await count('#drawing .piece') === pieces, 'undo did not restore the pieces');

  // The wheel zooms about the pointer, and cuts land where clicked.
  const box = () => evaluate("(({ x, y, width }) => ({ x, y, width }))(document.getElementById('drawing').viewBox.baseVal)");
  const under = (p) => evaluate(`(() => {
    const m = document.getElementById('drawing').getScreenCTM().inverse();
    const q = new DOMPoint(${p.x}, ${p.y}).matrixTransform(m);
    return { x: q.x, y: q.y };
  })()`);
  const wheel = (p, deltaY) => cdp.send('Input.dispatchMouseEvent', { type: 'mouseWheel', x: p.x, y: p.y, deltaX: 0, deltaY });
  const full = await box();
  const target = await under(at);
  for (let i = 0; i < 4; i++) await wheel(at, -300);
  await until('the zoom', `document.getElementById('drawing').viewBox.baseVal.width < ${full.width / 8}`);
  const near = await under(at);
  // Wheel events carry whole pixels, up to 0.3 mm before zooming.
  expect(Math.hypot(near.x - target.x, near.y - target.y) < 0.3, `zoom moved the point under the pointer: ${JSON.stringify([target, near])}`);
  const mark = await evaluate("document.querySelector('#drawing .cutmark').getBoundingClientRect().width");
  expect(mark < 30, `cut marks grew to ${mark} px`);
  await shoot('5b-zoomed');
  await mouse('mousePressed', at.x, at.y);
  await mouse('mouseReleased', at.x, at.y);
  await until('the zoomed cut', `${idle} && document.querySelectorAll('#drawing .piece').length === ${pieces + 1}`);
  expect((await box()).width < full.width / 8, 'cutting reset the zoom');
  await click('undo');
  // Middle-drag pans without cutting.
  const unpanned = await box();
  const middle = (type, x) => cdp.send('Input.dispatchMouseEvent', { type, x, y: at.y, button: 'middle', buttons: type === 'mouseReleased' ? 0 : 4, clickCount: 1 });
  await middle('mousePressed', at.x);
  await middle('mouseMoved', at.x - 60);
  await middle('mouseReleased', at.x - 60);
  await until('the pan', `document.getElementById('drawing').viewBox.baseVal.x > ${unpanned.x}`);
  expect(await count('#drawing .piece') === pieces, 'panning cut the drawing');
  for (let i = 0; i < 8; i++) await wheel(at, 300);
  await until('zooming out', `Math.abs(document.getElementById('drawing').viewBox.baseVal.width - ${full.width}) < 1e-3`);
  expect(Math.abs((await box()).x - full.x) < 1e-3, 'zooming out did not recentre');

  // Cut points drag along their line; a click removes them.
  const settled = () => until('the update', idle);
  const middleOf = (selector) => evaluate(`(() => {
    const r = document.querySelector('${selector}').getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2, left: r.left, right: r.right };
  })()`);
  const press = async (p) => { await mouse('mousePressed', p.x, p.y); await mouse('mouseReleased', p.x, p.y); await settled(); };
  const dragTo = async (from, to) => {
    await mouse('mousePressed', from.x, from.y);
    await mouse('mouseMoved', (from.x + to.x) / 2, (from.y + to.y) / 2);
    await mouse('mouseMoved', to.x, to.y);
    await mouse('mouseReleased', to.x, to.y);
    await settled();
  };
  // The topmost mark sits where its line runs level.
  await evaluate(`[...document.querySelectorAll('#drawing .cutmark')]
    .sort((a, b) => b.getAttribute('cy') - a.getAttribute('cy'))[0].id = 'top'`);
  const cutMarks = await count('#drawing .cutmark');
  const from = await middleOf('#top');
  const index = await evaluate("document.getElementById('top').dataset.cut");
  await dragTo(from, { x: from.x + 30, y: from.y });
  const moved = await middleOf(`#drawing .cutmark[data-cut="${index}"]`);
  expect(Math.abs(moved.x - from.x - 30) < 3 && Math.abs(moved.y - from.y) < 8, `cut point went from ${JSON.stringify(from)} to ${JSON.stringify(moved)}`);
  expect(await count('#drawing .cutmark') === cutMarks && await count('#drawing .piece') === pieces, 'dragging a cut point changed the cuts');
  await press(moved);
  expect(await count('#drawing .cutmark') === cutMarks - 1, 'clicking a cut point did not remove it');
  await click('undo');
  await click('undo');

  // Dragging across a stroke cuts it where crossed.
  const crossing = await evaluate(`(() => {
    const path = document.querySelector('#drawing .piece.line');
    const l = path.getTotalLength(), m = path.getScreenCTM();
    const at = (f) => path.getPointAtLength(l * f).matrixTransform(m);
    const a = at(0.29), b = at(0.31), p = at(0.3);
    const k = 20 / Math.hypot(b.x - a.x, b.y - a.y);
    const off = { x: -(b.y - a.y) * k, y: (b.x - a.x) * k };
    return [{ x: p.x + off.x, y: p.y + off.y }, { x: p.x - off.x, y: p.y - off.y }];
  })()`);
  await dragTo(...crossing);
  expect(await count('#drawing .cutmark') === cutMarks + 1 && await count('#drawing .piece') === pieces + 1, 'dragging across a stroke did not cut it');
  expect(await count('#drawing .handle') === 0, 'cutting a stroke left a cut line');
  await click('undo');

  // A line cut across a filled shape has a handle at each end.
  const eye = await middleOf('#drawing .piece.area');
  await dragTo({ x: eye.left - 15, y: eye.y }, { x: eye.right + 15, y: eye.y });
  expect(await count('#drawing .handle') === 2 && await count('#drawing .piece') === pieces + 1, 'the shape was not cut');
  const end = await middleOf('#drawing .handle[data-end="b"]');
  await dragTo(end, { x: end.x, y: end.y + 8 });
  const aimed = await middleOf('#drawing .handle[data-end="b"]');
  expect(Math.abs(aimed.y - end.y - 8) < 1.5 && Math.abs(aimed.x - end.x) < 1.5, `handle went to ${JSON.stringify(aimed)}`);
  expect(await count('#drawing .piece') === pieces + 1, 're-aiming the cut lost it');
  await shoot('5c-handles');
  // Dragged clear of every shape, the cut stays as it was.
  await dragTo(aimed, { x: eye.left - 30, y: eye.y });
  const kept = await middleOf('#drawing .handle[data-end="b"]');
  expect(Math.abs(kept.x - aimed.x) < 0.5 && (await text('status')).includes('does not cross'), `status: ${await text('status')}`);
  await press(aimed);
  expect(await count('#drawing .handle') === 2, 'clicking a handle removed the cut');
  const other = await middleOf('#drawing .handle[data-end="a"]');
  // A few pixels off the line is close enough.
  await press({ x: (other.x + aimed.x) / 2, y: (other.y + aimed.y) / 2 + 4 });
  expect(await count('#drawing .handle') === 0 && await count('#drawing .piece') === pieces, 'clicking the line did not remove the cut');
  for (let i = 0; i < 3; i++) await click('undo');
  expect(await count('#drawing .handle') === 0 && await count('#drawing .piece') === pieces, 'undo did not restore the drawing');

  // Select two pieces and merge them.
  await evaluate("document.querySelector('input[value=select]').click()");

  // Shift-drag selects by box: left to right what it encloses, right to left
  // what it touches.
  const screen = (selector) => evaluate(`[...document.querySelectorAll('${selector}')].map((p) => {
    const r = p.getBoundingClientRect();
    return { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
  })`);
  const shiftDrag = async (a, b, name) => {
    const send = (type, p) => cdp.send('Input.dispatchMouseEvent',
      { type, x: p.x, y: p.y, button: 'left', buttons: type === 'mouseReleased' ? 0 : 1, clickCount: 1, modifiers: 8 });
    await send('mousePressed', a);
    await send('mouseMoved', b);
    if (name) await shoot(name);
    await send('mouseReleased', b);
  };
  const clear = () => evaluate("document.getElementById('drawing').dispatchEvent(new PointerEvent('pointerdown', { button: 0, bubbles: true }))");
  const all = await screen('#drawing .piece');
  const art = {
    left: Math.min(...all.map((r) => r.left)) - 8, right: Math.max(...all.map((r) => r.right)) + 8,
    top: Math.min(...all.map((r) => r.top)) - 8, bottom: Math.max(...all.map((r) => r.bottom)) + 8,
  };
  const topLeft = { x: art.left, y: art.top }, bottomRight = { x: art.right, y: art.bottom };
  for (const [a, b] of [[topLeft, bottomRight], [bottomRight, topLeft]]) {
    await shiftDrag(a, b);
    expect(await count('#drawing .piece.selected') === pieces, 'a box around the art did not select all of it');
    await clear();
    expect(await count('#drawing .piece.selected') === 0, 'clicking empty space did not clear the selection');
  }
  // The left half of the art encloses some pieces and touches more.
  const half = { x: (art.left + art.right) / 2, y: art.bottom };
  await shiftDrag(topLeft, half, '5d-enclose');
  const enclosed = await count('#drawing .piece.selected');
  await clear();
  await shiftDrag(half, topLeft, '5e-touch');
  const touched = await count('#drawing .piece.selected');
  expect(enclosed > 0 && enclosed < touched && touched < pieces, `half box: ${enclosed} enclosed, ${touched} touched of ${pieces}`);
  await clear();
  // A small box inside one cutout touches it without enclosing anything.
  const inside = await evaluate(`(() => {
    const path = document.querySelector('#drawing .piece');
    const r = path.getBoundingClientRect();
    for (let y = r.top; y < r.bottom; y += 2) {
      for (let x = r.left; x < r.right; x += 2) {
        if ([[0, 0], [7, 0], [0, 7], [7, 7]].every(([dx, dy]) => document.elementFromPoint(x + dx, y + dy) === path)) return { x, y };
      }
    }
  })()`);
  expect(inside, 'no room for a box inside a cutout');
  const corner = { x: inside.x + 6, y: inside.y + 6 };
  await shiftDrag(inside, corner);
  expect(await count('#drawing .piece.selected') === 0, 'a box inside a cutout enclosed it');
  await shiftDrag(corner, inside);
  expect(await count('#drawing .piece.selected') >= 1, 'a box inside a cutout did not touch it');
  // Shift-click toggles one piece, keeping the rest of the selection.
  const held = await count('#drawing .piece.selected');
  await shiftDrag(inside, inside);
  expect(await count('#drawing .piece.selected') === held - 1, 'Shift-click did not toggle the piece');
  await clear();
  // The wheel zooms here too, and a box lands where drawn.
  // Zoom about the smallest piece, so that it stays in view.
  const size = (r) => (r.right - r.left) * (r.bottom - r.top);
  const small = all.reduce((best, r, i) => (size(r) < size(all[best]) ? i : best), 0);
  const middleOfSmall = { x: (all[small].left + all[small].right) / 2, y: (all[small].top + all[small].bottom) / 2 };
  await wheel(middleOfSmall, -300);
  await until('the zoom in select mode', `document.getElementById('drawing').viewBox.baseVal.width < ${full.width * 0.7}`);
  const near2 = (await screen('#drawing .piece'))[small];
  expect(near2.right - near2.left > (all[small].right - all[small].left) * 1.5, 'the piece did not grow');
  await shiftDrag({ x: near2.left - 3, y: near2.top - 3 }, { x: near2.right + 3, y: near2.bottom + 3 });
  expect(await evaluate(`document.querySelectorAll('#drawing .piece')[${small}].classList.contains('selected')`), 'a box in the zoomed view missed the piece');
  expect((await box()).width < full.width * 0.7, 'selecting reset the zoom');
  await clear();
  await wheel(middleOfSmall, 900);
  await until('zooming out in select mode', `Math.abs(document.getElementById('drawing').viewBox.baseVal.width - ${full.width}) < 1e-3`);

  const numbers = await count('#segments li');
  await evaluate("document.querySelectorAll('#segments li')[0].dispatchEvent(new MouseEvent('click', { bubbles: true }))");
  await evaluate("document.querySelectorAll('#segments li')[1].dispatchEvent(new MouseEvent('click', { bubbles: true, shiftKey: true }))");
  await click('merge');
  expect(await count('#segments li') === numbers - 1, 'merge did not reduce the numbers');
  await click('undo');

  // Suppressed pieces stay in the drawing but get no number and no cutout.
  await evaluate("document.querySelectorAll('#segments li')[0].dispatchEvent(new MouseEvent('click', { bubbles: true }))");
  const chosen = await count('#drawing .piece.selected');
  await click('suppress');
  expect(chosen > 0 && await count('#drawing .piece.suppressed') === chosen, 'the selection was not suppressed');
  expect(await count('#segments li') === numbers - 1 && await count('#drawing .piece') === pieces, 'suppression left the wrong numbers or pieces');
  await click('layout');
  expect((await text('status')).includes(`${chosen} suppressed`), `status: ${await text('status')}`);
  await evaluate("document.getElementById('hideDisc').click()");
  expect(await count('#disc .source') === pieces - chosen, 'the disc view still draws suppressed art');
  await evaluate("document.getElementById('hideDisc').click()");
  await shoot('6-suppressed');
  // A suppressed part follows the cut at its end, shrinking and growing again.
  await evaluate("document.querySelector('input[value=cut]').click()");
  const [head, inward, length] = await evaluate(`(() => {
    const p = document.querySelector('#drawing .piece.suppressed');
    const l = p.getTotalLength(), m = p.getScreenCTM();
    return [0, 0.75].map((f) => { const q = p.getPointAtLength(l * f).matrixTransform(m); return { x: q.x, y: q.y }; }).concat(l);
  })()`);
  for (const [from, to, want] of [[head, inward, length / 4], [inward, head, length]]) {
    await dragTo(from, to);
    expect(await count('#drawing .piece.suppressed') === 1, 'moving a cut restored the suppressed part');
    const now = await evaluate("document.querySelector('#drawing .piece.suppressed').getTotalLength()");
    expect(Math.abs(now - want) < length * 0.05, `suppressed part is ${now} mm long, want ${want}`);
  }
  await evaluate("document.querySelector('input[value=select]').click()");
  await click('restore');
  expect(await count('#drawing .piece.suppressed') === 0 && await count('#segments li') === numbers, 'restore did not bring the pieces back');
  await cdp.send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Delete', code: 'Delete', windowsVirtualKeyCode: 46 });
  await until('the Delete key', `${idle} && document.querySelectorAll('#drawing .piece.suppressed').length === ${chosen}`);
  for (let i = 0; i < 6; i++) await click('undo');
  expect(await count('#drawing .piece.suppressed') === 0 && await count('#segments li') === numbers, 'undo did not restore the drawing');

  // An invalid parameter is reported against its field.
  const set = async (id, value) => {
    await evaluate(`(() => { const i = document.getElementById('${id}'); i.value = '${value}'; i.dispatchEvent(new Event('change')); })()`);
    await until(id, idle);
  };
  await set('p-thickness', '1.1');
  expect(await count('.param.invalid') === 1, 'invalid field was not marked');
  await set('p-thickness', '1');
  expect(await count('.param.invalid') === 0, 'invalid mark was not cleared');

  await click('layout');
  // Layout numbers the segments around the disc, so the list cannot be reordered.
  const numbered = await text('status');
  expect(await count('#segments li[draggable=true]') === 0 && await count('#segments button:enabled') === 0, 'the list can still be reordered');
  const angles = await evaluate("[...document.querySelectorAll('#segments input[type=number]')].map((i) => +i.value)");
  expect(angles.every((a, i) => i === 0 || a >= angles[i - 1]), `not numbered around the rim: ${angles}; status: ${numbered}`);
  await shoot('6-numbered');

  // Clearing leaves one number per shape; closed loops then need manual cuts.
  await click('clearSplits');
  const shapes = (svg.match(/<circle /g).length) + [...svg.matchAll(/ d="([^"]*)"/g)]
    .reduce((n, [, d]) => n + d.match(/[Mm]/g).length, 0);
  expect(await count('#drawing .piece') === shapes, `cleared: ${await count('#drawing .piece')} pieces, want ${shapes}`);
  expect(await count('#segments li') === shapes, 'cleared: each shape should have its own number');
  expect(await count('#drawing .cutmark') === 0, 'cleared: cuts remain');
  expect(await count('#issues li.error') > 0, 'cleared: the uncut outline should be reported as an island');
  await shoot('7-cleared');
  await click('undo');
  expect(await count('#drawing .cutmark') > 0, 'undo did not restore the cuts');

  // Direction arrows are a checkbox; they add to the rim marks after layout.
  await click('layout');
  const marks = () => evaluate("[...document.querySelectorAll('#disc .raised')].reduce((n, p) => n + p.getAttribute('d').split('M').length - 1, 0)");
  const plain = await marks();
  await evaluate("document.getElementById('p-directionArrows').click()");
  await until('the arrows setting', `${idle} && document.getElementById('p-directionArrows').checked`);
  await click('layout');
  expect((await text('status')).includes('laid out'), `layout with arrows: ${await text('status')}`);
  expect(await marks() >= plain + await count('#segments li'), `no arrows drawn: ${await marks()} marks, ${plain} without`);
  await shoot('9-arrows');

  // Dragging in Move mode moves the artwork while the disc holds still.
  await evaluate("document.querySelector('input[value=move]').click()");
  const boxes = () => evaluate(`['#drawing .outline', '#drawing .guide', '#drawing .art'].map((s) => {
    const r = document.querySelector(s).getBoundingClientRect();
    return [Math.round(r.x), Math.round(r.y)];
  })`);
  const centre = await evaluate(`(() => {
    const r = document.getElementById('drawing').getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 };
  })()`);
  const before = await boxes();
  await mouse('mousePressed', centre.x, centre.y);
  await mouse('mouseMoved', centre.x + 40, centre.y + 25);
  const during = await boxes();
  await shoot('8-dragging');
  expect(`${during.slice(0, 2)}` === `${before.slice(0, 2)}`, `disc moved while dragging: ${before} -> ${during}`);
  const shift = [during[2][0] - before[2][0], during[2][1] - before[2][1]];
  expect(Math.abs(shift[0] - 40) <= 2 && Math.abs(shift[1] - 25) <= 2, `artwork moved by ${shift}, want 40,25`);
  await mouse('mouseReleased', centre.x + 40, centre.y + 25);
  await until('the move', idle);
  const after = await boxes();
  expect(Math.abs(after[2][0] - during[2][0]) <= 2 && Math.abs(after[2][1] - during[2][1]) <= 2, `artwork jumped on release: ${during[2]} -> ${after[2]}`);

  expect(cdp.errors.length === 0, `script errors:\n${cdp.errors.join('\n')}`);
  cdp.close();
  console.log('UI smoke test passed');
}

try {
  await main();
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
