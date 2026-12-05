package gogpu

import (
	"slices"
	"testing"

	"github.com/gogpu/gogpu/gpu/types"
	"github.com/gogpu/gogpu/internal/platform"
	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

// surfaceEventManager is a queuedEventManager whose windows' surfaces come and
// go, as Android's do, recording each acknowledgement of a surface's release.
type surfaceEventManager struct {
	queuedEventManager
	acknowledged []platform.WindowID
}

func (m *surfaceEventManager) AcknowledgeSurfaceDestroyed(window platform.WindowID) {
	m.acknowledged = append(m.acknowledged, window)
}

// pumpEvents has loop pump events, as the platform tells them.
func (m *surfaceEventManager) pumpEvents(loop *HostLoop, events ...platform.Event) {
	m.events = append(m.events, events...)
	loop.PumpEvents()
}

// callbackTally tally the calls of an App's surface and lifecycle
// callbacks, with the lifecycle state each saw.
type callbackTally struct {
	surfaceAvailable int
	surfaceDestroyed int
	memoryWarning    int
	seenLifecycles   []AppLifecycle
}

// startHostLoopOverSurfaceEvents starts a HostLoop on the software backend
// over a platform with surface events, counting the app's surface and
// lifecycle callbacks, and requests its device.
func startHostLoopOverSurfaceEvents(t *testing.T, window platform.PlatformWindow) (*App, *HostLoop, *surfaceEventManager, *callbackTally) {
	t.Helper()
	manager := &surfaceEventManager{queuedEventManager: queuedEventManager{windows: []platform.PlatformWindow{window}}}
	app, loop := hostLoopOverManager(t, DefaultConfig().WithGraphicsAPI(types.GraphicsAPISoftware), manager)
	tally := &callbackTally{}
	app.OnSurfaceAvailable(func() { tally.surfaceAvailable++ }).
		OnSurfaceDestroyed(func() { tally.surfaceDestroyed++ }).
		OnSuspended(func() { tally.seenLifecycles = append(tally.seenLifecycles, app.Lifecycle()) }).
		OnResumed(func() { tally.seenLifecycles = append(tally.seenLifecycles, app.Lifecycle()) }).
		OnMemoryWarning(func() { tally.memoryWarning++ })
	startWithDevice(t, loop)
	return app, loop, manager, tally
}

func TestHostLoop_AWindowWhoseSurfaceComesLaterDrawsOnceItCame(t *testing.T) {
	_, loop, manager, tally := startHostLoopOverSurfaceEvents(t, &mockWindow{windowID: 1, width: 4, height: 2})
	defer loop.Stop()
	if tally.surfaceAvailable != 0 {
		t.Errorf("Start called OnSurfaceAvailable %d times on a platform that tells its surfaces, want 0", tally.surfaceAvailable)
	}
	window, err := loop.NewWindow(DefaultConfig())
	if err != nil {
		t.Fatalf("NewWindow: %v", err)
	}
	window.Show()

	if window.surface.surface != nil {
		t.Error("NewWindow made a surface before the platform told one")
	}
	if got := window.SurfaceFormat(); got != gputypes.TextureFormatUndefined {
		t.Errorf("SurfaceFormat with no surface = %v, want Undefined", got)
	}
	if _, ok, err := loop.BeginFrame(window); ok || err != nil {
		t.Fatalf("BeginFrame with no surface = ok %v, error %v; want false, nil", ok, err)
	}
	loop.ConsumeRedrawRequest()

	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceCreated, WindowID: 1})

	if tally.surfaceAvailable != 1 {
		t.Errorf("OnSurfaceAvailable called %d times, want 1", tally.surfaceAvailable)
	}
	if !loop.ConsumeRedrawRequest() {
		t.Error("the surface's coming requested no redraw")
	}
	if got := window.SurfaceFormat(); got != gputypes.TextureFormatBGRA8Unorm {
		t.Errorf("SurfaceFormat = %v, want BGRA8Unorm", got)
	}
	drawFilledFrame(t, loop, window, 255, 0, 0)
}

