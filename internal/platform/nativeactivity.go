package platform

import (
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
)

// Densities AConfiguration_getDensity answers that the scale reads apart: the
// medium density is scale 1, and the three that name no density count as it.
const (
	densityDefault = 0      // ACONFIGURATION_DENSITY_DEFAULT
	densityMedium  = 160    // ACONFIGURATION_DENSITY_MEDIUM, mdpi
	densityAny     = 0xfffe // ACONFIGURATION_DENSITY_ANY
	densityNone    = 0xffff // ACONFIGURATION_DENSITY_NONE
)

// errNoActivity is Init's answer in a program no NativeActivity started.
var errNoActivity = errors.New("gogpu: no Android activity: the program was not started by a NativeActivity")

// errSecondWindow is CreateWindow's answer while the one window is open.
var errSecondWindow = errors.New("gogpu: Android has one window, and it is open")

// surfaceReleaseTimeout bounds how long the Java main thread waits, in
// onNativeWindowDestroyed, for the app to release its surface on the native
// window; replaced in tests.
var surfaceReleaseTimeout = 2 * time.Second

// AndroidActivity is what a host reaches of the Android activity a program runs in,
// for JNI and the NDK.
type AndroidActivity struct {
	// JavaVM is the process's JavaVM*.
	JavaVM uintptr

	// JavaObject is the activity's jobject, a global reference to whatever
	// subclass of android.app.NativeActivity was launched, valid until the
	// activity is destroyed.
	JavaObject uintptr

	// AssetManager is the AAssetManager* of the APK's assets.
	AssetManager uintptr

	// InternalDataPath is the app's private files directory.
	InternalDataPath string

	// SDKVersion is the device's API level.
	SDKVersion int
}

// CurrentAndroidActivity answers the activity the program runs in, and false while
// none is bound: off Android, and from an activity's destruction until it is
// created again.
func CurrentAndroidActivity() (AndroidActivity, bool) {
	return processActivity.current()
}

// processActivity is the activity the NativeActivity bootstrap binds, one per
// process. Off Android nothing binds it, and it answers no activity.
var processActivity nativeActivity

// nativeActivity is the NativeActivity a program runs in, as the bootstrap's
// callbacks tell it. The callbacks run on the Java main thread and only record
// and queue events, never calling into the App; the program thread reads it
// and pops the events. Events are queued only while the one window is open,
// but for the lifecycle's own: EventSuspended, EventResumed and
// EventMemoryWarning. The one wait is onNativeWindowDestroyed's, for the app to
// release its surface on the native window.
type nativeActivity struct {
	mu sync.Mutex

	// activityHandle is the ANativeActivity*, zero while no activity is
	// bound: before the first, and from an activity's destruction to its
	// recreation.
	activityHandle uintptr
	activity       AndroidActivity

	// nativeWindow is the ANativeWindow* the bootstrap holds, zero while none
	// and from the start of its destruction.
	nativeWindow uintptr

	// leavingNativeWindow is the native window being destroyed while the
	// bootstrap waits for the app to release its surface on it, zero
	// otherwise. GetHandle answers it meanwhile: a surface-created event the
	// app popped before the destruction makes a surface on it, released next.
	leavingNativeWindow uintptr

	// width and height are nativeWindow's size in pixels, 0x0 while none.
	width  int
	height int

	// monitorWidth and monitorHeight are the size the last native window had:
	// the window fills the display, so it is the display's size.
	monitorWidth  int
	monitorHeight int

	density   int
	nightMode bool
	focused   bool

	// closeRequested is set by the window's Close and by the destruction of a
	// finishing activity.
	closeRequested bool

	// exitOnDestroy is set when the program returned while an activity was
	// bound: the process exits once it is destroyed.
	exitOnDestroy bool

	window  *nativeActivityWindow
	monitor monitorReport
	events  *eventqueue.Queue[Event]

	// lifecycleEvents are the surface and lifecycle events queued, oldest
	// first, never dropped as events drops its oldest when full. They pop
	// before events.
	lifecycleEvents []Event

	wakeSignal chan struct{}

	// surfaceReleased receives the app's acknowledgement that it released its
	// surface on the native window an EventSurfaceDestroyed named.
	surfaceReleased chan struct{}

	// finish is ANativeActivity_finish, which may be called from any thread.
	// It is called with mu held, so the activity is not destroyed meanwhile.
	finish func(activityHandle uintptr)
}

// bind records the activity an ANativeActivity_onCreate passed, with the
// density and night mode of its configuration. A recreated activity replaces
// the one destroyed before it.
func (a *nativeActivity) bind(activityHandle uintptr, activity AndroidActivity, density int, nightMode bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.events == nil {
		a.events = eventqueue.New[Event](eventqueue.DefaultCapacity)
		a.wakeSignal = make(chan struct{}, 1)
		a.surfaceReleased = make(chan struct{}, 1)
	}
	a.activityHandle = activityHandle
	a.activity = activity
	a.configureLocked(density, nightMode)
}

// configure records a changed configuration's density and night mode.
func (a *nativeActivity) configure(density int, nightMode bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.configureLocked(density, nightMode)
}

