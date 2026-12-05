package gogpu

import (
	"fmt"
	"log/slog"
	"sync"

	"github.com/gogpu/gogpu/internal/platform"
	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
)

// WindowID uniquely identifies a window within the application. Zero is invalid.
type WindowID uint32

// PlatformWindowCloser is an optional interface for platforms that support
// per-window close callbacks (macOS delegate pattern).
type PlatformWindowCloser interface {
	SetOnClose(func() bool)
}

// Window represents an application window with its own rendering surface.
// Each Window tracks per-window callbacks and maintains a reference to the
// underlying platform window and GPU surface state.
//
// In the current implementation, only the primary window (created by Run)
// is supported. Multi-window rendering will be enabled when platforms
// implement PlatformManager.
type Window struct {
	app        *App
	id         WindowID
	platformID platform.WindowID // platform-native ID for event routing
	config     Config
	surface    *RenderTarget
	platWindow platform.PlatformWindow // underlying platform window

	// Header configuration
	headerAlignment HeaderAlignment

	// Per-window callbacks
	onDraw       func(*Context)
	onResize     func(int, int)
	onClose      func() bool // return false to reject close
	onKeyPress   func(gpucontext.Key, gpucontext.Modifiers)
	onKeyRelease func(gpucontext.Key, gpucontext.Modifiers)
	onTextInput  func(string)
	onPointer    func(gpucontext.PointerEvent)
	onScroll     func(gpucontext.ScrollEvent)
	onFocus      func(bool)
	// onMonitorChange is called when what MonitorMetrics answers changes.
	onMonitorChange func()
	// onInsetsChange is called when what Insets answers changes.
	onInsetsChange func()
	visible         bool

	// frameContext is reused by BeginFrame, so a frame allocates no Context.
	frameContext Context
}

// ID returns the unique identifier for this window.
func (w *Window) ID() WindowID {
	return w.id
}

// SetOnDraw sets the per-window draw callback.
// For the primary window, this also updates the App-level onDraw callback
// to maintain backward compatibility.
func (w *Window) SetOnDraw(fn func(*Context)) {
	w.onDraw = fn
}

// SetOnResize sets the per-window resize callback.
func (w *Window) SetOnResize(fn func(int, int)) {
	w.onResize = fn
}

// SetOnMonitorChange sets the callback called when what MonitorMetrics
// answers for this window changes: the window moved to another monitor, the
// monitor's mode or scale changed, or the monitor became known or unknown. It
// is called on the thread that pumps events, inside the pump, as SetOnResize's
// callback is. A window opens on a monitor without a call: read
// MonitorMetrics once it is open.
func (w *Window) SetOnMonitorChange(fn func()) {
	w.onMonitorChange = fn
}

// SetOnInsetsChange sets the callback called when what Insets answers for
// this window changes: on Android, as the device turns, a bar shows or hides,
// or the on-screen keyboard opens or closes. It is called on the thread that
// pumps events, inside the pump, as SetOnResize's callback is. A window opens
// with its insets without a call: read Insets once it is open.
func (w *Window) SetOnInsetsChange(fn func()) {
	w.onInsetsChange = fn
}

// SetOnClose sets the close request callback.
// Return false from the callback to reject the close request.
func (w *Window) SetOnClose(fn func() bool) {
	w.onClose = fn
	if closer, ok := w.platWindow.(PlatformWindowCloser); ok {
		closer.SetOnClose(fn)
	}
}

// Returns true if the window should close, false otherwise.
// Policy: if the onClose callback panics, we treat it as a rejection of the close
// to avoid losing state. Change this behavior if you prefer to allow close on panic.
func (w *Window) safeOnClose() bool {
	if w == nil || w.onClose == nil {
		return true
	}
	ok := true
	func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Warn("gogpu: panic in window close callback",
					"windowID", w.id, "panic", r)
				ok = false
			}
		}()
		ok = w.onClose()
	}()
	return ok
}

// SetOnKeyPress sets the per-window key press callback.
func (w *Window) SetOnKeyPress(fn func(gpucontext.Key, gpucontext.Modifiers)) {
	w.onKeyPress = fn
}

// SetOnKeyRelease sets the per-window key release callback.
func (w *Window) SetOnKeyRelease(fn func(gpucontext.Key, gpucontext.Modifiers)) {
	w.onKeyRelease = fn
}

// SetOnTextInput sets the per-window text input callback.
func (w *Window) SetOnTextInput(fn func(string)) {
	w.onTextInput = fn
}

