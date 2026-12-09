package platform

import (
	"errors"
	"math"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
)

// Densities AConfiguration_getDensity answers that the scale reads apart: the
// medium density is scale 1, and the three that name no density count as it.
const (
	densityDefault = 0      // ACONFIGURATION_DENSITY_DEFAULT
	densityMedium  = 160    // ACONFIGURATION_DENSITY_MEDIUM, mdpi
	densityAny     = 0xfffe // ACONFIGURATION_DENSITY_ANY
	densityNone    = 0xffff // ACONFIGURATION_DENSITY_NONE
)

// Motion actions, tool types and keys of the NDK's input.h that the input
// thread reads apart.
const (
	motionActionMask              = 0xff   // AMOTION_EVENT_ACTION_MASK
	motionActionPointerIndexMask  = 0xff00 // AMOTION_EVENT_ACTION_POINTER_INDEX_MASK
	motionActionPointerIndexShift = 8      // AMOTION_EVENT_ACTION_POINTER_INDEX_SHIFT

	motionActionDown        = 0 // AMOTION_EVENT_ACTION_DOWN
	motionActionUp          = 1 // AMOTION_EVENT_ACTION_UP
	motionActionMove        = 2 // AMOTION_EVENT_ACTION_MOVE
	motionActionCancel      = 3 // AMOTION_EVENT_ACTION_CANCEL
	motionActionPointerDown = 5 // AMOTION_EVENT_ACTION_POINTER_DOWN
	motionActionPointerUp   = 6 // AMOTION_EVENT_ACTION_POINTER_UP
	motionActionHoverMove   = 7 // AMOTION_EVENT_ACTION_HOVER_MOVE

	toolTypeStylus = 2 // AMOTION_EVENT_TOOL_TYPE_STYLUS
	toolTypeMouse  = 3 // AMOTION_EVENT_TOOL_TYPE_MOUSE
	toolTypeEraser = 4 // AMOTION_EVENT_TOOL_TYPE_ERASER

	keyActionDown = 0  // AKEY_EVENT_ACTION_DOWN
	keyActionUp   = 1  // AKEY_EVENT_ACTION_UP
	keyCodeBack   = 4  // AKEYCODE_BACK
	keyCodeEnter  = 66 // AKEYCODE_ENTER
	keyCodeDel    = 67 // AKEYCODE_DEL, backspace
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
// callbacks and the input thread tell it. The callbacks run on the Java main
// thread, and they and the input thread only record and queue events, never
// calling into the App; the program thread reads it and pops the events.
// Events are queued only while the one window is open, but for the
// lifecycle's own: EventSuspended, EventResumed and EventMemoryWarning. The one wait is onNativeWindowDestroyed's, for the app to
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

	// insets is what covers the window's edges, in pixels, as GoGPUActivity
	// last told: zero until it tells, and under a plain NativeActivity.
	insets WindowInsets

	// primaryPointer is the ID of the pointer down first, while
	// hasPrimaryPointer: from a motion's first down until that pointer lifts or
	// the motion is canceled.
	primaryPointer    int32
	hasPrimaryPointer bool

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

	// setKeyboardVisible calls the activity's showKeyboard or hideKeyboard,
	// GoGPUActivity's, and answers false when it has none. It may be called
	// from any thread, and is called with mu held, as finish is.
	setKeyboardVisible func(activity AndroidActivity, visible bool) bool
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

// reportMotion queues the pointer events of a motion event: a down or an up
// of the pointer its action indexes, a move of every pointer it holds, a
// cancel, as an EventPointerUp, of every pointer still down, and a move with
// no buttons of a hovering pointer. The pointer down first, while no other
// is, is the primary one until it lifts. Positions and contact sizes are in
// DIP. Any other motion queues nothing.
func (a *nativeActivity) reportMotion(motion motionEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	index := int(motion.action&motionActionPointerIndexMask) >> motionActionPointerIndexShift
	if index >= len(motion.pointers) {
		return
	}
	switch motion.action & motionActionMask {
	case motionActionDown:
		a.primaryPointer = motion.pointers[index].id
		a.hasPrimaryPointer = true
		a.enqueuePointer(gpucontext.PointerDown, motion, index)
	case motionActionPointerDown:
		a.enqueuePointer(gpucontext.PointerDown, motion, index)
	case motionActionUp, motionActionPointerUp:
		a.enqueuePointer(gpucontext.PointerUp, motion, index)
		if motion.pointers[index].id == a.primaryPointer {
			a.hasPrimaryPointer = false
		}
	case motionActionMove, motionActionHoverMove:
		for index := range motion.pointers {
			a.enqueuePointer(gpucontext.PointerMove, motion, index)
		}
	case motionActionCancel:
		for index := range motion.pointers {
			a.enqueuePointer(gpucontext.PointerCancel, motion, index)
		}
		a.hasPrimaryPointer = false
	}
}

// reportKey queues the back key's down and up as KeyBrowserBack's, and
// answers whether the key was handled: back always is, so the system never
// finishes the activity on its own, and every other key is the system's, the
// volume keys among them.
func (a *nativeActivity) reportKey(action, keyCode int32) (handled bool) {
	if keyCode != keyCodeBack {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch action {
	case keyActionDown:
		a.enqueue(Event{Type: EventKeyDown, Key: gpucontext.KeyBrowserBack})
	case keyActionUp:
		a.enqueue(Event{Type: EventKeyUp, Key: gpucontext.KeyBrowserBack})
	}
	return true
}

// reportTextChange queues a change of GoGPUActivity's hidden text field, from
// was to now: a backspace press for every rune of was after the two strings'
// common prefix, then an EventChar for every rune of now after it.
func (a *nativeActivity) reportTextChange(was, now string) {
	common := 0
	for common < len(was) && common < len(now) {
		wasRune, size := utf8.DecodeRuneInString(was[common:])
		if nowRune, _ := utf8.DecodeRuneInString(now[common:]); nowRune != wasRune {
			break
		}
		common += size
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for range utf8.RuneCountInString(was[common:]) {
		a.enqueueKeyPress(gpucontext.KeyBackspace)
	}
	for _, char := range now[common:] {
		a.enqueue(Event{Type: EventChar, Char: char})
	}
}

// reportTextKey queues a key GoGPUActivity's hidden text field does not edit
// itself as its press: del in an empty field as a backspace, and the
// keyboard's action as enter. Any other key queues nothing.
func (a *nativeActivity) reportTextKey(keyCode int32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch keyCode {
	case keyCodeDel:
		a.enqueueKeyPress(gpucontext.KeyBackspace)
	case keyCodeEnter:
		a.enqueueKeyPress(gpucontext.KeyEnter)
	}
}

// reportInsets records what covers the window's edges, in pixels, and tells
// the open window when it changed.
func (a *nativeActivity) reportInsets(insets WindowInsets) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if insets == a.insets {
		return
	}
	a.insets = insets
	a.enqueue(Event{Type: EventInsetsChanged})
}

// showKeyboard shows or hides the on-screen keyboard of the bound activity,
// and answers whether it has one: a GoGPUActivity, with its hidden text field.
func (a *nativeActivity) showKeyboard(visible bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.activityHandle == 0 || a.setKeyboardVisible == nil {
		return false
	}
	return a.setKeyboardVisible(a.activity, visible)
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

// windowInsets answers what covers the window's edges, in DIP.
func (a *nativeActivity) windowInsets() WindowInsets {
	a.mu.Lock()
	defer a.mu.Unlock()
	scale := convertDensityToScale(a.density)
	divide := func(insets Insets) Insets {
		return Insets{Left: insets.Left / scale, Top: insets.Top / scale, Right: insets.Right / scale, Bottom: insets.Bottom / scale}
	}
	return WindowInsets{
		DisplayCutout:    divide(a.insets.DisplayCutout),
		SystemBars:       divide(a.insets.SystemBars),
		OnScreenKeyboard: divide(a.insets.OnScreenKeyboard),
	}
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
	if a.insets != (WindowInsets{}) {
		a.enqueue(Event{Type: EventInsetsChanged})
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

// enqueueKeyPress queues key's down and up.
func (a *nativeActivity) enqueueKeyPress(key gpucontext.Key) {
	a.enqueue(Event{Type: EventKeyDown, Key: key})
	a.enqueue(Event{Type: EventKeyUp, Key: key})
}

// enqueueLifecycle queues event where it is never dropped, whether the window
// is open or not.
func (a *nativeActivity) enqueueLifecycle(event Event) {
	a.lifecycleEvents = append(a.lifecycleEvents, event)
	a.wakeUp()
}

// enqueuePointer queues the pointer event of the pointer at index, a cancel
// as an EventPointerUp. A hover move holds no button; any other event is of
// the primary button, or of the eraser's for an eraser, held from its down to
// its up.
func (a *nativeActivity) enqueuePointer(pointerType gpucontext.PointerEventType, motion motionEvent, index int) {
	pointer := motion.pointers[index]
	scale := convertDensityToScale(a.density)
	event := gpucontext.PointerEvent{
		Type:        pointerType,
		PointerID:   int(pointer.id),
		X:           float64(pointer.x) / scale,
		Y:           float64(pointer.y) / scale,
		Pressure:    pointer.pressure,
		Width:       float32(float64(pointer.touchMajor) / scale),
		Height:      float32(float64(pointer.touchMinor) / scale),
		PointerType: convertToolType(pointer.toolType),
		IsPrimary:   a.hasPrimaryPointer && pointer.id == a.primaryPointer,
		Button:      gpucontext.ButtonNone,
		Timestamp:   time.Duration(motion.eventTime),
	}
	button := gpucontext.ButtonLeft
	buttons := gpucontext.ButtonsLeft
	if pointer.toolType == toolTypeEraser {
		button = gpucontext.ButtonEraser
		buttons = gpucontext.ButtonsEraser
	}
	switch {
	case motion.action&motionActionMask == motionActionHoverMove:
		event.IsPrimary = true
	case pointerType == gpucontext.PointerDown:
		event.Button = button
		event.Buttons = buttons
	case pointerType == gpucontext.PointerMove:
		event.Buttons = buttons
	case pointerType == gpucontext.PointerUp:
		event.Button = button
	}
	eventType := EventPointerUp
	switch pointerType {
	case gpucontext.PointerDown:
		eventType = EventPointerDown
	case gpucontext.PointerMove:
		eventType = EventPointerMove
	}
	a.enqueue(Event{Type: eventType, Pointer: event})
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

// convertToolType answers the PointerType of an AMotionEvent tool type: a
// stylus and an eraser are a pen, a mouse is a mouse, and a finger, or a tool
// Android does not know, is touch.
func convertToolType(toolType int32) gpucontext.PointerType {
	switch toolType {
	case toolTypeStylus, toolTypeEraser:
		return gpucontext.PointerTypePen
	case toolTypeMouse:
		return gpucontext.PointerTypeMouse
	}
	return gpucontext.PointerTypeTouch
}
