package platform

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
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
		{Type: EventSurfaceCreated, WindowID: id},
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
		{Type: EventSurfaceCreated, WindowID: id},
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
	want := []Event{{Type: EventSurfaceCreated, WindowID: window.ID()}}
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want only the surface of the native window held at the opening, %+v", got, want)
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

// detachInBackground starts detachNativeWindow as the Java main thread calls
// it, and answers the channel its answer arrives on.
func detachInBackground(a *nativeActivity) <-chan bool {
	released := make(chan bool, 1)
	go func() { released <- a.detachNativeWindow() }()
	return released
}

// waitForEvent waits for p to queue an event of eventType and answers it,
// popping the others before it.
func waitForEvent(t *testing.T, p *nativeActivityPlatform, eventType EventType) Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if event := p.PollEvents(); event.Type == eventType {
			return event
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no event of type %v was queued", eventType)
	return Event{}
}

func TestNativeActivityDestroyedNativeWindowWaitsForTheSurfaceRelease(t *testing.T) {
	a, _ := newBoundActivity()
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	p, window := openTestPlatform(t, a)
	drain(p) // the app pops the surface-created event and makes its surface

	released := detachInBackground(a)
	if event := waitForEvent(t, p, EventSurfaceDestroyed); event.WindowID != window.ID() {
		t.Errorf("EventSurfaceDestroyed names window %v, want %v", event.WindowID, window.ID())
	}
	if _, handle := window.GetHandle(); handle != testNativeWindow {
		t.Errorf("GetHandle before the release was acknowledged = %#x, want the leaving native window %#x", handle, testNativeWindow)
	}
	if w, h := window.PhysicalSize(); w != 0 || h != 0 {
		t.Errorf("PhysicalSize of a leaving native window = %dx%d, want 0x0", w, h)
	}
	select {
	case <-released:
		t.Fatal("the destruction returned before the app released its surface")
	case <-time.After(10 * time.Millisecond):
	}

	p.AcknowledgeSurfaceDestroyed(window.ID())

	if !<-released {
		t.Error("detachNativeWindow = false after the acknowledgement, want true")
	}
	if _, handle := window.GetHandle(); handle != 0 {
		t.Errorf("GetHandle after the release = %#x, want 0", handle)
	}
}

func TestNativeActivitySurfaceReleaseWaitIsBounded(t *testing.T) {
	timeout := surfaceReleaseTimeout
	surfaceReleaseTimeout = 10 * time.Millisecond
	t.Cleanup(func() { surfaceReleaseTimeout = timeout })
	a, _ := newBoundActivity()
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	p, window := openTestPlatform(t, a)
	drain(p)

	if a.detachNativeWindow() {
		t.Error("detachNativeWindow = true with no acknowledgement, want false")
	}
	if _, handle := window.GetHandle(); handle != 0 {
		t.Errorf("GetHandle after the wait timed out = %#x, want 0", handle)
	}

	// A late acknowledgement does not end the next wait.
	p.AcknowledgeSurfaceDestroyed(window.ID())
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	drain(p)
	if a.detachNativeWindow() {
		t.Error("the late acknowledgement of the last wait ended the next")
	}
}

func TestNativeActivityNativeWindowGoneBeforeItsSurfaceWasMadeWaitsForNothing(t *testing.T) {
	a, _ := newBoundActivity()
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	p, window := openTestPlatform(t, a)

	if !a.detachNativeWindow() {
		t.Error("detachNativeWindow = false, want true: no surface was made")
	}
	for _, event := range drain(p) {
		if event.Type == EventSurfaceCreated || event.Type == EventSurfaceDestroyed {
			t.Errorf("queued %+v for a native window the app never made a surface on", event)
		}
	}
	if _, handle := window.GetHandle(); handle != 0 {
		t.Errorf("GetHandle = %#x, want 0", handle)
	}
}

