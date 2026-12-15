package gogpu

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/gogpu/gogpu/gpu/types"
	"github.com/gogpu/gogpu/input"
	"github.com/gogpu/gogpu/internal/platform"
	"github.com/gogpu/gpucontext"
	"github.com/gogpu/gputypes"
)

// queuedEventManager returns its events from PollEvents in order, then
// EventNone. Rewind makes the same events pending again.
type queuedEventManager struct {
	mockManagerWithWindow
	events    []platform.Event
	nextEvent int
}

func (m *queuedEventManager) PollEvents() platform.Event {
	if m.nextEvent == len(m.events) {
		return platform.Event{}
	}
	event := m.events[m.nextEvent]
	m.nextEvent++
	return event
}

func (m *queuedEventManager) rewind() { m.nextEvent = 0 }

// startedHostLoop starts a HostLoop over window, on mockedPlatform. It locks
// the test to its OS thread, as HostLoop requires: on macOS a frame's
// autorelease pool must be popped on the thread that pushed it.
func startedHostLoop(t *testing.T, window platform.PlatformWindow, events ...platform.Event) (*App, *HostLoop, *queuedEventManager) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	manager := mockedPlatform(t, window, events...)
	app := NewApp(DefaultConfig())
	loop := NewHostLoop(app)
	if err := loop.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return app, loop, manager
}

// mockedPlatform makes the next start open window, poll events from it, and
// get a renderer that has no GPU: its surface is sized to the window and
// never configured, so an acquire is attempted and fails.
func mockedPlatform(t *testing.T, window platform.PlatformWindow, events ...platform.Event) *queuedEventManager {
	t.Helper()
	manager := &queuedEventManager{mockManagerWithWindow: mockManagerWithWindow{win: window}, events: events}

	oldManager := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager { return manager }
	oldRenderer := newRendererFn
	newRendererFn = func(platformWindow platform.PlatformWindow, _ types.GraphicsAPI, _ bool, _ gputypes.PowerPreference, _ bool, _ gputypes.Features) (*Renderer, error) {
		renderer := &Renderer{}
		width, height := platformWindow.PhysicalSize()
		renderer.primary = &RenderTarget{
			renderer:   renderer,
			platWindow: platformWindow,
			width:      uint32(width),
			height:     uint32(height),
		}
		return renderer, nil
	}
	t.Cleanup(func() {
		newPlatformManagerFn = oldManager
		newRendererFn = oldRenderer
	})
	return manager
}

// startedSoftwareHostLoop starts a HostLoop over window on the mock platform,
// with the real renderer on wgpu's software backend, so its frames acquire
// and present without a GPU. It locks the test to its OS thread, as
// startedHostLoop does.
func startedSoftwareHostLoop(t *testing.T, window platform.PlatformWindow, events ...platform.Event) (*App, *HostLoop, *queuedEventManager) {
	t.Helper()
	app, manager := softwareApp(t, window, events...)
	loop := NewHostLoop(app)
	if err := loop.Start(); err != nil {
		t.Fatalf("Start on the software backend: %v", err)
	}
	return app, loop, manager
}

// softwareApp makes an App on wgpu's software backend whose start opens
// window on the mock platform, for a test to set callbacks on before it
// starts. It locks the test to its OS thread, as startedHostLoop does.
func softwareApp(t *testing.T, window platform.PlatformWindow, events ...platform.Event) (*App, *queuedEventManager) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	manager := &queuedEventManager{mockManagerWithWindow: mockManagerWithWindow{win: window}, events: events}
	oldManager := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager { return manager }
	t.Cleanup(func() { newPlatformManagerFn = oldManager })
	return NewApp(DefaultConfig().WithGraphicsAPI(types.GraphicsAPISoftware)), manager
}

// enabledStats turns frame stats on for the test: a failed acquire records a
// skipped present, which is how a test sees that BeginFrame tried to acquire.
func enabledStats(t *testing.T) {
	t.Helper()
	wasEnabled := StatsEnabled()
	EnableStats()
	t.Cleanup(func() {
		if !wasEnabled {
			DisableStats()
		}
	})
}

// skipWhenRaceInstrumented skips an allocation count in a build instrumented
// by github.com/kolkov/racedetector, the race detector CI runs: the calls it
// adds to the code allocate, so the count no longer measures the code. The
// tool runs go test with GONOSUMCHECK naming its own module, and the test
// binary inherits that environment.
func skipWhenRaceInstrumented(t *testing.T) {
	t.Helper()
	if strings.Contains(os.Getenv("GONOSUMCHECK"), "github.com/kolkov/racedetector") {
		t.Skip("allocation counts include racedetector's instrumentation")
	}
}

