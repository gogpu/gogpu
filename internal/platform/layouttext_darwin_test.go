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
	kvkANSIQuote = 0x27
	kvkANSIComma = 0x2B
	kvkReturn    = 0x24
	kvkTab       = 0x30
	kvkEscape    = 0x35
	kvkF1        = 0x7A
	kvkLeftArrow = 0x7B
)

// requireInputSource returns the first installed input source among ids, or
// fails the test: the fixed-layout assertions require that layout.
func requireInputSource(t *testing.T, ids ...string) string {
	t.Helper()
	for _, id := range ids {
		if _, _, ok := darwin.LayoutTextForInputSourceID(id, kvkANSIA, 0); ok {
			return id
		}
	}
	t.Fatalf("no installed keyboard layout among %v", ids)
	return ""
}

// TestMacLayoutTextForUSLayout pins the layout translation on a fixed
// installed U.S. layout, independent of the user's active input source:
// Shift and Caps Lock apply, Option/Command/Control are ignored (including
// Option combinations that would be dead keys under Option), layout control
// text is kept and function-key PUA sentinels are dropped.
func TestMacLayoutTextForUSLayout(t *testing.T) {
	layoutID := requireInputSource(t, "com.apple.keylayout.US", "com.apple.keylayout.ABC")
	layoutText := func(keyCode uint16, flags darwin.NSEventModifierFlags) string {
		t.Helper()
		text, _, ok := darwin.LayoutTextForInputSourceID(layoutID, keyCode, flags)
		if !ok {
			t.Fatalf("layout %s has no layout data for key %#x", layoutID, keyCode)
		}
		return text
	}
	if base := layoutText(kvkANSIA, 0); base != "a" {
		t.Fatalf("%s translates key 0 to %q, want U.S. \"a\"", layoutID, base)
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
		if got := layoutText(kvkANSIA, tc.flags); got != tc.want {
			t.Errorf("%s: LayoutText(A) = %q, want %q", tc.name, got, tc.want)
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
		if got := layoutText(tc.keyCode, tc.flags); got != tc.want {
			t.Errorf("%s: LayoutText(%#x) = %q, want %q", tc.name, tc.keyCode, got, tc.want)
		}
	}
}

// TestMacLayoutTextActiveSourceSmoke checks the active input source path on
// keys every layout maps the same way; the expected-value matrix above uses a
// fixed U.S. source so a non-U.S. active layout cannot fail it.
func TestMacLayoutTextActiveSourceSmoke(t *testing.T) {
	if got := darwin.LayoutTextForKey(kvkReturn, 0); got != "\r" {
		t.Errorf("active layout Return = %q, want \"\\r\"", got)
	}
	if got := darwin.LayoutTextForKey(kvkF1, 0); got != "" {
		t.Errorf("active layout F1 = %q, want empty", got)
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
// layout: the dead acute key (kVK_ANSI_Quote on Spanish-ISO) reports dead with
// the spacing acute as its text; querying it arms nothing (the same key
// answers the same text again and E stays a plain "e" rather than a
// composition).
func TestMacLayoutTextSpanishDeadKey(t *testing.T) {
	text, dead, ok := darwin.LayoutTextForLanguage("es", kvkANSIQuote, 0)
	if !ok {
		t.Fatal("no Spanish keyboard layout available")
	}
	if !dead {
		t.Fatalf("Spanish-ISO key %#x is not a dead key", kvkANSIQuote)
	}
	if text != "´" {
		t.Errorf("Spanish-ISO dead acute spacing text = %q, want \"´\" (U+00B4)", text)
	}
	if n := utf8.RuneCountInString(text); n != 1 {
		t.Errorf("dead key %#x answers %q (%d code points), want one spacing code point", kvkANSIQuote, text, n)
	}
	again, deadAgain, ok := darwin.LayoutTextForLanguage("es", kvkANSIQuote, 0)
	if !ok || !deadAgain || again != text {
		t.Errorf("dead key %#x second query = %q dead=%v ok=%v, want %q dead=true", kvkANSIQuote, again, deadAgain, ok, text)
	}
	e, deadE, ok := darwin.LayoutTextForLanguage("es", kvkANSIE, 0)
	if !ok || deadE || e != "e" {
		t.Errorf("after dead key %#x, E = %q dead=%v ok=%v; want plain \"e\" (no armed dead key)", kvkANSIQuote, e, deadE, ok)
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
