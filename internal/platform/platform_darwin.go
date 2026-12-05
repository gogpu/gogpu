//go:build darwin

package platform

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/dvoyni/gogpu/internal/platform/darwin"
	"github.com/dvoyni/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
)

// darwinWindow holds all per-window state for a macOS window.
type darwinWindow struct {
	window          *darwin.Window
	surface         *darwin.Surface
	config          Config
	id              WindowID
	shouldClose     bool
	events          *eventqueue.Queue[Event]
	eventMu         sync.Mutex // guards pollEvents/WaitEvents coordination (not the queue itself)
	imeMu           sync.Mutex // guards AppKit NSTextInputClient state
	imeDestroyed    bool       // native view/window has been torn down
	ime             macIMEState
	imeKey          macIMEKeyState  // guarded by imeMu; updated during interpretKeyEvents
	imeConsumedKeys map[uint16]bool // accessed on the event thread

	// Mouse state tracking
	pointerX      float64
	pointerY      float64
	buttons       gpucontext.Buttons
	modifiers     gpucontext.Modifiers
	mouseInWindow bool

	// Frameless window state
	frameless       bool
	hitTestCallback func(x, y float64) gpucontext.HitTestResult

	callbackMu sync.RWMutex

	// Timestamp reference for event timing
	startTime time.Time

	// Last known scale factor for change detection in PrepareFrame.
	lastScale float64

	// Physical framebuffer dimensions (device pixels) for cross-DPI change detection.
	// Zero-initialized so the first pollEvents call always emits EventResize with
	// the actual physical size, signaling the real display DPI to the app.
	physW int
	physH int

	// monitor is what the window last reported with EventMonitorChanged.
	monitor monitorReport
	// screenChanged holds a change of the window's screen, or of a screen's
	// parameters, until pollEvents reports what it changed. A window starts
	// with one, so the first poll reports a screen not known at creation.
	screenChanged bool

	// Focus tracking: last known key window status for change detection. A
	// window starts unfocused, so the first poll that finds it key reports
	// its focus, as the other platforms report a window focused at open.
	lastKeyWindow bool

	// cursor applies the cursor mode, released while the window is not key.
	cursor darwinCursor
}

// darwinPlatform implements Platform for macOS using Cocoa/AppKit.
// Holds process-level state and a primary window for single-window API.
type darwinPlatform struct {
	mu  sync.RWMutex
	app *darwin.Application

	// Primary window for backward-compatible single-window API.
	primary *darwinWindow

	windows []*darwinWindow

	// pending menu set before Init() was called
	pendingMenu []MenuItem
	hasPending  bool

	// keyboardLayout is the layout KeyLabel reads: the one in use at Init,
	// then the one each input source change brings. Main thread only, as is
	// keyboardLayoutChanged.
	keyboardLayout darwin.KeyboardLayout
	// keyboardLayoutChanged holds a layout change until PollEvents reports it.
	keyboardLayoutChanged bool
	// inputSourceObserver reports input source changes from Init to Destroy.
	inputSourceObserver darwin.InputSourceObserver

	// screenParametersChanged holds a change of a screen's mode or scale, or
	// of the set of screens, until PollEvents hands it to every window. Main
	// thread only.
	screenParametersChanged bool
	// screenParametersObserver reports screen parameter changes from Init to
	// Destroy.
	screenParametersObserver darwin.ScreenParametersObserver
}

// newPlatformManager returns a PlatformManager for macOS.
func newPlatformManager() PlatformManager {
	return &darwinPlatform{}
}

// ScaleFactor implements PlatScaleProvider.
// Returns the primary window's backing scale factor when a window exists;
// otherwise queries [NSScreen mainScreen].backingScaleFactor directly.
// This mirrors the Flutter/GLFW pattern: the main screen DPI is available
// from process start, before NSApplication or any window is created.
func (p *darwinPlatform) ScaleFactor() float64 {
	p.mu.RLock()
	pw := p.primary
	p.mu.RUnlock()
	if pw != nil && pw.window != nil {
		return pw.window.BackingScaleFactor()
	}
	return darwin.MainScreenScaleFactor()
}

// --- PlatformManager implementation on darwinPlatform ---

// Init initializes the macOS platform subsystem (process-level, no window).
func (p *darwinPlatform) Init() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.app = darwin.GetApplication()
	if err := p.app.Init(); err != nil {
		return err
	}

	if p.hasPending {
		p.applyMenu(p.pendingMenu)
		p.hasPending = false
	}

	// The layout is known from the start, so none is reported for it.
	// Without these KeyLabel answers 0, as on platforms that can't tell.
	p.keyboardLayout, _ = darwin.CurrentKeyboardLayout()
	p.inputSourceObserver, _ = darwin.ObserveInputSourceChanges(func() {
		if layout, err := darwin.CurrentKeyboardLayout(); err == nil {
			p.updateKeyboardLayout(layout)
		}
	})
	p.screenParametersObserver, _ = darwin.ObserveScreenParameterChanges(func() {
		p.screenParametersChanged = true
		darwin.WakeEventLoop()
	})

	return nil
}

// CreateWindow creates a macOS window with the given configuration.
func (p *darwinPlatform) CreateWindow(config Config) (PlatformWindow, error) {
	id := NewWindowID()
	w := &darwinWindow{
		config:    config,
		frameless: config.Frameless,
		startTime: time.Now(),
		id:        id,
		events:    eventqueue.New[Event](eventqueue.DefaultCapacity),

		screenChanged: true,
	}

	windowConfig := darwin.WindowConfig{
		Title:             config.Title,
		Width:             config.Width,
		Height:            config.Height,
		Resizable:         config.Resizable,
		Fullscreen:        config.Fullscreen,
		Frameless:         config.Frameless,
		Transparent:       config.Transparent,
		TabbingMode:       config.TabbingMode,
		TabbingIdentifier: config.TabbingIdentifier,
	}

	window, err := darwin.NewWindow(windowConfig)
	if err != nil {
		return nil, err
	}
	w.window = window
	w.cursor = darwinCursor{system: windowCursorSystem{window: window}}
	// The screen the window opens on is known without an event.
	w.monitor.record(screenMonitorMetrics(window))

	// Create Metal surface for GPU rendering.
	// Note: Surface is created before window is shown, but drawable size
	// is set after Show() when window has valid dimensions.
	surface, err := darwin.NewSurface(window, config.Transparent)
	if err != nil {
		// Non-fatal: window works without Metal surface
		// This allows the window to still be used with software rendering
		w.surface = nil
	} else {
		w.surface = surface
	}

	p.mu.Lock()
	p.windows = append(p.windows, w)
	if p.primary == nil {
		p.primary = w
	}
	p.mu.Unlock()

	// Install drag-and-drop handler on the content view.
	// The handler receives NSDragging protocol events from GoGPUView and pushes
	// them to the window's event queue, matching the event queue pattern used
	// by Windows (WM_DROPFILES) and X11 (XDND).
	contentView := window.ContentView()
	if !contentView.IsNil() {
		window.SetContentCursor(darwin.ShapeCursor(0))
		darwin.SetViewDragHandler(contentView, func(de darwin.DragEvent) {
			// Y-flip: macOS uses bottom-left origin, we use top-left.
			// w.config.Height is in logical points, matching macOS coordinates.
			flippedY := float64(w.config.Height) - de.Y

			switch de.Type {
			case darwin.DragEventEnter:
				w.events.Push(Event{
					WindowID:  w.id,
					Type:      EventDragEnter,
					DragPaths: de.Paths,
					DragX:     de.X,
					DragY:     flippedY,
				})
			case darwin.DragEventMove:
				w.events.Push(Event{
					WindowID: w.id,
					Type:     EventDragMove,
					DragX:    de.X,
					DragY:    flippedY,
				})
			case darwin.DragEventDrop:
				w.events.Push(Event{
					WindowID:  w.id,
					Type:      EventDragDrop,
					DragPaths: de.Paths,
					DragX:     de.X,
					DragY:     flippedY,
				})
			case darwin.DragEventLeave:
				w.events.Push(Event{
					WindowID: w.id,
					Type:     EventDragLeave,
				})
			}
			darwin.WakeEventLoop()
		})

		// AppKit invokes these callbacks on the main thread while routing a
		// key event through NSTextInputClient. Keep the native bridge thin and
		// convert Cocoa's UTF-16 ranges at the platform boundary.
		darwin.SetViewTextInputHandler(contentView, darwin.TextInputHandler{
			Command: w.handleMacIMECommand,
			SetMarkedText: func(text darwin.ID, selectedLocation, selectedLength,
				replacementLocation, replacementLength uintptr) {
				w.handleMacSetMarkedText(text, selectedLocation, selectedLength,
					replacementLocation, replacementLength)
			},
			InsertText: func(text darwin.ID, replacementLocation, replacementLength uintptr) bool {
				return w.handleMacInsertText(text, replacementLocation, replacementLength)
			},
			UnmarkText: func() {
				w.handleMacUnmarkText()
			},
		})
	}

	dw := &darwinPlatformWindow{
		platform:         p,
		id:               id,
		window:           w.window,
		owner:            w,
		frameless:        config.Frameless,
		fullscreenOnShow: config.Fullscreen,
	}

	if config.MinWidth > 0 || config.MinHeight > 0 {
		dw.SetMinSize(config.MinWidth, config.MinHeight)
	}
	if config.MaxWidth > 0 || config.MaxHeight > 0 {
		dw.SetMaxSize(config.MaxWidth, config.MaxHeight)
	}

	return dw, nil
}

