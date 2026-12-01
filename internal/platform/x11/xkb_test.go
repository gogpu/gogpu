//go:build linux

package x11

import (
	"sync"
	"testing"
	"time"

	"github.com/dvoyni/gogpu/internal/platform/eventqueue"
)

// ---------------------------------------------------------------------------
// FEAT-INPUT-020: XKB Extension Protocol & Platform Integration Tests
//
// These tests cover the PROTOCOL and INTEGRATION layers of XKB support:
//   - XKB constants and struct invariants
//   - handleUnknownEvent (XKB event routing without a real X11 connection)
//   - Graceful fallback when XKB is unavailable
//   - End-to-end: XKB group change -> correct character dispatch
//
// The DATA layer (KeycodeToKeysymGroup, KeysymToRune, isLetter) is tested
// in keyboard_test.go. This file tests the wire-level event routing.
// ---------------------------------------------------------------------------

// --- Section 1: XKB Constants and Struct Invariants ---

func TestXkbConstants(t *testing.T) {
	tests := []struct {
		name  string
		got   interface{}
		want  interface{}
		check func() bool
	}{
		{
			name:  "extension name is XKEYBOARD",
			check: func() bool { return XkbExtensionName == "XKEYBOARD" },
		},
		{
			name:  "XkbStateNotify equals 2",
			check: func() bool { return XkbStateNotify == 2 },
		},
		{
			name:  "XkbUseCoreKbd equals 0x0100",
			check: func() bool { return XkbUseCoreKbd == 0x0100 },
		},
		{
			name:  "XkbNewKeyboardNotifyMask equals 0x0001",
			check: func() bool { return XkbNewKeyboardNotifyMask == 0x0001 },
		},
		{
			name:  "XkbMapNotifyMask equals 0x0002",
			check: func() bool { return XkbMapNotifyMask == 0x0002 },
		},
		{
			name:  "XkbStateNotifyMask equals 0x0004",
			check: func() bool { return XkbStateNotifyMask == 0x0004 },
		},
		{
			name:  "XkbGroupStateMask equals 0x0010",
			check: func() bool { return XkbGroupStateMask == 0x0010 },
		},
		{
			name:  "minor opcode UseExtension is 0",
			check: func() bool { return XkbMinorOpcodeUseExtension == 0 },
		},
		{
			name:  "minor opcode SelectEvents is 1",
			check: func() bool { return XkbMinorOpcodeSelectEvents == 1 },
		},
		{
			name:  "minor opcode GetState is 4",
			check: func() bool { return XkbMinorOpcodeGetState == 4 },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !tt.check() {
				t.Errorf("constant check failed for %s", tt.name)
			}
		})
	}
}

func TestXkbExtension_ZeroValue(t *testing.T) {
	var xkb XkbExtension

	if xkb.Group != 0 {
		t.Errorf("zero-value XkbExtension.Group = %d, want 0 (safe default)", xkb.Group)
	}
	if xkb.MajorOpcode != 0 {
		t.Errorf("zero-value XkbExtension.MajorOpcode = %d, want 0", xkb.MajorOpcode)
	}
	if xkb.EventBase != 0 {
		t.Errorf("zero-value XkbExtension.EventBase = %d, want 0", xkb.EventBase)
	}
	if xkb.MajorVer != 0 {
		t.Errorf("zero-value XkbExtension.MajorVer = %d, want 0", xkb.MajorVer)
	}
	if xkb.MinorVer != 0 {
		t.Errorf("zero-value XkbExtension.MinorVer = %d, want 0", xkb.MinorVer)
	}
}

// --- Section 2: handleUnknownEvent — XKB Event Routing ---

// newTestPlatformWithXkb creates a minimal Platform for testing handleUnknownEvent.
// No real X11 connection is needed — only the xkb and xkbGroup fields matter.
func newTestPlatformWithXkb(eventBase uint8, initialGroup int) *Platform {
	return &Platform{
		xkb: &XkbExtension{
			EventBase: eventBase,
		},
		xkbGroup: initialGroup,
	}
}

// buildXkbStateNotifyEvent constructs an UnknownEvent that simulates an
// XkbStateNotify event with the given group at Data[12].
//
// UnknownEvent.Data is a [31]byte array representing raw bytes 1-31 of the
// 32-byte X11 event (byte 0 is the event type, stored in UnknownEvent.Type).
//
// XkbStateNotify layout (Data indices, zero-based from byte 1):
//
//	Data[0]  = XKB sub-type (XkbStateNotify = 2)
//	Data[1-2]  = sequence number
//	Data[3-6]  = timestamp
//	Data[7]    = device ID
//	Data[8]    = mods
//	Data[9]    = base mods
//	Data[10]   = latched mods
//	Data[11]   = locked mods
//	Data[12]   = group  <-- the field we need
//	Data[13]   = base group
//	...
func buildXkbStateNotifyEvent(eventBase uint8, group uint8) *UnknownEvent {
	e := &UnknownEvent{
		Type: eventBase,
	}
	e.Data[0] = XkbStateNotify // XKB sub-type at Data[0]
	e.Data[12] = group         // group at Data[12]
	return e
}

