package platform

import (
	"errors"
	"reflect"
	"testing"
)

// A moto g06's display: 1640x720 pixels at 280 dpi, scale 1.75.
const (
	testDensity        = 280
	testWidth          = 1640
	testHeight         = 720
	testLogicalWidth   = 937 // 1640 / 1.75 = 937.14
	testNativeWindow   = 0xa000
	testActivityHandle = 0xb000
)

var testActivity = AndroidActivity{JavaVM: 1, JavaObject: 2, AssetManager: 3, InternalDataPath: "/data/user/0/app/files", SDKVersion: 35}

// newBoundActivity answers an activity bound as the bootstrap binds it, with
// the native activities finish was called with.
func newBoundActivity() (*nativeActivity, *[]uintptr) {
	finished := &[]uintptr{}
	a := &nativeActivity{finish: func(activityHandle uintptr) { *finished = append(*finished, activityHandle) }}
	a.bind(testActivityHandle, testActivity, testDensity, false)
	return a, finished
}

// openTestPlatform answers a platform over a, initialized, and its window.
func openTestPlatform(t *testing.T, a *nativeActivity) (*nativeActivityPlatform, PlatformWindow) {
	t.Helper()
	p := &nativeActivityPlatform{activity: a}
	if err := p.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	window, err := p.CreateWindow(Config{Width: 800, Height: 600})
	if err != nil {
		t.Fatalf("CreateWindow: %v", err)
	}
	return p, window
}

// drain answers every event queued, in order.
func drain(p *nativeActivityPlatform) []Event {
	var events []Event
	for {
		event := p.PollEvents()
		if event.Type == EventNone {
			return events
		}
		events = append(events, event)
	}
}

func TestNativeActivityInitNeedsAnActivity(t *testing.T) {
	p := &nativeActivityPlatform{activity: &nativeActivity{}}
	if err := p.Init(); !errors.Is(err, errNoActivity) {
		t.Fatalf("Init with no activity bound = %v, want errNoActivity", err)
	}
}

func TestNativeActivityOpensOneWindow(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	if _, err := p.CreateWindow(Config{}); !errors.Is(err, errSecondWindow) {
		t.Fatalf("second CreateWindow = %v, want errSecondWindow", err)
	}
	window.Destroy()
	if _, err := p.CreateWindow(Config{}); err != nil {
		t.Fatalf("CreateWindow after the first was destroyed: %v", err)
	}
}

func TestNativeActivityWindowWaitsForItsNativeWindow(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	if _, handle := window.GetHandle(); handle != 0 {
		t.Fatalf("GetHandle with no native window = %#x, want 0", handle)
	}
	if w, h := window.PhysicalSize(); w != 0 || h != 0 {
		t.Fatalf("PhysicalSize with no native window = %dx%d, want 0x0", w, h)
	}
	if _, ok := window.MonitorMetrics(); ok {
		t.Fatal("MonitorMetrics before any native window is known")
	}

	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)

	if _, handle := window.GetHandle(); handle != testNativeWindow {
		t.Errorf("GetHandle = %#x, want %#x", handle, testNativeWindow)
	}
	if w, h := window.PhysicalSize(); w != testWidth || h != testHeight {
		t.Errorf("PhysicalSize = %dx%d, want %dx%d", w, h, testWidth, testHeight)
	}
	if w, h := window.LogicalSize(); w != testLogicalWidth || h != 411 {
		t.Errorf("LogicalSize = %dx%d, want %dx411", w, h, testLogicalWidth)
	}
	if scale := window.ScaleFactor(); scale != 1.75 {
		t.Errorf("ScaleFactor = %v, want 1.75", scale)
	}
	monitor, ok := window.MonitorMetrics()
	if want := (MonitorMetrics{Width: testWidth, Height: testHeight, Scale: 1.75}); !ok || monitor != want {
		t.Errorf("MonitorMetrics = %v, %v, want %v, true", monitor, ok, want)
	}
	id := window.ID()
	want := []Event{
		{Type: EventResize, WindowID: id, Width: testLogicalWidth, Height: 411, PhysicalWidth: testWidth, PhysicalHeight: testHeight},
		{Type: EventMonitorChanged, WindowID: id},
	}
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