func TestHostLoop_StartTwice(t *testing.T) {
	_, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	if err := loop.Start(); !errors.Is(err, ErrHostLoopStarted) {
		t.Errorf("second Start: got %v, want ErrHostLoopStarted", err)
	}
}

func TestHostLoop_RunRefusesWhileStarted(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	if err := app.Run(); !errors.Is(err, ErrHostLoopStarted) {
		t.Errorf("Run: got %v, want ErrHostLoopStarted", err)
	}
}

func TestHostLoop_RunningAfterStart(t *testing.T) {
	_, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	if !loop.Running() {
		t.Error("Running after Start: got false, want true")
	}
}

func TestHostLoop_NotRunningAfterQuit(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	app.Quit()
	if loop.Running() {
		t.Error("Running after Quit: got true, want false")
	}
}

func TestHostLoop_NotRunningAfterWindowCloses(t *testing.T) {
	_, loop, _ := startedHostLoop(t, &mockWindow{windowID: 1, width: 800, height: 600},
		platform.Event{Type: platform.EventClose, WindowID: 1})

	loop.PumpEvents()
	if loop.Running() {
		t.Error("Running after the window closed: got true, want false")
	}
	loop.Stop() // the close cleared the app's window; Stop must not panic
}

func TestHostLoop_PumpEventsDeliversSurfaceLoss(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()
	var delivered error
	app.OnSurfaceLost(func(err error) { delivered = err })

	app.renderer.recordSurfaceLost(errors.New("surface cause"))
	loop.PumpEvents()
	if !errors.Is(delivered, ErrSurfaceLost) {
		t.Fatalf("OnSurfaceLost got %v, want an error matching ErrSurfaceLost", delivered)
	}
	if !loop.Running() {
		t.Error("Running after a surface loss: got false, want true")
	}
}

func TestHostLoop_PumpEventsDeliversDeviceLossAndStopsRunning(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()
	var delivered error
	app.OnDeviceLost(func(err error) { delivered = err })

	app.renderer.recordDeviceLost(errors.New("device cause"))
	if !loop.Running() {
		t.Fatal("Running before PumpEvents delivered the loss: got false, want true")
	}
	loop.PumpEvents()
	if !errors.Is(delivered, ErrDeviceLost) {
		t.Fatalf("OnDeviceLost got %v, want an error matching ErrDeviceLost", delivered)
	}
	if loop.Running() {
		t.Error("Running after a device loss: got true, want false")
	}
}

func TestHostLoop_StartFromOnSurfaceAvailableKeepsOuterStart(t *testing.T) {
	window := &mockWindow{width: 800, height: 600}
	mockedPlatform(t, window)
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	app := NewApp(DefaultConfig())
	var nestedErr error
	var rendererBeforeNested *Renderer
	app.OnSurfaceAvailable(func() {
		rendererBeforeNested = app.renderer
		nestedErr = NewHostLoop(app).Start()
	})

	loop := NewHostLoop(app)
	if err := loop.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer loop.Stop()
	if !errors.Is(nestedErr, ErrHostLoopStarted) {
		t.Errorf("Start from OnSurfaceAvailable: got %v, want ErrHostLoopStarted", nestedErr)
	}
	if app.renderer != rendererBeforeNested || app.platWindow != window {
		t.Error("renderer and window after a refused Start from OnSurfaceAvailable: replaced, want the outer Start's")
	}
	if !loop.Running() {
		t.Error("Running after a refused Start from OnSurfaceAvailable: got false, want true")
	}
}

func TestRun_StartFromOnUpdateIsRefused(t *testing.T) {
	window := &liveResizeWindow{mockWindow: mockWindow{width: 800, height: 600}}
	mockedPlatform(t, window)
	app := NewApp(DefaultConfig())
	var nestedErr error
	var rendererBeforeNested *Renderer
	app.OnUpdate(func(float64) {
		rendererBeforeNested = app.renderer
		nestedErr = NewHostLoop(app).Start()
		if app.renderer != rendererBeforeNested || app.platWindow != window {
			t.Error("renderer and window after a refused Start from OnUpdate: replaced, want Run's")
		}
		app.Quit()
	})

	if err := app.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !errors.Is(nestedErr, ErrHostLoopStarted) {
		t.Errorf("Start from OnUpdate under Run: got %v, want ErrHostLoopStarted", nestedErr)
	}
	if window.resizeHook == nil {
		t.Error("live-resize hook after Run with a refused Start: none, want Run's")
	}
}

