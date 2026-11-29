# 0038 — A new cut keeps the layout

Supersedes parts of [0022](0022-failed-layouts.md) and 0029. Extends 0031. Superseded in part by 0040.

**Behaviour.** Adding a cut to a laid-out drawing keeps every rotation. Each number the cut splits off is listed right after the one it came off, with the same rotation; the operator turns them apart. Until then their rim marks coincide, so the layout shows in conflict and cannot be exported. Number positions are placed again only where they no longer work. Suppressed numbers keep their rotations. The halves of a cut filled shape are listed the same way, with or without a layout.

Removing or moving a cut still discards the layout. (Superseded by 0040.)

**Why.** Discarding every angle threw away the operator's work for a local edit. Keeping them:

- makes it easy to clip small features off a shape and suppress them;
- lists new shapes next to the one they came from;
- lets a shape that is hard to lay out be cut at the problem point, and the problem part turned away on its own.

The new number is not seated in a free rotation: that would choose for the operator and move it away from its neighbour.