// SetOnPointer sets the per-window pointer event callback.
func (w *Window) SetOnPointer(fn func(gpucontext.PointerEvent)) {
	w.onPointer = fn
}

// SetOnScroll sets the per-window scroll event callback.
func (w *Window) SetOnScroll(fn func(gpucontext.ScrollEvent)) {
	w.onScroll = fn
}

// SetOnFocus sets the per-window focus callback: it receives true when this
// window gains keyboard focus and false when it loses it.
func (w *Window) SetOnFocus(fn func(focused bool)) {
	w.onFocus = fn
}

// Close requests this window to close.
func (w *Window) Close() {
	if w.platWindow != nil {
		w.platWindow.Close()
	}
}

// Destroy closes the window at once, with its surface, on every system, the
// first window included. Unlike Close, it asks no close callback; it reports
// the window to OnAnyWindowClosed as a close does. A destroyed window cannot
// be shown again; a second Destroy does nothing. Call it on the main thread.
func (w *Window) Destroy() {
	w.app.destroyWindow(w.id)
}

// Size returns the logical window size in platform points (DIP), 0x0 while
// the window is minimized on Windows.
func (w *Window) Size() (int, int) {
	if w.platWindow != nil {
		return w.platWindow.LogicalSize()
	}
	return w.config.Width, w.config.Height
}

// PhysicalSize returns the GPU framebuffer size in device pixels, 0x0 while
// the window is minimized on Windows.
func (w *Window) PhysicalSize() (int, int) {
	if w.platWindow != nil {
		return w.platWindow.PhysicalSize()
	}
	return w.config.Width, w.config.Height
}

// SurfaceFormat returns the format of the window's surface, and of the
// texture view each frame draws into: the first of BGRA8Unorm and
// RGBA8Unorm the app's first surface offered, RGBA8Unorm on Android.
// Undefined until the window's first surface is made: on Android, at the
// PumpEvents that calls OnSurfaceAvailable.
func (w *Window) SurfaceFormat() gputypes.TextureFormat {
	if w.surface == nil {
		return gputypes.TextureFormatUndefined
	}
	return w.surface.format
}

// Visible returns whether the window is currently visible and rendering.
func (w *Window) Visible() bool {
	return w.visible
}

// Show makes the window visible and gives it input focus.
func (w *Window) Show() {
	if w.platWindow != nil {
		w.platWindow.Show()
	}
	w.visible = true
}

// Hide hides the window.
func (w *Window) Hide() {
	if w.platWindow != nil {
		w.platWindow.Hide()
	}
	w.visible = false
}

// SetPosition moves the window to the given logical screen position
// (top-left origin, DIP). On Wayland the compositor owns toplevel placement.
func (w *Window) SetPosition(x, y int) {
	if w.platWindow != nil {
		w.platWindow.SetPosition(x, y)
	}
}

// SetSize resizes the window content area to the given logical size (DIP).
func (w *Window) SetSize(width, height int) {
	if w.platWindow != nil {
		w.platWindow.RequestSize(width, height)
	}
}

// The methods below act on this window, as their App versions act on the
// primary window. On Wayland they act on the first window, the only one
// Wayland supports.

// SetFullscreen enters or exits fullscreen, as App.SetFullscreen describes.
func (w *Window) SetFullscreen(fullscreen bool) {
	if w.platWindow != nil {
		w.platWindow.SetFullscreen(fullscreen)
	}
}

// SetCursor sets the cursor shape shown while the cursor is over this
// window's content area. Each window keeps its own shape.
func (w *Window) SetCursor(cursor gpucontext.CursorShape) {
	if w.platWindow != nil {
		w.platWindow.SetCursor(int(cursor))
	}
}

// SetCursorMode sets the cursor mode, as App.SetCursorMode describes.
func (w *Window) SetCursorMode(mode gpucontext.CursorMode) {
	if w.platWindow != nil {
		w.platWindow.SetCursorMode(int(mode))
	}
}

// CursorMode returns the cursor mode in force, as App.CursorMode does.
func (w *Window) CursorMode() gpucontext.CursorMode {
	if w.platWindow != nil {
		return gpucontext.CursorMode(w.platWindow.CursorMode())
	}
	return gpucontext.CursorModeNormal
}

// SetCursorPosition moves the cursor to (x, y) in this window, as
// App.SetCursorPosition describes. It returns ErrNotInitialized when the
// window has no platform window.
func (w *Window) SetCursorPosition(x, y float64) error {
	if w.platWindow == nil {
		return ErrNotInitialized
	}
	return w.platWindow.SetCursorPosition(x, y)
}

