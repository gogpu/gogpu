package platform

import "encoding/binary"

// Raw input (WM_INPUT) support for Windows raw mouse motion.
//
// The parsing and the registration state machine are kept free of Windows
// calls so that they are tested on every platform; rawinput_windows.go wires
// them to RegisterRawInputDevices and GetRawInputData.

// Win32 raw input constants (winuser.h).
const (
	rimTypeMouse = 0 // RIM_TYPEMOUSE

	// usFlags of RAWMOUSE. MOUSE_MOVE_RELATIVE is 0: lLastX/lLastY are
	// motion since the last record.
	mouseMoveAbsolute   = 0x01 // MOUSE_MOVE_ABSOLUTE
	mouseVirtualDesktop = 0x02 // MOUSE_VIRTUAL_DESKTOP

	// rawMouseSize is sizeof(RAWMOUSE) on every Windows ABI: usFlags (2),
	// padding (2), the ulButtons union (4), ulRawButtons (4), lLastX (4),
	// lLastY (4) and ulExtraInformation (4).
	rawMouseSize = 24

	// rawAbsoluteRange is the full scale of absolute RAWMOUSE coordinates:
	// 0..65535 span the primary screen, or the virtual desktop with
	// MOUSE_VIRTUAL_DESKTOP.
	rawAbsoluteRange = 65535
)

// rawInputHeaderSize returns sizeof(RAWINPUTHEADER) for a pointer size:
// dwType and dwSize (4 bytes each), then the hDevice handle and the wParam,
// pointer-sized each. That is 16 bytes on windows/386 and 24 bytes on
// windows/amd64 and windows/arm64. RAWMOUSE follows the header directly, as
// its alignment (4) divides both sizes.
func rawInputHeaderSize(ptrSize int) int {
	return 8 + 2*ptrSize
}

// rawMouse is the part of a RAWINPUT mouse record that motion needs.
type rawMouse struct {
	flags uint16 // usFlags
	lastX int32  // lLastX
	lastY int32  // lLastY
}

// parseRawMouse reads the RAWMOUSE of a RAWINPUT record that GetRawInputData
// (RID_INPUT) wrote to buf, laid out for a process with the given pointer
// size. It reports false for records that are not mouse input or are too
// short. Windows is little-endian on every architecture Go supports.
func parseRawMouse(buf []byte, ptrSize int) (rawMouse, bool) {
	header := rawInputHeaderSize(ptrSize)
	if len(buf) < header+rawMouseSize {
		return rawMouse{}, false
	}
	le := binary.LittleEndian
	if le.Uint32(buf[0:4]) != rimTypeMouse {
		return rawMouse{}, false
	}
	m := buf[header : header+rawMouseSize]
	return rawMouse{
		flags: le.Uint16(m[0:2]),
		lastX: int32(le.Uint32(m[12:16])),
		lastY: int32(le.Uint32(m[16:20])),
	}, true
}

// rawMotionState is the raw mouse motion state of one Win32 window.
//
// Raw input is registered (RegisterRawInputDevices, generic desktop mouse,
// hwndTarget = the window) only while raw motion was asked for, the cursor
// is locked and the window is active, as GLFW does. Then WM_INPUT reports the
// locked-mode deltas and the warp-back WM_MOUSEMOVE only re-centers the
// cursor. It is unregistered (RIDEV_REMOVE) as soon as one of those stops
// holding, and when the window is destroyed.
//
// Until the first WM_INPUT mouse record arrives after a registration, the
// WM_MOUSEMOVE deltas are still reported (see reportsRaw), so that motion is
// not lost where raw input is registered but never delivered: Wine without
// an X pointer grab is one such case. WM_INPUT is queued ahead of the
// WM_MOUSEMOVE of the same motion (as seen under Wine), so the switch should
// not count a motion twice; at worst, the first motion after a registration
// is counted twice.
type rawMotionState struct {
	requested  bool // SetRawMouseMotion
	inactive   bool // the window lost activation (WM_ACTIVATE WA_INACTIVE)
	registered bool // raw mouse input is registered for the window
	delivered  bool // a WM_INPUT mouse record arrived since registration

	// Absolute devices (remote desktop, tablets, virtual machines) report
	// positions, not motion; see absoluteDelta.
	absValid   bool
	absVirtual bool
	absX, absY int64
}

// want reports whether raw input should be registered in the given cursor
// mode.
func (s *rawMotionState) want(cursorMode int) bool {
	return s.requested && cursorMode == 1 && !s.inactive
}

// sync registers or unregisters raw input, through set, so that the
// registration matches want. set reports whether the call succeeded; a
// failed registration leaves raw input off, so the locked-mode deltas keep
// coming from WM_MOUSEMOVE. A failed removal is treated as done: there is
// nothing better to do, and WM_INPUT is ignored while unregistered anyway.
func (s *rawMotionState) sync(cursorMode int, set func(register bool) bool) {
	want := s.want(cursorMode)
	if want == s.registered {
		return
	}
	ok := set(want)
	s.delivered = false
	if want {
		s.registered = ok
		s.absValid = false
		return
	}
	s.registered = false
}

// reportsRaw reports whether WM_INPUT reports the locked-mode motion, so
// that the warp-back WM_MOUSEMOVE must not report it again.
func (s *rawMotionState) reportsRaw() bool {
	return s.registered && s.delivered
}

// motion turns a raw mouse record into the delta to report, in pixels for
// absolute devices and in device units (mickeys) for relative ones. width and
// height are the size of the virtual desktop when the record has
// MOUSE_VIRTUAL_DESKTOP, and of the primary screen otherwise. ok is false
// when there is nothing to report.
//
// Absolute positions are turned into deltas against the previous absolute
// record, as SDL and GLFW do. Reporting the warp-back WM_MOUSEMOVE deltas
// instead would not help: under remote desktop the warp does not move the
// client's pointer, so those deltas grow with the distance to the window
// center. The first absolute record after (re)registration, or after a
// switch between virtual-desktop and primary-screen coordinates, only sets
// the reference.
func (s *rawMotionState) motion(m rawMouse, width, height int32) (dx, dy float64, ok bool) {
	s.delivered = true
	if m.flags&mouseMoveAbsolute == 0 {
		return float64(m.lastX), float64(m.lastY), m.lastX != 0 || m.lastY != 0
	}
	// Button and wheel records from absolute devices carry (0, 0), not a
	// position (SDL skips them too): a real move to the corner would be lost,
	// but taking (0, 0) as one would jump there and back.
	if width <= 0 || height <= 0 || (m.lastX == 0 && m.lastY == 0) {
		return 0, 0, false
	}
	virtual := m.flags&mouseVirtualDesktop != 0
	x := int64(m.lastX) * int64(width) / rawAbsoluteRange
	y := int64(m.lastY) * int64(height) / rawAbsoluteRange
	prevX, prevY, valid := s.absX, s.absY, s.absValid && s.absVirtual == virtual
	s.absX, s.absY, s.absVirtual, s.absValid = x, y, virtual, true
	if !valid {
		return 0, 0, false
	}
	return float64(x - prevX), float64(y - prevY), x != prevX || y != prevY
}