// countedRunRenderLoops counts the render loops Run makes, each a real one.
func countedRunRenderLoops(t *testing.T) *int {
	t.Helper()
	count := 0
	oldRenderLoop := newRunRenderLoopFn
	newRunRenderLoopFn = func() appRenderLoop {
		count++
		return oldRenderLoop()
	}
	t.Cleanup(func() { newRunRenderLoopFn = oldRenderLoop })
	return &count
}

func TestRun_RefusedMakesNoRenderLoop(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	renderLoopCount := countedRunRenderLoops(t)

	if err := app.Run(); !errors.Is(err, ErrHostLoopStarted) {
		t.Fatalf("Run while a HostLoop is started: got %v, want ErrHostLoopStarted", err)
	}
	loop.Stop()
	if err := app.Run(); !errors.Is(err, ErrHostLoopStarted) {
		t.Fatalf("Run after Stop: got %v, want ErrHostLoopStarted", err)
	}
	if *renderLoopCount != 0 {
		t.Errorf("render loops a refused Run made: %d, want 0, so no render thread is left running", *renderLoopCount)
	}
}

func TestRun_SecondRunMakesNoRenderLoop(t *testing.T) {
	mockedPlatform(t, &mockWindow{width: 800, height: 600})
	renderLoopCount := countedRunRenderLoops(t)
	app := NewApp(DefaultConfig())
	app.OnUpdate(func(float64) { app.Quit() })

	if err := app.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if err := app.Run(); !errors.Is(err, ErrHostLoopStarted) {
		t.Fatalf("second Run: got %v, want ErrHostLoopStarted", err)
	}
	if *renderLoopCount != 1 {
		t.Errorf("render loops after a Run and a refused second Run: %d, want the first Run's alone", *renderLoopCount)
	}
}

func TestRun_FailedPlatformMakesNoRenderLoop(t *testing.T) {
	manager := &windowlessManager{}
	oldManager := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager { return manager }
	t.Cleanup(func() { newPlatformManagerFn = oldManager })
	renderLoopCount := countedRunRenderLoops(t)

	if err := NewApp(DefaultConfig()).Run(); !errors.Is(err, errNoWindow) {
		t.Fatalf("Run without a window: got %v, want %v", err, errNoWindow)
	}
	if *renderLoopCount != 0 {
		t.Errorf("render loops a Run whose window failed made: %d, want 0", *renderLoopCount)
	}
}

func TestHostLoop_StartAgainAfterFailedStart(t *testing.T) {
	mockedPlatform(t, &mockWindow{width: 800, height: 600})
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	workingRenderer := newRendererFn
	errNoGPU := errors.New("no GPU")
	newRendererFn = func(platform.PlatformWindow, types.GraphicsAPI, bool, gputypes.PowerPreference, bool, gputypes.Features) (*Renderer, error) {
		return nil, errNoGPU
	}

	loop := NewHostLoop(NewApp(DefaultConfig()))
	if err := loop.Start(); !errors.Is(err, errNoGPU) {
		t.Fatalf("Start without a renderer: got %v, want %v", err, errNoGPU)
	}
	newRendererFn = workingRenderer
	if err := loop.Start(); err != nil {
		t.Fatalf("Start after a failed Start: %v", err)
	}
	defer loop.Stop()
	if !loop.Running() {
		t.Error("Running after a Start that followed a failed one: got false, want true")
	}
}

func TestHostLoop_StartAfterStopIsRefused(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	loop.Stop()

	if err := loop.Start(); !errors.Is(err, ErrHostLoopStarted) {
		t.Errorf("Start after Stop: got %v, want ErrHostLoopStarted", err)
	}
	if err := NewHostLoop(app).Start(); !errors.Is(err, ErrHostLoopStarted) {
		t.Errorf("another HostLoop's Start after Stop: got %v, want ErrHostLoopStarted", err)
	}
	if err := app.Run(); !errors.Is(err, ErrHostLoopStarted) {
		t.Errorf("Run after Stop: got %v, want ErrHostLoopStarted", err)
	}
}

func TestHostLoop_StopBeforeStartDoesNothing(t *testing.T) {
	loop := NewHostLoop(NewApp(DefaultConfig()))

	loop.Stop() // nothing was created; Stop must not panic
}