// PollEvents processes pending macOS events. Each NSEvent is routed to the
// darwinWindow that owns it, as WaitEvents routes them.
func (p *darwinPlatform) PollEvents() Event {
	p.mu.RLock()
	defer p.mu.RUnlock()

	// Return queued events first (from previous processing).
	for _, w := range p.windows {
		if e, ok := w.events.Pop(); ok {
			return e
		}
	}

	// AppKit's events are drained even with no window open: a window
	// destroyed last leaves the screen only once they are.
	if p.app != nil {
		p.app.PollEventsWithHandler(makeEventRouter(p.windows, p.keyWindow()))
	}

	if p.keyboardLayoutChanged {
		p.keyboardLayoutChanged = false
		return Event{Type: EventKeyboardLayoutChanged}
	}

	if p.screenParametersChanged {
		p.screenParametersChanged = false
		for _, w := range p.windows {
			w.eventMu.Lock()
			w.screenChanged = true
			w.eventMu.Unlock()
		}
	}

	for _, w := range p.windows {
		e := w.pollEvents()
		if e.Type != EventNone {
			return e
		}
	}
	return Event{Type: EventNone}
}

// WaitEvents blocks until at least one OS event is available, then processes
// all pending events. Uses [NSApp nextEventMatchingMask:untilDate:inMode:dequeue:]
// with distantFuture, which blocks at kernel level via mach_msg for 0% CPU idle.
//
// Each NSEvent is routed to the darwinWindow that owns it, as makeEventRouter
// describes.
func (p *darwinPlatform) WaitEvents() {
	p.mu.RLock()
	keyWin := p.keyWindow()
	// Snapshot the window list for routing — avoids holding mu during dispatch.
	wins := make([]*darwinWindow, len(p.windows))
	copy(wins, p.windows)
	p.mu.RUnlock()

	if p.app != nil {
		p.app.WaitEventsWithHandler(makeEventRouter(wins, keyWin))
	}

	// Check for resize after all events have been processed.
	if keyWin != nil {
		keyWin.eventMu.Lock()
		keyWin.checkResize()
		keyWin.eventMu.Unlock()
	}
}

// WakeUp unblocks WaitEvents from any goroutine by posting a synthetic
// NSEventTypeApplicationDefined event. This is thread-safe per Apple
// documentation and is the standard pattern used by GLFW, winit, SDL, and Qt.
func (p *darwinPlatform) WakeUp() {
	if p.app != nil {
		p.app.PostEmptyEvent()
	}
}

// Destroy closes all windows and releases resources.
func (p *darwinPlatform) Destroy() {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, w := range p.windows {
		w.destroy()
	}
	p.windows = nil
	p.primary = nil

	p.inputSourceObserver.Stop()
	p.screenParametersObserver.Stop()

	if p.app != nil {
		p.app.Destroy()
		p.app = nil
	}
}

// KeyLabel answers the character the layout in use prints on key, unshifted:
// what UCKeyTranslate displays for its virtual key code, with no modifier
// down. A dead key answers its own character.
func (p *darwinPlatform) KeyLabel(key gpucontext.Key) rune {
	keyCode, ok := macKeyCodeOfKey(key)
	if !ok {
		return 0
	}
	return p.keyboardLayout.Label(keyCode)
}

// --- darwinPlatformWindow implements PlatformWindow ---

// darwinPlatformWindow wraps darwinPlatform to implement PlatformWindow.
type darwinPlatformWindow struct {
	platform        *darwinPlatform
	id              WindowID
	window          *darwin.Window
	owner           *darwinWindow
	lastScale       float64
	frameless       bool
	hitTestCallback func(x, y float64) gpucontext.HitTestResult
	callbackMu      sync.RWMutex

	// fullscreenOnShow holds Config.Fullscreen until the first Show:
	// toggleFullScreen: puts a hidden window on screen, so a window opened
	// fullscreen enters fullscreen once it is shown.
	fullscreenOnShow bool
}

func (dw *darwinPlatformWindow) ID() WindowID { return dw.id }

func (dw *darwinPlatformWindow) GetHandle() (instance uintptr, window uintptr) {
	if dw.window == nil {
		return 0, 0
	}
	metalLayer := dw.window.MetalLayer()
	if metalLayer != 0 {
		return 0, metalLayer.Ptr()
	}
	return 0, dw.window.ViewHandle()
}

func (dw *darwinPlatformWindow) LogicalSize() (int, int) {
	if dw.window != nil {
		return dw.window.Size()
	}

	return 0, 0
}

func (dw *darwinPlatformWindow) PhysicalSize() (int, int) {
	if dw.window != nil {
		return dw.window.FramebufferSize()
	}
	return 0, 0
}

func (dw *darwinPlatformWindow) ScaleFactor() float64 {
	if dw.window == nil {
		return 1.0
	}
	return dw.window.BackingScaleFactor()
}

func (dw *darwinPlatformWindow) ShouldClose() bool {
	if dw.window != nil {
		return dw.window.ShouldClose()
	}
	return false
}

// InSizeMove returns true while the user is dragging a resize handle.
// Mirrors the Win32 WM_ENTERSIZEMOVE / WM_EXITSIZEMOVE semantics: when true,
// the app-level event loop suppresses resize events so the GPU surface is not
// reconfigured on every mouse-move tick. A final resize fires on release.
func (dw *darwinPlatformWindow) InSizeMove() bool {
	if dw.window != nil {
		return dw.window.InLiveResize()
	}
	return false
}

// SetLiveResizeHook implements platform.LiveResizeRenderer for macOS.
// The hook is invoked on every windowDidResize: notification so the app layer
// can reconfigure the GPU surface and render a frame during live resize.
func (dw *darwinPlatformWindow) SetLiveResizeHook(fn func()) {
	if dw.window != nil {
		dw.window.SetLiveResizeHook(fn)
	}
}

// SetLiveResizePhaseHooks implements platform.LiveResizePhaser for macOS.
// start fires on windowWillStartLiveResize:, end on windowDidEndLiveResize:.
func (dw *darwinPlatformWindow) SetLiveResizePhaseHooks(start, end func()) {
	if dw.window != nil {
		dw.window.SetLiveResizePhaseHooks(start, end)
	}
}

// SetHeaderAlignment implements platform.HeaderAligner for macOS.
func (dw *darwinPlatformWindow) SetHeaderAlignment(alignment int) {
	if dw.window != nil {
		dw.window.SetHeaderAlignment(alignment)
	}
}

func (dw *darwinPlatformWindow) SetTitle(title string) {
	if dw.window != nil {
		dw.window.SetTitle(title)
	}
}

func (dw *darwinPlatformWindow) SetMinSize(width, height int) {
	if dw.window != nil {
		dw.window.SetMinSize(float64(width), float64(height))
	}
}

func (dw *darwinPlatformWindow) SetMaxSize(width, height int) {
	if dw.window != nil {
		dw.window.SetMaxSize(float64(width), float64(height))
	}
}

// RequestSize resizes the window's content area to the given logical size.
// Delegates to darwin.Window.RequestSize which uses setContentSize: and
// skips fullscreen/zoomed windows.
func (dw *darwinPlatformWindow) RequestSize(width, height int) {
	if dw.window != nil {
		dw.window.RequestSize(width, height)
	}
}

func (dw *darwinPlatformWindow) PrepareFrame() PrepareFrameResult {
	if dw.window == nil {
		return PrepareFrameResult{ScaleFactor: 1.0}
	}

	scale := dw.window.BackingScaleFactor()
	physW, physH := dw.window.FramebufferSize()

	scaleChanged := dw.lastScale != 0 && dw.lastScale != scale
	dw.lastScale = scale

	return PrepareFrameResult{
		ScaleChanged:   scaleChanged,
		ScaleFactor:    scale,
		PhysicalWidth:  uint32(physW),
		PhysicalHeight: uint32(physH),
	}
}

// SetCursor sets the cursor shown while the mouse is over this window's
// content view and the window is key; each window keeps its own.
func (dw *darwinPlatformWindow) SetCursor(cursorID int) {
	if dw.window != nil {
		dw.window.SetContentCursor(darwin.ShapeCursor(cursorID))
	}
}

// SetCursorMode requests a cursor mode: Locked hides the cursor, detaches it
// from the mouse and reports relative motion in DeltaX/DeltaY; Confined keeps
// it visible inside the content area. The mode is released while the window
// is not key and taken again when it is.
func (dw *darwinPlatformWindow) SetCursorMode(mode int) { dw.owner.cursor.setMode(mode) }

// CursorMode returns the cursor mode in effect: Normal while the window is not
// key, whatever was requested.
func (dw *darwinPlatformWindow) CursorMode() int { return dw.owner.cursor.mode() }

// SetCursorPosition moves the cursor to a point in the content area
// (CGWarpMouseCursorPosition), which produces no mouse event. While Locked is
// requested the point is where releasing the lock puts the cursor.
func (dw *darwinPlatformWindow) SetCursorPosition(x, y float64) error {
	dw.owner.cursor.setPosition(x, y)
	return nil
}

func (dw *darwinPlatformWindow) SyncFrame() {}

func (dw *darwinPlatformWindow) SetFrameless(frameless bool) {
	dw.frameless = frameless

	if dw.window == nil {
		return
	}

	if frameless {
		dw.window.SetStyleMask(darwin.NSWindowStyleMaskBorderless | darwin.NSWindowStyleMaskResizable)
	} else {
		dw.window.SetStyleMask(
			darwin.NSWindowStyleMaskTitled | darwin.NSWindowStyleMaskClosable |
				darwin.NSWindowStyleMaskMiniaturizable | darwin.NSWindowStyleMaskResizable,
		)
	}
}