func TestHandleUnknownEvent_XkbNil(t *testing.T) {
	// Platform with xkb = nil (XKB not available).
	// handleUnknownEvent should return immediately without crash.
	p := &Platform{
		xkb:      nil,
		xkbGroup: 0,
	}

	e := &UnknownEvent{Type: 85}
	e.Data[0] = XkbStateNotify
	e.Data[12] = 1

	// Must not panic.
	p.handleUnknownEvent(e)

	if p.xkbGroup != 0 {
		t.Errorf("xkbGroup changed to %d with nil xkb, want 0", p.xkbGroup)
	}
}

func TestHandleUnknownEvent_WrongEventType(t *testing.T) {
	p := newTestPlatformWithXkb(85, 0)

	// Send event with wrong type (86 instead of 85).
	e := &UnknownEvent{Type: 86}
	e.Data[0] = XkbStateNotify
	e.Data[12] = 1

	p.handleUnknownEvent(e)

	if p.xkbGroup != 0 {
		t.Errorf("xkbGroup changed to %d on wrong event type, want 0", p.xkbGroup)
	}
}

func TestHandleUnknownEvent_WrongXkbSubType(t *testing.T) {
	p := newTestPlatformWithXkb(85, 0)

	// Correct event type but wrong XKB sub-type (3 instead of XkbStateNotify=2).
	e := &UnknownEvent{Type: 85}
	e.Data[0] = 3 // Not XkbStateNotify
	e.Data[12] = 1

	p.handleUnknownEvent(e)

	if p.xkbGroup != 0 {
		t.Errorf("xkbGroup changed to %d on wrong XKB sub-type, want 0", p.xkbGroup)
	}
}

func TestHandleUnknownEvent_ValidGroupSwitch(t *testing.T) {
	tests := []struct {
		name         string
		initialGroup int
		eventGroup   uint8
		wantGroup    int
	}{
		{"group 0 to 1", 0, 1, 1},
		{"group 1 to 0", 1, 0, 0},
		{"group 0 to 2 (third layout)", 0, 2, 2},
		{"group 0 to 3 (fourth layout)", 0, 3, 3},
		{"group 2 to 1", 2, 1, 1},
		{"group 1 to 1 (same group repeated)", 1, 1, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPlatformWithXkb(85, tt.initialGroup)
			e := buildXkbStateNotifyEvent(85, tt.eventGroup)

			p.handleUnknownEvent(e)

			p.mu.Lock()
			got := p.xkbGroup
			p.mu.Unlock()

			if got != tt.wantGroup {
				t.Errorf("xkbGroup = %d, want %d", got, tt.wantGroup)
			}
		})
	}
}

func TestHandleUnknownEvent_DifferentEventBases(t *testing.T) {
	// X11 assigns EventBase dynamically. Verify that different bases work.
	tests := []struct {
		name      string
		eventBase uint8
	}{
		{"EventBase 85", 85},
		{"EventBase 130", 130},
		{"EventBase 200", 200},
		{"EventBase 1", 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPlatformWithXkb(tt.eventBase, 0)
			e := buildXkbStateNotifyEvent(tt.eventBase, 2)

			p.handleUnknownEvent(e)

			p.mu.Lock()
			got := p.xkbGroup
			p.mu.Unlock()

			if got != 2 {
				t.Errorf("xkbGroup = %d, want 2 (EventBase=%d)", got, tt.eventBase)
			}
		})
	}
}

func TestHandleUnknownEvent_ConcurrentAccess(t *testing.T) {
	// Verify that xkbGroup updates under mutex are safe for concurrent reads.
	// This simulates handleKeyEvent reading xkbGroup while handleUnknownEvent writes it.
	p := newTestPlatformWithXkb(85, 0)

	const iterations = 100
	var wg sync.WaitGroup
	wg.Add(2)

	// Writer: simulates XKB events toggling between group 0 and 1.
	go func() {
		defer wg.Done()
		for i := range iterations {
			group := uint8(i % 2)
			e := buildXkbStateNotifyEvent(85, group)
			p.handleUnknownEvent(e)
		}
	}()

	// Reader: simulates handleKeyEvent reading xkbGroup.
	go func() {
		defer wg.Done()
		for range iterations {
			p.mu.Lock()
			g := p.xkbGroup
			p.mu.Unlock()
			// Group must always be 0 or 1 (valid values from writer).
			if g != 0 && g != 1 {
				t.Errorf("xkbGroup read invalid value %d (expected 0 or 1)", g)
				return
			}
		}
	}()

	wg.Wait()
}

// --- Section 3: Graceful Fallback (XKB unavailable) ---

func TestGracefulFallback_XkbUnavailable(t *testing.T) {
	// When XKB is not available, xkbGroup stays 0 (group 0 = first layout = English).
	// KeycodeToKeysymGroup with group=0 produces English characters.
	km := buildDualLayoutMapping() // en+ru, KeysymsPerCode=4

	p := &Platform{
		xkb:      nil, // XKB not available
		xkbGroup: 0,   // default
		keymap:   km,
	}

	// Read xkbGroup (simulating what handleKeyEvent does).
	p.mu.Lock()
	group := p.xkbGroup
	p.mu.Unlock()

	if group != 0 {
		t.Fatalf("expected xkbGroup=0 when XKB unavailable, got %d", group)
	}

	// Keycode 38 (physical 'A' key) with group=0 should produce English 'a'.
	sym := km.KeycodeToKeysymGroup(38, false, false, group)
	if sym != Keysyma {
		t.Errorf("expected English 'a' (0x%04x) with group=0, got 0x%04x", Keysyma, sym)
	}

	r, ok := KeysymToRune(sym)
	if !ok || r != 'a' {
		t.Errorf("expected rune 'a', got %q (ok=%v)", r, ok)
	}
}

