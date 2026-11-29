// The browser owns the project document; the server derives everything else.
const $ = (id) => document.getElementById(id);
const NS = 'http://www.w3.org/2000/svg';

let config;        // defaults, parameter fields, presets
let view = null;   // last server response
let selected = new Set(); // piece indexes
let history = [];
let step = 0;      // segment shown at the marker
let shownAngle = 0;
let busy = false;

const clone = (v) => JSON.parse(JSON.stringify(v));
const color = (i) => `hsl(${(i * 137.508) % 360} 70% 50%)`;
const mode = () => document.querySelector('input[name=mode]:checked').value;

function el(tag, attrs = {}, parent) {
  const e = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  parent?.appendChild(e);
  return e;
}

function html(tag, props = {}, ...children) {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...children);
  return e;
}

function say(text, isError = false) {
  $('status').textContent = text;
  $('status').classList.toggle('error', isError);
}

// --- server ---------------------------------------------------------------

async function post(path, body) {
  const res = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    const data = await res.json().catch(() => ({ error: res.statusText }));
    throw Object.assign(new Error(data.error), data);
  }
  return res;
}

// picked reports whether any piece of segment i is selected.
const picked = (i) => view.pieces.some((pc, k) => pc.segment === i && selected.has(k));

// sameSegment returns where a segment is now listed, going by its pieces, or -1.
// Layout and typed angles may renumber the segments.
function sameSegment(segments, segment) {
  const anchors = new Set(segment.anchors.map(key));
  return segments.findIndex((s) => s.anchors.some((a) => anchors.has(key(a))));
}

// run sends one request at a time and applies the returned view, reporting
// whether there was one. A fresh view replaces the drawing, so nothing in it
// follows from the one before.
async function run(path, body, { remember = true, fresh = false } = {}) {
  if (busy) return false;
  busy = true;
  $('busy').hidden = false;
  markInvalid([]);
  const before = view && clone(view.project);
  const adopt = (next) => {
    if (fresh) {
      dropStep();
      dropResize();
    }
    if (remember && before) {
      history.push(before);
      if (history.length > 50) history.shift();
    }
    // The disc view stays with the segment it is on while it shows a layout,
    // or while that segment is selected, whatever number it gets. Selected
    // pieces, and so the list, follow of themselves.
    const shown = !fresh && view && (view.placed || picked(step)) ? view.project.segments[step] : null;
    view = next;
    selected = new Set([...selected].filter((k) => k < view.pieces.length));
    const now = shown ? sameSegment(view.project.segments, shown) : -1;
    step = now >= 0 ? now : Math.min(step, Math.max(0, view.segments.length - 1));
  };
  try {
    adopt(await (await post(path, body)).json());
    render();
    report();
    return true;
  } catch (err) {
    // A failed layout still comes with the best placement found.
    if (err.view) adopt(err.view);
    say(err.view ? `${err.message} · Showing the closest placement found; export is blocked.` : err.message, true);
    markInvalid(err.fields ?? []);
    if (err.failure) drawDemand(err.failure.demand);
    render(Boolean(err.view) && !err.failure);
    return Boolean(err.view);
  } finally {
    busy = false;
    $('busy').hidden = true;
    enable();
  }
}

function summary() {
  const parts = [`${view.segments.length} numbers, ${view.pieces.length} pieces`];
  const suppressed = view.pieces.filter((pc) => pc.segment < 0).length;
  if (suppressed) parts.push(`${suppressed} suppressed`);
  const errors = view.issues.filter((i) => i.level === 'error').length;
  if (errors) parts.push(`${errors} errors to fix`);
  if (view.laid) {
    parts.push('laid out');
    if (view.result?.spread !== undefined) {
      parts.push(`closest rotations ${view.result.spread.toFixed(1)}° apart`);
      parts.push(`least number clearance ${view.result.clarity.toFixed(1)} mm`);
    }
  } else if (view.placed) {
    parts.push('layout has conflicts, shown in red');
  }
  if (view.importWarnings?.length) parts.push('import: ' + view.importWarnings.join('; '));
  return parts.join(' · ');
}

// report puts the state of the view, and why its layout failed, in the status.
function report() {
  const failure = view.project.failure?.message;
  say(failure ? `${failure} · ${summary()}` : summary(), Boolean(failure));
}

// clearLayout drops placements that a geometry edit has made stale.
function clearLayout(project) {
  delete project.digitHeight;
  for (const s of numbersOf(project)) {
    delete s.labels;
    delete s.angle;
  }
}

// numbersOf lists every number of a project, shown or suppressed.
const numbersOf = (project) => [...project.segments, ...(project.suppressed ?? [])];

// edit applies a change to a copy of the project and refreshes the view.
function edit(change, { keepLayout = false } = {}) {
  if (!view) return;
  const project = clone(view.project);
  change(project);
  if (!keepLayout) clearLayout(project);
  return run('/api/view', project);
}

// place changes where the drawing lies on the disc.
const place = (change) => edit((p) => change(p.transform));

// turn gives a segment of a layout a new rotation. The rest of the layout is
// kept and the numbers placed again, so that conflicts show, or clear, at once.
async function turn(index, degrees) {
  const project = clone(view.project);
  const segment = project.segments[index];
  segment.angle = degrees;
  if (!(await run('/api/adjust', project))) return;
  // Numbers in order around the disc may have moved the segment in the list.
  const now = sameSegment(view.project.segments, segment);
  if (now >= 0 && now !== index) say(`Segment ${index + 1} is now number ${now + 1}, to keep the numbers in order · ${summary()}`);
}

// ofLayout tells a problem of the layout from one of the split.
const ofLayout = (issue) => issue.code.startsWith('layout-');
// conflicts lists the errors marked on the layout on show: its own, and those
// of the split.
const conflicts = () => view.issues.filter((i) => i.level === 'error' && (ofLayout(i) || i.disc));
// named lists the numbers of the segments an issue concerns.
const named = (issue) => [issue.segment, issue.other, ...(issue.near ?? [])].filter(Boolean);
// conflicting is the segments, counted from 0, that the problems involve.
const conflicting = () => new Set(conflicts().flatMap(named).map((n) => n - 1));

async function download(path, body, name) {
  try {
    const blob = await (await post(path, body)).blob();
    saveBlob(blob, name);
    say(`Saved ${name}`);
  } catch (err) {
    say(err.message, true);
    markInvalid(err.fields ?? []);
  }
}

// baseName drops a file name's extension.
const baseName = (name) => name.replace(/(?<=.)\.[^.]*$/, '');
// fileName names the saved project after the imported drawing. Exports get a suffix
// so that they never take the original artwork's name.
const fileName = (extension) => `${view.project.name || 'doodle-disc'}.${extension}`;
const exportName = (extension) => `${view.project.name ? `${view.project.name}-` : ''}doodle-disc.${extension}`;

