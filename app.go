package gogpu

import (
	"io"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/gogpu/gogpu/gpu/types"
	"github.com/gogpu/gogpu/input"
	"github.com/gogpu/gogpu/internal/platform"
	"github.com/gogpu/gogpu/internal/thread"
	"github.com/gogpu/gpucontext"
)

type appRenderLoop interface {
	RunOnRenderThreadVoid(fn func())
	Stop()
	RequestResize(w, h uint32)
	ConsumePendingResize() (uint32, uint32, bool)
}

func physicalSizeUint32(width, height int) (uint32, uint32, bool) {
	if width <= 0 || height <= 0 {
		return 0, 0, false
	}
	maxUint32 := uint64(^uint32(0))
	if uint64(width) > maxUint32 || uint64(height) > maxUint32 {
		return 0, 0, false
	}
	return uint32(width), uint32(height), true
}

// App is the main application type.
// It manages the window, rendering, and application lifecycle.
//
// The App uses a multi-thread architecture for maximum responsiveness:
//   - Main thread: Window events (Win32/Cocoa/X11 message pump)
//   - Render thread: All GPU operations (device, swapchain, commands)
//
// This separation ensures the window stays responsive during heavy GPU
// operations like swapchain recreation.
type App struct {
	config            Config
	manager           platform.PlatformManager // process-level (multi-window)
	platWindow        platform.PlatformWindow  // primary window (per-window ops)
	startedWindow     platform.PlatformWindow  // primary window HostLoop.Start created; kept for Stop after a close clears platWindow
	hostLoopStarted   bool                     // a HostLoop owns the loop, so Run refuses
	renderer          *Renderer
	primaryPlatformID platform.WindowID

	// pendingSurfaceReleaseWindow names the window whose surface release
	// HostLoop.EndFrame owes (see destroyWindowSurfaceFromEvent), zero for none.
	pendingSurfaceReleaseWindow platform.WindowID

	// Multi-thread rendering
	renderLoop appRenderLoop

	// User callbacks
	onDraw             func(*Context)
	onUpdate           func(float64) // delta time in seconds
	onResize           func(int, int)
	onClose            func() // called before renderer destruction
	onAnyWindowClosed  func(WindowID)
	onSurfaceAvailable func()                             // platform can create GPU surfaces (ADR-026)
	onSurfaceDestroyed func()                             // must drop GPU surfaces NOW (ADR-026)
	onResumed          func()                             // app visible/active (ADR-026)
	onSuspended        func()                             // app backgrounded (ADR-026)
	onMemoryWarning    func()                             // free caches or be killed (ADR-026)
	onSurfaceLost      func(error)                        // surface-loss episode (P2-API-009)
	onDeviceLost       func(error)                        // terminal device loss (P2-API-009)
	onFileDrop         func(paths []string, x, y float64) // OS file drag-and-drop
	hitTestCallback    gpucontext.HitTestCallback

	// onKeyboardLayoutChanged is called at each keyboard layout change.
	onKeyboardLayoutChanged func()

	// State
	running                atomic.Bool
	focused                bool         // true when the window has keyboard focus
	lifecycle              AppLifecycle // ADR-026 universal lifecycle state
	quitOnLastWindowClosed bool         // default true — exit when last window closes
	lastFrame              time.Time

	// deviceLostErr is the terminal error delivered by OnDeviceLost; Run
	// returns it once the loop stops. Consumer-owned (event-loop goroutine).
	deviceLostErr error

	// Event-driven rendering
	invalidator   *Invalidator
	pendingRedraw atomic.Bool
	animations    *AnimationController
	// wakeupFn unblocks WaitEvents from any goroutine (Quit, timers).
	// Stored atomically so Quit never races with manager/invalidator publish.
	wakeupFn atomic.Value // holds func()

	// Event source for gpucontext integration
	eventSource *eventSourceAdapter

	// IME controller state is kept on App so widgets may configure IME before
	// Run creates the native window; initPlatform replays it. The platform
	// applies the changes on its window thread (gpucontext.IMEController
	// threading contract), so these guards only cover the values.
	imeMu             sync.Mutex
	imeTarget         platform.PlatformWindow // window the controller drives; see ime.go
	imeEnabled        bool
	imeConfigured     bool
	imeCursorArea     gpucontext.IMECursorArea
	imeAreaSet        bool
	imePurpose        gpucontext.ContentPurpose
	imeHints          gpucontext.ContentHint
	imeContentSet     bool
	imeSurrounding    gpucontext.IMESurroundingText
	imeSurroundingSet bool

	// Input state for Ebiten-style polling (KeyJustPressed, etc.)
	inputState *input.State

	// Input event queue for SDL-style PollInputEvent (ADR-058).
	// Lazy-initialized on first PollInputEvent call. Events are collected
	// during classifyEvent dispatch and drained each frame.
	inputEvents []gpucontext.InputEvent

	// Reused by every pump, so draining events allocates no slices.
	pumpedEvents     []platform.Event
	secondaryResizes []platform.Event

	// Resource tracker for automatic GPU resource cleanup on shutdown.
	tracker *resourceTracker

	// Multi-window management (Phase 3 of ADR-010).
	// windowManager tracks all open windows; primaryWindow is the first window
	// created by Run(). The existing frame loop uses a.renderer (single-window
	// path); the multi-window frame loop will iterate windowManager when
	// platforms implement PlatformManager.
	windowManager *WindowManager
	primaryWindow *Window

	menu                   *Menu
	customMenus            []customMenuEntry
	pendingSystemMenuItems map[SystemMenu][]MenuItem
}

type customMenuEntry struct {
	name string
	menu *Menu
}

// NewApp creates a new application with the given configuration.
func NewApp(config Config) *App {
	return &App{
		config:                 config,
		quitOnLastWindowClosed: true,
	}
}

// SetQuitOnLastWindowClosed controls whether the app exits when the last
// window is closed. Default is true (standard desktop behavior).
// Set to false for tray apps, background services, or headless mode (ADR-026).
func (a *App) SetQuitOnLastWindowClosed(quit bool) *App {
	a.quitOnLastWindowClosed = quit
	return a
}

// Lifecycle returns the current application lifecycle state (ADR-026).
// Desktop apps are always AppRunning after Run() starts. On Android a trip to
// the background moves it through AppSuspending, while OnSuspended runs, to
// AppSuspended, and the return through AppResuming, while OnResumed runs, to
// AppRunning, as the events PumpEvents dispatches tell.
func (a *App) Lifecycle() AppLifecycle {
	return a.lifecycle
}

// OnSurfaceAvailable registers a callback invoked when the platform can
// create GPU surfaces. On desktop this fires once during init. On Android it
// fires each time the window's surface is made on a new native window, the
// first included, once the surface is made, from the events PumpEvents
// dispatches.
func (a *App) OnSurfaceAvailable(fn func()) *App {
	a.onSurfaceAvailable = fn
	return a
}

// OnSurfaceDestroyed registers a callback invoked when GPU surfaces must
// be dropped immediately. On desktop this never fires. On Android it fires
// when the native window is being destroyed (onNativeWindowDestroyed), once
// the window's surface was released, and the window draws nothing until
// OnSurfaceAvailable.
func (a *App) OnSurfaceDestroyed(fn func()) *App {
	a.onSurfaceDestroyed = fn
	return a
}

// OnResumed registers a callback invoked when the app becomes visible
// and interactive. On desktop this never fires. On mobile it maps to
// Activity.onStart / UIApplication.didBecomeActive, though not at the
// launch's own start: it follows an OnSuspended.
func (a *App) OnResumed(fn func()) *App {
	a.onResumed = fn
	return a
}

// OnSuspended registers a callback invoked when the app is backgrounded.
// On desktop this never fires. On mobile it maps to Activity.onStop /
// UIApplication.willResignActive. Stop rendering, save state.
func (a *App) OnSuspended(fn func()) *App {
	a.onSuspended = fn
	return a
}

// OnMemoryWarning registers a callback invoked when the OS requests
// the app to free memory. On desktop this never fires. On mobile it maps
// to Activity.onLowMemory / UIApplication.didReceiveMemoryWarning.
func (a *App) OnMemoryWarning(fn func()) *App {
	a.onMemoryWarning = fn
	return a
}

// OnSurfaceLost registers a callback invoked when the renderer loses its
// surface and begins recovering by recreating it.
//
// The delivered error satisfies errors.Is(err, ErrSurfaceLost) and carries the
// backend cause, so errors.Is also matches the backend's own sentinel where it
// reports one. It fires on the transition into a loss episode — once per
// episode, and again only after a successful recreate followed by a new loss;
// episodes that begin between two dispatches coalesce into one callback
// carrying the latest cause (the app observes "lost now", not a count).
// While the surface is lost, drawing calls return errors that match
// ErrSurfaceLost and frames pause. Three consecutive failed recreates escalate
// to a terminal device loss: OnDeviceLost fires instead and Run returns the
// error.
//
// Unlike OnSurfaceDestroyed, which reports the platform destroying the surface
// (ADR-026: the app must drop GPU surfaces immediately, e.g. Android onStop),
// this reports a GPU-side loss that gogpu recovers from on its own.
//
// The callback runs on the event-loop goroutine and must not block — a stalled
// surface callback stalls the very recovery it reports.
func (a *App) OnSurfaceLost(fn func(err error)) *App {
	a.onSurfaceLost = fn
	return a
}

// OnDeviceLost registers a callback invoked when the GPU device is lost and
// cannot recover. The delivered error satisfies errors.Is(err, ErrDeviceLost)
// and errors.Is(err, wgpu.ErrDeviceLost), and carries the backend cause.
//
// Per-backend coverage: device loss is reported where the backend exposes it —
// today the DX12 health check (DEVICE_REMOVED diagnostics) and any backend
// whose submit reports a lost device. The browser build has no health signal;
// the -tags rust build reports only "destroyed" until the webgpu binding gains
// lost-device reporting (webgpu v0.6.0). Where the backend cannot tell, this
// callback never fires and rendering continues.
//
// The callback runs once, on the event-loop goroutine, before Run returns; it
// must not block. After Run returns that error the App is not re-runnable —
// restarting means a new process (an in-place restart would be a separate,
// later addition). Under a HostLoop it runs in PumpEvents, once for each
// device lost, and HostLoop.ReplaceDevice replaces the device in place.
func (a *App) OnDeviceLost(fn func(err error)) *App {
	a.onDeviceLost = fn
	return a
}

// OnDraw sets the callback for rendering each frame.
// The Context is only valid during the callback.
// If the primary window has been created (after Run starts), its draw
// callback is also updated to stay in sync.
func (a *App) OnDraw(fn func(*Context)) *App {
	a.onDraw = fn
	if a.primaryWindow != nil {
		a.primaryWindow.onDraw = fn
	}

	return a
}

// OnUpdate sets the callback for logic updates each frame.
// The parameter is delta time in seconds since the last frame.
func (a *App) OnUpdate(fn func(float64)) *App {
	a.onUpdate = fn
	return a
}

// OnResize sets the callback for window resize events.
// If the primary window has been created (after Run starts), its resize
// callback is also updated to stay in sync.
func (a *App) OnResize(fn func(width, height int)) *App {
	a.onResize = fn
	if a.primaryWindow != nil {
		a.primaryWindow.onResize = fn
	}
	return a
}

// OnClose sets the callback invoked when the application is shutting down,
// before the GPU renderer is destroyed. Use this to release GPU resources
// (e.g., ggcanvas.Canvas) that depend on the renderer being alive.
//
// The callback runs on the render thread.
func (a *App) OnClose(fn func()) *App {
	a.onClose = fn
	return a
}

