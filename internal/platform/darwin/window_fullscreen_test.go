//go:build darwin

package darwin_test

import (
	"testing"
	"time"

	platformdarwin "github.com/gogpu/gogpu/internal/platform/darwin"
)

// fullScreenSettle is how long the tests pump events after a full screen
// state is reached, so the next toggle is not sent while the transition is
// still animating, and how long they pump to see that none is entered.
const fullScreenSettle = 1500 * time.Millisecond

// TestShowEntersFullScreenWhenConfigured opens windows with
// WindowConfig.Fullscreen, which AppKit can only apply once the window is on
// screen, and checks that the request is spent by the first Show.
func TestShowEntersFullScreenWhenConfigured(t *testing.T) {
	tests := []struct {
		name      string
		resizable bool
		frameless bool
	}{
		{name: "resizable", resizable: true},
		{name: "fixed size"},
		{name: "frameless", frameless: true, resizable: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			window := newHiddenWindow(t, platformdarwin.WindowConfig{
				Title:      "full screen at start",
				Width:      400,
				Height:     300,
				Resizable:  tt.resizable,
				Frameless:  tt.frameless,
				Fullscreen: true,
			})
			defer destroyWindow(t, window)

			if isFullScreen(t, window) {
				t.Fatal("IsFullScreen before Show = true, want false: the window is not on screen")
			}

			runOnMainThreadWithin(t, "Show", window.Show)
			if !waitForFullScreen(t, window, true) {
				t.Fatal("IsFullScreen after Show = false, want true: WindowConfig.Fullscreen was ignored")
			}

			runOnMainThreadWithin(t, "ToggleFullScreen", window.ToggleFullScreen)
			if !waitForFullScreen(t, window, false) {
				t.Fatal("IsFullScreen after leaving = true, want false")
			}

			// The start-up request is spent: showing the window again keeps it windowed.
			runOnMainThread(t, window.Hide)
			runOnMainThreadWithin(t, "Show", window.Show)
			pumpEvents(t, fullScreenSettle)
			if isFullScreen(t, window) {
				t.Error("IsFullScreen after Hide and Show = true, want false: the start-up request was applied twice")
			}
		})
	}
}

// TestShowKeepsAWindowWindowedByDefault shows a window that never asked for
// full screen.
func TestShowKeepsAWindowWindowedByDefault(t *testing.T) {
	window := newHiddenWindow(t, platformdarwin.WindowConfig{
		Title:     "windowed",
		Width:     400,
		Height:    300,
		Resizable: true,
	})
	defer destroyWindow(t, window)

	runOnMainThreadWithin(t, "Show", window.Show)
	pumpEvents(t, fullScreenSettle)
	if isFullScreen(t, window) {
		t.Error("IsFullScreen after Show = true, want false: full screen was not asked for")
	}
}

// TestSetFullScreenBeforeShowWithdrawsTheStartupRequest asks a window that
// was configured to start in full screen to stay windowed before it is shown,
// then enters full screen on the visible window to show that it still can.
func TestSetFullScreenBeforeShowWithdrawsTheStartupRequest(t *testing.T) {
	window := newHiddenWindow(t, platformdarwin.WindowConfig{
		Title:      "full screen withdrawn",
		Width:      400,
		Height:     300,
		Resizable:  true,
		Fullscreen: true,
	})
	defer destroyWindow(t, window)

	runOnMainThread(t, func() { window.SetFullScreen(false) })
	runOnMainThreadWithin(t, "Show", window.Show)
	pumpEvents(t, fullScreenSettle)
	if isFullScreen(t, window) {
		t.Fatal("IsFullScreen after SetFullScreen(false) and Show = true, want false")
	}

	runOnMainThreadWithin(t, "SetFullScreen", func() { window.SetFullScreen(true) })
	if !waitForFullScreen(t, window, true) {
		t.Error("IsFullScreen after SetFullScreen(true) on the visible window = false, want true")
	}
}

// TestSetFullScreenOnAHiddenWindowIsAppliedByShow asks a hidden window for
// full screen, shows it, and leaves full screen through SetFullScreen.
func TestSetFullScreenOnAHiddenWindowIsAppliedByShow(t *testing.T) {
	window := newHiddenWindow(t, platformdarwin.WindowConfig{
		Title:     "full screen while hidden",
		Width:     400,
		Height:    300,
		Resizable: true,
	})
	defer destroyWindow(t, window)

	runOnMainThread(t, func() { window.SetFullScreen(true) })
	if isFullScreen(t, window) {
		t.Fatal("IsFullScreen after SetFullScreen(true) on a hidden window = true, want false")
	}

	runOnMainThreadWithin(t, "Show", window.Show)
	if !waitForFullScreen(t, window, true) {
		t.Fatal("IsFullScreen after Show = false, want true: the request made while hidden was dropped")
	}

	runOnMainThreadWithin(t, "SetFullScreen", func() { window.SetFullScreen(false) })
	if !waitForFullScreen(t, window, false) {
		t.Error("IsFullScreen after SetFullScreen(false) = true, want false")
	}
}

// newHiddenWindow creates a window on the main thread and does not show it.
func newHiddenWindow(t *testing.T, config platformdarwin.WindowConfig) *platformdarwin.Window {
	t.Helper()
	var window *platformdarwin.Window
	var err error
	runOnMainThread(t, func() {
		if err = platformdarwin.GetApplication().Init(); err != nil {
			return
		}
		window, err = platformdarwin.NewWindow(config)
	})
	if err != nil {
		t.Fatalf("creating a window: %v", err)
	}
	return window
}

// destroyWindow leaves full screen if the window is in it, so a failed test
// does not close a window in its own Space, and destroys the window.
func destroyWindow(t *testing.T, window *platformdarwin.Window) {
	t.Helper()
	pumpEvents(t, fullScreenSettle)
	if isFullScreen(t, window) {
		runOnMainThread(t, window.ToggleFullScreen)
		waitForFullScreen(t, window, false)
	}
	runOnMainThread(t, window.Destroy)
}

// isFullScreen reads the window's full screen state on the main thread.
func isFullScreen(t *testing.T, window *platformdarwin.Window) bool {
	t.Helper()
	var fullScreen bool
	runOnMainThread(t, func() { fullScreen = window.IsFullScreen() })
	return fullScreen
}

// waitForFullScreen pumps events until the window's full screen state is
// want, then lets the transition finish. It reports false if the state is not
// reached within 10s, or does not hold once the transition has settled.
func waitForFullScreen(t *testing.T, window *platformdarwin.Window, want bool) bool {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pumpEvents(t, 50*time.Millisecond)
		if isFullScreen(t, window) == want {
			pumpEvents(t, fullScreenSettle)
			return isFullScreen(t, window) == want
		}
	}
	return false
}

// pumpEvents runs the application's event loop on the main thread for d, so
// AppKit can animate a full screen transition.
func pumpEvents(t *testing.T, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		runOnMainThread(t, func() { platformdarwin.GetApplication().PollEvents() })
		time.Sleep(10 * time.Millisecond)
	}
}
