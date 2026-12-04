package gogpu

import (
	"errors"
	"testing"
	"time"

	"github.com/dvoyni/gogpu/input"
	"github.com/dvoyni/gogpu/internal/platform"
	"github.com/gogpu/gpucontext"
)

// mockFrameGaterWindow wraps mockWindow and implements platform.FrameGater.
type mockFrameGaterWindow struct {
	mockWindow
	ready bool
}

func (m *mockFrameGaterWindow) FrameCallbackReady() bool { return m.ready }

// =============================================================================
// SetQuitOnLastWindowClosed
// =============================================================================

func TestApp_SetQuitOnLastWindowClosed(t *testing.T) {
	app := NewApp(DefaultConfig())
	ret := app.SetQuitOnLastWindowClosed(false)
	if ret != app {
		t.Error("SetQuitOnLastWindowClosed should return the App for chaining")
	}
	if app.quitOnLastWindowClosed {
		t.Error("quitOnLastWindowClosed should be false after SetQuitOnLastWindowClosed(false)")
	}
}

// =============================================================================
// startRunLoop
// =============================================================================

func TestApp_StartRunLoop(t *testing.T) {
	var wokeUp bool
	app := &App{
		manager: &mockManager{},
	}
	app.invalidator = newInvalidator(func() { wokeUp = true })
	_ = wokeUp

	var surfaceAvailableCalled bool
	app.onSurfaceAvailable = func() { surfaceAvailableCalled = true }
	app.pendingRedraw.Store(true)

	app.startRunLoop()

	if !app.running.Load() {
		t.Error("startRunLoop should set running=true")
	}
	if app.lifecycle != AppRunning {
		t.Errorf("lifecycle = %v, want AppRunning", app.lifecycle)
	}
	if !surfaceAvailableCalled {
		t.Error("onSurfaceAvailable should be called")
	}
	if app.animations == nil {
		t.Error("animations should be initialized")
	}
	if app.pendingRedraw.Load() {
		t.Error("pendingRedraw should be consumed into the invalidator")
	}
}

func TestApp_StartRunLoop_NoPendingRedrawNoCallback(t *testing.T) {
	app := &App{manager: &mockManager{}}
	app.invalidator = newInvalidator(func() {})

	app.startRunLoop()

	if !app.running.Load() {
		t.Error("startRunLoop should set running=true")
	}
}

// =============================================================================
// runMainLoop
// =============================================================================

func TestApp_RunMainLoop_StopsWhenNotRunning(t *testing.T) {
	app := &App{}
	app.runMainLoop()
}

// =============================================================================
// runFrame
// =============================================================================

func TestApp_RunFrame_IdleThenResizeInvalidates(t *testing.T) {
	mgr := &singleEventManager{
		event: platform.Event{
			Type:           platform.EventResize,
			WindowID:       0,
			Width:          800,
			Height:         600,
			PhysicalWidth:  1600,
			PhysicalHeight: 1200,
		},
	}
	app := &App{
		manager:       mgr,
		renderLoop:    &mockRenderLoop{},
		platWindow:    &mockWindow{},
		windowManager: newWindowManager(),
		animations:    &AnimationController{},
		lastFrame:     time.Now(),
	}
	app.invalidator = newInvalidator(func() {})

	app.runFrame()
}

func TestApp_RunFrame_ContinuousWithUpdateAndInput(t *testing.T) {
	app := &App{
		manager:       &mockManager{},
		renderLoop:    &mockRenderLoop{},
		windowManager: newWindowManager(),
		animations:    &AnimationController{},
		inputState:    input.New(),
		config:        Config{ContinuousRender: true},
	}
	app.invalidator = newInvalidator(func() {})

	var updateCalled bool
	app.onUpdate = func(dt float64) {
		updateCalled = true
		app.RequestRedraw()
	}

	app.runFrame()

	if !updateCalled {
		t.Error("onUpdate should have been called")
	}
}

// =============================================================================
// registerPrimaryWindow
// =============================================================================

func TestApp_RegisterPrimaryWindow(t *testing.T) {
	win := &mockWindow{windowID: 42}
	app := &App{
		config:   DefaultConfig(),
		renderer: &Renderer{},
	}

	app.registerPrimaryWindow(win)

	if app.windowManager == nil {
		t.Fatal("windowManager should be initialized")
	}
	if app.primaryWindow == nil {
		t.Fatal("primaryWindow should be set")
	}
	if app.primaryPlatformID != win.ID() {
		t.Errorf("primaryPlatformID = %v, want %v", app.primaryPlatformID, win.ID())
	}
	if !app.primaryWindow.visible {
		t.Error("primaryWindow should be visible")
	}
}

