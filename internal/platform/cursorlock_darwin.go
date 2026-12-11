//go:build darwin

package platform

import (
	"github.com/gogpu/gogpu/internal/platform/darwin"
	"github.com/gogpu/gpucontext"
)

// setCursorMode records the cursor mode and applies the lock on the main
// thread, where AppKit cursor calls belong. CursorMode reports the new mode
// at once.
func (w *darwinWindow) setCursorMode(mode int) {
	w.lockMu.Lock()
	w.lock.mode = mode
	w.lockMu.Unlock()
	if darwin.IsMainThread() {
		w.syncCursorLock()
		return
	}
	if err := darwin.PerformOnMain(w.syncCursorLock, false); err != nil {
		loggerPtr.Load().Warn("gogpu: cursor mode not applied", "mode", mode, "error", err)
	}
}

// cursorMode returns the requested cursor mode.
func (w *darwinWindow) cursorMode() int {
	w.lockMu.Lock()
	defer w.lockMu.Unlock()
	return w.lock.mode
}

// setLockFocus engages or releases the lock as the window becomes or stops
// being the key window. Main thread only.
func (w *darwinWindow) setLockFocus(focused bool) {
	w.lockMu.Lock()
	w.lock.focused = focused
	w.lockMu.Unlock()
	w.syncCursorLock()
}

// syncCursorLock applies the native change macCursorLock.update asks for.
// Main thread only.
func (w *darwinWindow) syncCursorLock() {
	w.lockMu.Lock()
	action := w.lock.update()
	unlocked := w.lock.mode != 1
	w.lockMu.Unlock()
	switch action {
	case macLockEngage:
		w.engageCursorLock()
	case macLockRelease:
		w.releaseCursorLock(unlocked)
	}
}

// engageCursorLock hides the cursor, warps it to the content center (so
// that clicks land in the window) and dissociates it from the mouse, as
// GLFW does for GLFW_CURSOR_DISABLED.
func (w *darwinWindow) engageCursorLock() {
	from := darwin.MouseLocation()
	w.lockRestore = darwin.CocoaToGlobal(from)
	darwin.HideCursor()
	if w.window != nil {
		center := w.window.ContentCenter()
		if err := darwin.WarpCursor(darwin.CocoaToGlobal(center)); err == nil {
			w.lockMu.Lock()
			w.lock.noteWarp(center.X-from.X, from.Y-center.Y)
			w.lockMu.Unlock()
		}
	}
	if err := darwin.AssociateMouseAndCursor(false); err != nil {
		loggerPtr.Load().Warn("gogpu: cursor lock failed", "error", err)
	}
}

// releaseCursorLock associates the cursor with the mouse again and shows
// it. On unlock (not on focus loss) the cursor goes back to where it was
// before the lock.
func (w *darwinWindow) releaseCursorLock(restore bool) {
	if restore {
		_ = darwin.WarpCursor(w.lockRestore)
	}
	// After the warp: re-association also ends the short pause in mouse
	// events that follows a warp.
	if err := darwin.AssociateMouseAndCursor(true); err != nil {
		loggerPtr.Load().Warn("gogpu: cursor unlock failed", "error", err)
	}
	darwin.UnhideCursor()
}

// reportLockedMotion reports a mouse moved or dragged event as a locked-mode
// PointerMove while the lock is engaged. The cursor does not move, so the
// motion comes from the event's deltaX/deltaY, which carry the system's
// pointer acceleration. It returns false when the lock is not engaged.
// Called from handleEvent on the main thread.
func (w *darwinWindow) reportLockedMotion(event darwin.ID, info darwin.EventInfo, y float64) bool {
	w.lockMu.Lock()
	engaged := w.lock.engaged
	w.lockMu.Unlock()
	if !engaged {
		return false
	}
	deltaX, deltaY := darwin.GetMouseDelta(event)
	w.lockMu.Lock()
	dx, dy, ok := w.lock.motion(deltaX, deltaY)
	w.lockMu.Unlock()
	w.pointerX = info.LocationX
	w.pointerY = y
	if ok {
		ev := w.createPointerEvent(gpucontext.PointerMove, gpucontext.ButtonNone, info, y)
		ev.DeltaX = dx
		ev.DeltaY = dy
		w.dispatchPointerEvent(ev)
	}
	return true
}
