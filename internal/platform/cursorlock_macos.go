package platform

// macCursorLock is the locked cursor mode of a macOS window, kept free of
// AppKit calls so that it is tested on every platform; platform_darwin.go
// applies its actions.
//
// The lock is engaged while the cursor mode is locked (1) and the window is
// the key window: the cursor is hidden, warped to the content center and
// dissociated from the mouse (CGAssociateMouseAndMouseCursorPosition), so it
// stays put while mouse events keep reporting motion in deltaX/deltaY, as
// GLFW and SDL do. It is released on unlock and on focus loss, and engaged
// again on focus gain.
//
// macOS has no native confinement, so the confined mode (2) is done as SDL
// does it: while the window is key, a mouse event that finds the cursor
// outside the content area warps it back to the nearest point inside (see
// clampToContent).
type macCursorLock struct {
	mode      int  // requested cursor mode (0 normal, 1 locked, 2 confined)
	focused   bool // the window is the key window
	suspended bool // an app-modal panel (file dialog) is running
	engaged   bool // the native lock is in effect

	// centerX/centerY is where the cursor was last warped to, the content
	// center in Cocoa screen coordinates, while engaged.
	centerX, centerY float64

	// warps are the warps not yet taken out of the event deltas: Cocoa folds
	// a warp into the deltaX/deltaY of the next mouse event (GLFW's
	// cursorWarpDelta). Each keeps its time, so that an event from before it
	// (queued before the warp, read after) is not charged with it.
	warps []macWarp
}

// macWarp is one cursor warp: (dx, dy) points, y down, at system uptime at
// (seconds, the clock of NSEvent timestamps), taken just before the warp.
type macWarp struct {
	dx, dy, at float64
}

// macLockAction is the native change that brings the lock in line with the
// cursor mode and focus.
type macLockAction int

const (
	macLockKeep    macLockAction = iota // nothing to do
	macLockEngage                       // hide, warp to center, dissociate
	macLockRelease                      // associate, unhide
)

// update returns the native change for the current mode and focus, and
// records its result.
func (l *macCursorLock) update() macLockAction {
	want := l.mode == 1 && l.focused && !l.suspended
	switch {
	case want == l.engaged:
		return macLockKeep
	case want:
		l.engaged = true
		l.warps = l.warps[:0]
		return macLockEngage
	default:
		l.engaged = false
		return macLockRelease
	}
}

// engagedAt records the content center the cursor was warped to on engage.
func (l *macCursorLock) engagedAt(x, y float64) {
	l.centerX, l.centerY = x, y
}

// recenter returns the warp that keeps the cursor on the content center
// after the window moved or resized while engaged, in Cocoa screen
// coordinates, and records it (center and pending warp). ok is false when the
// lock is not engaged or the center did not move. Without it the frozen
// cursor would stay at the old center, possibly outside the window: its
// mouse events would no longer reach the window and a click would go to
// whatever is under it, as GLFW avoids in windowDidMove/windowDidResize.
func (l *macCursorLock) recenter(x, y, at float64) bool {
	if !l.engaged || (x == l.centerX && y == l.centerY) {
		return false
	}
	// Cocoa y grows upward; the warp is recorded y down.
	l.noteWarp(x-l.centerX, l.centerY-y, at)
	l.centerX, l.centerY = x, y
	return true
}

// noteWarp records that the cursor was warped by (dx, dy) points, y down,
// at system uptime at (seconds, the clock of NSEvent timestamps), sampled
// just before the warp.
func (l *macCursorLock) noteWarp(dx, dy, at float64) {
	l.warps = append(l.warps, macWarp{dx: dx, dy: dy, at: at})
}

// motion returns the locked-mode delta of a mouse event with the given
// deltaX/deltaY and timestamp, less the warps made before it; ok is false
// when nothing moved. Warps made after the event (it was queued before them
// and read after) stay pending for the next event: GLFW would take them out
// of this one, so that this event and the next would jump by the warp in
// opposite directions.
func (l *macCursorLock) motion(deltaX, deltaY, timestamp float64) (dx, dy float64, ok bool) {
	dx, dy = deltaX, deltaY
	kept := l.warps[:0]
	for _, warp := range l.warps {
		if warp.at <= timestamp {
			dx -= warp.dx
			dy -= warp.dy
			continue
		}
		kept = append(kept, warp)
	}
	l.warps = kept
	return dx, dy, dx != 0 || dy != 0
}

// toContent converts a point in Cocoa screen coordinates (y up) to content
// coordinates (y down from the content's top-left corner), for a content
// area whose bottom-left corner is at (originX, originY) and whose height is
// height.
func toContent(x, y, originX, originY, height float64) (cx, cy float64) {
	return x - originX, originY + height - y
}

// fromContent is the inverse of toContent.
func fromContent(cx, cy, originX, originY, height float64) (x, y float64) {
	return originX + cx, originY + height - cy
}

// confining reports whether the confined mode is in effect: confined, key
// window, no modal panel.
func (l *macCursorLock) confining() bool {
	return l.mode == 2 && l.focused && !l.suspended
}

// clampToContent returns the point of a width × height content area nearest
// to (x, y), in content coordinates (points, origin at the top-left corner),
// and whether (x, y) was outside it. The far edges are width-1 and height-1,
// as in SDL, so that the clamped cursor is over the content and not on its
// border, where the window's resize area starts.
func clampToContent(x, y, width, height float64) (cx, cy float64, clamped bool) {
	if width < 1 || height < 1 {
		return x, y, false
	}
	cx = min(max(x, 0), width-1)
	cy = min(max(y, 0), height-1)
	return cx, cy, cx != x || cy != y
}
