# 0007 — Dependencies

- `github.com/bolom009/go-clipper2` rejected: in v1.3.0 `offsetOpenPath` tests a local `delta` that is always zero, so open paths get no end caps.
- `github.com/ctessum/go.clipper` (Clipper 6 port) used behind `internal/geom`.
- `github.com/tdewolff/canvas` rejected for SVG import: about 25 transitive modules, and unsupported elements are dropped silently. `internal/svgimport` is a small parser that warns instead.
- `github.com/rclancey/go-earcut` triangulates; meshes are checked to be closed.