// attachNativeWindow records the native window the bootstrap now holds, and
// tells the open window its surface can be made.
func (a *nativeActivity) attachNativeWindow(window uintptr, width, height int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nativeWindow = window
	a.resizeLocked(width, height)
	if a.window != nil {
		a.enqueueLifecycle(Event{Type: EventSurfaceCreated, WindowID: a.window.id})
	}
}

// resizeNativeWindow records the held native window's new size.
func (a *nativeActivity) resizeNativeWindow(width, height int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.nativeWindow == 0 {
		return
	}
	a.resizeLocked(width, height)
}

// detachNativeWindow forgets the native window the bootstrap is about to
// release: the window is 0x0 until the next. While the window is open with a
// surface made or being made on it, it tells EventSurfaceDestroyed and waits,
// at most surfaceReleaseTimeout, for the app to acknowledge the surface's
// release. It answers false when the wait timed out.
func (a *nativeActivity) detachNativeWindow() (released bool) {
	a.mu.Lock()
	leaving := a.nativeWindow
	a.nativeWindow = 0
	a.resizeLocked(0, 0)
	waits := a.window != nil && !a.dropQueuedSurfaceCreatedLocked()
	if waits {
		a.leavingNativeWindow = leaving
		select {
		case <-a.surfaceReleased: // a stale acknowledgement, of a wait that timed out
		default:
		}
		a.enqueueLifecycle(Event{Type: EventSurfaceDestroyed, WindowID: a.window.id})
	}
	a.mu.Unlock()
	if !waits {
		return true
	}
	select {
	case <-a.surfaceReleased:
		released = true
	case <-time.After(surfaceReleaseTimeout):
	}
	a.mu.Lock()
	a.leavingNativeWindow = 0
	a.mu.Unlock()
	return released
}

// acknowledgeSurfaceDestroyed ends detachNativeWindow's wait: the app holds no
// surface on the leaving native window.
func (a *nativeActivity) acknowledgeSurfaceDestroyed() {
	select {
	case a.surfaceReleased <- struct{}{}:
	default:
	}
}

// reportLifecycle queues a lifecycle event, EventSuspended, EventResumed or
// EventMemoryWarning, whether the window is open or not.
func (a *nativeActivity) reportLifecycle(eventType EventType) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.enqueueLifecycle(Event{Type: eventType})
}

// changeFocus records the window's gain or loss of input focus.
func (a *nativeActivity) changeFocus(focused bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if focused == a.focused {
		return
	}
	a.focused = focused
	a.enqueue(Event{Type: EventFocus, Focused: focused})
}

// unbind forgets the activity being destroyed. A finishing activity's
// destruction is the window's close. It answers whether the process exits
// now, the program having returned.
func (a *nativeActivity) unbind(finishing bool) (exit bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.activityHandle = 0
	a.activity = AndroidActivity{}
	if finishing {
		a.closeRequested = true
		a.enqueue(Event{Type: EventClose})
	}
	return a.exitOnDestroy
}

// endProgram is called once main.main returned. While an activity is
// bound it finishes it and answers false: the process exits once the activity
// is destroyed. With none bound it answers true: the process exits now.
func (a *nativeActivity) endProgram() (exit bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.activityHandle == 0 {
		return true
	}
	a.exitOnDestroy = true
	if a.finish != nil {
		a.finish(a.activityHandle)
	}
	return false
}

// requestClose finishes the bound activity and marks the window to close.
func (a *nativeActivity) requestClose() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeRequested = true
	if a.activityHandle != 0 && a.finish != nil {
		a.finish(a.activityHandle)
	}
	a.wakeUp()
}

// openWindow opens the one window, or answers errSecondWindow while it is
// open. A window opened with focus already given, or a native window already
// held, is told so by an event.
func (a *nativeActivity) openWindow() (*nativeActivityWindow, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.window != nil {
		return nil, errSecondWindow
	}
	a.window = &nativeActivityWindow{id: NewWindowID(), activity: a}
	a.closeRequested = false
	a.monitor.record(a.monitorMetricsLocked())
	if a.focused {
		a.enqueue(Event{Type: EventFocus, Focused: true})
	}
	if a.nativeWindow != 0 {
		a.enqueueLifecycle(Event{Type: EventSurfaceCreated, WindowID: a.window.id})
	}
	return a.window, nil
}

// forgetWindow forgets the open window, so no more events are queued for it.
// The app destroyed its surface first, so a wait for its release ends.
func (a *nativeActivity) forgetWindow() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.window = nil
	a.acknowledgeSurfaceDestroyed()
}

// pop removes and answers the oldest queued surface or lifecycle event, and
// otherwise the oldest of the rest.
func (a *nativeActivity) pop() (Event, bool) {
	a.mu.Lock()
	if len(a.lifecycleEvents) > 0 {
		event := a.lifecycleEvents[0]
		a.lifecycleEvents = slices.Delete(a.lifecycleEvents, 0, 1)
		a.mu.Unlock()
		return event, true
	}
	events := a.events
	a.mu.Unlock()
	if events == nil {
		return Event{}, false
	}
	return events.Pop()
}