func TestHostLoop_StopAfterFailedStartDoesNothing(t *testing.T) {
	manager := &queuedEventManager{mockManagerWithWindow: mockManagerWithWindow{win: &mockWindow{width: 800, height: 600}}}
	oldManager := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager { return manager }
	errNoGPU := errors.New("no GPU")
	oldRenderer := newRendererFn
	newRendererFn = func(platform.PlatformWindow, types.GraphicsAPI, bool, gputypes.PowerPreference, bool, gputypes.Features) (*Renderer, error) {
		return nil, errNoGPU
	}
	t.Cleanup(func() {
		newPlatformManagerFn = oldManager
		newRendererFn = oldRenderer
	})

	loop := NewHostLoop(NewApp(DefaultConfig()))
	if err := loop.Start(); !errors.Is(err, errNoGPU) {
		t.Fatalf("Start without a renderer: got %v, want %v", err, errNoGPU)
	}
	loop.Stop() // Start destroyed what it created; Stop must not panic
}

func TestHostLoop_StopTwiceTearsDownOnce(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	closeCount := 0
	app.OnClose(func() { closeCount++ })

	loop.Stop()
	loop.Stop()
	if closeCount != 1 {
		t.Errorf("onClose after two Stops: called %d times, want 1", closeCount)
	}
}

// windowlessManager starts, then fails to create any window, and counts how
// often it is destroyed.
type windowlessManager struct {
	mockManager
	destroyCount int
}

var errNoWindow = errors.New("no window")

func (m *windowlessManager) CreateWindow(platform.Config) (platform.PlatformWindow, error) {
	return nil, errNoWindow
}

func (m *windowlessManager) Destroy() { m.destroyCount++ }

func TestHostLoop_StartDestroysPlatformWhenWindowFails(t *testing.T) {
	manager := &windowlessManager{}
	oldManager := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager { return manager }
	t.Cleanup(func() { newPlatformManagerFn = oldManager })

	loop := NewHostLoop(NewApp(DefaultConfig()))
	if err := loop.Start(); !errors.Is(err, errNoWindow) {
		t.Fatalf("Start without a window: got %v, want %v", err, errNoWindow)
	}
	loop.Stop()
	if manager.destroyCount != 1 {
		t.Errorf("platform after a Start whose window failed, and Stop: destroyed %d times, want 1", manager.destroyCount)
	}
}

// rendererCheckingManager opens window and records, when it is destroyed,
// whether renderer still held its adapter and its instance.
type rendererCheckingManager struct {
	mockManagerWithWindow
	renderer               *Renderer
	adapterAliveAtDestroy  bool
	instanceAliveAtDestroy bool
	destroyCount           int
}

func (m *rendererCheckingManager) Destroy() {
	m.destroyCount++
	m.adapterAliveAtDestroy = m.renderer.adapter != nil
	m.instanceAliveAtDestroy = m.renderer.instance != nil
}

var errNoDevice = errors.New("no device")

func TestHostLoop_StartReleasesFailedRendererAroundPlatform(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	renderer := &Renderer{}
	manager := &rendererCheckingManager{
		mockManagerWithWindow: mockManagerWithWindow{win: &mockWindow{width: 800, height: 600}},
		renderer:              renderer,
	}
	oldManager := newPlatformManagerFn
	newPlatformManagerFn = func() platform.PlatformManager { return manager }
	oldRenderer := newRendererFn
	// The renderer got as far as an instance and an adapter, then failed.
	newRendererFn = func(platform.PlatformWindow, types.GraphicsAPI, bool, gputypes.PowerPreference, bool, gputypes.Features) (*Renderer, error) {
		if err := renderer.initInstance(types.GraphicsAPISoftware); err != nil {
			t.Fatalf("software instance: %v", err)
		}
		var err error
		renderer.adapter, err = renderer.instance.RequestAdapter(nil)
		if err != nil {
			t.Fatalf("software adapter: %v", err)
		}
		return renderer, errNoDevice
	}
	t.Cleanup(func() {
		newPlatformManagerFn = oldManager
		newRendererFn = oldRenderer
	})

	loop := NewHostLoop(NewApp(DefaultConfig()))
	if err := loop.Start(); !errors.Is(err, errNoDevice) {
		t.Fatalf("Start with a failing renderer: got %v, want %v", err, errNoDevice)
	}
	if manager.destroyCount != 1 {
		t.Fatalf("platform after a Start whose renderer failed: destroyed %d times, want 1", manager.destroyCount)
	}
	if manager.adapterAliveAtDestroy {
		t.Error("adapter when the platform was destroyed: held, want released before it")
	}
	if !manager.instanceAliveAtDestroy {
		t.Error("instance when the platform was destroyed: released, want released after it, so X11's display closes while the driver is loaded")
	}
	if renderer.instance != nil {
		t.Error("instance after a Start whose renderer failed: held, want released")
	}
}