func (dw *darwinPlatformWindow) IsFrameless() bool {
	return dw.frameless
}

func (dw *darwinPlatformWindow) SetHitTestCallback(fn func(x, y float64) gpucontext.HitTestResult) {
	dw.callbackMu.Lock()
	defer dw.callbackMu.Unlock()
	dw.hitTestCallback = fn
}

func (dw *darwinPlatformWindow) Minimize() {
	if dw.window != nil {
		dw.window.Miniaturize()
	}
}

func (dw *darwinPlatformWindow) Maximize() {
	if dw.window != nil {
		dw.window.Zoom()
	}
}

func (dw *darwinPlatformWindow) IsMaximized() bool {
	if dw.window != nil {
		return dw.window.IsZoomed()
	}
	return false
}

func (dw *darwinPlatformWindow) Close() {
	if dw.window != nil {
		dw.window.Close()
	}
}

func (dw *darwinPlatformWindow) Show() {
	if dw.window == nil {
		return
	}
	dw.window.Show()
	dw.platform.mu.RLock()
	var surface *darwin.Surface
	for _, w := range dw.platform.windows {
		if w.id == dw.id {
			surface = w.surface
			break
		}
	}
	dw.platform.mu.RUnlock()
	if surface != nil {
		surface.UpdateSize()
	}
	if dw.fullscreenOnShow {
		dw.fullscreenOnShow = false
		dw.SetFullscreen(true)
	}
}

// Hide hides the window.
func (dw *darwinPlatformWindow) Hide() {
	if dw.window != nil {
		dw.window.Hide()
	}
}

// SetPosition moves the window to the given logical screen position.
func (dw *darwinPlatformWindow) SetPosition(x, y int) {
	if dw.window != nil {
		dw.window.SetPosition(x, y)
	}
}

func (dw *darwinPlatformWindow) SetOnClose(fn func() bool) {
	if dw.window != nil {
		dw.window.SetOnClose(fn)
	}
}

// SetFullscreen enters or exits native macOS fullscreen mode.
// Uses NSWindow toggleFullScreen: which provides the standard animation.
func (dw *darwinPlatformWindow) SetFullscreen(fullscreen bool) {
	if dw.window == nil {
		return
	}
	// Only toggle if current state differs from desired state.
	if fullscreen != dw.window.IsFullScreen() {
		dw.window.ToggleFullScreen()
	}
}

// IsFullscreen returns true if the window is in native macOS fullscreen mode.
func (dw *darwinPlatformWindow) IsFullscreen() bool {
	if dw.window != nil {
		return dw.window.IsFullScreen()
	}
	return false
}

// MonitorMetrics returns what the screen most of the window is on measures.
func (dw *darwinPlatformWindow) MonitorMetrics() (MonitorMetrics, bool) {
	return screenMonitorMetrics(dw.window)
}

func (dw *darwinPlatformWindow) SetModalFrameCallback(_ func()) {}

func (dw *darwinPlatformWindow) BlitPixels(pixels []byte, width, height int) error {
	if dw.window == nil {
		return fmt.Errorf("gogpu: darwin BlitPixels: no window")
	}

	cgImage, err := darwin.CreateCGImageFromRGBA(pixels, width, height)
	if err != nil {
		return fmt.Errorf("gogpu: darwin BlitPixels: %w", err)
	}
	defer darwin.ReleaseCGImage(cgImage)

	contentView := dw.window.ContentView()
	if contentView.IsNil() {
		return fmt.Errorf("gogpu: darwin BlitPixels: no content view")
	}

	contentView.SendBool(darwin.RegisterSelector("setWantsLayer:"), true)

	layerID := contentView.Send(darwin.RegisterSelector("layer"))
	if layerID.IsNil() {
		return fmt.Errorf("gogpu: darwin BlitPixels: no layer")
	}

	layerID.SendPtr(darwin.RegisterSelector("setContents:"), cgImage)
	layerID.SendBool(darwin.RegisterSelector("setNeedsDisplay:"), true)
	contentView.SendBool(darwin.RegisterSelector("setNeedsDisplay:"), true)

	return nil
}

// StartDrag initiates an outgoing drag-and-drop via macOS NSDragging.
func (dw *darwinPlatformWindow) StartDrag(paths []string, done func(DragResult)) {
	startDragDarwin(dw.window, paths, done)
}

// Destroy closes the window at once with its surface. The next window still
// open becomes the primary. A second Destroy does nothing.
func (dw *darwinPlatformWindow) Destroy() {
	p := dw.platform
	p.mu.Lock()
	index := slices.IndexFunc(p.windows, func(w *darwinWindow) bool { return w.id == dw.id })
	if index < 0 {
		p.mu.Unlock()
		return
	}
	w := p.windows[index]
	p.windows = slices.Delete(p.windows, index, index+1)
	if p.primary == w {
		p.primary = nil
		if len(p.windows) > 0 {
			p.primary = p.windows[0]
		}
	}
	p.mu.Unlock()
	w.destroy()
	dw.window = nil
}

// destroy turns the window's IME off for good, gives back a cursor the window
// holds and clears its native handlers, then releases its surface and closes
// the window. A second destroy does nothing more.
func (w *darwinWindow) destroy() {
	w.imeMu.Lock()
	w.imeDestroyed = true
	w.ime.setEnabled(false)
	w.imeMu.Unlock()
	if w.window == nil {
		return
	}
	w.cursor.setMode(cursorModeNormal)
	if contentView := w.window.ContentView(); !contentView.IsNil() {
		darwin.ClearViewTextInputHandler(contentView)
		darwin.ClearViewDragHandler(contentView)
		darwin.ClearViewCursor(contentView)
	}
	if w.surface != nil {
		w.surface.Destroy()
		w.surface = nil
	}
	w.window.Destroy()
	w.window = nil
}

// keyWindow returns the window with keyboard focus, or the primary window when
// no other window has it. Called with p.mu held.
func (p *darwinPlatform) keyWindow() *darwinWindow {
	for _, w := range p.windows {
		if w.window != nil && w != p.primary && w.window.IsKeyWindow() {
			return w
		}
	}
	return p.primary
}

// updateKeyboardLayout holds layout for KeyLabel, and reports it unless it
// prints as the one held: an input method selected keeps typing with it.
func (p *darwinPlatform) updateKeyboardLayout(layout darwin.KeyboardLayout) {
	if layout.Equal(p.keyboardLayout) {
		return
	}
	p.keyboardLayout = layout
	p.keyboardLayoutChanged = true
	darwin.WakeEventLoop()
}

// makeEventRouter returns an event handler that routes each NSEvent to the
// darwinWindow that owns it via [NSEvent window]. This ensures pointer
// coordinates and event WindowIDs are attributed to the correct window even
// when a non-key window receives input. Events without an associated NSWindow
// (key events, system events) fall back to keyWin, and with no window to take
// them they are only dispatched to the application.
func makeEventRouter(windows []*darwinWindow, keyWin *darwinWindow) darwin.EventHandler {
	return func(event darwin.ID, eventType darwin.NSEventType) bool {
		target := keyWin
		if nsWin := darwin.GetEventWindow(event); !nsWin.IsNil() {
			for _, w := range windows {
				if w.window != nil && w.window.NSID() == nsWin {
					target = w
					break
				}
			}
		}
		if target == nil {
			return true
		}
		target.eventMu.Lock()
		defer target.eventMu.Unlock()
		return target.handleEvent(event, eventType)
	}
}