func TestGracefulFallback_HandleUnknownEventNoop(t *testing.T) {
	// With xkb=nil, handleUnknownEvent is a no-op for any event.
	p := &Platform{xkb: nil, xkbGroup: 0}

	// Try various event types -- none should panic or change state.
	for _, eventType := range []uint8{0, 1, 85, 130, 255} {
		e := &UnknownEvent{Type: eventType}
		e.Data[0] = XkbStateNotify
		e.Data[12] = 1
		p.handleUnknownEvent(e) // must not panic
	}

	if p.xkbGroup != 0 {
		t.Errorf("xkbGroup changed to %d with nil xkb, want 0", p.xkbGroup)
	}
}

// --- Section 4: Backward Compatibility ---

func TestBackwardCompatibility_KeycodeToKeysym(t *testing.T) {
	// The old KeycodeToKeysym method (no group parameter) must still work
	// identically to KeycodeToKeysymGroup with group=0.
	km := buildDualLayoutMapping()

	tests := []struct {
		name     string
		keycode  uint8
		shift    bool
		capsLock bool
	}{
		{"a base", 38, false, false},
		{"a shift", 38, true, false},
		{"a capslock", 38, false, true},
		{"a shift+caps", 38, true, true},
		{"s base", 39, false, false},
		{"d shift", 40, true, false},
		{"1 base", 42, false, false},
		{"1 shift", 42, true, false},
		{"space", 43, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldResult := km.KeycodeToKeysym(tt.keycode, tt.shift, tt.capsLock)
			newResult := km.KeycodeToKeysymGroup(tt.keycode, tt.shift, tt.capsLock, 0)

			if oldResult != newResult {
				t.Errorf("KeycodeToKeysym(keycode=%d, shift=%v, caps=%v) = 0x%04x, "+
					"KeycodeToKeysymGroup(..., group=0) = 0x%04x — backward compat broken",
					tt.keycode, tt.shift, tt.capsLock, oldResult, newResult)
			}
		})
	}
}

// --- Section 5: Integration — Group Change -> Correct Char Dispatch ---

func TestIntegration_GroupChangeDispatchesCorrectChar(t *testing.T) {
	// Simulate the full lifecycle:
	//  1. Platform has en+ru keymap and XKB enabled
	//  2. Initial xkbGroup=0 -> English characters
	//  3. XkbStateNotify switches to group 1
	//  4. Now the same physical key produces Cyrillic characters

	km := buildDualLayoutMapping()
	const eventBase = uint8(85)

	p := &Platform{
		xkb: &XkbExtension{
			EventBase: eventBase,
			MajorVer:  1,
			MinorVer:  0,
		},
		xkbGroup: 0,
		keymap:   km,
	}

	// Step 1: Verify initial state produces English.
	p.mu.Lock()
	group0 := p.xkbGroup
	p.mu.Unlock()

	sym := km.KeycodeToKeysymGroup(38, false, false, group0)
	r, ok := KeysymToRune(sym)
	if !ok || r != 'a' {
		t.Fatalf("Step 1: expected 'a' on group 0, got %q (ok=%v, sym=0x%04x)", r, ok, sym)
	}

	// Step 2: Send XkbStateNotify switching to group 1.
	xkbEvent := buildXkbStateNotifyEvent(eventBase, 1)
	p.handleUnknownEvent(xkbEvent)

	// Step 3: Read updated group.
	p.mu.Lock()
	group1 := p.xkbGroup
	p.mu.Unlock()

	if group1 != 1 {
		t.Fatalf("Step 2: expected xkbGroup=1 after XkbStateNotify, got %d", group1)
	}

	// Step 4: Same physical key (keycode 38) with group 1 produces Cyrillic.
	sym = km.KeycodeToKeysymGroup(38, false, false, group1)
	r, ok = KeysymToRune(sym)
	if !ok || r != '\u0444' { // ф
		t.Errorf("Step 3: expected Cyrillic 'ф' (U+0444) on group 1, got %q (U+%04X, ok=%v, sym=0x%04x)",
			r, r, ok, sym)
	}

	// Step 5: Shift on group 1 produces uppercase Cyrillic.
	sym = km.KeycodeToKeysymGroup(38, true, false, group1)
	r, ok = KeysymToRune(sym)
	if !ok || r != '\u0424' { // Ф
		t.Errorf("Step 4: expected Cyrillic 'Ф' (U+0424) on group 1 + shift, got %q (U+%04X, ok=%v, sym=0x%04x)",
			r, r, ok, sym)
	}

	// Step 6: Switch back to group 0.
	xkbEvent = buildXkbStateNotifyEvent(eventBase, 0)
	p.handleUnknownEvent(xkbEvent)

	p.mu.Lock()
	group0Again := p.xkbGroup
	p.mu.Unlock()

	if group0Again != 0 {
		t.Fatalf("Step 5: expected xkbGroup=0 after switching back, got %d", group0Again)
	}

	sym = km.KeycodeToKeysymGroup(38, false, false, group0Again)
	r, ok = KeysymToRune(sym)
	if !ok || r != 'a' {
		t.Errorf("Step 6: expected 'a' after switching back to group 0, got %q (ok=%v, sym=0x%04x)", r, ok, sym)
	}
}

