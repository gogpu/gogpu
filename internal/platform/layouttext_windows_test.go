//go:build windows

package platform

import "testing"

// TestLayoutKeyState pins the ToUnicodeEx key-state encoding: held keys use
// the high bit (0x80), Caps Lock and Num Lock use the toggle bit (0x01), and
// Ctrl+Alt is held for AltGr only on layouts that have a level-3 plane.
func TestLayoutKeyState(t *testing.T) {
	t.Run("shift is held high bit", func(t *testing.T) {
		state := layoutKeyState(true, false, false, false, false)
		if state[vkShift] != 0x80 {
			t.Errorf("shift state = %#x, want 0x80", state[vkShift])
		}
	})

	t.Run("caps and num lock use the toggle bit", func(t *testing.T) {
		state := layoutKeyState(false, true, true, false, false)
		if state[vkCapital] != 0x01 {
			t.Errorf("Caps Lock state = %#x, want 0x01 (toggle), not a held key", state[vkCapital])
		}
		if state[vkNumLock] != 0x01 {
			t.Errorf("Num Lock state = %#x, want 0x01 (toggle)", state[vkNumLock])
		}
	})

	t.Run("altgr holds ctrl and alt only on a level-3 layout", func(t *testing.T) {
		with := layoutKeyState(false, false, false, true, true)
		if with[vkControl] != 0x80 || with[vkMenu] != 0x80 {
			t.Errorf("AltGr on a level-3 layout: ctrl=%#x alt=%#x, want 0x80 both",
				with[vkControl], with[vkMenu])
		}
		without := layoutKeyState(false, false, false, true, false)
		if without[vkControl] != 0 || without[vkMenu] != 0 {
			t.Errorf("AltGr on a layout without level 3 must not hold ctrl or alt: ctrl=%#x alt=%#x",
				without[vkControl], without[vkMenu])
		}
	})
}
