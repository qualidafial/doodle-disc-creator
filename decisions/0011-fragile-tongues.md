# 0011 — Fragile tongues

Supersedes part of [0004](0004-splitting.md).

The first rules cut corners sharper than 120°, flagged any near self-approach and warned about any narrow material. They broke up V shapes, which print and survive well. An inside corner may come to a point. What breaks is a long piece with a cutout going around both sides.

A tongue is now fragile only when all hold:

- one connected cutout wraps its tip;
- it is narrower than the min neck (3 mm);
- its sides diverge by less than the taper angle (15°);
- it is longer than the limit (6 mm).

Auto split and validation share this one test (`segment.Tongues`). Corner splitting remains as a parameter, off by default.
