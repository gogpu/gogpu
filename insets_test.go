package gogpu

import (
	"testing"

	"github.com/gogpu/gogpu/internal/platform"
)

// insetsWindow is a platform window whose edges something covers.
type insetsWindow struct {
	mockWindow
	insets platform.WindowInsets
}

func (w *insetsWindow) Insets() platform.WindowInsets { return w.insets }

func TestWindowInsetsAreThePlatformWindowsInsets(t *testing.T) {
	platWindow := &insetsWindow{insets: platform.WindowInsets{
		DisplayCutout:    platform.Insets{Left: 40},
		SystemBars:       platform.Insets{Top: 1, Right: 2, Bottom: 24},
		OnScreenKeyboard: platform.Insets{Bottom: 200},
	}}
	w := &Window{platWindow: platWindow}
	want := WindowInsets{
		DisplayCutout:    Insets{Left: 40},
		SystemBars:       Insets{Top: 1, Right: 2, Bottom: 24},
		OnScreenKeyboard: Insets{Bottom: 200},
	}
	if insets := w.Insets(); insets != want {
		t.Fatalf("Insets = %+v, want %+v", insets, want)
	}
}

func TestWindowWithNoInsetsAnswersZero(t *testing.T) {
	for _, w := range []*Window{{platWindow: &mockWindow{}}, {}} {
		if insets := w.Insets(); insets != (WindowInsets{}) {
			t.Errorf("Insets of %T = %+v, want zero", w.platWindow, insets)
		}
	}
}

func TestApp_InsetsChangedEvent_ReachesItsWindowAlone(t *testing.T) {
	app := newTestApp()
	firstID := platform.NewWindowID()
	secondID := platform.NewWindowID()
	first := addTestWindow(app, firstID)
	second := addTestWindow(app, secondID)
	firstCalls := 0
	secondCalls := 0
	first.SetOnInsetsChange(func() { firstCalls++ })
	second.SetOnInsetsChange(func() { secondCalls++ })

	app.classifyEvent(&platform.Event{Type: platform.EventInsetsChanged, WindowID: secondID}, nil, nil)
	app.classifyEvent(&platform.Event{Type: platform.EventInsetsChanged, WindowID: secondID}, nil, nil)
	app.classifyEvent(&platform.Event{Type: platform.EventInsetsChanged, WindowID: platform.NewWindowID()}, nil, nil)

	if firstCalls != 0 || secondCalls != 2 {
		t.Errorf("insets change calls = %d and %d, want 0 and 2", firstCalls, secondCalls)
	}
}