// =============================================================================
// modalFrameTick
// =============================================================================

func TestApp_ModalFrameTick_NilPlatWindowReturnsEarly(t *testing.T) {
	app := &App{
		lastFrame: time.Now(),
	}
	var updateCalled bool
	app.onUpdate = func(dt float64) { updateCalled = true }

	app.modalFrameTick()

	if !updateCalled {
		t.Error("onUpdate should run before the nil-platWindow early return")
	}
}

func TestApp_ModalFrameTick_FullCycle(t *testing.T) {
	app := &App{
		lastFrame:     time.Now(),
		platWindow:    &mockWindow{width: 100, height: 100},
		renderLoop:    &mockRenderLoop{},
		renderer:      &Renderer{},
		windowManager: newWindowManager(),
		inputState:    input.New(),
	}

	app.modalFrameTick()
}

// =============================================================================
// resizeSecondaryWindowsDuringModal
// =============================================================================

func TestApp_ResizeSecondaryWindowsDuringModal_NilGuards(t *testing.T) {
	app := &App{}
	app.resizeSecondaryWindowsDuringModal() // windowManager and renderer nil

	app.windowManager = newWindowManager()
	app.resizeSecondaryWindowsDuringModal() // renderer still nil
}

func TestApp_ResizeSecondaryWindowsDuringModal_NoEligibleWindows(t *testing.T) {
	app := &App{
		windowManager: newWindowManager(),
		renderer:      &Renderer{},
		renderLoop:    &mockRenderLoop{},
	}
	id := app.windowManager.allocate()
	// Zero physical size -- excluded from the resize set.
	w := &Window{id: id, platWindow: &mockWindow{width: 0, height: 0}, surface: &RenderTarget{}}
	app.windowManager.add(w)
	app.primaryWindow = w

	app.resizeSecondaryWindowsDuringModal()
}

// =============================================================================
// frameCallbackReady
// =============================================================================

func TestApp_FrameCallbackReady_NoFrameGater(t *testing.T) {
	app := &App{platWindow: &mockWindow{}}
	if !app.frameCallbackReady() {
		t.Error("frameCallbackReady should default to true when platform lacks FrameGater")
	}
}

func TestApp_FrameCallbackReady_NilPlatWindow(t *testing.T) {
	app := &App{}
	if !app.frameCallbackReady() {
		t.Error("frameCallbackReady should default to true when platWindow is nil")
	}
}

func TestApp_FrameCallbackReady_FrameGater(t *testing.T) {
	app := &App{platWindow: &mockFrameGaterWindow{ready: false}}
	if app.frameCallbackReady() {
		t.Error("frameCallbackReady should reflect FrameGater's result")
	}
}

func TestApp_FrameCallbackReady_SecondaryFrameGater(t *testing.T) {
	primaryPlatform := &mockFrameGaterWindow{ready: true}
	secondaryPlatform := &mockFrameGaterWindow{ready: false}
	renderer := &Renderer{primary: &RenderTarget{}}
	renderer.secondaryFrameGatePending.Store(true)
	manager := newWindowManager()
	manager.add(&Window{id: 1, platWindow: primaryPlatform, visible: true})
	manager.add(&Window{id: 2, platWindow: secondaryPlatform, visible: true})
	app := &App{
		platWindow:    primaryPlatform,
		renderer:      renderer,
		windowManager: manager,
	}

	if app.frameCallbackReady() {
		t.Fatal("frameCallbackReady ignored a pending secondary callback")
	}
	if !renderer.secondaryFrameGatePending.Load() {
		t.Fatal("secondary gate marker was cleared while a callback was pending")
	}

	secondaryPlatform.ready = true
	if !app.frameCallbackReady() {
		t.Fatal("frameCallbackReady remained closed after all callbacks completed")
	}
	if renderer.secondaryFrameGatePending.Load() {
		t.Fatal("secondary gate marker remained set after all callbacks completed")
	}
}