// liveResizeWindow records the live-resize hooks installed on it.
type liveResizeWindow struct {
	mockWindow
	resizeHook     func()
	phaseStartHook func()
	phaseEndHook   func()
}

func (w *liveResizeWindow) SetLiveResizeHook(hook func()) { w.resizeHook = hook }

func (w *liveResizeWindow) SetLiveResizePhaseHooks(start, end func()) {
	w.phaseStartHook = start
	w.phaseEndHook = end
}

func TestHostLoop_StartInstallsNoLiveResizeHooks(t *testing.T) {
	window := &liveResizeWindow{mockWindow: mockWindow{windowID: 1, width: 800, height: 600}}
	app, loop, manager := startedSoftwareHostLoop(t, window)
	defer loop.Stop()

	if window.resizeHook != nil {
		t.Error("live-resize hook after Start: installed, want none, so nothing draws inside PumpEvents")
	}
	if window.phaseStartHook != nil || window.phaseEndHook != nil {
		t.Error("live-resize phase hooks after Start: installed, want none")
	}

	second := &liveResizeWindow{mockWindow: mockWindow{windowID: 2, width: 640, height: 480}}
	manager.win = second
	if _, err := app.NewWindow(Config{Title: "second", Width: 640, Height: 480}); err != nil {
		t.Fatalf("NewWindow on the software backend: %v", err)
	}
	if second.resizeHook != nil {
		t.Error("live-resize hook on a window from App.NewWindow: installed, want none, so nothing draws inside PumpEvents")
	}
}

func TestHostLoop_WindowFromOnSurfaceAvailableGetsNoLiveResizeHook(t *testing.T) {
	window := &liveResizeWindow{mockWindow: mockWindow{windowID: 1, width: 800, height: 600}}
	app, manager := softwareApp(t, window)
	second := &liveResizeWindow{mockWindow: mockWindow{windowID: 2, width: 640, height: 480}}
	var newWindowErr error
	app.OnSurfaceAvailable(func() {
		manager.win = second
		_, newWindowErr = app.NewWindow(Config{Title: "second", Width: 640, Height: 480})
	})

	loop := NewHostLoop(app)
	if err := loop.Start(); err != nil {
		t.Fatalf("Start on the software backend: %v", err)
	}
	defer loop.Stop()
	if newWindowErr != nil {
		t.Fatalf("NewWindow from OnSurfaceAvailable: %v", newWindowErr)
	}
	if second.resizeHook != nil {
		t.Error("live-resize hook on a window App.NewWindow opened from OnSurfaceAvailable: installed, want none, so nothing draws inside PumpEvents")
	}
}

func TestRun_InstallsLiveResizeHooks(t *testing.T) {
	window := &liveResizeWindow{mockWindow: mockWindow{width: 800, height: 600}}
	mockedPlatform(t, window)
	app := NewApp(DefaultConfig())
	app.OnUpdate(func(float64) { app.Quit() })

	if err := app.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if window.resizeHook == nil {
		t.Error("live-resize hook after Run: none, want Run's, which draws during a macOS live resize")
	}
	if window.phaseStartHook == nil || window.phaseEndHook == nil {
		t.Error("live-resize phase hooks after Run: none, want Run's")
	}
}

func TestHostLoop_BeginFrameAttemptsAcquire(t *testing.T) {
	enabledStats(t)
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	// The renderer has no GPU, so the acquire fails and is recorded.
	if _, ok := loop.BeginFrame(app.PrimaryWindow()); ok {
		t.Fatal("BeginFrame without a GPU: got ok=true, want false")
	}
	if !app.renderer.GetFrameStats().PresentSkipped {
		t.Error("BeginFrame with an open window recorded no acquire attempt")
	}
}

func TestHostLoop_BeginFrameSkipsHiddenWindow(t *testing.T) {
	enabledStats(t)
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	window := app.PrimaryWindow()
	window.Hide()
	if _, ok := loop.BeginFrame(window); ok {
		t.Error("BeginFrame on a hidden window: got ok=true, want false")
	}
	if app.renderer.GetFrameStats().PresentSkipped {
		t.Error("BeginFrame on a hidden window attempted an acquire")
	}
}

func TestHostLoop_BeginFrameSkipsZeroSizeWindow(t *testing.T) {
	enabledStats(t)
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 0, height: 0})
	defer loop.Stop()

	if _, ok := loop.BeginFrame(app.PrimaryWindow()); ok {
		t.Error("BeginFrame on a zero-size window: got ok=true, want false")
	}
	if app.renderer.GetFrameStats().PresentSkipped {
		t.Error("BeginFrame on a zero-size window attempted an acquire")
	}
}

