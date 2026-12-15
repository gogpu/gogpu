//go:build linux

package x11

import "testing"

// TestLayoutTextFromKeysym pins LayoutTextFromKeysym: printable layout
// characters pass through, and the control text the layout assigns is kept —
// Return "\r", Tab "\t", Backspace "\b", Escape "\x1b" — while keys with no
// layout text answer "".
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
		{"F1 has no layout text", KeysymF1, ""},
		{"Shift_L has no layout text", KeysymShiftL, ""},
		{"void symbol", KeysymVoidSymbol, ""},
	} {
		if got := LayoutTextFromKeysym(tc.sym); got != tc.want {
			t.Errorf("%s: LayoutTextFromKeysym(%#x) = %q, want %q", tc.name, uint32(tc.sym), got, tc.want)
		}
	}
}