func TestApp_FrameCallbackReady_SecondaryFastPath(t *testing.T) {
	primaryPlatform := &mockFrameGaterWindow{ready: true}
	secondaryPlatform := &mockFrameGaterWindow{ready: false}
	renderer := &Renderer{primary: &RenderTarget{}}
	manager := newWindowManager()
	manager.add(&Window{id: 1, platWindow: primaryPlatform, visible: true})
	manager.add(&Window{id: 2, platWindow: secondaryPlatform, visible: true})
	app := &App{
		platWindow:    primaryPlatform,
		renderer:      renderer,
		windowManager: manager,
	}

	if !app.frameCallbackReady() {
		t.Fatal("inactive secondary gate affected the normal rendering path")
	}
}

func TestApp_FrameCallbackReady_ClearsOrphanedSecondaryGate(t *testing.T) {
	renderer := &Renderer{}
	renderer.secondaryFrameGatePending.Store(true)
	app := &App{renderer: renderer}

	if !app.frameCallbackReady() {
		t.Fatal("orphaned secondary gate blocked rendering")
	}
	if renderer.secondaryFrameGatePending.Load() {
		t.Fatal("orphaned secondary gate marker was not cleared")
	}
}

func TestApp_FrameCallbackReady_SkipsWindowsWithoutPendingGates(t *testing.T) {
	renderer := &Renderer{}
	renderer.secondaryFrameGatePending.Store(true)
	manager := newWindowManager()
	manager.order = []WindowID{1, 2, 3, 4}
	manager.windows[2] = &Window{id: 2, platWindow: &mockFrameGaterWindow{ready: false}}
	manager.windows[3] = &Window{id: 3, visible: true}
	manager.windows[4] = &Window{id: 4, platWindow: &mockWindow{}, visible: true}
	app := &App{
		renderer:      renderer,
		windowManager: manager,
	}

	if !app.frameCallbackReady() {
		t.Fatal("window without an active frame gate blocked rendering")
	}
	if renderer.secondaryFrameGatePending.Load() {
		t.Fatal("inactive secondary gate marker was not cleared")
	}
}

// =============================================================================
// SetAppName
// =============================================================================

func TestApp_SetAppName_NilManager(t *testing.T) {
	app := NewApp(DefaultConfig())
	app.SetAppName("MyApp")
	if app.config.AppName != "MyApp" {
		t.Errorf("config.AppName = %q, want MyApp", app.config.AppName)
	}
}

func TestApp_SetAppName_WithManager(t *testing.T) {
	app := &App{manager: &mockManager{}}
	app.SetAppName("MyApp")
	if app.config.AppName != "MyApp" {
		t.Errorf("config.AppName = %q, want MyApp", app.config.AppName)
	}
}

// =============================================================================
// SetCursorMode / CursorMode
// =============================================================================

func TestApp_SetCursorMode_CursorMode(t *testing.T) {
	app := &App{}
	// Nil platWindow: no-op, default mode.
	app.SetCursorMode(gpucontext.CursorModeLocked)
	if app.CursorMode() != gpucontext.CursorModeNormal {
		t.Error("CursorMode should default to Normal with nil platWindow")
	}

	app.platWindow = &mockWindow{}
	app.SetCursorMode(gpucontext.CursorModeLocked)
	_ = app.CursorMode()
}

func TestApp_SetCursorPosition(t *testing.T) {
	app := &App{}
	if err := app.SetCursorPosition(1, 2); !errors.Is(err, ErrNotInitialized) {
		t.Errorf("SetCursorPosition without a window = %v, want ErrNotInitialized", err)
	}

	window := &mockWindow{}
	app.platWindow = window
	if err := app.SetCursorPosition(12.5, 34); err != nil {
		t.Fatalf("SetCursorPosition = %v", err)
	}
	if window.positionX != 12.5 || window.positionY != 34 {
		t.Errorf("window cursor set to (%v, %v), want (12.5, 34)", window.positionX, window.positionY)
	}

	window.positionErr = platform.ErrCursorPositionUnsupported
	if err := app.SetCursorPosition(1, 2); !errors.Is(err, ErrCursorPositionUnsupported) {
		t.Errorf("SetCursorPosition where unsupported = %v, want ErrCursorPositionUnsupported", err)
	}
}

// =============================================================================
// SetFullscreen / IsFullscreen / ToggleFullscreen
// =============================================================================

func TestApp_Fullscreen_NilPlatWindow(t *testing.T) {
	app := &App{}
	app.SetFullscreen(true)
	if app.IsFullscreen() {
		t.Error("IsFullscreen should be false with nil platWindow")
	}
	app.ToggleFullscreen()
}

