//go:build darwin

package platform

import (
	"time"

	"github.com/gogpu/gogpu/internal/platform/darwin"
	"github.com/gogpu/gpucontext"
)

// SetRawMouseMotion implements RawMouseMotionController. While raw motion is
// on and the cursor lock is engaged, the locked-mode deltas come from IOKit
// HID; see macRawMotion.
func (dw *darwinPlatformWindow) SetRawMouseMotion(enabled bool) {
	if dw.owner != nil {
		dw.owner.setRawMouseMotion(enabled)
	}
}

// RawMouseMotion implements RawMouseMotionController.
func (dw *darwinPlatformWindow) RawMouseMotion() bool {
	if dw.owner == nil {
		return false
	}
	dw.owner.rawMu.Lock()
	defer dw.owner.rawMu.Unlock()
	return dw.owner.raw.requested
}

// RawMouseMotionSupported implements RawMouseMotionController. It is true
// when IOKit HID loads and the user has not denied the Input Monitoring
// permission. When the permission has not been asked for yet, macOS asks the
// first time raw motion is engaged; until it is granted (and the app
// relaunched), the locked-mode deltas stay the accelerated NSEvent ones.
func (dw *darwinPlatformWindow) RawMouseMotionSupported() bool {
	return darwin.HIDAvailable() && !darwin.HIDAccessDenied()
}

// setRawMouseMotion records the request and opens or closes the HID manager
// on the main thread.
func (w *darwinWindow) setRawMouseMotion(enabled bool) {
	w.rawMu.Lock()
	w.raw.requested = enabled
	w.rawMu.Unlock()
	if darwin.IsMainThread() {
		w.syncRawMotion()
		return
	}
	if err := darwin.PerformOnMain(w.syncRawMotion, false); err != nil {
		loggerPtr.Load().Warn("gogpu: raw mouse motion not applied", "enabled", enabled, "error", err)
	}
}

// syncRawMotion opens the HID manager while raw motion is asked for and the
// cursor lock is engaged, and closes it otherwise. Main thread only.
func (w *darwinWindow) syncRawMotion() {
	w.lockMu.Lock()
	engaged := w.lock.engaged
	w.lockMu.Unlock()
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	w.raw.sync(engaged, w.setHIDMouse)
}

// setHIDMouse opens or closes the window's HID manager; called by
// macRawMotion.sync with rawMu held. The HID callbacks run on the main
// thread from the run loop, never while this runs, so they cannot wait on
// rawMu here.
func (w *darwinWindow) setHIDMouse(open bool) bool {
	if !open {
		w.hidMouse.Close()
		w.hidMouse = nil
		return true
	}
	m, err := darwin.OpenHIDMouse(w.hidValue)
	if err != nil && !w.hidWarned {
		// Once per window: the open is tried again at every engage.
		w.hidWarned = true
		if m == nil {
			loggerPtr.Load().Warn("gogpu: raw mouse motion unavailable, using accelerated deltas", "error", err)
		} else {
			loggerPtr.Load().Warn("gogpu: raw mouse motion partly unavailable", "error", err)
		}
	}
	if m == nil {
		return false
	}
	w.hidMouse = m
	return true
}

// rawClock returns the time on the clock of macRawMotion: seconds since the
// window was created, monotonic.
func (w *darwinWindow) rawClock() float64 {
	return time.Since(w.startTime).Seconds()
}

// hidValue records one HID value. Called on the main thread from the run
// loop, while the event pump waits for or fetches the next NSEvent.
func (w *darwinWindow) hidValue(usagePage, usage uint32, relative bool, value int64) {
	now := w.rawClock()
	w.rawMu.Lock()
	w.raw.value(usagePage, usage, relative, value, now)
	w.rawMu.Unlock()
}

// rawMotion returns the locked-mode delta of a mouse NSEvent when it comes
// from HID, and whether it does: when HID reports the motion, the NSEvent
// deltas must not be reported. Called on the main thread with eventMu held.
func (w *darwinWindow) rawMotion() (dx, dy float64, moved, fromHID bool) {
	now := w.rawClock()
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	if !w.raw.reportsRaw(now) {
		return 0, 0, false, false
	}
	dx, dy, moved = w.raw.take()
	return dx, dy, moved, true
}

// flushRawMotion reports the HID motion that no mouse NSEvent has reported
// yet, at the end of the event pump. Called on the main thread with eventMu
// held.
func (w *darwinWindow) flushRawMotion() {
	w.rawMu.Lock()
	dx, dy, moved := w.raw.take()
	w.rawMu.Unlock()
	if !moved {
		return
	}
	ev := w.createPointerEvent(gpucontext.PointerMove, gpucontext.ButtonNone,
		darwin.EventInfo{LocationX: w.pointerX}, w.pointerY)
	ev.DeltaX = dx
	ev.DeltaY = dy
	w.dispatchPointerEvent(ev)
}

// Verify RawMouseMotionController interface compliance.
var _ RawMouseMotionController = (*darwinPlatformWindow)(nil)
