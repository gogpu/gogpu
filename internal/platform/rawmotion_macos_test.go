package platform

import "testing"

func TestMacRawMotionOpensOnlyWhileRequestedAndEngaged(t *testing.T) {
	var s macRawMotion
	var calls []bool
	result := true
	set := func(open bool) bool {
		calls = append(calls, open)
		return result
	}
	step := func(name string, engaged bool, wantCalls []bool, wantOpen bool) {
		t.Helper()
		calls = nil
		s.sync(engaged, set)
		if len(calls) != len(wantCalls) {
			t.Fatalf("%s: set calls = %v, want %v", name, calls, wantCalls)
		}
		for i := range calls {
			if calls[i] != wantCalls[i] {
				t.Fatalf("%s: set calls = %v, want %v", name, calls, wantCalls)
			}
		}
		if s.open != wantOpen {
			t.Fatalf("%s: open = %v, want %v", name, s.open, wantOpen)
		}
	}

	step("engaged, raw not requested", true, nil, false)
	s.requested = true
	step("raw requested while engaged", true, []bool{true}, true)
	step("nothing changed", true, nil, true)
	step("lock released", false, []bool{false}, false)
	step("still released", false, nil, false)
	step("lock engaged again", true, []bool{true}, true)
	s.requested = false
	step("raw turned off", true, []bool{false}, false)

	// A failed open (no Input Monitoring permission) leaves raw motion off
	// and is tried again at the next sync.
	s.requested = true
	result = false
	step("open fails", true, []bool{true}, false)
	result = true
	step("open retried", true, []bool{true}, true)
}

func TestMacRawMotionSumsRelativeXY(t *testing.T) {
	s := macRawMotion{requested: true}
	s.sync(true, func(bool) bool { return true })

	if s.reportsRaw(1) {
		t.Fatal("reportsRaw before any HID value")
	}
	// Ignored: buttons, the wheel, other pages, absolute elements.
	s.value(0x09, 0x01, false, 1, 1)                         // button page
	s.value(hidPageGenericDesktop, 0x38, true, 3, 1)         // wheel
	s.value(0x0C, hidUsageX, true, 5, 1)                     // consumer page
	s.value(hidPageGenericDesktop, hidUsageX, false, 700, 1) // absolute X (tablet)
	if s.reportsRaw(1) {
		t.Fatal("reportsRaw after values that carry no relative motion")
	}
	if _, _, ok := s.take(); ok {
		t.Fatal("take reported motion from ignored values")
	}

	s.value(hidPageGenericDesktop, hidUsageX, true, 4, 1)
	if !s.reportsRaw(1) {
		t.Fatal("reportsRaw false with a relative X value pending")
	}
	s.value(hidPageGenericDesktop, hidUsageY, true, -3, 1)
	s.value(hidPageGenericDesktop, hidUsageX, true, 2, 1)
	dx, dy, ok := s.take()
	if !ok || dx != 6 || dy != -3 {
		t.Fatalf("take = (%v, %v, %v), want (6, -3, true)", dx, dy, ok)
	}
	if _, _, ok := s.take(); ok {
		t.Fatal("take reported the same motion twice")
	}
	// Opposite values within one flush cancel out.
	s.value(hidPageGenericDesktop, hidUsageY, true, 5, 1)
	s.value(hidPageGenericDesktop, hidUsageY, true, -5, 1)
	if _, _, ok := s.take(); ok {
		t.Fatal("take reported motion that canceled out")
	}
}

// TestMacRawMotionPerEventSource checks that the choice between HID and the
// NSEvent deltas is made per event: a device without HID motion (a
// trackpad) keeps reporting once the mouse has stopped.
func TestMacRawMotionPerEventSource(t *testing.T) {
	s := macRawMotion{requested: true}
	s.sync(true, func(bool) bool { return true })

	// The mouse moves at t=10: its NSEvent reports the HID motion.
	s.value(hidPageGenericDesktop, hidUsageX, true, 7, 10)
	if !s.reportsRaw(10.001) {
		t.Fatal("NSEvent right after HID values not taken as HID motion")
	}
	s.take()
	// The NSEvent of the same motion read after the flush: still HID.
	if !s.reportsRaw(10.05) {
		t.Fatal("NSEvent within the active window not taken as HID motion")
	}
	// Later, only the trackpad moves: its NSEvent deltas count.
	if s.reportsRaw(10 + macRawActiveWindow + 0.01) {
		t.Fatal("NSEvent long after the last HID value taken as HID motion")
	}
	// Pending HID motion always wins, however old the last flush.
	s.value(hidPageGenericDesktop, hidUsageY, true, 1, 20)
	if !s.reportsRaw(25) {
		t.Fatal("pending HID motion not reported")
	}
}

func TestMacRawMotionResetsOnReopen(t *testing.T) {
	s := macRawMotion{requested: true}
	open := func(bool) bool { return true }
	s.sync(true, open)
	s.value(hidPageGenericDesktop, hidUsageX, true, 9, 1)

	// Closing drops the pending motion and the last value time, so after the
	// next open the NSEvent deltas are reported until HID delivers again.
	s.sync(false, open)
	if s.reportsRaw(1) {
		t.Fatal("reportsRaw while closed")
	}
	s.value(hidPageGenericDesktop, hidUsageX, true, 4, 1) // late value after close
	s.sync(true, open)
	if s.reportsRaw(1) {
		t.Fatal("reportsRaw right after reopening")
	}
	if _, _, ok := s.take(); ok {
		t.Fatal("motion from before the reopen was kept")
	}
}
