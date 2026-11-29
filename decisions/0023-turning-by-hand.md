# 0023 — Turning a segment by dragging

Extends [0022](0022-failed-layouts.md): its repair by typing an angle can also be done by dragging.

Superseded in part by [0036](0036-no-rotation-locks.md): a drag no longer locks the segment.

**Behaviour.** A rim number or tick on the disc preview can be dragged to a new angle, on a valid or a failed layout. The drop does exactly what typing that angle does: the segment is locked there (to 0.1°), no other rotation changes, numbers that still work stay, conflicts are shown and block export, and the disc view and selection follow their segments. With numbers in order around the disc (0018) the numbers ascend by rotation, so dragging a segment across 0° shifts every number. Every drag locks; a click, or a drop within 0.25° of the start, does nothing.

**No refusal.** Refusing or snapping invalid drops was rejected. A repair may have to pass through a layout that is still invalid, and a failed layout is invalid already.

**Guidance.** While a segment is held, the rim marks the angles likely to conflict in red: cutouts, rim marks (including 0024's rim band) and room for the numbers beside cutouts, judged on the search's raster, and the cutout limit. A red angle may be valid, since the raster is cautious. An angle not in red may still conflict: numbers are not tested against each other, nor the disc for holding together, and a number already at fault in a failed layout is not tracked. The exact check after the drop decides.