// ShowOnScreenKeyboard shows a keyboard on the screen, for a user with no
// physical one, and answers whether the window has one to show: on Android, an
// activity of org.gogpu.GoGPUActivity, and on no other platform. What is typed
// on it arrives as this window's text input, a rune at a time, and its deletions
// as KeyBackspace presses, as if the text were typed at the end of a field with
// its caret there: a word the keyboard composes arrives as it is typed, and a
// correction as backspaces and the new text. The keyboard's action key is a
// KeyEnter press.
func (w *Window) ShowOnScreenKeyboard() bool {
	if keyboard, ok := w.platWindow.(platform.OnScreenKeyboard); ok {
		return keyboard.ShowOnScreenKeyboard()
	}
	return false
}

// HideOnScreenKeyboard hides the keyboard ShowOnScreenKeyboard showed.
func (w *Window) HideOnScreenKeyboard() {
	if keyboard, ok := w.platWindow.(platform.OnScreenKeyboard); ok {
		keyboard.HideOnScreenKeyboard()
	}
}

// Insets returns what covers the window's edges, in DIP: the display's
// cutout, the system bars shown over the window and the on-screen keyboard.
// On Android they come from org.gogpu.GoGPUActivity, which the
// ShowOnScreenKeyboard calls need too: under a plain NativeActivity, and on
// every other platform, where nothing covers a window, they are zero, as they
// are with no platform window. It may be called from any goroutine.
// SetOnInsetsChange tells when the answer changes.
func (w *Window) Insets() WindowInsets {
	provider, ok := w.platWindow.(platform.InsetsProvider)
	if !ok {
		return WindowInsets{}
	}
	insets := provider.Insets()
	return WindowInsets{
		DisplayCutout:    Insets(insets.DisplayCutout),
		SystemBars:       Insets(insets.SystemBars),
		OnScreenKeyboard: Insets(insets.OnScreenKeyboard),
	}
}

// ScaleFactor returns the DPI scale factor of the screen the window is on:
// 1.0 is standard, 2.0 Retina/HiDPI. It is 1.0 when the window has no
// platform window.
func (w *Window) ScaleFactor() float64 {
	if w.platWindow != nil {
		return w.platWindow.ScaleFactor()
	}
	return 1.0
}

// MonitorSize returns the size in device pixels of the monitor the window is
// on, the size fullscreen would cover, as App.MonitorSize does for the
// primary window. ok is false when the window has no platform window or the
// platform cannot tell.
func (w *Window) MonitorSize() (width, height int, ok bool) {
	width, height, _, ok = w.MonitorMetrics()
	return width, height, ok
}

// MonitorMetrics returns what the monitor the window is on measures: its size
// in device pixels, the size fullscreen would cover, and its own scale, 1.0
// standard and 2.0 Retina/HiDPI, which may differ from the window's
// ScaleFactor where the platform scales windows alike. ok is false when the
// window has no platform window or the platform cannot tell.
//
// The monitor is the one holding most of the window on Windows and macOS,
// and on X11 with RandR 1.5; without it, X11 answers the default screen,
// which spans every monitor of a multi-head desktop. On Wayland it is the
// output the window entered last, unknown until the compositor tells. X11's
// scale is the process-wide one. SetOnMonitorChange tells when the answer
// changes.
func (w *Window) MonitorMetrics() (width, height int, scale float64, ok bool) {
	if w.platWindow == nil {
		return 0, 0, 0, false
	}
	metrics, ok := w.platWindow.MonitorMetrics()
	if !ok {
		return 0, 0, 0, false
	}
	return metrics.Width, metrics.Height, metrics.Scale, true
}

// WindowManager tracks all open windows in the application.
// Thread-safe: all methods are protected by a read-write mutex.
type WindowManager struct {
	mu      sync.RWMutex
	windows map[WindowID]*Window
	order   []WindowID // insertion order for deterministic render iteration
	focused WindowID   // currently focused window, zero if none
	// ID pool
	freeIDs       []WindowID                    // available IDs for reuse
	nextID        WindowID                      // 1, 2, 3... (monotonically increasing when pool is empty)
	platformIndex map[platform.WindowID]*Window // for routing platform events by platform ID
}

// newWindowManager creates a new empty WindowManager.
func newWindowManager() *WindowManager {
	return &WindowManager{
		windows:       make(map[WindowID]*Window, 8),
		platformIndex: make(map[platform.WindowID]*Window, 8),
		nextID:        1,
	}
}