func TestNativeActivityDestroyedWindowEndsTheSurfaceReleaseWait(t *testing.T) {
	a, _ := newBoundActivity()
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	p, window := openTestPlatform(t, a)
	drain(p)

	released := detachInBackground(a)
	waitForEvent(t, p, EventSurfaceDestroyed)
	window.Destroy()

	if !<-released {
		t.Error("detachNativeWindow = false once the window, with its surface, was destroyed, want true")
	}
}

func TestNativeActivityLifecycleEventsAreNeverDropped(t *testing.T) {
	a, _ := newBoundActivity()
	a.reportLifecycle(EventResumed) // before the window opens
	a.attachNativeWindow(testNativeWindow, testWidth, testHeight)
	p, window := openTestPlatform(t, a)
	a.reportLifecycle(EventSuspended)
	for i := range eventqueue.DefaultCapacity + 10 {
		a.resizeNativeWindow(100+i%2, 100)
	}
	a.reportLifecycle(EventMemoryWarning)

	var lifecycle []Event
	for _, event := range drain(p) {
		if event.Type != EventResize && event.Type != EventMonitorChanged {
			lifecycle = append(lifecycle, event)
		}
	}
	id := window.ID()
	want := []Event{
		{Type: EventResumed},
		{Type: EventSurfaceCreated, WindowID: id},
		{Type: EventSuspended},
		{Type: EventMemoryWarning},
	}
	if !reflect.DeepEqual(lifecycle, want) {
		t.Errorf("surface and lifecycle events = %+v, want %+v", lifecycle, want)
	}
}

func TestNativeActivityWaitReturnsOnALifecycleEvent(t *testing.T) {
	a, _ := newBoundActivity()
	a.reportLifecycle(EventSuspended)
	returned := make(chan struct{})
	go func() {
		a.wait()
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("wait blocked with a lifecycle event queued")
	}
}

const toolTypeFinger = 1 // AMOTION_EVENT_TOOL_TYPE_FINGER

// finger answers a finger pointer at x, y in pixels, its contact 35x17.5
// pixels: 20x10 DIP at the test's scale, 1.75.
func finger(id int32, x, y float32) motionPointer {
	return motionPointer{id: id, toolType: toolTypeFinger, x: x, y: y, pressure: 0.25, touchMajor: 35, touchMinor: 17.5}
}

// motion answers a motion event of action, for the pointer at index where the
// action is a down or an up, at eventTime 7 ns.
func motion(action, index int32, pointers ...motionPointer) motionEvent {
	return motionEvent{action: action | index<<motionActionPointerIndexShift, eventTime: 7, pointers: pointers}
}

// pointerEventTypes are the queue's event types of the pointer events: a
// cancel is an EventPointerUp.
var pointerEventTypes = map[gpucontext.PointerEventType]EventType{
	gpucontext.PointerDown:   EventPointerDown,
	gpucontext.PointerMove:   EventPointerMove,
	gpucontext.PointerUp:     EventPointerUp,
	gpucontext.PointerCancel: EventPointerUp,
}

// pointerEvents answers the events queued, each checked to be a pointer
// event of the window.
func pointerEvents(t *testing.T, p *nativeActivityPlatform, window PlatformWindow) []gpucontext.PointerEvent {
	t.Helper()
	events := drain(p)
	pointers := make([]gpucontext.PointerEvent, 0, len(events))
	for i := range events {
		event := &events[i]
		if event.WindowID != window.ID() {
			t.Fatalf("event %+v names window %v, want %v", event, event.WindowID, window.ID())
		}
		if want := pointerEventTypes[event.Pointer.Type]; event.Type != want {
			t.Fatalf("a %v is an event of type %v, want %v", event.Pointer.Type, event.Type, want)
		}
		pointers = append(pointers, event.Pointer)
	}
	return pointers
}

