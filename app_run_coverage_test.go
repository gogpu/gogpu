package gogpu

import (
	"testing"
	"time"

	"github.com/gogpu/gogpu/input"
	"github.com/gogpu/gogpu/internal/platform"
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
	if app.animations.IsAnimating() {
		t.Error("no animation should be active without StartAnimation")
	}
	if app.pendingRedraw.Load() {
		t.Error("pendingRedraw should be consumed into the invalidator")
	}
}

// TestApp_StartAnimationBeforeRun verifies #621: StartAnimation is safe on a
// fresh App and the token stays active across startRunLoop.
func TestApp_StartAnimationBeforeRun(t *testing.T) {
	app := NewApp(DefaultConfig())
	app.manager = &mockManager{}

	token := app.StartAnimation()
	if !app.animations.IsAnimating() {
		t.Fatal("expected IsAnimating=true after StartAnimation before Run")
	}
	if !app.pendingRedraw.Load() {
		t.Error("expected StartAnimation to request a redraw before Run")
	}

	app.startRunLoop()
	if !app.animations.IsAnimating() {
		t.Error("expected the pre-Run animation token to survive startRunLoop")
	}

	token.Stop()
	if app.animations.IsAnimating() {
		t.Error("expected IsAnimating=false after Stop")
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

	app.registerPrimaryWindow(win, false)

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

// =============================================================================
// SetRawMouseMotion / RawMouseMotion / RawMouseMotionSupported
// =============================================================================

// mockRawMotionWindow is a window that supports raw mouse motion.
type mockRawMotionWindow struct {
	mockWindow
	raw       bool
	supported bool
	calls     int
}

func (m *mockRawMotionWindow) SetRawMouseMotion(enabled bool) { m.raw = enabled; m.calls++ }
func (m *mockRawMotionWindow) RawMouseMotion() bool           { return m.raw }
func (m *mockRawMotionWindow) RawMouseMotionSupported() bool  { return m.supported }

func TestApp_RawMouseMotion_DefaultsOff(t *testing.T) {
	app := &App{platWindow: &mockRawMotionWindow{supported: true}}
	if app.RawMouseMotion() {
		t.Error("RawMouseMotion should default to false")
	}
}

func TestApp_RawMouseMotion_ForwardsToWindow(t *testing.T) {
	win := &mockRawMotionWindow{supported: true}
	app := &App{platWindow: win}

	if !app.RawMouseMotionSupported() {
		t.Error("RawMouseMotionSupported should ask the window")
	}
	app.SetRawMouseMotion(true)
	if !win.raw || !app.RawMouseMotion() {
		t.Errorf("SetRawMouseMotion(true): window raw = %v, app raw = %v", win.raw, app.RawMouseMotion())
	}
	app.SetRawMouseMotion(false)
	if win.raw || app.RawMouseMotion() {
		t.Errorf("SetRawMouseMotion(false): window raw = %v, app raw = %v", win.raw, app.RawMouseMotion())
	}
}

func TestApp_RawMouseMotion_UnsupportedWindow(t *testing.T) {
	app := &App{}
	if app.RawMouseMotionSupported() {
		t.Error("RawMouseMotionSupported should be false before the window exists")
	}

	// A window without raw motion support: the request is kept, not applied.
	app.platWindow = &mockWindow{}
	app.SetRawMouseMotion(true)
	if app.RawMouseMotionSupported() {
		t.Error("RawMouseMotionSupported should be false for a window without raw motion")
	}
	if !app.RawMouseMotion() {
		t.Error("RawMouseMotion should report the request even where unsupported")
	}
}

func TestInitPlatform_ReplaysRawMouseMotion(t *testing.T) {
	win := &mockRawMotionWindow{supported: true}
	old := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager {
		return &mockManagerWithWindow{win: win}
	}
	defer func() { newPlatformManagerFn = old }()

	app := NewApp(DefaultConfig())
	app.SetRawMouseMotion(true) // before Run: no window yet
	if _, err := app.initPlatform(); err != nil {
		t.Fatalf("initPlatform: %v", err)
	}
	if !win.raw || win.calls != 1 {
		t.Errorf("initPlatform: window raw = %v after %d calls, want true after 1", win.raw, win.calls)
	}
}

func TestInitPlatform_LeavesRawMouseMotionOffByDefault(t *testing.T) {
	win := &mockRawMotionWindow{supported: true}
	old := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager {
		return &mockManagerWithWindow{win: win}
	}
	defer func() { newPlatformManagerFn = old }()

	app := NewApp(DefaultConfig())
	if _, err := app.initPlatform(); err != nil {
		t.Fatalf("initPlatform: %v", err)
	}
	if win.calls != 0 {
		t.Errorf("initPlatform called SetRawMouseMotion %d times without a request", win.calls)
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
	app := &App{platWindow: &mockWindow{monitorW: 2560, monitorH: 1440}}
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

// gateManager is a platform manager whose WaitEvents opens the frame gate
// after a given number of waits, each wait delivering one key event.
type gateManager struct {
	mockManager
	window      *mockFrameGaterWindow
	openAfter   int
	waits       int
	pendingKeys int
}

func (m *gateManager) WaitEvents() {
	m.waits++
	m.pendingKeys++
	if m.waits >= m.openAfter {
		m.window.ready = true
	}
}

func (m *gateManager) PollEvents() platform.Event {
	if m.pendingKeys == 0 {
		return platform.Event{}
	}
	m.pendingKeys--
	return platform.Event{Type: platform.EventKeyDown, Key: gpucontext.KeyA}
}

// While the compositor gates the next frame, runFrame must block instead of
// spinning, run onUpdate once per drawn frame, and keep the input events and
// edges that arrive during the wait: the key pressed at the first wait is
// still just pressed when onUpdate runs.
func TestApp_RunFrame_ContinuousWaitsForFrameGate(t *testing.T) {
	win := &mockFrameGaterWindow{ready: false}
	mgr := &gateManager{window: win, openAfter: 3}
	app := &App{
		manager:       mgr,
		renderLoop:    &mockRenderLoop{},
		platWindow:    win,
		windowManager: newWindowManager(),
		inputState:    input.New(),
		config:        Config{ContinuousRender: true},
		lastFrame:     time.Now(),
	}
	app.running.Store(true)
	app.invalidator = newInvalidator(func() {})

	updates := 0
	justPressed := false
	app.onUpdate = func(float64) {
		updates++
		justPressed = app.inputState.Keyboard().JustPressed(input.KeyA)
	}

	app.runFrame()

	if mgr.waits != 3 {
		t.Errorf("WaitEvents calls = %d, want 3 (block until the gate opens)", mgr.waits)
	}
	if updates != 1 {
		t.Errorf("onUpdate calls = %d, want 1", updates)
	}
	if got := len(app.inputEvents); got != 3 {
		t.Errorf("input events kept across the wait = %d, want 3", got)
	}
	if !justPressed {
		t.Error("KeyA is not just pressed in onUpdate; the gate wait cleared its edge")
	}
}

// Quit while gated ends the wait.
func TestApp_RunFrame_GateWaitEndsOnQuit(t *testing.T) {
	win := &mockFrameGaterWindow{ready: false}
	mgr := &gateManager{window: win, openAfter: 1 << 30}
	app := &App{
		manager:       mgr,
		renderLoop:    &mockRenderLoop{},
		platWindow:    win,
		windowManager: newWindowManager(),
		config:        Config{ContinuousRender: true},
		lastFrame:     time.Now(),
	}
	app.invalidator = newInvalidator(func() {})
	// running is false: the app has quit.
	app.runFrame()
	if mgr.waits != 0 {
		t.Errorf("WaitEvents calls after Quit = %d, want 0", mgr.waits)
	}
}
