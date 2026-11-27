# 0024 — Art may use the rim number band

Replaces the rule that every cutout and cutout number stays inside the art radius, which no earlier decision recorded. Extends 0012: the rim number distance now bounds cutouts too. Extends [0022](0022-failed-layouts.md): crowding any rim mark ranks where colliding rim numbers did. 0013 still holds, as the inner art area is unchanged.

**Two radii.** `ArtRadius` is now the inner area: import, auto-fit and split suggestions keep to it. `CutRadius` is as far as cutouts and cutout numbers may reach.

**Cutout limit** (working assumption, to be confirmed): disc radius minus `rimReserve`, so the outer strip stays clear for the frame, and no closer to the edge than the min web. It is one expression in `project.Params.Derived`. An explicit `maxArtRadius` sets both radii, so projects that limited their art keep the limit. No parameter was renamed; three labels changed.

**Clearance.** In the band, cutouts and cutout numbers keep `numberGap` from every segment's rim mark. Another segment's mark excludes relative rotations, tabulated like other collisions. A segment's own mark turns with it, so running into it is an error of the split, reported before layout. Where numbers run around the disc, the search keeps clear of the union of the marks of every digit count, since a shorter number draws its arrows closer in; verification uses the numbers actually assigned.

**Inner drawings are unaffected.** Every new test applies only to shapes reaching past the inner area; inside it a rim mark is always at least `artMargin` away, which is validated to be at least the number gap. For the same reason a number may enter the band only if its cutout does: otherwise inner layouts would change.

**Demand.** The chart adds rim marks at radii where cutouts reach the band, but the peak that fails a layout counts cutouts only, as the marks' raster overstates them.
