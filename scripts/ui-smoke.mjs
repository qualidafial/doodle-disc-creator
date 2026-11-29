#!/usr/bin/env node
// Drives the browser UI in headless Chromium and fails on script errors.
//
//   scripts/ui-smoke.mjs [screenshot-dir]
//
// Needs Go, Node 22+ and Chromium (override with CHROMIUM=/path/to/browser).
import { drive } from './browser.mjs';

async function main({ cdp, evaluate, until, idle, text, count, click, expect, shoot, mouse, importSvg }) {
  // choose picks a file in a file input.
  const choose = (id, content, name) => evaluate(`(() => {
    const input = document.getElementById('${id}');
    const data = new DataTransfer();
    data.items.add(new File([${JSON.stringify(content)}], '${name}'));
    input.files = data.files;
    input.dispatchEvent(new Event('change'));
  })()`);
  const svg = await importSvg('face.svg');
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
  // The number stepped to is selected, in the list and the drawing.
  const stepSelects = await evaluate(`(() => {
    const rows = [...document.querySelectorAll('#segments li')].flatMap((li, i) => (li.classList.contains('selected') ? [i + 1] : []));
    const drawn = [...document.querySelectorAll('#drawing .piece.selected')].map((p) => p.textContent);
    return rows.join() === '2' && drawn.length > 0 && drawn.every((t) => t === 'Number 2');
  })()`);
  expect(stepSelects, 'stepping did not select the number');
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
  const shownAngles = () => evaluate("[...document.querySelectorAll('#segments input[type=number]')].map((i) => i.value)");
  // Whether every rotation now listed was listed before, no more than lost of
  // them having gone.
  const keptAngles = async (before, lost = 0) => {
    const now = await shownAngles();
    return now.length >= before.length - lost && now.every((a) => a !== '' && before.includes(a));
  };
  const laidAt = await shownAngles();
  expect(laidAt.every((a) => a !== ''), `no layout before moving a cut: ${laidAt}`);
  await dragTo(from, { x: from.x + 30, y: from.y });
  expect(`${await shownAngles()}` === `${laidAt}`, `dragging a cut point changed the rotations: ${laidAt} -> ${await shownAngles()}`);
  const moved = await middleOf(`#drawing .cutmark[data-cut="${index}"]`);
  expect(Math.abs(moved.x - from.x - 30) < 3 && Math.abs(moved.y - from.y) < 8, `cut point went from ${JSON.stringify(from)} to ${JSON.stringify(moved)}`);
  expect(await count('#drawing .cutmark') === cutMarks && await count('#drawing .piece') === pieces, 'dragging a cut point changed the cuts');
  await press(moved);
  expect(await count('#drawing .cutmark') === cutMarks - 1, 'clicking a cut point did not remove it');
  expect(await keptAngles(laidAt, 1), `removing a cut point changed the rotations: ${laidAt} -> ${await shownAngles()}`);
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
  const filledAt = await shownAngles();
  await dragTo(end, { x: end.x, y: end.y + 8 });
  expect(`${await shownAngles()}` === `${filledAt}`, `re-aiming a cut changed the rotations: ${filledAt} -> ${await shownAngles()}`);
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
  expect(await keptAngles(filledAt, 1), `removing a cut line changed the rotations: ${filledAt} -> ${await shownAngles()}`);
  for (let i = 0; i < 3; i++) await click('undo');
  expect(await count('#drawing .handle') === 0 && await count('#drawing .piece') === pieces, 'undo did not restore the drawing');

  await evaluate("document.querySelector('input[value=select]').click()");

  // Merging and separating numbers keeps the rotations.
  const ungrouped = await shownAngles();
  await evaluate(`[0, 1].forEach((i) => document.querySelectorAll('#segments li')[i]
    .dispatchEvent(new MouseEvent('click', { bubbles: true, shiftKey: i > 0 })))`);
  await click('merge');
  const merged = await shownAngles();
  expect(`${merged}` === `${ungrouped.filter((_, i) => i !== 1)}`, `merging changed the rotations: ${ungrouped} -> ${merged}`);
  await evaluate("document.querySelector('#segments li').click()");
  await click('separate');
  const parted = await shownAngles();
  // The parts of the first number follow it, all at its rotation.
  const parts = parted.length - merged.length + 1;
  expect(parts > 1 && `${parted}` === `${[...Array(parts).fill(merged[0]), ...merged.slice(1)]}`,
    `separating changed the rotations: ${merged} -> ${parted}`);
  await click('undo');
  await click('undo');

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

  // Shift-clicking a number adds it to the selection without selecting the
  // list's text.
  const textSelected = () => evaluate('String(getSelection())');
  for (const [row, modifiers] of [[1, 0], [3, 8]]) {
    const p = await middleOf(`#segments li:nth-child(${row}) .num`);
    await mouse('mousePressed', p.x, p.y, modifiers);
    // The click redraws the list, so stray selection shows only while held.
    const stray = await textSelected();
    await mouse('mouseReleased', p.x, p.y, modifiers);
    expect(stray === '', `clicking number ${row} selected text: ${JSON.stringify(stray)}`);
  }
  expect(await count('#segments li.selected') === 2, 'Shift-click did not add to the selection');
  // Text in the angle inputs can still be selected and typed over.
  const angle = "document.querySelector('#segments li:nth-child(2) input')";
  await evaluate(`${angle}.value = '123'`);
  const field = await middleOf('#segments li:nth-child(2) input');
  await dragTo({ x: field.left + 4, y: field.y }, { x: field.left + 44, y: field.y });
  expect(await textSelected() === '123', `dragging across an angle selected ${JSON.stringify(await textSelected())}`);
  await cdp.send('Input.dispatchKeyEvent', { type: 'char', text: '7' });
  await evaluate(`${angle}.blur()`);
  await settled();
  // The segment may be renumbered to another row.
  expect(await evaluate(`[...document.querySelectorAll('#segments li input[type=number]')].some((i) => i.value === '7')`), 'typing did not replace the angle');
  await click('undo');

  // In the user's own order, rows drag to reorder them, but not by their
  // controls.
  {
  await evaluate("document.getElementById('p-numbersInOrder').click()");
  await until('the draggable rows', `${idle} && document.querySelector('#segments li').draggable`);
  const rows = await count('#segments li');
  // The selection, which follows its pieces, tells the second row apart.
  const mark = () => evaluate("document.querySelectorAll('#segments li')[1].click()");
  await mark();
  const placeOfMarked = () => evaluate("[...document.querySelectorAll('#segments li')].findIndex((li) => li.classList.contains('selected')) + 1");
  // Intercepted drags are dropped by hand. The page counts them as they start.
  let carried;
  cdp.on('Input.dragIntercepted', ({ data }) => { carried = data; });
  await cdp.send('Input.setInterceptDrags', { enabled: true });
  await evaluate("window.dragStarts = 0; window.addEventListener('dragstart', () => dragStarts++, true)");
  // haul drags with the mouse, drops whatever that picks up, and reports
  // whether it picked up anything.
  const haul = async (from, to) => {
    carried = undefined;
    const earlier = await evaluate('dragStarts');
    await mouse('mousePressed', from.x, from.y);
    await mouse('mouseMoved', (from.x + to.x) / 2, (from.y + to.y) / 2);
    await mouse('mouseMoved', to.x, to.y);
    const started = await evaluate('dragStarts') > earlier;
    if (started) {
      for (let i = 0; i < 50 && !carried; i++) await new Promise((r) => setTimeout(r, 100));
      expect(carried, 'the drag was not intercepted');
      for (const type of ['dragEnter', 'dragOver', 'drop']) await cdp.send('Input.dispatchDragEvent', { type, x: to.x, y: to.y, data: carried });
    }
    await mouse('mouseReleased', to.x, to.y);
    await settled();
    return started;
  };
  const restored = async (what) => expect(await count('#segments li[draggable=true]') === rows, `${what}: a row is no longer draggable`);
  const elsewhere = await middleOf('#segments li:nth-child(4) .num');
  const outside = await middleOf('#drawing');
  for (const control of ['input[type=number]', 'button:nth-of-type(1)', 'button:nth-of-type(2)']) {
    for (const to of [elsewhere, outside]) {
      // Drop any selection, which would be dragged as text.
      await evaluate(`${angle}.blur(); ${angle}.value = '0'; ${angle}.value = '22'`);
      const started = await haul(await middleOf(`#segments li:nth-child(2) ${control}`), to);
      expect(!started && await placeOfMarked() === 2, `dragging from ${control} dragged the row`);
      await restored(`after dragging from ${control}`);
    }
  }
  // A press that outlives its row leaves the new rows draggable.
  const held = await middleOf('#segments li:nth-child(2) input');
  await mouse('mousePressed', held.x, held.y);
  await evaluate("document.querySelectorAll('#segments li')[3].click()");
  await mouse('mouseReleased', held.x, held.y);
  await restored('after the list was redrawn');
  await evaluate(`${angle}.blur(); ${angle}.value = '123'`);
  const text2 = await middleOf('#segments li:nth-child(2) input');
  const across = [{ x: text2.left + 4, y: text2.y }, { x: text2.left + 44, y: text2.y }];
  expect(!await haul(...across) && await textSelected() === '123', `dragging across a draggable row's angle selected ${JSON.stringify(await textSelected())}`);
  await cdp.send('Input.dispatchKeyEvent', { type: 'char', text: '7' });
  await evaluate(`${angle}.blur()`);
  await settled();
  expect(await evaluate(`${angle}.value`) === '7', 'typing did not replace the angle of a draggable row');
  await click('undo');
  // Selected text can be dragged out, but is not taken for a row: read as one,
  // this would move the fourth.
  await evaluate(`${angle}.value = '3.000000'`);
  await haul(...across);
  expect(await haul({ x: text2.left + 14, y: text2.y }, elsewhere), 'the selected text was not dragged');
  expect(await evaluate(`${angle}.value`) === '3.000000', 'dropping text on a row reordered the list');
  await restored('after dragging text');
  await evaluate(`${angle}.blur()`);
  await mark();
  // Anywhere else, a row drags.
  for (const part of ['.num', '.swatch']) {
    const started = await haul(await middleOf(`#segments li:nth-child(2) ${part}`), elsewhere);
    expect(started && await placeOfMarked() === 4, `dragging ${part} left the row at ${await placeOfMarked()}`);
    await restored(`after dragging ${part}`);
    await click('undo');
  }
  await cdp.send('Input.setInterceptDrags', { enabled: false });
  await click('undo');
  expect(await count('#segments li[draggable=true]') === 0, 'undo did not restore numbering around the disc');
  }

  // Select two pieces and merge them.
  const numbers = await count('#segments li');
  await evaluate("document.querySelectorAll('#segments li')[0].dispatchEvent(new MouseEvent('click', { bubbles: true }))");
  await evaluate("document.querySelectorAll('#segments li')[1].dispatchEvent(new MouseEvent('click', { bubbles: true, shiftKey: true }))");
  await click('merge');
  expect(await count('#segments li') === numbers - 1, 'merge did not reduce the numbers');
  await click('undo');

  // Suppressed pieces stay in the drawing but get no number and no cutout. The
  // number taken holds the second piece, an arc of the face's outline, which
  // starts at a cut away from where the outline begins, so that moving it
  // keeps the order of the pieces.
  await evaluate(`(() => {
    const number = document.querySelector('#drawing .piece[data-piece="1"] title').textContent.split(' ')[1];
    document.querySelectorAll('#segments li')[number - 1].dispatchEvent(new MouseEvent('click', { bubbles: true }));
  })()`);
  const chosen = await count('#drawing .piece.selected');
  await click('suppress');
  expect(chosen > 0 && await count('#drawing .piece.suppressed') === chosen, 'the selection was not suppressed');
  const shownRows = () => count('#segments li:not(.suppressed)');
  expect(await shownRows() === numbers - 1 && await count('#segments li.suppressed') === 1 && await count('#drawing .piece') === pieces, 'suppression left the wrong numbers or pieces');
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

  // The eye beside a number suppresses it, and brings it back in the same place.
  const toggleEye = async (row) => {
    await evaluate(`document.querySelector('#segments li:nth-child(${row}) .eye').click()`);
    await until('the eye', idle);
  };
  const rows = () => evaluate(`[...document.querySelectorAll('#segments li')].map((li) => li.className.includes('suppressed') ? 'x' : li.querySelector('.num').textContent).join()`);
  await toggleEye(2);
  expect((await rows()).startsWith('1,x,2') && await count('#drawing .piece.suppressed') > 0, `the eye did not suppress: ${await rows()}`);
  await toggleEye(2);
  expect(await count('#segments li.suppressed, #drawing .piece.suppressed') === 0 && await shownRows() === numbers, `the eye did not restore: ${await rows()}`);
  for (let i = 0; i < 2; i++) await click('undo');

  // A layout survives it: the others stay as they are, and the number returns to
  // where it was.
  await click('layout');
  const rowAngles = () => evaluate("[...document.querySelectorAll('#segments input[type=number]')].map((i) => i.value)");
  const laidOut = await rowAngles();
  await toggleEye(2);
  const others = laidOut.filter((_, i) => i !== 1);
  expect((await rowAngles()).join() === others.join() && await count('#disc .raised') === others.length,
    `suppression changed the layout: ${laidOut} then ${await rowAngles()}`);
  await toggleEye(2);
  expect((await rowAngles()).join() === laidOut.join() && await count('#disc .raised') === laidOut.length,
    `restoring changed the layout: ${laidOut} then ${await rowAngles()}`);
  for (let i = 0; i < 3; i++) await click('undo');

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
  expect(await count('#segments li[draggable=true]') === 0 && await count('#segments button:not(.eye):enabled') === 0, 'the list can still be reordered');
  const angles = await evaluate("[...document.querySelectorAll('#segments input[type=number]')].map((i) => +i.value)");
  expect(angles.every((a, i) => i === 0 || a >= angles[i - 1]), `not numbered around the rim: ${angles}; status: ${numbered}`);
  await shoot('6-numbered');

  // Rim marks drag with the mouse, turning one segment. Watch what
  // is asked.
  await evaluate(`(() => {
    const real = window.fetch;
    window.asked = [];
    window.fetch = async (url, options) => {
      window.asked.push(url);
      const res = await real(url, options);
      if (url.startsWith('/api/clearance')) window.clearance = (await res.clone().json()).clear;
      return res;
    };
  })()`);
  const rotations = () => evaluate(`[...document.querySelectorAll('#segments li')].map((li) => ({
    angle: +li.querySelector('input[type=number]').value,
  }))`);
  // The number turned closest to a rotation.
  const nearest = (all, angle) => all.reduce((best, r, i) => (angleApart(r.angle, angle) < angleApart(all[best].angle, angle) ? i : best), 0);
  const disabled = (id) => evaluate(`document.getElementById('${id}').disabled`);
  // The segment the disc view is on, and the selection, by their pieces; and
  // the numbers the list highlights.
  const state = () => evaluate(`(() => {
    const pieces = [...document.querySelectorAll('#drawing .piece')];
    const ids = (wanted) => pieces.filter(wanted).map((p) => +p.dataset.piece).sort((a, b) => a - b).join();
    const listed = [...document.querySelectorAll('#segments li')].flatMap((li, i) => (li.classList.contains('selected') ? ['Number ' + (i + 1)] : []));
    // Zero while the disc view shows no layout.
    const step = parseInt(document.getElementById('step').textContent, 10) || 0;
    return {
      step,
      selected: ids((p) => p.classList.contains('selected')),
      listed: ids((p) => listed.includes(p.textContent)),
      shown: ids((p) => p.textContent === 'Number ' + step),
      numbers: listed.join(),
    };
  })()`);
  const pick = (i, shiftKey = false) => evaluate(`document.querySelectorAll('#segments li')[${i}].dispatchEvent(new MouseEvent('click', { bubbles: true, shiftKey: ${shiftKey} }))`);
  const angleApart = (a, b) => Math.abs((((a - b) % 360) + 540) % 360 - 180);
  // Where the tick of segment i is on screen, or would be at a rotation of
  // angle, however the preview disc is turned. The marker is at 12 o'clock.
  const tickAt = (i, angle = null) => evaluate(`(() => {
    const grip = document.querySelector('#disc .grip[data-grip="${i}"]');
    const r = document.getElementById('disc').viewBox.baseVal.width / 2 / 1.04 - 1;
    const angle = ${angle};
    let m = grip.getScreenCTM(), p = new DOMPoint(0, r);
    if (angle !== null) {
      m = grip.parentNode.getScreenCTM();
      const a = (90 - angle) * Math.PI / 180;
      p = new DOMPoint(r * Math.cos(a), r * Math.sin(a));
    }
    const q = p.matrixTransform(m);
    return { x: q.x, y: q.y };
  })()`);
  const gripUnder = (p) => evaluate(`(() => {
    const e = document.elementFromPoint(${p.x}, ${p.y});
    return [e.dataset.grip ?? null, getComputedStyle(e).cursor];
  })()`);
  // carry takes the rim mark of segment i to a rotation and waits to learn where
  // it is clear, still holding it.
  const carry = async (i, angle) => {
    const from = await tickAt(i);
    await evaluate('window.clearance = null');
    await mouse('mousePressed', from.x, from.y);
    const to = await tickAt(i, angle);
    await mouse('mouseMoved', to.x, to.y);
    await until('the clear angles', "window.clearance && !document.getElementById('status').textContent.includes('checking')");
    return to;
  };
  const release = async (p) => { await mouse('mouseReleased', p.x, p.y); await until('the drop', idle); };
  const escape = () => cdp.send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
  // The disc as drawn, but for the turn of the whole preview.
  const picture = () => evaluate(`JSON.stringify([...document.querySelectorAll('#disc path, #disc circle')]
    .filter((e) => !e.classList.contains('grip')).map((e) => [e.getAttribute('class'), e.getAttribute('d'), e.getAttribute('transform')]))
    + document.getElementById('segments').innerHTML`);

  {
  // Select two segments, which turns the preview disc to the second.
  await pick(1);
  await pick(3, true);
  await new Promise((r) => setTimeout(r, 500));
  const laid = await rotations();
  const view = await state();
  expect((await text('status')).includes('laid out') || await count('#disc .conflict') === 0, 'not a valid layout');
  expect(view.shown !== view.selected && await count('#disc .grip') === laid.length, `before dragging: ${JSON.stringify(view)}`);

  // Take a segment that is not on show to a clear place under another number.
  const onShow = view.step - 1;
  const rank = (i, angle) => laid.filter((s, j) => j !== i && s.angle < angle).length;
  let held, goal, there;
  for (let i = 0; i < laid.length && goal === undefined; i++) {
    if (i === onShow) continue;
    const grab = await tickAt(i);
    await cdp.send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: grab.x, y: grab.y });
    const [grip, cursor] = await gripUnder(grab);
    expect(grip === `${i}` && cursor === 'grab', `over tick ${i + 1}: grip ${grip}, cursor ${cursor}`);
    // The grip is generous: well to the side of the tick still takes hold.
    for (const side of [-1.8, 1.8]) {
      expect((await gripUnder(await tickAt(i, laid[i].angle + side)))[0] === `${i}`, `grip ${i + 1} is too narrow`);
    }
    const still = await picture();
    const nudge = await carry(i, laid[i].angle + 8);
    const clear = await evaluate('window.clearance');
    for (const run of clear.matchAll(/1{3,}/g)) {
      const angle = (run.index + Math.floor(run[0].length / 2)) * 360 / clear.length;
      if (rank(i, angle) !== i && angleApart(angle, laid[i].angle) > 15) {
        [held, goal] = [i, angle];
        break;
      }
    }
    if (goal === undefined) {
      await escape();
      await release(nudge);
      expect(await picture() === still, 'Escape did not cancel the drag');
    }
  }
  expect(goal !== undefined, 'no segment has a clear place under another number');
  there = await tickAt(held, goal);
  await mouse('mouseMoved', there.x, there.y);
  await evaluate('new Promise((r) => requestAnimationFrame(() => r()))');
  // The segment follows the pointer, and shows that it is clear there.
  const live = await evaluate(`(() => {
    const mark = document.querySelector('#disc .raised[data-segment="${held}"]');
    return {
      turn: -mark.getAttribute('transform').slice(7, -1), red: mark.classList.contains('red'),
      cursor: getComputedStyle(document.getElementById('disc')).cursor,
      arcs: document.querySelectorAll('#disc .redArc').length,
      // Cutouts are painted over the closed disc, never cut out of it by a mask,
      // which is too slow to redraw in Firefox.
      masks: document.querySelectorAll('#disc mask, #disc [mask]').length,
      openings: document.querySelectorAll('#disc .opening').length,
      onTop: [...document.querySelectorAll('#disc .opening')].at(-1)?.getAttribute('data-segment'),
    };
  })()`);
  expect(angleApart(live.turn, goal) < 1 &&!live.red && live.cursor === 'grabbing' && live.arcs > 0, `dragging to ${goal}: ${JSON.stringify(live)}`);
  expect(live.masks === 0 && live.openings === laid.length && live.onTop === `${held}`, `open disc: ${JSON.stringify(live)}`);
  // Angles are to the tenth of a degree.
  expect(/^Segment \d+ at \d+(\.\d)?°: clear$/.test(await text('status')), `status: ${await text('status')}`);
  expect(await evaluate("!window.asked.includes('/api/adjust')"), 'dropped before release');
  await shoot('6b-dragging-rim');
  let since = Date.now();
  await release(there);
  console.log(`rim drop took ${Date.now() - since} ms`);
  // It is turned there and renumbered; the view stays where it was.
  const turned = await rotations();
  const now = nearest(turned, goal);
  expect(now === rank(held, goal) && now !== held, `segment ${held + 1} became ${now + 1}, want ${rank(held, goal) + 1}`);
  expect(angleApart(turned[now].angle, goal) < 1, `dropped at ${JSON.stringify(turned[now])}, want ${goal}`);
  expect(turned.every((s, i) => i === 0 || s.angle >= turned[i - 1].angle), `not numbered around the rim: ${JSON.stringify(turned)}`);
  const others = (all, skip) => `${all.filter((_, i) => i !== skip).map((s) => s.angle)}`;
  expect(others(turned, now) === others(laid, held), `other rotations changed: ${others(laid, held)} -> ${others(turned, now)}`);
  const stayed = await state();
  expect(stayed.shown === view.shown && stayed.selected === view.selected && stayed.listed === view.selected,
    `view or selection moved: ${JSON.stringify([view, stayed])}`);
  expect((await text('status')).includes(`is now number ${now + 1}`), `status: ${await text('status')}`);
  expect(await count('#disc .conflict') === 0 && !await disabled('exportStl'), `a clear angle conflicts: ${await text('issues')}`);
  await shoot('6c-dropped');

  // Onto another segment's mark it goes all the same, with its conflicts shown.
  // Dragged while on show, the view stays with it.
  await pick(now);
  await new Promise((r) => setTimeout(r, 500));
  const onto = turned[(now + 3) % turned.length].angle;
  const over = await carry(now, onto);
  expect(await count('#disc .raised.red') === 1 && await evaluate("document.getElementById('status').classList.contains('error')"), `not marked red: ${await text('status')}`);
  await shoot('6d-red');
  since = Date.now();
  await release(over);
  const clash = await rotations();
  const at3 = (await state()).step - 1;
  expect(angleApart(clash[at3].angle, onto) < 1, `the view did not follow: ${JSON.stringify(clash[at3])}, want ${onto}`);
  const shownAt = await evaluate("+document.querySelector('#disc .raised').parentNode.getAttribute('transform').slice(7, -1)");
  expect(angleApart(shownAt, clash[at3].angle) < 0.1,`the disc shows ${shownAt}, want ${clash[at3].angle}`);
  expect(await count('#disc .conflict') > 0 && await count('#segments li.conflict') > 1 && await disabled('exportStl'), `no conflict shown: ${await text('issues')}`);
  expect(await count('#disc .redArc, #disc .opening') === 0, 'drag marks remain');
  await shoot('6e-conflict');
  // Dragged back, it is repaired.
  await release(await carry(at3, turned[now].angle));
  expect(await count('#disc .conflict, #segments li.conflict') === 0 && !await disabled('exportStl'), `not repaired: ${await text('issues')}`);

  // A click changes nothing, nor does a drag that ends where it began.
  const settledAt = await rotations();
  await evaluate('window.asked = []');
  await press(await tickAt(0));
  const home = await tickAt(1);
  await carry(1, settledAt[1].angle + 20);
  await mouse('mouseMoved', home.x, home.y);
  await release(home);
  expect(await evaluate("!window.asked.includes('/api/adjust')") && JSON.stringify(await rotations()) === JSON.stringify(settledAt), 'an idle drag turned a segment');
  // Undo reverses each drop.
  for (let i = 0; i < 3; i++) await click('undo');
  expect(JSON.stringify(await rotations()) === JSON.stringify(laid), `undo did not reverse the drags: ${JSON.stringify(await rotations())}`);

  // Arrow keys in an angle field turn the segment on the disc at once, and apply
  // the angle only when they stop; the field keeps the focus.
  const arrow = async (key, code) => {
    for (const type of ['keyDown', 'keyUp']) await cdp.send('Input.dispatchKeyEvent', { type, key, code: key, windowsVirtualKeyCode: code });
  };
  const focusAngle = (i) => evaluate(`document.querySelectorAll('#segments input[type=number]')[${i}].focus()`);
  const focused = () => evaluate("[...document.querySelectorAll('#segments input[type=number]')].indexOf(document.activeElement)");
  const turnOf = (i) => evaluate(`-document.querySelector('#disc .raised[data-segment="${i}"]').getAttribute('transform').slice(7, -1)`);
  const applied = () => until('the stepped angle', `${idle} && window.asked.includes('/api/adjust') && !document.getElementById('disc').classList.contains('turning')`);
  const before = laid[0].angle;
  await evaluate('window.asked = []');
  await focusAngle(0);
  for (let i = 0; i < 3; i++) await arrow('ArrowUp', 38);
  const want = Math.floor(before) + 3;
  expect(angleApart(await turnOf(0), want) < 0.01, `the disc shows ${await turnOf(0)}, want ${want}`);
  expect(await count('#disc .opening') === laid.length && await evaluate("!window.asked.includes('/api/adjust')"), 'steps were applied at once');
  await applied();
  const stepTo = nearest(await rotations(), want);
  expect(angleApart((await rotations())[stepTo].angle, want) < 0.01, `stepped to ${JSON.stringify(await rotations())}, want ${want}`);
  expect(await evaluate("window.asked.filter((u) => u === '/api/adjust').length") === 1, 'the steps were not applied together');
  expect(await focused() === stepTo, `the focus went to field ${await focused()}, want ${stepTo}`);
  // The focus follows its segment when that is renumbered.
  await evaluate('window.asked = []');
  const far = (want + 180) % 360;
  await evaluate(`(() => { const i = document.activeElement; i.value = '${far}'; i.dispatchEvent(new Event('input')); })()`);
  await applied();
  const moved = nearest(await rotations(), far);
  expect(moved !== stepTo && await focused() === moved, `renumbered ${stepTo} to ${moved}, the focus is on ${await focused()}`);
  // Escape, and stepping back, apply nothing.
  await evaluate('window.asked = []');
  const stood = JSON.stringify(await rotations());
  await arrow('ArrowDown', 40);
  await escape();
  expect(JSON.stringify(await rotations()) === stood && await count('#disc .opening') === 0 && await focused() === moved, 'Escape did not cancel the step');
  await arrow('ArrowUp', 38);
  await arrow('ArrowDown', 40);
  await new Promise((r) => setTimeout(r, 1000));
  expect(await evaluate("!window.asked.includes('/api/adjust')") && await count('#disc .opening') === 0, 'a step back was applied');
  // Leaving the field applies a step without waiting.
  await arrow('ArrowDown', 40);
  expect(await evaluate("document.activeElement.blur(), window.asked.includes('/api/adjust')"), 'leaving the field did not apply the step');
  await settled();
  for (let i = 0; i < 3; i++) await click('undo');
  expect(JSON.stringify(await rotations()) === JSON.stringify(laid), `undo did not reverse the steps: ${JSON.stringify(await rotations())}`);
  }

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
  const turns = () => evaluate("[...document.querySelectorAll('#segments input[type=number]')].map((i) => i.value).join()");
  const unarrowed = await turns();
  await evaluate("document.getElementById('p-directionArrows').click()");
  await until('the arrows setting', `${idle} && document.getElementById('p-directionArrows').checked`);
  // A setting applies to the layout as it stands.
  expect(await turns() === unarrowed && await marks() >= plain + await count('#segments li'), `arrows not applied to the layout: ${await text('status')}`);
  // One that the layout cannot satisfy shows its conflicts, rotations unmoved,
  // and putting it back leaves them unmoved still.
  const setting = async (id, value) => {
    await evaluate(`(() => { const i = document.getElementById('${id}'); i.value = '${value}'; i.dispatchEvent(new Event('change')); })()`);
    await until(id, idle);
  };
  const web = await evaluate("document.getElementById('p-minWeb').value");
  await setting('p-minWeb', 20);
  expect(await turns() === unarrowed && await count('#disc .conflict') > 0 && await evaluate("document.getElementById('exportStl').disabled"),
    `conflicts of a setting: ${await text('status')}`);
  await setting('p-minWeb', web);
  expect(await turns() === unarrowed && await count('#disc .raised') > 0, `after restoring a setting: ${await text('status')}`);
  await setting('seed', 7);
  expect(await turns() === unarrowed && await count('#disc .raised') > 0, 'changing the seed dropped the layout');
  await click('layout');
  expect((await text('status')).includes('laid out'), `layout with arrows: ${await text('status')}`);
  expect(await marks() >= plain + await count('#segments li'), `no arrows drawn: ${await marks()} marks, ${plain} without`);
  await shoot('9-arrows');

  // Dragging in Move mode moves the artwork while the disc holds still.
  const stoodAt = await turns();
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
  // Moved art loses its layout, which Undo brings back.
  expect(await count('#disc .raised') === 0, `a layout remains after the move: ${await text('status')}`);
  await click('undo');
  expect(await turns() === stoodAt, 'undo did not restore the layout');

  // The wheel resizes it, keeping the layout, and asks once the wheel rests.
  await evaluate('window.asked = []');
  const scale = () => evaluate("+document.querySelector('[data-t=scale]').value");
  const unscaled = await scale();
  for (let i = 0; i < 4; i++) {
    await cdp.send('Input.dispatchMouseEvent', { type: 'mouseWheel', ...centre, deltaX: 0, deltaY: 30 });
    await new Promise((r) => setTimeout(r, 200));
  }
  const preview = await evaluate("document.querySelector('#drawing .art').getAttribute('transform')");
  const factor = Math.exp(-120 * 0.0008);
  expect(Math.abs(+preview.slice(6, -1) - factor) < 1e-6, `resize preview: ${preview}`);
  expect(await evaluate('window.asked.length') === 0, 'asked while the wheel was turning');
  await until('the resize', `${idle} && window.asked.length > 0`);
  expect(`${await evaluate('window.asked')}` === '/api/adjust', `resize asked ${await evaluate('window.asked')}`);
  expect(Math.abs(await scale() - unscaled * factor) < 1e-3, `scale ${unscaled} -> ${await scale()}, want a factor of ${factor}`);
  expect(await turns() === stoodAt && await count('#disc .raised') > 0, `the resize lost the layout: ${await text('status')}`);
  await click('undo');
  expect(await scale() === unscaled && await turns() === stoodAt, 'undo did not reverse the resize');

  // A layout with conflicts is shown with them. Two of these strokes are so
  // close that they collide at equal rotations; there is room to spare.
  await evaluate("document.querySelector('input[value=select]').click()");
  await choose('importSvg', '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><g fill="none" stroke="black">'
    + '<path d="M40 20H60"/><path d="M40 21H60"/><path d="M40 80H60"/></g></svg>', 'lines.svg');
  await until('the second import', `${idle} && document.querySelectorAll('#segments li').length === 3`);
  expect(await count('#segments input[type=number]:enabled') === 0, 'angles can be typed without a layout');
  const type = async (i, degrees) => {
    await evaluate(`(() => {
      const input = document.querySelectorAll('#segments input[type=number]')[${i}];
      input.value = '${degrees}';
      input.dispatchEvent(new Event('change'));
    })()`);
    await settled();
  };
  const failing = async (what) => {
    expect(await count('#disc .conflict') > 0 && await count('#disc .conflictCut') === 2, `${what}: conflicts are not highlighted`);
    expect(await count('#disc .raised') === 3, `${what}: not every segment is placed`);
    expect(await count('#segments li.conflict') === 2, `${what}: the list does not mark the pair`);
    const issues = await evaluate("[...document.querySelectorAll('#issues li.error')].map((li) => li.textContent).join('; ')");
    expect(/cutouts \d and \d (overlap|are)/.test(issues), `${what}: issues: ${issues}`);
    expect(await disabled('exportStl') && await disabled('exportSvg'), `${what}: export is not blocked`);
    expect(!await disabled('next') && !await evaluate("document.getElementById('discNote').hidden"), `${what}: the disc view is off`);
  };
  const repaired = async (what) => {
    expect(await count('#disc .conflict, #disc .conflictCut, #segments li.conflict, #issues li.error') === 0, `${what}: conflicts remain: ${await text('issues')}`);
    expect(!await disabled('exportStl') && await evaluate("document.getElementById('discNote').hidden"), `${what}: still blocked`);
    expect((await text('status')).includes('laid out'), `${what}: ${await text('status')}`);
  };
  // Turn the third stroke out of the way and the close two to the same angle,
  // finding each by its piece, as turning renumbers.
  await click('layout');
  for (const [piece, degrees] of [[2, 100], [0, 0], [1, 0]]) {
    await type(await evaluate(`document.querySelector('#drawing .piece[data-piece="${piece}"] title').textContent.split(' ')[1] - 1`), degrees);
  }
  await failing('clashing angles');
  await evaluate("document.querySelector('#issues li.error').click()");
  expect(await count('#segments li.selected') === 2, 'clicking the issue did not select both segments');
  await shoot('10-failed');

  // Saved and reopened, the conflicts are still there.
  await evaluate(`(() => {
    const make = URL.createObjectURL.bind(URL);
    URL.createObjectURL = (blob) => { window.blob = blob; return make(blob); };
  })()`);
  const save = async () => {
    await evaluate("document.getElementById('save').click()");
    return evaluate('window.blob.text()');
  };
  const project = await save();
  await click('undo');
  await choose('openProject', project, 'lines.json');
  await until('the reopened project', `${idle} && document.querySelectorAll('#segments li.conflict').length === 2`);
  await failing('reopened layout');

  // Typing another angle repairs it by hand. Pick the middle of the widest gap
  // between the rotations at which the other two strokes would be in the way;
  // the third lies half a turn from the pair.
  const placed = await rotations();
  const pair = await evaluate("[...document.querySelectorAll('#segments li')].flatMap((li, i) => (li.classList.contains('conflict') ? [i] : []))");
  const [stay, go] = pair;
  const third = 3 - stay - go;
  const taken = [placed[stay].angle, (placed[third].angle + 180) % 360].sort((a, b) => a - b);
  const gaps = [[taken[1] - taken[0], taken[0]], [360 - taken[1] + taken[0], taken[1]]].sort((a, b) => b[0] - a[0]);
  const free = Math.round(gaps[0][1] + gaps[0][0] / 2) % 360;
  // Dragging it there repairs it too. The marks of the pair lie on each other,
  // and the one stepped to is on top.
  await pick(go);
  await new Promise((r) => setTimeout(r, 500));
  expect((await gripUnder(await tickAt(go)))[0] === `${go}`, 'the segment stepped to cannot be grabbed');
  const clearThere = await carry(go, free);
  expect((await text('status')).endsWith(': clear') && await count('#disc .redArc') > 0, `dragging out of a failed layout: ${await text('status')}`);
  await shoot('10b-repair-dragging');
  await release(clearThere);
  await repaired(`dragged to ${free}`);
  const dropped = await rotations();
  expect(angleApart(dropped[nearest(dropped, free)].angle, free) < 1, `not turned to ${free}`);
  await click('undo');
  await failing('the drag undone');
  await type(go, free);
  await repaired(`turned to ${free}`);
  await shoot('11-repaired');
  // Turning it back shows the conflict again at once.
  await type(nearest(await rotations(), free), placed[stay].angle);
  await failing('turned back');
  await shoot('12-turned-back');
  // Laying out starts afresh, whatever the angles.
  await click('layout');
  await repaired('laid out again');

  // A real drawing too large for the disc still shows every segment, with few
  // of them in conflict.
  await choose('importSvg', svg, 'face.svg');
  await until('the third import', `${idle} && document.querySelectorAll('#segments li').length > 3`);
  await click('layout');
  const overfull = await text('status');
  expect(overfull.includes('of the circle') && overfull.includes('closest placement'), `status: ${overfull}`);
  const total = await count('#segments li');
  const involved = await count('#segments li.conflict');
  expect(await count('#disc .raised') === total, 'not every segment is placed');
  expect(involved > 0 && involved < total && await count('#disc .conflict') > 0, `${involved} of ${total} segments in conflict`);
  expect(await evaluate("document.getElementById('status').classList.contains('error')"), 'the failure is not shown as an error');
  expect(await disabled('exportStl'), 'export is not blocked');
  await evaluate("document.querySelector('#issues li.error').click()");
  await new Promise((r) => setTimeout(r, 500));
  await shoot('13-overfull');
  // Saved and reopened, the failed layout is still there, and why it failed.
  const reason = overfull.split(' · ')[0];
  const oversize = await save();
  await click('undo');
  expect(await count('#disc .raised') === 0, 'undo did not remove the failed layout');
  await choose('openProject', oversize, 'face.json');
  await until('the reopened failure', `${idle} && document.querySelectorAll('#disc .raised').length === ${total}`);
  expect((await text('status')).startsWith(reason) && (await text('discNote')).toLowerCase().startsWith(reason), `reopened: ${await text('status')} / ${await text('discNote')}`);
  expect(await evaluate("document.getElementById('status').classList.contains('error')"), 'the saved failure is not shown as an error');

  // Whatever number it gets, a selected segment stays selected, in the drawing
  // and the list, and the disc view stays on the segment it shows.
  // follows runs an action and reports whether the selection was renumbered.
  const follows = async (what, action) => {
    const was = await state();
    await action();
    const is = await state();
    expect(was.selected !== '' && is.selected === was.selected, `${what}: selected pieces ${was.selected} became ${is.selected}`);
    expect(is.listed === is.selected, `${what}: the list highlights pieces ${is.listed}, selected are ${is.selected}`);
    // Before a layout the disc view shows nothing to compare.
    if (was.step) expect(is.shown === was.shown, `${what}: the disc view went from pieces ${was.shown} to ${is.shown}`);
    else expect(is.shown === is.selected, `${what}: the disc view shows ${is.shown}, selected are ${is.selected}`);
    return is.numbers !== was.numbers;
  };
  // Which numbers a layout moves depends on the drawing's split, so each is
  // tried in turn until one does. That layout is kept.
  const layoutRenumbers = async (what) => {
    for (let i = 0; i < await count('#segments li'); i++) {
      await pick(i);
      if (await follows(what, () => click('layout'))) return true;
      await click('undo');
    }
    return false;
  };
  await click('undo');
  expect(await layoutRenumbers('a failed layout'), 'a failed layout renumbered no selection');
  await click('autofit');
  expect(await layoutRenumbers('laying out'), 'laying out renumbered no selection');
  let renumbered = false;
  for (let i = 0; i < 6 && !renumbered; i++) renumbered = await follows('reroll', () => click('reroll'));
  expect(renumbered, 'rerolling never renumbered the selection');
  expect(await follows('undo', () => click('undo')), 'undo did not renumber the selection');
  // The disc view follows its own segment, apart from the rest of a selection.
  const first = (await state()).numbers.split(' ')[1] - 1;
  await pick((first + 2) % await count('#segments li'), true);
  const apart = await state();
  expect(apart.shown !== apart.selected, 'the disc view did not move off the selection');
  for (let i = 0; i < 3; i++) await follows('reroll, looking elsewhere', () => click('reroll'));
  // Back to the first of the two alone, whatever number it has now.
  const both = await state();
  await pick(both.numbers.match(/\d+/g).find((n) => +n !== both.step) - 1);
  // A typed angle renumbers the segment it is typed for, and its neighbours.
  const chosenAt = async () => (await state()).numbers.split(' ')[1] - 1;
  const turned = (await rotations())[await chosenAt()].angle;
  const at1 = await chosenAt();
  expect(await follows('typing its angle', () => type(at1, Math.round(turned + 180) % 360)), 'typing an angle did not renumber the selection');
  const at2 = await chosenAt();
  const [earlier, later] = at2 > 0 ? [0, 359] : [(await rotations()).length - 1, 0];
  expect(await follows('typing another angle', () => type(earlier, later)), 'typing another angle did not renumber the selection');

  // A disc held too weakly marks the segments beside the weak part.
  const ring = Array.from({ length: 358 }, (_, k) => {
    const a = ((k + 1.5) * Math.PI) / 180;
    return `${k ? 'L' : 'M'}${(50 + 30 * Math.cos(a)).toFixed(3)} ${(50 + 30 * Math.sin(a)).toFixed(3)}`;
  }).join('');
  await choose('importSvg', `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><path fill="none" stroke="black" stroke-width="0.2" d="${ring}"/></svg>`, 'ring.svg');
  await until('the ring', `${idle} && !document.querySelector('#disc .raised')`);
  await click('clearSplits');
  expect(await count('#segments li') === 1, 'the ring is not one segment');
  await click('layout');
  expect((await text('status')).includes('held by less than the minimum web, beside cutout 1'), `status: ${await text('status')}`);
  expect(await count('#segments li.conflict') === 1 && await count('#disc .conflict') === 1, 'the weak part is not marked');
  await shoot('14-weak');

  // Art sized into the rim band lays out, clear of the rim marks.
  await evaluate("document.querySelector('input[value=select]').click()");
  await choose('importSvg', '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><g fill="none" stroke="black">'
    + '<path d="M20 40V60"/><path d="M23 40V60"/><path d="M80 40V60"/></g></svg>', 'sides.svg');
  await until('the side lines', `${idle} && document.querySelectorAll('#segments li').length === 3`);
  expect(await count('#drawing .guide.limit') === 1 && await count('#demand line.bound') === 2, 'the rim band is not marked');
  expect(await count('#demand rect.marks') === 0, 'rim marks charted for inner art');
  const transform = (name) => evaluate(`+document.querySelector('[data-t=${name}]').value`);
  const setTransform = async (name, value) => {
    await evaluate(`(() => {
      const input = document.querySelector('[data-t=${name}]');
      input.value = '${value}';
      input.dispatchEvent(new Event('change'));
    })()`);
    await settled();
  };
  // Enlarge about the disc centre.
  const was = { scale: await transform('scale'), dx: await transform('dx'), dy: await transform('dy') };
  for (const [name, v] of Object.entries(was)) await setTransform(name, v * 1.1);
  expect(await count('#issues li.error') === 0 && await count('#demand rect.marks') > 0, `issues: ${await text('issues')}`);
  await click('layout');
  expect((await text('status')).includes('laid out') && !await disabled('exportStl'), `rim art: ${await text('status')}`);
  await shoot('15-rim-art');
  // Turned to the marker, it runs into its own rim mark whatever the angle.
  await setTransform('dx', -was.dy * 1.1);
  await setTransform('dy', was.dx * 1.1);
  await setTransform('rotateDeg', 90);
  const own = await text('issues');
  expect(/runs into its own rim number, tick or arrow/.test(own) && /add a cut/.test(own), `issues: ${own}`);
  expect(await count('#drawing .issue.error') > 0, 'the overlap is not shown in the drawing');
  // A layout is shown all the same. The fault of the split is listed once, and
  // marked on both views.
  const blocked = async (what, fault) => {
    await click('layout');
    const status = await text('status');
    const note = await text('discNote');
    expect(status.startsWith('no layout can be valid until this is fixed: segment') && status.includes('closest placement'), `${what}: ${status}`);
    expect(!/before laying out/i.test(status + note), `${what}: ${status} / ${note}`);
    expect(note.includes('Edit the split, or move or scale the drawing'), `${what}: ${note}`);
    expect(await disabled('exportStl') && await count('#disc .raised') === await count('#segments li'), `${what}: no layout, or export not blocked`);
    const errors = await evaluate("[...document.querySelectorAll('#issues li.error')].map((li) => li.textContent)");
    expect(errors.length > 0 && errors.every((e) => fault.test(e)) && new Set(errors).size === errors.length, `${what}: issues: ${errors.join('; ')}`);
    expect(note.includes(`${errors.length} ${errors.length === 1 ? 'error' : 'errors'}, shown in red`), `${what}: ${errors.length} issues, ${note}`);
    expect(await count('#disc .conflict') === errors.length && await count('#drawing .issue.error') === errors.length, `${what}: not marked on both views`);
    expect(await count('#segments li.conflict') === errors.length, `${what}: the segment at fault is not marked`);
    await evaluate("document.querySelector('#issues li.error').click()");
    expect(await count('#segments li.selected') === 1 && await count('#segments li.selected.conflict') === 1, `${what}: clicking did not select the segment`);
    await new Promise((r) => setTimeout(r, 500));
  };
  await blocked('own rim', /runs into its own rim number, tick or arrow.*add a cut there, or move or scale/);
  await shoot('16-own-rim');
  // Too far out for any cutout.
  for (const [name, v] of Object.entries({ scale: await transform('scale'), dx: await transform('dx'), dy: await transform('dy') })) {
    await setTransform(name, v * 1.15);
  }
  await click('layout');
  const beyond = await evaluate("[...document.querySelectorAll('#issues li.error')].map((li) => li.textContent)");
  expect(beyond.filter((e) => /beyond the 57\.0 mm/.test(e)).length === beyond.filter((e) => /^segment \d+ reaches/.test(e)).length, `outside: ${beyond.join('; ')}`);
  expect(!beyond.some((e) => /segment \d+ reaches beyond/.test(e)), `outside, listed twice: ${beyond.join('; ')}`);
  expect((await text('status')).startsWith('no layout can be valid') && await count('#disc .conflict') > 0, `outside: ${await text('status')}`);
  await shoot('17-outside');
  // Uncut loops enclose islands.
  await choose('importSvg', svg, 'face.svg');
  await until('the face again', `${idle} && document.querySelectorAll('#segments li').length > 3`);
  await click('clearSplits');
  await evaluate("document.querySelector('input[value=select]').click()");
  await blocked('island', /encloses material that would fall out; add a cut/);
  await shoot('18-island');

  expect(cdp.errors.length === 0, `script errors:\n${cdp.errors.join('\n')}`);
  console.log('UI smoke test passed');
}

await drive({ width: 1600, height: 1000, shots: process.argv[2] }, main);