func TestHostLoop_BeginFrameSkipsClosedFrameGate(t *testing.T) {
	enabledStats(t)
	app, loop, _ := startedHostLoop(t, &mockFrameGaterWindow{mockWindow: mockWindow{width: 800, height: 600}, ready: false})
	defer loop.Stop()

	if _, ok := loop.BeginFrame(app.PrimaryWindow()); ok {
		t.Error("BeginFrame with the frame gate closed: got ok=true, want false")
	}
	if app.renderer.GetFrameStats().PresentSkipped {
		t.Error("BeginFrame with the frame gate closed attempted an acquire")
	}
}

func TestHostLoop_PumpEventsDispatches(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600},
		platform.Event{Type: platform.EventKeyDown, Key: gpucontext.KeyA},
		platform.Event{Type: platform.EventKeyUp, Key: gpucontext.KeyA},
		platform.Event{Type: platform.EventResize, Width: 1024, Height: 768, PhysicalWidth: 1024, PhysicalHeight: 768},
	)
	defer loop.Stop()

	var pressedKey, releasedKey gpucontext.Key
	var resizeWidth, resizeHeight int
	app.EventSource().OnKeyPress(func(ev gpucontext.KeyEvent) { pressedKey = ev.Key })
	app.EventSource().OnKeyRelease(func(ev gpucontext.KeyEvent) { releasedKey = ev.Key })
	app.OnResize(func(width, height int) { resizeWidth, resizeHeight = width, height })

	loop.PumpEvents()

	if pressedKey != gpucontext.KeyA {
		t.Errorf("key press: got %v, want KeyA", pressedKey)
	}
	if releasedKey != gpucontext.KeyA {
		t.Errorf("key release: got %v, want KeyA", releasedKey)
	}
	if resizeWidth != 1024 || resizeHeight != 768 {
		t.Errorf("resize: got %dx%d, want 1024x768", resizeWidth, resizeHeight)
	}
	var queuedEventCount int
	for {
		if _, ok := app.PollInputEvent(); !ok {
			break
		}
		queuedEventCount++
	}
	if queuedEventCount != 3 {
		t.Errorf("input event queue: got %d events, want 3", queuedEventCount)
	}
}

func TestHostLoop_PumpEventsKeepsNoEventPastItsPump(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600},
		platform.Event{Type: platform.EventDragDrop, DragPaths: []string{"dropped.png"}},
		platform.Event{Type: platform.EventIMECompositionEnd, Payload: &platform.EventPayload{IME: &platform.IMEEvent{Committed: "日本"}}},
		platform.Event{Type: platform.EventResize, WindowID: 9, Width: 320, Height: 240},
	)
	defer loop.Stop()

	loop.PumpEvents() // the events with payloads
	loop.PumpEvents() // idle
	for i, event := range app.pumpedEvents[:cap(app.pumpedEvents)] {
		if event.DragPaths != nil || event.Payload != nil || event.Type != platform.EventNone {
			t.Errorf("pumped-event buffer [%d] after an idle pump: type %v, drag paths %v, payload %v; want a zero event", i, event.Type, event.DragPaths, event.Payload)
		}
	}
	for i, event := range app.secondaryResizes[:cap(app.secondaryResizes)] {
		if event.Type != platform.EventNone {
			t.Errorf("secondary-resize buffer [%d] after an idle pump: type %v, window %v; want a zero event", i, event.Type, event.WindowID)
		}
	}
}

// primaryResize is a resize of the window startedHostLoop opens when that
// window has ID 7: an ID the platform gave it, not the 0 classifyEvent takes
// for the primary window on its own.
var primaryResize = platform.Event{Type: platform.EventResize, WindowID: 7, Width: 1024, Height: 768, PhysicalWidth: 1024, PhysicalHeight: 768}

func TestHostLoop_PumpEventsReportsPrimaryResize(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{windowID: 7, width: 800, height: 600}, primaryResize)
	defer loop.Stop()

	var appWidth, appHeight, sourceWidth, sourceHeight int
	app.OnResize(func(width, height int) {
		appWidth = width
		appHeight = height
	})
	app.EventSource().OnResize(func(width, height int) {
		sourceWidth = width
		sourceHeight = height
	})

	loop.PumpEvents()

	if appWidth != 1024 || appHeight != 768 {
		t.Errorf("App.OnResize: got %dx%d, want 1024x768", appWidth, appHeight)
	}
	if sourceWidth != 1024 || sourceHeight != 768 {
		t.Errorf("EventSource.OnResize: got %dx%d, want 1024x768", sourceWidth, sourceHeight)
	}
}

