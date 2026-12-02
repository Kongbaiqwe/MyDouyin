package app

import (
	"testing"
)

func TestHGOrbitLayoutNoOverlapAndPortraitAspect(t *testing.T) {
	sizes := [][2]float32{
		{960, 620},
		{1100, 760},
		{1280, 820},
		{1440, 900},
		{1680, 1050},
	}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		rects := hgOrbitLayout(w, h)
		if len(rects) != hgOrbitRing {
			t.Fatalf("%gx%g: expected %d cards, got %d", w, h, hgOrbitRing, len(rects))
		}
		hx, hy, hw, hh := hgOrbitHubRect(w, h)
		hub := orbitCardRect{x: hx, y: hy, w: hw, h: hh}
		for i, r := range rects {
			if r.x < contentLeft || r.y < 56 || r.x+r.w > w-contentLeft || r.y+r.h > h-16 {
				t.Fatalf("%gx%g card %d out of bounds: %+v", w, h, i, r)
			}
			// Every Hongguo orbit poster is 3:4 portrait.
			if ratio := r.w / r.h; ratio < 0.72 || ratio > 0.78 {
				t.Fatalf("%gx%g card %d aspect ratio %.3f not 3:4", w, h, i, ratio)
			}
			if r.x < hub.x+hub.w && r.x+r.w > hub.x && r.y < hub.y+hub.h && r.y+r.h > hub.y {
				t.Fatalf("%gx%g card %d overlaps hub: card=%+v hub=%+v", w, h, i, r, hub)
			}
			for j := i + 1; j < len(rects); j++ {
				o := rects[j]
				if r.x < o.x+o.w && r.x+r.w > o.x && r.y < o.y+o.h && r.y+r.h > o.y {
					t.Fatalf("%gx%g card %d overlaps card %d: %+v vs %+v", w, h, i, j, r, o)
				}
			}
		}
		// Left wing (0..3) sits strictly left of right wing (4..7).
		for i := range hgOrbitWing {
			for j := hgOrbitWing; j < hgOrbitRing; j++ {
				if rects[i].x+rects[i].w > rects[j].x {
					t.Fatalf("%gx%g left wing card %d crosses right wing card %d", w, h, i, j)
				}
			}
		}
	}
}
