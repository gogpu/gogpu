//go:build darwin

package platform

import (
	"sync/atomic"

	"github.com/gogpu/gogpu/internal/platform/darwin"
	"github.com/gogpu/gpucontext"
)

// cursorModeOwner is the window whose locked or confined cursor mode is in
// effect, or nil. The cursor is one per process, and so are its association
// with the mouse and its hide count, so at most one window owns it: the key
// window. Every mouse moved or dragged event goes to it first (see
// cursorModeMotion), whichever window the event loop hands the event to:
// PollEvents gives every event to the first window, WaitEvents to the window
// under the cursor, and a confined cursor that strays over another of our
// windows must still be brought back. Set on the main thread.
var cursorModeOwner atomic.Pointer[darwinWindow]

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
	owns := w.lock.engaged || w.lock.confining()
	w.lockMu.Unlock()

	if owns {
		cursorModeOwner.Store(w)
	} else {
		cursorModeOwner.CompareAndSwap(w, nil)
	}
	// Raw motion follows the lock. It is opened before the cursor is hidden
	// and dissociated: the first open makes macOS ask for the Input
	// Monitoring permission, and the user must be able to answer.
	w.syncRawMotion()
	switch action {
	case macLockEngage:
		w.engageCursorLock()
	case macLockRelease:
		w.releaseCursorLock(unlocked)
	}
	if unlocked {
		// The next lock saves the cursor position anew.
		w.lockRestoreValid = false
	}
}

// engageCursorLock hides the cursor, warps it to the content center (so
// that clicks land in the window) and dissociates it from the mouse, as
// GLFW does for GLFW_CURSOR_DISABLED.
func (w *darwinWindow) engageCursorLock() {
	from := darwin.MouseLocation()
	var content darwin.NSRect
	if w.window != nil {
		content = w.window.ContentScreenRect()
	}
	// Saved on the first engage of a lock only, relative to the content
	// area: engaging again after a focus round trip keeps the position from
	// before the lock, and it follows the window if it moved meanwhile.
	if !w.lockRestoreValid && content.Size.Height > 0 {
		w.lockRestoreX, w.lockRestoreY = toContent(from.X, from.Y,
			content.Origin.X, content.Origin.Y, content.Size.Height)
		w.lockRestoreValid = true
	}
	darwin.HideCursor()
	if content.Size.Width > 0 && content.Size.Height > 0 {
		center := darwin.NSPoint{
			X: content.Origin.X + content.Size.Width/2,
			Y: content.Origin.Y + content.Size.Height/2,
		}
		at := darwin.SystemUptime()
		w.lockMu.Lock()
		w.lock.engagedAt(center.X, center.Y)
		w.lockMu.Unlock()
		if err := darwin.WarpCursor(darwin.CocoaToGlobal(center)); err == nil {
			w.lockMu.Lock()
			w.lock.noteWarp(center.X-from.X, from.Y-center.Y, at)
			w.lockMu.Unlock()
		}
	}
	if err := darwin.AssociateMouseAndCursor(false); err != nil {
		loggerPtr.Load().Warn("gogpu: cursor lock failed", "error", err)
	}
}

// recenterCursorLock warps the locked cursor to the content center again
// after the window moved or resized (fullscreen transitions included).
// Called from pollEvents on the main thread.
func (w *darwinWindow) recenterCursorLock() {
	w.lockMu.Lock()
	engaged := w.lock.engaged
	w.lockMu.Unlock()
	if !engaged || w.window == nil {
		return
	}
	center := w.window.ContentCenter()
	if center == (darwin.NSPoint{}) {
		return
	}
	at := darwin.SystemUptime()
	w.lockMu.Lock()
	moved := w.lock.recenter(center.X, center.Y, at)
	w.lockMu.Unlock()
	if moved {
		_ = darwin.WarpCursor(darwin.CocoaToGlobal(center))
		// As on engage: dissociating again ends the pause in mouse events
		// that follows a warp, and keeps the cursor still.
		_ = darwin.AssociateMouseAndCursor(false)
	}
}

// suspendCursorLock releases the lock or the confinement while an app-modal
// panel runs (suspended true) and brings it back afterwards. A modal panel
// runs its own event loop, so pollEvents cannot see the focus change, and the
// panel would otherwise have a hidden cursor that does not move, or one that
// cannot reach it. Main thread only.
func (w *darwinWindow) suspendCursorLock(suspended bool) {
	w.lockMu.Lock()
	w.lock.suspended = suspended
	w.lockMu.Unlock()
	w.syncCursorLock()
}

// releaseCursorLock associates the cursor with the mouse again and shows
// it. On unlock (not on focus loss) the cursor goes back to where it was
// before the lock, relative to the content area.
func (w *darwinWindow) releaseCursorLock(restore bool) {
	if restore && w.lockRestoreValid && w.window != nil {
		content := w.window.ContentScreenRect()
		if content.Size.Height > 0 {
			x, y := fromContent(w.lockRestoreX, w.lockRestoreY,
				content.Origin.X, content.Origin.Y, content.Size.Height)
			_ = darwin.WarpCursor(darwin.CocoaToGlobal(darwin.NSPoint{X: x, Y: y}))
		}
	}
	// After the warp: re-association also ends the short pause in mouse
	// events that follows a warp.
	if err := darwin.AssociateMouseAndCursor(true); err != nil {
		loggerPtr.Load().Warn("gogpu: cursor unlock failed", "error", err)
	}
	darwin.UnhideCursor()
}

