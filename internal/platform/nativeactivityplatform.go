package platform

import (
	"errors"

	"github.com/gogpu/gpucontext"
)

// errUnsupportedOnAndroid is the answer of what a NativeActivity lacks: the
// clipboard and file dialogs are the Java side's, reached through JNI.
var errUnsupportedOnAndroid = errors.New("gogpu: unsupported on Android")

// nativeActivityPlatform is the platform of an Android program a NativeActivity
// started: its one window and its events come from the activity. It is a
// SurfaceAcknowledger: the window's native surface comes and goes with the
// activity's native window.
type nativeActivityPlatform struct {
	activity *nativeActivity
}

// Init answers errNoActivity in a program no NativeActivity started.
func (p *nativeActivityPlatform) Init() error {
	if !p.activity.isStarted() {
		return errNoActivity
	}
	return nil
}

// CreateWindow opens the one window, whatever config asks, since it fills the
// display. A second answers an error while the first is open.
func (p *nativeActivityPlatform) CreateWindow(_ Config) (PlatformWindow, error) {
	window, err := p.activity.openWindow()
	if err != nil {
		return nil, err
	}
	return window, nil
}

// PollEvents returns the oldest event the activity queued, or EventNone.
func (p *nativeActivityPlatform) PollEvents() Event {
	if event, ok := p.activity.pop(); ok {
		return event
	}
	return Event{Type: EventNone}
}

// WaitEvents blocks until the activity queues an event or WakeUp is called.
func (p *nativeActivityPlatform) WaitEvents() { p.activity.wait() }

// WakeUp unblocks WaitEvents from any goroutine.
func (p *nativeActivityPlatform) WakeUp() { p.activity.wakeUp() }

// AcknowledgeSurfaceDestroyed lets the bootstrap release the native window
// being destroyed: the app released its surface on it.
func (p *nativeActivityPlatform) AcknowledgeSurfaceDestroyed(_ WindowID) {
	p.activity.acknowledgeSurfaceDestroyed()
}

// ClipboardRead is unsupported.
func (p *nativeActivityPlatform) ClipboardRead() (string, error) {
	return "", errUnsupportedOnAndroid
}

// ClipboardWrite is unsupported.
func (p *nativeActivityPlatform) ClipboardWrite(_ string) error { return errUnsupportedOnAndroid }

// DarkMode returns true while the configuration's UI mode is night.
func (p *nativeActivityPlatform) DarkMode() bool { return p.activity.isNightMode() }

// ReduceMotion returns false.
func (p *nativeActivityPlatform) ReduceMotion() bool { return false }

// HighContrast returns false.
func (p *nativeActivityPlatform) HighContrast() bool { return false }

// FontScale returns 1: the font scale is not in the AConfiguration.
func (p *nativeActivityPlatform) FontScale() float32 { return 1 }

// SubpixelLayout returns SubpixelNone.
func (p *nativeActivityPlatform) SubpixelLayout() gpucontext.SubpixelLayout {
	return gpucontext.SubpixelNone
}

// FontSmoothing returns FontSmoothingGrayscale.
func (p *nativeActivityPlatform) FontSmoothing() gpucontext.FontSmoothing {
	return gpucontext.FontSmoothingGrayscale
}

// SetAppName is a no-op: the manifest names the app.
func (p *nativeActivityPlatform) SetAppName(_ string) {}

// ShowOpenFileDialog is unsupported.
func (p *nativeActivityPlatform) ShowOpenFileDialog(_ FileDialogOptions) ([]string, error) {
	return nil, errUnsupportedOnAndroid
}

// ShowSaveFileDialog is unsupported.
func (p *nativeActivityPlatform) ShowSaveFileDialog(_ FileDialogOptions) (string, error) {
	return "", errUnsupportedOnAndroid
}

// ScaleFactor returns the configuration's density over 160, before a window
// exists: PlatScaleProvider.
func (p *nativeActivityPlatform) ScaleFactor() float64 { return p.activity.scale() }

// Destroy forgets the window. It does not finish the activity.
func (p *nativeActivityPlatform) Destroy() { p.activity.forgetWindow() }