// OnAnyWindowClosed registers a callback invoked after a window has been
// destroyed (secondary) or when the primary window closes.
// The callback receives the internal window ID.
// Use it for app‑level observations like updating a tab count.
func (a *App) OnAnyWindowClosed(fn func(WindowID)) *App {
	a.onAnyWindowClosed = fn
	return a
}

// OnDragDrop sets the callback for OS file drag-and-drop events.
// When files are dragged from the OS file manager and dropped on the window,
// this callback is invoked with the list of file paths and the drop position
// in physical pixels. Supported on Windows (WM_DROPFILES), macOS
// (NSDraggingDestination), X11 (XDND v5), and Wayland (wl_data_device).
func (a *App) OnDragDrop(fn func(paths []string, x, y float64)) *App {
	a.onFileDrop = fn
	return a
}

// SetTitle changes the window title at runtime.
func (a *App) SetTitle(title string) {
	a.config.Title = title
	if a.platWindow != nil {
		a.platWindow.SetTitle(title)
	}
}

// Title returns the current window title.
func (a *App) Title() string {
	return a.config.Title
}

// OnFocus registers a callback invoked when the window gains or loses focus.
// The callback receives true when the window becomes focused, false when it loses focus.
func (a *App) OnFocus(fn func(focused bool)) *App {
	a.EventSource() // ensure eventSource is initialized
	a.eventSource.OnFocus(fn)
	return a
}

// OnKeyboardLayoutChanged registers a callback invoked when the keyboard
// layout changes, after which KeyLabel answers the new layout's labels. It is
// also invoked when the layout first becomes known: on Linux, the keymap
// arrives with the first window.
func (a *App) OnKeyboardLayoutChanged(fn func()) *App {
	a.onKeyboardLayoutChanged = fn
	return a
}

// InSizeMove reports whether the user is in a modal window resize/move loop.
// While true, applications should defer expensive content relayout (e.g. terminal
// grid changes) but may still repaint at the current content resolution.
func (a *App) InSizeMove() bool {
	if a.platWindow == nil {
		return false
	}
	return a.platWindow.InSizeMove()
}

// HasFocus reports whether the window currently has keyboard focus.
func (a *App) HasFocus() bool {
	return a.focused
}

// SetMinSize sets the minimum window size in logical pixels at runtime.
// Use 0 for both dimensions to remove the minimum constraint.
func (a *App) SetMinSize(width, height int) {
	a.config.MinWidth = width
	a.config.MinHeight = height
	if a.platWindow != nil {
		a.platWindow.SetMinSize(width, height)
	}
}

// SetMaxSize sets the maximum window size in logical pixels at runtime.
// Use 0 for both dimensions to remove the maximum constraint.
func (a *App) SetMaxSize(width, height int) {
	a.config.MaxWidth = width
	a.config.MaxHeight = height
	if a.platWindow != nil {
		a.platWindow.SetMaxSize(width, height)
	}
}

// RequestSize requests the primary window to resize its content area to the
// given logical size in DIP (device-independent pixels). Non-positive dimensions
// are ignored. The size is clamped to any configured min/max constraints.
// The request is ignored when the window is in fullscreen mode. On Wayland,
// this is advisory — the compositor may reject the request for tiled windows.
func (a *App) RequestSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}

	// Clamp to constraints.
	if a.config.MinWidth > 0 && width < a.config.MinWidth {
		width = a.config.MinWidth
	}
	if a.config.MinHeight > 0 && height < a.config.MinHeight {
		height = a.config.MinHeight
	}
	if a.config.MaxWidth > 0 && width > a.config.MaxWidth {
		width = a.config.MaxWidth
	}
	if a.config.MaxHeight > 0 && height > a.config.MaxHeight {
		height = a.config.MaxHeight
	}

	// Dispatch to primary window.
	if a.primaryWindow != nil && a.primaryWindow.platWindow != nil {
		a.primaryWindow.platWindow.RequestSize(width, height)
	}
}

// TrackResource registers an io.Closer for automatic cleanup during shutdown.
// Tracked resources are closed in LIFO (reverse) order after WaitIdle and
// before the renderer is destroyed, so the GPU device is still alive.
//
// Use this instead of OnClose for automatic resource lifecycle management.
// Resources that implement io.Closer (like ggcanvas.Canvas) can be tracked.
//
// Safe to call from any goroutine. If called after shutdown, the resource
// is closed immediately.
//
// Example:
//
//	canvas, _ := ggcanvas.New(provider, 800, 600)
//	app.TrackResource(canvas)
//	// canvas.Close() will be called automatically on shutdown
func (a *App) TrackResource(c io.Closer) {
	if a.tracker == nil {
		a.tracker = &resourceTracker{}
	}
	a.tracker.Track(c, "")
}

// UntrackResource removes a resource from automatic cleanup tracking.
// Call this when you close a resource manually before shutdown to prevent
// double-close.
func (a *App) UntrackResource(c io.Closer) {
	if a.tracker == nil {
		return
	}
	a.tracker.Untrack(c)
}

// Compile-time check that App implements ResourceTracker.
var _ ResourceTracker = (*App)(nil)

// Run starts the application main loop with multi-thread architecture.
// This function blocks until the application quits.
//
// The main loop uses a professional multi-thread pattern (Ebiten/Gio):
//   - Main thread: Window events only (keeps window responsive)
//   - Render thread: All GPU operations (device, swapchain, commands)
//
// This ensures the window never shows "Not Responding" during heavy
// GPU operations like swapchain recreation (vkDeviceWaitIdle).
func (a *App) Run() error {
	if a.hostLoopStarted {
		return ErrHostLoopStarted
	}
	// Lock main goroutine to OS main thread.
	// Required for Win32/Cocoa window operations.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Run is a HostLoop with gogpu's own render thread and loop.
	//
	// On Windows, DefWindowProc enters a modal message loop during window
	// drag/resize that blocks the main loop entirely. A WM_TIMER (~60fps)
	// fires inside the modal loop to invoke modalFrameTick, which runs the
	// same update+render cycle as the main loop, on the main thread, so
	// onUpdate and onDraw stay serialized. On macOS/Linux it is never called.
	// Future: an independent render thread running on its own schedule would
	// eliminate this callback entirely. See ROADMAP.md for details.
	loop := HostLoop{app: a}
	if err := loop.start(thread.NewRenderLoop(), a.modalFrameTick); err != nil {
		return err
	}
	defer loop.stop()

	// macOS's live resize is the same kind of loop: AppKit runs the drag
	// inside the event pump, and Run draws its frames from the live-resize
	// hook. A HostLoop installs neither, so nothing draws inside its pump.
	a.setupLiveResizeHook(a.platWindow)
	a.setupLiveResizePhaseHooks(a.platWindow)

	// Main loop with three rendering modes (ADR-023):
	//   1. IDLE: No activity — block on OS events (0% CPU, <1ms response)
	//   2. ANIMATING: StartAnimation() — loop active, onUpdate every tick,
	//      OnDraw ONLY when RequestRedraw() called (demand-driven, <1% GPU)
	//   3. CONTINUOUS: ContinuousRender=true — OnDraw every VSync (game loop)
	a.runMainLoop()
	if a.deviceLostErr != nil {
		return a.deviceLostErr
	}
	return nil
}

// syncInitialSurfaceSize resizes the GPU surface once after the window is
// shown. macOS can report 0×0 PhysicalSize until the first layout pass, so
// configureSurface during initRenderer may skip; this sync lets the first
// OnDraw present.
func (a *App) syncInitialSurfaceSize() {
	a.renderLoop.RunOnRenderThreadVoid(func() {
		if a.renderer != nil && a.platWindow != nil && a.renderer.primary != nil {
			pw, ph := a.platWindow.PhysicalSize()
			if pw > 0 && ph > 0 {
				a.renderer.Resize(pw, ph)
			}
		}
	})
}

// shutdown runs the Run() teardown sequence. Order matters on X11/NVIDIA
// (see step 4 below). All GPU steps run on the render thread for thread
// safety.
//  1. WaitForGPU / DrainDeferredDestroys / tracker.CloseAll / onClose
//  2. Renderer.Destroy()     — release GPU surface/device/adapter (NOT instance)
//  3. platWindow + manager   — close the OS window, if any, and the X11 Display
//  4. Renderer.ReleaseInstance() — unload the Vulkan driver (ICD) LAST
//  5. renderLoop.Stop()      — stop the render thread last of all
//
// Step 3 must precede step 4: the X11 close path is manager.Destroy()
// (x11PlatformWindow.Destroy is a no-op — teardown is on the platform).
// XCloseDisplay invokes the NVIDIA driver's XESetCloseDisplay hook; if the
// Vulkan instance — and thus the ICD — was already released, that hook
// points into unloaded code and SIGSEGVs. Close the display while the ICD
// is still loaded, release the instance afterwards.
func (a *App) shutdown(platWindow platform.PlatformWindow) {
	a.renderLoop.RunOnRenderThreadVoid(func() {
		a.renderer.WaitForGPU()
		a.renderer.DrainDeferredDestroys()
		if a.tracker != nil {
			_ = a.tracker.CloseAll()
		}
		if a.onClose != nil {
			a.onClose()
		}
	})
	a.destroyRendererAndPlatform(platWindow)
}

// destroyRendererAndPlatform runs steps 2 to 5 of shutdown. A start whose
// renderer failed runs it too, so what newRenderer created is released in the
// same order. A HostLoop has no primary platform window: platWindow is nil.
func (a *App) destroyRendererAndPlatform(platWindow platform.PlatformWindow) {
	if a.renderer != nil {
		a.renderLoop.RunOnRenderThreadVoid(func() {
			a.renderer.Destroy()
		})
	}
	if platWindow != nil {
		platWindow.Destroy()
	}
	a.manager.Destroy()
	if a.renderer != nil {
		a.renderLoop.RunOnRenderThreadVoid(func() {
			a.renderer.ReleaseInstance()
		})
	}
	a.renderLoop.Stop()
}

// startRunLoop marks the app running and primes state consumed by the
// first iteration of the main loop in Run().
func (a *App) startRunLoop() {
	a.running.Store(true)
	a.lifecycle = AppRunning

	// ADR-026: surface available on desktop = once at init. A platform whose
	// windows' surfaces come and go tells each.
	if _, surfaceEvents := a.manager.(platform.SurfaceAcknowledger); !surfaceEvents && a.onSurfaceAvailable != nil {
		a.onSurfaceAvailable()
	}
	a.lastFrame = time.Now()
	a.invalidator = newInvalidator(a.manager.WakeUp)
	a.wakeupFn.Store(a.manager.WakeUp)
	a.animations = &AnimationController{}
	if a.pendingRedraw.Swap(false) {
		a.invalidator.Invalidate()
	}
	a.invalidator.Invalidate() // Request initial frame
}

