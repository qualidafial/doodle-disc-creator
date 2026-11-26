# Decisions

- 0001 — Go single binary with an embedded vanilla-JS browser UI; stateless API, the browser holds the project
- 0002 — Target FDM printing (0.4 mm nozzle, PLA/PETG), exporting binary STL
- 0003 — SVG strokes become slots and fills become openings, each grown by the pen allowance
- 0004 — [Closed loops are split across numbers; the split is suggested automatically and edited in the browser](0004-splitting.md) (Superseded in part by 0011)
- 0005 — Every dimension, printer setting and user-facing tuning value is a parameter
- 0006 — [Layout uses a conservative polar bitmap with randomized restarts and eviction](0006-layout-search.md) (Superseded in part by 0015)
- 0007 — [Own SVG parser; ctessum/go.clipper for geometry](0007-dependencies.md)
- 0008 — Every disjoint cutout is numbered, with a minimum extra distance to other segments' cutouts; all numbers are underlined
- 0009 — Numbers and rim ticks are raised above a flat 1.0 mm base, so one manual filament change colours them
- 0010 — [Rounded uniform-stroke digits, 4 mm by default, auto-shrinking to 3.5 mm on crowded discs](0010-lettering.md)
- 0011 — [Only long, narrow, non-tapering tongues are fragile; corners may come to a point](0011-fragile-tongues.md) (Supersedes part of 0004)
- 0012 — Rim ticks end flush with the disc edge, to line up with the mark on the frame; rim numbers sit 3 mm inside it
- 0013 — Optional direction arrows sit beside the rim numbers, one per cutout number, leaving the art area unchanged; leader lines were rejected as they would have to cross cutouts
- 0014 — Disc exports are named `{drawing}-doodle-disc.{stl,svg}` so they never take the source art's name
- 0015 — [Layout places the most constrained segment first, with forward checking, backtracking and escalating effort](0015-forward-checking.md) (Supersedes part of 0006)
- 0016 — The default disc is 120 mm across, matching the actual disc; the original 100 mm figure was wrong
- 0017 — Pieces do not overlap at cuts by default, as the pen allowance already covers the joins; any overlap on a filled shape runs straight out from the cut face
- 0018 — Numbers run clockwise around the disc by default: layout reserves the longest number's room for every segment, then numbers by rotation. This replaces renumbering a finished layout, which failed when a wider number no longer fitted
