# CLAUDE.md

Go program with a browser UI that turns SVG art into 3D-printable doodle discs. See `README.md` for behaviour and architecture, `decisions/` for why.

## Commands

```sh
make serve         # build and run
make               # check: gofmt, vet, tests; a few minutes, as pipeline tests run real layouts
make ui-smoke      # run after changing internal/server or web/; SHOTS=dir keeps screenshots
make screenshots   # regenerate the README images; see Screenshots
make verify        # check, ui-smoke and screenshots
make drag-perf     # Firefox frame times for rim drags; ARGS=--headed needs its window kept visible
make bench         # layout benchmark; before and after search changes
```

## README settings

`README.md` documents settings under headings under "Parameters" named after the settings panel's groups (the `group` tag in `project.Params`), in the panel's order. Keep it so: put each setting under its group, and follow any change of group, group name or order.

## Screenshots

The images in `docs/images` must stay current. Any code change that modifies the appearance of the web app or the way it generates discs (UI, styling, disc preview, default parameters, SVG import, splitting, layout, lettering and the like) must run `scripts/screenshots.mjs` and commit the changed images with it. Check the new images by looking at them.

The script is repeatable on one machine: if the pictures did not change, `git status` stays clean. A different Chromium, ImageMagick or system font can change the bytes without any change to the app.

## Layout

`cmd/doodledisc`, `internal/{project,svgimport,geom,segment,font,layout,mesh,pipeline,server}`, UI in `internal/server/web` (embedded; vanilla JS, no build step), sample art in `testdata/`. The browser scripts share `scripts/browser.mjs`.

Dependencies: `github.com/ctessum/go.clipper`, `github.com/rclancey/go-earcut`. Nothing else.

## Invariants

- Millimetres, origin at disc centre, y up. SVG input is flipped on import.
- Disc geometry = paper geometry rotated by `-angle`. Cutouts, numbers and rim marks all follow this.
- Dimensions, printer settings and user-facing tuning go in `project.Params`. Its struct tags drive defaults, validation ranges and the settings UI, so a new field needs no UI code. Search heuristics may stay as package constants.
- Use `Project.Effective()` for anything drawn from a stored layout: digits may have been auto-shrunk.
- Layout is deterministic for a given project and seed. Parallel restarts run in fixed batches, including those of `layout.Compromise`.
- A settings change keeps the layout (`applyParams` in `app.js`, `State.Adjust`), as do a wheel resize (`settleResize`, which scales the number positions too), suppressing and restoring, moving or removing a cut, and merging or separating numbers (`editInPlace`; `State.seat` turns only the numbers joining; a moved stroke cut takes its anchors along, `moveAnchors`), reordering the list with numbers in order around the disc (`reorder` in `app.js`, which leaves the angles in their places), and a new cut (`State.Cut`; numbers split off, by a cut or `regroup`, are listed after their parent and copy its rotation and label positions, so `seat` leaves them there). Other edits to the drawing or split clear it.
- New cuts are made by `/api/cut` (`segment.Cut`), which divides numbers by what stays joined and lists each new one after its parent; adding them to the project and calling `/api/view` does not. Nothing else regroups pieces by joins.
- A stored layout may be invalid (`State.Placed` without `State.Laid`), with overlapping cutouts: show it, never export it.
- A fault of the split that `Verify` would report again appears once, as the split issue with a disc area (`showFaultsOnDisc`). A new split error needs a `Region` and, if `Verify` sees it too, a case there.
- Failure messages pass segment numbers as `segNo`, so they can follow the renumbering of a failed layout.
- `Layout` ignores stored angles; there are no rotation locks. Only `layout.Clearance` holds items at an angle (`Item.held`), with their `source`, rasters and number boxes pre-turned by the off-grid remainder.
- `Project.Failure` is valid only for the `LayoutKey` stored with it. Anything new that a layout depends on belongs in that key.
- In the UI, anything holding a segment number must follow it by anchors across a new view (`sameSegment`).
- Dragging a rim mark and typing or stepping an angle are one operation (`turn` in `app.js`, `State.Adjust`), and drags and steps share one preview (`turning`); a step waits in `stepped` until it pauses. `layout.Clearance` only guides the drag; never refuse a drop on it. On the preview disc, everything that turns with a segment carries `data-segment`.
- No SVG masks or filters on anything redrawn during a drag: Firefox can freeze on them. Check drag changes in a real Firefox window; Chromium and headless runs do not show it.
- The raster in `layout/bitmap.go` must stay conservative; `layout.Verify` checks exact distances independently.
- A number's cutout must be one polygon (`segment.Check`, `apart`). Layout still takes several, to show a failed layout.
- SVG strokes have no width (0042): a stroke element is a line, and only the pen allowance and print compensation size its slot.
- Raised features are one uniform stroke, a whole number of nozzle widths, with rounded ends.
- Cutouts and cutout numbers reach at most `Derived().CutRadius`; past `ArtRadius` (`layout.inBand`) they must clear every rim mark. Apply rim tests only to such shapes, so that inner drawings lay out unchanged. Search, `arrange`, `Compromise`, `Clearance` and `Verify` must agree.
- Meshes must pass `mesh.CheckClosed`. Do not move vertices between building walls and faces.
- Cut anchors, segment anchors and suppressed parts are stored in source coordinates.
- Suppressed (`Hidden`) pieces stay in `State.Pieces` but belong to no group. Anything placing art on the disc must work from groups. Their numbers wait in `Project.Suppressed`; `segment.SortNumbers` moves numbers between it and `Segments`, so the UI only edits `Hidden`. Code that clears placements in the UI must cover both (`numbersOf`).
- Layout may reorder `Project.Segments` (numbers in order around the disc); do not hold segment indexes across it.
- A change to parameter names breaks saved projects and `-defaults` files.