// add registers a window in the manager.
// If no window has focus yet, the new window receives focus.
func (wm *WindowManager) add(w *Window) {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	wm.windows[w.id] = w
	wm.order = append(wm.order, w.id)

	if w.platformID != 0 {
		wm.platformIndex[w.platformID] = w
	}

	if wm.focused == 0 {
		wm.focused = w.id
	}
}

// remove unregisters a window from the manager.
// If the removed window had focus, focus moves to the first remaining window.
func (wm *WindowManager) remove(id WindowID) {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	w, ok := wm.windows[id]
	if !ok {
		return
	}

	if w.platformID != 0 {
		delete(wm.platformIndex, w.platformID)
	}

	delete(wm.windows, id)
	for i, wid := range wm.order {
		if wid == id {
			wm.order = append(wm.order[:i], wm.order[i+1:]...)
			break
		}
	}
	if wm.focused == id {
		wm.focused = 0
		if len(wm.order) > 0 {
			wm.focused = wm.order[0]
		}
	}
}

// get returns the window with the given ID, or nil if not found.
func (wm *WindowManager) get(id WindowID) *Window {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return wm.windows[id]
}

// count returns the number of tracked windows.
func (wm *WindowManager) count() int {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return len(wm.windows)
}

// focusedWindow returns the currently focused window, or nil if none.
// Used by VSync strategy: focused window = Fifo, others = Immediate (ADR-010).
// Will be called when VSync switching is wired into the multi-window frame loop.
func (wm *WindowManager) focusedWindow() *Window { //nolint:unused // VSync switching will call this when surface reconfigure is wired
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	if wm.focused == 0 {
		return nil
	}
	return wm.windows[wm.focused]
}

// setFocus changes the focused window and adjusts VSync strategy.
// Called when platform sends focus events (EventFocus).
func (wm *WindowManager) setFocus(id WindowID) {
	wm.mu.Lock()
	defer wm.mu.Unlock()
	if _, ok := wm.windows[id]; ok {
		wm.focused = id
	}
}

// allocate returns a fresh WindowID, reusing freed IDs when possible.
// Thread-safe.
func (wm *WindowManager) allocate() WindowID {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	if len(wm.freeIDs) > 0 {
		// pop from pool
		id := wm.freeIDs[len(wm.freeIDs)-1]
		wm.freeIDs = wm.freeIDs[:len(wm.freeIDs)-1]
		return id
	}
	id := wm.nextID
	wm.nextID++
	return id
}

// release returns a WindowID back to the pool for future reuse.
// Thread-safe.
func (wm *WindowManager) release(id WindowID) {
	wm.mu.Lock()
	defer wm.mu.Unlock()

	wm.freeIDs = append(wm.freeIDs, id)
}

// getByPlatformID returns the window with the given platform ID, or nil.
// Used for routing platform events (where the event carries the platform's window ID).
func (wm *WindowManager) getByPlatformID(pid platform.WindowID) *Window {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return wm.platformIndex[pid]
}

// NewWindow creates a new secondary window with its own rendering surface.
// The window is registered in the WindowManager and participates in the
// multi-window frame loop. Set OnDraw via Window.SetOnDraw() to render content.
//
// Must be called after Run() has started (the renderer must be initialized).
// The GPU surface is created on the render thread. Secondary windows default
// to VSync off (Immediate present mode) following ADR-010 strategy.
//
// The primary window (created by Run) is always available via PrimaryWindow().
//
// Wayland opens one window: there NewWindow returns an error and opens
// nothing while the primary window is open.
func (a *App) NewWindow(config Config) (*Window, error) {
	if a.manager == nil || a.renderer == nil {
		return nil, fmt.Errorf("%w: NewWindow called before Run()", ErrNotInitialized)
	}

	// Secondary windows: Immediate (ADR-010 VSync strategy).
	w, err := a.openWindow(config, false)
	if err != nil {
		return nil, err
	}

	// Show the window now that the GPU surface is ready — mirrors the primary
	// window path in app.go where Show() is called after GPU init.
	w.Show()

	// Install live-resize hook for macOS so this window re-renders during drag.
	// Without it, AppKit stretches the last frame to fill the new window size.
	// Mirrors the primary window hook in registerPrimaryWindow. A HostLoop
	// installs none, so nothing draws inside its PumpEvents.
	platWindow := w.platWindow
	if lr, ok := platWindow.(platform.LiveResizeRenderer); ok && !a.hostLoopStarted {
		capturedW := w
		capturedWS := w.surface
		lr.SetLiveResizeHook(func() {
			if a.renderLoop == nil {
				return
			}
			physW, physH := platWindow.PhysicalSize()
			if physW > 0 && physH > 0 {
				a.renderLoop.RunOnRenderThreadVoid(func() {
					// The frame below tries a failed configure again and logs it.
					_ = capturedWS.resize(physW, physH, a.renderer.device, a.renderer.adapter)
				})
			}
			logW, logH := platWindow.LogicalSize()
			if capturedW.onResize != nil && logW > 0 && logH > 0 {
				capturedW.onResize(logW, logH)
			}
			a.renderFrameMultiThread()
		})
	}

	// Request a redraw so the new window gets its first frame.
	if a.invalidator != nil {
		a.invalidator.Invalidate()
	}

	return w, nil
}

