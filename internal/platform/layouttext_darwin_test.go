//go:build darwin

package platform

import (
	"testing"
	"unicode/utf8"

	"github.com/gogpu/gogpu/internal/platform/darwin"
	"github.com/gogpu/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
)

// macOS virtual key codes (Carbon Events.h).
const (
	kvkANSIA     = 0x00
	kvkANSIE     = 0x0E
	kvkANSII     = 0x22
	kvkANSIU     = 0x20
	kvkANSIN     = 0x2D
	kvkANSIComma = 0x2B
	kvkReturn    = 0x24
	kvkTab       = 0x30
	kvkEscape    = 0x35
	kvkF1        = 0x7A
	kvkLeftArrow = 0x7B
)

// TestMacLayoutTextForUSLayout pins the active-layout translation on the
// macOS runner's U.S. layout: Shift and Caps Lock apply, Option/Command/
// Control are ignored (including Option combinations that would be dead keys
// under Option), layout control text is kept and function-key PUA sentinels
// are dropped.
func TestMacLayoutTextForUSLayout(t *testing.T) {
	if base := darwin.LayoutTextForKey(kvkANSIA, 0); base != "a" {
		t.Fatalf("active layout translates key 0 to %q, want U.S. \"a\"", base)
	}
	for _, tc := range []struct {
		name  string
		flags darwin.NSEventModifierFlags
		want  string
	}{
		{"plain", 0, "a"},
		{"shift", darwin.NSEventModifierFlagShift, "A"},
		{"caps lock", darwin.NSEventModifierFlagCapsLock, "A"},
		// macOS keeps the uppercase form when Shift and Caps Lock are both held.
		{"shift+caps lock", darwin.NSEventModifierFlagShift | darwin.NSEventModifierFlagCapsLock, "A"},
		{"option ignored", darwin.NSEventModifierFlagOption, "a"},
		{"option+shift", darwin.NSEventModifierFlagOption | darwin.NSEventModifierFlagShift, "A"},
		{"command ignored", darwin.NSEventModifierFlagCommand, "a"},
		{"control ignored", darwin.NSEventModifierFlagControl, "a"},
		{"option+command+control ignored", darwin.NSEventModifierFlagOption | darwin.NSEventModifierFlagCommand | darwin.NSEventModifierFlagControl, "a"},
	} {
		if got := darwin.LayoutTextForKey(kvkANSIA, tc.flags); got != tc.want {
			t.Errorf("%s: LayoutTextForKey(A) = %q, want %q", tc.name, got, tc.want)
		}
	}

	for _, tc := range []struct {
		name    string
		keyCode uint16
		flags   darwin.NSEventModifierFlags
		want    string
	}{
		{"Return", kvkReturn, 0, "\r"},
		{"Tab", kvkTab, 0, "\t"},
		{"Escape", kvkEscape, 0, "\x1b"},
		{"F1 sentinel dropped", kvkF1, 0, ""},
		{"left arrow sentinel dropped", kvkLeftArrow, 0, ""},
		{"Option+E is e, not the Option dead key", kvkANSIE, darwin.NSEventModifierFlagOption, "e"},
		{"Option+U is u, not the Option dead key", kvkANSIU, darwin.NSEventModifierFlagOption, "u"},
		{"Option+I is i", kvkANSII, darwin.NSEventModifierFlagOption, "i"},
		{"Option+N is n", kvkANSIN, darwin.NSEventModifierFlagOption, "n"},
	} {
		if got := darwin.LayoutTextForKey(tc.keyCode, tc.flags); got != tc.want {
			t.Errorf("%s: LayoutTextForKey(%#x) = %q, want %q", tc.name, tc.keyCode, got, tc.want)
		}
	}
}

// TestMacLayoutTextSpanishOptionPair pins the Option-as-Meta pair on the real
// Spanish keyboard layout (without switching the active input source):
// Option+Shift+"," is ";" — the layout's shifted character with Option
// ignored — and plain "," is ",".
func TestMacLayoutTextSpanishOptionPair(t *testing.T) {
	requireSpanish := func(what string, ok bool) {
		t.Helper()
		if !ok {
			t.Fatalf("no Spanish keyboard layout available for %s", what)
		}
	}
	comma, _, ok := darwin.LayoutTextForLanguage("es", kvkANSIComma, 0)
	requireSpanish("plain comma", ok)
	if comma != "," {
		t.Errorf("Spanish comma = %q, want \",\"", comma)
	}
	optShift, _, ok := darwin.LayoutTextForLanguage("es", kvkANSIComma,
		darwin.NSEventModifierFlagOption|darwin.NSEventModifierFlagShift)
	requireSpanish("Option+Shift+comma", ok)
	if optShift != ";" {
		t.Errorf("Spanish Option+Shift+\",\" = %q, want \";\"", optShift)
	}
	shift, _, ok := darwin.LayoutTextForLanguage("es", kvkANSIComma, darwin.NSEventModifierFlagShift)
	requireSpanish("Shift+comma", ok)
	if shift != optShift {
		t.Errorf("Spanish Shift+\",\" = %q, Option+Shift+\",\" = %q; Option must be ignored", shift, optShift)
	}
	capsA, _, ok := darwin.LayoutTextForLanguage("es", kvkANSIA, darwin.NSEventModifierFlagCapsLock)
	requireSpanish("Caps Lock A", ok)
	if capsA != "A" {
		t.Errorf("Spanish Caps Lock A = %q, want \"A\"", capsA)
	}
}

