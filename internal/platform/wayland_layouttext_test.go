//go:build linux

package platform

import (
	"testing"
	"time"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
)

// testEventQueue returns a fresh Wayland event queue for tests.
func testEventQueue() *eventqueue.Queue[Event] {
	return eventqueue.New[Event](eventqueue.DefaultCapacity)
}

// popKeyEvents dequeues up to n events from the window queue.
func popKeyEvents(w *waylandWindow, n int) []Event {
	out := make([]Event, 0, n)
	for range n {
		ev, ok := w.events.Pop()
		if !ok {
			break
		}
		out = append(out, ev)
	}
	return out
}

// TestLayoutTextWaylandXKB pins the Wayland LayoutText lookup through the
// xkb handler: the untransformed layout text the handler answers, the control
// text from the keysym when the state reports none (Return "\r"), a dead key's
// spacing text through its keysym, and no text for a function key.
func TestLayoutTextWaylandXKB(t *testing.T) {
	w := &waylandWindow{xkb: &mockXKBHandle{ready: true, layoutText: ";"}}
	if got := w.layoutTextForKey(30); got != ";" {
		t.Errorf("layoutTextForKey = %q, want \";\"", got)
	}

	w = &waylandWindow{xkb: &mockXKBHandle{ready: true, oneSym: 0xff0d}}
	if got := w.layoutTextForKey(28); got != "\r" {
		t.Errorf("layoutTextForKey(Enter) = %q, want \"\\r\"", got)
	}

	w = &waylandWindow{xkb: &mockXKBHandle{ready: true, oneSym: 0xfe51}}
	if got := w.layoutTextForKey(40); got != "´" {
		t.Errorf("layoutTextForKey(dead acute) = %q, want spacing accent \"´\"", got)
	}

	w = &waylandWindow{xkb: &mockXKBHandle{ready: true, oneSym: 0xffbe}}
	if got := w.layoutTextForKey(59); got != "" {
		t.Errorf("layoutTextForKey(F1) = %q, want empty", got)
	}
}

// TestLayoutTextWaylandXKB_IgnoresCtrlAltMeta pins the contract: Ctrl, Alt
// and Meta are shortcut modifiers and do not change LayoutText, while the
// layout text itself comes from the untransformed keysyms. xkbcommon's
// KeyGetUtf8 would turn Ctrl+A into 0x01; the mock models that difference
// (KeyGetUtf8 "\x01", KeyGetLayoutText "a"). AltGr/level-3 text stays.
func TestLayoutTextWaylandXKB_IgnoresCtrlAltMeta(t *testing.T) {
	w := &waylandWindow{
		startTime: time.Now(),
		events:    testEventQueue(),
		xkb:       &mockXKBHandle{ready: true, result: "\x01", layoutText: "a"},
		modifiers: gpucontext.ModControl,
	}
	w.keyboardFocused = true
	events := dispatchKeyWithXKB(w, 30, gpucontext.ModControl, true)
	if len(events) != 1 {
		t.Fatalf("Ctrl+A produced %d events, want the KeyDown only: %+v", len(events), events)
	}
	if events[0].Type != EventKeyDown || events[0].LayoutText() != "a" {
		t.Errorf("Ctrl+A KeyDown = %+v with LayoutText %q, want LayoutText \"a\"", events[0], events[0].LayoutText())
	}
	if events[0].Mods != gpucontext.ModControl {
		t.Errorf("Ctrl+A Mods = %v, want ModControl", events[0].Mods)
	}

	alt := &waylandWindow{xkb: &mockXKBHandle{ready: true, layoutText: "a"}}
	if got := alt.layoutTextForKey(30); got != "a" {
		t.Errorf("Alt+A LayoutText = %q, want \"a\"", got)
	}
	altGr := &waylandWindow{xkb: &mockXKBHandle{ready: true, layoutText: "@"}}
	if got := altGr.layoutTextForKey(11); got != "@" {
		t.Errorf("AltGr+2 LayoutText = %q, want \"@\"", got)
	}
}

// TestLayoutTextWaylandFallback pins the non-xkb Wayland fallback: the active
// layout is unknown without an xkb keymap, so only the layout-independent
// control keys answer text and letters answer empty instead of known-wrong
// US text.
func TestLayoutTextWaylandFallback(t *testing.T) {
	w := &waylandWindow{}
	for _, tc := range []struct {
		name string
		mods gpucontext.Modifiers
		key  uint32
		want string
	}{
		{"Escape", 0, 1, "\x1b"},
		{"Backspace", 0, 14, "\b"},
		{"Tab", 0, 15, "\t"},
		{"Enter", 0, 28, "\r"},
		{"keypad Enter", 0, 96, "\r"},
		{"letter without xkb", 0, 30, ""},
		{"Shift letter without xkb", gpucontext.ModShift, 30, ""},
		{"CapsLock letter without xkb", gpucontext.ModCapsLock, 30, ""},
		{"unmapped key", 0, 59, ""},
	} {
		w.modifiers = tc.mods
		if got := w.layoutTextForKey(tc.key); got != tc.want {
			t.Errorf("%s: layoutTextForKey(%d) = %q, want %q", tc.name, tc.key, got, tc.want)
		}
	}
}

// TestLayoutTextWaylandRepeatRecomputes pins key repeat: a modifier or layout
// change while a key is held applies to the next repeat batch, as it does to
// the committed CharEvent. The held A repeats as "a" with no modifiers, then
// as "A" with ModShift and the switched layout's text.
func TestLayoutTextWaylandRepeatRecomputes(t *testing.T) {
	xkb := &mockXKBHandle{
		ready:         true,
		result:        "a",
		layoutByGroup: map[uint32]string{0: "a", 1: "ш"},
	}
	w := &waylandWindow{
		startTime: time.Now(),
		events:    testEventQueue(),
		xkb:       xkb,
	}
	w.keyboardFocused = true

	w.emitKeyRepeats(30, gpucontext.KeyA, 2)
	first := popKeyEvents(w, 4)
	if len(first) != 4 {
		t.Fatalf("first repeat batch produced %d events, want 2 KeyDown + 2 CharEvent", len(first))
	}
	for _, ev := range []Event{first[0], first[2]} {
		if ev.Type != EventKeyDown || ev.LayoutText() != "a" || ev.Mods != 0 {
			t.Errorf("first repeat KeyDown = %+v LayoutText %q Mods %v, want \"a\" with no modifiers", ev, ev.LayoutText(), ev.Mods)
		}
	}

	// Hold Shift and switch to the second layout while the key repeats.
	w.modifiers = gpucontext.ModShift
	xkb.UpdateMask(0, 0, 0, 0, 0, 1)
	w.emitKeyRepeats(30, gpucontext.KeyA, 1)
	second := popKeyEvents(w, 2)
	if len(second) != 2 {
		t.Fatalf("second repeat batch produced %d events, want KeyDown + CharEvent", len(second))
	}
	if second[0].Type != EventKeyDown || second[0].LayoutText() != "ш" || second[0].Mods != gpucontext.ModShift {
		t.Errorf("second repeat KeyDown = %+v LayoutText %q Mods %v, want \"ш\" with ModShift",
			second[0], second[0].LayoutText(), second[0].Mods)
	}
}
