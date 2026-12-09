package platform

import "github.com/gogpu/gpucontext"

// nativeActivityWindow is the one window of an Android NativeActivity: the
// native window the activity holds, which fills the display. It exists with no
// native window, 0x0, until the activity is given one, and loses it at every
// trip to the background.
type nativeActivityWindow struct {
	id       WindowID
	activity *nativeActivity

	// lastScale is the scale PrepareFrame answered last, read on the program
	// thread alone.
	lastScale float64
}

// ID returns the unique window identifier.
func (w *nativeActivityWindow) ID() WindowID { return w.id }

// GetHandle returns (0, ANativeWindow*) while the activity holds a native
// window, or while the app has yet to acknowledge the release of its surface on
// the one being destroyed, and (0, 0) otherwise. wgpu ignores the display
// handle on Android.
func (w *nativeActivityWindow) GetHandle() (instance, window uintptr) {
	return 0, w.activity.handle()
}

// LogicalSize returns the physical size divided by the scale, rounded.
func (w *nativeActivityWindow) LogicalSize() (width, height int) {
	return w.activity.logicalSize()
}

// PhysicalSize returns the native window's size in pixels, 0x0 while the
// activity holds none.
func (w *nativeActivityWindow) PhysicalSize() (width, height int) {
	return w.activity.physicalSize()
}

// ScaleFactor returns the configuration's density over 160, the medium one.
func (w *nativeActivityWindow) ScaleFactor() float64 { return w.activity.scale() }

// PrepareFrame answers the current size and scale, and whether the scale
// changed since the last call.
func (w *nativeActivityWindow) PrepareFrame() PrepareFrameResult {
	scale := w.activity.scale()
	scaleChanged := w.lastScale != 0 && w.lastScale != scale
	w.lastScale = scale
	width, height := w.activity.physicalSize()
	return PrepareFrameResult{
		ScaleChanged:   scaleChanged,
		ScaleFactor:    scale,
		PhysicalWidth:  uint32(width),
		PhysicalHeight: uint32(height),
	}
}

// InSizeMove returns false: Android has no modal resize loop.
func (w *nativeActivityWindow) InSizeMove() bool { return false }

// ShouldClose returns true after Close, and after a finishing activity's
// destruction.
func (w *nativeActivityWindow) ShouldClose() bool { return w.activity.isCloseRequested() }

// SetTitle is a no-op: the window has no title bar.
func (w *nativeActivityWindow) SetTitle(_ string) {}

// SetMinSize is a no-op: the window fills the display.
func (w *nativeActivityWindow) SetMinSize(_, _ int) {}

// SetMaxSize is a no-op: the window fills the display.
func (w *nativeActivityWindow) SetMaxSize(_, _ int) {}

// SetCursor is a no-op: Android shows no cursor for touch.
func (w *nativeActivityWindow) SetCursor(_ int) {}

// SetFrameless is a no-op: the window is always frameless.
func (w *nativeActivityWindow) SetFrameless(_ bool) {}

// IsFrameless returns true: the window has no chrome.
func (w *nativeActivityWindow) IsFrameless() bool { return true }

// SetFullscreen is a no-op: the window always fills the display.
func (w *nativeActivityWindow) SetFullscreen(_ bool) {}

// IsFullscreen returns true: the window always fills the display.
func (w *nativeActivityWindow) IsFullscreen() bool { return true }

// MonitorMetrics returns the size the native window had last, the display's,
// and the window's scale, kept while the activity holds no native window. ok
// is false before the first.
func (w *nativeActivityWindow) MonitorMetrics() (MonitorMetrics, bool) {
	return w.activity.monitorMetrics()
}

// SetHitTestCallback is a no-op: the window has no chrome to hit.
func (w *nativeActivityWindow) SetHitTestCallback(_ func(x, y float64) gpucontext.HitTestResult) {}

// Minimize is a no-op: only the user sends an activity to the background.
func (w *nativeActivityWindow) Minimize() {}

// Maximize is a no-op: the window always fills the display.
func (w *nativeActivityWindow) Maximize() {}

// IsMaximized returns true: the window always fills the display.
func (w *nativeActivityWindow) IsMaximized() bool { return true }

// Close finishes the activity, with ANativeActivity_finish, and marks the
// window to close.
func (w *nativeActivityWindow) Close() { w.activity.requestClose() }

// Show is a no-op: the system shows the activity.
func (w *nativeActivityWindow) Show() {}

// Hide is a no-op: the system shows the activity.
func (w *nativeActivityWindow) Hide() {}

// SetPosition is a no-op: the window fills the display.
func (w *nativeActivityWindow) SetPosition(_, _ int) {}

// SyncFrame is a no-op.
func (w *nativeActivityWindow) SyncFrame() {}

// SetCursorMode is a no-op: Android shows no cursor for touch.
func (w *nativeActivityWindow) SetCursorMode(_ int) {}

// CursorMode returns 0, the normal mode.
func (w *nativeActivityWindow) CursorMode() int { return 0 }

// SetCursorPosition is unsupported.
func (w *nativeActivityWindow) SetCursorPosition(_, _ float64) error {
	return ErrCursorPositionUnsupported
}

// SetModalFrameCallback is a no-op: Android has no modal loops.
func (w *nativeActivityWindow) SetModalFrameCallback(_ func()) {}

// RequestSize is a no-op: the window fills the display.
func (w *nativeActivityWindow) RequestSize(_, _ int) {}

// StartDrag reports the drag canceled at once: Android has no file drag.
func (w *nativeActivityWindow) StartDrag(_ []string, done func(DragResult)) {
	if done != nil {
		done(DragCancelled)
	}
}

// ShowOnScreenKeyboard focuses GoGPUActivity's hidden text field, emptied, and
// shows the keyboard, which types into it. It answers false when the activity
// is no GoGPUActivity, or none is bound.
func (w *nativeActivityWindow) ShowOnScreenKeyboard() bool { return w.activity.showKeyboard(true) }

// HideOnScreenKeyboard hides the keyboard and unfocuses the hidden text field.
func (w *nativeActivityWindow) HideOnScreenKeyboard() { w.activity.showKeyboard(false) }

// Insets answers what covers the window's edges, in DIP, as GoGPUActivity
// last told: zero until it tells, and under a plain NativeActivity.
func (w *nativeActivityWindow) Insets() WindowInsets { return w.activity.windowInsets() }

// Destroy forgets the window, so no more events are queued for it. The native
// window stays the activity's, which releases it when Android takes it back.
func (w *nativeActivityWindow) Destroy() { w.activity.forgetWindow() }