func TestHostLoop_PumpEventsKeepsOtherWindowsResizeFromApp(t *testing.T) {
	otherResize := platform.Event{Type: platform.EventResize, WindowID: 8, Width: 1024, Height: 768, PhysicalWidth: 1024, PhysicalHeight: 768}
	app, loop, _ := startedHostLoop(t, &mockWindow{windowID: 7, width: 800, height: 600}, otherResize)
	defer loop.Stop()

	appResized := false
	sourceResized := false
	app.OnResize(func(int, int) { appResized = true })
	app.EventSource().OnResize(func(int, int) { sourceResized = true })

	loop.PumpEvents()

	if appResized {
		t.Error("App.OnResize after another window's resize: called, want only the primary's")
	}
	if sourceResized {
		t.Error("EventSource.OnResize after another window's resize: called, want only the primary's")
	}
}

func TestHostLoop_FrameAcquiresAndPresents(t *testing.T) {
	app, loop, _ := startedSoftwareHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	for frame := range 2 {
		context, ok := loop.BeginFrame(app.PrimaryWindow())
		if !ok {
			t.Fatalf("BeginFrame %d on the software backend: got ok=false, want true", frame)
		}
		context.Clear(0.1, 0.2, 0.3, 1)
		loop.EndFrame(context)
		if app.renderer.currentSurface != nil {
			t.Errorf("renderer's current surface after EndFrame %d: set, want none", frame)
		}
	}
}

func TestHostLoop_BeginFrameConsumesPumpedResize(t *testing.T) {
	app, loop, _ := startedSoftwareHostLoop(t, &mockWindow{windowID: 7, width: 800, height: 600}, primaryResize)
	defer loop.Stop()

	loop.PumpEvents()
	renderLoop := app.renderLoop.(*inlineRenderLoop)
	if !renderLoop.resizePending.Load() {
		t.Fatal("pending resize after the pump: none, want the pumped one")
	}
	context, ok := loop.BeginFrame(app.PrimaryWindow())
	if !ok {
		t.Fatal("BeginFrame after a pumped resize: got ok=false, want true")
	}
	loop.EndFrame(context)
	if renderLoop.resizePending.Load() {
		t.Error("pending resize after BeginFrame: still pending, want it applied")
	}
}

func TestHostLoop_BeginFrameReconfiguresLostSurface(t *testing.T) {
	app, loop, _ := startedSoftwareHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	surface := app.renderer.primary
	surface.state = SurfaceLost
	context, ok := loop.BeginFrame(app.PrimaryWindow())
	if !ok {
		t.Fatal("BeginFrame on a lost surface: got ok=false, want true after the reconfigure")
	}
	loop.EndFrame(context)
	if !surface.CanRender() {
		t.Error("surface after BeginFrame on a lost one: cannot render, want it reconfigured")
	}
}

func TestHostLoop_ConsumeRedrawRequestBeforeStart(t *testing.T) {
	app := NewApp(DefaultConfig())
	loop := NewHostLoop(app)

	app.RequestRedraw()
	if loop.ConsumeRedrawRequest() {
		t.Error("ConsumeRedrawRequest before Start: got true, want false")
	}
}

func TestHostLoop_ConsumeRedrawRequestReportsEachRequestOnce(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	if !loop.ConsumeRedrawRequest() {
		t.Error("first call after Start: got false, want true for the first frame")
	}
	if loop.ConsumeRedrawRequest() {
		t.Error("call with no request since the last: got true, want false")
	}
	app.RequestRedraw()
	app.RequestRedraw()
	if !loop.ConsumeRedrawRequest() {
		t.Error("call after two RequestRedraw: got false, want true")
	}
	if loop.ConsumeRedrawRequest() {
		t.Error("second call after two RequestRedraw: got true, want false, the requests coalesce")
	}
}

func TestHostLoop_ConsumeRedrawRequestAfterPumpedResize(t *testing.T) {
	_, loop, _ := startedHostLoop(t, &mockWindow{windowID: 7, width: 800, height: 600}, primaryResize)
	defer loop.Stop()

	loop.ConsumeRedrawRequest() // Start's first frame
	loop.PumpEvents()
	if !loop.ConsumeRedrawRequest() {
		t.Error("call after a pumped resize: got false, want true")
	}
}

