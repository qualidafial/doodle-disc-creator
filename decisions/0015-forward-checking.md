# 0015 — Forward-checking layout search

Supersedes the search part of [0006](0006-layout-search.md). The raster, the choice among solutions and the piece length limit stand.

**Search.** Every constraint between two segments depends only on their rotation difference, so the colliding differences are tabulated once. Each unplaced segment and number position keeps a bitset of open rotations. A depth-first search places the segment with the fewest left, rejects an angle that empties any set, and backs up when none works. This replaces greedy placement with random eviction.

**Numbers.** All surviving number positions are kept; one compatible choice per cutout is maintained as the search goes. That choice is greedy, so a rejection for it does not count as proof.

**Effort.** Restarts escalate: after the first batch, each batch doubles the angles tried and the backtracks allowed, up to 16 times. Limits are counts rather than time, keeping layouts deterministic.

**Proof.** An excluded pair, a locked collision, or a search that examined every possibility fails at once and says that nothing fits.

**Measured** against the greedy search (`TestLayoutBenchmark`, 100 mm disc):

| | Greedy | Forward checking |
|---|---|---|
| Fixed-position runs solved | 185/280 | 200/280 |
| Mean time solved / failed | 3.4 / 17.6 s | 0.6 / 1.7 s |
| Auto-fit mean size / time | 0.708 / 8.0 s | 0.728 / 2.4 s |
| Mean closest rotation gap | 15.0° | 19.7° |
| Mean number clearance | 4.44 mm | 4.06 mm |

Ten times the restarts solved no additional benchmark case.

On the 120 mm disc (0016) the gap is wider; auto-fit is over the 23 runs the greedy search finished before the benchmark's 60 minute limit:

| | Greedy | Forward checking |
|---|---|---|
| Fixed-position runs solved | 184/290 | 240/290 |
| Mean time solved / failed | 4.0 / 21.6 s | 1.2 / 0.7 s |
| Auto-fit mean size / time | 0.742 / 22.5 s | 0.819 / 2.9 s |