func TestHostLoop_ADestroyedSurfaceIsReleasedThenAcknowledgedAndComesBack(t *testing.T) {
	_, loop, manager, tally := startHostLoopOverSurfaceEvents(t, &mockWindow{windowID: 1, width: 4, height: 2})
	defer loop.Stop()
	window, err := loop.NewWindow(DefaultConfig())
	if err != nil {
		t.Fatalf("NewWindow: %v", err)
	}
	window.Show()
	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceCreated, WindowID: 1})
	drawFilledFrame(t, loop, window, 255, 0, 0)
	var releasedBeforeTheCallback, acknowledgedBeforeTheCallback bool
	loop.app.OnSurfaceDestroyed(func() {
		tally.surfaceDestroyed++
		releasedBeforeTheCallback = window.surface.surface == nil
		acknowledgedBeforeTheCallback = len(manager.acknowledged) > 0
	})

	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceDestroyed, WindowID: 1})

	if tally.surfaceDestroyed != 1 || !releasedBeforeTheCallback || acknowledgedBeforeTheCallback {
		t.Errorf("OnSurfaceDestroyed called %d times, the surface released before it %v, acknowledged before it %v; want 1, true, false",
			tally.surfaceDestroyed, releasedBeforeTheCallback, acknowledgedBeforeTheCallback)
	}
	if !slices.Equal(manager.acknowledged, []platform.WindowID{1}) {
		t.Errorf("acknowledged %v, want [1]", manager.acknowledged)
	}
	if _, ok, err := loop.BeginFrame(window); ok || err != nil {
		t.Fatalf("BeginFrame with the surface released = ok %v, error %v; want false, nil", ok, err)
	}

	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceCreated, WindowID: 1})

	if tally.surfaceAvailable != 2 {
		t.Errorf("OnSurfaceAvailable called %d times, want 2", tally.surfaceAvailable)
	}
	drawFilledFrame(t, loop, window, 0, 255, 0)
}

func TestHostLoop_ASurfaceDestroyedDuringAFrameIsReleasedAtItsEnd(t *testing.T) {
	_, loop, manager, tally := startHostLoopOverSurfaceEvents(t, &mockWindow{windowID: 1, width: 4, height: 2})
	defer loop.Stop()
	window, err := loop.NewWindow(DefaultConfig())
	if err != nil {
		t.Fatalf("NewWindow: %v", err)
	}
	window.Show()
	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceCreated, WindowID: 1})
	device := loop.app.renderer.device
	context, ok, err := loop.BeginFrame(window)
	if !ok {
		t.Fatalf("BeginFrame: got ok=false, error %v", err)
	}
	encoder, err := device.CreateCommandEncoder(nil)
	if err != nil {
		t.Fatalf("CreateCommandEncoder: %v", err)
	}
	pass, err := encoder.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View:       context.SurfaceView(),
			LoadOp:     gputypes.LoadOpClear,
			StoreOp:    gputypes.StoreOpStore,
			ClearValue: gputypes.Color{R: 1, A: 1},
		}},
	})
	if err != nil {
		t.Fatalf("BeginRenderPass: %v", err)
	}
	if err := pass.End(); err != nil {
		t.Fatalf("End: %v", err)
	}
	commands, err := encoder.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}

	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceDestroyed, WindowID: 1})

	if window.surface.surface == nil || tally.surfaceDestroyed != 0 || len(manager.acknowledged) != 0 {
		t.Errorf("during the frame: surface released %v, OnSurfaceDestroyed called %d times, acknowledged %v; want false, 0, []",
			window.surface.surface == nil, tally.surfaceDestroyed, manager.acknowledged)
	}
	if _, err := device.Queue().Submit(commands); err != nil {
		t.Errorf("Submit of the frame's work into its surface: %v", err)
	}
	if err := loop.EndFrame(context); err != nil {
		t.Errorf("EndFrame: %v", err)
	}

	if window.surface.surface != nil || tally.surfaceDestroyed != 1 || !slices.Equal(manager.acknowledged, []platform.WindowID{1}) {
		t.Errorf("after EndFrame: surface released %v, OnSurfaceDestroyed called %d times, acknowledged %v; want true, 1, [1]",
			window.surface.surface == nil, tally.surfaceDestroyed, manager.acknowledged)
	}
	if _, ok, err := loop.BeginFrame(window); ok || err != nil {
		t.Fatalf("BeginFrame with the surface released = ok %v, error %v; want false, nil", ok, err)
	}

	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceCreated, WindowID: 1})

	drawFilledFrame(t, loop, window, 0, 255, 0)
}

