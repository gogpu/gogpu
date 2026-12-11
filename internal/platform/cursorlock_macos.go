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
// again on focus gain. The confined mode (2) has no macOS equivalent and is
// treated as normal.
type macCursorLock struct {
	mode    int  // requested cursor mode (0 normal, 1 locked, 2 confined)
	focused bool // the window is the key window
	engaged bool // the native lock is in effect

	// warpX/warpY is the warp to the content center not yet taken out of
	// the event deltas (points, y down): Cocoa folds a warp into the deltaX/
	// deltaY of the next mouse event (GLFW's cursorWarpDelta).
	warpX, warpY float64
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
	want := l.mode == 1 && l.focused
	switch {
	case want == l.engaged:
		return macLockKeep
	case want:
		l.engaged = true
		l.warpX, l.warpY = 0, 0
		return macLockEngage
	default:
		l.engaged = false
		return macLockRelease
	}
}

// noteWarp records that the cursor was warped by (dx, dy) points, y down.
func (l *macCursorLock) noteWarp(dx, dy float64) {
	l.warpX += dx
	l.warpY += dy
}

// motion returns the locked-mode delta of a mouse event with the given
// deltaX/deltaY, less the pending warp; ok is false when nothing moved.
func (l *macCursorLock) motion(deltaX, deltaY float64) (dx, dy float64, ok bool) {
	dx, dy = deltaX-l.warpX, deltaY-l.warpY
	l.warpX, l.warpY = 0, 0
	return dx, dy, dx != 0 || dy != 0
}