function saveBlob(blob, name) {
  const a = html('a', { href: URL.createObjectURL(blob), download: name });
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

// --- rendering ------------------------------------------------------------

function enable() {
  for (const b of document.querySelectorAll('[data-needs]')) {
    const { needs } = b.dataset;
    // Exports need a valid layout of segments without errors.
    b.disabled = !view || (needs === 'placed' && !view.placed)
      || (needs === 'layout' && (!view.laid || view.issues.some((i) => i.level === 'error')));
  }
  $('undo').disabled = history.length === 0;
}

function render(withDemand = true) {
  enable();
  renderParams();
  if (!view) return;
  renderDrawing();
  renderSegments();
  renderIssues();
  renderDisc();
  if (withDemand) drawDemand(view.demand);
  for (const input of document.querySelectorAll('[data-t]')) {
    input.value = +view.project.transform[input.dataset.t].toFixed(4);
  }
  $('seed').value = view.project.seed;
}

// scene clears an SVG and returns a y-up group sized to the disc.
function scene(svg) {
  const r = view.derived.radius * 1.04;
  svg.setAttribute('viewBox', `${-r} ${-r} ${2 * r} ${2 * r}`);
  svg.replaceChildren();
  return el('g', { transform: 'scale(1,-1)' }, svg);
}

const polyline = (pts, closed) =>
  'M' + pts.map((p) => `${p.x} ${p.y}`).join('L') + (closed ? 'Z' : '');

function toPaper(t, p) {
  const a = (t.rotateDeg * Math.PI) / 180;
  const x = p.x * t.scale, y = p.y * t.scale;
  return { x: x * Math.cos(a) - y * Math.sin(a) + t.dx, y: x * Math.sin(a) + y * Math.cos(a) + t.dy };
}

function toSource(t, p) {
  const a = (-t.rotateDeg * Math.PI) / 180;
  const x = p.x - t.dx, y = p.y - t.dy;
  return { x: (x * Math.cos(a) - y * Math.sin(a)) / t.scale, y: (x * Math.sin(a) + y * Math.cos(a)) / t.scale };
}

// pointAt returns the point at fraction t along an element's path.
function pointAt(element, t) {
  const pts = element.closed ? [...element.path, element.path[0]] : element.path;
  const lengths = [0];
  for (let i = 1; i < pts.length; i++) {
    lengths.push(lengths[i - 1] + Math.hypot(pts[i].x - pts[i - 1].x, pts[i].y - pts[i - 1].y));
  }
  const want = (element.closed ? t - Math.floor(t) : t) * lengths.at(-1);
  let i = 1;
  while (i < pts.length - 1 && lengths[i] < want) i++;
  const span = lengths[i] - lengths[i - 1];
  const f = span ? (want - lengths[i - 1]) / span : 0;
  return { x: pts[i - 1].x + f * (pts[i].x - pts[i - 1].x), y: pts[i - 1].y + f * (pts[i].y - pts[i - 1].y) };
}

// nearest finds the stroke position closest to p, optionally on one element.
function nearest(p, only) {
  let best = null;
  view.elements.forEach((element, index) => {
    if (element.kind !== 'stroke' || (only !== undefined && index !== only)) return;
    const pts = element.closed ? [...element.path, element.path[0]] : element.path;
    let length = 0, found = null;
    for (let i = 1; i < pts.length; i++) {
      const a = pts[i - 1], b = pts[i];
      const dx = b.x - a.x, dy = b.y - a.y, l = Math.hypot(dx, dy);
      const f = l ? Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / (l * l))) : 0;
      const d = Math.hypot(p.x - a.x - f * dx, p.y - a.y - f * dy);
      if (!found || d < found.d) found = { d, at: length + f * l };
      length += l;
    }
    if (found && length && (!best || found.d < best.d)) best = { d: found.d, element: index, t: found.at / length };
  });
  return best;
}

// sourceShape draws a piece as it appears in the imported art.
function sourceShape(pc, parent, paint) {
  if (!pc.line) return el('path', { d: pc.area, fill: paint, class: 'source area' }, parent);
  // A dot has no length, and only shows with round ends.
  const dot = pc.line.every((p) => p.x === pc.line[0].x && p.y === pc.line[0].y);
  const d = polyline(dot ? [pc.line[0], pc.line[0]] : pc.line, pc.closed);
  // Keeps strokes thinner than a pixel visible.
  el('path', { d, stroke: paint, class: 'hairline' }, parent);
  return el('path', {
    d, stroke: paint, 'stroke-width': pc.width, class: 'source line' + (dot ? ' dot' : ''),
  }, parent);
}

function renderDrawing() {
  const svg = $('drawing');
  const g = scene(svg);
  const d = view.derived;
  el('circle', { r: d.radius, class: 'outline' }, g);
  const guide = (r, name, title) => el('title', {}, el('circle', { r, class: name }, g)).textContent = title;
  guide(d.artRadius, 'guide', 'Inner art area: Auto-fit stays inside it');
  if (d.cutRadius > d.artRadius) {
    guide(d.cutRadius, 'guide limit', 'As far as cutouts may reach; outside the inner area they must miss the rim marks');
  }
  el('circle', { r: 0.6, class: 'guide' }, g);
  // The disc and guides stay put; only the artwork moves in Move mode.
  const art = el('g', { class: 'art' }, g);
  // Cuts are placed on the artwork itself, so Cut mode shows it as imported
  // rather than as the cutouts.
  const cutting = mode() === 'cut';
  // Suppressed pieces go underneath, so that they never take a click meant for
  // a visible one.
  const shown = (pc) => pc.segment >= 0;
  const order = view.pieces.map((_, k) => k).sort((a, b) => shown(view.pieces[a]) - shown(view.pieces[b]));
  for (const k of order) {
    const pc = view.pieces[k];
    const paint = shown(pc) ? color(pc.segment) : '#888';
    const path = cutting ? sourceShape(pc, art, paint) : el('path', {
      d: pc.cutout, fill: paint, stroke: paint, class: selected.has(k) ? 'selected' : '',
    }, art);
    path.classList.add('piece');
    if (!shown(pc)) path.classList.add('suppressed');
    path.dataset.piece = k;
    el('title', {}, path).textContent = shown(pc) ? `Number ${pc.segment + 1}` : 'Suppressed';
  }
  if (!cutting) {
    for (const pc of view.pieces) {
      if (pc.path && shown(pc)) el('path', { d: polyline(pc.path, pc.closed), class: 'centre' }, art);
    }
  }
  for (const issue of view.issues) {
    if (issue.area) el('path', { d: issue.area, class: `issue ${issue.level}` }, art);
  }
  if (mode() === 'cut') {
    const t = view.project.transform;
    // Marks keep their size on screen, so they do not hide what is zoomed in on.
    const mark = (p, attrs) => el('circle', { cx: p.x, cy: p.y, r: 1 / zoom.k, ...attrs }, art);
    const fillCuts = view.project.fillCuts ?? [];
    fillCuts.forEach((c, i) => {
      const a = toPaper(t, c.a), b = toPaper(t, c.b);
      // The wide unseen line takes clicks, including those in the gaps between dashes.
      for (const name of ['fillcut', 'fillcut-target']) {
        el('line', { x1: a.x, y1: a.y, x2: b.x, y2: b.y, class: name, 'data-fillcut': i }, art);
      }
    });
    // Points and handles go above all the lines, so that those can be grabbed.
    (view.project.strokeCuts ?? []).forEach((c, i) => {
      const element = view.elements[c.element];
      if (!element?.path) return;
      mark(pointAt(element, c.t), { class: 'cutmark', 'data-cut': i });
    });
    fillCuts.forEach((c, i) => {
      for (const end of ['a', 'b']) {
        mark(toPaper(t, c[end]), { class: 'cutmark handle', 'data-fillcut': i, 'data-end': end });
      }
    });
  }
  if (zoomable()) applyZoom();
  showResize();
  svg.classList.toggle('cut', mode() === 'cut');
  svg.classList.toggle('move', mode() === 'move');
  $('modeHelp').textContent = {
    select: 'Click pieces to select them, then merge, separate or suppress them. Delete suppresses. Shift-drag a '
      + 'box to add pieces: left to right takes those wholly inside it, right to left any it touches. Scroll to '
      + 'zoom; middle-drag to pan.',
    cut: 'Click a line to cut it, or drag across lines and filled shapes to cut all that you cross. Drag a cut '
      + 'point or the end of a cut line to move it; click a cut point or line to remove it. Scroll to zoom; '
      + 'middle-drag or Shift-drag to pan.',
    move: 'Drag to move the drawing. Scroll to resize it.',
  }[mode()];
}

// Select and Cut modes can zoom in: k is the magnification and x, y the corner
// of the view. In Move mode the wheel resizes the art instead.
const zoomable = () => mode() !== 'move';
const maxZoom = 20;
const unzoomed = () => ({ k: 1, x: 0, y: 0 });
let zoom = unzoomed();

// applyZoom shows the zoomed part of the drawing, keeping it within the disc.
function applyZoom() {
  const full = view.derived.radius * 1.04;
  const size = (2 * full) / zoom.k;
  const within = (v) => Math.min(Math.max(v, -full), full - size);
  zoom.x = within(zoom.x);
  zoom.y = within(zoom.y);
  $('drawing').setAttribute('viewBox', `${zoom.x} ${zoom.y} ${size} ${size}`);
}

// zoomAt magnifies by factor, keeping the point under the pointer in place.
function zoomAt(event, factor) {
  const svg = $('drawing');
  const p = new DOMPoint(event.clientX, event.clientY).matrixTransform(svg.getScreenCTM().inverse());
  const box = svg.viewBox.baseVal;
  const k = Math.min(maxZoom, Math.max(1, zoom.k * factor));
  const shrink = zoom.k / k;
  zoom = { k, x: p.x - (p.x - box.x) * shrink, y: p.y - (p.y - box.y) * shrink };
  renderDrawing();
}

// angleShown is a segment's rotation as its field shows it.
const angleShown = (s) => (s.angle === undefined ? '' : `${+s.angle.toFixed(1)}`);

// setAngle applies the value of segment i's angle field. An emptied field takes
// the segment's angle back.
function setAngle(i, value) {
  if (value !== '') return turn(i, wrap(+value));
  renderSegments();
  renderDisc();
  report();
}

// A row's controls, any of which may have the focus.
const controls = 'input,button';

