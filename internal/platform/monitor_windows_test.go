//go:build windows

package platform

import (
	"runtime"
	"testing"

	"golang.org/x/sys/windows"
)

func TestAWindowReportsItsMonitorOnceUntilItChanges(t *testing.T) {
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
	created, err := p.CreateWindow(Config{Title: "Monitor test", Width: 320, Height: 240})
	if err != nil {
		t.Fatal(err)
	}
	window := created.(*win32Window)

	metrics, ok := window.MonitorMetrics()
	if !ok || metrics.Width <= 0 || metrics.Height <= 0 {
		t.Fatalf("MonitorMetrics() = %+v, %v; want a monitor", metrics, ok)
	}
	monitor, _, _ := procMonitorFromWindow.Call(uintptr(window.hwnd), monitorDefaultToNearest)
	if want := float64(monitorDpi(monitor)) / 96; metrics.Scale != want {
		t.Errorf("MonitorMetrics().Scale = %v, want the monitor's %v", metrics.Scale, want)
	}

	if countMonitorChanges(p) != 0 {
		t.Error("opening the window queued EventMonitorChanged, want the monitor it opens on known without one")
	}

	// A move sends WM_WINDOWPOSCHANGED.
	procSetWindowPos.Call(uintptr(window.hwnd), 0, 40, 40, 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	wndProc(window.hwnd, wmDisplayChange, 0, 0)
	if countMonitorChanges(p) != 0 {
		t.Error("an unchanged monitor queued EventMonitorChanged")
	}

	// What the window last reported, and the HMONITOR it read it from, stand
	// in for another monitor.
	other := MonitorMetrics{Width: 1, Height: 1, Scale: 1}
	window.monitor.record(other, true)
	window.monitorHandle = 0
	procSetWindowPos.Call(uintptr(window.hwnd), 0, 60, 60, 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	if countMonitorChanges(p) != 1 {
		t.Error("a move onto another monitor queued no EventMonitorChanged")
	}
	window.monitor.record(other, true)
	wndProc(window.hwnd, wmDisplayChange, 0, 0)
	if countMonitorChanges(p) != 1 {
		t.Error("a display change of the monitor queued no EventMonitorChanged")
	}
}

// countMonitorChanges dequeues every queued event and counts the
// EventMonitorChanged among them.
func countMonitorChanges(p *windowsPlatform) int {
	count := 0
	for p.events.Len() > 0 {
		if p.dequeueEvent().Type == EventMonitorChanged {
			count++
		}
	}
	return count
}