// pollEvents checks whether the window should close, and its size and focus,
// queuing what changed, then returns its first queued event. PollEvents has
// already routed the OS events to it.
func (w *darwinWindow) pollEvents() Event {
	w.eventMu.Lock()
	defer w.eventMu.Unlock()
	if w.window != nil {
		// Controller calls may cancel IME from a worker goroutine. Flush the
		// corresponding native marked range only after returning to AppKit's
		// main-thread event loop.
		w.flushNativeIMEReset(w.window.ContentView())
	}

	// Check if window should close — queue once, not every call.
	if !w.shouldClose && w.window != nil && w.window.ShouldClose() {
		w.shouldClose = true
		w.events.Push(Event{WindowID: w.id, Type: EventClose})
	}

	// Check for resize — queue if logical OR physical size changed.
	// RETINA-002: Do NOT call w.surface.Resize() here. PollEvents runs on the
	// main thread while the render thread operates on wgpu surface. Surface
	// reconfiguration is handled by the render thread via RequestResize.
	//
	// Physical-size tracking (physW/physH) catches Retina↔1× transitions
	// where logical dims are unchanged but the framebuffer resolution changes.
	if w.window != nil && !w.window.InLiveResize() {
		// Drain the screen-change signal from windowDidChangeScreen:.
		// The signal already woke WaitEvents; draining resets the channel
		// for the next display transition.
		select {
		case <-w.window.ScreenChangedCh():
			w.screenChanged = true
		default:
		}

		oldWidth, oldHeight := w.config.Width, w.config.Height
		oldPhysW, oldPhysH := w.physW, w.physH

		w.window.UpdateSize()
		newWidth, newHeight := w.window.Size()
		newPhysW, newPhysH := w.window.FramebufferSize()

		if newWidth != oldWidth || newHeight != oldHeight || newPhysW != oldPhysW || newPhysH != oldPhysH {
			w.config.Width = newWidth
			w.config.Height = newHeight
			w.physW = newPhysW
			w.physH = newPhysH

			// Detect scale change — emit ScaleChanged before Resize (ADR-059).
			newScale := w.window.BackingScaleFactor()
			if w.lastScale != 0 && w.lastScale != newScale {
				w.events.Push(Event{
					WindowID:    w.id,
					Type:        EventScaleChanged,
					ScaleFactor: newScale,
					Width:       newWidth,
					Height:      newHeight,
				})
			}
			w.lastScale = newScale

			w.events.Push(Event{
				WindowID:       w.id,
				Type:           EventResize,
				Width:          newWidth,
				Height:         newHeight,
				PhysicalWidth:  newPhysW,
				PhysicalHeight: newPhysH,
			})

			w.cursor.contentChanged()
		}
	}

	// Report the screen the window moved to, or a change of its parameters,
	// once a live resize no longer holds it.
	if w.screenChanged && w.window != nil && !w.window.InLiveResize() {
		w.screenChanged = false
		if w.monitor.record(screenMonitorMetrics(w.window)) {
			w.events.Push(Event{WindowID: w.id, Type: EventMonitorChanged})
		}
	}

	// Check for focus change — macOS uses key window status.
	// NSWindow.isKeyWindow is true when the window has keyboard focus.
	if w.window != nil {
		isKey := w.window.IsKeyWindow()
		if isKey != w.lastKeyWindow {
			w.lastKeyWindow = isKey
			if !isKey {
				w.CancelIME()
				w.flushNativeIMEReset(w.window.ContentView())
			}
			w.events.Push(Event{WindowID: w.id, Type: EventFocus, Focused: isKey})
		}
		// Release the cursor mode on focus loss, take it again on focus gain.
		w.cursor.update()
	}

	// Return first queued event, or EventNone.
	if e, ok := w.events.Pop(); ok {
		return e
	}

	return Event{Type: EventNone}
}

// handleEvent is called for each NSEvent during polling.
// It processes pointer and scroll events and dispatches them to callbacks.
// Returns true to let the event be dispatched to the application.
// Called with w.eventMu held.
func (w *darwinWindow) handleEvent(event darwin.ID, eventType darwin.NSEventType) bool {
	// Guard: ignore pointer/scroll events that arrive without an associated
	// NSWindow. When the cursor is over the desktop or another app's window,
	// [NSEvent window] is nil and locationInWindow returns screen-relative
	// coordinates that would produce phantom pointer events with garbage positions.
	switch eventType {
	case darwin.NSEventTypeLeftMouseDown, darwin.NSEventTypeLeftMouseUp,
		darwin.NSEventTypeRightMouseDown, darwin.NSEventTypeRightMouseUp,
		darwin.NSEventTypeOtherMouseDown, darwin.NSEventTypeOtherMouseUp,
		darwin.NSEventTypeMouseMoved, darwin.NSEventTypeLeftMouseDragged,
		darwin.NSEventTypeRightMouseDragged, darwin.NSEventTypeOtherMouseDragged,
		darwin.NSEventTypeMouseEntered, darwin.NSEventTypeMouseExited,
		darwin.NSEventTypeScrollWheel:
		if darwin.GetEventWindow(event).IsNil() {
			return true
		}
	}

	// Get event info
	info := darwin.GetEventInfo(event)

	// RETINA-001: Coordinates are in logical points (Cocoa points / DIP).
	// w.config.Width/Height are now logical, matching NSEvent coordinates.
	// No scaling needed — the coordinate system is consistently logical.

	// Y coordinate flip: macOS uses bottom-left origin, we need top-left.
	y := float64(w.config.Height) - info.LocationY

	// Update modifiers
	w.modifiers = extractModifiers(info.ModifierFlags)

	switch eventType {
	// Mouse button down events
	case darwin.NSEventTypeLeftMouseDown:
		w.buttons |= gpucontext.ButtonsLeft
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerDown, gpucontext.ButtonLeft, info, y)
		w.dispatchPointerEvent(ev)

	case darwin.NSEventTypeRightMouseDown:
		w.buttons |= gpucontext.ButtonsRight
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerDown, gpucontext.ButtonRight, info, y)
		w.dispatchPointerEvent(ev)

	case darwin.NSEventTypeOtherMouseDown:
		btn := buttonFromNumber(info.ButtonNumber)
		w.buttons |= buttonsFromNumber(info.ButtonNumber)
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerDown, btn, info, y)
		w.dispatchPointerEvent(ev)

	// Mouse button up events
	case darwin.NSEventTypeLeftMouseUp:
		w.buttons &^= gpucontext.ButtonsLeft
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerUp, gpucontext.ButtonLeft, info, y)
		w.dispatchPointerEvent(ev)

	case darwin.NSEventTypeRightMouseUp:
		w.buttons &^= gpucontext.ButtonsRight
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerUp, gpucontext.ButtonRight, info, y)
		w.dispatchPointerEvent(ev)

	case darwin.NSEventTypeOtherMouseUp:
		btn := buttonFromNumber(info.ButtonNumber)
		w.buttons &^= buttonsFromNumber(info.ButtonNumber)
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerUp, btn, info, y)
		w.dispatchPointerEvent(ev)

	// Mouse move events
	case darwin.NSEventTypeMouseMoved:
		motion, reported := w.cursor.move(info.LocationX, y, info.MotionDeltaX, info.MotionDeltaY)
		if !reported {
			break
		}
		info.LocationX = motion.X
		y = motion.Y

		wasInWindow := w.mouseInWindow
		w.pointerX = info.LocationX
		w.pointerY = y

		// Detect enter/leave based on position (in logical point coordinates).
		// w.config.Width/Height are in logical points after RETINA-001.
		inWindow := info.LocationX >= 0 && info.LocationX <= float64(w.config.Width) &&
			y >= 0 && y <= float64(w.config.Height)

		if inWindow && !wasInWindow {
			w.mouseInWindow = true
			ev := w.createPointerEvent(gpucontext.PointerEnter, gpucontext.ButtonNone, info, y)
			w.dispatchPointerEvent(ev)
		} else if !inWindow && wasInWindow {
			w.mouseInWindow = false
			ev := w.createPointerEvent(gpucontext.PointerLeave, gpucontext.ButtonNone, info, y)
			w.dispatchPointerEvent(ev)
		}

		// Always send move event
		ev := w.createPointerEvent(gpucontext.PointerMove, gpucontext.ButtonNone, info, y)
		ev.DeltaX = motion.DeltaX
		ev.DeltaY = motion.DeltaY
		w.dispatchPointerEvent(ev)

	// Mouse drag events (move with button pressed)
	case darwin.NSEventTypeLeftMouseDragged,
		darwin.NSEventTypeRightMouseDragged,
		darwin.NSEventTypeOtherMouseDragged:
		motion, reported := w.cursor.move(info.LocationX, y, info.MotionDeltaX, info.MotionDeltaY)
		if !reported {
			break
		}
		info.LocationX = motion.X
		y = motion.Y

		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerMove, gpucontext.ButtonNone, info, y)
		ev.DeltaX = motion.DeltaX
		ev.DeltaY = motion.DeltaY
		w.dispatchPointerEvent(ev)

	// Mouse enter/exit events (for tracking areas)
	case darwin.NSEventTypeMouseEntered:
		w.mouseInWindow = true
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerEnter, gpucontext.ButtonNone, info, y)
		w.dispatchPointerEvent(ev)

	case darwin.NSEventTypeMouseExited:
		w.mouseInWindow = false
		w.pointerX = info.LocationX
		w.pointerY = y
		ev := w.createPointerEvent(gpucontext.PointerLeave, gpucontext.ButtonNone, info, y)
		w.dispatchPointerEvent(ev)

	// Scroll wheel
	case darwin.NSEventTypeScrollWheel:
		// Determine delta mode based on precision
		deltaMode := gpucontext.ScrollDeltaLine
		deltaX := info.ScrollDeltaX
		deltaY := -info.ScrollDeltaY // Invert Y: natural scrolling convention
		if info.IsPrecise {
			deltaMode = gpucontext.ScrollDeltaPixel
			// Precise (trackpad) deltas are in logical points, matching our
			// logical coordinate system. No scaling needed.
		}

		// Map macOS NSEventPhase to ScrollPhase.
		// momentumPhase != None means this is an inertial scroll event.
		isMomentum := info.MomentumPhase != darwin.NSEventPhaseNone
		var phase gpucontext.ScrollPhase
		if isMomentum {
			phase = mapNSEventPhase(info.MomentumPhase)
		} else {
			phase = mapNSEventPhase(info.Phase)
		}

		ev := gpucontext.ScrollEvent{
			X:          info.LocationX,
			Y:          y,
			DeltaX:     deltaX,
			DeltaY:     deltaY,
			DeltaMode:  deltaMode,
			Modifiers:  w.modifiers,
			Timestamp:  w.eventTimestamp(),
			Phase:      phase,
			IsMomentum: isMomentum,
		}
		w.dispatchScrollEvent(ev)

	// Keyboard events
	case darwin.NSEventTypeKeyDown:
		w.handleMacKeyDown(event)

	case darwin.NSEventTypeKeyUp:
		keyCode := darwin.GetKeyCode(event)
		if w.imeConsumedKeys[keyCode] {
			delete(w.imeConsumedKeys, keyCode)
			break
		}
		key := macKeyCodeToKey(keyCode)
		w.dispatchKeyEvent(key, w.modifiers, false)

	case darwin.NSEventTypeFlagsChanged:
		// Modifier key state changed
		// Detect which modifier key was pressed/released by comparing flags
		keyCode := darwin.GetKeyCode(event)
		key, pressed := detectModifierKeyChange(keyCode, info.ModifierFlags)
		if key != gpucontext.KeyUnknown {
			w.dispatchKeyEvent(key, w.modifiers, pressed)
		}
	}

	// Let all events be dispatched to the application
	return true
}