function renderSegments() {
  const list = $('segments');
  // A redrawn list gives the focus back to the same control of the same segment.
  const active = list.contains(document.activeElement) ? document.activeElement : null;
  const row = active?.closest('li');
  const focus = row?.segment && { segment: row.segment, at: [...row.querySelectorAll(controls)].indexOf(active) };
  // Removing a field may fire these, which are not the user's doing.
  for (const input of list.querySelectorAll('input')) input.onchange = input.onblur = null;
  list.replaceChildren();
  const segments = view.project.segments;
  const rows = [];
  const faulty = conflicting();
  segments.forEach((s, i) => {
    const angle = html('input', {
      type: 'number', step: 1, min: 0, max: 360, placeholder: 'angle', title: 'Disc rotation',
      disabled: !view.placed,
      value: stepped && sameSegment([s], stepped.segment) === 0 ? stepped.value : angleShown(s),
    });
    angle.oninput = (e) => {
      // Arrow keys and the spinner give no input type, or that of a replacement.
      const typed = e.inputType && e.inputType !== 'insertReplacementText';
      // Typing waits for Enter or for leaving the field, also after steps.
      if (!typed || stepped) stepAngle(s, angle.value, !typed);
    };
    // A step also reports a change, which has to wait.
    angle.onchange = () => { if (!stepped) setAngle(i, angle.value); };
    angle.onblur = settleAngle;
    angle.onkeydown = (e) => {
      if (e.key !== 'Enter' || !stepped) return;
      e.preventDefault();
      settleAngle();
    };
    const move = (delta) => reorder(i, i + delta);
    // Layout overwrites the order when it numbers around the disc.
    const fixed = view.project.params.numbersInOrder;
    const why = 'Lay out numbers segments around the disc. To order them yourself, turn that off under Settings → Disc.';
    const up = html('button', { textContent: '↑', disabled: fixed || i === 0, title: fixed ? why : 'Earlier number', onclick: () => move(-1) });
    const down = html('button', { textContent: '↓', disabled: fixed || i === segments.length - 1, title: fixed ? why : 'Later number', onclick: () => move(1) });
    const swatch = html('span', { className: 'swatch' });
    swatch.style.background = color(i);
    const li = html('li', { draggable: !fixed, className: picked(i) ? 'selected' : '' },
      swatch, html('span', { className: 'num', textContent: i + 1 }), angle, up, down);
    if (faulty.has(i)) {
      li.classList.add('conflict');
      li.title = 'In conflict: see Issues';
    }
    li.onclick = (e) => {
      if (!e.target.closest(controls)) selectSegment(i, e.shiftKey);
    };
    // Text dragged out of an angle input is not a row: only a row's own drag
    // carries rowType, and only that is taken.
    li.ondragstart = (e) => { if (e.target === li) e.dataTransfer.setData(rowType, i); };
    li.ondragover = (e) => { if (e.dataTransfer.types.includes(rowType)) e.preventDefault(); };
    li.ondrop = (e) => {
      if (!e.dataTransfer.types.includes(rowType)) return;
      e.preventDefault();
      reorder(+e.dataTransfer.getData(rowType), i);
    };
    swatch.after(eye(`Number ${i + 1} is shown: suppress it`, true,
      () => suppressPieces(view.pieces.filter((pc) => pc.segment === i))));
    li.segment = s;
    rows.push(li);
    list.append(li);
  });
  // Suppressed numbers keep their places among the others. They come in list
  // order, so each insertion leaves the earlier ones where they belong.
  for (const s of view.project.suppressed ?? []) {
    list.insertBefore(suppressedRow(s), list.children[s.at] ?? null);
  }
  if (focus) rows[sameSegment(segments, focus.segment)]?.querySelectorAll(controls)[focus.at]?.focus();
}

// selectSegment selects the pieces of segment i, alone or added to the
// selection, and turns the disc view to it.
function selectSegment(i, add = false) {
  if (!add) selected.clear();
  view.pieces.forEach((pc, k) => { if (pc.segment === i) selected.add(k); });
  step = i;
  renderDrawing();
  renderSegments();
  showStep(true);
}

// stepBy moves the disc view along the numbers, selecting the one it comes to
// and bringing its row into view.
function stepBy(delta) {
  const n = view.segments.length;
  selectSegment((step + delta + n) % n);
  // Only the list scrolls: scrolling the page could take the arrows away.
  const pane = $('left').getBoundingClientRect();
  const row = $('segments').querySelector('li.selected').getBoundingClientRect();
  $('left').scrollTop += Math.min(0, row.top - pane.top) + Math.max(0, row.bottom - pane.bottom);
}

function suppressedRow(s) {
  const anchors = new Set(s.anchors.map(key));
  const mine = view.pieces.map((_, k) => k)
    .filter((k) => view.pieces[k].segment < 0 && anchors.has(key(view.pieces[k].anchor)));
  const li = html('li', {
    draggable: false,
    className: mine.some((k) => selected.has(k)) ? 'suppressed selected' : 'suppressed',
  }, html('span', { className: 'swatch' }),
  eye('Suppressed: show this number again', false, () => restorePieces(mine.map((k) => view.pieces[k]))),
  html('span', { className: 'num', textContent: '–' }),
  html('span', { textContent: 'Suppressed' }));
  li.onclick = (e) => {
    if (e.target.closest('button')) return;
    if (!e.shiftKey) selected.clear();
    for (const k of mine) selected.add(k);
    render();
  };
  return li;
}

// eye is the button that suppresses a number, or brings it back.
function eye(title, open, toggle) {
  const button = html('button', { className: 'eye', title, ariaLabel: title, onclick: toggle });
  button.setAttribute('aria-pressed', !open);
  const svg = el('svg', { viewBox: '0 0 24 24' }, button);
  if (open) {
    el('path', { d: 'M2 12Q12 1 22 12Q12 23 2 12Z' }, svg);
    el('circle', { cx: 12, cy: 12, r: 3 }, svg);
  } else {
    // A closed lid with lashes.
    el('path', { d: 'M2 10Q12 21 22 10M5 13.5L3 17M9.5 15.5L8.5 19.5M14.5 15.5L15.5 19.5M19 13.5L21 17' }, svg);
  }
  return button;
}

const rowType = 'application/x-doodledisc-row';

// A row cannot be dragged by its controls, so that dragging across an angle
// selects its text. The row is draggable again once the pointer is let go,
// wherever that is, or at the next press should the release go unreported.
$('segments').addEventListener('pointerdown', (e) => {
  const row = e.target.closest('input,button')?.closest('li');
  if (!row?.draggable) return;
  row.draggable = false;
  const done = new AbortController();
  const restore = () => { row.draggable = true; done.abort(); };
  for (const type of ['pointerup', 'pointercancel', 'pointerdown']) {
    window.addEventListener(type, restore, { capture: true, signal: done.signal });
  }
});

function reorder(from, to) {
  if (from === to || to < 0 || to >= view.project.segments.length) return;
  edit((p) => p.segments.splice(to, 0, ...p.segments.splice(from, 1)));
}

function renderIssues() {
  const list = $('issues');
  list.replaceChildren();
  for (const w of view.paramWarnings ?? []) {
    list.append(html('li', { className: 'warning', textContent: `${w.field}: ${w.message}` }));
  }
  for (const issue of view.issues) {
    const li = html('li', { className: issue.level, textContent: issue.message });
    li.onclick = () => {
      selected.clear();
      const at = named(issue);
      view.pieces.forEach((pc, k) => { if (pc.segment >= 0 && at.includes(pc.segment + 1)) selected.add(k); });
      // Turn the disc view to the first segment at fault.
      if (at.length) step = at[0] - 1;
      render();
    };
    list.append(li);
  }
  if (!list.children.length) list.append(html('li', { textContent: 'None' }));
}

function drawDemand(demand) {
  const svg = $('demand');
  svg.replaceChildren();
  const n = demand.fill.length;
  const marks = demand.marks ?? [];
  const top = Math.max(1.1, demand.peak, ...marks.map((v, i) => v + demand.fill[i]));
  const bar = (i, from, v, name) => el('rect', {
    x: (200 * i) / n, y: 50 - (50 * (from + v)) / top, width: 200 / n, height: (50 * v) / top, class: name,
  }, svg);
  demand.fill.forEach((v, i) => {
    bar(i, 0, v, v > 1 ? 'over' : '');
    if (marks[i]) bar(i, v, marks[i], 'marks');
  });
  el('line', { x1: 0, x2: 200, y1: 50 - 50 / top, y2: 50 - 50 / top }, svg);
  // Upright lines bound the inner art area and the cutouts.
  const { artRadius, cutRadius } = view.derived;
  for (const r of new Set([artRadius, cutRadius])) {
    const x = (200 * r) / (n * demand.step);
    el('line', { x1: x, x2: x, y1: 0, y2: 50, class: 'bound' }, svg);
  }
  $('demandText').textContent =
    `Peak ${(100 * demand.peak).toFixed(0)}% at radius ${demand.at.toFixed(1)} mm. Centre on the left; 100% (dashed) cannot be exceeded. `
    + `Upright lines: the inner art area and the farthest a cutout may reach.${marks.length ? ' Grey: rim marks sharing their band with cutouts.' : ''}`;
}

