# Font work per frame (U5 measurement, U5-fix local carry)

The roadmap item says gg parses font tables and outlines again each frame. Measured in Studio on gg v0.52.9, that is only true of frames that repaint:

- An unchanged frame does no font work.
- A repaint does font work for every label in its layer, even if one changed. That work is 61% of the CPU time of a GPU repaint in the 3D view and 39% in Screen, and about 81% on the CPU layer.

In the 3D view (27 labels, 501 characters) a GPU repaint read the table directory 185 times, always for spaces, and decoded 1,053 Coverage and ClassDef tables, of which 24 are distinct.

## Patch

TrogonEngine/canvas (the gg fork) branch `perf/text-table-reuse` carries three commits on v0.52.9 with the TrogonEngine module path:

- bb960b9: outlines come from the tables the parsed font holds. A font other than the first in a collection also gets its own outlines. Before, it got those of the first font.
- 5e85d9c: each Coverage and ClassDef table is decoded once per shaper. A truncated table is ignored; it used to crash the shaper.
- 199d1b9: the glyph mask atlas remembers glyphs without pixels.

Medians of 8 interleaved runs on a busy machine, so trust the allocations more than the times:

| Repaint | CPU ms before | CPU ms after | Allocations before | Allocations after |
|---|---|---|---|---|
| GPU, 3D | 3.4 | 1.7 | 25,083 | 4,660 |
| GPU, Screen | 5.8 | 3.7 | 28,980 | 8,275 |
| CPU layer, 3D | 26.4 | 24.7 | 85,570 | 38,776 |
| CPU layer, Screen | 50.1 | 43.6 | 156,330 | 70,630 |

Both views render the same pixels as before on the GPU, the CPU layer and offscreen.

## Left for M7.2

- `text.Draw` has no mask cache. One would make the CPU layer about 6 times faster, but only the CPU fallback and offscreen rendering use it.
- The ui fork shapes each label three times per GPU repaint.
- gg draws glyph masks from the first atlas page only, so a second page would draw wrong glyphs. Studio uses under 200 of the roughly 8,000 masks a page holds. Found by reading the code, not reproduced.