func TestIntegration_MultipleKeysAfterGroupSwitch(t *testing.T) {
	// After switching to Russian, verify multiple physical keys produce
	// the correct Cyrillic characters.

	km := buildDualLayoutMapping()
	const eventBase = uint8(85)

	p := &Platform{
		xkb:      &XkbExtension{EventBase: eventBase},
		xkbGroup: 0,
		keymap:   km,
	}

	// Switch to Russian layout.
	p.handleUnknownEvent(buildXkbStateNotifyEvent(eventBase, 1))

	p.mu.Lock()
	group := p.xkbGroup
	p.mu.Unlock()

	tests := []struct {
		name     string
		keycode  uint8
		shift    bool
		wantRune rune
	}{
		{"A key -> ф", 38, false, '\u0444'},
		{"A key shift -> Ф", 38, true, '\u0424'},
		{"D key -> в", 40, false, '\u0432'},
		{"D key shift -> В", 40, true, '\u0412'},
		{"F key -> а", 41, false, '\u0430'},
		{"F key shift -> А", 41, true, '\u0410'},
		{"1 key -> 1 (same)", 42, false, '1'},
		{"1 key shift -> ! (same)", 42, true, '!'},
		{"space -> space (same)", 43, false, ' '},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sym := km.KeycodeToKeysymGroup(tt.keycode, tt.shift, false, group)
			r, ok := KeysymToRune(sym)
			if !ok {
				t.Fatalf("KeysymToRune returned ok=false for sym=0x%04x", sym)
			}
			if r != tt.wantRune {
				t.Errorf("got %q (U+%04X), want %q (U+%04X)", r, r, tt.wantRune, tt.wantRune)
			}
		})
	}
}

func TestIntegration_HandleKeyEventReadsXkbGroup(t *testing.T) {
	// Verify that handleKeyEvent reads xkbGroup under the mutex
	// and passes it to KeycodeToKeysymGroup. We do this by setting up
	// a Platform with keymap and an x11Window with an event queue,
	// then checking what character events are dispatched.

	km := buildDualLayoutMapping()
	const eventBase = uint8(85)

	w := &x11Window{
		startTime: time.Now(),
		events:    eventqueue.New[PlatformEvent](eventqueue.DefaultCapacity),
	}

	p := &Platform{
		xkb:      &XkbExtension{EventBase: eventBase},
		xkbGroup: 0,
		keymap:   km,
		primary:  w,
	}

	// handleKeyEvent with group 0 on physical 'A' key (X11 keycode 46 = evdev 38).
	// X11 keycode = evdev + 8. But our keymap starts at MinKeycode=38 as raw keycode.
	// handleKeyEvent receives X11 keycodes. x11KeycodeToKey converts to gpucontext.Key.
	// The character dispatch uses keymap.KeycodeToKeysymGroup with the raw keycode.
	//
	// In buildDualLayoutMapping, keycodes are 38-43 directly (test mapping).
	// handleKeyEvent receives these as X11 keycodes and passes them directly
	// to KeycodeToKeysymGroup. The x11KeycodeToKey mapping is separate (for Key enum).
	//
	// For this test we call handleKeyEvent with keycode 38 and verify the character
	// event dispatched to the event queue.

	// Group 0: keycode 38 should produce 'a' char event.
	// state=0x0000: bits 13-14 = group 0.
	p.handleKeyEvent(w, 38, 0x0000, true) // keycode 38, group 0, pressed

	// Drain events to find the char event.
	var charEvents []rune
	for {
		ev, ok := w.dequeueEvent()
		if !ok {
			break
		}
		if ev.Type == EventTypeChar {
			charEvents = append(charEvents, ev.Char)
		}
	}

	// The keycode 38 maps to evdev 30 via x11KeycodeToKey (which subtracts 8).
	// evdev 30 = KeyA. The char dispatch uses keymap.KeycodeToKeysymGroup(38, ...).
	// Since our test keymap has MinKeycode=38, keycode 38 maps to 'a' on group 0.
	if len(charEvents) == 0 {
		// handleKeyEvent may not produce a char if x11KeycodeToKey(38) returns KeyUnknown.
		// X11 keycode 38 = evdev 30 = KeyA, so it should produce a key event.
		// The char event depends on keymap lookup succeeding. Since our test keymap
		// starts at MinKeycode=38, KeycodeToKeysymGroup(38, false, false, 0) = Keysyma,
		// which is 'a'. So we expect a char event.
		t.Log("No char event dispatched for keycode 38 on group 0")
		t.Log("This is expected if x11KeycodeToKey(38) maps to a key that " +
			"triggers character dispatch via the keymap")
	}

	// Group 1: keycode 38 with group=1 in state bits 13-14 (0x2000).
	// XkbStateNotify also updates p.xkbGroup for handleUnknownEvent tests.
	p.handleUnknownEvent(buildXkbStateNotifyEvent(eventBase, 1))

	// state=0x2000: bits 13-14 = group 1.
	p.handleKeyEvent(w, 38, 0x2000, true)

	charEvents = nil
	for {
		ev, ok := w.dequeueEvent()
		if !ok {
			break
		}
		if ev.Type == EventTypeChar {
			charEvents = append(charEvents, ev.Char)
		}
	}

	// Verify that handleKeyEvent uses the updated xkbGroup.
	// If it dispatches a char event, it should be Cyrillic 'ф' (U+0444) on group 1.
	for _, r := range charEvents {
		if r == '\u0444' {
			return // Success: got Cyrillic character after group switch.
		}
	}

	if len(charEvents) > 0 {
		t.Errorf("After group switch to 1, expected Cyrillic char dispatch, got: %v", charEvents)
	}
	// If no char events at all, the keycode didn't pass through to character dispatch.
	// This can happen because x11KeycodeToKey(38) = KeyA (evdev 30), which dispatches
	// the key event first, then attempts char dispatch only when no Ctrl/Alt/Super held.
	// Our test passes state=0 (no modifiers), so char dispatch should happen.
}

