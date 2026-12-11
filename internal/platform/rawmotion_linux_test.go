//go:build linux

package platform

import (
	"testing"
	"time"

	"github.com/gogpu/gpucontext"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gogpu/internal/platform/wayland"
)

// newWaylandLockedTestWindow is a Wayland window with the cursor locked.
func newWaylandLockedTestWindow() *waylandWindow {
	return &waylandWindow{
		cursorMode: 1,
		startTime:  time.Now(),
		events:     eventqueue.New[Event](eventqueue.DefaultCapacity),
	}
}

// popPointerMoves answers the pointer events w queued.
func popPointerMoves(t *testing.T, w *waylandWindow) []gpucontext.PointerEvent {
	t.Helper()
	var moves []gpucontext.PointerEvent
	for {
		event, ok := w.events.Pop()
		if !ok {
			return moves
		}
		if event.Type != EventPointerMove {
			t.Fatalf("queued %+v, want a pointer move", event)
		}
		moves = append(moves, event.Pointer)
	}
}

func TestWaylandLockedMotionIsAcceleratedByDefault(t *testing.T) {
	w := newWaylandLockedTestWindow()

	w.dispatchRelativeMotion(12.5, -6, 5, -2.25)

	moves := popPointerMoves(t, w)
	if len(moves) != 1 || moves[0].DeltaX != 12.5 || moves[0].DeltaY != -6 {
		t.Errorf("locked motion moved %+v, want the accelerated delta 12.5,-6", moves)
	}
}

func TestWaylandRawMouseMotionReportsUnacceleratedDeltas(t *testing.T) {
	w := newWaylandLockedTestWindow()
	p := &waylandPlatform{primary: w}

	p.SetRawMouseMotion(true)
	if !p.RawMouseMotion() {
		t.Fatal("RawMouseMotion false after SetRawMouseMotion(true)")
	}
	w.dispatchRelativeMotion(12.5, -6, 5, -2.25)

	moves := popPointerMoves(t, w)
	if len(moves) != 1 || moves[0].DeltaX != 5 || moves[0].DeltaY != -2.25 {
		t.Errorf("raw locked motion moved %+v, want the unaccelerated delta 5,-2.25", moves)
	}
	if moves[0].Type != gpucontext.PointerMove || moves[0].PointerType != gpucontext.PointerTypeMouse {
		t.Errorf("raw locked motion is %+v, want a mouse PointerMove", moves[0])
	}

	p.SetRawMouseMotion(false)
	w.dispatchRelativeMotion(12.5, -6, 5, -2.25)
	if moves := popPointerMoves(t, w); len(moves) != 1 || moves[0].DeltaX != 12.5 {
		t.Errorf("after raw off, locked motion moved %+v, want the accelerated delta", moves)
	}
}

func TestWaylandRelativeMotionOutsideLockedModeIsDropped(t *testing.T) {
	for _, mode := range []int{0, 2} {
		w := newWaylandLockedTestWindow()
		w.cursorMode = mode
		w.rawMouseMotion = true

		w.dispatchRelativeMotion(1, 1, 1, 1)

		if moves := popPointerMoves(t, w); len(moves) != 0 {
			t.Errorf("cursor mode %d: relative motion moved %+v, want nothing", mode, moves)
		}
	}
}

func TestWaylandRawMouseMotionNeedsRelativePointer(t *testing.T) {
	p := &waylandPlatform{libwl: &wayland.LibwaylandHandle{}, primary: newWaylandLockedTestWindow()}
	if p.RawMouseMotionSupported() {
		t.Error("RawMouseMotionSupported without zwp_relative_pointer_manager_v1")
	}
	if (&waylandPlatform{}).RawMouseMotionSupported() {
		t.Error("RawMouseMotionSupported without a Wayland connection")
	}
}

// The Linux windows support raw mouse motion; RawMouseMotionSupported says
// whether their display server can deliver it.
var (
	_ RawMouseMotionController = (*waylandPlatformWindow)(nil)
	_ RawMouseMotionController = (*x11PlatformWindow)(nil)
)