func TestHostLoop_PumpEventsAllocatesNothingWhenIdle(t *testing.T) {
	_, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600})
	defer loop.Stop()

	skipWhenRaceInstrumented(t)
	allocations := testing.AllocsPerRun(100, loop.PumpEvents)
	if allocations != 0 {
		t.Errorf("PumpEvents with no events: %v allocations per pump, want 0", allocations)
	}
}

// Each event entering the input-event queue is boxed into a
// gpucontext.InputEvent, one allocation, as in Run. Nothing else allocates.
func TestHostLoop_PumpEventsAllocatesOnlyQueuedInputEvents(t *testing.T) {
	_, loop, manager := startedHostLoop(t, &mockWindow{width: 800, height: 600},
		platform.Event{Type: platform.EventKeyDown, Key: gpucontext.KeyA},
		platform.Event{Type: platform.EventKeyUp, Key: gpucontext.KeyA},
		platform.Event{Type: platform.EventResize, Width: 1024, Height: 768, PhysicalWidth: 1024, PhysicalHeight: 768},
	)
	defer loop.Stop()

	skipWhenRaceInstrumented(t)
	allocations := testing.AllocsPerRun(100, func() {
		manager.rewind()
		loop.PumpEvents()
	})
	if allocations != float64(len(manager.events)) {
		t.Errorf("PumpEvents with %d events: %v allocations per pump, want %d", len(manager.events), allocations, len(manager.events))
	}
}

// Events routed to a window, with callbacks on the window and on the event
// source, allocate as unrouted ones do: each is boxed once into the
// input-event queue, apart from a character under 256, which the runtime
// boxes without allocating. A typed character outside ASCII also allocates
// its text, once for both callbacks; an ASCII one does not.
func TestHostLoop_PumpEventsAllocatesOncePerRoutedEvent(t *testing.T) {
	app, loop, manager := startedHostLoop(t, &mockWindow{windowID: 1, width: 800, height: 600},
		platform.Event{Type: platform.EventKeyDown, Key: gpucontext.KeyA, WindowID: 1},
		platform.Event{Type: platform.EventChar, Char: 'a', WindowID: 1},
		platform.Event{Type: platform.EventKeyUp, Key: gpucontext.KeyA, WindowID: 1},
		platform.Event{Type: platform.EventPointerMove, WindowID: 1},
		platform.Event{Type: platform.EventPointerDown, WindowID: 1},
		platform.Event{Type: platform.EventPointerUp, WindowID: 1},
		platform.Event{Type: platform.EventScroll, WindowID: 1},
		platform.Event{Type: platform.EventChar, Char: 'ж', WindowID: 1},
	)
	defer loop.Stop()
	window := app.PrimaryWindow()
	var keys, pointers, scrolls int
	var text string
	window.SetOnKeyPress(func(gpucontext.Key, gpucontext.Modifiers) { keys++ })
	window.SetOnTextInput(func(typed string) { text = typed })
	window.SetOnPointer(func(gpucontext.PointerEvent) { pointers++ })
	window.SetOnScroll(func(gpucontext.ScrollEvent) { scrolls++ })
	app.EventSource().OnTextInput(func(typed string) { text = typed })

	skipWhenRaceInstrumented(t)
	allocations := testing.AllocsPerRun(100, func() {
		manager.rewind()
		loop.PumpEvents()
	})
	// One boxing for each of the 8 events but 'a', and one text for 'ж'.
	const want = 8
	if allocations != want {
		t.Errorf("PumpEvents with %d routed events: %v allocations per pump, want %d", len(manager.events), allocations, want)
	}
	if keys == 0 || pointers == 0 || scrolls == 0 || text != "ж" {
		t.Errorf("callbacks: %d keys, %d pointer events, %d scrolls, text %q; want each reached and the text \"ж\"", keys, pointers, scrolls, text)
	}
}

// Run's frame pumps through the same step as PumpEvents, which clears the
// previous pump's edges before applying new events: onUpdate sees a key
// press as JustPressed on the frame it arrived, and not on the next.
func TestRunFrame_OnUpdateSeesEachInputEdgeOnce(t *testing.T) {
	app, loop, _ := startedHostLoop(t, &mockWindow{width: 800, height: 600},
		platform.Event{Type: platform.EventKeyDown, Key: gpucontext.KeyA})
	defer loop.Stop()

	var justPressed []bool
	app.OnUpdate(func(float64) {
		justPressed = append(justPressed, app.Input().Keyboard().JustPressed(input.KeyA))
	})

	app.runFrame()
	app.runFrame()

	if len(justPressed) != 2 || !justPressed[0] || justPressed[1] {
		t.Errorf("JustPressed(KeyA) in onUpdate over two frames: got %v, want [true false]", justPressed)
	}
}
