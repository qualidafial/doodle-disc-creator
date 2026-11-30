# Doodle disc creator

Generates 3D-printable doodle discs from vector art.

> **Disclaimer:** this app is 100% vibe coded. It is a casual personal project: issues and contributions might not be accepted or even looked at. [MIT licensed](#license).

A doodle disc is a template disc (120 mm by default) that sits centred over a sheet of paper in a frame. The person drawing turns the disc until a number at the rim is upright at the frame's marker, finds the cutouts carrying the same number, fills them in, and moves on. When the disc is lifted the finished picture appears.

![Four views of one disc: turned to numbers 1, 8 and 16, with more of a sailboat appearing on the paper underneath each time, then removed to show the finished drawing](docs/images/steps.png)

*The app's preview of [`testdata/sailboat.svg`](testdata/sailboat.svg) at steps 1, 8 and 16, then with the disc removed. The preview disc is slightly see-through; amber marks the room left for the pencil around the source art.*

The program breaks a drawing into numbered segments, rotates each by a different, random-looking angle so the picture stays hidden, and places everything so that nothing collides.

## Quick start

Requires Go 1.26.3 or newer and a web browser.

```sh
git clone https://github.com/qualidafial/doodle-disc-creator
cd doodle-disc-creator
go build ./cmd/doodledisc
./doodledisc serve                 # http://127.0.0.1:8080
```

Or install without cloning, into Go's bin directory:

```sh
go install github.com/qualidafial/doodle-disc-creator/cmd/doodledisc@latest
```

Open http://127.0.0.1:8080, **Import SVG** (try `testdata/sailboat.svg`), then **Auto-fit**, **Lay out** and **Export STL**.

![The browser UI with the sailboat laid out: the numbered list on the left, the drawing coloured by number, the disc preview at step 8 of 16, and the issues and settings panel on the right](docs/images/app.png)

| Command | Purpose |
|---|---|
| `doodledisc serve [-addr host:port] [-defaults params.json]` | Run the browser UI |
| `doodledisc params [-defaults params.json]` | Print the effective parameters as JSON |

`-defaults` takes a JSON object with any subset of the parameters, for example `{"nozzle": 0.6, "minWeb": 2}`.

The server has no authentication and binds to loopback by default.

**Lay out** and **Auto-fit** log their progress to the server's terminal: each size tried, a status line every 2 s during a long search, and the outcome. Lines carry a request number and the time since the request began.

## Workflow

1. **Import SVG.** The drawing is centred, scaled to the inner art area and split automatically.
2. **Edit the split** in the drawing view.
   - *Cut* mode: click a line to cut it, or drag across lines and filled shapes to cut everything crossed; click a cut to remove it. A cut divides its number: all that is still joined on one side stays, and the other side gets a new number, including any further lines of the number joined end to end there (or ending against the side of one). Click where two lines meet to part them there. A closed loop, of one line or several, needs two cuts to come apart. A new cut keeps a layout: each new number is listed after the one it came off, at the same rotation, so their rim numbers lie on each other until you turn one of them away. Drag a cut point to slide it along its line, or either end of a cut across a filled shape to re-aim it. Removing or moving a cut keeps a layout too: pieces joined by a removal take one of their numbers, and with it that rotation; a number left with no piece goes. This mode shows the artwork as imported, its strokes as thin lines; the other modes show the cutouts. Scroll to zoom in for precise cuts (up to 20×), middle-drag or Shift-drag to pan, and scroll all the way out to reset.
   - *Select* mode: pick pieces, then **Merge selected** (one number) or **Separate**. A number has one place on the disc, so its cutouts must connect. Merging pieces that do not touch is allowed, to collect several before the ones connecting them, but is an error until then. Both keep a layout: a merged number keeps the rotation of the first of the numbers merged into it, and each number separated off is listed after the one it came off, at the same rotation, so their rim numbers lie on each other until you turn one of them away. Click toggles a piece; clicking empty space clears the selection. Shift-drag a box to add every piece in it: dragged left to right (solid box) it takes pieces wholly inside, right to left (dashed box) any piece it touches. Pieces are judged by their cutouts, as drawn. Scroll to zoom and middle-drag to pan; the view is shared with Cut mode.
   - To simplify busy art, or to set small pieces aside while laying out the big ones, click the open eye beside a number, or select pieces and press **Suppress** (or Delete). They stay in the project, shown dashed, but get no cutout or number. A suppressed number keeps its place in the list, with a closed eye, and its merged pieces; click the eye, or select pieces and press **Restore**, to bring it back. Pieces suppressed out of a number get a row of their own after it. To drop only part of a line or shape, cut it first. Suppressed parts survive **Suggest split**; **Clear splits** keeps whole suppressed shapes and restores partial ones. **Auto-fit** sizes only what remains. A layout survives suppressing and restoring: the other numbers keep their rotations, and a restored one returns to its last rotation, if that still works, and otherwise takes a free one.
   - *Move* mode: drag to move the drawing, which discards any layout; scroll to resize it about the disc centre, which keeps the layout (see [When layout fails](#when-layout-fails)). The drawing is resized once the wheel rests (0.5 s).
   - To change which shape has which number, drag a row of the list by its handle. With numbers in order around the disc, the angles of a layout stay with the numbers and the shapes move between them: moving a shape up or down shifts those in between by one number, each taking the angle of its new number. Expect conflicts, to [repair by hand](#when-layout-fails). **Lay out** numbers afresh. To choose the drawing order before laying out, turn off **Number segments in order around the disc** (Settings → Disc); reordering then discards any layout.
   - To split entirely by hand, press **Clear splits**: every shape returns to one uncut piece with its own number. Closed loops show an error until they have at least two cuts.

   ![Cut mode: the sailboat's lines coloured by number, with a round cut point wherever a line is split, beside the number list](docs/images/split.png)

3. **Auto-fit** searches downward from the size that fills the inner art area for a size and position that can be laid out within it. It replaces your position and usually moves the drawing off centre; see [Why drawings move off centre](#why-drawings-move-off-centre). To go larger, see [Art in the rim band](#art-in-the-rim-band).
4. **Lay out** keeps your position and chooses every rotation and number placement afresh, discarding any angles you set by hand. By default it then numbers the segments so that the numbers run clockwise around the rim, which reorders the list. **Reroll** tries another arrangement. If there is no valid layout, see [When layout fails](#when-layout-fails).
5. **Check** the disc view: step through the numbers with the arrows and watch the drawing build up. Each number stepped to is selected, which highlights it in the list and the drawing; likewise, clicking a number in the list or a piece in the drawing turns the disc view to it. **Remove disc** shows the result. With **Source art** on, the imported drawing is dark inside the pale cutouts, showing how much of each cutout is room for the pencil; turn it off to see the fully filled cutouts.
   - **Turn a segment** by dragging its rim number or tick around the preview disc. Its cutouts, numbers and rim mark turn with it, and Esc cancels. Dropping it is the same as typing its angle (to 0.1°): no other segment turns, and with numbers in order around the disc the segments are renumbered to stay in order. Any angle is accepted; conflicts show in red and block export until repaired. While dragging, red arcs on the rim mark the angles likely to conflict. They are guidance only: they err on the side of caution, so a red angle may turn out fine, and they miss some problems, such as a disc held too weakly. A click, or a drop within 0.25° of where it started, does nothing.
   - **Step an angle** with the arrow keys or spinner of its field in the list. The segment turns on the preview disc as in a drag, red arcs included, and the angle is applied once you pause (0.7 s), press Enter or leave the field. Esc cancels, and stepping back to the starting angle changes nothing. The field keeps the focus, following its segment if that is renumbered. A typed angle is applied by Enter or by leaving the field.
6. **Export STL.** **Save project** keeps everything in one JSON file. Files are named after the imported drawing: `cat.svg` gives `cat-doodle-disc.stl`, `cat-doodle-disc.svg` and the project `cat.json`.

<a id="direction-arrows"></a>**Direction arrows** (Settings → Disc) help on busy discs: under each rim number, an arrow points toward that segment's cutout number. They are raised like the numbers. They take no extra room around the rim, so as many numbers fit, but radius from the art: the inner art area shrinks by the arrow length plus the number gap (from 52 to 47.2 mm on the default disc). Turning them on may put an existing layout into conflict; **Auto-fit** brings the drawing back inside.

Red issues block layout or export. Orange warnings mark places that will print but may break; add a cut there. "Suggest split" and "Clear splits" discard manual edits (Undo restores them).

### When layout fails

**Lay out** and **Reroll** report why, and still place every segment, as well as they can. The disc view shows that layout with the conflicts in red and the cutouts involved outlined; the list marks their numbers, and **Issues** names them. Click an issue to select its segments and turn the disc to the first. Export stays blocked. The layout and the reason are saved with the project, the reason until anything it concerned changes, and **Undo** returns to what was there before.

Selected pieces stay selected, and the disc view stays on its segment, whatever numbers a layout, a typed or dragged angle or Undo gives them.

"Least bad" means, in this order:

1. the fewest segments in the way: changing those alone would clear every conflict;
2. the fewest places where a rim mark is crowded by another mark, a cutout or a cutout number;
3. the least disc area where cutouts come closer than the min web;
4. the fewest problems in all, which includes numbers without a clear position.

On the test drawings all but one or two segments can be left alone. To repair the layout:

- **Drag the rim number** of a segment in conflict out of the red arcs, or **type an angle** for it. The other rotations stay, the numbers are placed again, and the conflicts update at once. With numbers in order around the disc, the segment may change its number. This also works on a valid layout. Where rim marks lie on each other, the one the disc view is stepped to is on top.
- **Reroll**, to search again from scratch with another seed.
- **Change a setting.** The layout stays: see below.
- **Suppress** a segment, with its eye in the list. The rest of the layout stays. Restore it afterwards to fit it in around the others.
- **Resize** with the wheel in Move mode. The layout stays, as with a changed setting.
- **Cut** a segment where it will not fit, then turn the part that is in the way elsewhere, or suppress it. The new segment starts at the old rotation, next to it in the list; the others stay.
- **Remove or move a cut.** The layout stays. Sliding a cut point past another cut, or re-aiming a cut line a long way, may give a number a new rotation.
- **Merge or separate** numbers. The layout stays: separated numbers start at the old rotation, and a merged one takes that of the first.
- Move the drawing, or type a new position, scale or rotation. Each discards the layout, so lay out again.

A changed setting, or a resize with the wheel, is applied to the layout as it stands, valid or not. Every rotation stays, numbers that no longer work are placed again, and any conflicts show in red and block export, for you to repair by hand or by **Lay out**. Digits that layout shrank stay so, unless you change a digit height or raise the auto-shrink floor above them. Changing the seed leaves the layout alone too.

If the split itself rules a layout out (a number in separate parts, an island, a segment beyond the cutout limit, or one running into its own rim mark), a layout is shown too, but no layout can be valid until that fault is fixed in the drawing. **Issues** lists it once, and both the drawing and the disc view mark it. **Auto-fit** does not produce a failed layout; it leaves the drawing where it was.

### Art in the rim band

The drawing view shows two circles. The inner, dashed one bounds the **inner art area** (radius 52 mm on the default disc), which import and Auto-fit keep to. The outer, dotted one is the **cutout limit** (57 mm): the rim number distance inside the disc edge, or the min web if that is larger. Move or enlarge the drawing past the inner circle and **Lay out** uses the band between them.

- Cutouts there, and their numbers, stay the number gap (0.8 mm) clear of every segment's rim mark: number, tick and arrows. This rules out the rotations that would bring another segment's mark onto them, so layouts get harder the more of the band is used.
- A segment's own rim mark turns with it. A cutout that runs into it, near the frame marker on the paper, fits at no angle: **Issues** names the segment and the drawing marks the spot. Add a cut there, or move or scale the drawing. With numbers in order around the disc, 10 or more segments each need room for a two-digit mark.
- The strip outside the cutout limit stays clear for the frame. Beyond it a segment is reported and cannot be laid out.
- A cutout number may enter the band only if its cutout does.
- The disc must still hold together by at least the min web. Cutouts near the edge can fail that check after the search succeeds.
- Setting **Max art radius** makes it both the inner area and the cutout limit.

Drawings inside the inner area lay out exactly as if the band did not exist.

### Preparing artwork

| Input | Cutout |
|---|---|
| Stroked path | Slot: stroke pen allowance + twice the print compensation, centred on the path |
| Filled shape | Opening: the shape grown by half the fill pen allowance + compensation |
| Filled and stroked | As a filled shape; parts of the path that enclose no area are stroked paths |

Stroke widths are ignored: every stroked path is a thin line, drawn with a single pencil stroke. A width of zero still turns a stroke off. To make a wide stroke an opening of its own size, convert it to a filled path.

The two allowances differ because a stroke needs a channel that a blunt pencil fits into, while a filled shape only needs room to get the pencil close to its edges. A very thin filled shape (line art drawn as outlines) gets an opening only its own width plus the fill allowance; raise that allowance if the pencil does not fit.

- Supported: paths, basic shapes, groups, transforms, `viewBox` and units, presentation attributes, `style`, and simple CSS selectors (tag, `.class`, `#id`).
- Convert text and `<use>` to paths first. They are skipped with a warning, and clip paths, masks and dashes are ignored with a warning.
- White paint counts as paper: it draws nothing and does not hide shapes below it.
- Remove page backgrounds; a black background rectangle becomes one huge cutout.

## Printing

Defaults assume FDM, 0.4 mm nozzle, 0.2 mm layers, PLA or PETG.

| Height | Content |
|---|---|
| 0 – 1.0 mm | Solid disc with cutouts |
| 1.0 – 1.2 mm | Raised numbers, cutout number underlines and rim ticks |

Print flat, as exported. For two colours without an automatic changer, pause for a filament change at **Z = 1.0 mm** (the base thickness).

**Calibrate first.** **Test coupon** exports a small plate using the current settings:

| Row (top to bottom) | Tests |
|---|---|
| Five slots | Nominal width −0.4, −0.2, 0, +0.2, +0.4 mm; set the stroke pen allowance or print compensation from the best fit |
| Five slot pairs | Web of 0.5, 0.75, 1, 1.5 and 2 × the minimum web |
| Digits 1–10 | Legibility at the cutout digit height |

## Parameters

All are editable in the settings panel and stored in the project file. The main ones are below, under the panel's group names. **Material preset** sets the print compensation for PLA or PETG.

Changing size-related parameters can push the drawing into the rim band or past the cutout limit; run **Auto-fit** to bring it back inside.

### Disc

| Parameter | Default | Notes |
|---|---|---|
| Disc diameter / base thickness | 120 / 1.0 mm | Radial layout follows the diameter |
| Rim numbers and cutouts: distance inside disc edge | 3 mm | Increase if the frame overlaps the numbers or [cutouts](#art-in-the-rim-band). The tick always ends at the edge |
| Frame marker angle | 90° (12 o'clock) | Counter-clockwise from 3 o'clock; numbers rotate to match |
| Direction arrows under rim numbers | off | Shrink the inner art area; see [Direction arrows](#direction-arrows) |
| Number segments in order around the disc | on | With 10 or more segments, every number gets the room of a two-digit one |

### Printer

| Parameter | Default | Notes |
|---|---|---|
| Nozzle / layer height | 0.4 / 0.2 mm | Heights must be whole layers |
| Print compensation per side | 0.1 mm | PETG preset uses 0.15 mm |
| Smallest printable digit height | 4 mm | Shorter rim or cutout digits raise a warning |

### Spacing

| Parameter | Default | Notes |
|---|---|---|
| Pen allowance for strokes / fills (diameter) | 1.5 / 0.5 mm | See [Preparing artwork](#preparing-artwork) |
| Min web / min neck | 1.5 / 3 mm | Material between cutouts / width below which a tongue's length matters |
| Gap between auto-fit area and rim numbers | 1 mm | Sets the inner art area; at least the number gap |
| Max art radius | 0 (automatic) | Limits both the inner area and all cutouts |

### Numbers

| Parameter | Default | Notes |
|---|---|---|
| Auto-shrink floor | 3.5 mm | See below |
| Digit height / stroke | 4 mm / 2 nozzle widths | Stroke is always a whole number of nozzle widths |
| Raised height | 0.2 mm | |
| Direction arrow length | 4 mm | Longer arrows leave less room for art |
| Extra distance to other cutouts | 1.5 mm | Number ambiguity margin |

If the segments do not fit with full-size numbers, **Lay out** shrinks the digits only as far as needed, down to the auto-shrink floor, and reports it. Set the floor to 4 mm to forbid going below the smallest printable height.

### Splitting

| Parameter | Default | Notes |
|---|---|---|
| Overlap at cuts | 0 mm | The pen allowances already cover the joins; raise it to carry each piece past its cuts |
| Always split corners sharper than | 180° (never) | Lower it to force cuts at corners |
| Longest narrow tongue / taper angle | 6 mm / 15° | See [Fragile tongues](#fragile-tongues) |
| Longest auto-split piece / target segments | 45 mm / 12 | The target is a goal for merging connected pieces, not a limit |

### Layout

| Parameter | Default | Notes |
|---|---|---|
| Angle steps per turn | 768 | Rounded to 64s |
| Radial resolution | 0.25 mm | Of the search raster |
| Search restarts | 200 | |
| Auto-fit peak fill target | 0.7 | |

## How layout works

### Coordinates

Millimetres, origin at the disc centre, y up. The *paper frame* is what the person sees; the *disc frame* is the printed part. Segment *i* has paper geometry `g_i` and angle `θ_i`: everything belonging to it (cutout, cutout numbers, rim number and tick) is defined upright in the paper frame and rotated by `−θ_i` into the disc. Turning the disc counter-clockwise by `θ_i` brings it back, numbers upright.

### Constraints

- Cutouts are at least the minimum web apart.
- Every number has one connected cutout, with its number within 3 mm of it and at least 1.5 mm farther from every other segment's cutout.
- Rim numbers keep their own minimum gap.
- Cutouts and cutout numbers keep the number gap from every rim mark and stay inside the cutout limit.
- The disc stays in one piece.
- Every cutout number is underlined, so 6/9 and upside-down 0, 1 and 8 cannot be confused. Rim numbers are not: they stand with their bottoms toward the centre.

### Why drawings move off centre

Rotation preserves distance from the centre. At any radius, all cutouts together can use at most 360°, and only one segment can cover the centre itself. A circle centred on the disc can therefore never fit. The "Fill by radius" chart shows this demand. In the rim band the rim marks take their share too, shown in grey.

## Architecture

A single Go binary serves a stateless JSON API and an embedded vanilla-JavaScript UI. The browser holds the project document; every request sends it and receives the derived state.

```mermaid
flowchart LR
  SVG --> svgimport --> segment --> layout --> mesh --> STL
  project[(project JSON)] --- pipeline
  pipeline -.drives.-> svgimport & segment & layout & mesh
  server --> pipeline
  web[browser UI] <--> server
```

| Package | Responsibility |
|---|---|
| `cmd/doodledisc` | Command line |
| `internal/project` | Saved document; parameters, defaults, validation |
| `internal/svgimport` | SVG to flattened strokes and filled regions |
| `internal/geom` | Offsets, booleans, distances (wraps Clipper) |
| `internal/segment` | Pieces from cuts, grouping, auto split, validation |
| `internal/font` | Rounded single-stroke digits |
| `internal/layout` | Rotation search, number placement, exact verification, least bad layouts |
| `internal/mesh` | Watertight extrusion, STL and SVG |
| `internal/pipeline` | Ties the stages to a project; auto-fit, coupon |
| `internal/server` | HTTP API and `web/` UI |

**Project file.** It stores the source SVG, parameters, transform, cuts, segments and the layout. Cuts and segment membership are recorded in source coordinates (a fraction along a path, or a point inside a fill), so they survive moving, scaling and other edits.

<a id="fragile-tongues"></a>**Fragile tongues.** A tongue is a peninsula of disc material that one cutout wraps around, as inside a U. It is flagged when it is narrower than the min neck, its sides are parallel or pinch together, and it is longer than the longest allowed tongue. Sides diverging by at least the taper angle (15°) are allowed, so V shapes and star points stay whole.

**Auto split.** Strokes are cut at the tip of such tongues, where they turn more than 270°, and when longer than the maximum piece length. Closed loops always get at least two cuts. Filled shapes whose cutout would enclose an island are cut through the hole. Small pieces whose cutouts connect are then merged toward the target count, never two from the same line or shape, and not where that would leave an island or a fragile tongue. Drawings with few such overlaps end up above the target.

**Layout search.** Each shape is rasterised into a polar bitmap, so rotating it is a circular bit shift. The raster is conservative: it never accepts shapes closer than required.

1. **Tabulate.** Whether two segments collide depends only on the difference between their rotations, so the colliding differences are computed once for every pair of segments and for every candidate number position against every other segment. Cutouts and numbers in the rim band are also tested against every other segment's rim mark. If some pair has no workable difference, layout fails at once and names them.
2. **Search.** Each segment keeps the set of rotations still open to it, and each candidate number likewise. The segment with the fewest rotations left is placed next, at one of a sample of angles that leave the others most room and, in most restarts, are far from those already used. Placing it narrows every other set; if one empties, the angle is rejected, and when no angle works the search backs up.
3. **Escalate.** The first 32 seeded restarts are quick. Each later batch of 32 may try twice as many angles and back up twice as often, up to 16 times the quick limits. Segments that blocked earlier batches are placed sooner. After two batches the first solution is accepted. A search that has examined every possibility stops there and reports that nothing fits.
4. **Choose.** Among the successful restarts with the best rotation spread, the one with the clearest numbering wins. Exact polygon distances verify the result.

5. **Number.** When numbers run around the disc, which segment gets which number is only known now. The search therefore reserves room for the longest number beside every cutout and at every rim position, so any numbering fits; the numbers are then assigned by rotation, and shorter ones slide within their room toward their cutouts.

The same project and seed give the same layout. With ordered numbers, the current numbering has no effect on it.

**Failed layouts.** When the search finds nothing, a second one looks for the [least bad placement](#when-layout-fails). It uses the same rasters and tables:

1. **Repair.** Starting with nothing placed, it repeatedly takes a segment left out, puts it where it displaces the least, and sets aside what it displaced. A segment displaced often grows heavier, so the search does not go round in circles. Each of up to 48 attempts keeps the most segments it ever had placed clear of each other.
2. **Fit the rest.** Each remaining segment goes where its cutouts overlap the others least, keeping rim marks clear if anywhere allows.
3. **Measure.** For the best few attempts, numbers are placed by exact distances, as far as possible without fault, and the verification errors decide. Where the search tried to shrink the digits, the layout uses the auto-shrink floor unless full-size digits do no more harm.

It adds about one to four seconds to a failure, more with very many segments. Should its layout pass verification, which exact distances occasionally allow where the conservative raster did not, it counts as a success. A layout the search found but verification rejects is shown as it is. Typed and dragged angles use only step 3.

**Red arcs.** When a drag starts, every angle step of the held segment is tested against the other segments where they are, on the search's rasters: cutouts and rim marks against each other, and whether every number beside a cutout still has a position. Numbers are not tested against each other, nor is the disc tested for holding together, and only conflicts that involve the held segment count. A segment past the cutout limit, or running into its own rim mark, is red all round. The drop is judged by exact distances alone.

**Mesh.** Raised shapes never overlap cutouts, so the solid is assembled directly from 2D polygons without 3D boolean operations, and is checked to be closed before export.

Design decisions are recorded in [`decisions/`](decisions/README.md).

## Development

```sh
make                      # check: gofmt, go vet and go test; takes a few minutes
make fmt                  # apply gofmt
make ui-smoke             # headless browser test; Node 22+, Chromium. SHOTS=dir keeps its screenshots
make screenshots          # regenerate docs/images; also needs ImageMagick
make verify               # check, ui-smoke and screenshots
make drag-perf            # Firefox frame times for rim drags; options in ARGS
make bench                # layout benchmark, to compare search changes
make specimen             # draw the font to /tmp/font.svg, or to FONT_SPECIMEN
```

## Limitations

- Defaults are still being tuned against test prints; print the test coupon to calibrate for your printer, filament and pencil.
- No frame model; set the rim number distance and marker angle to match yours.
- With numbers in order around the disc, rim band art must clear the widest rim mark any number needs, even if its segment ends up with a shorter one.
- The "peak fill" check that fails a layout early counts cutouts only, so an overfull rim band is found by the slower search.
- STL only, no 3MF or per-colour bodies.
- In Firefox, dragging a rim number on a drawing with many parts may freeze the page until the mouse is released. Chromium-based browsers do not.
- Tongue warnings consider only tongues narrower than the min neck and wrapped by one connected cutout. Review the disc view.
- Layout is a randomized search. "No layout found after N attempts" does not prove that none exists; "cannot both fit" and "no arrangement of angles fits" mean none does at the current size and cuts, to the resolution of the raster. Crowded drawings take several seconds.
- The least bad layout is a heuristic too: another seed may leave fewer segments in the way. Rotations can be dragged or typed; the numbers beside cutouts cannot be moved by hand.

## License

[MIT](LICENSE). The two dependencies are permissively licensed: [go.clipper](https://github.com/ctessum/go.clipper) under the Boost Software License 1.0 and [go-earcut](https://github.com/rclancey/go-earcut), a port of Mapbox's earcut, under the ISC license.
