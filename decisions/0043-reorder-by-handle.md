# 0043 — Shapes trade numbers by dragging in the list

Extends 0018 and [0023](0023-turning-by-hand.md).

**Behaviour.** Each number in the list has a drag handle, in place of the up and down buttons. With numbers in order around the disc, dragging in a layout moves the shape to another place in the list while every angle stays with its number: the shapes in between shift by one. Numbers beside cutouts are placed again where they no longer work. With the setting off, reordering discards the layout, as before.

**Why.** Which shape is drawn when matters, also on discs numbered in order. Keeping the angles keeps the order around the disc. The collisions this causes are expected, shown as for a typed angle, and repaired by hand.