// runFrame executes one iteration of the main loop in Run(): waits for
// events when idle, processes platform events, ticks onUpdate, and draws
// a frame when the three-mode state detection (ADR-023) calls for one.
func (a *App) runFrame() {
	continuousRender := a.config.ContinuousRender
	animating := a.animations.IsAnimating()
	invalidated := a.invalidator.Consume()

	if !continuousRender && !animating && !invalidated {
		// IDLE: block on OS events (0% CPU, <1ms response)
		a.manager.WaitEvents()
	}

	// Process all pending platform events.
	// Events may call RequestRedraw() which sets invalidated for next check.
	a.processEventsMultiThread()

	// Check if invalidation arrived during event processing
	// (e.g., resize or UI framework responding to hover/click).
	if a.invalidator.Consume() {
		invalidated = true
	}

	// Calculate delta time
	now := time.Now()
	deltaTime := now.Sub(a.lastFrame).Seconds()
	a.lastFrame = now

	// Clamp deltaTime after long idle (WaitEvents can block for seconds/minutes).
	// Without clamping, physics and animations would jump on the first frame.
	// 66ms = ~15 FPS minimum, a safe upper bound for a single frame step.
	if deltaTime > 0.066 {
		deltaTime = 0.066
	}

	// onUpdate: ALWAYS when loop is active (ANIMATING + CONTINUOUS).
	// UI frameworks tick animations, process signals, run layout here.
	// If something changed, they call RequestRedraw() → invalidated = true.
	if a.onUpdate != nil {
		a.onUpdate(deltaTime)
	}

	// Check if onUpdate triggered RequestRedraw (UI spinner, animation tick).
	if a.invalidator.Consume() {
		invalidated = true
	}

	// OnDraw: CONTINUOUS = every VSync (games), otherwise only when dirty.
	// ANIMATING mode: onUpdate runs every tick, OnDraw only on RequestRedraw.
	// Lazy acquire inside: if OnDraw doesn't draw, no swapchain acquire.
	if (continuousRender || invalidated) && a.frameCallbackReady() {
		a.renderFrameMultiThread()
	}

	a.deliverLossCallbacks()
}

// deliverLossCallbacks hands the renderer's pending loss to the App callbacks
// on the event-loop goroutine (P2-API-009). Device loss is terminal and
// subsumes a pending surface episode: only the device callback fires then.
func (a *App) deliverLossCallbacks() {
	if a.renderer == nil {
		return
	}
	surfaceErr, deviceErr := a.renderer.ConsumeLoss()
	if surfaceErr != nil && a.onSurfaceLost != nil {
		a.onSurfaceLost(surfaceErr)
	}
	if deviceErr != nil {
		if a.onDeviceLost != nil {
			a.onDeviceLost(deviceErr)
		}
		a.deviceLostErr = deviceErr
	}
}

// newPlatformManagerFn creates a platform manager; replaced in tests to inject mocks.
var newPlatformManagerFn func() platform.PlatformManager = platform.NewManager

// newRendererFn creates the renderer; replaced in tests to run without a GPU.
var newRendererFn = newRenderer

// newWindowlessRendererFn creates the renderer HostLoop starts with, before
// any window; replaced in tests to run without a GPU.
var newWindowlessRendererFn = newWindowlessRenderer

// initPlatform initializes the platform manager, applies pending menu,
// and creates the primary window. All operations must be on the main thread.
func (a *App) initPlatform() (platform.PlatformWindow, error) {
	if err := a.initPlatformManager(); err != nil {
		return nil, err
	}

	// Create primary platform window.
	platWindow, err := a.manager.CreateWindow(platform.Config{
		Title:       a.config.Title,
		Width:       a.config.Width,
		Height:      a.config.Height,
		Resizable:   a.config.Resizable,
		Fullscreen:  a.config.Fullscreen,
		Frameless:   a.config.Frameless,
		Transparent: a.config.Transparent,
		UseDirectComposition: a.config.Transparent &&
			a.config.GraphicsAPI == types.GraphicsAPIDX12,
		MinWidth:  a.config.MinWidth,
		MinHeight: a.config.MinHeight,
		MaxWidth:  a.config.MaxWidth,
		MaxHeight: a.config.MaxHeight,
		Icon:      a.config.Icon,
	})
	if err != nil {
		// Nothing tears the platform down after a start that failed.
		a.manager.Destroy()
		return nil, err
	}

	// Store the primary platform window for per-window operations.
	a.platWindow = platWindow
	a.attachIMEWindow(platWindow)

	if a.hitTestCallback != nil {
		a.applyHitTestCallback()
	}

	applyHeaderAlignment(platWindow, a.config.HeaderAlignment)

	return platWindow, nil
}

// initPlatformManager initializes the platform manager with no window,
// names the app, applies pending menus and creates the input subsystems.
// It must run on the main thread.
func (a *App) initPlatformManager() error {
	platform.SetLogger(slogger())
	a.manager = newPlatformManagerFn()
	if err := a.manager.Init(); err != nil {
		return err
	}

	// Apply application name if set in config.
	if a.config.AppName != "" {
		a.manager.SetAppName(a.config.AppName)
	}

	a.applyPendingMenus()

	// Ensure input subsystems exist. Both EventSource() and Input() use
	// lazy init so callers can register callbacks before Run(). We must
	// NOT overwrite instances that were already created — UI frameworks
	// register callbacks on the EventSource obtained before Run().
	_ = a.Input()       // ensures a.inputState is initialized
	_ = a.EventSource() // ensures a.eventSource is initialized
	return nil
}

// applyPendingMenus installs the menu bar and any system menu items that
// were configured before Run(). Must run after the platform manager is
// initialized but before the primary window is created.
func (a *App) applyPendingMenus() {
	if a.menu != nil || len(a.customMenus) > 0 {
		a.updateNativeMenu()
	}
	if a.pendingSystemMenuItems == nil {
		return
	}
	for menu, items := range a.pendingSystemMenuItems {
		mgr, ok := a.manager.(platform.PlatMenuManager)
		if !ok {
			continue
		}
		for _, item := range items {
			mgr.AddToSystemMenu(platform.SystemMenu(menu), []platform.MenuItem{{
				Title:     item.Title,
				Action:    item.Action,
				Role:      platform.MenuRole(item.Role),
				Disabled:  item.Disabled,
				Separator: item.Separator,
			}})
		}
	}
	a.pendingSystemMenuItems = nil
}

// setupLiveResizeHook enables rendering during macOS live resize (Rio/winit pattern).
//
// On macOS, AppKit runs a modal tracking loop during window resize (inside
// sendEvent:) that blocks our outer event loop. The hook fires on every
// windowDidResize: tick; we resize the GPU surface to the current window
// size and render a full frame synchronously, exactly like Rio renders
// inside drawRect: during live resize. The main thread blocks in
// renderFrameMultiThread until the render thread has presented, so the
// frame lands inside the same AppKit resize tick — no stretch, no crop.
//
// Leak prevention (multi-GB IOSurface churn of earlier iterations):
//  1. Transaction present during drag (setupLiveResizePhaseHooks below): the
//     drawable swap commits atomically with the resize CA transaction,
//     so Core Animation releases superseded drawables immediately
//     instead of stockpiling them until the drag ends.
//  2. allowsNextDrawableTimeout=false: nextDrawable blocks instead of
//     failing under pool pressure, which previously triggered a
//     reconfigure-allocate spiral via recoverFromAcquireError.
func (a *App) setupLiveResizeHook(platWindow platform.PlatformWindow) {
	lr, ok := platWindow.(platform.LiveResizeRenderer)
	if !ok {
		return
	}
	lr.SetLiveResizeHook(func() {
		if a.renderLoop == nil {
			return
		}
		// Queue the current physical size for the render thread; the
		// swapchain is reconfigured there before OnDraw (Rio: set_drawable_size
		// on every Resized event). onResize (user layout callback) still
		// fires once after the drag via the normal event path.
		physW, physH := platWindow.PhysicalSize()
		if w, h, ok := physicalSizeUint32(physW, physH); ok {
			a.renderLoop.RequestResize(w, h)
		}
		a.renderFrameMultiThread()
	})
}

// setupLiveResizePhaseHooks toggles Metal transaction-based present around
// the live resize drag. Enabled only for the duration of the drag: outside
// a main-thread CA transaction, transaction present would defer frames
// until the next AppKit event (blank window).
func (a *App) setupLiveResizePhaseHooks(platWindow platform.PlatformWindow) {
	ph, ok := platWindow.(platform.LiveResizePhaser)
	if !ok {
		return
	}
	ph.SetLiveResizePhaseHooks(
		func() { a.setTransactionPresent(true) },
		func() { a.setTransactionPresent(false) },
	)
}

// setTransactionPresent toggles Metal transaction-based present on the
// render thread. Called from the live-resize phase hooks (see Run).
func (a *App) setTransactionPresent(enabled bool) {
	if a.renderLoop == nil || a.renderer == nil {
		return
	}
	a.renderLoop.RunOnRenderThreadVoid(func() {
		if a.renderer.primary != nil {
			a.renderer.primary.setTransactionPresent(enabled)
		}
	})
}

// initRenderer creates the render loop and initializes the renderer
// on the dedicated render thread. All GPU operations are confined there.
func (a *App) initRenderer(platWindow platform.PlatformWindow) error {
	// Initialize renderer on render thread (all GPU operations must be on same thread)
	var initErr error
	a.renderLoop.RunOnRenderThreadVoid(func() {
		a.renderer, initErr = newRendererFn(
			platWindow, a.config.GraphicsAPI, a.config.VSync, a.config.Transparent,
			deviceRequestFrom(&a.config),
		)
		if a.renderer != nil {
			// Loss delivery (P2-API-009): the render thread nudges the event
			// loop after recording a loss, so delivery does not wait for an
			// unrelated event. RequestRedraw is safe from any goroutine.
			a.renderer.wake = a.RequestRedraw
		}
	})
	if initErr != nil {
		return initErr
	}

	return nil
}

// processEventsMultiThread handles platform events with multi-thread pattern.
// Resize events are deferred to the render thread via RequestResize.
// Events that require visual update (resize, focus) call RequestRedraw()
// explicitly — the render loop renders only when invalidated or continuous.
// This matches the winit/Flutter/Qt pattern: platform layer delivers events,
// handlers decide whether to invalidate, render loop never guesses.
func (a *App) processEventsMultiThread() {
	// Clear the previous pump's input edges before applying this pump's
	// events, so edge detectors (JustPressed, JustReleased, Mouse.Delta)
	// hold from this pump until the next: onUpdate, which runs after the
	// pump, sees each edge once. Update() sets previous = current.
	if a.inputState != nil {
		a.inputState.Update()
	}

	// Reset public input event queue (ADR-058). Reuse backing array.
	a.inputEvents = a.inputEvents[:0]

	// Collect all events first, then process.
	// This allows us to coalesce resize events.
	var lastResize *platform.Event
	a.pumpedEvents = a.pumpedEvents[:0]

	for {
		event := a.manager.PollEvents()
		if event.Type == platform.EventNone {
			break
		}
		a.pumpedEvents = append(a.pumpedEvents, event)
	}

	// Classify events by type and window.
	a.secondaryResizes = a.secondaryResizes[:0]
	for i := range a.pumpedEvents {
		lastResize, a.secondaryResizes = a.classifyEvent(&a.pumpedEvents[i], lastResize, a.secondaryResizes)
	}

	// Queue primary window resize for render thread (deferred pattern).
	// RequestResize is an atomic coalesced store so rapid live-resize events
	// (macOS) collapse to one configure() call per render frame.
	if lastResize != nil && a.platWindow != nil && !a.platWindow.InSizeMove() {
		// Queue PHYSICAL size for render thread (GPU surface reconfiguration)
		physW, physH := lastResize.PhysicalWidth, lastResize.PhysicalHeight
		if w, h, ok := physicalSizeUint32(physW, physH); ok {
			a.renderLoop.RequestResize(w, h)
		}

		// Call user callback with LOGICAL size (what user expects for layout)
		if a.onResize != nil {
			a.onResize(lastResize.Width, lastResize.Height)
		}

		// The EventSource contract carries the same callback; subscribers only
		// saw it if the adapter was dispatched here (P2-EVENT-007).
		if a.eventSource != nil {
			a.eventSource.dispatchResize(lastResize.Width, lastResize.Height)
		}

		// Resize requires a render to reconfigure swapchain and repaint.
		a.RequestRedraw()
	}

	// Handle secondary window resize events.
	for i := range a.secondaryResizes {
		a.handleSecondaryResize(a.secondaryResizes[i])
	}

	// Dispatch end-of-frame events (gestures computed from pointer events)
	if a.eventSource != nil {
		a.eventSource.dispatchEndFrame()
	}
}

