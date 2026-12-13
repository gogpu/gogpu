//go:build windows

package platform

import (
	"unsafe"

	"github.com/gogpu/gpucontext"
)

// Raw input constants (winuser.h, hidusage.h).
const (
	wmInput     = 0x00FF     // WM_INPUT
	ridInput    = 0x10000003 // RID_INPUT
	ridevRemove = 0x00000001 // RIDEV_REMOVE

	hidUsagePageGeneric  = 0x01 // HID_USAGE_PAGE_GENERIC
	hidUsageGenericMouse = 0x02 // HID_USAGE_GENERIC_MOUSE

	smCXScreen        = 0  // SM_CXSCREEN
	smCYScreen        = 1  // SM_CYSCREEN
	smCXVirtualScreen = 78 // SM_CXVIRTUALSCREEN
	smCYVirtualScreen = 79 // SM_CYVIRTUALSCREEN
)

var (
	procRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData         = user32.NewProc("GetRawInputData")
)

// rawInputDevice is the Win32 RAWINPUTDEVICE structure: 12 bytes on
// windows/386, 16 on windows/amd64 and windows/arm64.
type rawInputDevice struct {
	usUsagePage uint16
	usUsage     uint16
	dwFlags     uint32
	hwndTarget  uintptr
}

// rawInputHeader is the Win32 RAWINPUTHEADER structure. Only its size is
// used, as GetRawInputData's cbSizeHeader; the record itself is parsed by
// parseRawMouse.
type rawInputHeader struct {
	dwType  uint32
	dwSize  uint32
	hDevice uintptr
	wParam  uintptr
}

// rawInputBufferWords sizes the per-window WM_INPUT buffer in uint64 words
// (so that it is 8-byte aligned): 64 bytes, more than a mouse RAWINPUT
// (40 bytes on windows/386, 48 on 64-bit Windows).
const rawInputBufferWords = 8

// SetRawMouseMotion implements RawMouseMotionController. While raw motion is
// on and the cursor is locked, the locked-mode deltas come from WM_INPUT.
func (w *win32Window) SetRawMouseMotion(enabled bool) {
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	w.raw.requested = enabled
	w.raw.sync(w.cursorMode, w.registerRawMouse)
}

// RawMouseMotion implements RawMouseMotionController.
func (w *win32Window) RawMouseMotion() bool {
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	return w.raw.requested
}

// RawMouseMotionSupported implements RawMouseMotionController. Raw input
// exists on every Windows version Go supports.
func (w *win32Window) RawMouseMotionSupported() bool {
	return true
}

// syncRawInput registers or unregisters raw mouse input after a change of
// the cursor mode or of the window's activation.
func (w *win32Window) syncRawInput() {
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	w.raw.sync(w.cursorMode, w.registerRawMouse)
}

// setActive records whether the window is active (WM_ACTIVATE). An inactive
// window keeps its cursor mode but releases the lock and raw input until it
// is active again.
func (w *win32Window) setActive(active bool) {
	w.rawMu.Lock()
	w.raw.inactive = !active
	w.rawMu.Unlock()
}

// endFrameAction ends the wait that a title-bar or frame click started on
// activation (see wmMouseActivate): the window counts as active again and
// the lock is applied. Window thread only.
func (w *win32Window) endFrameAction() {
	w.frameAction = false
	// Deactivated meanwhile: WM_ACTIVATE already left the lock off.
	if active, _, _ := procGetActiveWindow.Call(); active != uintptr(w.hwnd) {
		return
	}
	w.setActive(true)
	if w.cursorMode != 0 {
		w.applyCursorMode(w.cursorMode)
		return
	}
	w.syncRawInput()
}

// isIconic reports whether the window is minimized.
func (w *win32Window) isIconic() bool {
	r, _, _ := procIsIconic.Call(uintptr(w.hwnd))
	return r != 0
}

// isInactive reports whether the window lost activation (see setActive).
func (w *win32Window) isInactive() bool {
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	return w.raw.inactive
}

// rawInputRegistered reports whether raw mouse input is registered for the
// window.
func (w *win32Window) rawInputRegistered() bool {
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	return w.raw.registered
}

// rawInputReports reports whether WM_INPUT reports the locked-mode deltas,
// so that the warp-back WM_MOUSEMOVE must not report them again.
func (w *win32Window) rawInputReports() bool {
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	return w.raw.reportsRaw()
}

// releaseRawInput unregisters raw input for a window being destroyed.
func (w *win32Window) releaseRawInput() {
	w.rawMu.Lock()
	defer w.rawMu.Unlock()
	if w.raw.registered {
		w.registerRawMouse(false)
		w.raw.registered = false
	}
}

