# 0022 — Failed layouts are shown and repairable

**Behaviour.** A failed **Lay out** keeps its error message and also stores a complete placement in the project, in place of any earlier layout (Undo restores it). A stored layout that fails verification is shown with its conflicts as errors, instead of being hidden with warnings. Export requires a verified layout.

**Least bad**, compared in order on exact measurements:

1. fewest segments in the way: a set, chosen greedily, that every verification error involves (a disc held too weakly counts as one more);
2. fewest pairs of rim numbers too close, as both numbers become unreadable;
3. least disc area where cutouts are closer than the min web;
4. fewest errors.

Area alone was rejected as the first measure: it prefers many slight overlaps, each needing repair, to one segment that plainly has to be changed.

**Search.** A repair search over the pair tables of 0015 places as many segments as possible clear of each other, displacing placed ones with weights that grow each time, then puts the rest where they overlap least. The forward-checking search and its results are unchanged. Attempts are counted rather than timed and run in fixed batches. Where digits could shrink, it works at the floor and returns to full size if that does no more harm.

**Repair.** Typing an angle keeps every other rotation and places the numbers again by exact distance, moving only those that no longer work, and renumbers when numbers run around the disc. This applies to valid layouts too; before, it discarded the layout. Edits that change cutouts still discard it.

**Success after all.** A least bad layout that passes verification is reported as a success, since the raster is more cautious than verification.

**Not covered.** Auto-fit still keeps the old position when it finds nothing.
