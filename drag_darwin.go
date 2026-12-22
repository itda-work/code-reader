package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

typedef struct {
	int ok;            // there is a window that can be moved
	int pressed;       // the left button is down
	double px, py;     // the pointer, from the bottom left of the first screen
	double x, y, h;    // the window's bottom left corner and height
	double top;        // the highest place for a window on the pointer's screen
} DragState;

static NSWindow *theWindow(void) {
	for (NSWindow *w in [NSApp windows])
		if ([[w className] isEqualToString:@"WailsWindow"]) return w;
	return nil;
}

static DragState dragState(void) {
	__block DragState s = {0};
	dispatch_sync(dispatch_get_main_queue(), ^{
		NSWindow *w = theWindow();
		if (!w || ![w isVisible] || ([w styleMask] & NSWindowStyleMaskFullScreen)) return;
		NSPoint p = [NSEvent mouseLocation];
		NSRect f = [w frame];
		s.ok = 1;
		s.pressed = [NSEvent pressedMouseButtons] & 1;
		s.px = p.x; s.py = p.y;
		s.x = f.origin.x; s.y = f.origin.y; s.h = f.size.height;
		s.top = 1e9;
		for (NSScreen *c in [NSScreen screens])
			if (NSPointInRect(p, [c frame])) s.top = NSMaxY([c visibleFrame]);
	});
	return s;
}

static void dragTo(double x, double y) {
	dispatch_sync(dispatch_get_main_queue(), ^{
		[theWindow() setFrameOrigin:NSMakePoint(x, y)];
	});
}
*/
import "C"

import (
	"sync/atomic"
	"time"
)

// This is the only cgo in the app (internal/core/guard_test.go): the web view
// cannot move the window without a jitter, because it learns where the pointer
// is from events that may be older than the window's last move.

var dragging atomic.Bool

// dragWindow lets the window follow the pointer until the button is let go,
// unless the system does it (#24). It returns at once.
func dragWindow() {
	if !dragging.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer dragging.Store(false)
		var d drag
		for {
			s := C.dragState()
			move, x, y, on := d.step(dragLook{
				pressed: s.ok != 0 && s.pressed != 0, now: time.Now(),
				px: float64(s.px), py: float64(s.py), x: float64(s.x), y: float64(s.y), h: float64(s.h), top: float64(s.top),
			})
			if !on {
				return
			}
			if move {
				C.dragTo(C.double(x), C.double(y))
			}
			time.Sleep(dragEvery)
		}
	}()
}