// registerRawMouse registers the window for raw input from the generic
// desktop mouse, or removes that registration (RIDEV_REMOVE, which requires
// a nil hwndTarget). Flags 0: WM_INPUT arrives only while the window is in
// the foreground, and the legacy mouse messages keep coming. Called with
// rawMu held.
func (w *win32Window) registerRawMouse(register bool) bool {
	dev := rawInputDevice{usUsagePage: hidUsagePageGeneric, usUsage: hidUsageGenericMouse}
	if register {
		dev.hwndTarget = uintptr(w.hwnd)
	} else {
		dev.dwFlags = ridevRemove
	}
	ret, _, err := procRegisterRawInputDevices.Call(
		uintptr(unsafe.Pointer(&dev)), 1, unsafe.Sizeof(dev))
	if ret == 0 {
		loggerPtr.Load().Warn("gogpu: RegisterRawInputDevices failed",
			"register", register, "error", err)
		return false
	}
	return true
}

// handleRawInput reads a WM_INPUT record into the window's buffer and, while
// raw motion is registered and the cursor locked, reports its motion as a
// locked-mode PointerMove. The caller passes WM_INPUT on to DefWindowProc.
func (w *win32Window) handleRawInput(lParam uintptr) {
	w.rawMu.Lock()
	if !w.raw.registered || w.cursorMode != 1 {
		w.rawMu.Unlock()
		return
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&w.rawBuf[0])), len(w.rawBuf)*8)
	size := uint32(len(buf))
	n, _, _ := procGetRawInputData.Call(lParam, ridInput,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)),
		unsafe.Sizeof(rawInputHeader{}))
	// GetRawInputData returns (UINT)-1 on failure, such as a record larger
	// than the buffer (not a mouse record).
	if n == 0 || n > uintptr(len(buf)) {
		w.rawMu.Unlock()
		return
	}
	m, ok := parseRawMouse(buf[:n], int(unsafe.Sizeof(uintptr(0))))
	var dx, dy float64
	if ok {
		var width, height int32
		if m.flags&mouseMoveAbsolute != 0 {
			width, height = rawAbsoluteExtent(m.flags)
		}
		dx, dy, ok = w.raw.motion(m, width, height)
	}
	w.rawMu.Unlock()
	if ok {
		w.dispatchPointerEvent(w.rawMotionEvent(dx, dy))
	}
}

// rawAbsoluteExtent returns the size, in pixels, that absolute RAWMOUSE
// coordinates span: the virtual desktop with MOUSE_VIRTUAL_DESKTOP, the
// primary screen otherwise.
func rawAbsoluteExtent(flags uint16) (width, height int32) {
	cx, cy := uintptr(smCXScreen), uintptr(smCYScreen)
	if flags&mouseVirtualDesktop != 0 {
		cx, cy = smCXVirtualScreen, smCYVirtualScreen
	}
	wv, _, _ := procGetSystemMetrics.Call(cx)
	hv, _, _ := procGetSystemMetrics.Call(cy)
	return int32(wv), int32(hv)
}

// rawMotionEvent builds the locked-mode PointerMove for raw motion. X/Y are
// the window center, where the locked cursor is kept, in logical pixels. The
// deltas are device units (or pixels for absolute devices) and are not
// divided by the DPI scale.
func (w *win32Window) rawMotionEvent(dx, dy float64) gpucontext.PointerEvent {
	x, y := float64(w.lockClientX), float64(w.lockClientY)
	w.mouseMu.RLock()
	buttons, modifiers := w.buttons, w.modifiers
	w.mouseMu.RUnlock()
	if scale := w.scaleFactor(); scale > 1.0 {
		x /= scale
		y /= scale
	}
	var pressure float32
	if buttons != gpucontext.ButtonsNone {
		pressure = 0.5
	}
	return gpucontext.PointerEvent{
		Type:        gpucontext.PointerMove,
		PointerID:   1,
		X:           x,
		Y:           y,
		DeltaX:      dx,
		DeltaY:      dy,
		Pressure:    pressure,
		Width:       1,
		Height:      1,
		PointerType: gpucontext.PointerTypeMouse,
		IsPrimary:   true,
		Button:      gpucontext.ButtonNone,
		Buttons:     buttons,
		Modifiers:   modifiers,
		Timestamp:   w.eventTimestamp(),
	}
}

// Verify RawMouseMotionController interface compliance.
var _ RawMouseMotionController = (*win32Window)(nil)
