# 0036 — Rotations are not locked

Supersedes 0027, and parts of [0022](0022-failed-layouts.md), [0023](0023-turning-by-hand.md), 0029 and 0030.

**Behaviour.** No rotation is locked. **Lay out** and **Reroll** discard every angle and search afresh. Turning a segment, by dragging, typing or stepping, changes the current layout only. Angle fields are disabled without a layout. A valid layout gives way to a failed one, or to smaller digits, like any other; Undo restores it.

**Unchanged.** Settings changes, suppressing and restoring still keep the layout and its rotations. A suppressed number still returns to its last rotation if that works.

**Why.** Locks got in the way more than they helped: dragging locked implicitly, so a later **Lay out** was constrained by angles the operator no longer wanted.

**Compatibility.** The `locked` field in saved projects is ignored.