func TestNativeActivityTouchIsTheFingersPointerEventsInDIP(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	drain(p)

	a.reportMotion(motion(motionActionDown, 0, finger(4, testWidth-1, testHeight-1)))
	a.reportMotion(motion(motionActionMove, 0, finger(4, 0, 0)))
	a.reportMotion(motion(motionActionUp, 0, finger(4, 0, 0)))

	down := gpucontext.PointerEvent{
		Type: gpucontext.PointerDown, PointerID: 4, X: (testWidth - 1) / 1.75, Y: (testHeight - 1) / 1.75,
		Pressure: 0.25, Width: 20, Height: 10, PointerType: gpucontext.PointerTypeTouch, IsPrimary: true,
		Button: gpucontext.ButtonLeft, Buttons: gpucontext.ButtonsLeft, Timestamp: 7 * time.Nanosecond,
	}
	move := gpucontext.PointerEvent{
		Type: gpucontext.PointerMove, PointerID: 4, Pressure: 0.25, Width: 20, Height: 10,
		PointerType: gpucontext.PointerTypeTouch, IsPrimary: true,
		Button: gpucontext.ButtonNone, Buttons: gpucontext.ButtonsLeft, Timestamp: 7 * time.Nanosecond,
	}
	up := gpucontext.PointerEvent{
		Type: gpucontext.PointerUp, PointerID: 4, Pressure: 0.25, Width: 20, Height: 10,
		PointerType: gpucontext.PointerTypeTouch, IsPrimary: true,
		Button: gpucontext.ButtonLeft, Timestamp: 7 * time.Nanosecond,
	}
	want := []gpucontext.PointerEvent{down, move, up}
	if got := pointerEvents(t, p, window); !reflect.DeepEqual(got, want) {
		t.Fatalf("a finger's down, move to the corner and up =\n%+v\nwant\n%+v", got, want)
	}
}

func TestNativeActivityTwoFingersAreTwoPointersTheFirstPrimary(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	drain(p)

	first := finger(0, 100, 100)
	second := finger(1, 200, 200)
	a.reportMotion(motion(motionActionDown, 0, first))
	a.reportMotion(motion(motionActionPointerDown, 1, first, second))
	a.reportMotion(motion(motionActionMove, 0, first, second))
	a.reportMotion(motion(motionActionPointerUp, 0, first, second))
	a.reportMotion(motion(motionActionMove, 0, second))
	a.reportMotion(motion(motionActionUp, 0, second))

	type seen struct {
		Type      gpucontext.PointerEventType
		PointerID int
		IsPrimary bool
	}
	want := []seen{
		{gpucontext.PointerDown, 0, true},
		{gpucontext.PointerDown, 1, false},
		{gpucontext.PointerMove, 0, true},
		{gpucontext.PointerMove, 1, false},
		{gpucontext.PointerUp, 0, true},
		{gpucontext.PointerMove, 1, false},
		{gpucontext.PointerUp, 1, false},
	}
	events := pointerEvents(t, p, window)
	got := make([]seen, 0, len(events))
	for _, event := range events {
		got = append(got, seen{event.Type, event.PointerID, event.IsPrimary})
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("two fingers, the first lifting first =\n%+v\nwant\n%+v", got, want)
	}
}

func TestNativeActivityPointerDownAfterThePrimaryLiftedIsNotPrimary(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	drain(p)

	a.reportMotion(motion(motionActionDown, 0, finger(0, 1, 1)))
	a.reportMotion(motion(motionActionPointerDown, 1, finger(0, 1, 1), finger(1, 2, 2)))
	a.reportMotion(motion(motionActionPointerUp, 0, finger(0, 1, 1), finger(1, 2, 2)))
	// Android gives the new finger the lifted one's ID.
	a.reportMotion(motion(motionActionPointerDown, 0, finger(0, 3, 3), finger(1, 2, 2)))
	events := pointerEvents(t, p, window)
	if last := events[len(events)-1]; last.Type != gpucontext.PointerDown || last.IsPrimary {
		t.Fatalf("a finger down while another is, after the primary lifted = %+v, want a down that is not primary", last)
	}
}

