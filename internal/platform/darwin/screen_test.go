//go:build darwin

package darwin_test

import (
	"testing"

	platformdarwin "github.com/dvoyni/gogpu/internal/platform/darwin"
)

// TestScreenMetricsAnswersTheWindowsScreen reads the screen a shown window is
// on, whose scale is the window's own backing scale factor.
func TestScreenMetricsAnswersTheWindowsScreen(t *testing.T) {
	window := openShownWindow(t)
	var width, height int
	var scale, backingScale float64
	var ok bool
	runOnMainThread(t, func() {
		width, height, scale, ok = window.ScreenMetrics()
		backingScale = window.BackingScaleFactor()
	})
	if !ok || width <= 0 || height <= 0 {
		t.Errorf("ScreenMetrics() = %d, %d, %v, %v; want a screen", width, height, scale, ok)
	}
	if scale != backingScale {
		t.Errorf("ScreenMetrics() scale = %v, want the window's backing scale factor %v", scale, backingScale)
	}
	runOnMainThread(t, window.Destroy)
}

// TestScreenParametersObserverCallsUntilStopped posts AppKit's screen
// parameters notification, which the observer receives until it is stopped.
func TestScreenParametersObserverCallsUntilStopped(t *testing.T) {
	calls := 0
	var observer platformdarwin.ScreenParametersObserver
	var err error
	runOnMainThread(t, func() {
		if err = platformdarwin.GetApplication().Init(); err != nil {
			return
		}
		observer, err = platformdarwin.ObserveScreenParameterChanges(func() { calls++ })
	})
	if err != nil {
		t.Fatalf("ObserveScreenParameterChanges: %v", err)
	}
	post := func() {
		name := platformdarwin.NewNSString("NSApplicationDidChangeScreenParametersNotification")
		defer name.Release()
		platformdarwin.GetClass("NSNotificationCenter").
			Send(platformdarwin.RegisterSelector("defaultCenter")).
			SendPtrs(platformdarwin.RegisterSelector("postNotificationName:object:"), name.ID().Ptr(), 0)
	}
	runOnMainThread(t, post)
	if calls != 1 {
		t.Errorf("calls after one notification = %d, want 1", calls)
	}
	runOnMainThread(t, func() {
		observer.Stop()
		observer.Stop()
		post()
	})
	if calls != 1 {
		t.Errorf("calls after Stop = %d, want 1", calls)
	}
}
