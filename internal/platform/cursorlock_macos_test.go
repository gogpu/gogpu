package platform

import "testing"

func TestMacCursorLockFollowsModeAndFocus(t *testing.T) {
	var l macCursorLock
	step := func(name string, change func(), want macLockAction, wantEngaged bool) {
		t.Helper()
		change()
		if got := l.update(); got != want || l.engaged != wantEngaged {
			t.Fatalf("%s: update = %v (engaged %v), want %v (engaged %v)",
				name, got, l.engaged, want, wantEngaged)
		}
	}

	step("locked before focus", func() { l.mode = 1 }, macLockKeep, false)
	step("focus gained", func() { l.focused = true }, macLockEngage, true)
	step("nothing changed", func() {}, macLockKeep, true)
	step("focus lost", func() { l.focused = false }, macLockRelease, false)
	step("focus regained", func() { l.focused = true }, macLockEngage, true)
	step("confined", func() { l.mode = 2 }, macLockRelease, false)
	step("locked again", func() { l.mode = 1 }, macLockEngage, true)
	step("unlocked", func() { l.mode = 0 }, macLockRelease, false)
	step("focus lost while unlocked", func() { l.focused = false }, macLockKeep, false)
}

func TestMacCursorLockMotion(t *testing.T) {
	var l macCursorLock
	l.mode, l.focused = 1, true
	l.update()

	// The warp to the content center shows up in the next event's deltas.
	l.noteWarp(120, -40)
	if dx, dy, ok := l.motion(123, -38); !ok || dx != 3 || dy != 2 {
		t.Errorf("first motion after the warp = (%v, %v, %v), want (3, 2, true)", dx, dy, ok)
	}
	if dx, dy, ok := l.motion(5, -7); !ok || dx != 5 || dy != -7 {
		t.Errorf("next motion = (%v, %v, %v), want (5, -7, true)", dx, dy, ok)
	}
	if _, _, ok := l.motion(0, 0); ok {
		t.Error("an event without motion was reported")
	}

	// An event that only carries the warp reports nothing.
	l.noteWarp(10, 10)
	if _, _, ok := l.motion(10, 10); ok {
		t.Error("the warp alone was reported as motion")
	}

	// Engaging again drops a warp that no event carried.
	l.noteWarp(50, 50)
	l.focused = false
	l.update()
	l.focused = true
	l.update()
	if dx, dy, _ := l.motion(1, 1); dx != 1 || dy != 1 {
		t.Errorf("motion after re-engaging = (%v, %v), want (1, 1)", dx, dy)
	}
}