// PrimaryWindow returns the primary application window.
// This is the window created by Run() and is always available after
// the renderer has been initialized.
//
// Returns nil if called before Run().
func (a *App) PrimaryWindow() *Window {
	return a.primaryWindow
}

// WindowCount returns the number of open windows.
// Returns 0 if called before Run().
func (a *App) WindowCount() int {
	if a.windowManager == nil {
		return 0
	}
	return a.windowManager.count()
}

// destroyWindow removes any window, the primary included, and releases its
// GPU and platform resources. The GPU surface is released on the render
// thread. Does nothing once the window is removed.
func (a *App) destroyWindow(id WindowID) {
	w := a.windowManager.get(id)
	if w == nil {
		return
	}

	a.windowManager.remove(id)
	a.windowManager.release(id)

	// Clear the live resize hook before destroying the surface so AppKit
	// cannot fire windowDidResize: on a torn-down RenderTarget.
	if lr, ok := w.platWindow.(platform.LiveResizeRenderer); ok {
		lr.SetLiveResizeHook(nil)
	}

	// Release GPU surface on the render thread.
	if w.surface != nil {
		a.renderLoop.RunOnRenderThreadVoid(func() {
			w.surface.destroy()
		})
	}

	// Destroy the platform window.
	if w.platWindow != nil {
		w.platWindow.Destroy()
	}

	w.visible = false

	if w == a.primaryWindow {
		a.primaryWindow = nil
		a.detachIMEWindow()
		a.platWindow = nil
		if a.renderer != nil {
			a.renderer.primary = nil
		}
	}

	if a.onAnyWindowClosed != nil {
		a.onAnyWindowClosed(id)
	}
}

// openWindow creates a hidden platform window with its surface, configured
// when the window already reports a size, and registers it. vsync picks the
// surface's present mode. A platform whose windows' surfaces come and go
// tells the window's own with EventSurfaceCreated.
func (a *App) openWindow(config Config, vsync bool) (*Window, error) {
	// Create platform window via PlatformManager.
	platWindow, err := a.manager.CreateWindow(platform.Config{
		Title:       config.Title,
		Width:       config.Width,
		Height:      config.Height,
		Resizable:   config.Resizable,
		Fullscreen:  config.Fullscreen,
		Frameless:   config.Frameless,
		Transparent: config.Transparent,
		UseDirectComposition: config.Transparent &&
			a.config.GraphicsAPI == GraphicsAPIDX12,
		TabbingMode:       int(config.TabbingMode),
		TabbingIdentifier: config.TabbingIdentifier,
	})
	if err != nil {
		return nil, fmt.Errorf("gogpu: create window: %w", err)
	}

	ws := &RenderTarget{
		renderer:    a.renderer,
		platWindow:  platWindow,
		vsync:       vsync,
		transparent: config.Transparent,
	}
	if _, surfaceEvents := a.manager.(platform.SurfaceAcknowledger); !surfaceEvents {
		if err := a.initWindowSurface(ws); err != nil {
			platWindow.Destroy()
			return nil, err
		}
	}

	// Allocate internal ID
	internalID := a.windowManager.allocate()

	// Create Window and register in WindowManager.
	w := &Window{
		app:             a,
		id:              internalID,
		platformID:      platWindow.ID(),
		config:          config,
		surface:         ws,
		platWindow:      platWindow,
		headerAlignment: config.HeaderAlignment,
	}

	applyHeaderAlignment(platWindow, config.HeaderAlignment)
	a.windowManager.add(w)
	return w, nil
}
