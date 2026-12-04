//go:build windows

package platform

import (
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

const (
	// sizeRestored is WM_SIZE's wParam for a window restored or resized.
	sizeRestored = 0
	// sizeMinimized is WM_SIZE's wParam for a window minimized, whose
	// lParam, the client area's size, is 0x0.
	sizeMinimized = 1
)

func TestAMinimizedWindowReportsAZeroSizeUntilItIsRestored(t *testing.T) {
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
	created, err := p.CreateWindow(Config{Title: "Minimize test", Width: 320, Height: 240})
	if err != nil {
		t.Fatal(err)
	}
	window := created.(*win32Window)
	width, height := window.PhysicalSize()
	for p.events.Len() > 0 {
		p.dequeueEvent()
	}

	wndProc(window.hwnd, wmSize, sizeMinimized, 0)

	if gotWidth, gotHeight := window.PhysicalSize(); gotWidth != 0 || gotHeight != 0 {
		t.Errorf("a minimized window's PhysicalSize is %dx%d, want 0x0", gotWidth, gotHeight)
	}
	if gotWidth, gotHeight := window.LogicalSize(); gotWidth != 0 || gotHeight != 0 {
		t.Errorf("a minimized window's LogicalSize is %dx%d, want 0x0", gotWidth, gotHeight)
	}
	event := p.dequeueEvent()
	if event.Type != EventResize || event.PhysicalWidth != 0 || event.PhysicalHeight != 0 || event.Width != 0 || event.Height != 0 {
		t.Errorf("the minimize queued %+v, want a resize to 0x0", event)
	}

	wndProc(window.hwnd, wmSize, sizeRestored, uintptr(width|height<<16))

	if gotWidth, gotHeight := window.PhysicalSize(); gotWidth != width || gotHeight != height {
		t.Errorf("a restored window's PhysicalSize is %dx%d, want %dx%d", gotWidth, gotHeight, width, height)
	}
	event = p.dequeueEvent()
	if event.Type != EventResize || event.PhysicalWidth != width || event.PhysicalHeight != height {
		t.Errorf("the restore queued %+v, want a resize to %dx%d", event, width, height)
	}
}