func (w *darwinWindow) handleMacKeyDown(event darwin.ID) {
	keyCode := darwin.GetKeyCode(event)
	enabled := w.imeEnabled()
	consumed := enabled && w.window != nil && w.handleIMEKeyDown(w.window.ContentView(), event)
	if consumed {
		if w.imeConsumedKeys == nil {
			w.imeConsumedKeys = make(map[uint16]bool)
		}
		w.imeConsumedKeys[keyCode] = true
	} else {
		delete(w.imeConsumedKeys, keyCode)
		w.dispatchKeyEvent(macKeyCodeToKey(keyCode), w.modifiers, true)
	}
	// The enabled path delivers text through insertText:, not NSEvent.characters.
	if !enabled {
		w.dispatchCharFromEvent(event)
	}
}

// dispatchPointerEvent pushes a pointer event to the event queue.
// Called from handleEvent with w.eventMu held.
func (w *darwinWindow) dispatchPointerEvent(ev gpucontext.PointerEvent) {
	var evType EventType
	switch ev.Type {
	case gpucontext.PointerDown:
		evType = EventPointerDown
	case gpucontext.PointerUp:
		evType = EventPointerUp
	case gpucontext.PointerMove:
		evType = EventPointerMove
	case gpucontext.PointerEnter:
		evType = EventPointerEnter
	case gpucontext.PointerLeave:
		evType = EventPointerLeave
	default:
		evType = EventPointerMove
	}
	w.events.Push(Event{WindowID: w.id, Type: evType, Pointer: ev})
}

// dispatchScrollEvent pushes a scroll event to the event queue.
// Called from handleEvent with w.eventMu held.
func (w *darwinWindow) dispatchScrollEvent(ev gpucontext.ScrollEvent) {
	w.events.Push(Event{WindowID: w.id, Type: EventScroll, Scroll: ev})
}

// dispatchKeyEvent pushes a keyboard event to the event queue.
// Called from handleEvent with w.eventMu held.
func (w *darwinWindow) dispatchKeyEvent(key gpucontext.Key, mods gpucontext.Modifiers, pressed bool) {
	evType := EventKeyDown
	if !pressed {
		evType = EventKeyUp
	}
	w.events.Push(Event{WindowID: w.id, Type: evType, Key: key, Mods: mods})
}

// dispatchCharFromEvent extracts characters from an NSEvent and dispatches them.
// Called from handleEvent with w.eventMu held.
func (w *darwinWindow) dispatchCharFromEvent(event darwin.ID) {
	// Get [NSEvent characters] → NSString
	nsstr := darwin.GetCharacters(event)
	if nsstr.IsNil() {
		return
	}

	// Get UTF-8 C string pointer
	utf8Ptr := darwin.NSStringUTF8Ptr(nsstr)
	if utf8Ptr == 0 {
		return
	}

	// Read C string into Go string
	length := darwin.NSStringLength(nsstr)
	if length == 0 {
		return
	}

	// Convert to Go byte slice (safe: pointer valid within this autorelease pool scope)
	data := unsafe.Slice((*byte)(unsafe.Pointer(utf8Ptr)), length*4) //nolint:govet // ObjC UTF8String pointer, bounded by NSString length

	// Decode UTF-8 runes and push each non-control character to event queue.
	// Stop at null terminator (UTF8String is a C string).
	// Skip macOS Private Use Area function-key sentinels (U+F700-U+F8FF):
	// arrows, F-keys, Delete, Home, End, etc. SDL/GLFW/winit all filter this range.
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size <= 1 {
			break
		}
		if r == 0 {
			break
		}
		if r >= 0xF700 && r <= 0xF8FF {
			i += size
			continue
		}
		if r >= 32 && r != 127 {
			w.events.Push(Event{WindowID: w.id, Type: EventChar, Char: r})
		}
		i += size
	}
}

// queueEvent adds an event to the event queue.
func (w *darwinWindow) queueEvent(event Event) {
	w.events.Push(event)
}

// checkResize checks for logical or physical size changes and queues EventResize.
// RETINA-002: Does NOT call w.surface.Resize(). Surface reconfiguration
// is handled by the render thread via RequestResize to avoid race conditions.
// Must be called with w.eventMu held.
func (w *darwinWindow) checkResize() {
	if w.window == nil {
		return
	}
	// During live resize, defer GPU surface reconfiguration until the user
	// releases the mouse (windowDidEndLiveResize → WakeEventLoop → here).
	if w.window.InLiveResize() {
		return
	}

	oldWidth, oldHeight := w.config.Width, w.config.Height
	oldPhysW, oldPhysH := w.physW, w.physH

	w.window.UpdateSize()
	newWidth, newHeight := w.window.Size()
	newPhysW, newPhysH := w.window.FramebufferSize()

	if newWidth != oldWidth || newHeight != oldHeight || newPhysW != oldPhysW || newPhysH != oldPhysH {
		w.config.Width = newWidth
		w.config.Height = newHeight
		w.physW = newPhysW
		w.physH = newPhysH

		w.queueEvent(Event{
			WindowID:       w.id,
			Type:           EventResize,
			Width:          newWidth,
			Height:         newHeight,
			PhysicalWidth:  newPhysW,
			PhysicalHeight: newPhysH,
		})
	}
}

// eventTimestamp returns the event timestamp as duration since start.
func (w *darwinWindow) eventTimestamp() time.Duration {
	return time.Since(w.startTime)
}

// mapNSEventPhase converts macOS NSEventPhase bitmask to gpucontext.ScrollPhase.
// NSEventPhase uses power-of-two values; we collapse them to sequential enum.
func mapNSEventPhase(phase darwin.NSEventPhase) gpucontext.ScrollPhase {
	switch {
	case phase&darwin.NSEventPhaseBegan != 0 || phase&darwin.NSEventPhaseMayBegin != 0:
		return gpucontext.ScrollPhaseBegan
	case phase&darwin.NSEventPhaseChanged != 0 || phase&darwin.NSEventPhaseStationary != 0:
		return gpucontext.ScrollPhaseChanged
	case phase&darwin.NSEventPhaseEnded != 0:
		return gpucontext.ScrollPhaseEnded
	case phase&darwin.NSEventPhaseCancelled != 0:
		return gpucontext.ScrollPhaseCanceled
	default:
		return gpucontext.ScrollPhaseNone
	}
}

// extractModifiers converts NSEventModifierFlags to gpucontext.Modifiers.
// macOS has no Num Lock, so ModNumLock is never set.
func extractModifiers(flags darwin.NSEventModifierFlags) gpucontext.Modifiers {
	var mods gpucontext.Modifiers
	if flags&darwin.NSEventModifierFlagShift != 0 {
		mods |= gpucontext.ModShift
	}
	if flags&darwin.NSEventModifierFlagControl != 0 {
		mods |= gpucontext.ModControl
	}
	if flags&darwin.NSEventModifierFlagOption != 0 {
		mods |= gpucontext.ModAlt
	}
	if flags&darwin.NSEventModifierFlagCommand != 0 {
		mods |= gpucontext.ModSuper
	}
	if flags&darwin.NSEventModifierFlagCapsLock != 0 {
		mods |= gpucontext.ModCapsLock
	}
	return mods
}

// buttonFromNumber converts NSEvent buttonNumber to gpucontext.Button.
func buttonFromNumber(buttonNumber int64) gpucontext.Button {
	switch buttonNumber {
	case 0:
		return gpucontext.ButtonLeft
	case 1:
		return gpucontext.ButtonRight
	case 2:
		return gpucontext.ButtonMiddle
	case 3:
		return gpucontext.ButtonX1
	case 4:
		return gpucontext.ButtonX2
	default:
		return gpucontext.ButtonNone
	}
}

// buttonsFromNumber returns the Buttons bitmask for a button number.
func buttonsFromNumber(buttonNumber int64) gpucontext.Buttons {
	switch buttonNumber {
	case 0:
		return gpucontext.ButtonsLeft
	case 1:
		return gpucontext.ButtonsRight
	case 2:
		return gpucontext.ButtonsMiddle
	case 3:
		return gpucontext.ButtonsX1
	case 4:
		return gpucontext.ButtonsX2
	default:
		return gpucontext.ButtonsNone
	}
}