let discGroup, drawnGroup, discBody, animation;

const circlePath = (r) => `M${r} 0A${r} ${r} 0 1 0 ${-r} 0A${r} ${r} 0 1 0 ${r} 0Z`;

function renderDisc() {
  const svg = $('disc');
  // Redrawing the disc drops whatever was being dragged on it.
  turning = null;
  svg.classList.remove('turning');
  $('discHelp').hidden = !view.placed;
  const g = scene(svg);
  const d = view.derived;
  const marker = view.project.params.markerDeg;
  el('circle', { r: d.radius, class: 'outline' }, g);
  drawnGroup = el('g', {}, g);
  discGroup = el('g', {}, g);
  const segments = view.project.segments;
  if (view.placed) {
    // Everything that turns with segment i carries data-segment, so that
    // dragging it can move them all.
    const turned = (i) => ({ transform: `rotate(${-segments[i].angle})`, 'data-segment': i });
    // Valid cutouts never overlap, so even-odd filling leaves them open. For a
    // layout that may overlap, the server merges them.
    const holes = view.holes ?? view.segments.map((s, i) => rotatePath(s.cutout, -segments[i].angle)).join('');
    discBody = el('path', { d: circlePath(d.radius) + holes, class: 'discBody', 'fill-rule': 'evenodd' }, discGroup);
    view.segments.forEach((s, i) => {
      el('path', { d: s.rim + s.numbers, class: 'raised', ...turned(i) }, discGroup);
    });
    for (const i of conflicting()) {
      el('path', { d: view.segments[i].cutout, class: 'conflictCut', ...turned(i) }, discGroup);
    }
    for (const issue of conflicts()) {
      if (!issue.disc) continue;
      const path = el('path', { d: issue.disc, class: 'conflict' }, discGroup);
      path.dataset.faults = named(issue).map((n) => n - 1).join(' ');
      el('title', {}, path).textContent = issue.message;
    }
    // Grips go on top, to take the pointer.
    view.segments.forEach((_, i) => {
      const grip = el('path', { d: gripPath(i), class: 'grip', 'data-grip': i, ...turned(i) }, discGroup);
      el('title', {}, grip).textContent = `Drag to turn number ${i + 1}`;
    });
  }
  const faults = view.placed ? conflicts() : [];
  const failure = view.project.failure?.message;
  // Another angle cannot mend a fault of the split.
  const advice = faults.some(ofLayout)
    ? 'Drag a rim number or type another angle, edit the split or lay out again.'
    : 'Edit the split, or move or scale the drawing, then lay out again.';
  const note = [
    failure && `${failure[0].toUpperCase()}${failure.slice(1)}.`,
    faults.length && `${faults.length} ${faults.length === 1 ? 'error' : 'errors'}, shown in red; export is blocked. ${advice}`,
  ].filter(Boolean).join(' ');
  $('discNote').hidden = !note;
  $('discNote').textContent = note;
  // Frame marker, outside the rim.
  const m = el('g', { transform: `rotate(${marker - 90})` }, g);
  el('path', { d: `M0 ${d.radius}L-1.5 ${d.radius + 2}L1.5 ${d.radius + 2}Z`, class: 'marker' }, m);
  showStep(false);
  showStepped();
}

function rotatePath(path, deg) {
  const a = (deg * Math.PI) / 180, c = Math.cos(a), s = Math.sin(a);
  return path.replace(/(-?[\d.]+) (-?[\d.]+)/g, (_, x, y) => `${(x * c - y * s).toFixed(3)} ${(x * s + y * c).toFixed(3)}`);
}

function showStep(animate) {
  if (!view) return;
  drawnGroup.replaceChildren();
  cancelAnimationFrame(animation);
  if (!view.placed) {
    $('step').textContent = 'not laid out';
    return;
  }
  const hide = $('hideDisc').checked;
  discGroup.style.display = hide ? 'none' : '';
  const last = hide ? view.segments.length - 1 : step;
  // With the source art shown, the filled cutouts are pale so that the pencil's
  // allowance around the art stands out.
  const source = $('showSource').checked;
  for (let i = 0; i <= last; i++) {
    el('path', { d: view.segments[i].cutout, class: source ? 'drawn allowance' : 'drawn' }, drawnGroup);
  }
  if (source) {
    for (const pc of view.pieces) {
      if (pc.segment >= 0 && pc.segment <= last) sourceShape(pc, drawnGroup, '#111');
    }
  }
  $('step').textContent = `${step + 1} of ${view.segments.length}`;
  // Where rim marks lie on each other, the one stepped to is the one to grab.
  const grip = discGroup.querySelector(`.grip[data-grip="${step}"]`);
  if (grip) discGroup.append(grip);
  const target = view.project.segments[step].angle;
  const from = shownAngle;
  const delta = ((((target - from) % 360) + 540) % 360) - 180;
  const start = performance.now();
  const frame = (now) => {
    const f = animate ? Math.min(1, (now - start) / 350) : 1;
    shownAngle = from + delta * f * (2 - f);
    discGroup.setAttribute('transform', `rotate(${shownAngle})`);
    if (f < 1) animation = requestAnimationFrame(frame);
  };
  frame(start);
}

// --- turning a segment by its rim mark -------------------------------------

// A grip reaches this far, in mm along the rim, to each side of its tick: no
// more than halfway to the next one, but always enough to be taken hold of.
const gripReach = 5, gripLeast = 2;
// The segment held by its rim mark, or being stepped in its angle field.
let turning = null;

const wrap = (deg) => ((deg % 360) + 360) % 360;
// apart is the angle between two directions.
const apart = (a, b) => Math.abs(wrap(a - b + 180) - 180);

const polar = (r, deg) => `${r * Math.cos((deg * Math.PI) / 180)} ${r * Math.sin((deg * Math.PI) / 180)}`;

// gripPath is the area that takes hold of segment i: the rim number band and the
// tick, in the paper frame.
function gripPath(i) {
  const d = view.derived, segments = view.project.segments;
  const marker = view.project.params.markerDeg;
  const degrees = (mm) => (mm / d.radius) * (180 / Math.PI);
  const nearest = Math.min(...segments.map((s, j) => (j === i ? 360 : apart(s.angle, segments[i].angle))));
  const half = Math.max(degrees(gripLeast), Math.min(degrees(gripReach), nearest / 2));
  const inner = d.bandInner - 1, outer = d.radius * 1.04;
  return `M${polar(outer, marker - half)}A${outer} ${outer} 0 0 1 ${polar(outer, marker + half)}`
    + `L${polar(inner, marker + half)}A${inner} ${inner} 0 0 0 ${polar(inner, marker - half)}Z`;
}

// discAngle is the direction of the pointer from the disc centre in the disc
// frame, however far the preview has turned the disc.
function discAngle(event) {
  const p = new DOMPoint(event.clientX, event.clientY).matrixTransform(discGroup.getScreenCTM().inverse());
  return (Math.atan2(p.y, p.x) * 180) / Math.PI;
}

// turnedTo is the rotation of the held segment with the pointer where it is, to
// the tenth of a degree that the list shows. A segment's tick is at the marker
// angle less its rotation.
function turnedTo(event) {
  const degrees = wrap(turning.from - (discAngle(event) - turning.grabbed));
  return (Math.round(10 * degrees) % 3600) / 10;
}

const partsOf = (i) => discGroup.querySelectorAll(`[data-segment="${i}"]`);

// openDisc closes the holes in the disc and paints each cutout over it instead,
// which lets one of them turn over the others, and puts away the marks of
// conflicts that the turn will change. An SVG mask could cut real holes, but
// redrawing one at every move can freeze Firefox.
function openDisc(held) {
  // A step may follow one still being applied, with the disc open already.
  discGroup.querySelectorAll('.opening, .redArc').forEach((e) => e.remove());
  discGroup.querySelectorAll(`.conflictCut[data-segment="${held}"], .conflict[data-faults~="${held}"]`)
    .forEach((e) => e.remove());
  discBody.setAttribute('d', circlePath(view.derived.radius));
  // Just above the disc, under the numbers and grips, with the held one on top.
  const above = discBody.nextSibling;
  const order = [...view.segments.keys()].sort((a, b) => (a === held) - (b === held));
  for (const i of order) {
    const opening = el('path', {
      d: view.segments[i].cutout, class: i === held ? 'opening held' : 'opening', 'fill-rule': 'evenodd',
      transform: `rotate(${-view.project.segments[i].angle})`, 'data-segment': i,
    });
    discGroup.insertBefore(opening, above);
  }
}