func TestNativeActivityCancelCancelsEveryPointerDown(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	first := finger(0, 1, 1)
	second := finger(1, 2, 2)
	a.reportMotion(motion(motionActionDown, 0, first))
	a.reportMotion(motion(motionActionPointerDown, 1, first, second))
	drain(p)

	a.reportMotion(motion(motionActionCancel, 0, first, second))
	events := pointerEvents(t, p, window)
	if len(events) != 2 {
		t.Fatalf("a cancel of two fingers queued %d events, want 2: %+v", len(events), events)
	}
	for i, event := range events {
		if event.Type != gpucontext.PointerCancel || event.PointerID != i || event.Button != gpucontext.ButtonNone || event.Buttons != gpucontext.ButtonsNone {
			t.Fatalf("cancel event %d = %+v, want finger %d's PointerCancel with no button", i, event, i)
		}
	}
	a.reportMotion(motion(motionActionDown, 0, finger(5, 1, 1)))
	if events := pointerEvents(t, p, window); !events[0].IsPrimary {
		t.Fatalf("the first finger down after a cancel = %+v, want it primary", events[0])
	}
}

func TestNativeActivityToolTypesArePointerTypes(t *testing.T) {
	tests := []struct {
		toolType int32
		want     gpucontext.PointerType
		button   gpucontext.Button
		buttons  gpucontext.Buttons
	}{
		{0, gpucontext.PointerTypeTouch, gpucontext.ButtonLeft, gpucontext.ButtonsLeft}, // unknown
		{toolTypeFinger, gpucontext.PointerTypeTouch, gpucontext.ButtonLeft, gpucontext.ButtonsLeft},
		{toolTypeStylus, gpucontext.PointerTypePen, gpucontext.ButtonLeft, gpucontext.ButtonsLeft},
		{toolTypeMouse, gpucontext.PointerTypeMouse, gpucontext.ButtonLeft, gpucontext.ButtonsLeft},
		{toolTypeEraser, gpucontext.PointerTypePen, gpucontext.ButtonEraser, gpucontext.ButtonsEraser},
	}
	for _, tt := range tests {
		a, _ := newBoundActivity()
		p, window := openTestPlatform(t, a)
		drain(p)
		a.reportMotion(motion(motionActionDown, 0, motionPointer{toolType: tt.toolType}))
		down := pointerEvents(t, p, window)[0]
		if down.PointerType != tt.want || down.Button != tt.button || down.Buttons != tt.buttons {
			t.Errorf("tool type %d's down = %v, %v, %v, want %v, %v, %v",
				tt.toolType, down.PointerType, down.Button, down.Buttons, tt.want, tt.button, tt.buttons)
		}
	}
}

func TestNativeActivityHoverIsAMoveWithNoButtons(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	drain(p)

	a.reportMotion(motion(motionActionHoverMove, 0, motionPointer{id: 0, toolType: toolTypeMouse, x: 175, y: 350}))
	want := []gpucontext.PointerEvent{{
		Type: gpucontext.PointerMove, X: 100, Y: 200, PointerType: gpucontext.PointerTypeMouse,
		IsPrimary: true, Button: gpucontext.ButtonNone, Timestamp: 7 * time.Nanosecond,
	}}
	if got := pointerEvents(t, p, window); !reflect.DeepEqual(got, want) {
		t.Fatalf("a mouse hovering = %+v, want %+v", got, want)
	}
}

func TestNativeActivityOtherMotionQueuesNothing(t *testing.T) {
	a, _ := newBoundActivity()
	p, _ := openTestPlatform(t, a)
	drain(p)

	const actionScroll = 8 // AMOTION_EVENT_ACTION_SCROLL
	a.reportMotion(motion(actionScroll, 0, finger(0, 1, 1)))
	a.reportMotion(motion(motionActionPointerDown, 3, finger(0, 1, 1))) // an index past the pointers
	if events := drain(p); len(events) != 0 {
		t.Fatalf("a scroll and a down of no pointer queued %+v, want nothing", events)
	}
}

