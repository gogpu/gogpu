//go:build linux

package wayland

import (
	"testing"
	"unsafe"
)

func TestOutputTrackerAnswersTheOutputEnteredLast(t *testing.T) {
	const laptop, external = uintptr(1), uintptr(2)
	var tracker outputTracker
	tracker.add(laptop, 40, 2)
	tracker.add(external, 41, 2)
	setMode := func(proxy uintptr, width, height, transform, scale int32) {
		tracker.update(proxy, func(o *outputState) {
			o.pendingWidth = width
			o.pendingHeight = height
			o.pendingTransform = transform
			o.pendingScale = scale
		})
		tracker.done(proxy)
	}
	setMode(laptop, 2880, 1800, 0, 2)
	setMode(external, 1080, 1920, 1, 1) // turned a quarter: 1920x1080 on screen

	if _, _, _, ok := tracker.current(); ok {
		t.Error("current() before the surface entered an output answered one")
	}

	tracker.enter(laptop)
	assertCurrent(t, &tracker, "on the laptop", 2880, 1800, 2)

	tracker.enter(external)
	assertCurrent(t, &tracker, "entering the external too", 1920, 1080, 1)

	tracker.leave(external)
	assertCurrent(t, &tracker, "leaving the external", 2880, 1800, 2)

	tracker.enter(external)
	tracker.enter(laptop)
	assertCurrent(t, &tracker, "entering the laptop again", 2880, 1800, 2)

	tracker.update(laptop, func(o *outputState) { o.pendingWidth = 1440; o.pendingHeight = 900 })
	assertCurrent(t, &tracker, "a mode before done", 2880, 1800, 2)
	tracker.done(laptop)
	assertCurrent(t, &tracker, "a mode after done", 1440, 900, 2)

	if proxy := tracker.remove(40); proxy != laptop {
		t.Errorf("remove(40) = %d, want the laptop's proxy %d", proxy, laptop)
	}
	assertCurrent(t, &tracker, "the laptop unplugged", 1920, 1080, 1)

	if proxy := tracker.remove(99); proxy != 0 {
		t.Errorf("remove of a global no output = %d, want 0", proxy)
	}
	tracker.leave(external)
	if _, _, _, ok := tracker.current(); ok {
		t.Error("current() on no output answered one")
	}
}

func TestOutputTrackerAppliesAVersionOneOutputAtOnce(t *testing.T) {
	var tracker outputTracker
	tracker.add(7, 50, 1)
	tracker.update(7, func(o *outputState) { o.pendingWidth = 1280; o.pendingHeight = 800 })
	tracker.enter(7)
	assertCurrent(t, &tracker, "a version 1 output", 1280, 800, 1)
}

func assertCurrent(t *testing.T, tracker *outputTracker, when string, wantWidth, wantHeight, wantScale int) {
	t.Helper()
	width, height, scale, ok := tracker.current()
	if !ok || width != wantWidth || height != wantHeight || scale != wantScale {
		t.Errorf("%s: current() = %d, %d, %d, %v; want %d, %d, %d, true", when, width, height, scale, ok, wantWidth, wantHeight, wantScale)
	}
}

func TestCStringEqualsReadsUpToTheTerminator(t *testing.T) {
	name := []byte("wl_output\x00")
	longer := []byte("wl_output_manager\x00")
	if !cStringEquals(uintptrOf(name), "wl_output") {
		t.Error("cStringEquals(wl_output) = false")
	}
	if cStringEquals(uintptrOf(longer), "wl_output") {
		t.Error("cStringEquals(wl_output_manager, wl_output) = true")
	}
	if cStringEquals(0, "wl_output") {
		t.Error("cStringEquals(NULL) = true")
	}
}

// uintptrOf answers the address of b's first byte, which b keeps alive for
// the test.
func uintptrOf(b []byte) uintptr {
	return uintptr(unsafe.Pointer(&b[0]))
}
