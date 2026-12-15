//go:build darwin

package darwin

import (
	"testing"
	"unicode/utf16"
)

// TestLayoutTextFromUTF16 pins the macOS LayoutText decode: control text the
// layout assigns is kept, the Private Use Area function-key sentinels are
// dropped, a NUL ends the text, and surrogate pairs decode.
func TestLayoutTextFromUTF16(t *testing.T) {
	for _, tc := range []struct {
		name  string
		units []uint16
		want  string
	}{
		{"layout character", []uint16{';'}, ";"},
		{"shifted layout character", []uint16{'A'}, "A"},
		{"Return", []uint16{'\r'}, "\r"},
		{"Tab", []uint16{'\t'}, "\t"},
		{"Escape", []uint16{0x1b}, "\x1b"},
		{"function key sentinel dropped", []uint16{0xF700}, ""},
		{"arrow sentinel before text", []uint16{0xF702, 'a'}, "a"},
		{"NUL ends text", []uint16{'o', 0, 'x'}, "o"},
		{"empty", nil, ""},
		{"surrogate pair", utf16.Encode([]rune{0x1F600}), "😀"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := layoutTextFromUTF16(tc.units); got != tc.want {
				t.Errorf("layoutTextFromUTF16(%v) = %q, want %q", tc.units, got, tc.want)
			}
		})
	}
}

// TestLayoutTextForKey_Modifiers pins the layout modifiers on the macOS
// runner's U.S. layout: Shift and Caps Lock apply as layout modifiers and
// Option, Command and Control are ignored. Key code 0 is the A key.
func TestLayoutTextForKey_Modifiers(t *testing.T) {
	if base := LayoutTextForKey(0, 0); base != "a" {
		t.Skipf("active layout translates key code 0 to %q, not U.S. \"a\"", base)
	}
	for _, tc := range []struct {
		name  string
		flags NSEventModifierFlags
		want  string
	}{
		{"plain", 0, "a"},
		{"shift", NSEventModifierFlagShift, "A"},
		{"caps lock", NSEventModifierFlagCapsLock, "A"},
		{"shift+caps lock", NSEventModifierFlagShift | NSEventModifierFlagCapsLock, "a"},
		{"option ignored", NSEventModifierFlagOption, "a"},
		{"command ignored", NSEventModifierFlagCommand, "a"},
		{"control ignored", NSEventModifierFlagControl, "a"},
	} {
		if got := LayoutTextForKey(0, tc.flags); got != tc.want {
			t.Errorf("%s: LayoutTextForKey(0, %#x) = %q, want %q", tc.name, tc.flags, got, tc.want)
		}
	}
}