// createPointerEvent creates a PointerEvent with common fields filled in.
// createPointerEvent builds a PointerEvent from macOS NSEvent data.
// Coordinates are already in logical points (NSEvent.locationInWindow) —
// no DPI scaling needed. Consistent with App.Size() on all platforms.
// Detects pen/tablet input from NSEvent subtype and sets PointerType,
// Pressure, TiltX, TiltY, and Twist accordingly.
func (w *darwinWindow) createPointerEvent(
	eventType gpucontext.PointerEventType,
	button gpucontext.Button,
	info darwin.EventInfo,
	y float64,
) gpucontext.PointerEvent {
	pointerType := gpucontext.PointerTypeMouse
	var pressure float32
	var tiltX, tiltY float32
	var twist float32

	// Detect pen/tablet input from NSEvent subtype
	if info.Subtype == darwin.NSEventSubtypeTabletPoint {
		pointerType = gpucontext.PointerTypePen
		pressure = float32(info.Pressure)
		// NSEvent tilt is -1.0 to 1.0, PointerEvent tiltX/Y is degrees -90 to 90
		tiltX = float32(info.TiltX * 90.0)
		tiltY = float32(info.TiltY * 90.0)
		twist = float32(info.Rotation)
	} else if eventType == gpucontext.PointerDown || w.buttons != gpucontext.ButtonsNone {
		// Regular mouse: default pressure when buttons are active
		pressure = 0.5
	}

	return gpucontext.PointerEvent{
		Type:        eventType,
		PointerID:   1,
		X:           info.LocationX,
		Y:           y,
		Pressure:    pressure,
		TiltX:       tiltX,
		TiltY:       tiltY,
		Twist:       twist,
		Width:       1,
		Height:      1,
		PointerType: pointerType,
		IsPrimary:   true,
		Button:      button,
		Buttons:     w.buttons,
		Modifiers:   w.modifiers,
		Timestamp:   w.eventTimestamp(),
	}
}

// macKeyCodeToKey converts macOS virtual key codes to gpucontext.Key.
func macKeyCodeToKey(keyCode uint16) gpucontext.Key { //nolint:maintidx // key mapping tables are inherently large
	switch keyCode {
	// Letters (QWERTY layout)
	case 0x00:
		return gpucontext.KeyA
	case 0x01:
		return gpucontext.KeyS
	case 0x02:
		return gpucontext.KeyD
	case 0x03:
		return gpucontext.KeyF
	case 0x04:
		return gpucontext.KeyH
	case 0x05:
		return gpucontext.KeyG
	case 0x06:
		return gpucontext.KeyZ
	case 0x07:
		return gpucontext.KeyX
	case 0x08:
		return gpucontext.KeyC
	case 0x09:
		return gpucontext.KeyV
	case 0x0B:
		return gpucontext.KeyB
	case 0x0C:
		return gpucontext.KeyQ
	case 0x0D:
		return gpucontext.KeyW
	case 0x0E:
		return gpucontext.KeyE
	case 0x0F:
		return gpucontext.KeyR
	case 0x10:
		return gpucontext.KeyY
	case 0x11:
		return gpucontext.KeyT
	case 0x12:
		return gpucontext.Key1
	case 0x13:
		return gpucontext.Key2
	case 0x14:
		return gpucontext.Key3
	case 0x15:
		return gpucontext.Key4
	case 0x16:
		return gpucontext.Key6
	case 0x17:
		return gpucontext.Key5
	case 0x18:
		return gpucontext.KeyEqual
	case 0x19:
		return gpucontext.Key9
	case 0x1A:
		return gpucontext.Key7
	case 0x1B:
		return gpucontext.KeyMinus
	case 0x1C:
		return gpucontext.Key8
	case 0x1D:
		return gpucontext.Key0
	case 0x1E:
		return gpucontext.KeyRightBracket
	case 0x1F:
		return gpucontext.KeyO
	case 0x20:
		return gpucontext.KeyU
	case 0x21:
		return gpucontext.KeyLeftBracket
	case 0x22:
		return gpucontext.KeyI
	case 0x23:
		return gpucontext.KeyP
	case 0x25:
		return gpucontext.KeyL
	case 0x26:
		return gpucontext.KeyJ
	case 0x27:
		return gpucontext.KeyApostrophe
	case 0x28:
		return gpucontext.KeyK
	case 0x29:
		return gpucontext.KeySemicolon
	case 0x2A:
		return gpucontext.KeyBackslash
	case 0x2B:
		return gpucontext.KeyComma
	case 0x2C:
		return gpucontext.KeySlash
	case 0x2D:
		return gpucontext.KeyN
	case 0x2E:
		return gpucontext.KeyM
	case 0x2F:
		return gpucontext.KeyPeriod
	case 0x32:
		return gpucontext.KeyGrave

	// Special keys
	case 0x24:
		return gpucontext.KeyEnter
	case 0x30:
		return gpucontext.KeyTab
	case 0x31:
		return gpucontext.KeySpace
	case 0x33:
		return gpucontext.KeyBackspace
	case 0x35:
		return gpucontext.KeyEscape
	case 0x37:
		return gpucontext.KeyLeftSuper // Command
	case 0x38:
		return gpucontext.KeyLeftShift
	case 0x39:
		return gpucontext.KeyCapsLock
	case 0x3A:
		return gpucontext.KeyLeftAlt // Option
	case 0x3B:
		return gpucontext.KeyLeftControl
	case 0x3C:
		return gpucontext.KeyRightShift
	case 0x3D:
		return gpucontext.KeyRightAlt
	case 0x3E:
		return gpucontext.KeyRightControl
	case 0x36:
		return gpucontext.KeyRightSuper

	// Function keys
	case 0x7A:
		return gpucontext.KeyF1
	case 0x78:
		return gpucontext.KeyF2
	case 0x63:
		return gpucontext.KeyF3
	case 0x76:
		return gpucontext.KeyF4
	case 0x60:
		return gpucontext.KeyF5
	case 0x61:
		return gpucontext.KeyF6
	case 0x62:
		return gpucontext.KeyF7
	case 0x64:
		return gpucontext.KeyF8
	case 0x65:
		return gpucontext.KeyF9
	case 0x6D:
		return gpucontext.KeyF10
	case 0x67:
		return gpucontext.KeyF11
	case 0x6F:
		return gpucontext.KeyF12

	// Navigation
	case 0x73:
		return gpucontext.KeyHome
	case 0x77:
		return gpucontext.KeyEnd
	case 0x74:
		return gpucontext.KeyPageUp
	case 0x79:
		return gpucontext.KeyPageDown
	case 0x75:
		return gpucontext.KeyDelete
	case 0x72:
		return gpucontext.KeyInsert

	// Arrow keys
	case 0x7B:
		return gpucontext.KeyLeft
	case 0x7C:
		return gpucontext.KeyRight
	case 0x7D:
		return gpucontext.KeyDown
	case 0x7E:
		return gpucontext.KeyUp

	// Numpad
	case 0x52:
		return gpucontext.KeyNumpad0
	case 0x53:
		return gpucontext.KeyNumpad1
	case 0x54:
		return gpucontext.KeyNumpad2
	case 0x55:
		return gpucontext.KeyNumpad3
	case 0x56:
		return gpucontext.KeyNumpad4
	case 0x57:
		return gpucontext.KeyNumpad5
	case 0x58:
		return gpucontext.KeyNumpad6
	case 0x59:
		return gpucontext.KeyNumpad7
	case 0x5B:
		return gpucontext.KeyNumpad8
	case 0x5C:
		return gpucontext.KeyNumpad9
	case 0x41:
		return gpucontext.KeyNumpadDecimal
	case 0x43:
		return gpucontext.KeyNumpadMultiply
	case 0x45:
		return gpucontext.KeyNumpadAdd
	case 0x47:
		return gpucontext.KeyNumLock
	case 0x4B:
		return gpucontext.KeyNumpadDivide
	case 0x4C:
		return gpucontext.KeyNumpadEnter
	case 0x4E:
		return gpucontext.KeyNumpadSubtract

	default:
		return gpucontext.KeyUnknown
	}
}

// macKeyCodeOfKey answers the macOS virtual key code of key, the lowest when
// several map to it.
func macKeyCodeOfKey(key gpucontext.Key) (uint16, bool) {
	if key == gpucontext.KeyUnknown {
		return 0, false
	}
	for keyCode := range uint16(128) {
		if macKeyCodeToKey(keyCode) == key {
			return keyCode, true
		}
	}
	return 0, false
}

// ClipboardRead reads text from the system clipboard using NSPasteboard.
func (p *darwinPlatform) ClipboardRead() (string, error) {
	pb := darwin.GetClass("NSPasteboard").Send(darwin.RegisterSelector("generalPasteboard"))
	if pb.IsNil() {
		return "", nil
	}

	// Request public.utf8-plain-text type
	typeStr := darwin.NewNSString("public.utf8-plain-text")
	if typeStr == nil {
		return "", nil
	}
	defer typeStr.Release()

	nsstr := pb.SendPtr(darwin.RegisterSelector("stringForType:"), uintptr(typeStr.ID()))
	if nsstr.IsNil() {
		return "", nil
	}

	// Convert NSString to Go string
	utf8Ptr := darwin.NSStringUTF8Ptr(nsstr)
	if utf8Ptr == 0 {
		return "", nil
	}

	length := darwin.NSStringLength(nsstr)
	if length == 0 {
		return "", nil
	}

	// Read UTF-8 bytes (length is character count; UTF-8 may use up to 4 bytes per char)
	data := unsafe.Slice((*byte)(unsafe.Pointer(utf8Ptr)), length*4) //nolint:govet // ObjC UTF8String pointer, bounded by NSString length

	// Find actual end of the C string
	end := 0
	for end < len(data) && data[end] != 0 {
		end++
	}

	return string(data[:end]), nil
}

// ClipboardWrite writes text to the system clipboard using NSPasteboard.
func (p *darwinPlatform) ClipboardWrite(text string) error {
	pb := darwin.GetClass("NSPasteboard").Send(darwin.RegisterSelector("generalPasteboard"))
	if pb.IsNil() {
		return nil
	}

	// Clear existing contents
	pb.Send(darwin.RegisterSelector("clearContents"))

	// Create NSString with the text
	nsStr := darwin.NewNSString(text)
	if nsStr == nil {
		return nil
	}
	defer nsStr.Release()

	// Create type string
	typeStr := darwin.NewNSString("public.utf8-plain-text")
	if typeStr == nil {
		return nil
	}
	defer typeStr.Release()

	// setString:forType: takes two pointer arguments
	pb.SendUintUint(
		darwin.RegisterSelector("setString:forType:"),
		uint64(nsStr.ID()),
		uint64(typeStr.ID()),
	)

	return nil
}

