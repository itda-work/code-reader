package main

import "time"

const (
	// dragEvery is how often the pointer is looked at.
	dragEvery = 8 * time.Millisecond
	// dragWait is how long the system has to start moving the window itself.
	// It does more than we can (tiling at the screen's edges), so it goes first.
	// macOS 27.2 can refuse every such request (#24).
	dragWait = 80 * time.Millisecond
)

// dragLook is one look at the pointer and the window. Coordinates are the
// system's: from the bottom left of the first screen, up.
type dragLook struct {
	pressed bool
	now     time.Time
	px, py  float64 // the pointer
	x, y, h float64 // the window's bottom left corner, its height
	top     float64 // the highest place for the window's top edge
}

// drag is one drag of the window by its title band.
type drag struct {
	begun  bool
	dx, dy float64   // from the pointer to the window's corner
	px, py float64   // the pointer at the press
	x, y   float64   // the window at the press
	moved  time.Time // when the pointer first moved
	ours   bool      // the system did not take it
}

// step says whether to move the window, to where, and whether to go on.
func (d *drag) step(s dragLook) (move bool, x, y float64, on bool) {
	if !s.pressed {
		return false, 0, 0, false
	}
	if !d.begun {
		*d = drag{begun: true, dx: s.x - s.px, dy: s.y - s.py, px: s.px, py: s.py, x: s.x, y: s.y}
		return false, 0, 0, true
	}
	if !d.ours {
		if s.x != d.x || s.y != d.y {
			return false, 0, 0, false // the system moves it
		}
		if d.moved.IsZero() {
			if s.px == d.px && s.py == d.py {
				return false, 0, 0, true
			}
			d.moved = s.now
		}
		if s.now.Sub(d.moved) < dragWait {
			return false, 0, 0, true
		}
		d.ours = true
	}
	x, y = s.px+d.dx, s.py+d.dy
	if y+s.h > s.top { // not under the menu bar
		y = s.top - s.h
	}
	return x != s.x || y != s.y, x, y, true
}