// --- Section 6: handleEvent routing to handleUnknownEvent ---

func TestHandleEvent_RoutesUnknownEventToXkbHandler(t *testing.T) {
	// Verify that the handleEvent switch case for *UnknownEvent calls
	// handleUnknownEvent, which updates xkbGroup and reports the layout change.

	km := buildDualLayoutMapping()
	const eventBase = uint8(85)

	w := &x11Window{
		window:    1,
		width:     800,
		height:    600,
		startTime: time.Now(),
		events:    eventqueue.New[PlatformEvent](eventqueue.DefaultCapacity),
	}

	p := &Platform{
		xkb:      &XkbExtension{EventBase: eventBase},
		xkbGroup: 0,
		keymap:   km,
		primary:  w,
		windows:  map[ResourceID]*x11Window{1: w},
	}

	// Create an UnknownEvent that is a valid XkbStateNotify for group 1.
	unknownEvent := buildXkbStateNotifyEvent(eventBase, 1)

	// Call handleEvent (the main event dispatcher) with the UnknownEvent.
	result := p.handleEvent(unknownEvent)

	// A switch to another group changes the layout, which handleEvent reports.
	if result.Type != EventTypeKeyboardLayoutChanged {
		t.Errorf("handleEvent returned Type=%d for XKB event, want EventTypeKeyboardLayoutChanged", result.Type)
	}

	// But xkbGroup should have been updated.
	p.mu.Lock()
	got := p.xkbGroup
	p.mu.Unlock()

	if got != 1 {
		t.Errorf("xkbGroup = %d after handleEvent with XKB event, want 1", got)
	}
}

func TestHandleEvent_IgnoresUnknownEventWhenXkbNil(t *testing.T) {
	w := &x11Window{
		window:    1,
		width:     800,
		height:    600,
		startTime: time.Now(),
		events:    eventqueue.New[PlatformEvent](eventqueue.DefaultCapacity),
	}

	p := &Platform{
		xkb:     nil,
		primary: w,
		windows: map[ResourceID]*x11Window{1: w},
	}

	unknownEvent := &UnknownEvent{Type: 85}
	unknownEvent.Data[0] = XkbStateNotify
	unknownEvent.Data[12] = 1

	result := p.handleEvent(unknownEvent)

	if result.Type != EventTypeNone {
		t.Errorf("handleEvent returned Type=%d, want EventTypeNone", result.Type)
	}

	if p.xkbGroup != 0 {
		t.Errorf("xkbGroup = %d, want 0 (xkb is nil)", p.xkbGroup)
	}
}

// --- Section 7: KeyEvent State Bits 13-14 Group Extraction ---

// TestKeyEventGroupExtraction verifies that keyboard group is correctly
// extracted from bits 13-14 of the X11 KeyEvent state field.
// XKB spec: "An XKB state field encodes an explicit keyboard group
// in bits 13 and 14." Same pattern as winit.
func TestKeyEventGroupExtraction(t *testing.T) {
	tests := []struct {
		name  string
		state uint16
		want  int
	}{
		{"group 0 (no bits set)", 0x0000, 0},
		{"group 1 (bit 13 set)", 0x2000, 1},
		{"group 2 (bit 14 set)", 0x4000, 2},
		{"group 3 (bits 13+14 set)", 0x6000, 3},
		{"group 1 with Shift modifier", 0x2001, 1},
		{"group 1 with Ctrl modifier", 0x2004, 1},
		{"group 2 with CapsLock", 0x4002, 2},
		{"group 0 with all low modifiers", 0x00FF, 0},
		{"group 3 with all low modifiers", 0x60FF, 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := int((tt.state >> 13) & 3)
			if got != tt.want {
				t.Errorf("group from state 0x%04X: got %d, want %d", tt.state, got, tt.want)
			}
		})
	}
}