// wait blocks until an event is queued or wakeUp is called, returning at once
// while events are queued.
func (a *nativeActivity) wait() {
	a.mu.Lock()
	queued := a.events == nil || len(a.lifecycleEvents) > 0 || a.events.Len() > 0
	a.mu.Unlock()
	if queued {
		return
	}
	<-a.wakeSignal
}

// wakeUp unblocks wait. It may be called from any goroutine.
func (a *nativeActivity) wakeUp() {
	select {
	case a.wakeSignal <- struct{}{}:
	default:
	}
}

// current answers the bound activity, and false while none is bound.
func (a *nativeActivity) current() (AndroidActivity, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.activity, a.activityHandle != 0
}

// isStarted answers whether an activity has ever been bound: the first binds
// the event queue.
func (a *nativeActivity) isStarted() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.events != nil
}

// isCloseRequested answers whether the window was asked to close.
func (a *nativeActivity) isCloseRequested() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closeRequested
}

// isNightMode answers whether the configuration's UI mode is night.
func (a *nativeActivity) isNightMode() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.nightMode
}

// handle answers the held native window, or the leaving one until the app
// released its surface on it, and zero while none.
func (a *nativeActivity) handle() uintptr {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.nativeWindow != 0 {
		return a.nativeWindow
	}
	return a.leavingNativeWindow
}

// physicalSize answers the native window's size in pixels, 0x0 while none.
func (a *nativeActivity) physicalSize() (width, height int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.width, a.height
}

// logicalSize answers the native window's size in DIP.
func (a *nativeActivity) logicalSize() (width, height int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.logicalSizeLocked()
}

// scale answers the configuration's density over the medium density.
func (a *nativeActivity) scale() float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return convertDensityToScale(a.density)
}

// monitorMetrics answers the display as the last native window measured it,
// and false before the first.
func (a *nativeActivity) monitorMetrics() (MonitorMetrics, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.monitorMetricsLocked()
}

func (a *nativeActivity) configureLocked(density int, nightMode bool) {
	a.nightMode = nightMode
	if density == a.density {
		return
	}
	a.density = density
	width, height := a.logicalSizeLocked()
	a.enqueue(Event{Type: EventScaleChanged, ScaleFactor: convertDensityToScale(density), Width: width, Height: height})
	a.enqueue(Event{Type: EventResize, Width: width, Height: height, PhysicalWidth: a.width, PhysicalHeight: a.height})
	if a.monitor.record(a.monitorMetricsLocked()) {
		a.enqueue(Event{Type: EventMonitorChanged})
	}
}

func (a *nativeActivity) resizeLocked(width, height int) {
	if width == a.width && height == a.height {
		return
	}
	a.width = width
	a.height = height
	if width > 0 && height > 0 {
		a.monitorWidth = width
		a.monitorHeight = height
	}
	logicalWidth, logicalHeight := a.logicalSizeLocked()
	a.enqueue(Event{Type: EventResize, Width: logicalWidth, Height: logicalHeight, PhysicalWidth: width, PhysicalHeight: height})
	if a.monitor.record(a.monitorMetricsLocked()) {
		a.enqueue(Event{Type: EventMonitorChanged})
	}
}

func (a *nativeActivity) logicalSizeLocked() (width, height int) {
	scale := convertDensityToScale(a.density)
	return int(math.Round(float64(a.width) / scale)), int(math.Round(float64(a.height) / scale))
}

func (a *nativeActivity) monitorMetricsLocked() (MonitorMetrics, bool) {
	if a.monitorWidth == 0 {
		return MonitorMetrics{}, false
	}
	return MonitorMetrics{Width: a.monitorWidth, Height: a.monitorHeight, Scale: convertDensityToScale(a.density)}, true
}

// enqueue queues event for the open window, and drops it while none is open.
func (a *nativeActivity) enqueue(event Event) {
	if a.window == nil {
		return
	}
	event.WindowID = a.window.id
	a.events.Push(event)
	a.wakeUp()
}

// enqueueLifecycle queues event where it is never dropped, whether the window
// is open or not.
func (a *nativeActivity) enqueueLifecycle(event Event) {
	a.lifecycleEvents = append(a.lifecycleEvents, event)
	a.wakeUp()
}

// dropQueuedSurfaceCreatedLocked removes an EventSurfaceCreated the app has
// not popped, and answers whether there was one: the app made no surface on
// the native window it told of.
func (a *nativeActivity) dropQueuedSurfaceCreatedLocked() bool {
	before := len(a.lifecycleEvents)
	a.lifecycleEvents = slices.DeleteFunc(a.lifecycleEvents, func(event Event) bool {
		return event.Type == EventSurfaceCreated
	})
	return len(a.lifecycleEvents) < before
}

// convertDensityToScale answers the scale of an AConfiguration density.
func convertDensityToScale(density int) float64 {
	switch density {
	case densityDefault, densityAny, densityNone:
		return 1
	}
	return float64(density) / densityMedium
}
