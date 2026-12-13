package platform

import (
	"encoding/binary"
	"testing"
)

// rawMouseRecord builds a RAWINPUT record as GetRawInputData(RID_INPUT)
// writes it in a process with the given pointer size.
func rawMouseRecord(ptrSize int, dwType uint32, flags uint16, lastX, lastY int32) []byte {
	header := rawInputHeaderSize(ptrSize)
	buf := make([]byte, header+rawMouseSize)
	le := binary.LittleEndian
	le.PutUint32(buf[0:4], dwType)
	le.PutUint32(buf[4:8], uint32(len(buf)))
	// hDevice and wParam: non-zero filler, so that a wrong header size shows.
	for i := 8; i < header; i++ {
		buf[i] = 0xA5
	}
	m := buf[header:]
	le.PutUint16(m[0:2], flags)
	le.PutUint16(m[2:4], 0xFFFF)     // padding before the ulButtons union
	le.PutUint32(m[4:8], 0x00780001) // usButtonFlags = left down, usButtonData = 120
	le.PutUint32(m[8:12], 0xDEADBEEF)
	le.PutUint32(m[12:16], uint32(lastX))
	le.PutUint32(m[16:20], uint32(lastY))
	le.PutUint32(m[20:24], 0xCAFEF00D)
	return buf
}

func TestRawInputHeaderSize(t *testing.T) {
	// windows/386: 16; windows/amd64 and windows/arm64: 24.
	if got := rawInputHeaderSize(4); got != 16 {
		t.Errorf("rawInputHeaderSize(4) = %d, want 16", got)
	}
	if got := rawInputHeaderSize(8); got != 24 {
		t.Errorf("rawInputHeaderSize(8) = %d, want 24", got)
	}
}

func TestParseRawMouseLayouts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ptrSize int
		size    int // sizeof(RAWINPUT) for a mouse record
	}{
		{"windows/386", 4, 40},
		{"windows/amd64 and windows/arm64", 8, 48},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf := rawMouseRecord(tc.ptrSize, rimTypeMouse, mouseMoveAbsolute|mouseVirtualDesktop, -5, 70000)
			if len(buf) != tc.size {
				t.Fatalf("record is %d bytes, want %d", len(buf), tc.size)
			}
			m, ok := parseRawMouse(buf, tc.ptrSize)
			if !ok {
				t.Fatal("parseRawMouse rejected a mouse record")
			}
			want := rawMouse{flags: mouseMoveAbsolute | mouseVirtualDesktop, lastX: -5, lastY: 70000}
			if m != want {
				t.Errorf("parseRawMouse = %+v, want %+v", m, want)
			}
		})
	}
}

func TestParseRawMouseWrongLayoutDiffers(t *testing.T) {
	// A 64-bit record read with the 32-bit header size lands in the
	// hDevice/wParam filler: the layout must follow the pointer size.
	buf := rawMouseRecord(8, rimTypeMouse, 0, 3, 4)
	m, ok := parseRawMouse(buf, 4)
	if ok && m.lastX == 3 && m.lastY == 4 {
		t.Fatal("a 64-bit record parsed with the 32-bit layout gave the right values")
	}
}

func TestParseRawMouseRejects(t *testing.T) {
	const rimTypeKeyboard = 1
	for _, ptrSize := range []int{4, 8} {
		if _, ok := parseRawMouse(rawMouseRecord(ptrSize, rimTypeKeyboard, 0, 1, 1), ptrSize); ok {
			t.Errorf("ptrSize %d: keyboard record accepted", ptrSize)
		}
		buf := rawMouseRecord(ptrSize, rimTypeMouse, 0, 1, 1)
		if _, ok := parseRawMouse(buf[:len(buf)-1], ptrSize); ok {
			t.Errorf("ptrSize %d: truncated record accepted", ptrSize)
		}
		if _, ok := parseRawMouse(nil, ptrSize); ok {
			t.Errorf("ptrSize %d: empty buffer accepted", ptrSize)
		}
	}
}

// rawRegistrations records the register/unregister calls of
// rawMotionState.sync.
type rawRegistrations struct {
	calls []bool
	fail  bool // registration fails
}

func (r *rawRegistrations) set(register bool) bool {
	r.calls = append(r.calls, register)
	return !register || !r.fail
}