// drawArcs marks on the rim where the tick of the held segment is likely to
// conflict.
function drawArcs(clear) {
  const r = view.derived.radius * 1.02, marker = view.project.params.markerDeg;
  const first = clear.indexOf('1');
  if (first < 0) return el('circle', { r, class: 'redArc' }, discGroup);
  // Starting at a clear angle, no red run wraps around.
  for (const run of (clear.slice(first) + clear.slice(0, first)).matchAll(/0+/g)) {
    const from = ((first + run.index - 0.5) * 360) / clear.length;
    const span = (run[0].length * 360) / clear.length;
    el('path', {
      d: `M${polar(r, marker - from - span)}A${r} ${r} 0 ${span > 180 ? 1 : 0} 1 ${polar(r, marker - from)}`,
      class: 'redArc',
    }, discGroup);
  }
}

function showTurn() {
  const { segment, angle, clear } = turning;
  const red = clear?.[Math.round((angle / 360) * clear.length) % clear.length] === '0';
  for (const e of partsOf(segment)) {
    e.setAttribute('transform', `rotate(${-angle})`);
    e.classList.toggle('red', red);
  }
  const state = !clear ? 'checking…' : red ? 'in the red, likely to conflict' : 'clear';
  const text = `Segment ${segment + 1} at ${angle}°: ${state}`;
  if ($('status').textContent !== text) say(text, red);
}

// findClearance asks where the held segment can go. This only guides the drag:
// wherever it is dropped, the layout is then checked.
async function findClearance(held) {
  try {
    const { clear } = await (await post(`/api/clearance?segment=${held.segment}`, view.project)).json();
    if (turning !== held) return;
    held.clear = clear;
    drawArcs(clear);
    showTurn();
  } catch (err) {
    if (turning === held) say(err.message, true);
  }
}

function cancelTurn() {
  if (!turning && !stepped) return;
  if (stepped) {
    dropStep();
    renderSegments();
  }
  renderDisc();
  report();
}

// holdGrip shows which rim mark is being turned.
function holdGrip(grip) {
  $('disc').classList.add('turning');
  grip.classList.add('held');
}

$('disc').addEventListener('pointerdown', (e) => {
  const { grip } = e.target.dataset;
  if (grip === undefined || busy || e.button !== 0) return;
  e.preventDefault();
  // A step still waiting is applied first, and the mark grabbed again after.
  if (stepped) return settleAngle();
  cancelAnimationFrame(animation); // the disc must hold still under the pointer
  $('disc').setPointerCapture(e.pointerId);
  holdGrip(e.target);
  const segment = +grip, from = view.project.segments[segment].angle;
  turning = { segment, from, angle: from, grabbed: discAngle(e), screen: { x: e.clientX, y: e.clientY } };
});

// dragged returns the turn that the pointer holds, if any.
const dragged = () => (turning?.field ? null : turning);

$('disc').addEventListener('pointermove', (e) => {
  if (!dragged()) return;
  if (!turning.moved) {
    if (Math.hypot(e.clientX - turning.screen.x, e.clientY - turning.screen.y) <= 4) return;
    turning.moved = true;
    openDisc(turning.segment);
    findClearance(turning);
  }
  turning.angle = turnedTo(e);
  // However many moves arrive within a frame, a slow browser redraws only once.
  const held = turning;
  held.frame ||= requestAnimationFrame(() => {
    held.frame = 0;
    if (turning === held) showTurn();
  });
});

// Dropping a segment is the same as typing its angle.
$('disc').addEventListener('pointerup', (e) => {
  if (!dragged() || e.button !== 0) return;
  const { segment, from, moved } = turning;
  const angle = turnedTo(e);
  if (!moved || busy || apart(angle, from) < 0.25) {
    cancelTurn();
    if (!moved) say('Drag a rim number around the disc to turn its segment.');
    return;
  }
  turning = null;
  $('disc').classList.remove('turning');
  turn(segment, angle);
});

$('disc').addEventListener('pointercancel', cancelTurn);
window.addEventListener('keydown', (e) => { if (e.key === 'Escape') cancelTurn(); });

// --- turning a segment by its angle field -----------------------------------

// Steps of an angle field, by arrow key or spinner, show the turn on the disc as
// a drag does, and apply it once they pause this long, in ms. It outlasts the
// delay before a held key repeats.
const stepPause = 700;
let stepped = null; // the field value not yet applied: { segment, value, timer }

// stepAngle takes a new value of segment s's field, to apply after a pause if
// wait is set.
function stepAngle(s, value, wait) {
  // Only one waits at a time, which another field can meet while a request runs.
  if (stepped && sameSegment([s], stepped.segment) < 0) return renderSegments();
  // A step ends any drag.
  if (dragged()) renderDisc();
  clearTimeout(stepped?.timer);
  stepped = { segment: s, value, timer: wait ? setTimeout(settleAngle, stepPause) : 0 };
  showStepped();
}

// showStepped turns the segment on the disc to the value waiting.
function showStepped() {
  if (!stepped || !view.placed || stepped.value === '') return;
  const segment = sameSegment(view.project.segments, stepped.segment);
  if (segment < 0) return;
  if (turning?.segment !== segment) {
    turning = { segment, field: true };
    openDisc(segment);
    holdGrip(discGroup.querySelector(`.grip[data-grip="${segment}"]`));
    findClearance(turning);
  }
  turning.angle = wrap(+stepped.value);
  showTurn();
}

function dropStep() {
  clearTimeout(stepped?.timer);
  stepped = null;
}

// settleAngle applies the value waiting, as soon as no request is running.
function settleAngle() {
  if (!stepped) return;
  const { segment, value } = stepped;
  clearTimeout(stepped.timer);
  if (busy) {
    stepped.timer = setTimeout(settleAngle, stepPause);
    return;
  }
  const i = sameSegment(view.project.segments, segment);
  stepped = null;
  // Stepped back to where it was, it stays as it was. The list is left alone: a
  // click that took the focus from the field may be on its way to a control.
  if (i < 0 || value === angleShown(view.project.segments[i])) {
    renderDisc();
    report();
    return;
  }
  turning = null;
  $('disc').classList.remove('turning');
  setAngle(i, value);
}

// --- settings -------------------------------------------------------------

function currentParams() {
  return view ? view.project.params : pending;
}
let pending; // parameters chosen before a drawing is loaded

function setParams(change) {
  const params = clone(currentParams());
  change(params);
  if (view) return applyParams(params);
  pending = params;
  renderParams();
}

// applyParams puts new settings to the layout as it stands: rotations stay,
// numbers that no longer work are placed again, and conflicts show. Only
// Lay out chooses afresh.
function applyParams(params) {
  const project = clone(view.project);
  // Digits shrunk by the layout give way to a new choice of size.
  const resized = ['rimDigitHeight', 'cutoutDigitHeight'].some((f) => params[f] !== project.params[f]);
  if (resized || params.shrinkDigitHeight > project.digitHeight) delete project.digitHeight;
  project.params = params;
  // Without a layout there is nothing to adjust.
  return run(view.placed ? '/api/adjust' : '/api/view', project);
}

function buildParams() {
  const groups = new Map();
  for (const f of config.fields) {
    if (!groups.has(f.group)) {
      const box = html('details', { open: f.group === 'Disc' }, html('summary', { textContent: f.group }));
      groups.set(f.group, box);
      $('params').append(box);
    }
    const input = f.boolean
      ? html('input', { type: 'checkbox', id: 'p-' + f.name })
      : html('input', { type: 'number', id: 'p-' + f.name, min: f.min, max: f.max, step: f.integer ? 1 : 'any' });
    input.onchange = () => {
      if (!f.boolean && input.value === '') return renderParams();
      setParams((p) => {
        if (f.boolean) p[f.name] = input.checked;
        else p[f.name] = f.integer ? Math.round(+input.value) : +input.value;
      });
    };
    const label = html('label', { className: 'param', htmlFor: input.id },
      html('span', { textContent: f.label + (f.unit ? ` (${f.unit})` : '') }), input);
    groups.get(f.group).append(label);
  }
  for (const preset of config.presets) $('preset').append(html('option', { textContent: preset.name, value: preset.name }));
}