func TestNativeActivityBackIsHandledAndKeyBrowserBack(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	drain(p)

	if !a.reportKey(keyActionDown, keyCodeBack) || !a.reportKey(keyActionUp, keyCodeBack) {
		t.Fatal("back was left unhandled: the system would finish the activity")
	}
	want := []Event{
		{Type: EventKeyDown, Key: gpucontext.KeyBrowserBack, WindowID: window.ID()},
		{Type: EventKeyUp, Key: gpucontext.KeyBrowserBack, WindowID: window.ID()},
	}
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("back down and up = %+v, want %+v", got, want)
	}
}

func TestNativeActivityOtherKeysAreTheSystems(t *testing.T) {
	a, _ := newBoundActivity()
	p, _ := openTestPlatform(t, a)
	drain(p)

	const keyCodeVolumeUp = 24 // AKEYCODE_VOLUME_UP
	if a.reportKey(keyActionDown, keyCodeVolumeUp) {
		t.Fatal("volume up was handled, want it left to the system")
	}
	if events := drain(p); len(events) != 0 {
		t.Fatalf("volume up queued %+v, want nothing", events)
	}
}

// press answers the events of key's press: its down and up.
func press(window WindowID, key gpucontext.Key) []Event {
	return []Event{{Type: EventKeyDown, Key: key, WindowID: window}, {Type: EventKeyUp, Key: key, WindowID: window}}
}

// typed answers the events a change of the hidden text field queues: a
// backspace press per rune deleted, then a char per rune inserted.
func typed(window WindowID, backspaces int, inserted string) []Event {
	var events []Event
	for range backspaces {
		events = append(events, press(window, gpucontext.KeyBackspace)...)
	}
	for _, char := range inserted {
		events = append(events, Event{Type: EventChar, Char: char, WindowID: window})
	}
	return events
}

func TestNativeActivityTextChangeIsBackspacesAndTheTextInserted(t *testing.T) {
	tests := []struct {
		name       string
		was, now   string
		backspaces int
		inserted   string
	}{
		{"typed", "", "a", 0, "a"},
		{"appended", "ab", "abc", 0, "c"},
		{"deleted", "abc", "ab", 1, ""},
		{"composed in Cyrillic", "при", "привет", 0, "вет"},
		{"deleted in Cyrillic", "привет", "прив", 2, ""},
		{"autocorrected", "teh", "the ", 2, "he "},
		{"inserted before the end", "ac", "abc", 1, "bc"},
		{"emptied", "hi", "", 2, ""},
		{"an emoji", "", "a😀", 0, "a😀"},
		{"unchanged", "same", "same", 0, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a, _ := newBoundActivity()
			p, window := openTestPlatform(t, a)
			drain(p)

			a.reportTextChange(test.was, test.now)
			want := typed(window.ID(), test.backspaces, test.inserted)
			if got := drain(p); !reflect.DeepEqual(got, want) {
				t.Fatalf("%q to %q queued %+v, want %+v", test.was, test.now, got, want)
			}
		})
	}
}

func TestNativeActivityTextFieldKeysAreBackspaceAndEnter(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	drain(p)

	const keyCodeA = 29 // AKEYCODE_A
	a.reportTextKey(keyCodeDel)
	a.reportTextKey(keyCodeEnter)
	a.reportTextKey(keyCodeA)
	want := append(press(window.ID(), gpucontext.KeyBackspace), press(window.ID(), gpucontext.KeyEnter)...)
	if got := drain(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("del, enter and A = %+v, want %+v", got, want)
	}
}

// keyboardCall is a call of nativeActivity.setKeyboardVisible.
type keyboardCall struct {
	activity AndroidActivity
	visible  bool
}