func TestRawMotionStateRegistration(t *testing.T) {
	var s rawMotionState
	var r rawRegistrations
	mode := 0
	step := func(name string, change func(), wantCalls []bool, wantRegistered bool) {
		t.Helper()
		r.calls = nil
		change()
		s.sync(mode, r.set)
		if len(r.calls) != len(wantCalls) {
			t.Fatalf("%s: calls %v, want %v", name, r.calls, wantCalls)
		}
		for i := range wantCalls {
			if r.calls[i] != wantCalls[i] {
				t.Fatalf("%s: calls %v, want %v", name, r.calls, wantCalls)
			}
		}
		if s.registered != wantRegistered {
			t.Fatalf("%s: registered = %v, want %v", name, s.registered, wantRegistered)
		}
	}

	step("raw on, normal mode", func() { s.requested = true }, nil, false)
	step("lock", func() { mode = 1 }, []bool{true}, true)
	step("lock again", func() {}, nil, true)
	step("focus lost", func() { s.inactive = true }, []bool{false}, false)
	step("focus regained", func() { s.inactive = false }, []bool{true}, true)
	step("raw off while locked", func() { s.requested = false }, []bool{false}, false)
	step("raw on while locked", func() { s.requested = true }, []bool{true}, true)
	step("confine", func() { mode = 2 }, []bool{false}, false)
	step("lock from confined", func() { mode = 1 }, []bool{true}, true)
	step("unlock", func() { mode = 0 }, []bool{false}, false)
	step("raw off", func() { s.requested = false }, nil, false)
	step("lock without raw", func() { mode = 1 }, nil, false)

	// A failed registration leaves raw off (WM_MOUSEMOVE deltas stay), and
	// the next sync tries again.
	r.fail = true
	step("raw on, registration fails", func() { s.requested = true }, []bool{true}, false)
	r.fail = false
	step("retry", func() {}, []bool{true}, true)
}

func TestRawMotionReportsRawOnlyOnceDelivered(t *testing.T) {
	var s rawMotionState
	var r rawRegistrations
	s.requested = true
	s.sync(1, r.set)
	if !s.registered || s.reportsRaw() {
		t.Fatalf("after registration: registered %v, reportsRaw %v; want true, false", s.registered, s.reportsRaw())
	}
	s.motion(rawMouse{}, 0, 0) // a record without motion still shows delivery
	if !s.reportsRaw() {
		t.Fatal("reportsRaw = false after a WM_INPUT record")
	}
	s.inactive = true
	s.sync(1, r.set)
	s.inactive = false
	s.sync(1, r.set)
	if s.reportsRaw() {
		t.Fatal("reportsRaw = true after re-registration, before any WM_INPUT")
	}
}

func TestRawMotionRelative(t *testing.T) {
	var s rawMotionState
	dx, dy, ok := s.motion(rawMouse{lastX: -3, lastY: 12}, 0, 0)
	if !ok || dx != -3 || dy != 12 {
		t.Errorf("relative motion = (%v, %v, %v), want (-3, 12, true)", dx, dy, ok)
	}
	if _, _, ok := s.motion(rawMouse{}, 0, 0); ok {
		t.Error("relative record without motion reported")
	}
}

func TestRawMotionAbsolute(t *testing.T) {
	var s rawMotionState
	abs := func(flags uint16, x, y int32) rawMouse {
		return rawMouse{flags: mouseMoveAbsolute | flags, lastX: x, lastY: y}
	}
	check := func(name string, m rawMouse, w, h int32, wantDX, wantDY float64, wantOK bool) {
		t.Helper()
		dx, dy, ok := s.motion(m, w, h)
		if ok != wantOK || (ok && (dx != wantDX || dy != wantDY)) {
			t.Errorf("%s: got (%v, %v, %v), want (%v, %v, %v)", name, dx, dy, ok, wantDX, wantDY, wantOK)
		}
	}

	// 1920x1080 primary screen: 0..65535 spans the screen.
	check("first sample sets the reference", abs(0, 0, 65535), 1920, 1080, 0, 0, false)
	check("bottom-left to top-right", abs(0, 65535, 0), 1920, 1080, 1920, -1080, true)
	check("half way back", abs(0, 32768, 32768), 1920, 1080, -960, 540, true)
	check("no motion", abs(0, 32768, 32768), 1920, 1080, 0, 0, false)

	// Switching to virtual-desktop coordinates resets the reference.
	// (1, 1) scales to pixel (0, 0); a record at exactly (0, 0) is ignored.
	check("virtual desktop, first sample", abs(mouseVirtualDesktop, 1, 1), 3840, 1080, 0, 0, false)
	check("virtual desktop move", abs(mouseVirtualDesktop, 65535, 65535), 3840, 1080, 3840, 1080, true)

	// A new registration resets the reference too.
	var r rawRegistrations
	s.requested = true
	s.sync(1, r.set)
	check("after registration", abs(mouseVirtualDesktop, 1, 1), 3840, 1080, 0, 0, false)

	// A button or wheel record from an absolute device carries (0, 0): it is
	// not a move to the corner and keeps the reference.
	check("to the middle", abs(mouseVirtualDesktop, 32768, 32768), 3840, 1080, 1920, 540, true)
	check("button record (0, 0)", abs(mouseVirtualDesktop, 0, 0), 3840, 1080, 0, 0, false)
	check("move after the button record", abs(mouseVirtualDesktop, 65535, 65535), 3840, 1080, 1920, 540, true)

	// Without a screen size there is nothing to scale to.
	check("no screen size", abs(0, 10, 10), 0, 0, 0, 0, false)
}