function renderParams() {
  const params = currentParams();
  for (const f of config.fields) {
    const input = $('p-' + f.name);
    // Keep a rejected value visible so it can be corrected.
    if (input.parentElement.classList.contains('invalid')) continue;
    if (f.boolean) input.checked = params[f.name];
    else input.value = params[f.name];
  }
}

function markInvalid(fields) {
  for (const row of document.querySelectorAll('.param')) {
    row.classList.remove('invalid');
    row.title = '';
  }
  for (const e of fields) {
    const row = $('p-' + e.field)?.parentElement;
    if (!row) continue;
    row.classList.add('invalid');
    row.title = e.message;
    row.parentElement.open = true;
  }
}

// --- drawing interaction --------------------------------------------------

function paperPoint(event) {
  const svg = $('drawing');
  const p = new DOMPoint(event.clientX, event.clientY).matrixTransform(svg.getScreenCTM().inverse());
  return { x: p.x, y: -p.y };
}

// crosses reports whether segment ab cuts through a fill element.
function crosses(element, a, b) {
  const side = (p, q, r) => Math.sign((q.x - p.x) * (r.y - p.y) - (q.y - p.y) * (r.x - p.x));
  return element.rings.some((ring) => ring.some((c, i) => {
    const d = ring[(i + 1) % ring.length];
    return side(a, b, c) !== side(a, b, d) && side(c, d, a) !== side(c, d, b);
  }));
}

// crossed lists the fill elements that line ab cuts through.
const crossed = (a, b) =>
  view.elements.flatMap((element, i) => (element.kind === 'fill' && crosses(element, a, b) ? [i] : []));

// strokesCrossed lists the places where line ab crosses stroke elements.
function strokesCrossed(a, b) {
  const cross = (p, q) => p.x * q.y - p.y * q.x;
  const minus = (p, q) => ({ x: p.x - q.x, y: p.y - q.y });
  const line = minus(b, a);
  return view.elements.flatMap((element, index) => {
    if (element.kind !== 'stroke') return [];
    const pts = element.closed ? [...element.path, element.path[0]] : element.path;
    const found = [];
    let length = 0;
    for (let i = 1; i < pts.length; i++) {
      const edge = minus(pts[i], pts[i - 1]);
      const turn = cross(edge, line);
      if (turn) {
        // The fractions along the edge and along ab where the two meet.
        const u = cross(minus(a, pts[i - 1]), line) / turn;
        const v = cross(minus(a, pts[i - 1]), edge) / turn;
        if (u >= 0 && u < 1 && v >= 0 && v <= 1) found.push(length + u * Math.hypot(edge.x, edge.y));
      }
      length += Math.hypot(edge.x, edge.y);
    }
    return found.map((at) => ({ element: index, t: at / length }));
  });
}

// boxBetween returns the rectangle with opposite corners at a and b.
const boxBetween = (a, b) => ({
  left: Math.min(a.x, b.x), right: Math.max(a.x, b.x), bottom: Math.min(a.y, b.y), top: Math.max(a.y, b.y),
});

// touches reports whether any part of the filled outline in path data d lies in
// the box.
function touches(d, box) {
  const rings = d.split('M').slice(1).map((ring) => {
    const n = ring.match(/-?[\d.]+/g).map(Number);
    return Array.from({ length: n.length / 2 }, (_, i) => ({ x: n[2 * i], y: n[2 * i + 1] }));
  });
  // Whether an edge of the outline meets the box, and whether the outline
  // surrounds a corner of it, which finds a box wholly within the shape.
  let surrounded = false;
  for (const ring of rings) {
    for (let i = 0; i < ring.length; i++) {
      const a = ring[i], b = ring[(i + 1) % ring.length];
      // Clip the edge to the box: lo and hi are the fractions along it that
      // remain inside all four sides.
      let lo = 0, hi = 1;
      for (const [out, step] of [
        [box.left - a.x, a.x - b.x], [a.x - box.right, b.x - a.x],
        [box.bottom - a.y, a.y - b.y], [a.y - box.top, b.y - a.y],
      ]) {
        if (step === 0) { if (out > 0) hi = -1; }
        else if (step < 0) lo = Math.max(lo, -out / step);
        else hi = Math.min(hi, -out / step);
      }
      if (lo <= hi) return true;
      if ((a.y > box.bottom) !== (b.y > box.bottom)
        && box.left < a.x + ((box.bottom - a.y) / (b.y - a.y)) * (b.x - a.x)) surrounded = !surrounded;
    }
  }
  return surrounded;
}

// boxed lists the pieces a selection box takes: dragged left to right, those
// wholly inside it; right to left, any it touches.
function boxed(from, to) {
  const box = boxBetween(from, to);
  return [...$('drawing').querySelectorAll('.piece')].filter((path) => {
    if (to.x < from.x) return touches(view.pieces[path.dataset.piece].cutout, box);
    const b = path.getBBox();
    return b.x >= box.left && b.x + b.width <= box.right && b.y >= box.bottom && b.y + b.height <= box.top;
  }).map((path) => +path.dataset.piece);
}

// pick toggles the selection of piece k.
function pick(k) {
  if (!selected.delete(k)) selected.add(k);
  if (view.pieces[k].segment >= 0) step = view.pieces[k].segment;
}

// A line drawn across several shapes is stored once per shape, with equal ends.
const sameLine = (c, d) => c.a.x === d.a.x && c.a.y === d.a.y && c.b.x === d.b.x && c.b.y === d.b.y;

let drag = null;

// movingCut reports whether the drag holds a cut point or the end of a cut line.
const movingCut = () => drag.cut !== undefined || drag.end !== undefined;

// dragCut shows what is held following the pointer.
function dragCut(at) {
  const g = $('drawing').firstChild;
  if (drag.cut !== undefined) {
    // A cut point slides along its own line.
    const { element } = view.project.strokeCuts[drag.cut];
    drag.t = nearest(at, element).t;
    const p = pointAt(view.elements[element], drag.t);
    const mark = g.querySelector(`circle[data-cut="${drag.cut}"]`);
    mark.setAttribute('cx', p.x);
    mark.setAttribute('cy', p.y);
    return;
  }
  const held = view.project.fillCuts[drag.fillcut];
  const from = toPaper(view.project.transform, held[drag.end]);
  drag.to = { x: from.x + at.x - drag.start.x, y: from.y + at.y - drag.start.y };
  const n = drag.end === 'a' ? 1 : 2;
  view.project.fillCuts.forEach((c, i) => {
    if (!sameLine(c, held)) return;
    for (const line of g.querySelectorAll(`line[data-fillcut="${i}"]`)) {
      line.setAttribute(`x${n}`, drag.to.x);
      line.setAttribute(`y${n}`, drag.to.y);
    }
    const handle = g.querySelector(`circle[data-fillcut="${i}"][data-end="${drag.end}"]`);
    handle.setAttribute('cx', drag.to.x);
    handle.setAttribute('cy', drag.to.y);
  });
}

// moveHiddenEnds keeps a suppressed part of a stroke ending at a cut that is
// moving to t.
function moveHiddenEnds(p, cut, t) {
  const { closed } = view.elements[cut.element];
  const meets = (u) => {
    const d = closed ? Math.abs(u - cut.t) % 1 : Math.abs(u - cut.t);
    return Math.min(d, closed ? 1 - d : d) < 1e-6;
  };
  for (const h of p.hidden ?? []) {
    if (h.element !== cut.element || h.area) continue;
    let from = h.from ?? 0, to = h.to ?? 0;
    const start = meets(from), end = meets(to);
    if (!start && !end) continue;
    // The anchors of a suppressed number must stay on the part.
    const [was, until] = [from, to];
    const anchors = (p.suppressed ?? []).flatMap((s) => s.anchors)
      .filter((a) => a.element === h.element && !a.p && [0, 1].some((n) => (a.t ?? 0) + n >= was && (a.t ?? 0) + n <= until));
    if (start) from = t;
    if (end) to = t;
    if (closed) {
      while (to <= from) to += 1;
      while (to - from > 1) to -= 1;
    }
    h.from = Math.min(from, to);
    h.to = Math.max(from, to);
    for (const a of anchors) a.t = ((h.from + h.to) / 2) % 1;
  }
}