func TestNativeActivityWindowShowsAndHidesTheOnScreenKeyboard(t *testing.T) {
	a, _ := newBoundActivity()
	var calls []keyboardCall
	hasKeyboard := true
	a.setKeyboardVisible = func(activity AndroidActivity, visible bool) bool {
		calls = append(calls, keyboardCall{activity, visible})
		return hasKeyboard
	}
	_, window := openTestPlatform(t, a)
	keyboard, ok := window.(OnScreenKeyboard)
	if !ok {
		t.Fatal("the window is no OnScreenKeyboard")
	}

	if !keyboard.ShowOnScreenKeyboard() {
		t.Error("ShowOnScreenKeyboard = false with a GoGPUActivity bound, want true")
	}
	keyboard.HideOnScreenKeyboard()
	hasKeyboard = false
	if keyboard.ShowOnScreenKeyboard() {
		t.Error("ShowOnScreenKeyboard = true with no showKeyboard on the activity, want false")
	}
	want := []keyboardCall{{testActivity, true}, {testActivity, false}, {testActivity, true}}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls %+v, want %+v", calls, want)
	}

	a.unbind(false)
	if keyboard.ShowOnScreenKeyboard() {
		t.Error("ShowOnScreenKeyboard = true with no activity bound, want false")
	}
	keyboard.HideOnScreenKeyboard()
	if len(calls) != len(want) {
		t.Fatalf("calls with no activity bound: %+v", calls[len(want):])
	}
}

// The moto g06's insets in ROTATION_90, in pixels: the cutout's strip on the
// left and the gesture navigation bar at the bottom.
var testInsetsPixels = WindowInsets{
	DisplayCutout: Insets{Left: 70},
	SystemBars:    Insets{Bottom: 42},
}

func TestNativeActivityInsetsAreInDIPAndToldWhenTheyChange(t *testing.T) {
	a, _ := newBoundActivity()
	p, window := openTestPlatform(t, a)
	drain(p)
	provider, ok := window.(InsetsProvider)
	if !ok {
		t.Fatal("the window is no InsetsProvider")
	}
	if insets := provider.Insets(); insets != (WindowInsets{}) {
		t.Fatalf("Insets before any were told = %+v, want zero", insets)
	}

	a.reportInsets(testInsetsPixels)
	a.reportInsets(testInsetsPixels)
	want := WindowInsets{DisplayCutout: Insets{Left: 40}, SystemBars: Insets{Bottom: 24}}
	if insets := provider.Insets(); insets != want {
		t.Errorf("Insets = %+v, want %+v, in DIP at scale 1.75", insets, want)
	}
	keyboardShown := testInsetsPixels
	keyboardShown.OnScreenKeyboard = Insets{Bottom: 350}
	a.reportInsets(keyboardShown)
	if insets := provider.Insets(); insets.OnScreenKeyboard != (Insets{Bottom: 200}) {
		t.Errorf("OnScreenKeyboard = %+v, want 200 DIP at the bottom", insets.OnScreenKeyboard)
	}

	changed := Event{Type: EventInsetsChanged, WindowID: window.ID()}
	if got, want := drain(p), []Event{changed, changed}; !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v, want one EventInsetsChanged per change: %+v", got, want)
	}
}

func TestNativeActivityInsetsToldBeforeTheWindowOpensAreItsOwn(t *testing.T) {
	a, _ := newBoundActivity()
	a.reportInsets(testInsetsPixels)
	p, window := openTestPlatform(t, a)

	if insets := window.(InsetsProvider).Insets(); insets.DisplayCutout != (Insets{Left: 40}) {
		t.Errorf("DisplayCutout = %+v, want the 40 DIP told before the window opened", insets.DisplayCutout)
	}
	if got := drain(p); len(got) != 0 {
		t.Errorf("opening queued %+v, want the insets read without an event", got)
	}
}

func TestNativeActivityDensityChangeRescalesTheInsets(t *testing.T) {
	a, _ := newBoundActivity()
	a.reportInsets(testInsetsPixels)
	p, window := openTestPlatform(t, a)

	a.configure(320, false)

	if insets := window.(InsetsProvider).Insets(); insets.SystemBars != (Insets{Bottom: 21}) {
		t.Errorf("SystemBars = %+v, want 21 DIP at scale 2", insets.SystemBars)
	}
	events := drain(p)
	if !slices.ContainsFunc(events, func(event Event) bool { return event.Type == EventInsetsChanged }) {
		t.Errorf("events = %+v, want EventInsetsChanged among them", events)
	}
}
