#!/usr/bin/env node
// Regenerates the README screenshots from testdata/sailboat.svg.
//
//   scripts/screenshots.mjs [output-dir]     default docs/images
//
// Needs Go, Node 22+, Chromium (override with CHROMIUM=/path/to/browser) and
// ImageMagick's convert.
import { execFileSync } from 'node:child_process';
import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { drive, root } from './browser.mjs';

const out = process.argv[2] ?? join(root, 'docs', 'images');

async function main({ cdp, work, evaluate, until, idle, count, click, expect, capture, importSvg }) {
  mkdirSync(out, { recursive: true });
  // painted waits until the page has drawn what was last changed.
  const painted = () => evaluate('new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))');
  // write saves the images side by side as one palette PNG, which keeps flat UI
  // captures small.
  const write = (name, images) => {
    const files = images.map((image, i) => {
      const file = join(work, `${name}-${i}.png`);
      writeFileSync(file, image);
      return file;
    });
    // No timestamps, so that unchanged pictures give unchanged files.
    execFileSync('convert', [...files, '+append', '-strip', '-colors', '256',
      '-define', 'png:exclude-chunk=date,time', `png8:${join(out, name)}.png`]);
  };
  const box = (selector) => evaluate(`(({ x, y, width, height }) => ({ x, y, width, height }))
    (document.querySelector('${selector}').getBoundingClientRect())`);
  const mode = (value) => evaluate(`document.querySelector('input[value=${value}]').click()`);

  // The pictures do not depend on the desktop's colour scheme.
  await cdp.send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-color-scheme', value: 'light' }] });
  // The disc turns to each step in an animation, and one interrupted by the next
  // click ends at a slightly different angle. A start time long past makes each
  // turn finish in its first frame.
  await evaluate('performance.now = () => -1e9');
  await importSvg('sailboat.svg');
  await click('autofit');
  await click('layout');
  expect(await evaluate("document.getElementById('status').textContent.includes('laid out')"), 'layout failed');
  expect(await count('#issues li.error') === 0, 'the drawing has errors');
  const numbers = await count('#segments li');

  // The whole window, part way through drawing.
  const step = async (n) => {
    while (!(await evaluate(`document.getElementById('step').textContent.startsWith('${n} of')`))) {
      await click('next');
      await painted();
    }
  };
  await step(Math.ceil(numbers / 2));
  write('app', [await capture()]);

  // The disc alone at three steps, then lifted off the finished picture.
  const disc = async () => {
    await painted();
    return capture(await box('#disc'));
  };
  const frames = [];
  for (const n of [1, Math.ceil(numbers / 2), numbers]) {
    await step(n);
    frames.push(await disc());
  }
  await evaluate("document.getElementById('hideDisc').click()");
  frames.push(await disc());
  write('steps', frames);
  await evaluate("document.getElementById('hideDisc').click()");

  // Editing the split: cut points on the artwork as imported.
  await mode('cut');
  await until('cut mode', `${idle} && document.querySelectorAll('#drawing .cutmark').length > 0`);
  await painted();
  const left = await box('#left');
  const pane = await box('#drawingPane');
  const help = await box('#modeHelp');
  write('split', [await capture({
    x: left.x, y: left.y, width: pane.x + pane.width - left.x, height: help.y + help.height + 2 - left.y,
  })]);
}

// Tall enough that no column of the window needs a scrollbar.
await drive({ width: 1440, height: 730 }, main);