// DarkMode returns true if the system dark mode is active.
// Checks NSApplication.effectiveAppearance.name for "Dark" substring.
func (p *darwinPlatform) DarkMode() bool {
	app := darwin.GetClass("NSApplication").Send(darwin.RegisterSelector("sharedApplication"))
	if app.IsNil() {
		return false
	}

	appearance := app.Send(darwin.RegisterSelector("effectiveAppearance"))
	if appearance.IsNil() {
		return false
	}

	nameID := appearance.Send(darwin.RegisterSelector("name"))
	if nameID.IsNil() {
		return false
	}

	// Get the UTF-8 string from the appearance name
	utf8Ptr := darwin.NSStringUTF8Ptr(nameID)
	if utf8Ptr == 0 {
		return false
	}

	length := darwin.NSStringLength(nameID)
	if length == 0 {
		return false
	}

	data := unsafe.Slice((*byte)(unsafe.Pointer(utf8Ptr)), length*4) //nolint:govet // ObjC UTF8String pointer, bounded by NSString length

	// Find actual string end
	end := 0
	for end < len(data) && data[end] != 0 {
		end++
	}

	name := string(data[:end])
	// macOS dark appearance names contain "Dark" (e.g., "NSAppearanceNameDarkAqua")
	return strings.Contains(name, "Dark")
}

// ReduceMotion returns true if the user prefers reduced animation.
// Uses NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion.
func (p *darwinPlatform) ReduceMotion() bool {
	ws := darwin.GetClass("NSWorkspace").Send(darwin.RegisterSelector("sharedWorkspace"))
	if ws.IsNil() {
		return false
	}
	return ws.GetBool(darwin.RegisterSelector("accessibilityDisplayShouldReduceMotion"))
}

// HighContrast returns true if high contrast mode is active.
// Uses NSWorkspace.sharedWorkspace.accessibilityDisplayShouldIncreaseContrast.
func (p *darwinPlatform) HighContrast() bool {
	ws := darwin.GetClass("NSWorkspace").Send(darwin.RegisterSelector("sharedWorkspace"))
	if ws.IsNil() {
		return false
	}
	return ws.GetBool(darwin.RegisterSelector("accessibilityDisplayShouldIncreaseContrast"))
}

// FontScale returns the font size preference multiplier.
// macOS does not have a system-wide font scale setting like Windows or Android.
// Individual apps control their own text sizing. Returns 1.0 (no scaling).
func (p *darwinPlatform) FontScale() float32 { return 1.0 }

// SubpixelLayout returns the display's subpixel arrangement for LCD text rendering.
// macOS disabled subpixel antialiasing system-wide starting with Mojave (10.14, 2018).
// All modern macOS versions use grayscale AA only.
func (p *darwinPlatform) SubpixelLayout() gpucontext.SubpixelLayout {
	return gpucontext.SubpixelNone
}

// FontSmoothing returns the OS text anti-aliasing mode.
// macOS disabled subpixel AA system-wide starting with Mojave (10.14, 2018).
// All modern macOS versions use grayscale AA only. A user can disable all
// smoothing via `defaults write -g AppleFontSmoothing -int 0`, but this is
// rare and would require NSUserDefaults access to detect.
// Returns FontSmoothingGrayscale as the safe default.
func (p *darwinPlatform) FontSmoothing() gpucontext.FontSmoothing {
	return gpucontext.FontSmoothingGrayscale
}

func (p *darwinPlatform) SetAppName(name string) {
	if p.app != nil {
		p.app.SetAppName(name)
	}
}

// SetApplicationMenu replaces the native application menu with the provided items.
// On macOS this replaces the current NSMenu. On platforms that don't support
// native menus the call is silently ignored (the interface is optional).
//
// If the NSApplication has already been initialized, the menu is applied immediately.
// Otherwise the items are stored and applied during Init() — this covers the common
// pattern of calling SetMenu before Run().
//
// Thread-safe: acquires the platform mutex.
func (p *darwinPlatform) SetApplicationMenu(items []MenuItem) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.app != nil && p.app.IsInitialized() {
		p.applyMenu(items)
		return
	}

	// Still before Init – store for later
	p.pendingMenu = items
	p.hasPending = true
}

// applyMenu does the real work when NSApp is ready.
// It creates a new empty NSMenu, installs it as the main menu, and populates
// it with the given items. Separators are created via NSMenuItem.separatorItem,
// regular items via initWithTitle:action:keyEquivalent: and linked to their
// Go callback through the application delegate (handleMenuItem:).
//
// macOS menu bar only renders items that have submenus. Leaf items with an
// App Menu role (About, Quit, Preferences, etc.) and top-level separators are
// routed to the App Menu submenu automatically (GLFW/Electron pattern).
// Leaf items without a role or submenu are logged and skipped — they would be
// invisible on macOS.
//
// SetMenu uses Electron-style replace semantics: the App Menu submenu is
// cleared before applying caller items, so Role items are not appended after
// the default About/Hide/Quit entries.
//
// The system Window menu (Minimize, Zoom, Close/Cmd+W, Full Screen, Bring All
// to Front) is preserved across replace — same as GLFW, Qt6, Flutter, and
// Electron. Without it, Cmd+W and the Window menu bar entry disappear (#463, #464).
//
// Must only be called after NSApplication has been initialized.
func (p *darwinPlatform) applyMenu(items []MenuItem) {
	nsApp := p.app.NSApp()
	if nsApp.IsNil() {
		return
	}
	mainMenu := nsApp.Send(darwin.RegisterSelector("mainMenu"))
	if mainMenu.IsNil() {
		return
	}

	appMenuItem := mainMenu.SendInt(darwin.RegisterSelector("itemAtIndex:"), 0)
	windowMenuItem := p.findWindowsMenuItem(mainMenu)

	// Detach + retain Window menu before ClearMenuActions/removeAllItems so
	// system items (Close/Cmd+W) and AddToSystemMenu(Window) Go callbacks
	// survive SetMenu replace (#463, #464).
	if !windowMenuItem.IsNil() {
		windowMenuItem.Send(darwin.Selectors().Retain())
		mainMenu.SendPtr(darwin.RegisterSelector("removeItem:"), windowMenuItem.Ptr())
	}

	// Drop Go callbacks before AppKit deallocates the items. Recurses into
	// App Menu / custom submenus so replace SetMenu cannot leave stale
	// menuActionMap entries keyed by reused pointers.
	darwin.ClearMenuActions(mainMenu)

	mainMenu.Send(darwin.RegisterSelector("removeAllItems"))

	if !appMenuItem.IsNil() {
		mainMenu.SendPtr(darwin.RegisterSelector("addItem:"), appMenuItem.Ptr())
	}

	appMenu := p.getAppMenu()
	if !appMenu.IsNil() {
		// Replace, don't append — matches Electron Menu.setApplicationMenu().
		darwin.ClearMenuActions(appMenu)
		appMenu.Send(darwin.RegisterSelector("removeAllItems"))
	}

	for _, item := range items {
		switch macOSMenuDestination(item) {
		case menuDestMenuBar:
			p.addPlatformItem(mainMenu, item)
		case menuDestAppMenu:
			if !appMenu.IsNil() {
				p.addPlatformItem(appMenu, item)
			}
		default:
			slog.Warn("gogpu: macOS menu bar requires submenus — leaf item skipped",
				"title", item.Title)
		}
	}

	// Re-insert Window menu after user items (GLFW/Qt/Electron pattern).
	p.restoreWindowsMenu(mainMenu, windowMenuItem)
	if !windowMenuItem.IsNil() {
		windowMenuItem.Send(darwin.Selectors().Release())
	}
}

// findWindowsMenuItem returns the main-menu NSMenuItem whose submenu is
// NSApp.windowsMenu, or 0 if the Window menu is not currently in the bar.
func (p *darwinPlatform) findWindowsMenuItem(mainMenu darwin.ID) darwin.ID {
	windowMenu := p.getWindowMenu()
	if windowMenu.IsNil() || mainMenu.IsNil() {
		return 0
	}

	count := mainMenu.GetInt64(darwin.RegisterSelector("numberOfItems"))
	for i := int64(0); i < count; i++ {
		item := mainMenu.SendInt(darwin.RegisterSelector("itemAtIndex:"), i)
		if item.IsNil() {
			continue
		}
		submenu := item.Send(darwin.RegisterSelector("submenu"))
		if !submenu.IsNil() && submenu.Ptr() == windowMenu.Ptr() {
			return item
		}
	}
	return 0
}