// handleSecondaryResize reports a secondary window's resize to its OnResize
// and asks for a frame. The window's surface takes the new size at the
// window's next frame, as the primary's does.
func (a *App) handleSecondaryResize(ev platform.Event) {
	w := a.windowManager.getByPlatformID(ev.WindowID)
	if w == nil || w.surface == nil {
		return
	}
	if w.onResize != nil {
		w.onResize(ev.Width, ev.Height)
	}
	a.RequestRedraw()
}

// windowFrame holds a snapshot of per-window state captured on the main thread
// for the render thread to use. This avoids accessing window/platform state
// from the render thread.
// classifyEvent routes a single platform event to the appropriate handler.
// handleFocusEvent applies a focus change: the window bookkeeping, the input
// reset on loss, the window's focus callback, the event-source dispatch and
// the queued FocusEvent.
func (a *App) handleFocusEvent(event *platform.Event) {
	a.focused = event.Focused
	if !event.Focused && a.inputState != nil {
		// The release of a key or button held while the focus goes away is
		// delivered to the new focus owner, never to us: clear the state so
		// a modifier does not stay stuck.
		a.inputState.Reset()
	}
	if w := a.windowManager.getByPlatformID(event.WindowID); w != nil {
		if event.Focused {
			a.windowManager.setFocus(w.id)
		}
		if w.onFocus != nil {
			w.onFocus(event.Focused)
		}
	}
	if a.eventSource != nil {
		a.eventSource.dispatchFocus(event.Focused)
	}
	a.inputEvents = append(a.inputEvents, gpucontext.FocusEvent{Focused: event.Focused})
	a.RequestRedraw()
}

func (a *App) classifyEvent(event *platform.Event, lastResize *platform.Event, secondaryResizes []platform.Event) (*platform.Event, []platform.Event) {
	isPrimary := event.WindowID == 0 ||
		(a.primaryWindow != nil && event.WindowID == a.primaryWindow.platformID)

	switch event.Type {
	case platform.EventResize:
		a.inputEvents = append(a.inputEvents, gpucontext.ResizeEvent{
			Width: event.Width, Height: event.Height,
		})
		if isPrimary {
			lastResize = event
		} else {
			secondaryResizes = append(secondaryResizes, *event)
		}
	case platform.EventClose:
		a.windowCloseEvent(event)
	case platform.EventExpose:
		// No X11 background pixmap — repaint revealed regions ourselves.
		a.RequestRedraw()
	case platform.EventFocus:
		a.handleFocusEvent(event)

	case platform.EventKeyDown:
		a.dispatchKeyEvent(event, true)
		a.inputEvents = append(a.inputEvents, gpucontext.KeyEvent{
			Key: event.Key, Mods: event.Mods, Pressed: true,
		})
	case platform.EventKeyUp:
		a.dispatchKeyEvent(event, false)
		a.inputEvents = append(a.inputEvents, gpucontext.KeyEvent{
			Key: event.Key, Mods: event.Mods, Pressed: false,
		})
	case platform.EventChar:
		a.dispatchCharEvent(event)
		a.inputEvents = append(a.inputEvents, gpucontext.CharEvent{Char: event.Char})
	case platform.EventIMECompositionStart, platform.EventIMECompositionUpdate,
		platform.EventIMECompositionEnd, platform.EventIMECanceled,
		platform.EventIMEDisabled, platform.EventIMEDeleteSurrounding:
		a.dispatchIMEEvent(event)
	case platform.EventPointerDown, platform.EventPointerUp, platform.EventPointerMove,
		platform.EventPointerEnter, platform.EventPointerLeave:
		a.dispatchPointerEvent(event)
		a.inputEvents = append(a.inputEvents, event.Pointer)
	case platform.EventScroll:
		a.dispatchScrollEvent(event)
		a.inputEvents = append(a.inputEvents, event.Scroll)
	case platform.EventScaleChanged:
		a.inputEvents = append(a.inputEvents, gpucontext.ScaleChangedEvent{
			ScaleFactor: event.ScaleFactor,
			Width:       event.Width,
			Height:      event.Height,
		})
		a.RequestRedraw()
	case platform.EventKeyboardLayoutChanged:
		a.dispatchKeyboardLayoutChanged()
	case platform.EventMonitorChanged:
		a.dispatchMonitorChanged(event)
	case platform.EventInsetsChanged:
		a.dispatchInsetsChanged(event)
	case platform.EventSurfaceCreated, platform.EventSurfaceDestroyed, platform.EventSuspended,
		platform.EventResumed, platform.EventMemoryWarning:
		a.dispatchLifecycleEvent(event)
	case platform.EventDragDrop:
		if a.onFileDrop != nil {
			a.onFileDrop(event.DragPaths, event.DragX, event.DragY)
			a.RequestRedraw()
		}
	}
	return lastResize, secondaryResizes
}

// dispatchMonitorChanged handles EventMonitorChanged from the platform: it
// calls the monitor change callback of the window the event names.
func (a *App) dispatchMonitorChanged(event *platform.Event) {
	if w := a.windowManager.getByPlatformID(event.WindowID); w != nil && w.onMonitorChange != nil {
		w.onMonitorChange()
	}
}

// dispatchInsetsChanged handles EventInsetsChanged from the platform: it
// calls the insets change callback of the window the event names.
func (a *App) dispatchInsetsChanged(event *platform.Event) {
	if w := a.windowManager.getByPlatformID(event.WindowID); w != nil && w.onInsetsChange != nil {
		w.onInsetsChange()
	}
}

// dispatchKeyEvent handles EventKeyDown and EventKeyUp from the platform.
func (a *App) dispatchKeyEvent(event *platform.Event, pressed bool) {
	w := a.windowManager.getByPlatformID(event.WindowID)
	a.dispatchKeyToWindow(w, event.Key, event.Mods, pressed)
	a.dispatchKeyToEventSource(event.Key, event.Mods, pressed)
	a.dispatchKeyToInputState(event.Key, pressed)
}

func (a *App) dispatchKeyToWindow(w *Window, key gpucontext.Key, mods gpucontext.Modifiers, pressed bool) {
	if w == nil {
		return
	}
	if pressed && w.onKeyPress != nil {
		w.onKeyPress(key, mods)
	}
	if !pressed && w.onKeyRelease != nil {
		w.onKeyRelease(key, mods)
	}
}

func (a *App) dispatchKeyToEventSource(key gpucontext.Key, mods gpucontext.Modifiers, pressed bool) {
	if a.eventSource == nil {
		return
	}
	if pressed {
		a.eventSource.dispatchKeyPress(key, mods)
	} else {
		a.eventSource.dispatchKeyRelease(key, mods)
	}
}

func (a *App) dispatchKeyToInputState(key gpucontext.Key, pressed bool) {
	if a.inputState == nil {
		return
	}
	inputKey := gpucontextKeyToInputKey(key)
	if inputKey != input.KeyUnknown {
		a.inputState.Keyboard().SetKey(inputKey, pressed)
	}
}

// dispatchCharEvent handles EventChar from the platform.
func (a *App) dispatchCharEvent(event *platform.Event) {
	w := a.windowManager.getByPlatformID(event.WindowID)
	windowListens := w != nil && w.onTextInput != nil
	sourceListens := a.eventSource != nil && a.eventSource.onTextInput != nil
	if !windowListens && !sourceListens {
		return
	}
	text := asciiText(event.Char)
	if text == "" {
		text = string(event.Char)
	}
	if windowListens {
		w.onTextInput(text)
	}
	if sourceListens {
		a.eventSource.dispatchTextInput(text)
	}
}

func (a *App) dispatchIMECompositionStart() {
	if a.eventSource != nil {
		a.eventSource.dispatchIMECompositionStart()
	}
}

// dispatchIMEEvent routes the IME lifecycle events to the event source.
func (a *App) dispatchIMEEvent(event *platform.Event) {
	switch event.Type {
	case platform.EventIMECompositionStart:
		a.dispatchIMECompositionStart()
	case platform.EventIMECompositionUpdate:
		if event.IME != nil {
			a.dispatchIMECompositionUpdate(event.IME.State)
		}
	case platform.EventIMECompositionEnd:
		if event.IME != nil {
			a.dispatchIMECompositionEnd(event.IME.Committed)
		}
	case platform.EventIMECanceled:
		a.dispatchIMECanceled()
	case platform.EventIMEDisabled:
		a.dispatchIMEDisabled()
	case platform.EventIMEDeleteSurrounding:
		if event.IME != nil {
			a.dispatchIMEDeleteSurrounding(event.IME.Delete)
		}
	}
}

func (a *App) dispatchIMECompositionUpdate(state gpucontext.IMEState) {
	if a.eventSource != nil {
		a.eventSource.dispatchIMECompositionUpdate(state)
	}
}

func (a *App) dispatchIMECompositionEnd(committed string) {
	if a.eventSource != nil {
		a.eventSource.dispatchIMECompositionEnd(committed)
	}
}

func (a *App) dispatchIMECanceled() {
	if a.eventSource != nil {
		a.eventSource.dispatchIMECanceled()
	}
}

func (a *App) dispatchIMEDisabled() {
	if a.eventSource != nil {
		a.eventSource.dispatchIMEDisabled()
	}
}

func (a *App) dispatchIMEDeleteSurrounding(event gpucontext.IMEDeleteSurroundingEvent) {
	if a.eventSource != nil {
		a.eventSource.dispatchIMEDeleteSurrounding(event)
	}
}

// dispatchPointerEvent handles pointer events (down/up/move/enter/leave) from the platform.
func (a *App) dispatchPointerEvent(event *platform.Event) {
	w := a.windowManager.getByPlatformID(event.WindowID)
	if w != nil && w.onPointer != nil {
		w.onPointer(event.Pointer)
	}
	if a.eventSource != nil {
		a.eventSource.dispatchPointerEvent(event.Pointer)
	}
	a.updateMouseStateFromPointer(event.Pointer)
}

// dispatchScrollEvent handles EventScroll from the platform.
func (a *App) dispatchScrollEvent(event *platform.Event) {
	w := a.windowManager.getByPlatformID(event.WindowID)
	if w != nil && w.onScroll != nil {
		w.onScroll(event.Scroll)
	}
	if a.eventSource != nil {
		a.eventSource.dispatchScrollEventDetailed(event.Scroll)
	}
	if a.inputState != nil {
		a.inputState.Mouse().SetScroll(float32(event.Scroll.DeltaX), float32(event.Scroll.DeltaY))
	}
}

// dispatchKeyboardLayoutChanged handles EventKeyboardLayoutChanged from the
// platform.
func (a *App) dispatchKeyboardLayoutChanged() {
	if a.onKeyboardLayoutChanged != nil {
		a.onKeyboardLayoutChanged()
	}
}