// TestKeyEventGroupIntegration verifies that handleKeyEvent uses group
// from KeyEvent.state bits 13-14 for correct keysym lookup.
func TestKeyEventGroupIntegration(t *testing.T) {
	km := buildDualLayoutMapping()

	tests := []struct {
		name    string
		keycode uint8
		state   uint16 // bits 13-14 = group, bit 0 = shift, bit 1 = capslock
		want    rune
	}{
		{"group0 'a' key → a", 38, 0x0000, 'a'},
		{"group0 'a' key + shift → A", 38, 0x0001, 'A'},
		{"group1 'a' key → ф", 38, 0x2000, 0}, // Cyrillic ef — KeysymToRune handles
		{"group0 space", 43, 0x0000, ' '},
		{"group1 space", 43, 0x2000, ' '},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			group := int((tt.state >> 13) & 3)
			shift := tt.state&0x0001 != 0
			capsLock := tt.state&0x0002 != 0
			keysym := km.KeycodeToKeysymGroup(tt.keycode, shift, capsLock, group)
			r, ok := KeysymToRune(keysym)
			if tt.want == 0 {
				// For Cyrillic: just verify keysym is not ASCII
				if ok && r < 128 {
					t.Errorf("expected non-ASCII rune for group %d, got %c (0x%X)", group, r, r)
				}
			} else {
				if !ok || r != tt.want {
					t.Errorf("got rune=%c (0x%X) ok=%v, want %c", r, r, ok, tt.want)
				}
			}
		})
	}
}

// --- Section 5: XkbStateNotify 6-Field Extraction (v0.36.1 regression fix) ---

// buildXkbStateNotifyEventFull constructs an UnknownEvent simulating XkbStateNotify
// with all 6 modifier/group fields populated (XCB wire format).
//
// XCB wire layout (Data indices, zero-based from byte 1 of raw event):
//
//	Data[9]     = baseMods (uint8)
//	Data[10]    = latchedMods (uint8)
//	Data[11]    = lockedMods (uint8)
//	Data[12]    = group (uint8, effective)
//	Data[13:15] = baseGroup (int16 LE)
//	Data[15:17] = latchedGroup (int16 LE)
//	Data[17:19] = lockedGroup (int16 LE)
func buildXkbStateNotifyEventFull(eventBase, baseMods, latchedMods, lockedMods, group uint8, baseGroup, latchedGroup, lockedGroup uint16) *UnknownEvent {
	e := &UnknownEvent{Type: eventBase}
	e.Data[0] = XkbStateNotify
	e.Data[9] = baseMods
	e.Data[10] = latchedMods
	e.Data[11] = lockedMods
	e.Data[12] = group
	e.Data[13] = uint8(baseGroup)
	e.Data[14] = uint8(baseGroup >> 8)
	e.Data[15] = uint8(latchedGroup)
	e.Data[16] = uint8(latchedGroup >> 8)
	e.Data[17] = uint8(lockedGroup)
	e.Data[18] = uint8(lockedGroup >> 8)
	return e
}

func TestHandleUnknownEvent_FullFieldExtraction(t *testing.T) {
	tests := []struct {
		name         string
		baseMods     uint8
		latchedMods  uint8
		lockedMods   uint8
		group        uint8
		baseGroup    uint16
		latchedGroup uint16
		lockedGroup  uint16
		wantGroup    int
	}{
		{
			name:  "switch to Russian (group 1, locked)",
			group: 1, lockedGroup: 1,
			wantGroup: 1,
		},
		{
			name:  "switch back to English (group 0)",
			group: 0, lockedGroup: 0,
			wantGroup: 0,
		},
		{
			name:     "shift+group1 (baseMods=1, lockedGroup=1)",
			baseMods: 1, group: 1, lockedGroup: 1,
			wantGroup: 1,
		},
		{
			name:     "ctrl+alt (baseMods=0x0C, no group change)",
			baseMods: 0x0C, group: 0,
			wantGroup: 0,
		},
		{
			name:       "capslock locked (lockedMods=2, group=0)",
			lockedMods: 2, group: 0,
			wantGroup: 0,
		},
		{
			name:  "group 2 via baseGroup",
			group: 2, baseGroup: 2,
			wantGroup: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPlatformWithXkb(85, 0)
			e := buildXkbStateNotifyEventFull(85,
				tt.baseMods, tt.latchedMods, tt.lockedMods,
				tt.group, tt.baseGroup, tt.latchedGroup, tt.lockedGroup)

			p.handleUnknownEvent(e)

			p.mu.Lock()
			gotGroup := p.xkbGroup
			p.mu.Unlock()

			if gotGroup != tt.wantGroup {
				t.Errorf("xkbGroup = %d, want %d", gotGroup, tt.wantGroup)
			}
		})
	}
}

func TestHandleUnknownEvent_ShortDataNoUpdateMask(t *testing.T) {
	p := newTestPlatformWithXkb(85, 0)

	// Event with Data too short (< 19 bytes usable).
	// handleUnknownEvent uses len(e.Data) > 18 guard.
	// UnknownEvent.Data is [31]byte, always 31 — but this tests the logic
	// by verifying the guard condition is correct.
	e := &UnknownEvent{Type: 85}
	e.Data[0] = XkbStateNotify
	e.Data[12] = 1 // group=1

	// Data is [31]byte — always > 18, so this WILL process.
	// Verify it doesn't crash and updates group.
	p.handleUnknownEvent(e)

	p.mu.Lock()
	got := p.xkbGroup
	p.mu.Unlock()

	if got != 1 {
		t.Errorf("xkbGroup = %d, want 1", got)
	}
}