// ownsEvent reports whether event belongs to this window, so that its
// location is in this window's coordinates.
func (w *darwinWindow) ownsEvent(event darwin.ID) bool {
	nsWin := darwin.GetEventWindow(event)
	return !nsWin.IsNil() && w.window != nil && w.window.NSID() == nsWin
}

// cursorModeMotion hands a mouse moved or dragged event to the window that
// owns the locked or confined cursor (see cursorModeOwner), and returns true
// when that window handled it: handleEvent then does nothing more with the
// event. It runs before handleEvent drops events outside every window of
// ours, which in the confined mode are the ones that find the cursor
// outside. Called from handleEvent on the main thread with w.eventMu held.
func (w *darwinWindow) cursorModeMotion(event darwin.ID, eventType darwin.NSEventType) bool {
	switch eventType {
	case darwin.NSEventTypeMouseMoved, darwin.NSEventTypeLeftMouseDragged,
		darwin.NSEventTypeRightMouseDragged, darwin.NSEventTypeOtherMouseDragged:
	default:
		return false
	}
	owner := cursorModeOwner.Load()
	if owner == nil {
		return false
	}
	if owner != w {
		// Everything runs on the main thread, and w's lock is never taken
		// while owner's is held, so this cannot deadlock.
		owner.eventMu.Lock()
		defer owner.eventMu.Unlock()
	}
	return owner.confineMotion(event) || owner.reportLockedMotion(event)
}

// confineMotion handles a mouse moved or dragged event in the confined mode,
// and returns false when the mode is not in effect. macOS has no native
// confinement, so this is done as SDL does it: when [NSEvent mouseLocation]
// is outside the content area, the cursor is warped to the nearest point
// inside. The reported position is the event's own location (or, for an
// event of another window or of none, the cursor's), clamped to the content
// area, so that a stale event queued before the warp cannot report a
// position outside, nor a PointerLeave.
func (w *darwinWindow) confineMotion(event darwin.ID) bool {
	w.lockMu.Lock()
	confining := w.lock.confining()
	w.lockMu.Unlock()
	if !confining || w.window == nil {
		return false
	}
	content := w.window.ContentScreenRect()
	width, height := content.Size.Width, content.Size.Height
	cursor := darwin.MouseLocation()
	cursorX, cursorY := toContent(cursor.X, cursor.Y, content.Origin.X, content.Origin.Y, height)

	x, y := cursorX, cursorY
	var info darwin.EventInfo
	if w.ownsEvent(event) {
		info = darwin.GetEventInfo(event)
		x, y = info.LocationX, height-info.LocationY
		w.modifiers = extractModifiers(info.ModifierFlags)
	}
	if cx, cy, outside := clampToContent(cursorX, cursorY, width, height); outside {
		tx, ty := fromContent(cx, cy, content.Origin.X, content.Origin.Y, height)
		if err := darwin.WarpCursor(darwin.CocoaToGlobal(darwin.NSPoint{X: tx, Y: ty})); err == nil {
			// A warp pauses mouse events for a moment; re-association ends
			// it, so the cursor does not stick at the edge.
			_ = darwin.AssociateMouseAndCursor(true)
			x, y = cx, cy
		}
	}
	x, y, _ = clampToContent(x, y, width, height)
	info.LocationX = x
	w.pointerX, w.pointerY = x, y
	w.mouseInWindow = true
	ev := w.createPointerEvent(gpucontext.PointerMove, gpucontext.ButtonNone, info, y)
	w.dispatchPointerEvent(ev)
	return true
}

// reportLockedMotion reports a mouse moved or dragged event as a locked-mode
// PointerMove while the lock is engaged. The cursor does not move, so the
// motion comes from the event's deltaX/deltaY, which carry the system's
// pointer acceleration, or, with raw motion, from the HID values summed
// since the last report. It returns false when the lock is not engaged.
// The deltas are the mouse's motion wherever the event lands, so an event of
// another window, or of none, still counts; its location is not this
// window's, so the last position is kept.
func (w *darwinWindow) reportLockedMotion(event darwin.ID) bool {
	w.lockMu.Lock()
	engaged := w.lock.engaged
	w.lockMu.Unlock()
	if !engaged {
		return false
	}
	info := darwin.EventInfo{LocationX: w.pointerX}
	y := w.pointerY
	if w.ownsEvent(event) {
		info = darwin.GetEventInfo(event)
		y = float64(w.config.Height) - info.LocationY
		w.modifiers = extractModifiers(info.ModifierFlags)
	}
	deltaX, deltaY := darwin.GetMouseDelta(event)
	timestamp := darwin.EventTimestamp(event)
	w.lockMu.Lock()
	// Always taken, so that the pending warps are consumed either way.
	dx, dy, ok := w.lock.motion(deltaX, deltaY, timestamp)
	w.lockMu.Unlock()
	if rdx, rdy, moved, fromHID := w.rawMotion(); fromHID {
		dx, dy, ok = rdx, rdy, moved
	}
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