// windowCloseEvent handles CloseEvent from the platform.
func (a *App) windowCloseEvent(event *platform.Event) {
	w := a.windowManager.getByPlatformID(event.WindowID)
	if w == nil {
		return
	}

	if !w.safeOnClose() {
		return
	}

	a.destroyWindow(w.id)

	// Check if app should quit (ADR-026: QuitOnLastWindowClosed)
	if a.quitOnLastWindowClosed && a.windowManager.count() == 0 {
		a.running.Store(false)
	}
}

type windowFrame struct {
	window *Window
	onDraw func(*Context)
	scale  float64
	physW  int
	physH  int
}

// renderFrameMultiThread renders a frame using the render thread.
// All GPU operations happen on the render thread to keep main thread responsive.
func (a *App) registerPrimaryWindow(platWindow platform.PlatformWindow) {
	a.windowManager = newWindowManager()
	internalID := a.windowManager.allocate()
	a.primaryWindow = &Window{
		app:             a,
		id:              internalID,
		platformID:      platWindow.ID(),
		config:          a.config,
		surface:         a.renderer.primary,
		platWindow:      a.platWindow,
		onDraw:          a.onDraw,
		onResize:        a.onResize,
		headerAlignment: a.config.HeaderAlignment,
		visible:         true,
	}
	a.primaryPlatformID = platWindow.ID()
	a.windowManager.add(a.primaryWindow)
}

// renderFrameMultiThread renders a frame using the render thread.
// When multiple windows are open, each window with an onDraw callback gets
// its own beginFrame/draw/endFrame cycle. GPU submission polling happens once
// after all windows are presented.
func (a *App) renderFrameMultiThread() {
	// Collect visible windows with their main-thread state.
	a.windowManager.mu.RLock()
	frames := make([]windowFrame, 0, len(a.windowManager.order))
	for _, id := range a.windowManager.order {
		w := a.windowManager.windows[id]
		if w == nil || !w.visible {
			continue
		}
		pw, ph := w.platWindow.PhysicalSize()
		onDraw := w.onDraw
		if onDraw == nil {
			// On Wayland (and for consistency everywhere) the compositor only
			// shows the window after the first buffer commit via the GPU backend.
			// Without an onDraw callback no frame is ever presented and the window
			// stays invisible. Fall back to a black-clear so the surface is
			// committed at least once on startup and on any subsequent invalidation.
			onDraw = func(ctx *Context) { ctx.Clear(0, 0, 0, 1) }
		}
		// Do NOT skip when PhysicalSize is 0 — macOS can report 0×0 before the
		// first layout while the window is already visible. Skipping drops the
		// invalidation without calling OnDraw; resize later is the only redraw.
		// renderFrameGPU syncs the GPU surface from the platform before drawing.
		frames = append(frames, windowFrame{
			window: w,
			onDraw: onDraw,
			scale:  w.platWindow.ScaleFactor(),
			physW:  pw,
			physH:  ph,
		})
	}
	a.windowManager.mu.RUnlock()

	if len(frames) == 0 {
		return
	}

	// Execute GPU operations on render thread.
	a.renderLoop.RunOnRenderThreadVoid(func() {
		runInFramePool(func() {
			a.renderFrameGPU(frames)
		})
	})
}

// renderFrameGPU performs GPU work for all visible windows.
// Must run on the render thread inside runInFramePool on macOS.
func (a *App) renderFrameGPU(frames []windowFrame) {
	// Apply pending resize for the primary window (if still alive).
	// Applied during live resize too (Rio pattern): the surface tracks the
	// window every tick; resize() skips no-op reconfigures, and the Metal
	// layer's blocking nextDrawable + transaction present pace pool churn.
	if w, h, ok := a.renderLoop.ConsumePendingResize(); ok {
		if a.renderer.primary != nil {
			a.renderer.Resize(int(w), int(h))
		}
	}

	// Keep the GPU surface in sync with the platform window. On macOS the
	// renderer can hold 0×0 until the first layout; without this, OnDraw
	// sees FramebufferSize()==0 and returns without presenting.
	if a.platWindow != nil && a.renderer != nil && a.renderer.primary != nil {
		pw, ph := a.platWindow.PhysicalSize()
		if pw > 0 && ph > 0 {
			a.renderer.Resize(pw, ph)
		}
	}

	// Drain deferred destroys once per frame, not per window.
	a.renderer.DrainDeferredDestroys()

	for _, frame := range frames {
		ws := frame.window.surface
		if ws == nil {
			continue
		}
		if err := a.syncFrameSurfaceSize(ws, frame.physW, frame.physH); err != nil {
			// Nothing to draw to, as after a failed acquire below.
			a.reportFailedFrame(err)
			continue
		}

		// Lazy acquire: reset per-frame state for deferred beginFrame.
		// beginFrame is called on first draw call, not upfront.
		// If OnDraw produces no GPU work → no acquire, no present.
		ws.prepareLazyAcquire()

		// Set renderer's currentSurface so draw methods target this window.
		a.renderer.currentSurface = ws

		// Call per-window draw callback.
		ctx := newContextForSurface(a.renderer, ws, frame.scale)
		frame.onDraw(ctx)

		// No frame started. Two very different reasons:
		//
		// The callback issued no draw calls, so lazy acquire never acquired
		// anything. That is what lazy acquire is for, not a failure — there is
		// nothing to present and nothing to retry. Asking for another frame
		// here is a loop with no exit: a demand-driven UI draws nothing when
		// nothing changed, so the next frame draws nothing either, and the app
		// spins at whatever rate the platform allows, burning CPU on an idle
		// window (~27% of a core on X11, with no visible frames at all).
		//
		// Or a draw call did ask for the swapchain and could not have it
		// (surface outdated, not yet configured). Demand-driven mode already
		// consumed the invalidation, so that one does need another frame.
		//
		// ADR-067: overlay-only frame. If the composition texture still holds
		// content from the previous frame (composView != nil) and an overlay
		// needs another frame (e.g., FPS counter, fade animation), acquire the
		// swapchain and run endFrame to blit the preserved composition texture
		// with updated overlays. This enables self-sustaining overlay animation
		// even when the application's OnDraw callback draws nothing.
		if !ws.frameStarted && !ws.tryOverlayOnlyFrame() {
			if ws.acquireFailed {
				a.reportFailedFrame(ws.acquireErr)
			}
			a.renderer.endFrameStats(true) // idle: no acquire → present skipped (#484 FrameStats)
			ws.resetLazyState()
			a.renderer.currentSurface = nil
			continue
		}

		// On outdated, present() reconfigured the surface; re-render once at the
		// live scale (a DPI change is an outdated trigger, so frame.scale may be
		// stale). One retry only — looping can livelock a live resize; if still
		// outdated, request another frame since nothing else reschedules on-demand.
		if ws.frameStarted && a.endWindowFrame(ws) {
			ws.prepareLazyAcquire()
			frame.onDraw(newContextForSurface(a.renderer, ws, ws.platWindow.ScaleFactor()))
			if ws.frameStarted && a.endWindowFrame(ws) {
				a.RequestRedraw()
			}
		}

		// Self-sustaining debug overlay loop (ADR-066, Chromium pattern):
		// when any overlay returns true from Draw, request another frame so
		// it can continue animating (FPS counter, fade effects). The loop
		// automatically stops when all overlays return false.
		if ws.overlayNeedsRedraw {
			a.RequestRedraw()
		}
		ws.resetLazyState()
		a.renderer.currentSurface = nil
	}

	// Poll submissions once after all windows are presented.
	a.renderer.pollSubmissions()
}

// endWindowFrame presents ws's frame for Run's loop and answers whether
// present reconfigured an outdated surface. Run has no caller to give the
// present's error to, so it logs it.
func (a *App) endWindowFrame(ws *RenderTarget) bool {
	reconfigured, err := a.renderer.endFrameForSurface(ws)
	if err != nil {
		logFrameError(err)
	}
	return reconfigured
}

// reportFailedFrame handles a window's frame that Run's loop could not draw:
// it logs err, when there is one, since Run has no caller to give it to, and
// requests another frame, since the invalidation that asked for this one is
// consumed.
func (a *App) reportFailedFrame(err error) {
	if err != nil {
		logFrameError(err)
	}
	a.RequestRedraw()
}

// syncFrameSurfaceSize applies the window's physical size to its surface
// before a frame, and answers the configure's error.
func (a *App) syncFrameSurfaceSize(ws *RenderTarget, physW, physH int) error {
	// initRenderer may leave the surface unconfigured when PhysicalSize was 0.
	if !ws.CanRender() && ws.platWindow != nil {
		pw, ph := ws.platWindow.PhysicalSize()
		if pw > 0 && ph > 0 {
			if err := ws.resize(pw, ph, a.renderer.device, a.renderer.adapter); err != nil {
				return err
			}
		}
	}
	if physW <= 0 || physH <= 0 {
		return nil
	}
	width, height, ok := physicalSizeUint32(physW, physH)
	if !ok {
		return nil
	}
	if ws.width != width || ws.height != height {
		return ws.resize(physW, physH, a.renderer.device, a.renderer.adapter)
	}
	return nil
}

// modalFrameTick executes one update+render cycle during the Win32 modal
// drag/resize loop. Called from the WM_TIMER handler on the main thread.
//
// During modal resize, we propagate the current window size to the render
// thread so the swapchain is reconfigured to match. This prevents DWM from
// stretching the old-size frame to the new window dimensions.
//
// Note: only the swapchain is resized — the application's onResize callback
// is NOT called during modal drag. This prevents content re-centering artifacts.
// The onResize callback fires after WM_EXITSIZEMOVE via normal event processing.
func (a *App) modalFrameTick() {
	// Delta time
	now := time.Now()
	deltaTime := now.Sub(a.lastFrame).Seconds()
	a.lastFrame = now

	// Clamp deltaTime after long idle (same as main loop).
	if deltaTime > 0.066 {
		deltaTime = 0.066
	}

	// Update input state
	if a.inputState != nil {
		a.inputState.Update()
	}

	// User logic callback
	if a.onUpdate != nil {
		a.onUpdate(deltaTime)
	}

	// Propagate PHYSICAL window size to render thread for swapchain resize.
	// During modal loop, processEventsMultiThread doesn't run, so
	// RequestResize wouldn't be called otherwise.
	if a.platWindow == nil {
		return
	}
	width, height := a.platWindow.PhysicalSize()
	if w, h, ok := physicalSizeUint32(width, height); ok {
		a.renderLoop.RequestResize(w, h)
	}

	// Resize secondary window swapchains to match their current physical size.
	// During modal drag/resize on a secondary window, WM_SIZE events are
	// suppressed and processEventsMultiThread doesn't run, so we handle
	// swapchain updates here. resize() is a no-op when dimensions are unchanged.
	a.resizeSecondaryWindowsDuringModal()

	// Render frame on render thread (blocks until complete).
	a.renderFrameMultiThread()

	// Synchronize with compositor (DwmFlush on Windows).
	// This ensures our frame and the DWM window border update
	// appear in the same composition cycle, reducing resize lag.
	a.platWindow.SyncFrame()
}