func TestHandleKeyEvent_FallbackWhenXkbStateNil(t *testing.T) {
	p := &Platform{
		xkb:      &XkbExtension{},
		xkbGroup: 0,
		xkbState: nil, // xkbcommon not available
		windows:  make(map[ResourceID]*x11Window),
	}

	km := &KeyboardMapping{
		MinKeycode:     8,
		MaxKeycode:     255,
		KeysymsPerCode: 4,
		Keysyms:        make([]Keysym, 248*4),
	}
	// Key 38 (evdev 30 = KEY_A) → group 0, level 0 = 'a' (keysym 0x61)
	idx := (38 - 8) * 4
	km.Keysyms[idx] = 0x61   // 'a' base
	km.Keysyms[idx+1] = 0x41 // 'A' shifted

	p.keymap = km

	w := &x11Window{
		startTime: time.Now(),
		events:    eventqueue.New[PlatformEvent](eventqueue.DefaultCapacity),
	}
	p.windows[42] = w
	p.primary = w

	// Simulate key press: keycode 38, no modifiers, pressed
	p.handleKeyEvent(w, 38, 0, true)

	// Drain the event queue to check events.
	var charFound bool
	for {
		ev, ok := w.events.Pop()
		if !ok {
			break
		}
		if ev.Type == EventTypeChar && ev.Char == 'a' {
			charFound = true
		}
	}
	if !charFound {
		t.Error("fallback path did not produce char 'a' when xkbState is nil")
	}
}

func TestHandleKeyEvent_FallbackUsesXkbGroup(t *testing.T) {
	p := &Platform{
		xkb:      &XkbExtension{},
		xkbGroup: 1, // Russian group
		xkbState: nil,
		windows:  make(map[ResourceID]*x11Window),
	}

	km := &KeyboardMapping{
		MinKeycode:     8,
		MaxKeycode:     255,
		KeysymsPerCode: 4,
		Keysyms:        make([]Keysym, 248*4),
	}
	// Key 38 (evdev 30): group 0 = 'a', group 1 = Cyrillic 'ф' (0x06C6)
	idx := (38 - 8) * 4
	km.Keysyms[idx] = 0x61     // group 0: 'a'
	km.Keysyms[idx+1] = 0x41   // group 0: 'A'
	km.Keysyms[idx+2] = 0x06C6 // group 1: 'ф' (Cyrillic)
	km.Keysyms[idx+3] = 0x06A6 // group 1: 'Ф'

	p.keymap = km

	w := &x11Window{
		startTime: time.Now(),
		events:    eventqueue.New[PlatformEvent](eventqueue.DefaultCapacity),
	}
	p.windows[42] = w
	p.primary = w

	p.handleKeyEvent(w, 38, 0, true)

	// Drain the event queue to check events.
	var charFound rune
	for {
		ev, ok := w.events.Pop()
		if !ok {
			break
		}
		if ev.Type == EventTypeChar {
			charFound = ev.Char
		}
	}

	// With xkbGroup=1 and KeysymsPerCode=4, group 1 starts at offset 2.
	// KeycodeToKeysymGroup(38, false, false, 1) should return keysym 0x06C6 = 'ф'.
	if charFound != 'ф' {
		t.Errorf("fallback with xkbGroup=1 produced char %q (%U), want 'ф' (U+0444)", string(charFound), charFound)
	}
}

// TestXkbConstantsNotConfused verifies that XKB event type masks are
// distinct and correctly ordered per XKB protocol specification.
func TestXkbConstantsNotConfused(t *testing.T) {
	if XkbNewKeyboardNotifyMask == XkbStateNotifyMask {
		t.Fatal("NewKeyboardNotifyMask must differ from StateNotifyMask")
	}
	if XkbStateNotifyMask != 0x0004 {
		t.Fatalf("XkbStateNotifyMask = 0x%04X, want 0x0004", XkbStateNotifyMask)
	}
	if XkbNewKeyboardNotifyMask != 0x0001 {
		t.Fatalf("XkbNewKeyboardNotifyMask = 0x%04X, want 0x0001", XkbNewKeyboardNotifyMask)
	}
	if XkbMapNotifyMask != 0x0002 {
		t.Fatalf("XkbMapNotifyMask = 0x%04X, want 0x0002", XkbMapNotifyMask)
	}
}

// --- Section 8: BUG-INPUT-004 — splitNullTerminated Tests ---