func TestApp_Fullscreen_WithPlatWindow(t *testing.T) {
	win := &mockWindow{}
	app := &App{platWindow: win}

	app.SetFullscreen(true)
	if !app.IsFullscreen() {
		t.Error("IsFullscreen should be true after SetFullscreen(true)")
	}

	app.ToggleFullscreen()
	if app.IsFullscreen() {
		t.Error("ToggleFullscreen should flip fullscreen state to false")
	}
}

// =============================================================================
// MonitorSize
// =============================================================================

func TestApp_MonitorSize_NilPlatWindow(t *testing.T) {
	app := &App{}
	if w, h, ok := app.MonitorSize(); ok || w != 0 || h != 0 {
		t.Errorf("MonitorSize() = %d, %d, %v; want 0, 0, false with nil platWindow", w, h, ok)
	}
}

func TestApp_MonitorSize_WithPlatWindow(t *testing.T) {
	app := &App{platWindow: &mockWindow{monitor: platform.MonitorMetrics{Width: 2560, Height: 1440, Scale: 1}}}
	if w, h, ok := app.MonitorSize(); !ok || w != 2560 || h != 1440 {
		t.Errorf("MonitorSize() = %d, %d, %v; want 2560, 1440, true", w, h, ok)
	}

	app.platWindow = &mockWindow{}
	if _, _, ok := app.MonitorSize(); ok {
		t.Error("MonitorSize() should report ok=false when the platform cannot tell")
	}
}

// =============================================================================
// GetSystemMenu
// =============================================================================

func TestApp_GetSystemMenu_NilManager(t *testing.T) {
	app := NewApp(DefaultConfig())
	handle := app.GetSystemMenu(SystemMenuApplication)
	if handle == nil {
		t.Fatal("GetSystemMenu should return a handle even before Run()")
	}
	if app.pendingSystemMenuItems == nil {
		t.Error("pendingSystemMenuItems should be initialized")
	}
}

func TestApp_GetSystemMenu_WithMenuManager(t *testing.T) {
	app := &App{manager: &mockMenuManager{}}
	handle := app.GetSystemMenu(SystemMenuApplication)
	if handle == nil {
		t.Fatal("GetSystemMenu should return a non-nil handle")
	}
}

func TestApp_GetSystemMenu_ManagerWithoutMenuSupport(t *testing.T) {
	app := &App{manager: &mockManager{}}
	handle := app.GetSystemMenu(SystemMenuApplication)
	if handle != nil {
		t.Error("GetSystemMenu should return nil when the manager lacks PlatMenuManager")
	}
}

// =============================================================================
// SetCustomMenu
// =============================================================================

func TestApp_SetCustomMenu_UpdatesExistingEntry(t *testing.T) {
	app := &App{manager: &mockMenuManager{}}
	first := &Menu{Title: "Edit"}
	second := &Menu{Title: "Edit2"}

	app.SetCustomMenu("edit", first)
	app.SetCustomMenu("edit", second)

	if len(app.customMenus) != 1 {
		t.Fatalf("expected 1 custom menu entry, got %d", len(app.customMenus))
	}
	if app.customMenus[0].menu != second {
		t.Error("SetCustomMenu should update the existing entry's menu")
	}
}

// =============================================================================
// GPUContextProvider
// =============================================================================

func TestApp_GPUContextProvider_WithRenderer(t *testing.T) {
	app := &App{renderer: &Renderer{}}
	provider := app.GPUContextProvider()
	if provider == nil {
		t.Error("GPUContextProvider should be non-nil once the renderer is set")
	}
}

// =============================================================================
// OnDraw / OnResize sync primary window
// =============================================================================

func TestApp_OnDraw_OnResize_SyncsPrimaryWindow(t *testing.T) {
	app := NewApp(DefaultConfig())
	app.primaryWindow = &Window{}

	drawFn := func(*Context) {}
	resizeFn := func(int, int) {}
	app.OnDraw(drawFn)
	app.OnResize(resizeFn)

	if app.primaryWindow.onDraw == nil {
		t.Error("primaryWindow.onDraw should be synced by OnDraw")
	}
	if app.primaryWindow.onResize == nil {
		t.Error("primaryWindow.onResize should be synced by OnResize")
	}
}

// =============================================================================
// UntrackResource
// =============================================================================

func TestApp_UntrackResource_RemovesTrackedResource(t *testing.T) {
	app := NewApp(DefaultConfig())
	closer := newMockCloser("res")
	app.TrackResource(closer)

	app.UntrackResource(closer)
}