// resizeSecondaryWindowsDuringModal resizes swapchains for secondary windows
// while a Win32 modal drag/resize loop is active. During the modal loop,
// WM_SIZE events are suppressed and processEventsMultiThread doesn't run, so
// secondary swapchains must be updated here instead.
func (a *App) resizeSecondaryWindowsDuringModal() {
	if a.windowManager == nil || a.renderer == nil {
		return
	}

	type pendingResize struct {
		ws   *RenderTarget
		w, h int
	}

	a.windowManager.mu.RLock()
	resizes := make([]pendingResize, 0, len(a.windowManager.order))
	for _, id := range a.windowManager.order {
		win := a.windowManager.windows[id]
		if win == nil || win.platWindow == nil || win.surface == nil {
			continue
		}
		if win == a.primaryWindow {
			continue // primary handled by RequestResize / ConsumePendingResize
		}
		pw, ph := win.platWindow.PhysicalSize()
		if pw > 0 && ph > 0 {
			resizes = append(resizes, pendingResize{win.surface, pw, ph})
		}
	}
	a.windowManager.mu.RUnlock()

	if len(resizes) == 0 {
		return
	}
	a.renderLoop.RunOnRenderThreadVoid(func() {
		for _, r := range resizes {
			// The frame that follows tries a failed configure again and logs it.
			_ = r.ws.resize(r.w, r.h, a.renderer.device, a.renderer.adapter)
		}
	})
}

// SetAppName sets the name of the application.
// This name is used in system menus (e.g. "About {AppName}", "Quit {AppName}" on macOS).
func (a *App) SetAppName(name string) {
	a.config.AppName = name
	if a.manager != nil {
		a.manager.SetAppName(name)
	}
}

// Quit requests the application to quit.
// The main loop will exit after completing the current frame.
// Safe to call from any goroutine. After startRunLoop, also wakes
// WaitEvents so the idle (event-driven) loop notices running=false
// without waiting for a device input event (GLFW/winit/SDL pattern).
func (a *App) Quit() {
	a.running.Store(false)
	if v := a.wakeupFn.Load(); v != nil {
		v.(func())()
	}
}

// frameCallbackReady checks if the platform allows rendering this frame.
// On Wayland, the compositor controls presentation timing via wl_surface.frame
// callbacks — if the compositor hasn't acked the previous frame, rendering is
// skipped to prevent outrunning the compositor's presentation rate (FRAME-001).
// On all other platforms, this always returns true.
func (a *App) frameCallbackReady() bool {
	if fg, ok := a.platWindow.(platform.FrameGater); ok {
		if !fg.FrameCallbackReady() {
			return false
		}
	}

	// Preserve the single-window fast path. Secondary windows are scanned only
	// after one of them has actually prepared compositor frame gating.
	if a.renderer == nil || !a.renderer.secondaryFrameGatePending.Load() {
		return true
	}
	if a.windowManager == nil {
		a.renderer.secondaryFrameGatePending.Store(false)
		return true
	}

	a.windowManager.mu.RLock()
	defer a.windowManager.mu.RUnlock()
	for _, id := range a.windowManager.order {
		w := a.windowManager.windows[id]
		if w == nil || !w.visible || w.platWindow == nil {
			continue
		}
		if fg, ok := w.platWindow.(platform.FrameGater); ok && !fg.FrameCallbackReady() {
			return false
		}
	}
	a.renderer.secondaryFrameGatePending.Store(false)
	return true
}

// RequestRedraw requests a frame redraw.
// In render-on-demand mode (ContinuousRender=false), this triggers a single frame render.
// In continuous mode, this has no effect as frames are rendered continuously.
// Safe to call from any goroutine.
func (a *App) RequestRedraw() {
	if a.invalidator != nil {
		a.invalidator.Invalidate()
		return
	}
	a.pendingRedraw.Store(true)
}

// StartAnimation signals that an animation is starting.
// While any animation is active, the main loop renders at VSync rate.
// Call Stop() on the returned token when the animation completes.
func (a *App) StartAnimation() *AnimationToken {
	token := a.animations.StartAnimation()
	a.RequestRedraw() // Wake up to start rendering
	return token
}

// Size returns the current window size in logical points (DIP).
// Use this for layout, UI coordinates, and user-facing dimensions.
func (a *App) Size() (width, height int) {
	if a.platWindow != nil {
		return a.platWindow.LogicalSize()
	}
	return a.config.Width, a.config.Height
}

// PhysicalSize returns the current GPU framebuffer size in device pixels.
// On Retina/HiDPI displays this is larger than Size() by ScaleFactor().
func (a *App) PhysicalSize() (width, height int) {
	if a.platWindow != nil {
		return a.platWindow.PhysicalSize()
	}
	return a.config.Width, a.config.Height
}

// ScaleFactor returns the DPI scale factor.
// 1.0 = standard (96 DPI on Windows, 72 on macOS), 2.0 = Retina/HiDPI.
// Implements gpucontext.WindowProvider.
//
// Three-tier resolution (Flutter/GLFW pattern):
//  1. platWindow — most accurate, reflects the window's actual screen.
//  2. manager (PlatScaleProvider) — available after Run() starts, before
//     the first window is shown.
//  3. platform.SystemScaleFactor() — available before Run() on supported
//     platforms (macOS: [NSScreen mainScreen].backingScaleFactor).
func (a *App) ScaleFactor() float64 {
	if a.platWindow != nil {
		return a.platWindow.ScaleFactor()
	}
	if a.manager != nil {
		if sp, ok := a.manager.(platform.PlatScaleProvider); ok {
			return sp.ScaleFactor()
		}
	}
	return platform.SystemScaleFactor()
}

// ClipboardRead reads text content from the system clipboard.
// Implements gpucontext.PlatformProvider.
func (a *App) ClipboardRead() (string, error) {
	if a.manager != nil {
		return a.manager.ClipboardRead()
	}
	return "", nil
}

// ClipboardWrite writes text content to the system clipboard.
// Implements gpucontext.PlatformProvider.
func (a *App) ClipboardWrite(text string) error {
	if a.manager != nil {
		return a.manager.ClipboardWrite(text)
	}
	return nil
}

// FileDialogOptions configures a native file open or save dialog.
//
// The application package owns this public type. The platform package uses
// its own internal representation and receives a converted copy at the
// platform boundary.
type FileDialogOptions struct {
	Title            string
	Filters          []FileTypeFilter
	Directory        bool   // pick a directory instead of a file
	Multiple         bool   // allow multi-selection (open only)
	InitialDirectory string // starting directory (optional)
	DefaultFilename  string // suggested filename for save dialog (optional)
}

// FileTypeFilter restricts the visible files in a dialog by extension.
type FileTypeFilter struct {
	Name       string   // e.g. "Images"
	Extensions []string // e.g. ["*.png", "*.jpg"] or ["png", "jpg"]
}

// platformFileDialogOptions converts the public dialog contract to the
// platform package's private boundary type. Slices are copied so a platform
// implementation cannot mutate caller-owned dialog options.
func platformFileDialogOptions(opts FileDialogOptions) platform.FileDialogOptions {
	converted := platform.FileDialogOptions{
		Title:            opts.Title,
		Directory:        opts.Directory,
		Multiple:         opts.Multiple,
		InitialDirectory: opts.InitialDirectory,
		DefaultFilename:  opts.DefaultFilename,
	}
	if len(opts.Filters) == 0 {
		return converted
	}
	converted.Filters = make([]platform.FileTypeFilter, len(opts.Filters))
	for i, filter := range opts.Filters {
		converted.Filters[i].Name = filter.Name
		converted.Filters[i].Extensions = append([]string(nil), filter.Extensions...)
	}
	return converted
}

// ShowOpenFileDialog opens a native file picker dialog on the primary window.
// Returns nil, nil if the user cancels without making a selection.
func (a *App) ShowOpenFileDialog(opts FileDialogOptions) ([]string, error) {
	if a.manager != nil {
		return a.manager.ShowOpenFileDialog(platformFileDialogOptions(opts))
	}
	return nil, nil
}

// ShowSaveFileDialog opens a native file save dialog on the primary window.
// Returns "", nil if the user cancels.
func (a *App) ShowSaveFileDialog(opts FileDialogOptions) (string, error) {
	if a.manager != nil {
		return a.manager.ShowSaveFileDialog(platformFileDialogOptions(opts))
	}
	return "", nil
}

// SetCursor changes the cursor shape shown over the primary window, as
// Window.SetCursor does for its window.
// Implements gpucontext.PlatformProvider.
func (a *App) SetCursor(cursor gpucontext.CursorShape) {
	if a.platWindow != nil {
		a.platWindow.SetCursor(int(cursor))
	}
}

// SetCursorMode sets the cursor confinement and visibility mode.
//
// Three modes are available:
//   - CursorModeNormal (0): Default — cursor is visible and moves freely.
//   - CursorModeLocked (1): Cursor is hidden and confined to the window.
//     Mouse movement is reported as relative deltas (DeltaX/DeltaY on PointerEvent).
//     Equivalent to SDL_SetRelativeMouseMode(SDL_TRUE).
//   - CursorModeConfined (2): Cursor is visible but confined to the window bounds.
//     Equivalent to SDL_SetWindowMouseGrab(SDL_TRUE).
//
// On focus loss, the cursor grab is temporarily released and re-applied on focus gain;
// CursorMode reports CursorModeNormal in between.
// On window resize while locked/confined, the clip rect is updated automatically.
//
// Platform support:
//   - Windows: Full support (ClipCursor + ShowCursor + SetCursorPos).
//   - Linux/X11: Full support (XGrabPointer + XWarpPointer + invisible cursor).
//   - Linux/Wayland: Stub (not yet implemented, requires pointer constraints protocol).
//   - macOS: Full support. Both modes detach the cursor from the mouse
//     (CGAssociateMouseAndMouseCursorPosition); Locked hides it (NSCursor),
//     Confined keeps it visible and moves it by each move's delta, clamped to
//     the content area (CGWarpMouseCursorPosition).
func (a *App) SetCursorMode(mode gpucontext.CursorMode) {
	if a.platWindow != nil {
		a.platWindow.SetCursorMode(int(mode))
	}
}

// CursorMode returns the cursor mode in force: CursorModeNormal while the
// window lacks the focus or the platform could not apply the mode requested,
// whatever SetCursorMode requested.
func (a *App) CursorMode() gpucontext.CursorMode {
	if a.platWindow != nil {
		return gpucontext.CursorMode(a.platWindow.CursorMode())
	}
	return gpucontext.CursorModeNormal
}

// SetCursorPosition moves the cursor to (x, y) in the primary window, in
// logical points from the content area's top-left: the coordinates PointerEvent
// reports. Equivalent to SDL_WarpMouseInWindow and glfwSetCursorPos.
//
// Setting the position is not the user's doing, so it produces no
// PointerEvent; the next PointerMove comes from the user moving the mouse. While the cursor mode is
// CursorModeLocked the cursor stays parked, and the point is where releasing
// the lock puts it. While CursorModeConfined the point is clamped to the
// content area.
//
// It returns ErrNotInitialized before the window exists, and
// ErrCursorPositionUnsupported where the platform cannot move the cursor.
//
// Platform support:
//   - Windows: SetCursorPos.
//   - macOS: CGWarpMouseCursorPosition.
//   - Linux/X11: XWarpPointer.
//   - Linux/Wayland: only while CursorModeLocked, through the locked
//     pointer's position hint (zwp_locked_pointer_v1.set_cursor_position_hint);
//     a compositor may ignore the hint. Wayland lets no client move the cursor
//     otherwise.
//   - Browser: unsupported.
func (a *App) SetCursorPosition(x, y float64) error {
	if a.platWindow == nil {
		return ErrNotInitialized
	}
	return a.platWindow.SetCursorPosition(x, y)
}

// DarkMode returns true if the system dark mode is active.
// Implements gpucontext.PlatformProvider.
func (a *App) DarkMode() bool {
	if a.manager != nil {
		return a.manager.DarkMode()
	}
	return false
}