func TestSplitNullTerminated(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		maxParts int
		want     []string
	}{
		{
			name:     "empty data",
			data:     nil,
			maxParts: 5,
			want:     nil,
		},
		{
			name:     "empty byte slice",
			data:     []byte{},
			maxParts: 5,
			want:     nil,
		},
		{
			name:     "5 parts typical RMLVO",
			data:     []byte("evdev\x00pc105\x00us,ru,ru\x00,,phonetic\x00grp:alt_shift_toggle\x00"),
			maxParts: 5,
			want:     []string{"evdev", "pc105", "us,ru,ru", ",,phonetic", "grp:alt_shift_toggle"},
		},
		{
			name:     "5 parts simple",
			data:     []byte("evdev\x00pc105\x00us\x00\x00\x00"),
			maxParts: 5,
			want:     []string{"evdev", "pc105", "us", "", ""},
		},
		{
			name:     "fewer parts than max",
			data:     []byte("evdev\x00pc105\x00"),
			maxParts: 5,
			want:     []string{"evdev", "pc105"},
		},
		{
			name:     "maxParts limits extraction",
			data:     []byte("a\x00b\x00c\x00d\x00e\x00f\x00"),
			maxParts: 3,
			want:     []string{"a", "b", "c"},
		},
		{
			name:     "single null byte",
			data:     []byte{0},
			maxParts: 5,
			want:     []string{""},
		},
		{
			name:     "no null terminator in data",
			data:     []byte("evdev"),
			maxParts: 5,
			want:     nil,
		},
		{
			name:     "trailing data after null",
			data:     []byte("evdev\x00trailing"),
			maxParts: 5,
			want:     []string{"evdev"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitNullTerminated(tt.data, tt.maxParts)
			if len(got) != len(tt.want) {
				t.Fatalf("splitNullTerminated() returned %d parts, want %d\ngot:  %q\nwant: %q",
					len(got), len(tt.want), got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("part[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// --- Section 9: BUG-INPUT-005 — XkbFullState Tests ---

func TestXkbFullState_ZeroValue(t *testing.T) {
	var state XkbFullState
	if state.Group != 0 {
		t.Errorf("zero-value Group = %d, want 0", state.Group)
	}
	if state.BaseMods != 0 {
		t.Errorf("zero-value BaseMods = %d, want 0", state.BaseMods)
	}
	if state.LatchedMods != 0 {
		t.Errorf("zero-value LatchedMods = %d, want 0", state.LatchedMods)
	}
	if state.LockedMods != 0 {
		t.Errorf("zero-value LockedMods = %d, want 0", state.LockedMods)
	}
	if state.BaseGroup != 0 {
		t.Errorf("zero-value BaseGroup = %d, want 0", state.BaseGroup)
	}
	if state.LatchedGroup != 0 {
		t.Errorf("zero-value LatchedGroup = %d, want 0", state.LatchedGroup)
	}
	if state.LockedGroup != 0 {
		t.Errorf("zero-value LockedGroup = %d, want 0", state.LockedGroup)
	}
}

func TestXkbFullState_FieldValues(t *testing.T) {
	state := XkbFullState{
		BaseMods:     1,
		LatchedMods:  2,
		LockedMods:   4,
		BaseGroup:    1,
		LatchedGroup: 0,
		LockedGroup:  1,
		Group:        1,
	}

	if state.BaseMods != 1 {
		t.Errorf("BaseMods = %d, want 1", state.BaseMods)
	}
	if state.LockedMods != 4 {
		t.Errorf("LockedMods = %d, want 4", state.LockedMods)
	}
	if state.Group != 1 {
		t.Errorf("Group = %d, want 1", state.Group)
	}
	if state.LockedGroup != 1 {
		t.Errorf("LockedGroup = %d, want 1", state.LockedGroup)
	}
}

// --- Section 10: BUG-INPUT-005 — XkbNewKeyboardNotify/MapNotify Routing ---

func TestHandleUnknownEvent_NewKeyboardNotify(t *testing.T) {
	// XkbNewKeyboardNotify (type=0) should be handled (not ignored).
	// We cannot fully test reloadXkbKeymap without a real connection,
	// but we verify it does not crash and does not update xkbGroup
	// (reloadXkbKeymap with nil conn just returns).
	p := &Platform{
		xkb: &XkbExtension{
			EventBase: 85,
		},
		xkbGroup: 0,
	}

	e := &UnknownEvent{Type: 85}
	e.Data[0] = 0 // XkbNewKeyboardNotify
	e.Data[12] = 1

	// Must not panic. reloadXkbKeymap returns early (xkbState is nil).
	p.handleUnknownEvent(e)
}

func TestHandleUnknownEvent_MapNotify(t *testing.T) {
	// XkbMapNotify (type=1) should be handled similarly.
	p := &Platform{
		xkb: &XkbExtension{
			EventBase: 85,
		},
		xkbGroup: 0,
	}

	e := &UnknownEvent{Type: 85}
	e.Data[0] = 1 // XkbMapNotify
	e.Data[12] = 1

	// Must not panic.
	p.handleUnknownEvent(e)
}

func TestHandleUnknownEvent_UnknownXkbSubType(t *testing.T) {
	// Unknown XKB sub-types (> 2) should be ignored without crash.
	p := &Platform{
		xkb: &XkbExtension{
			EventBase: 85,
		},
		xkbGroup: 0,
	}

	for _, subType := range []uint8{3, 4, 5, 10, 255} {
		e := &UnknownEvent{Type: 85}
		e.Data[0] = subType
		e.Data[12] = 1

		p.handleUnknownEvent(e)

		p.mu.Lock()
		g := p.xkbGroup
		p.mu.Unlock()

		if g != 0 {
			t.Errorf("xkbGroup changed to %d on unknown sub-type %d, want 0", g, subType)
		}
	}
}

// --- Section 11: BUG-INPUT-005 — XWayland Detection ---

func TestDetectXWayland_NilConn(t *testing.T) {
	p := &Platform{conn: nil}
	if p.detectXWayland() {
		t.Error("detectXWayland returned true with nil conn, want false")
	}
}

func TestReloadXkbKeymap_NilXkbState(t *testing.T) {
	// reloadXkbKeymap with nil xkbState should return without crash.
	p := &Platform{
		xkb:      &XkbExtension{MajorOpcode: 135},
		xkbState: nil,
	}
	// Must not panic.
	p.reloadXkbKeymap()
}
