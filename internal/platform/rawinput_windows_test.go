//go:build windows

package platform

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetRegisteredRawInputDevices = user32.NewProc("GetRegisteredRawInputDevices")

func TestRawInputStructSizes(t *testing.T) {
	ptrSize := int(unsafe.Sizeof(uintptr(0)))
	if got, want := int(unsafe.Sizeof(rawInputHeader{})), rawInputHeaderSize(ptrSize); got != want {
		t.Errorf("sizeof(RAWINPUTHEADER) = %d, want %d", got, want)
	}
	if got, want := int(unsafe.Sizeof(rawInputDevice{})), 8+ptrSize; got != want {
		t.Errorf("sizeof(RAWINPUTDEVICE) = %d, want %d", got, want)
	}
	if got := rawInputHeaderSize(ptrSize) + rawMouseSize; got > rawInputBufferWords*8 {
		t.Errorf("a mouse RAWINPUT (%d bytes) does not fit the WM_INPUT buffer", got)
	}
}

// registeredRawMouse returns the hwndTarget of the process's raw mouse
// registration, and whether there is one.
func registeredRawMouse(t *testing.T) (windows.HWND, bool) {
	t.Helper()
	var devs [8]rawInputDevice
	n := uint32(len(devs))
	ret, _, err := procGetRegisteredRawInputDevices.Call(
		uintptr(unsafe.Pointer(&devs[0])), uintptr(unsafe.Pointer(&n)), unsafe.Sizeof(devs[0]))
	if int32(ret) < 0 {
		t.Fatalf("GetRegisteredRawInputDevices: %v", err)
	}
	for _, d := range devs[:ret] {
		if d.usUsagePage == hidUsagePageGeneric && d.usUsage == hidUsageGenericMouse {
			return windows.HWND(d.hwndTarget), true
		}
	}
	return 0, false
}

func TestRawMouseMotionRegistersOnlyWhileLocked(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := newPlatformManager().(*windowsPlatform)
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		p.Destroy()
		windows.NewLazySystemDLL("ole32.dll").NewProc("OleUninitialize").Call()
	}()
	created, err := p.CreateWindow(Config{Title: "Raw input test", Width: 320, Height: 240})
	if err != nil {
		t.Fatal(err)
	}
	w := created.(*win32Window)
	defer w.SetCursorMode(0)

	check := func(step string, want bool) {
		t.Helper()
		target, registered := registeredRawMouse(t)
		if registered != want || w.rawInputRegistered() != want {
			t.Fatalf("%s: registered = %v (window state %v), want %v",
				step, registered, w.rawInputRegistered(), want)
		}
		if want && target != w.hwnd {
			t.Fatalf("%s: hwndTarget = %#x, want the window %#x", step, target, w.hwnd)
		}
	}
	activate := func(state uintptr) {
		procSendMessageWTest.Call(uintptr(w.hwnd), wmActivate, state, 0)
	}

	if !w.RawMouseMotionSupported() {
		t.Fatal("RawMouseMotionSupported() = false")
	}
	check("initial", false)
	w.SetRawMouseMotion(true)
	if !w.RawMouseMotion() {
		t.Fatal("RawMouseMotion() = false after SetRawMouseMotion(true)")
	}
	check("raw on, normal mode", false)
	activate(waActive)
	w.SetCursorMode(1)
	check("locked", true)
	activate(waInactive)
	check("deactivated", false)
	activate(waActive)
	check("reactivated", true)
	w.SetRawMouseMotion(false)
	check("raw off while locked", false)
	w.SetRawMouseMotion(true)
	check("raw on while locked", true)
	w.SetCursorMode(2)
	check("confined", false)
	w.SetCursorMode(1)
	check("locked again", true)
	w.SetCursorMode(0)
	check("unlocked", false)
	w.SetCursorMode(1)
	check("locked before destroy", true)
	w.Destroy()
	if _, registered := registeredRawMouse(t); registered {
		t.Fatal("raw mouse input still registered after Destroy")
	}
}

// TestCursorLockWaitsForFrameClick checks that a window activated by a click
// on its title bar or frame takes the lock (and raw input) only once that
// click is over, and that a click in the client area locks at once.
func TestCursorLockWaitsForFrameClick(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := newPlatformManager().(*windowsPlatform)
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		p.Destroy()
		windows.NewLazySystemDLL("ole32.dll").NewProc("OleUninitialize").Call()
	}()
	created, err := p.CreateWindow(Config{Title: "Frame click test", Width: 320, Height: 240})
	if err != nil {
		t.Fatal(err)
	}
	w := created.(*win32Window)
	defer w.SetCursorMode(0)
	windows.NewLazySystemDLL("user32.dll").NewProc("SetActiveWindow").Call(uintptr(w.hwnd))
	if active, _, _ := procGetActiveWindow.Call(); active != uintptr(w.hwnd) {
		t.Skip("the test window could not be made active")
	}

	send := func(msg uint32, wParam, lParam uintptr) {
		procSendMessageWTest.Call(uintptr(w.hwnd), uintptr(msg), wParam, lParam)
	}
	const htCaption = 2
	check := func(step string, want bool) {
		t.Helper()
		if _, registered := registeredRawMouse(t); registered != want || w.isInactive() == want {
			t.Fatalf("%s: raw registered = %v, inactive = %v; want locked = %v",
				step, registered, w.isInactive(), want)
		}
	}

	w.SetRawMouseMotion(true)
	send(wmActivate, waActive, 0)
	w.SetCursorMode(1)
	check("locked", true)

	send(wmActivate, waInactive, 0)
	check("deactivated", false)
	send(wmMouseActivate, 0, wmLButtonDown<<16|htCaption)
	send(wmActivate, waClickActive, 0)
	check("activated by a title-bar click", false)
	send(wmCaptureChanged, 0, 0)
	check("title-bar click over", true)

	send(wmActivate, waInactive, 0)
	send(wmMouseActivate, 0, wmLButtonDown<<16|htCaption)
	send(wmActivate, waClickActive, 0)
	send(wmEnterSizeMove, 0, 0)
	send(wmExitSizeMove, 0, 0)
	check("title-bar drag over", true)

	send(wmActivate, waInactive, 0)
	send(wmMouseActivate, 0, wmLButtonDown<<16|htClient)
	send(wmActivate, waClickActive, 0)
	check("activated by a client-area click", true)

	// A frame click that starts no capture and no move (HTNOWHERE) ends the
	// wait when DefWindowProc returns from WM_NCLBUTTONDOWN.
	const htNowhere = 0
	send(wmActivate, waInactive, 0)
	send(wmMouseActivate, 0, wmLButtonDown<<16|htNowhere)
	send(wmActivate, waClickActive, 0)
	check("activated by a click on no part of the frame", false)
	send(wmNCLButtonDown, htNowhere, 0)
	check("that click is over", true)

	// A keyboard move (Alt+Space) gives the cursor back until it ends.
	send(wmEnterSizeMove, 0, 0)
	check("keyboard move", false)
	send(wmExitSizeMove, 0, 0)
	check("keyboard move over", true)

	// A frame click whose window is deactivated before it ends stays off.
	send(wmActivate, waInactive, 0)
	send(wmMouseActivate, 0, wmLButtonDown<<16|htCaption)
	send(wmActivate, waInactive, 0)
	send(wmCaptureChanged, 0, 0)
	check("deactivated during the frame click", false)
}