// restoreWindowsMenu puts the system Window menu back on the menu bar after
// SetMenu replace. If the previous NSMenuItem was captured, it is re-added;
// otherwise a new item is wrapped around NSApp.windowsMenu (still retained by
// the application after a prior strip).
func (p *darwinPlatform) restoreWindowsMenu(mainMenu, windowMenuItem darwin.ID) {
	if mainMenu.IsNil() || p.app == nil {
		return
	}

	nsApp := p.app.NSApp()
	if nsApp.IsNil() {
		return
	}

	created := false
	if windowMenuItem.IsNil() {
		windowMenu := p.getWindowMenu()
		if windowMenu.IsNil() {
			return
		}
		windowMenuItem = darwin.NewMenuItemWithSubmenu("Window", windowMenu)
		if windowMenuItem.IsNil() {
			return
		}
		created = true
	}

	mainMenu.SendPtr(darwin.RegisterSelector("addItem:"), windowMenuItem.Ptr())
	if created {
		// Balance alloc from NewMenuItemWithSubmenu; addItem: retains the item.
		windowMenuItem.Send(darwin.Selectors().Release())
	}
	if submenu := windowMenuItem.Send(darwin.RegisterSelector("submenu")); !submenu.IsNil() {
		nsApp.SendPtr(darwin.RegisterSelector("setWindowsMenu:"), submenu.Ptr())
	}
}

// menuDestination classifies where a top-level SetMenu item is installed on macOS.
type menuDestination int

const (
	menuDestSkip menuDestination = iota
	menuDestAppMenu
	menuDestMenuBar
)

// macOSMenuDestination returns where a top-level menu item should be installed.
//
// Separators go to the App Menu: on the menu bar they are invisible, and GLFW
// cocoa_init.m adds separators directly to appMenu between Role items.
func macOSMenuDestination(item MenuItem) menuDestination {
	if len(item.Submenu) > 0 {
		return menuDestMenuBar
	}
	if item.Separator || item.Role != MenuRoleNone {
		return menuDestAppMenu
	}
	return menuDestSkip
}

func (p *darwinPlatform) addPlatformItem(parentMenu darwin.ID, item MenuItem) {
	if item.Separator {
		darwin.AddSeparatorItem(parentMenu)
		return
	}

	if item.Role != MenuRoleNone {
		roleStr := roleToString(item.Role)
		if item.Action != nil {
			// Keep the system role selector so AppKit still draws role icons
			// (e.g. ⓘ for About). Custom Action is wired via setTarget:.
			if roleStr != "" {
				darwin.AddMenuItemWithRoleAndCallback(parentMenu, item.Title, roleStr, item.Action)
				return
			}
			darwin.AddMenuItemWithCallback(parentMenu, item.Title, item.Action, roleKeyEquivalent(item.Role))
			return
		}
		if roleStr != "" {
			darwin.AddMenuItemWithRole(parentMenu, item.Title, roleStr)
			return
		}
	}

	if len(item.Submenu) > 0 {
		submenu := darwin.NewMenuWithTitle(item.Title)
		if submenu.IsNil() {
			return
		}

		for _, sub := range item.Submenu {
			p.addPlatformItem(submenu, sub)
		}

		menuItem := darwin.NewMenuItemWithSubmenu(item.Title, submenu)
		if menuItem.IsNil() {
			submenu.Send(darwin.Selectors().Release())
			return
		}
		parentMenu.SendPtr(darwin.RegisterSelector("addItem:"), menuItem.Ptr())
		// Balance allocs: addItem:/setSubmenu: retain item and submenu.
		menuItem.Send(darwin.Selectors().Release())
		submenu.Send(darwin.Selectors().Release())
		return
	}

	darwin.AddMenuItemWithCallback(parentMenu, item.Title, item.Action, "")
}

// roleToString converts a MenuRole value to its corresponding string representation for OS-specific menu integration.
func roleToString(role MenuRole) string {
	switch role {
	case MenuRoleAbout:
		return "about"
	case MenuRolePreferences:
		return "preferences"
	case MenuRoleServices:
		return "services"
	case MenuRoleHide:
		return "hide"
	case MenuRoleHideOthers:
		return "hideOthers"
	case MenuRoleShowAll:
		return "showAll"
	case MenuRoleQuit:
		return "quit"
	case MenuRoleClose:
		return "close"
	case MenuRoleMinimize:
		return "minimize"
	case MenuRoleZoom:
		return "zoom"
	case MenuRoleFullScreen:
		return "fullScreen"
	case MenuRoleBringAllToFront:
		return "bringAllToFront"
	}
	return ""
}

// roleKeyEquivalent returns the standard macOS keyboard shortcut for a menu
// role. Used when a custom Action overrides the role's default selector but
// the item should still show the expected key equivalent in the menu.
func roleKeyEquivalent(role MenuRole) string {
	switch role {
	case MenuRoleQuit:
		return "q"
	case MenuRoleClose:
		return "w"
	case MenuRoleMinimize:
		return "m"
	case MenuRolePreferences:
		return ","
	case MenuRoleHide:
		return "h"
	case MenuRoleFullScreen:
		return "f"
	}
	return ""
}

// AddToSystemMenu adds items to a standard system menu (e.g., the Apple menu
// or the Window menu). This enables the Godot-style system menu extension:
// users can add custom items to existing menus without replacing them entirely.
//
// Returns false if the platform is not initialized or the requested menu
// does not exist.
//
// Thread-safe: acquires the platform read lock.
func (p *darwinPlatform) AddToSystemMenu(menu SystemMenu, items []MenuItem) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if p.app == nil || !p.app.IsInitialized() {
		return false
	}

	nsMenu := p.getSystemMenu(menu)
	if nsMenu.IsNil() {
		return false
	}

	for _, item := range items {
		p.addPlatformItem(nsMenu, item)
	}
	return true
}

// getSystemMenu returns the native NSMenu for the given system menu role.
// Currently supports SystemMenuApplication (the Apple menu) and SystemMenuWindow.
func (p *darwinPlatform) getSystemMenu(menu SystemMenu) darwin.ID {
	switch menu {
	case SystemMenuApplication:
		return p.getAppMenu()
	case SystemMenuWindow:
		return p.getWindowMenu()
	}
	return 0
}

// getAppMenu returns the NSMenu of the Apple menu (the first submenu of the main menu).
// This is the menu that contains About, Preferences, Services, Quit, etc.
func (p *darwinPlatform) getAppMenu() darwin.ID {
	if p.app == nil {
		return 0
	}
	nsApp := p.app.NSApp()
	if nsApp.IsNil() {
		return 0
	}
	mainMenu := nsApp.Send(darwin.RegisterSelector("mainMenu"))
	if mainMenu.IsNil() {
		return 0
	}

	appMenuItem := mainMenu.SendInt(darwin.RegisterSelector("itemAtIndex:"), 0)
	if appMenuItem.IsNil() {
		return 0
	}
	return appMenuItem.Send(darwin.RegisterSelector("submenu"))
}

// getWindowMenu returns the NSMenu of the Window menu.
// NSApplication automatically manages the Window menu when setWindowsMenu: is called,
// which createMenuBar already does during Init().
func (p *darwinPlatform) getWindowMenu() darwin.ID {
	if p.app == nil {
		return 0
	}
	nsApp := p.app.NSApp()
	if nsApp.IsNil() {
		return 0
	}
	return nsApp.Send(darwin.RegisterSelector("windowsMenu"))
}

// detectModifierKeyChange detects which modifier key was pressed/released.
// macOS sends NSEventTypeFlagsChanged for modifier keys instead of keyDown/keyUp.
func detectModifierKeyChange(keyCode uint16, flags darwin.NSEventModifierFlags) (gpucontext.Key, bool) {
	var key gpucontext.Key
	var flagMask darwin.NSEventModifierFlags

	switch keyCode {
	case 0x38: // Left Shift
		key = gpucontext.KeyLeftShift
		flagMask = darwin.NSEventModifierFlagShift
	case 0x3C: // Right Shift
		key = gpucontext.KeyRightShift
		flagMask = darwin.NSEventModifierFlagShift
	case 0x3B: // Left Control
		key = gpucontext.KeyLeftControl
		flagMask = darwin.NSEventModifierFlagControl
	case 0x3E: // Right Control
		key = gpucontext.KeyRightControl
		flagMask = darwin.NSEventModifierFlagControl
	case 0x3A: // Left Option (Alt)
		key = gpucontext.KeyLeftAlt
		flagMask = darwin.NSEventModifierFlagOption
	case 0x3D: // Right Option (Alt)
		key = gpucontext.KeyRightAlt
		flagMask = darwin.NSEventModifierFlagOption
	case 0x37: // Left Command (Super)
		key = gpucontext.KeyLeftSuper
		flagMask = darwin.NSEventModifierFlagCommand
	case 0x36: // Right Command (Super)
		key = gpucontext.KeyRightSuper
		flagMask = darwin.NSEventModifierFlagCommand
	case 0x39: // Caps Lock
		key = gpucontext.KeyCapsLock
		flagMask = darwin.NSEventModifierFlagCapsLock
	default:
		return gpucontext.KeyUnknown, false
	}

	// Check if the key is pressed (flag is set) or released (flag is cleared)
	pressed := (flags & flagMask) != 0
	return key, pressed
}

func (p *darwinPlatform) ShowOpenFileDialog(opts FileDialogOptions) ([]string, error) {
	return showOpenFileDialog(opts)
}

func (p *darwinPlatform) ShowSaveFileDialog(opts FileDialogOptions) (string, error) {
	return showSaveFileDialog(opts)
}

// screenMonitorMetrics answers what the screen most of window is on measures,
// and false for a window on no screen or none at all.
func screenMonitorMetrics(window *darwin.Window) (MonitorMetrics, bool) {
	if window == nil {
		return MonitorMetrics{}, false
	}
	width, height, scale, ok := window.ScreenMetrics()
	if !ok {
		return MonitorMetrics{}, false
	}
	return MonitorMetrics{Width: width, Height: height, Scale: scale}, true
}
