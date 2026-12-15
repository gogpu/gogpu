//go:build linux

package platform

import (
	"testing"

	"github.com/gogpu/gpucontext"
)

// TestLayoutTextWaylandXKB pins the Wayland LayoutText lookup through the
// xkb handler: the layout text the state answers, and the control text from
// the keysym when the state reports none (Return "\r").
func TestLayoutTextWaylandXKB(t *testing.T) {
	w := &waylandWindow{xkb: &mockXKBHandle{ready: true, result: ";"}}
	if got := w.layoutTextForKey(30); got != ";" {
		t.Errorf("layoutTextForKey = %q, want \";\"", got)
	}

	w = &waylandWindow{xkb: &mockXKBHandle{ready: true, result: "", oneSym: 0xff0d}}
	if got := w.layoutTextForKey(28); got != "\r" {
		t.Errorf("layoutTextForKey(Enter) = %q, want \"\\r\"", got)
	}

	w = &waylandWindow{xkb: &mockXKBHandle{ready: true, result: "", oneSym: 0xffbe}}
	if got := w.layoutTextForKey(59); got != "" {
		t.Errorf("layoutTextForKey(F1) = %q, want empty", got)
	}
}

// TestLayoutTextWaylandFallback pins the non-xkb Wayland fallback: control
// text for Enter, Tab, Backspace and Escape, and the layout character with
// Shift and Caps Lock applied for letters.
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
		{"letter", 0, 30, "a"},
		{"Shift letter", gpucontext.ModShift, 30, "A"},
		{"CapsLock letter", gpucontext.ModCapsLock, 30, "A"},
		{"unmapped key", 0, 59, ""},
	} {
		w.modifiers = tc.mods
		if got := w.layoutTextForKey(tc.key); got != tc.want {
			t.Errorf("%s: layoutTextForKey(%d) = %q, want %q", tc.name, tc.key, got, tc.want)
		}
	}
}
