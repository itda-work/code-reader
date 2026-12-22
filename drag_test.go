package main

import (
	"testing"
	"time"
)

// play runs a drag: the pointer goes along path, one look every dragEvery; the
// window is where it was put, or where the system puts it.
func play(path [][2]float64, start dragLook, system func(i int, s *dragLook)) (s dragLook, moves int, ended int) {
	var d drag
	s = start
	s.now = time.Unix(0, 0)
	for i, p := range path {
		s.px, s.py, s.pressed = p[0], p[1], true
		if system != nil {
			system(i, &s)
		}
		move, x, y, on := d.step(s)
		if !on {
			return s, moves, i
		}
		if move {
			s.x, s.y = x, y
			moves++
		}
		s.now = s.now.Add(dragEvery)
	}
	s.pressed = false
	if _, _, _, on := d.step(s); on {
		panic("goes on after the button was let go")
	}
	return s, moves, -1
}

func line(n int, dx, dy float64) (out [][2]float64) {
	for i := range n {
		out = append(out, [2]float64{500 + float64(i)*dx, 690 + float64(i)*dy})
	}
	return out
}

var window = dragLook{x: 100, y: 100, h: 600, top: 875}

func TestDragFollows(t *testing.T) {
	// 60 looks, over the edge to a screen at the left (negative places)
	s, moves, _ := play(line(60, -20, -3), window, nil)
	if s.x != 100-59*20 || s.y != 100-59*3 || moves < 40 {
		t.Errorf("window at %v,%v after %d moves", s.x, s.y, moves)
	}
}

func TestDragLeavesItToTheSystem(t *testing.T) {
	// the system moves the window a little after the pointer
	_, moves, ended := play(line(60, 5, 0), window, func(i int, s *dragLook) {
		if i > 3 {
			s.x = 100 + float64(i-3)*5
		}
	})
	if moves != 0 || ended < 0 {
		t.Errorf("%d moves of our own, ended at %d", moves, ended)
	}
}

func TestPressAloneMovesNothing(t *testing.T) {
	if s, moves, _ := play(line(200, 0, 0), window, nil); moves != 0 || s.x != 100 || s.y != 100 {
		t.Errorf("%d moves to %v,%v", moves, s.x, s.y)
	}
}

func TestDragStaysUnderTheMenuBar(t *testing.T) {
	up := append(line(60, 0, 10), line(60, 0, 0)...)
	s, _, _ := play(up[:60], window, nil)
	if s.y+s.h != 875 {
		t.Errorf("top edge at %v", s.y+s.h)
	}
	// and it is under the pointer again once that comes back down
	back := append(up[:60], [2]float64{500, 650})
	if s, _, _ = play(back, window, nil); s.y != 60 {
		t.Errorf("bottom edge at %v", s.y)
	}
}