// ReduceMotion returns true if the user prefers reduced animation.
// Implements gpucontext.PlatformProvider.
func (a *App) ReduceMotion() bool {
	if a.manager != nil {
		return a.manager.ReduceMotion()
	}
	return false
}

// HighContrast returns true if high contrast mode is active.
// Implements gpucontext.PlatformProvider.
func (a *App) HighContrast() bool {
	if a.manager != nil {
		return a.manager.HighContrast()
	}
	return false
}

// FontScale returns the user's font size preference multiplier.
// Implements gpucontext.PlatformProvider.
func (a *App) FontScale() float32 {
	if a.manager != nil {
		return a.manager.FontScale()
	}
	return 1.0
}

// SubpixelLayout returns the display's subpixel arrangement for LCD text rendering.
// Returns SubpixelNone when the manager is not initialized or on HiDPI displays.
// Implements gpucontext.PlatformProvider.
func (a *App) SubpixelLayout() gpucontext.SubpixelLayout {
	if a.manager != nil {
		return a.manager.SubpixelLayout()
	}
	return gpucontext.SubpixelNone
}

// FontSmoothing returns the OS text anti-aliasing mode.
// Returns FontSmoothingGrayscale when the manager is not initialized.
// Implements gpucontext.PlatformProvider.
func (a *App) FontSmoothing() gpucontext.FontSmoothing {
	if a.manager != nil {
		return a.manager.FontSmoothing()
	}
	return gpucontext.FontSmoothingGrayscale
}

// KeyLabel answers the character the current keyboard layout prints on key,
// a physical key named by its US QWERTY position, unshifted: 'a' for KeyQ on
// a French layout. It answers 0 for a key that prints none, such as Enter,
// before the layout is known, and in the browser, which cannot tell.
// OnKeyboardLayoutChanged tells when the answers change. Call it on the main
// thread.
func (a *App) KeyLabel(key gpucontext.Key) rune {
	labeler, ok := a.manager.(platform.KeyLabeler)
	if !ok {
		return 0
	}
	label := labeler.KeyLabel(key)
	if unicode.IsControl(label) {
		return 0
	}
	return label
}

// PollInputEvent returns the next pending input event, or (nil, false) if the
// queue is empty. Call inside OnUpdate for SDL-style event processing:
//
//	app.OnUpdate(func(dt float64) {
//	    for ev, ok := app.PollInputEvent(); ok; ev, ok = app.PollInputEvent() {
//	        switch e := ev.(type) {
//	        case gpucontext.KeyEvent:
//	            handleKey(e)
//	        case gpucontext.PointerEvent:
//	            handlePointer(e)
//	        }
//	    }
//	})
//
// Events are collected during platform event dispatch and buffered until
// consumed. Uncollected events are discarded at the start of the next frame.
// This coexists with callbacks (EventSource) and state polling (Input) —
// all three models see the same events from the same internal dispatch.
func (a *App) PollInputEvent() (gpucontext.InputEvent, bool) {
	if len(a.inputEvents) == 0 {
		return nil, false
	}
	ev := a.inputEvents[0]
	a.inputEvents = a.inputEvents[1:]
	return ev, true
}

// SetFrameless enables or disables frameless window mode.
// Implements gpucontext.WindowChrome.
func (a *App) SetFrameless(frameless bool) {
	if a.platWindow != nil {
		a.platWindow.SetFrameless(frameless)
	}
}

// IsFrameless returns true if the window is in frameless mode.
// Implements gpucontext.WindowChrome.
func (a *App) IsFrameless() bool {
	if a.platWindow != nil {
		return a.platWindow.IsFrameless()
	}
	return false
}

// SetHitTestCallback sets the callback for custom hit testing in frameless mode.
// Implements gpucontext.WindowChrome.
func (a *App) SetHitTestCallback(callback gpucontext.HitTestCallback) {
	a.hitTestCallback = callback
	if a.platWindow != nil {
		a.applyHitTestCallback()
	}
}

func (a *App) applyHitTestCallback() {
	cb := a.hitTestCallback
	a.platWindow.SetHitTestCallback(
		func(x, y float64) gpucontext.HitTestResult {
			if cb != nil {
				return cb(x, y)
			}
			return gpucontext.HitTestClient
		},
	)
}

// Minimize minimizes the window.
// Implements gpucontext.WindowChrome.
func (a *App) Minimize() {
	if a.platWindow != nil {
		a.platWindow.Minimize()
	}
}

// Maximize toggles between maximized and restored window state.
// Implements gpucontext.WindowChrome.
func (a *App) Maximize() {
	if a.platWindow != nil {
		a.platWindow.Maximize()
	}
}

// IsMaximized returns true if the window is maximized.
// Implements gpucontext.WindowChrome.
func (a *App) IsMaximized() bool {
	if a.platWindow != nil {
		return a.platWindow.IsMaximized()
	}
	return false
}

// SetFullscreen enters or exits fullscreen mode.
// On Windows: borderless fullscreen (Chromium/GLFW pattern).
// On macOS: native toggleFullScreen with animation.
// On X11: _NET_WM_STATE_FULLSCREEN via EWMH.
// On Wayland: xdg_toplevel.set_fullscreen / unset_fullscreen.
// Implements gpucontext.WindowChrome.
func (a *App) SetFullscreen(fullscreen bool) {
	if a.platWindow != nil {
		a.platWindow.SetFullscreen(fullscreen)
	}
}

// IsFullscreen returns true if the window is currently in fullscreen mode.
// Implements gpucontext.WindowChrome.
func (a *App) IsFullscreen() bool {
	if a.platWindow != nil {
		return a.platWindow.IsFullscreen()
	}
	return false
}

// MonitorSize returns the size in device pixels of the monitor the window is
// on, the size fullscreen would cover. ok is false before the window exists or
// when the platform cannot tell (Wayland, before the compositor tells).
func (a *App) MonitorSize() (width, height int, ok bool) {
	if a.platWindow == nil {
		return 0, 0, false
	}
	metrics, ok := a.platWindow.MonitorMetrics()
	return metrics.Width, metrics.Height, ok
}

// ToggleFullscreen toggles between fullscreen and windowed mode.
// Convenience method equivalent to SetFullscreen(!IsFullscreen()).
func (a *App) ToggleFullscreen() {
	a.SetFullscreen(!a.IsFullscreen())
}

// Close requests the window to close.
// Implements gpucontext.WindowChrome.
func (a *App) Close() {
	if a.platWindow != nil {
		a.platWindow.Close()
	}
}

// SetMenu replaces the native application menu with the provided menu.
// On macOS this modifies the menu bar; on other platforms it's a no-op.
func (a *App) SetMenu(menu *Menu) {
	a.menu = menu
	a.updateNativeMenu()
}

// SetCustomMenu adds or updates an additional menu in the main menu bar.
// If the menu is initially empty, it will not be displayed until items are added.
// Insertion order is preserved for display in the native menu bar.
func (a *App) SetCustomMenu(name string, menu *Menu) {
	for i, entry := range a.customMenus {
		if entry.name == name {
			a.customMenus[i].menu = menu
			a.updateNativeMenu()
			return
		}
	}
	a.customMenus = append(a.customMenus, customMenuEntry{name: name, menu: menu})
	a.updateNativeMenu()
}

func (a *App) updateNativeMenu() {
	if a.manager == nil {
		return
	}
	mgr, ok := a.manager.(platform.PlatMenuManager)
	if !ok {
		return
	}

	var allItems []platform.MenuItem

	// Add items from the main menu
	if a.menu != nil {
		allItems = append(allItems, a.convertMenuToPlatformItems(a.menu.Items)...)
	}

	// Add items from custom menus
	for _, entry := range a.customMenus {
		// Each custom menu at the top level should be its own menu item with a submenu
		// in the native menu bar, unless it's intended to be merged (but the PR description
		// implies they appear "next to File").
		// To make it appear "next to File", it must be a MenuItem with a Submenu at the top level of NSMenu.
		allItems = append(allItems, platform.MenuItem{
			Title:   entry.menu.Title,
			Submenu: a.convertMenuToPlatformItems(entry.menu.Items),
		})
	}

	mgr.SetApplicationMenu(allItems)
}

func (a *App) convertMenuToPlatformItems(items []MenuItem) []platform.MenuItem {
	res := make([]platform.MenuItem, len(items))
	for i, it := range items {
		res[i] = platform.MenuItem{
			Title:     it.Title,
			Action:    it.Action,
			Disabled:  it.Disabled,
			Separator: it.Separator,
			Role:      platform.MenuRole(it.Role),
		}
		if it.Submenu != nil {
			res[i].Submenu = a.convertMenuToPlatformItems(it.Submenu.Items)
		}
	}
	return res
}

// GetSystemMenu returns a handle to a standard system menu (e.g., the Apple menu).
// On macOS this allows adding custom items to the native menu.
// On other platforms it returns nil.
func (a *App) GetSystemMenu(menu SystemMenu) *SystemMenuHandle {
	if a.manager == nil {
		if a.pendingSystemMenuItems == nil {
			a.pendingSystemMenuItems = make(map[SystemMenu][]MenuItem)
		}
		return &SystemMenuHandle{
			app:  a,
			menu: platform.SystemMenu(menu),
		}
	}
	if mgr, ok := a.manager.(platform.PlatMenuManager); ok {
		return &SystemMenuHandle{
			manager: mgr,
			menu:    platform.SystemMenu(menu),
		}
	}
	return nil
}

// Compile-time interface checks.
var _ gpucontext.WindowProvider = (*App)(nil)
var _ gpucontext.PlatformProvider = (*App)(nil)
var _ gpucontext.WindowChrome = (*App)(nil)

// Config returns the application configuration.
func (a *App) Config() Config {
	return a.config
}

// updateMouseStateFromPointer updates input.MouseState from a pointer event.
// This enables Ebiten-style polling for mouse state.
func (a *App) updateMouseStateFromPointer(ev gpucontext.PointerEvent) {
	if a.inputState == nil {
		return
	}

	// Update mouse position on any pointer event
	a.inputState.Mouse().SetPosition(float32(ev.X), float32(ev.Y))

	// Update button state on press/release (mouse only)
	if ev.PointerType != gpucontext.PointerTypeMouse {
		return
	}

	button := gpucontextButtonToInputButton(ev.Button)
	if button >= input.MouseButtonCount {
		return
	}

	switch ev.Type {
	case gpucontext.PointerDown:
		a.inputState.Mouse().SetButton(button, true)
	case gpucontext.PointerUp:
		a.inputState.Mouse().SetButton(button, false)
	}
}

// dispatchLifecycleEvent handles the events of a platform whose windows'
// surfaces come and go, and of the application's trips to the background: it
// makes and releases the window's surface, moves the lifecycle and calls the
// callbacks registered for them.
func (a *App) dispatchLifecycleEvent(event *platform.Event) {
	switch event.Type {
	case platform.EventSurfaceCreated:
		a.initWindowSurfaceFromEvent(event.WindowID)
	case platform.EventSurfaceDestroyed:
		a.destroyWindowSurfaceFromEvent(event.WindowID)
	case platform.EventSuspended:
		if a.lifecycle != AppRunning {
			return
		}
		a.lifecycle = AppSuspending
		if a.onSuspended != nil {
			a.onSuspended()
		}
		a.lifecycle = AppSuspended
	case platform.EventResumed:
		if a.lifecycle != AppSuspended {
			return
		}
		a.lifecycle = AppResuming
		if a.onResumed != nil {
			a.onResumed()
		}
		a.lifecycle = AppRunning
		a.RequestRedraw()
	case platform.EventMemoryWarning:
		if a.onMemoryWarning != nil {
			a.onMemoryWarning()
		}
	}
}