// moveAnchors keeps the shown numbers either side of a stroke cut that is moving
// to t with their pieces. An anchor is the middle of its piece, which a long move
// would leave beyond the cut. A cut taken past the next one is not followed.
function moveAnchors(p, cut, t) {
  const { element } = cut;
  const { closed } = view.elements[element];
  const wrap1 = (u) => u - Math.floor(u);
  const others = p.strokeCuts.filter((c) => c !== cut && c.element === element).map((c) => c.t);
  let lo, hi, to = t;
  if (closed) {
    // A loop with one cut is a single piece, wherever the cut is.
    if (!others.length) return;
    lo = cut.t - Math.min(...others.map((u) => wrap1(cut.t - u)));
    hi = cut.t + Math.min(...others.map((u) => wrap1(u - cut.t)));
    to = lo + wrap1(t - lo);
  } else {
    lo = Math.max(0, ...others.filter((u) => u < cut.t));
    hi = Math.min(1, ...others.filter((u) => u > cut.t));
  }
  if (to <= lo || to >= hi) return;
  // The middles of the pieces before and after the cut, as they were and will be.
  const sides = [[(lo + cut.t) / 2, (lo + to) / 2], [(cut.t + hi) / 2, (to + hi) / 2]];
  for (const a of p.segments.flatMap((s) => s.anchors)) {
    if (a.element !== element) continue;
    const side = sides.find(([was]) => Math.abs(wrap1((a.t ?? 0) - was + 0.5) - 0.5) < 1e-6);
    if (side) a.t = wrap1(side[1]);
  }
}

// moveFillCut moves one end of a cut line, which may then cross other shapes.
function moveFillCut(index, end, to) {
  const t = view.project.transform;
  const old = view.project.fillCuts[index];
  const next = { a: old.a, b: old.b, [end]: toSource(t, to) };
  const across = (c) => crossed(toPaper(t, c.a), toPaper(t, c.b));
  const cutting = view.project.fillCuts.filter((c) => sameLine(c, old)).map((c) => c.element);
  // Shapes the line already crossed without cutting them stay uncut.
  const spared = across(old).filter((i) => !cutting.includes(i));
  const targets = across(next).filter((i) => !spared.includes(i));
  if (!targets.length) {
    say('That line does not cross a filled shape.', true);
    return renderDrawing();
  }
  editInPlace((p) => {
    const at = p.fillCuts.findIndex((c) => sameLine(c, old));
    p.fillCuts = p.fillCuts.filter((c) => !sameLine(c, old));
    p.fillCuts.splice(at, 0, ...targets.map((element) => ({ element, a: next.a, b: next.b })));
  });
}

$('drawing').addEventListener('pointerdown', (e) => {
  if (!view || busy) return;
  // A resize still waiting is applied first, and the drawing grabbed again after.
  if (resizing.factor !== 1) return settleResize();
  if (zoomable() && (e.button === 1 || (mode() === 'cut' && e.button === 0 && e.shiftKey))) {
    e.preventDefault(); // no autoscroll on the middle button
    $('drawing').setPointerCapture(e.pointerId);
    drag = { pan: { ...zoom }, screen: { x: e.clientX, y: e.clientY }, pixels: $('drawing').getScreenCTM().a };
    return;
  }
  if (e.button !== 0) return;
  const at = paperPoint(e);
  const data = e.target.dataset;
  if (mode() === 'select' && !e.shiftKey) {
    if (data.piece === undefined) selected.clear();
    else pick(+data.piece);
    render();
    return;
  }
  $('drawing').setPointerCapture(e.pointerId);
  if (mode() === 'select') {
    // A Shift-drag draws a selection box; a Shift-click picks one piece.
    drag = { box: true, start: at, screen: { x: e.clientX, y: e.clientY }, piece: data.piece };
    return;
  }
  drag = { start: at, screen: { x: e.clientX, y: e.clientY } };
  if (mode() !== 'cut') return;
  // Whether these are clicks or drags shows when the pointer is released.
  if (data.cut !== undefined) drag.cut = +data.cut;
  else if (data.end !== undefined) Object.assign(drag, { fillcut: +data.fillcut, end: data.end });
  else if (data.fillcut !== undefined) drag.line = +data.fillcut;
});

$('drawing').addEventListener('pointermove', (e) => {
  if (!drag) return;
  if (drag.pan) {
    zoom.x = drag.pan.x - (e.clientX - drag.screen.x) / drag.pixels;
    zoom.y = drag.pan.y - (e.clientY - drag.screen.y) / drag.pixels;
    return applyZoom();
  }
  const at = paperPoint(e);
  const g = $('drawing').firstChild;
  drag.moved ||= Math.hypot(e.clientX - drag.screen.x, e.clientY - drag.screen.y) > 4;
  if (drag.box) {
    if (!drag.moved) return;
    const b = boxBetween(drag.start, at);
    drag.rubber ??= el('rect', {}, g);
    // The two kinds of box look different while being drawn.
    drag.rubber.setAttribute('class', `marquee ${at.x < drag.start.x ? 'touch' : 'enclose'}`);
    for (const [k, v] of Object.entries({ x: b.left, y: b.bottom, width: b.right - b.left, height: b.top - b.bottom })) {
      drag.rubber.setAttribute(k, v);
    }
  } else if (mode() === 'move') {
    g.querySelector('.art').setAttribute('transform', `translate(${at.x - drag.start.x} ${at.y - drag.start.y})`);
  } else if (movingCut()) {
    if (drag.moved) dragCut(at);
  } else {
    drag.rubber ??= el('line', { class: 'rubber' }, g);
    for (const [k, v] of Object.entries({ x1: drag.start.x, y1: drag.start.y, x2: at.x, y2: at.y })) drag.rubber.setAttribute(k, v);
  }
});

$('drawing').addEventListener('pointercancel', () => { drag = null; render(); });

$('drawing').addEventListener('pointerup', (e) => {
  if (!drag) return;
  if (drag.pan) {
    drag = null;
    return;
  }
  const at = paperPoint(e);
  const moved = drag.moved || Math.hypot(e.clientX - drag.screen.x, e.clientY - drag.screen.y) > 4;
  if (drag.box) {
    const { start, piece } = drag;
    drag = null;
    if (moved) for (const k of boxed(start, at)) selected.add(k);
    else if (piece !== undefined) pick(+piece);
    return render();
  }
  if (movingCut()) {
    if (moved) dragCut(at);
    const held = drag;
    drag = null;
    if (held.cut !== undefined) {
      return editInPlace((p) => {
        if (!moved) return p.strokeCuts.splice(held.cut, 1);
        moveHiddenEnds(p, p.strokeCuts[held.cut], held.t);
        moveAnchors(p, p.strokeCuts[held.cut], held.t);
        p.strokeCuts[held.cut].t = held.t;
      });
    }
    if (moved) return moveFillCut(held.fillcut, held.end, held.to);
    return say('Drag a handle to move that end of the cut. Click the line to remove it.');
  }
  const { start, rubber, line } = drag;
  drag = null;
  rubber?.remove();
  if (mode() === 'move') {
    if (!moved) return renderDrawing();
    return place((t) => { t.dx += at.x - start.x; t.dy += at.y - start.y; });
  }
  if (mode() !== 'cut') return;
  if (!moved) {
    if (line !== undefined) {
      return editInPlace((p) => {
        const gone = p.fillCuts[line];
        p.fillCuts = p.fillCuts.filter((c) => !sameLine(c, gone));
      });
    }
    const hit = nearest(at);
    // The reach shrinks with zoom, but always covers the width of the line.
    const width = Math.max(0, ...view.pieces.filter((pc) => pc.element === hit?.element).map((pc) => pc.width ?? 0));
    if (!hit || hit.d > Math.max(3 / zoom.k, width / 2)) return say('Click closer to a line, or drag across one.');
    return addCuts([{ element: hit.element, t: hit.t }]);
  }
  const fills = crossed(start, at), strokes = strokesCrossed(start, at);
  if (!fills.length && !strokes.length) return say('That line does not cross anything.');
  // Lines are cut where crossed; filled shapes keep the whole cut line.
  const t = view.project.transform;
  return addCuts(strokes, fills.map((element) => ({ element, a: toSource(t, start), b: toSource(t, at) })));
});

// addCuts has the server make new cuts, which divides the numbers they sever
// and keeps a layout.
function addCuts(strokeCuts, fillCuts = []) {
  const project = clone(view.project);
  return run('/api/cut', { project, strokeCuts, fillCuts });
}

// --- resizing the drawing by the wheel --------------------------------------

// The wheel resizes the drawing in Move mode. The art is scaled at once, and the
// server asked only after the wheel has rested this long, in ms.
const resizePause = 500;
// factor is the resizing not yet asked for, and sent the one last asked for,
// with the view it applies to.
const resizing = { factor: 1, sent: null, timer: 0 };

