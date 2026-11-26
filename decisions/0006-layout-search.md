# 0006 — Layout search

Search part superseded by [0015](0015-forward-checking.md).

**Raster.** Rotation about the disc centre is a shift in polar coordinates. Rasterising each shape once into rows of angular bits makes testing every angle cheap. Cells are padded so the test never under-reports a collision; exact polygon distances verify the result.

**Search.** Greedy placement alone failed on ordinary drawings once numbers were 4 mm tall (auto-fit shrank a test face to 37 % of the art area). Lifting a few competing segments and re-placing them raised that to 74 % and made most restarts succeed.

**Choice.** Restarts run in fixed batches and stop once enough succeed. The finalists with the widest rotation spread are compared on number clarity. Fixed batches keep results deterministic.

**Piece length.** Long arcs at one radius rarely pack, so auto split caps piece length.