// initWindowSurface makes target's surface on its window, in the format the
// renderer's first surface took from what it offered, and configures it when
// the window reports a size, on the render thread: GPU operations are bound
// to it.
func (a *App) initWindowSurface(target *RenderTarget) error {
	var err error
	a.renderLoop.RunOnRenderThreadVoid(func() {
		if err = a.renderer.createSurface(target); err != nil {
			return
		}
		if err = a.renderer.takeSurfaceFormat(target); err != nil {
			target.destroy()
			return
		}
		if configureErr := a.renderer.configureSurface(target); configureErr != nil {
			slog.Warn("gogpu: failed to configure a window's surface", "err", configureErr)
		}
	})
	return err
}

// initWindowSurfaceFromEvent makes the surface of the window an
// EventSurfaceCreated names, which has none, calls OnSurfaceAvailable and
// requests a frame. A surface that cannot be made is logged: the window draws
// nothing until the next EventSurfaceCreated.
func (a *App) initWindowSurfaceFromEvent(id platform.WindowID) {
	w := a.windowManager.getByPlatformID(id)
	if w == nil || w.surface == nil || w.surface.surface != nil {
		return
	}
	if err := a.initWindowSurface(w.surface); err != nil {
		slog.Warn("gogpu: failed to make a window's surface on its new native window", "err", err)
		return
	}
	if a.onSurfaceAvailable != nil {
		a.onSurfaceAvailable()
	}
	a.RequestRedraw()
}

// destroyWindowSurfaceFromEvent releases the surface of the window an
// EventSurfaceDestroyed names, once the device has finished its work, calls
// OnSurfaceDestroyed, and acknowledges the release to the platform, which
// waits for it, whether the window had a surface or not. While a HostLoop
// frame draws on that surface, between its BeginFrame and EndFrame, it does
// none of this, and leaves it to EndFrame: the frame's work, which the host
// may submit after this pump, keeps a surface to draw on.
func (a *App) destroyWindowSurfaceFromEvent(id platform.WindowID) {
	if w := a.windowManager.getByPlatformID(id); w != nil && w.surface != nil && w.surface.surface != nil {
		inFrame := false
		a.renderLoop.RunOnRenderThreadVoid(func() {
			if inFrame = a.renderer.currentSurface == w.surface; inFrame {
				return
			}
			a.renderer.WaitForGPU()
			w.surface.destroy()
		})
		if inFrame {
			a.pendingSurfaceReleaseWindow = id
			return
		}
		if a.onSurfaceDestroyed != nil {
			a.onSurfaceDestroyed()
		}
	}
	if acknowledger, ok := a.manager.(platform.SurfaceAcknowledger); ok {
		acknowledger.AcknowledgeSurfaceDestroyed(id)
	}
}

// gpucontextKeyToInputKey converts gpucontext.Key to input.Key.
// Returns input.KeyUnknown if no mapping exists.
//
//nolint:cyclop,gocyclo,funlen,maintidx // key mapping tables are inherently large
func gpucontextKeyToInputKey(key gpucontext.Key) input.Key {
	switch key {
	// Letters
	case gpucontext.KeyA:
		return input.KeyA
	case gpucontext.KeyB:
		return input.KeyB
	case gpucontext.KeyC:
		return input.KeyC
	case gpucontext.KeyD:
		return input.KeyD
	case gpucontext.KeyE:
		return input.KeyE
	case gpucontext.KeyF:
		return input.KeyF
	case gpucontext.KeyG:
		return input.KeyG
	case gpucontext.KeyH:
		return input.KeyH
	case gpucontext.KeyI:
		return input.KeyI
	case gpucontext.KeyJ:
		return input.KeyJ
	case gpucontext.KeyK:
		return input.KeyK
	case gpucontext.KeyL:
		return input.KeyL
	case gpucontext.KeyM:
		return input.KeyM
	case gpucontext.KeyN:
		return input.KeyN
	case gpucontext.KeyO:
		return input.KeyO
	case gpucontext.KeyP:
		return input.KeyP
	case gpucontext.KeyQ:
		return input.KeyQ
	case gpucontext.KeyR:
		return input.KeyR
	case gpucontext.KeyS:
		return input.KeyS
	case gpucontext.KeyT:
		return input.KeyT
	case gpucontext.KeyU:
		return input.KeyU
	case gpucontext.KeyV:
		return input.KeyV
	case gpucontext.KeyW:
		return input.KeyW
	case gpucontext.KeyX:
		return input.KeyX
	case gpucontext.KeyY:
		return input.KeyY
	case gpucontext.KeyZ:
		return input.KeyZ

	// Numbers
	case gpucontext.Key0:
		return input.Key0
	case gpucontext.Key1:
		return input.Key1
	case gpucontext.Key2:
		return input.Key2
	case gpucontext.Key3:
		return input.Key3
	case gpucontext.Key4:
		return input.Key4
	case gpucontext.Key5:
		return input.Key5
	case gpucontext.Key6:
		return input.Key6
	case gpucontext.Key7:
		return input.Key7
	case gpucontext.Key8:
		return input.Key8
	case gpucontext.Key9:
		return input.Key9

	// Function keys
	case gpucontext.KeyF1:
		return input.KeyF1
	case gpucontext.KeyF2:
		return input.KeyF2
	case gpucontext.KeyF3:
		return input.KeyF3
	case gpucontext.KeyF4:
		return input.KeyF4
	case gpucontext.KeyF5:
		return input.KeyF5
	case gpucontext.KeyF6:
		return input.KeyF6
	case gpucontext.KeyF7:
		return input.KeyF7
	case gpucontext.KeyF8:
		return input.KeyF8
	case gpucontext.KeyF9:
		return input.KeyF9
	case gpucontext.KeyF10:
		return input.KeyF10
	case gpucontext.KeyF11:
		return input.KeyF11
	case gpucontext.KeyF12:
		return input.KeyF12

	// Navigation
	case gpucontext.KeyEscape:
		return input.KeyEscape
	case gpucontext.KeyTab:
		return input.KeyTab
	case gpucontext.KeyBackspace:
		return input.KeyBackspace
	case gpucontext.KeyEnter:
		return input.KeyEnter
	case gpucontext.KeySpace:
		return input.KeySpace
	case gpucontext.KeyInsert:
		return input.KeyInsert
	case gpucontext.KeyDelete:
		return input.KeyDelete
	case gpucontext.KeyHome:
		return input.KeyHome
	case gpucontext.KeyEnd:
		return input.KeyEnd
	case gpucontext.KeyPageUp:
		return input.KeyPageUp
	case gpucontext.KeyPageDown:
		return input.KeyPageDown
	case gpucontext.KeyLeft:
		return input.KeyLeft
	case gpucontext.KeyRight:
		return input.KeyRight
	case gpucontext.KeyUp:
		return input.KeyUp
	case gpucontext.KeyDown:
		return input.KeyDown

	// Modifiers
	case gpucontext.KeyLeftShift:
		return input.KeyShiftLeft
	case gpucontext.KeyRightShift:
		return input.KeyShiftRight
	case gpucontext.KeyLeftControl:
		return input.KeyControlLeft
	case gpucontext.KeyRightControl:
		return input.KeyControlRight
	case gpucontext.KeyLeftAlt:
		return input.KeyAltLeft
	case gpucontext.KeyRightAlt:
		return input.KeyAltRight
	case gpucontext.KeyLeftSuper:
		return input.KeySuperLeft
	case gpucontext.KeyRightSuper:
		return input.KeySuperRight

	// Punctuation
	case gpucontext.KeyMinus:
		return input.KeyMinus
	case gpucontext.KeyEqual:
		return input.KeyEqual
	case gpucontext.KeyLeftBracket:
		return input.KeyLeftBracket
	case gpucontext.KeyRightBracket:
		return input.KeyRightBracket
	case gpucontext.KeyBackslash:
		return input.KeyBackslash
	case gpucontext.KeySemicolon:
		return input.KeySemicolon
	case gpucontext.KeyApostrophe:
		return input.KeyApostrophe
	case gpucontext.KeyGrave:
		return input.KeyGrave
	case gpucontext.KeyComma:
		return input.KeyComma
	case gpucontext.KeyPeriod:
		return input.KeyPeriod
	case gpucontext.KeySlash:
		return input.KeySlash

	// Numpad
	case gpucontext.KeyNumpad0:
		return input.KeyNumpad0
	case gpucontext.KeyNumpad1:
		return input.KeyNumpad1
	case gpucontext.KeyNumpad2:
		return input.KeyNumpad2
	case gpucontext.KeyNumpad3:
		return input.KeyNumpad3
	case gpucontext.KeyNumpad4:
		return input.KeyNumpad4
	case gpucontext.KeyNumpad5:
		return input.KeyNumpad5
	case gpucontext.KeyNumpad6:
		return input.KeyNumpad6
	case gpucontext.KeyNumpad7:
		return input.KeyNumpad7
	case gpucontext.KeyNumpad8:
		return input.KeyNumpad8
	case gpucontext.KeyNumpad9:
		return input.KeyNumpad9
	case gpucontext.KeyNumpadDecimal:
		return input.KeyNumpadDecimal
	case gpucontext.KeyNumpadDivide:
		return input.KeyNumpadDivide
	case gpucontext.KeyNumpadMultiply:
		return input.KeyNumpadMultiply
	case gpucontext.KeyNumpadSubtract:
		return input.KeyNumpadSubtract
	case gpucontext.KeyNumpadAdd:
		return input.KeyNumpadAdd
	case gpucontext.KeyNumpadEnter:
		return input.KeyNumpadEnter

	// Lock keys
	case gpucontext.KeyCapsLock:
		return input.KeyCapsLock
	case gpucontext.KeyScrollLock:
		return input.KeyScrollLock
	case gpucontext.KeyNumLock:
		return input.KeyNumLock
	case gpucontext.KeyPause:
		return input.KeyPause
	case gpucontext.KeyCancel:
		return input.KeyCancel

	default:
		return input.KeyUnknown
	}
}

// gpucontextButtonToInputButton converts gpucontext.Button to input.MouseButton.
func gpucontextButtonToInputButton(button gpucontext.Button) input.MouseButton {
	switch button {
	case gpucontext.ButtonLeft:
		return input.MouseButtonLeft
	case gpucontext.ButtonRight:
		return input.MouseButtonRight
	case gpucontext.ButtonMiddle:
		return input.MouseButtonMiddle
	case gpucontext.ButtonX1:
		return input.MouseButton4
	case gpucontext.ButtonX2:
		return input.MouseButton5
	default:
		return input.MouseButtonLeft
	}
}

// asciiCharacters holds every ASCII character in order, so asciiText can
// answer each one as a substring that shares its memory.
const asciiCharacters = "\x00\x01\x02\x03\x04\x05\x06\x07\x08\t\n\x0b\x0c\r\x0e\x0f" +
	"\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f" +
	" !\"#$%&'()*+,-./0123456789:;<=>?" +
	"@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_" +
	"`abcdefghijklmnopqrstuvwxyz{|}~\x7f"

// asciiText answers the one-character string of an ASCII rune without
// allocating, and "" for any other rune, whose string must be made.
func asciiText(char rune) string {
	if char < 0 || char >= 0x80 {
		return ""
	}
	return asciiCharacters[char : char+1]
}