// showResize scales the art as far as the view on show falls short of the wheel.
function showResize() {
  const sent = resizing.sent?.of === view ? resizing.sent.factor : 1;
  $('drawing').querySelector('.art').setAttribute('transform', `scale(${sent * resizing.factor})`);
}

function dropResize() {
  clearTimeout(resizing.timer);
  resizing.factor = 1;
}

// settleResize resizes the drawing about the disc centre, as soon as no request
// is running. A layout stays, as with a change of setting: its rotations are
// kept and its numbers, moved along with the art, placed again where they no
// longer work.
async function settleResize() {
  clearTimeout(resizing.timer);
  if (busy) {
    resizing.timer = setTimeout(settleResize, resizePause);
    return;
  }
  const k = resizing.factor;
  resizing.factor = 1;
  // Scrolled there and back, the drawing stays as it was.
  if (Math.abs(k - 1) < 1e-9) return showResize();
  const project = clone(view.project);
  const t = project.transform;
  t.scale *= k;
  t.dx *= k;
  t.dy *= k;
  for (const s of project.segments) s.labels &&= s.labels.map(({ x, y }) => ({ x: x * k, y: y * k }));
  resizing.sent = { factor: k, of: view };
  if (!(await run(view.placed ? '/api/adjust' : '/api/view', project))) {
    resizing.sent = null;
    renderDrawing();
  }
}

$('drawing').addEventListener('wheel', (e) => {
  if (!view) return;
  e.preventDefault();
  if (drag) return;
  // Some browsers report lines rather than pixels.
  const delta = e.deltaY * (e.deltaMode === 1 ? 16 : 1);
  if (zoomable()) return zoomAt(e, Math.exp(-delta * 0.002));
  resizing.factor *= Math.exp(-delta * 0.0008);
  showResize();
  clearTimeout(resizing.timer);
  resizing.timer = setTimeout(settleResize, resizePause);
}, { passive: false });

// --- controls -------------------------------------------------------------

// selection lists the selected pieces that are, or are not, suppressed.
function selection(suppressed) {
  return [...selected].map((k) => view.pieces[k]).filter((pc) => (pc.segment < 0) === suppressed);
}

const key = (v) => JSON.stringify(v);

// editInPlace applies a change that keeps a layout: to the suppressed parts, whose
// numbers the server moves in and out of the suppressed ones, to the cuts by
// moving or removing them, or to the grouping of pieces. Numbers left keep their
// rotations; only those concerned leave the layout or join it.
function editInPlace(change) {
  if (!view.placed) return edit(change);
  const project = clone(view.project);
  change(project);
  return run('/api/adjust', project);
}

const suppressPieces = (pieces) => editInPlace((p) => { (p.hidden ??= []).push(...pieces.map((pc) => pc.hide)); });

function restorePieces(pieces) {
  const keys = new Set(pieces.map((pc) => key(pc.hide)));
  editInPlace((p) => { p.hidden = (p.hidden ?? []).filter((h) => !keys.has(key(h))); });
}

function suppress() {
  const picked = selection(false);
  if (!picked.length) return say('Select pieces in the drawing first.', true);
  suppressPieces(picked);
}

function restore() {
  const picked = selection(true);
  if (!picked.length) return say('Select suppressed pieces, shown dashed, to restore them.', true);
  restorePieces(picked);
}

// replaceNumbers puts in place of each shown number those that change returns
// for it. Suppressed numbers keep their places among them.
function replaceNumbers(p, change) {
  const rows = [...p.segments];
  for (const s of p.suppressed ?? []) rows.splice(s.at, 0, s);
  const next = rows.flatMap((s) => ('at' in s ? [s] : change(s)));
  next.forEach((s, at) => { if ('at' in s) s.at = at; });
  p.segments = next.filter((s) => !('at' in s));
}

// regroup merges the selected pieces into the first of their numbers, or gives
// each a number of its own. A layout stays: the merged number keeps its
// rotation, and a number split off is listed after the one it came off, at the
// same rotation.
function regroup(merge) {
  const picked = selection(false);
  if (!picked.length) return say('Select pieces in the drawing first.', true);
  const keys = new Set(picked.map((pc) => key(pc.anchor)));
  const target = Math.min(...picked.map((pc) => pc.segment));
  selected.clear();
  editInPlace((p) => {
    const into = p.segments[target];
    replaceNumbers(p, (s) => {
      const off = s.anchors.filter((a) => keys.has(key(a)));
      const kept = s.anchors.filter((a) => !keys.has(key(a)));
      if (merge) {
        s.anchors = s === into ? [...kept, ...picked.map((pc) => pc.anchor)] : kept;
        return s.anchors.length ? [s] : [];
      }
      // With every piece picked, the first stays as the number itself.
      const parts = [...(kept.length ? [kept] : []), ...off.map((a) => [a])];
      return parts.map((anchors) => ({ ...clone(s), anchors }));
    });
  });
}

$('merge').onclick = () => regroup(true);
$('separate').onclick = () => regroup(false);
$('suppress').onclick = suppress;
$('restore').onclick = restore;
window.addEventListener('keydown', (e) => {
  if (e.key !== 'Delete' && e.key !== 'Backspace') return;
  // Leave the keys to anything being typed into.
  if (!view || mode() !== 'select' || e.target.matches('input:not([type=radio], [type=checkbox]), select, textarea')) return;
  e.preventDefault();
  suppress();
});
$('suggest').onclick = () => {
  if (confirm('Replace all cuts and numbering with a new suggestion?')) {
    selected.clear();
    run('/api/suggest', view.project);
  }
};
$('clearSplits').onclick = () => {
  if (!confirm('Remove all cuts and numbering?')) return;
  selected.clear();
  document.querySelector('input[name=mode][value=cut]').checked = true;
  // With no segments listed, the server gives each uncut shape its own number.
  edit((p) => { p.strokeCuts = []; p.fillCuts = []; p.segments = []; delete p.suppressed; });
};
$('autofit').onclick = () => run('/api/autofit', view.project);
$('layout').onclick = () => run('/api/layout', view.project);
$('reroll').onclick = () => run('/api/layout', { ...view.project, seed: view.project.seed + 1 });
// The seed counts only at the next Lay out.
$('seed').onchange = () => edit((p) => { p.seed = Math.max(0, Math.round(+$('seed').value || 0)); }, { keepLayout: true });
$('undo').onclick = async () => {
  const last = history.pop();
  if (last && !(await run('/api/view', last, { remember: false }))) history.push(last);
  enable();
};
$('save').onclick = () =>
  saveBlob(new Blob([JSON.stringify(view.project, null, 2)], { type: 'application/json' }), fileName('json'));
$('exportStl').onclick = () => download('/api/export/stl', view.project, exportName('stl'));
$('exportSvg').onclick = () => download('/api/export/svg', view.project, exportName('svg'));
$('coupon').onclick = () => download('/api/coupon', currentParams(), 'coupon.stl');
$('resetParams').onclick = () => setParams((p) => Object.assign(p, config.defaults));
$('preset').onchange = () => {
  const preset = config.presets.find((p) => p.name === $('preset').value);
  $('preset').value = '';
  if (preset) setParams((p) => Object.assign(p, preset.values));
};
$('prev').onclick = () => stepBy(-1);
$('next').onclick = () => stepBy(1);
$('hideDisc').onchange = () => showStep(false);
$('showSource').onchange = () => showStep(false);
for (const radio of document.querySelectorAll('input[name=mode]')) radio.onchange = () => view && renderDrawing();
for (const input of document.querySelectorAll('[data-t]')) {
  input.onchange = () => place((t) => { t[input.dataset.t] = +input.value; });
}

$('importSvg').onchange = async (e) => {
  const file = e.target.files[0];
  e.target.value = '';
  if (!file) return;
  selected.clear();
  step = 0;
  zoom = unzoomed();
  say('Importing…');
  await run('/api/new', { name: baseName(file.name), svg: await file.text(), params: currentParams() }, { fresh: true });
};

$('openProject').onchange = async (e) => {
  const file = e.target.files[0];
  e.target.value = '';
  if (!file) return;
  let project;
  try {
    project = JSON.parse(await file.text());
  } catch (err) {
    return say(`Not a project file: ${err.message}`, true);
  }
  selected.clear();
  step = 0;
  zoom = unzoomed();
  // Projects saved without a name take the project file's.
  project.name ||= baseName(file.name);
  await run('/api/view', project, { fresh: true });
};

window.addEventListener('beforeunload', (e) => { if (history.length) e.preventDefault(); });

config = await (await fetch('/api/config')).json();
pending = clone(config.defaults);
buildParams();
render();