// TestMacLayoutTextSpanishDeadKey pins dead-key behavior on the real Spanish
// layout: a dead key reports dead and at most one spacing code point; querying
// it arms nothing (the same key answers the same text again and E stays a
// plain "e" rather than a composition).
func TestMacLayoutTextSpanishDeadKey(t *testing.T) {
	found := false
	for keyCode := uint16(0); keyCode < 0x80 && !found; keyCode++ {
		text, dead, ok := darwin.LayoutTextForLanguage("es", keyCode, 0)
		if !ok {
			t.Fatal("no Spanish keyboard layout available")
		}
		if !dead {
			continue
		}
		found = true
		if n := utf8.RuneCountInString(text); n > 1 {
			t.Errorf("dead key %#x answers %q (%d code points), want at most one spacing code point", keyCode, text, n)
		}
		again, deadAgain, ok := darwin.LayoutTextForLanguage("es", keyCode, 0)
		if !ok || !deadAgain || again != text {
			t.Errorf("dead key %#x second query = %q dead=%v ok=%v, want %q dead=true", keyCode, again, deadAgain, ok, text)
		}
		e, deadE, ok := darwin.LayoutTextForLanguage("es", kvkANSIE, 0)
		if !ok || deadE || e != "e" {
			t.Errorf("after dead key %#x, E = %q dead=%v ok=%v; want plain \"e\" (no armed dead key)", keyCode, e, deadE, ok)
		}
	}
	if !found {
		t.Error("Spanish layout has no dead key in key codes 0..0x7F")
	}
}

// TestCorrectISOKeyCode pins the ISO Section/Grave correction: an ISO
// keyboard swaps key codes 0x0A and 0x32, ANSI and JIS leave them alone.
func TestCorrectISOKeyCode(t *testing.T) {
	const (
		ansi = 0
		iso  = 1
		jis  = 2
	)
	for _, tc := range []struct {
		name       string
		keyCode    uint16
		layoutType uint32
		want       uint16
	}{
		{"ISO section becomes grave", 0x0A, iso, 0x32},
		{"ISO grave becomes section", 0x32, iso, 0x0A},
		{"ISO other key unchanged", 0x00, iso, 0x00},
		{"ANSI section unchanged", 0x0A, ansi, 0x0A},
		{"ANSI grave unchanged", 0x32, ansi, 0x32},
		{"JIS unchanged", 0x32, jis, 0x32},
	} {
		if got := darwin.CorrectISOKeyCode(tc.keyCode, tc.layoutType); got != tc.want {
			t.Errorf("%s: CorrectISOKeyCode(%#x, %d) = %#x, want %#x", tc.name, tc.keyCode, tc.layoutType, got, tc.want)
		}
	}
}

// TestMacDispatchKeyDownConsumedAndRelease pins the platform dispatch layer:
// an IME-consumed press dispatches no KeyEvent, reads no LayoutText, and
// suppresses its release; a plain press carries the LayoutText and its
// release carries none.
func TestMacDispatchKeyDownConsumedAndRelease(t *testing.T) {
	w := &darwinWindow{
		id:        7,
		events:    eventqueue.New[Event](8),
		modifiers: gpucontext.ModShift,
	}

	layoutRead := false
	w.dispatchKeyDown(kvkANSIA, true, func() string {
		layoutRead = true
		return "A"
	})
	if layoutRead {
		t.Error("LayoutText read for an IME-consumed key")
	}
	if !w.imeConsumedKeys[kvkANSIA] {
		t.Error("IME-consumed key was not remembered")
	}
	if ev, ok := w.events.Pop(); ok {
		t.Errorf("IME-consumed press dispatched %+v, want no event", ev)
	}
	w.dispatchKeyUp(kvkANSIA)
	if w.imeConsumedKeys[kvkANSIA] {
		t.Error("IME-consumed key was not forgotten on release")
	}
	if ev, ok := w.events.Pop(); ok {
		t.Errorf("release of an IME-consumed key dispatched %+v, want no event", ev)
	}

	w.dispatchKeyDown(kvkANSIA, false, func() string { return "A" })
	down, ok := w.events.Pop()
	if !ok || down.Type != EventKeyDown || down.Key != gpucontext.KeyA ||
		down.Mods != gpucontext.ModShift || down.LayoutText() != "A" {
		t.Errorf("press event = %+v (present=%t) LayoutText %q, want KeyA with ModShift and \"A\"", down, ok, down.LayoutText())
	}
	w.dispatchKeyUp(kvkANSIA)
	up, ok := w.events.Pop()
	if !ok || up.Type != EventKeyUp || up.Key != gpucontext.KeyA {
		t.Errorf("release event = %+v (present=%t), want KeyA KeyUp", up, ok)
	}
	if up.LayoutText() != "" {
		t.Errorf("release LayoutText = %q, want empty", up.LayoutText())
	}
}
