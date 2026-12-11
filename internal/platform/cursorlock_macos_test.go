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
	l.noteWarp(120, -40, 1)
	if dx, dy, ok := l.motion(123, -38, 2); !ok || dx != 3 || dy != 2 {
		t.Errorf("first motion after the warp = (%v, %v, %v), want (3, 2, true)", dx, dy, ok)
	}
	if dx, dy, ok := l.motion(5, -7, 2); !ok || dx != 5 || dy != -7 {
		t.Errorf("next motion = (%v, %v, %v), want (5, -7, true)", dx, dy, ok)
	}
	if _, _, ok := l.motion(0, 0, 2); ok {
		t.Error("an event without motion was reported")
	}

	// An event that only carries the warp reports nothing.
	l.noteWarp(10, 10, 1)
	if _, _, ok := l.motion(10, 10, 2); ok {
		t.Error("the warp alone was reported as motion")
	}

	// Engaging again drops a warp that no event carried.
	l.noteWarp(50, 50, 1)
	l.focused = false
	l.update()
	l.focused = true
	l.update()
	if dx, dy, _ := l.motion(1, 1, 2); dx != 1 || dy != 1 {
		t.Errorf("motion after re-engaging = (%v, %v), want (1, 1)", dx, dy)
	}
}

func TestMacCursorLockSuspendedForModalPanel(t *testing.T) {
	l := macCursorLock{mode: 1, focused: true}
	if l.update() != macLockEngage {
		t.Fatal("not engaged when locked and focused")
	}
	l.suspended = true
	if got := l.update(); got != macLockRelease || l.engaged {
		t.Fatalf("suspend: update = %v (engaged %v), want release", got, l.engaged)
	}
	l.focused = true // pollEvents does not run during the panel, but if it did
	if got := l.update(); got != macLockKeep {
		t.Fatalf("focus while suspended: update = %v, want keep", got)
	}
	l.suspended = false
	if got := l.update(); got != macLockEngage || !l.engaged {
		t.Fatalf("resume: update = %v (engaged %v), want engage", got, l.engaged)
	}
}

func TestMacCursorLockRecenter(t *testing.T) {
	l := macCursorLock{mode: 1, focused: true}
	if l.recenter(10, 10, 1) {
		t.Fatal("recenter while not engaged")
	}
	l.update()
	l.engagedAt(500, 400)
	l.motion(0, 0, 2) // consume nothing; pending warp is zero after engage
	if l.recenter(500, 400, 1) {
		t.Fatal("recenter when the center did not move")
	}
	// The window moved 100 right and 50 up (Cocoa y up): the cursor is warped
	// (+100, -50) in y-down terms, which the next event's deltas carry.
	if !l.recenter(600, 450, 1) {
		t.Fatal("no recenter after the window moved")
	}
	dx, dy, ok := l.motion(103, -48, 2)
	if !ok || dx != 3 || dy != 2 {
		t.Fatalf("motion after recenter = (%v, %v, %v), want (3, 2, true)", dx, dy, ok)
	}
	if l.recenter(600, 450, 1) {
		t.Fatal("recenter twice for the same center")
	}
}

func TestMacCursorLockEventFromBeforeTheWarp(t *testing.T) {
	l := macCursorLock{mode: 1, focused: true}
	l.update()
	l.noteWarp(100, -20, 50) // warped at uptime 50

	// Queued before the warp, read after: its deltas are real motion only.
	if dx, dy, ok := l.motion(4, 3, 49.9); !ok || dx != 4 || dy != 3 {
		t.Fatalf("event from before the warp = (%v, %v, %v), want (4, 3, true)", dx, dy, ok)
	}
	// The first event after the warp carries it.
	if dx, dy, ok := l.motion(102, -19, 50.1); !ok || dx != 2 || dy != 1 {
		t.Fatalf("event after the warp = (%v, %v, %v), want (2, 1, true)", dx, dy, ok)
	}
	// The warp was taken out once.
	if dx, dy, _ := l.motion(1, 1, 50.2); dx != 1 || dy != 1 {
		t.Fatalf("next event = (%v, %v), want (1, 1)", dx, dy)
	}
}