func TestHostLoop_ASurfaceDestroyedOfNoSurfaceIsAcknowledged(t *testing.T) {
	_, loop, manager, tally := startHostLoopOverSurfaceEvents(t, &mockWindow{windowID: 1, width: 4, height: 2})
	defer loop.Stop()
	if _, err := loop.NewWindow(DefaultConfig()); err != nil {
		t.Fatalf("NewWindow: %v", err)
	}

	manager.pumpEvents(loop, platform.Event{Type: platform.EventSurfaceDestroyed, WindowID: 1})

	if tally.surfaceDestroyed != 0 {
		t.Errorf("OnSurfaceDestroyed called %d times with no surface, want 0", tally.surfaceDestroyed)
	}
	if !slices.Equal(manager.acknowledged, []platform.WindowID{1}) {
		t.Errorf("acknowledged %v, want [1]: the platform waits for it", manager.acknowledged)
	}
}

func TestHostLoop_SuspendAndResumeMoveTheLifecycle(t *testing.T) {
	app, loop, manager, tally := startHostLoopOverSurfaceEvents(t, &mockWindow{windowID: 1, width: 4, height: 2})
	defer loop.Stop()

	manager.pumpEvents(loop, platform.Event{Type: platform.EventResumed}) // the launch's own start
	if len(tally.seenLifecycles) != 0 || app.Lifecycle() != AppRunning {
		t.Fatalf("a resume of a running app called OnResumed in %v and left %v; want no call, AppRunning", tally.seenLifecycles, app.Lifecycle())
	}
	manager.pumpEvents(loop, platform.Event{Type: platform.EventSuspended}, platform.Event{Type: platform.EventSuspended})
	if app.Lifecycle() != AppSuspended {
		t.Errorf("Lifecycle after a suspend = %v, want AppSuspended", app.Lifecycle())
	}
	loop.ConsumeRedrawRequest()
	manager.pumpEvents(loop, platform.Event{Type: platform.EventResumed})
	if app.Lifecycle() != AppRunning {
		t.Errorf("Lifecycle after a resume = %v, want AppRunning", app.Lifecycle())
	}
	if !loop.ConsumeRedrawRequest() {
		t.Error("the resume requested no redraw")
	}
	if want := []AppLifecycle{AppSuspending, AppResuming}; !slices.Equal(tally.seenLifecycles, want) {
		t.Errorf("OnSuspended and OnResumed saw %v, want %v, each once", tally.seenLifecycles, want)
	}

	manager.pumpEvents(loop, platform.Event{Type: platform.EventMemoryWarning})
	if tally.memoryWarning != 1 {
		t.Errorf("OnMemoryWarning called %d times, want 1", tally.memoryWarning)
	}
}

func TestHostLoop_StartTellsTheSurfaceAvailableOnAPlatformThatDoesNot(t *testing.T) {
	app, loop, _ := hostLoopOver(t, DefaultConfig().WithGraphicsAPI(types.GraphicsAPISoftware), nil)
	surfaceAvailable := 0
	app.OnSurfaceAvailable(func() { surfaceAvailable++ })
	if err := loop.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer loop.Stop()
	if surfaceAvailable != 1 {
		t.Errorf("OnSurfaceAvailable called %d times, want once, at Start", surfaceAvailable)
	}
}
