//go:build linux

package x11

import (
	"testing"

	xkbcommon "github.com/gogpu/gogpu/internal/platform/xkb"
	"github.com/gogpu/gpucontext"
)

// TestLayoutTextFromKeysym pins LayoutTextFromKeysym: printable layout
// characters pass through, a dead key with a spacing accent answers that
// accent, and the control text the layout assigns is kept — Return "\r",
// Tab "\t", Backspace "\b", Escape "\x1b" — while keys with no layout text
// answer "".
func TestLayoutTextFromKeysym(t *testing.T) {
	for _, tc := range []struct {
		name string
		sym  Keysym
		want string
	}{
		{"semicolon", ';', ";"},
		{"shifted A", 'A', "A"},
		{"Return", KeysymReturn, "\r"},
		{"keypad Enter", KeysymKPEnter, "\r"},
		{"Tab", KeysymTab, "\t"},
		{"Backspace", KeysymBackSpace, "\b"},
		{"Escape", KeysymEscape, "\x1b"},
		{"Linefeed", KeysymLinefeed, "\n"},
		{"dead grave spacing text", 0xfe50, "`"},
		{"dead acute spacing text", 0xfe51, "´"},
		{"F1 has no layout text", KeysymF1, ""},
		{"Shift_L has no layout text", KeysymShiftL, ""},
		{"void symbol", KeysymVoidSymbol, ""},
	} {
		if got := LayoutTextFromKeysym(tc.sym); got != tc.want {
			t.Errorf("%s: LayoutTextFromKeysym(%#x) = %q, want %q", tc.name, uint32(tc.sym), got, tc.want)
		}
	}
}

// TestLayoutTextForKeyKeymapFallback pins the core-keymap fallback (no xkb
// state): base and shifted columns with Caps Lock, and an AltGr press answers
// "" because the core mapping has no level-3 column instead of returning
// base or shifted text known to be wrong. The same holds when the server
// keymap is preferred.
func TestLayoutTextForKeyKeymapFallback(t *testing.T) {
	km := &KeyboardMapping{
		MinKeycode:     38,
		MaxKeycode:     38,
		KeysymsPerCode: 2,
		Keysyms:        []Keysym{'a', 'A'},
	}
	for _, tc := range []struct {
		name               string
		mods               gpucontext.Modifiers
		altGr              bool
		preferServerKeymap bool
		want               string
	}{
		{"base", 0, false, false, "a"},
		{"shift", gpucontext.ModShift, false, false, "A"},
		{"caps lock", gpucontext.ModCapsLock, false, false, "A"},
		{"shift and caps lock", gpucontext.ModShift | gpucontext.ModCapsLock, false, false, "a"},
		{"altgr cannot be resolved", 0, true, false, ""},
		{"server keymap base", 0, false, true, "a"},
		{"server keymap altgr cannot be resolved", 0, true, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := layoutTextForKey(38, tc.mods, tc.altGr, 0, nil, km, tc.preferServerKeymap)
			if got != tc.want {
				t.Errorf("layoutTextForKey = %q, want %q", got, tc.want)
			}
		})
	}
}

// newLayoutXKB loads an xkbcommon handle with the given layout, skipping when
// the system has no libxkbcommon or keymap data.
func newLayoutXKB(t *testing.T, layout string) *xkbcommon.Handle {
	t.Helper()
	handle, err := xkbcommon.New()
	if err != nil {
		t.Skipf("libxkbcommon unavailable: %v", err)
	}
	t.Cleanup(handle.Close)
	if err := handle.SetKeymapFromRMLVO("evdev", "pc105", layout, "", ""); err != nil {
		t.Skipf("no %s keymap on this system: %v", layout, err)
	}
	return handle
}

// TestLayoutTextForKeyXKB_US pins the xkb state path on a U.S. layout:
// layout text carries Shift and Caps Lock, ignores Ctrl, Alt and Meta as
// keysym transformations (Ctrl+A stays "a", not 0x01), keeps the layout's
// control text and has none for function keys.
func TestLayoutTextForKeyXKB_US(t *testing.T) {
	handle := newLayoutXKB(t, "us")
	idx := handle.GetModsIndices()
	const keycodeA uint8 = 38 // evdev 30 + 8

	for _, tc := range []struct {
		name      string
		depressed uint32
		locked    uint32
		mods      gpucontext.Modifiers
		want      string
	}{
		{"plain A", 0, 0, 0, "a"},
		{"Shift A", 1 << uint(idx.Shift), 0, gpucontext.ModShift, "A"},
		{"Caps Lock A", 0, 1 << uint(idx.CapsLock), gpucontext.ModCapsLock, "A"},
		{"Shift+Caps Lock A", 1 << uint(idx.Shift), 1 << uint(idx.CapsLock), gpucontext.ModShift | gpucontext.ModCapsLock, "a"},
		{"Ctrl+A is not transformed", 1 << uint(idx.Control), 0, gpucontext.ModControl, "a"},
		{"Ctrl+Shift A", 1<<uint(idx.Control) | 1<<uint(idx.Shift), 0, gpucontext.ModControl | gpucontext.ModShift, "A"},
		{"Alt+A is ignored", 1 << uint(idx.Alt), 0, gpucontext.ModAlt, "a"},
		{"Super+A is ignored", 1 << uint(idx.Super), 0, gpucontext.ModSuper, "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handle.UpdateMask(tc.depressed, 0, tc.locked, 0, 0, 0)
			if got := layoutTextForKey(keycodeA, tc.mods, false, 0, handle, nil, false); got != tc.want {
				t.Errorf("layoutTextForKey(A, %v) = %q, want %q", tc.mods, got, tc.want)
			}
		})
	}

	handle.UpdateMask(0, 0, 0, 0, 0, 0)
	for _, tc := range []struct {
		name     string
		keycode  uint8
		wantText string
	}{
		{"Return", 36, "\r"},
		{"Tab", 23, "\t"},
		{"Escape", 9, "\x1b"},
		{"F1", 67, ""},
	} {
		if got := layoutTextForKey(tc.keycode, 0, false, 0, handle, nil, false); got != tc.wantText {
			t.Errorf("%s: layoutTextForKey = %q, want %q", tc.name, got, tc.wantText)
		}
	}
}

// TestLayoutTextForKeyXKB_SpanishAltGr pins level 3 on the xkb state path:
// AltGr+2 on the Spanish layout answers "@" (Mod5 held in the state), plain
// 2 answers "2".
func TestLayoutTextForKeyXKB_SpanishAltGr(t *testing.T) {
	handle := newLayoutXKB(t, "es")
	idx := handle.GetModsIndices()
	const keycode2 uint8 = 11 // evdev 3 + 8

	handle.UpdateMask(0, 0, 0, 0, 0, 0)
	if got := layoutTextForKey(keycode2, 0, false, 0, handle, nil, false); got != "2" {
		t.Errorf("plain 2 = %q, want \"2\"", got)
	}
	handle.UpdateMask(1<<uint(idx.Mod5), 0, 0, 0, 0, 0)
	if got := layoutTextForKey(keycode2, 0, true, 0, handle, nil, false); got != "@" {
		t.Errorf("AltGr+2 = %q, want \"@\"", got)
	}
}