func TestMacCursorConfining(t *testing.T) {
	l := macCursorLock{mode: 2, focused: true}
	if !l.confining() {
		t.Fatal("confined and focused, but not confining")
	}
	if l.update() != macLockKeep || l.engaged {
		t.Fatal("confined mode engaged the lock")
	}
	l.focused = false
	if l.confining() {
		t.Fatal("confining without focus")
	}
	l.focused, l.suspended = true, true
	if l.confining() {
		t.Fatal("confining during a modal panel")
	}
	l.suspended, l.mode = false, 1
	if l.confining() {
		t.Fatal("locked mode reported as confining")
	}
}

func TestClampToContent(t *testing.T) {
	for _, c := range []struct {
		x, y, cx, cy float64
		clamped      bool
	}{
		{10, 20, 10, 20, false},
		{0, 0, 0, 0, false},
		{799, 599, 799, 599, false},
		{800, 300, 799, 300, true},
		{-5, 300, 0, 300, true},
		{400, -1, 400, 0, true},
		{400, 650, 400, 599, true},
		{-50, 900, 0, 599, true},
	} {
		cx, cy, clamped := clampToContent(c.x, c.y, 800, 600)
		if cx != c.cx || cy != c.cy || clamped != c.clamped {
			t.Errorf("clampToContent(%v, %v) = (%v, %v, %v), want (%v, %v, %v)",
				c.x, c.y, cx, cy, clamped, c.cx, c.cy, c.clamped)
		}
	}
	// A zero-sized (minimized) content area does not clamp.
	if _, _, clamped := clampToContent(-5, -5, 0, 0); clamped {
		t.Error("clamped to an empty content area")
	}
}

func TestMacCursorLockSeveralWarps(t *testing.T) {
	l := macCursorLock{mode: 1, focused: true}
	l.update()
	l.noteWarp(100, 0, 10) // engage
	l.noteWarp(0, 50, 20)  // recenter after a resize

	// Generated between the two warps: carries only the first.
	if dx, dy, _ := l.motion(101, 2, 15); dx != 1 || dy != 2 {
		t.Fatalf("event between the warps = (%v, %v), want (1, 2)", dx, dy)
	}
	// The next one carries the second.
	if dx, dy, _ := l.motion(3, 54, 21); dx != 3 || dy != 4 {
		t.Fatalf("event after the second warp = (%v, %v), want (3, 4)", dx, dy)
	}

	// Two warps before one event are both taken out of it.
	l.noteWarp(10, 0, 30)
	l.noteWarp(5, -5, 31)
	if dx, dy, _ := l.motion(16, -4, 32); dx != 1 || dy != 1 {
		t.Fatalf("event after two warps = (%v, %v), want (1, 1)", dx, dy)
	}
	// An event stamped with the warp's own time carries it: the time is
	// sampled just before the warp.
	l.noteWarp(7, 7, 40)
	if _, _, ok := l.motion(7, 7, 40); ok {
		t.Fatal("event at the warp time reported the warp as motion")
	}
}

func TestContentCoordinates(t *testing.T) {
	// Content area 800x600 with its bottom-left corner at (100, 50) on the
	// screen (Cocoa, y up): its top-left corner is (100, 650).
	x, y := toContent(100, 650, 100, 50, 600)
	if x != 0 || y != 0 {
		t.Fatalf("top-left corner = (%v, %v), want (0, 0)", x, y)
	}
	x, y = toContent(500, 50, 100, 50, 600)
	if x != 400 || y != 600 {
		t.Fatalf("bottom edge = (%v, %v), want (400, 600)", x, y)
	}
	// Round trip, and a point outside the content (left of it, above it).
	for _, p := range [][2]float64{{123, 456}, {-20, 700}} {
		cx, cy := toContent(p[0], p[1], 100, 50, 600)
		if sx, sy := fromContent(cx, cy, 100, 50, 600); sx != p[0] || sy != p[1] {
			t.Fatalf("round trip of %v = (%v, %v)", p, sx, sy)
		}
	}
	// The restore point follows the window: saved at content (30, 40), the
	// window then moved 200 right and 100 up.
	sx, sy := fromContent(30, 40, 300, 150, 600)
	if sx != 330 || sy != 710 {
		t.Fatalf("restore after a move = (%v, %v), want (330, 710)", sx, sy)
	}
}