func TestNativeActivityWindowIsZeroWithoutItsNativeWindow(t *testing.T) {
	a, _ := newBoundActivity()
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	p, window := openTestPlatform(t, a)

	a.detachNativeWindow()
	a.resizeNativeWindow(10, 10) // a late resize of no window is ignored

	if _, handle := window.GetHandle(); handle != 0 {
		t.Errorf("GetHandle after the native window left = %#x, want 0", handle)
	}
	if w, h := window.PhysicalSize(); w != 0 || h != 0 {
		t.Errorf("PhysicalSize after the native window left = %dx%d, want 0x0", w, h)
	}
	if _, ok := window.MonitorMetrics(); !ok {
		t.Error("MonitorMetrics forgot the display when the native window left")
	}
	want := []Event{{Type: EventResize, WindowID: window.ID()}}
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

func TestNativeActivityDensityChangeRescales(t *testing.T) {
	a, _ := newBoundActivity()
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	p, window := openTestPlatform(t, a)
	if window.PrepareFrame().ScaleChanged {
		t.Fatal("the first PrepareFrame reports a scale change")
	}

	a.configure(320, false)
	a.configure(320, true)

	if scale := p.ScaleFactor(); scale != 2 {
		t.Errorf("platform ScaleFactor = %v, want 2", scale)
	}
	if !p.DarkMode() {
		t.Error("DarkMode is false in night mode")
	}
	result := window.PrepareFrame()
	if !result.ScaleChanged || result.ScaleFactor != 2 || result.PhysicalWidth != testWidth {
		t.Errorf("PrepareFrame = %+v, want a scale change to 2 at %d pixels wide", result, testWidth)
	}
	if window.PrepareFrame().ScaleChanged {
		t.Error("PrepareFrame reports the same scale change twice")
	}
	id := window.ID()
	want := []Event{
		{Type: EventScaleChanged, WindowID: id, ScaleFactor: 2, Width: 820, Height: 360},
		{Type: EventResize, WindowID: id, Width: 820, Height: 360, PhysicalWidth: testWidth, PhysicalHeight: testHeight},
		{Type: EventMonitorChanged, WindowID: id},
	}
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

func TestNativeActivityFocusGivenBeforeTheWindowOpensIsTold(t *testing.T) {
	a, _ := newBoundActivity()
	a.changeFocus(true)
	p, window := openTestPlatform(t, a)
	a.changeFocus(true)
	a.changeFocus(false)

	id := window.ID()
	want := []Event{
		{Type: EventFocus, WindowID: id, Focused: true},
		{Type: EventFocus, WindowID: id, Focused: false},
	}
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

func TestNativeActivityQueuesNothingWithoutAWindow(t *testing.T) {
	a, _ := newBoundActivity()
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	a.configure(320, false)
	p, window := openTestPlatform(t, a)
	if got := drain(p); len(got) != 0 {
		t.Errorf("events before the window opened = %+v, want none", got)
	}
	if w, h := window.LogicalSize(); w != 820 || h != 360 {
		t.Errorf("LogicalSize = %dx%d, want what the activity told before it opened, 820x360", w, h)
	}
}

func TestNativeActivityFinishingDestructionClosesTheWindow(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)

	if exit := a.unbind(true); exit {
		t.Error("unbind asks to exit while the program runs")
	}

	if !window.ShouldClose() {
		t.Error("ShouldClose is false after a finishing activity was destroyed")
	}
	if _, ok := a.current(); ok {
		t.Error("the destroyed activity is still current")
	}
	want := []Event{{Type: EventClose, WindowID: window.ID()}}
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

func TestNativeActivityRecreationRebinds(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)

	a.unbind(false)
	if _, ok := a.current(); ok {
		t.Error("a destroyed activity is current until its recreation")
	}
	recreated := testActivity
	recreated.JavaObject = 7
	a.bind(testActivityHandle+1, recreated, testDensity, false)

	if window.ShouldClose() {
		t.Error("a recreation closes the window")
	}
	if got, ok := a.current(); !ok || got != recreated {
		t.Errorf("current activity = %+v, %v, want %+v, true", got, ok, recreated)
	}
	if got := drain(p); len(got) != 0 {
		t.Errorf("events = %+v, want none", got)
	}
}

func TestNativeActivityCloseFinishesTheActivity(t *testing.T) {
	a, finished := newBoundActivity()
	_, window := openTestPlatform(t, a)

	window.Close()

	if !window.ShouldClose() {
		t.Error("ShouldClose is false after Close")
	}
	if want := []uintptr{testActivityHandle}; !reflect.DeepEqual(*finished, want) {
		t.Errorf("finished %v, want %v", *finished, want)
	}
}

func TestNativeActivityEndedProgramExitsOnceDestroyed(t *testing.T) {
	a, finished := newBoundActivity()

	if exit := a.endProgram(); exit {
		t.Fatal("endProgram exits at once while an activity is bound")
	}
	if want := []uintptr{testActivityHandle}; !reflect.DeepEqual(*finished, want) {
		t.Errorf("finished %v, want %v", *finished, want)
	}
	if exit := a.unbind(true); !exit {
		t.Error("the activity's destruction does not exit after the program returned")
	}
}

func TestNativeActivityEndedProgramExitsAtOnceWithNoActivity(t *testing.T) {
	a, finished := newBoundActivity()
	a.unbind(true)

	if exit := a.endProgram(); !exit {
		t.Error("endProgram waits for a destruction that already came")
	}
	if len(*finished) != 0 {
		t.Errorf("finished %v, want nothing", *finished)
	}
}

func TestNativeActivityWaitReturnsOnEventAndWakeUp(t *testing.T) {
	a, _ := newBoundActivity()
	p, _ := openTestPlatform(t, a)

	a.changeFocus(true)
	p.WaitEvents() // an event is queued
	drain(p)
	p.WakeUp()
	p.WaitEvents() // woken
}

func TestConvertDensityToScale(t *testing.T) {
	cases := map[int]float64{
		densityDefault: 1,
		densityAny:     1,
		densityNone:    1,
		densityMedium:  1,
		420:            2.625,
		640:            4,
	}
	for density, want := range cases {
		if got := convertDensityToScale(density); got != want {
			t.Errorf("convertDensityToScale(%d) = %v, want %v", density, got, want)
		}
	}
}

func TestCurrentActivityIsNoneOffAndroid(t *testing.T) {
	if activity, ok := CurrentAndroidActivity(); ok {
		t.Errorf("CurrentAndroidActivity = %+v off Android, want none", activity)
	}
}
